package inference_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/internal/testwait"
)

func TestBufferedRequestOwnedUntilTransportClose(t *testing.T) {
	for _, route := range []string{"chat", "tts", "stt"} {
		t.Run(route, func(t *testing.T) {
			var body io.ReadCloser
			tr := securityTransport(func(req *http.Request) (*http.Response, error) {
				body = req.Body
				return nil, io.ErrUnexpectedEOF
			})
			c := inference.NewWithHTTPClient(&http.Client{Transport: tr})
			if _, err := securityCall(t.Context(), c, route, "", nil); err == nil {
				t.Fatal("expected transport failure")
			}
			defer body.Close()
			data, err := io.ReadAll(body)
			if err != nil || !strings.Contains(string(data), securityPayload) {
				t.Fatal("request wiped before transport finished")
			}
		})
	}
}

func TestDeniedRedirectReleasesReplayBody(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		var reopen func() (io.ReadCloser, error)
		client := securityClient(t, status, http.Header{"Location": {"/other"}}, "", func(req *http.Request) {
			reopen = req.GetBody
		})
		_, err := securityCall(t.Context(), client, "stt", "", nil)
		if failure, ok := errors.AsType[*inference.Error](err); !ok || failure.Status != status || reopen == nil {
			t.Fatalf("expected %d for a replayable request, got %v", status, err)
		}
		if body, err := reopen(); err == nil {
			body.Close()
			t.Errorf("redirect %d left the request payload open", status)
		}
	}
}

func TestFileReadsEarlyResponseDuringUpload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	defer cancel()
	delta := make(chan struct{})
	uploaded := make(chan error, 1)
	tr := securityTransport(func(req *http.Request) (*http.Response, error) {
		// A full-duplex peer waits for the first event to be consumed before
		// draining the rest of the request.
		go func() {
			defer req.Body.Close()
			select {
			case <-delta:
				_, err := io.Copy(io.Discard, req.Body)
				uploaded <- err
			case <-ctx.Done():
				uploaded <- ctx.Err()
			}
		}()
		events := "data: {\"type\":\"transcript.text.delta\",\"delta\":\"preview\"}\n\ndata: {\"type\":\"transcript.text.done\",\"text\":\"final\"}\n\n"
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(events)), Request: req}, nil
	})
	c := inference.NewWithHTTPClient(&http.Client{Transport: tr})
	result, err := securityCall(ctx, c, "sse", "", func(string) { close(delta) })
	if err != nil || result.(inference.TranscriptionResult).Text != "final" {
		t.Fatalf("early response: %v", err)
	}
	if err := <-uploaded; err != nil {
		t.Fatal(err)
	}
}

func TestRequestCancellationClassification(t *testing.T) {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		tr := securityTransport(func(r *http.Request) (*http.Response, error) { r.Body.Close(); return nil, cause })
		c := inference.NewWithHTTPClient(&http.Client{Transport: tr})
		if _, err := securityCall(t.Context(), c, "stt", "", nil); !errors.Is(err, cause) {
			t.Fatalf("got %v, want %v", err, cause)
		}
	}
}

// staleConn fails before writing any bytes, like a pooled connection that the
// network dropped while it was idle.
type staleConn struct {
	net.Conn
	stale atomic.Bool
}

func (c *staleConn) Write(p []byte) (int, error) {
	if c.stale.Load() {
		return 0, errors.New("connection dropped while idle")
	}
	return c.Conn.Write(p)
}

func TestBufferedRequestSurvivesStaleConnection(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err != nil || !strings.Contains(string(body), "private-audio") {
			t.Errorf("incomplete request: %q, %v", body, err)
		}
		requests.Add(1)
		io.WriteString(w, `{"text":"Hello."}`)
	}))
	defer server.Close()
	var conns []*staleConn
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		tracked := &staleConn{Conn: conn}
		conns = append(conns, tracked)
		return tracked, nil
	}}
	client := inference.NewWithHTTPClient(&http.Client{Transport: transport})
	defer client.CloseIdleConnections()
	endpoint := inference.Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true}
	for range 2 {
		result, err := client.TranscribeWAV(t.Context(), endpoint, "model", []byte("private-audio"))
		if err != nil || result.Text != "Hello." {
			t.Fatalf("result=%+v: %v", result, err)
		}
		conns[0].stale.Store(true)
	}
	if requests.Load() != 2 || len(conns) != 2 {
		t.Fatalf("requests=%d connections=%d", requests.Load(), len(conns))
	}
}

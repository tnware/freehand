package inference_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.tnw.sh/freehand/inference"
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

func TestFileReadsEarlyResponseDuringUpload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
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

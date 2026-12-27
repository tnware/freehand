package inference_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.tnw.sh/freehand/inference"
)

func TestStreamRejectionReadDuringUpload(t *testing.T) {
	const size = 16 << 20 // Larger than the socket buffers, so the upload is still active.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(w)
		if err := controller.EnableFullDuplex(); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		if err := controller.Flush(); err != nil {
			t.Error(err)
		}
		time.Sleep(50 * time.Millisecond) // Deliver the reason separately from the headers.
		io.WriteString(w, `{"error":"stream is not supported"}`)
	}))
	defer server.Close()
	client := inference.New()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint: inference.Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true},
		Model:    "model", Filename: "audio.wav", Size: size, Reader: strings.NewReader(strings.Repeat("a", size)), Stream: true,
	})
	if unsupported, ok := errors.AsType[*inference.FileStreamUnsupportedError](err); !ok || unsupported.Reason != "stream_parameter_rejected" {
		t.Fatalf("lost the server's rejection: %v", err)
	}
}

// interruptedBody returns data, then blocks until the request context ends.
type interruptedBody struct {
	io.Reader
	ctx context.Context
}

func (b interruptedBody) Read(p []byte) (int, error) {
	if n, err := b.Reader.Read(p); n > 0 || err != io.EOF {
		return n, err
	}
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (interruptedBody) Close() error { return nil }

func interruptedClient(contentType, body string) *inference.Client {
	return inference.NewWithHTTPClient(&http.Client{Transport: securityTransport(func(r *http.Request) (*http.Response, error) {
		_, err := io.Copy(io.Discard, r.Body)
		r.Body.Close()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: interruptedBody{strings.NewReader(body), r.Context()}, Request: r}, err
	})})
}

func TestInterruptedFileStreamKeepsAcceptedText(t *testing.T) {
	const delta = "data: {\"type\":\"transcript.text.delta\",\"delta\":\"accepted\"}\n\n"
	for name, limit := range map[string]time.Duration{"deadline": 50 * time.Millisecond, "cancelled": time.Minute} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			want := context.DeadlineExceeded
			onDelta := func(string) {}
			if name == "cancelled" {
				want = context.Canceled
				onDelta = func(string) { cancel() }
			}
			result, err := securityCall(ctx, interruptedClient("text/event-stream", delta), "sse", "", onDelta)
			if text := result.(inference.TranscriptionResult).Text; !errors.Is(err, want) || text != "accepted" {
				t.Fatalf("text=%q err=%v", text, err)
			}
		})
	}
}

func TestInterruptedResponseBodyClassification(t *testing.T) {
	for _, route := range []string{"stt", "chat", "tts"} {
		t.Run(route, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			if _, err := securityCall(ctx, interruptedClient("audio/wav", "{"), route, "", nil); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

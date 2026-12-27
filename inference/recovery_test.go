package inference_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/internal/testwait"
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
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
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
		var err error
		if r.Body != nil {
			_, err = io.Copy(io.Discard, r.Body)
			r.Body.Close()
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: interruptedBody{strings.NewReader(body), r.Context()}, Request: r}, err
	})})
}

func TestInterruptedFileStreamKeepsAcceptedText(t *testing.T) {
	const delta = "data: {\"type\":\"transcript.text.delta\",\"delta\":\"accepted\"}\n\n"
	for name, limit := range map[string]time.Duration{"deadline": 50 * time.Millisecond, "cancelled": time.Minute} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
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
		})
	}
}

func TestInterruptedResponseBodyClassification(t *testing.T) {
	for _, route := range []string{"stt", "chat", "tts", "models", "voices"} {
		t.Run(route, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				if _, err := securityCall(ctx, interruptedClient("audio/wav", "{"), route, "", nil); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("got %v", err)
				}
			})
		})
	}
}

func TestUnusableFileIsNotNetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"text":"unreachable"}`)
	}))
	defer server.Close()
	for name, reader := range map[string]io.Reader{
		"unreadable": io.MultiReader(strings.NewReader("RIFF"), iotest.ErrReader(io.ErrUnexpectedEOF)),
		"too short":  strings.NewReader("RIFF"),
		"too long":   strings.NewReader("RIFF and more than was promised"),
	} {
		t.Run(name, func(t *testing.T) {
			result, err := inference.New().TranscribeFile(t.Context(), inference.FileTranscriptionRequest{
				Endpoint: inference.Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true},
				Model:    "model", Filename: "audio.wav", Size: 8, Reader: reader,
			})
			if failure, ok := errors.AsType[*inference.Error](err); !ok || failure.Kind != inference.KindInvalidFile || result.Text != "" {
				t.Fatalf("got %q, %v", result.Text, err)
			}
		})
	}
}

func TestFileReadTimeoutWithoutCallerDeadline(t *testing.T) {
	// An HTTP client can time out before the caller's context expires.
	for _, route := range []string{"file", "sse"} {
		t.Run(route, func(t *testing.T) {
			client := inference.NewWithHTTPClient(&http.Client{Transport: securityTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					return nil, err
				}
				header := make(http.Header)
				if route == "sse" {
					header.Set("Content-Type", "text/event-stream")
				}
				body := io.NopCloser(iotest.ErrReader(context.DeadlineExceeded))
				return &http.Response{StatusCode: http.StatusOK, Header: header, Body: body, Request: r}, nil
			})})
			if _, err := securityCall(t.Context(), client, route, "", nil); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected a timeout, got %v", err)
			}
		})
	}
}

func TestCanceledFileStreamCannotReturnSuccess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const events = "data: {\"type\":\"transcript.text.delta\",\"delta\":\"preview\"}\n\ndata: {\"type\":\"transcript.text.done\",\"text\":\"final\"}\n\n"
	client := securityClient(t, http.StatusOK, http.Header{"Content-Type": {"text/event-stream"}}, events, nil)
	_, err := securityCall(ctx, client, "sse", "", func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation despite buffered final event, got %v", err)
	}
}

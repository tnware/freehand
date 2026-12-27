package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/pcm"
)

func TestOverflowCannotFinalizePrefix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			kind, _, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if kind == websocket.MessageText {
				t.Error("committed incomplete audio")
				return
			}
		}
	}))
	defer server.Close()
	limit, stop := context.WithTimeout(t.Context(), testwait.Limit)
	defer stop()
	ctx, cancel := context.WithCancelCause(limit)
	conn, _, err := websocket.Dial(ctx, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	s := &Session{conn: conn, ctx: ctx, cancel: cancel, pipe: pcm.NewFramePipe(), failed: make(chan struct{}), done: make(chan struct{})}
	// Start the consumer only after the pool fills, independent of network timing.
	if s.Input().WritePCM(make([]byte, 129*pcm.FrameBytes)) {
		t.Fatal("overflow accepted")
	}
	s.Input().Close()
	failures := 0
	s.run("", nil, func() { failures++ })
	result := s.Wait()
	if !errors.Is(result.Err, ErrAudioOverflow) || result.Text != "" || failures != 1 {
		t.Fatalf("result=%+v failures=%d", result, failures)
	}
	select {
	case <-s.Failed():
	default:
		t.Fatal("failure was not signaled")
	}
}

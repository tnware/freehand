package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

func TestOpenClassifiesFailures(t *testing.T) {
	refuse := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private", http.StatusUnauthorized)
	})
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	for _, tc := range []struct {
		name, kind string
		status     int
		ctx        context.Context
		change     func(*httptest.Server, *Options)
		is         error
	}{
		{name: "rejected key", kind: "http", status: http.StatusUnauthorized},
		{name: "no server", kind: "network", change: func(s *httptest.Server, _ *Options) { s.Close() }},
		{name: "canceled", kind: "cancelled", ctx: canceled, is: context.Canceled},
		{name: "expired", kind: "timeout", ctx: expired, is: context.DeadlineExceeded},
		{name: "settings", kind: "invalid_settings", change: func(_ *httptest.Server, o *Options) { o.Model = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(refuse)
			defer server.Close()
			cfg := fixtureConfig(server)
			if tc.change != nil {
				tc.change(server, &cfg)
			}
			ctx := tc.ctx
			if ctx == nil {
				ctx = t.Context()
			}
			_, err := Open(ctx, cfg, "fixture-key", nil)
			failure, ok := errors.AsType[*Error](err)
			if !ok || failure.Kind != tc.kind || failure.Status != tc.status || strings.Contains(err.Error(), "private") {
				t.Fatalf("got %#v", err)
			}
			for _, target := range []error{context.Canceled, context.DeadlineExceeded} {
				if errors.Is(err, target) != (target == tc.is) {
					t.Errorf("errors.Is(%v, %v) is wrong", err, target)
				}
			}
		})
	}
}

func TestSessionReportsFirstFailure(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, tc := range []struct {
		kind  string
		event string
	}{
		{kind: "response", event: `{"type":"error"}`},
		{kind: "malformed_response", event: `not JSON`},
		{kind: "response_too_large", event: strings.Repeat(" ", MaxTranscriptBytes+4097)},
		{kind: "cancelled"}, // Last, because it cancels the shared parent.
	} {
		t.Run(tc.kind, func(t *testing.T) {
			server := credentialFixture(t, modelprofile.Nemotron35, "fixture-key", func(ctx context.Context, conn *websocket.Conn) {
				if tc.event != "" {
					_ = conn.Write(ctx, websocket.MessageText, []byte(tc.event))
				}
				_, _, _ = conn.Read(ctx)
			})
			session, err := Open(parent, credentialFixtureConfig(server, modelprofile.Nemotron35, "fixture-key"), "fixture-key", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.event == "" {
				cancel()
			}
			<-session.Failed()
			// Capture may still be writing when the failure arrives.
			session.Input().WritePCM(make([]byte, pcm.FrameBytes))
			session.Input().Close()
			if result := session.Wait(); diagnosticKind(result.Err) != tc.kind || result.Text != "" {
				t.Fatalf("got %#v", result)
			}
		})
	}
}

// The session gives up on a server that never finishes by canceling its own
// context. That must not look like the caller canceled it.
func TestFinalizeTimeoutIsNotCancellation(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(context.DeadlineExceeded)
	if err := connectionFailure(ctx, ctx.Err(), "test"); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Fatalf("got %#v", err)
	}
}

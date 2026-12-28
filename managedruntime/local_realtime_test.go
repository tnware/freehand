package managedruntime_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/local"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/pcm"
	"go.tnw.sh/freehand/realtime"
)

// Exercise the public recording lifecycle through the manager. Protocol edge
// cases belong to realtime. Only the provider and peer are synthetic here.
func TestLocalRealtime(t *testing.T) {
	for _, tc := range []struct {
		provider managedruntime.ProviderID
		model    string
	}{
		{managedruntime.NeMoSpeechCPP, "nemotron-3.5"},
		{managedruntime.LlamaCPP, "voxtral-mini-realtime"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
			defer cancel()
			nemo := tc.provider == managedruntime.NeMoSpeechCPP
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					t.Error("unexpected credentials")
				}
				if nemo {
					if r.URL.Path != "/v1/audio/transcriptions/realtime" || r.URL.RawQuery != "" {
						t.Error("wrong NeMo route")
					}
				} else if r.URL.Path != "/v1/realtime" || r.URL.Query().Get("model") != "authoritative" {
					t.Error("missing live llama.cpp model")
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				send := func(event string) { _ = conn.Write(ctx, websocket.MessageText, []byte(event)) }
				send(`{"type":"session.created","session":{"model":"authoritative"}}`)
				_, b, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if nemo {
					var update struct{ Session struct{ Language string } }
					if json.Unmarshal(b, &update) != nil || update.Session.Language != "en-US" {
						t.Error("lost language hint")
					}
				}
				send(`{"type":"session.updated","session":{"audio":{"input":{"format":{"rate":16000}}}}}`)
				// Only the normal recording sends audio and commits a turn.
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
				send(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"fixture"}`)
				if nemo {
					send(`{"type":"input_audio_buffer.committed"}`)
				}
				_, _, _ = conn.Read(ctx)
			}))
			defer server.Close()
			f := managedruntime.LocalProviderFixture(t, tc.provider, server.URL+"/v1")
			o := local.Options{Directory: t.TempDir(), Provider: tc.provider, Model: tc.model, Realtime: true}
			if err := local.Install(ctx, o); err != nil {
				t.Fatal(err)
			}
			engine, err := local.Open(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			defer engine.Close()
			recording := local.RealtimeOptions{}
			if nemo {
				recording.Language = "en-US"
			}
			wait := func(s *realtime.Session) realtime.Result {
				t.Helper()
				s.Input().Close()
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-s.Done():
				}
				return s.Wait()
			}
			child, stop := context.WithCancel(ctx)
			defer stop()
			s, err := engine.OpenRealtime(child, recording, nil)
			if err != nil {
				t.Fatal(err)
			}
			stop()
			if wait(s).Err == nil {
				t.Fatal("cancelled recording succeeded")
			}
			s, err = engine.OpenRealtime(ctx, recording, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !s.Input().WritePCM(make([]byte, pcm.FrameBytes)) {
				t.Error("audio refused")
			}
			if result := wait(s); result.Err != nil || result.Text != "fixture" || f.Launches != 1 {
				t.Fatal("recording did not reuse the engine", result.Err)
			}
			s, err = engine.OpenRealtime(ctx, recording, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := engine.Close(); err != nil {
				t.Error(err)
			}
			select {
			case <-s.Failed():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if wait(s).Err == nil {
				t.Fatal("recording survived engine shutdown")
			}
			if _, err = engine.OpenRealtime(ctx, recording, nil); !errors.Is(err, managedruntime.ErrNotReady) {
				t.Fatal("closed engine accepted more work", err)
			}
		})
	}
}

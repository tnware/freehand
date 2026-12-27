package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
	"go.tnw.sh/freehand/realtime"
)

func TestRealtimeExample(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		send := func(event string) {
			if err := conn.Write(ctx, websocket.MessageText, []byte(event)); err != nil {
				t.Error(err)
			}
		}
		send(`{"type":"session.created","session":{"model":"selected"}}`)
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		send(`{"type":"session.updated"}`)
		kind, frame, err := conn.Read(ctx)
		if err != nil || kind != websocket.MessageBinary || len(frame) != pcm.FrameBytes || frame[0] != 7 || frame[2] != 0 {
			t.Error("expected a padded frame")
			return
		}
		if kind, _, err = conn.Read(ctx); err != nil || kind != websocket.MessageText {
			t.Error("expected commit")
			return
		}
		send(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"Hello."}`)
		send(`{"type":"input_audio_buffer.committed"}`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	defer cancel()
	cfg := realtime.Options{
		BaseURL: server.URL, AllowInsecureHTTP: true, AuthenticationMode: realtime.AuthenticationModeNone,
		CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.Nemotron35, Model: "selected",
	}
	text, err := transcribe(ctx, cfg, bytes.NewReader([]byte{7, 0}))
	if err != nil || text != "Hello." {
		t.Fatalf("got %q: %v", text, err)
	}
}

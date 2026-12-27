package realtime_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
	"go.tnw.sh/freehand/realtime"
)

// Record, finish, and wait. The same steps apply to every realtime server.
func ExampleOpen() {
	server := httptest.NewServer(http.HandlerFunc(serveNeMo))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	session, err := realtime.Open(ctx, realtime.Options{
		BaseURL:              server.URL + "/v1",
		AllowInsecureHTTP:    true,
		AuthenticationMode:   realtime.AuthenticationModeNone,
		CompatibilityProfile: compatibility.NeMoSpeechV1,
		ModelProfile:         modelprofile.Nemotron35,
		Model:                "nemotron",
	}, "", func(update realtime.Update) {
		// Each update replaces the text shown for the previous one.
		fmt.Printf("Final %q, preview %q\n", update.Final, update.Partial)
	})
	if err != nil {
		panic(err)
	}

	// Half a second of silence stands in for a microphone. A real capture loop
	// also stops when session.Failed closes or ctx is canceled.
	input := session.Input()
	for range 25 {
		if !input.WritePCM(make([]byte, pcm.FrameBytes)) {
			break
		}
	}
	// Always close the input before waiting, even if capture failed.
	input.Close()
	result := session.Wait()
	if result.Err != nil {
		panic(result.Err)
	}
	fmt.Println(result.Text)
	// Output:
	// Final "", preview "Good"
	// Final "Good morning.", preview ""
	// Good morning.
}

// serveNeMo is a local fixture for NeMo-Speech.cpp. It sends a preview, then
// the finished turn once the client commits its audio.
func serveNeMo(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	send := func(event string) { conn.Write(r.Context(), websocket.MessageText, []byte(event)) }

	send(`{"type":"session.created","session":{"model":"nemotron"}}`)
	if _, _, err := conn.Read(r.Context()); err != nil {
		return
	}
	send(`{"type":"session.updated"}`)
	send(`{"type":"conversation.item.input_audio_transcription.delta","delta":"Good"}`)
	for {
		kind, _, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		if kind == websocket.MessageText {
			break // Audio frames are binary. The commit is text.
		}
	}
	send(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"Good morning."}`)
	send(`{"type":"input_audio_buffer.committed"}`)
	conn.Read(r.Context())
}

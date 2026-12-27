package inference_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/pcm"
)

// Show text while the server works, then replace it with the final transcript.
func ExampleClient_TranscribeFile_streaming() {
	// A local fixture stands in for a server that streams transcript events.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"type":"transcript.text.delta","delta":"Good "}

data: {"type":"transcript.text.delta","delta":"morning"}

data: {"type":"transcript.text.done","text":"Good morning."}

`)
	}))
	defer server.Close()
	wav, err := pcm.PCM16WAV(make([]byte, pcm.SampleRate*2), pcm.SampleRate, 1)
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	result, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint: inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true},
		Model:    "my-model",
		Filename: "note.wav",
		Reader:   bytes.NewReader(wav),
		Size:     int64(len(wav)),
		Stream:   true,
		Callbacks: inference.FileTranscriptionCallbacks{
			Delta: func(text string) { fmt.Printf("Preview: %q\n", text) },
		},
	})
	if err != nil {
		// result.Text may hold partial text. Never treat it as complete.
		panic(err)
	}
	fmt.Println("Final:", result.Text)
	// Output:
	// Preview: "Good "
	// Preview: "morning"
	// Final: Good morning.
}

package inference_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/pcm"
)

// Synthesize a phrase into a complete WAV that is ready to save or play.
func ExampleClient_SynthesizeSpeech() {
	// A local fixture returns one second of silence in place of speech.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		wav, err := pcm.PCM16WAV(make([]byte, 24000*2), 24000, 1)
		if err != nil {
			panic(err)
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	wav, err := client.SynthesizeSpeech(ctx, inference.SpeechRequest{
		Endpoint: inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true},
		Model:    "my-model",
		Voice:    "my-voice",
		Input:    "Welcome to Freehand.",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(len(wav), "bytes of WAV audio")
	// Output: 48044 bytes of WAV audio
}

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

func ExampleClient_TranscribeWAV() {
	// A local fixture stands in for a selected speech server.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.FormValue("model") != "fixture" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"text":"Hello."}`)
	}))
	defer server.Close()
	endpoint := inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true}
	wav, err := pcm.PCM16WAV(make([]byte, pcm.FrameBytes), pcm.SampleRate, 1)
	if err != nil {
		panic(err)
	}
	client := inference.New()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := client.TranscribeWAV(ctx, endpoint, "fixture", wav)
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Text)
	// Output: Hello.
}

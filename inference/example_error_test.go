package inference_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/pcm"
)

// Decide what to tell the user without exposing the server's response.
func ExampleError() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private server details", http.StatusUnauthorized)
	}))
	defer server.Close()
	wav, err := pcm.PCM16WAV(make([]byte, pcm.FrameBytes), pcm.SampleRate, 1)
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	endpoint := inference.Endpoint{BaseURL: server.URL + "/v1", APIKey: "expired", AllowInsecureHTTP: true}
	_, err = client.TranscribeWAV(ctx, endpoint, "my-model", wav)

	failure, ok := errors.AsType[*inference.Error](err)
	switch {
	case err == nil:
		fmt.Println("Done")
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Println("The server took too long.")
	case ok && failure.Status == http.StatusUnauthorized:
		fmt.Println("Check your API key.")
	default:
		fmt.Println(err)
	}
	// Output: Check your API key.
}

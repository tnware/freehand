package inference_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/modelprofile"
)

// Clean up a transcript with S1-mini and keep the original if that fails.
func ExampleClient_ChatCompletion() {
	// A local fixture stands in for llama.cpp with S1-mini loaded.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"choices":[{"message":{"content":"Please send the notes to Sam."}}]}`)
	}))
	defer server.Close()

	raw := "um please send the notes to sam"
	system, user, err := modelprofile.BuildS1MiniPrompts(raw, modelprofile.S1MiniOptions{
		Styling: "semi-formal", Structure: "prose", Context: "general",
	})
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	result, err := client.ChatCompletion(ctx, inference.ChatRequest{
		Endpoint:             inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true},
		CompatibilityProfile: compatibility.LlamaCPP,
		ModelProfile:         modelprofile.S1Mini,
		Model:                "s1-mini",
		Options:              compatibility.CleanupOptions{DisableReasoning: true},
		SystemPrompt:         system,
		UserPrompt:           user,
	})
	text := raw
	if err == nil && result.Text != "" {
		text = result.Text
	}
	fmt.Println(text)
	// Output: Please send the notes to Sam.
}

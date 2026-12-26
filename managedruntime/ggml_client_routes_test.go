package managedruntime_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/modelprofile"
)

func TestManagedGGMLProductionClientRoutes(t *testing.T) {
	t.Run("llama cleanup", func(t *testing.T) {
		managedruntime.WithGGMLEndpointFixture(t, managedruntime.LlamaCPP, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" {
				t.Errorf("wrong route %s %s", r.Method, r.URL.Path)
				http.NotFound(w, r)
				return
			}
			var body struct {
				Model           string
				ReasoningEffort string `json:"reasoning_effort"`
				Temperature     float64
				Messages        []struct{ Content string }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Model != "s1-mini" || body.ReasoningEffort != "none" || body.Temperature != 0 || len(body.Messages) != 2 || body.Messages[0].Content != modelprofile.S1MiniSystemInstruction {
				t.Errorf("wrong S1 request: %+v", body)
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("managed credentials")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"choices":[{"message":{"content":"Clean words."},"finish_reason":"stop"}]}`))
		}), func(ep managedruntime.FixtureEndpoint) {
			system, user, err := modelprofile.BuildS1MiniPrompts("raw words", modelprofile.S1MiniOptions{
				Styling: "semi-casual", Structure: "prose", Context: "general",
			})
			if err != nil {
				t.Fatal(err)
			}
			contract, err := modelprofile.Resolve(modelprofile.S1Mini, compatibility.LlamaCPP, compatibility.PostProcessing)
			if err != nil {
				t.Fatal(err)
			}
			options := compatibility.CleanupOptions{
				DisableReasoning: contract.ReasoningOffRequired && contract.Capabilities.CleanupDisableReasoning,
			}
			clientCleanupOptions := options
			clientModelProfile := modelprofile.S1Mini
			clientCompatibilityProfile := compatibility.LlamaCPP
			client := inference.New()
			got, err := client.ChatCompletion(t.Context(), inference.ChatRequest{Endpoint: inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: ep.Model, SystemPrompt: system, UserPrompt: user, CompatibilityProfile: clientCompatibilityProfile, ModelProfile: clientModelProfile, Options: clientCleanupOptions})
			if err != nil || got.Text != "Clean words." {
				t.Fatalf("cleanup: %+v %v", got, err)
			}
		})
	})
	t.Run("whisper completed microphone and files", func(t *testing.T) {
		managedruntime.WithGGMLEndpointFixture(t, managedruntime.WhisperCPP, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/inference" || r.Method != "POST" {
				t.Errorf("wrong route %s %s", r.Method, r.URL.Path)
				http.NotFound(w, r)
				return
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			if r.FormValue("response_format") != "json" {
				t.Error("not native whisper JSON")
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("managed credentials")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"text":"fixture transcript"}`))
		}), func(ep managedruntime.FixtureEndpoint) {
			cModelProfile := modelprofile.Generic
			cCompatibilityProfile := compatibility.WhisperCPP
			c := inference.New()
			got, err := c.Transcribe(t.Context(), inference.TranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: ep.Model, Language: "", WAV: []byte("fixture"), CompatibilityProfile: cCompatibilityProfile, ModelProfile: cModelProfile})
			if err != nil || got.Text != "fixture transcript" {
				t.Fatalf("microphone: %+v %v", got, err)
			}
			got, err = c.TranscribeFile(t.Context(), inference.FileTranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: ep.Model, Language: "", Filename: "fixture.wav", Size: 7, Reader: bytes.NewBufferString("fixture"), Stream: false, Callbacks: inference.FileTranscriptionCallbacks{}, CompatibilityProfile: cCompatibilityProfile, ModelProfile: cModelProfile})
			if err != nil || got.Text != "fixture transcript" {
				t.Fatalf("file: %+v %v", got, err)
			}
		})
	})
}

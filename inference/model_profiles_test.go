package inference

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"go.tnw.sh/freehand/modelprofile"
)

type modelProfileTransport struct{ calls int }

func (r *modelProfileTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	panic("invalid profile reached network")
}

func TestWrongRoleModelProfilesFailBeforeAnyRequest(t *testing.T) {
	transport := &modelProfileTransport{}
	base := NewWithHTTPClient(&http.Client{Transport: transport})
	clientModelProfile := modelprofile.S1Mini
	client := base
	if _, err := client.Transcribe(context.Background(), TranscriptionRequest{Endpoint: Endpoint{BaseURL: "https://example.invalid", AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: "model", Language: "", WAV: []byte("audio"), ModelProfile: clientModelProfile}); err == nil {
		t.Fatal("accepted cleanup profile for microphone")
	}
	if _, err := client.TranscribeFile(context.Background(), FileTranscriptionRequest{Endpoint: Endpoint{BaseURL: "https://example.invalid", AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: "model", Language: "", Filename: "sample.wav", Size: 5, Reader: strings.NewReader("audio"), Stream: true, Callbacks: FileTranscriptionCallbacks{}, ModelProfile: clientModelProfile}); err == nil {
		t.Fatal("accepted cleanup profile for files")
	}
	if _, err := base.SynthesizeSpeech(context.Background(), SpeechRequest{Endpoint: Endpoint{BaseURL: "https://example.invalid", AllowInsecureHTTP: true, APIKey: "", Headers: nil}, ModelProfile: modelprofile.S1Mini, Speed: 1}); err == nil {
		t.Fatal("accepted cleanup profile for speech")
	}
	if _, err := base.ChatCompletion(context.Background(), ChatRequest{Endpoint: Endpoint{BaseURL: "https://example.invalid", AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: "model", SystemPrompt: "system", UserPrompt: "text", ModelProfile: "future"}); err == nil {
		t.Fatal("accepted unknown cleanup profile")
	}
	if transport.calls != 0 {
		t.Fatal("unqualified request reached network")
	}
}

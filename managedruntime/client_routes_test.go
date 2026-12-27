package managedruntime_test

import (
	"bytes"
	"context"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/realtime"
)

// Exercise the production adapter's published URL with the production clients.
// The fixture implements NeMo's versioned routes; no real model is loaded.
func TestManagedEndpointReachesSpeechClients(t *testing.T) {
	managedruntime.WithManagedEndpointFixture(t, func(ep managedruntime.FixtureEndpoint) {
		for _, profile := range []modelprofile.ID{modelprofile.ParakeetTDT, modelprofile.Nemotron35} {
			t.Run(string(profile), func(t *testing.T) {
				clientModelProfile := profile
				clientCompatibilityProfile := compatibility.NeMoSpeechV1
				client := inference.New()
				t.Run("completed microphone", func(t *testing.T) {
					ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
					defer cancel()
					result, err := client.Transcribe(ctx, inference.TranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: ep.Model, Language: "", WAV: []byte("fixture"), CompatibilityProfile: clientCompatibilityProfile, ModelProfile: clientModelProfile})
					if err != nil || result.Text != "fixture transcript" {
						t.Fatalf("managed microphone request: result=%+v error=%v", result, err)
					}
				})
				t.Run("audio file", func(t *testing.T) {
					ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
					defer cancel()
					wav := []byte("fixture")
					result, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: ep.Model, Language: "", Filename: "fixture.wav", Size: int64(len(wav)), Reader: bytes.NewReader(wav), Stream: false, Callbacks: inference.FileTranscriptionCallbacks{}, CompatibilityProfile: clientCompatibilityProfile, ModelProfile: clientModelProfile})
					if err != nil || result.Text != "fixture transcript" {
						t.Fatalf("managed file request: result=%+v error=%v", result, err)
					}
				})
			})
		}
		t.Run("realtime handshake", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
			defer cancel()
			cfg := realtime.Options{
				BaseURL:              ep.BaseURL,
				Language:             "auto",
				Model:                ep.Model,
				ModelProfile:         modelprofile.ID(ep.Profile),
				CompatibilityProfile: compatibility.NeMoSpeechV1,
				AuthenticationMode:   realtime.AuthenticationModeNone,
				AllowInsecureHTTP:    true,
			}
			session, err := realtime.Open(ctx, cfg, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			session.AbortBeforeCapture()
		})
	})
}

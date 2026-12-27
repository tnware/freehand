package inference

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.tnw.sh/freehand/pcm"
)

func TestSynthesizeSpeechUsesOpenAICompatibleWAVRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("request = %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body struct {
			Model          string  `json:"model"`
			Input          string  `json:"input"`
			Voice          string  `json:"voice"`
			ResponseFormat string  `json:"response_format"`
			Speed          float64 `json:"speed"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "tts-model" || body.Input != "hello" || body.Voice != "voice-id" || body.ResponseFormat != "wav" || body.Speed != 1.25 {
			t.Fatalf("body = %#v", body)
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(fixtureWAV(t))
	}))
	defer server.Close()

	client := New()
	result, err := client.SynthesizeSpeech(context.Background(), SpeechRequest{Endpoint: Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true, APIKey: "secret", Headers: nil}, Model: "tts-model", Voice: "voice-id", Input: "hello", Speed: 1.25})
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != string(fixtureWAV(t)) {
		t.Fatalf("result = %q", result)
	}
}

func TestSynthesizeSpeechDoesNotReflectProviderErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("sensitive provider detail"))
	}))
	defer server.Close()

	_, err := New().SynthesizeSpeech(context.Background(), SpeechRequest{Endpoint: Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}})
	if err == nil || err.Error() != "http (400): speech generation request failed" {
		t.Fatalf("error = %v", err)
	}
}

func fixtureWAV(t *testing.T) []byte {
	t.Helper()
	wav, err := pcm.PCM16WAV([]byte{1, 2, 3, 4}, 24000, 1)
	if err != nil {
		t.Error(err)
	}
	return wav
}

func TestSpeechRejectsInvalidOutputAndSpeed(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		data       []byte
	}{
		{"compressed", "audio/mpeg", []byte("ID3")},
		{"malformed", "audio/wav", []byte("RIFFaudio")},
		{"truncated", "application/octet-stream", fixtureWAV(t)[:44]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.mime)
				w.Write(tc.data)
			}))
			defer server.Close()
			c := New()
			defer c.CloseIdleConnections()
			b, err := c.SynthesizeSpeech(t.Context(), SpeechRequest{Endpoint: Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true}, Model: "tts", Voice: "voice", Input: "hi"})
			if failure, ok := errors.AsType[*Error](err); !ok || failure.Kind != "unexpected_response" || b != nil {
				t.Fatalf("audio=%q err=%v", b, err)
			}
		})
	}
	c := New()
	defer c.CloseIdleConnections()
	for _, speed := range []float64{-1, math.Inf(1), math.NaN()} {
		_, err := c.SynthesizeSpeech(t.Context(), SpeechRequest{Endpoint: Endpoint{BaseURL: "https://example.invalid"}, Speed: speed})
		if failure, ok := errors.AsType[*Error](err); !ok || failure.Kind != "invalid_settings" {
			t.Fatalf("speed %g: %v", speed, err)
		}
	}
}

package inference

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.tnw.sh/freehand/compatibility"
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

	_, err := New().SynthesizeSpeech(context.Background(), SpeechRequest{Endpoint: Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: "tts-model", Input: "hello"})
	failure, ok := errors.AsType[*Error](err)
	if !ok || failure.Kind != KindHTTP || failure.Status != http.StatusBadRequest || strings.Contains(err.Error(), "sensitive") {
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

// Kokoro-FastAPI through v0.9.2 and Speaches v0.9 pre-releases send WAVs with
// the size placeholders FFmpeg writes when its output cannot seek.
func TestSpeechResolvesStreamedWAVSizes(t *testing.T) {
	const unknown = "\xff\xff\xff\xff"
	const format = "WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\xc0\x5d\x00\x00\x80\xbb\x00\x00\x02\x00\x10\x00"
	const info = "LIST\x1a\x00\x00\x00INFOISFT\x0e\x00\x00\x00Lavf62.12.101\x00"
	const streamed = "RIFF" + unknown + format + info + "data" + unknown
	const complete = "RIFF\x4a\x00\x00\x00" + format + info + "data\x04\x00\x00\x00" + "\x01\x02\x03\x04"
	for _, tc := range []struct{ name, body, want string }{
		{"complete audio", streamed + "\x01\x02\x03\x04", complete},
		{"partial sample", streamed + "\x01\x02\x03", ""},
		{"no samples", streamed, ""},
		{"no data chunk", "RIFF" + unknown + format + info, ""},
		{"truncated header", "RIFF" + unknown + format + "LIST\x1a\x00\x00\x00INFO", ""},
		{"declared data size", "RIFF" + unknown + format + "data\x08\x00\x00\x00\x01\x02\x03\x04", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "audio/wav")
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			c := New()
			defer c.CloseIdleConnections()
			audio, err := c.SynthesizeSpeech(t.Context(), SpeechRequest{Endpoint: Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true}, CompatibilityProfile: compatibility.KokoroFastAPI, Model: "kokoro", Voice: "voice", Input: "hi"})
			if string(audio) != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("audio=%q err=%v", audio, err)
			}
		})
	}
}

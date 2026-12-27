package inference_test

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
)

func TestRequestAdmissionPrecedesTransportAndAudioRead(t *testing.T) {
	cases := []struct {
		name     string
		endpoint inference.Endpoint
	}{
		{"http requires consent", inference.Endpoint{BaseURL: "http://inference.invalid/v1"}},
		{"URL credentials", inference.Endpoint{BaseURL: "https://private@inference.invalid/v1"}},
		{"URL query", inference.Endpoint{BaseURL: securityBase + "?private=value"}},
		{"wrong scheme", inference.Endpoint{BaseURL: "file://inference.invalid/v1"}},
		// HTTP drops the space, so the reflection check would miss the real key.
		{"bearer trailing space", inference.Endpoint{BaseURL: securityBase, APIKey: "private "}},
		{"bearer newline", inference.Endpoint{BaseURL: securityBase, APIKey: "private\nvalue"}},
		{"authorization override", inference.Endpoint{BaseURL: securityBase, APIKey: securityKey, Headers: map[string]string{"Authorization": "Bearer private"}}},
		{"secret custom header", inference.Endpoint{BaseURL: securityBase, Headers: map[string]string{"X-API-Key": "private"}}},
		{"response negotiation", inference.Endpoint{BaseURL: securityBase, Headers: map[string]string{"aCCePt": "application/json"}}},
		{"protocol override", inference.Endpoint{BaseURL: securityBase, Headers: map[string]string{"Content-Type": "private"}}},
		{"duplicate custom header", inference.Endpoint{BaseURL: securityBase, Headers: map[string]string{"X-Tenant": "one", "x-tenant": "two"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := inference.NewWithHTTPClient(&http.Client{Transport: securityTransport(func(*http.Request) (*http.Response, error) {
				t.Error("invalid endpoint reached transport")
				return nil, io.EOF
			})})
			check := func(err error) {
				t.Helper()
				failure, ok := errors.AsType[*inference.Error](err)
				if !ok || failure.Kind != "invalid_settings" || strings.Contains(err.Error(), "private") {
					t.Errorf("request admission error = %v", err)
				}
			}
			_, err := client.Transcribe(t.Context(), inference.TranscriptionRequest{Endpoint: tc.endpoint, Model: "fixture", WAV: []byte("RIFF")})
			check(err)
			_, err = client.TranscribeFile(t.Context(), inference.FileTranscriptionRequest{Endpoint: tc.endpoint, Model: "fixture", Filename: "fixture.wav", Size: 4, Reader: admissionReader{t}})
			check(err)
			_, err = client.ChatCompletion(t.Context(), inference.ChatRequest{Endpoint: tc.endpoint, Model: "fixture", SystemPrompt: "instruction", UserPrompt: "text"})
			check(err)
			_, err = client.SynthesizeSpeech(t.Context(), inference.SpeechRequest{Endpoint: tc.endpoint, Model: "fixture", Voice: "voice", Input: "text", Speed: 1})
			check(err)
			if result := client.TestMetadata(t.Context(), inference.MetadataRequest{Endpoint: tc.endpoint}); result.ErrorKind != "invalid_settings" {
				t.Error("metadata accepted invalid endpoint")
			}
			if result := client.TestProfileMetadata(t.Context(), inference.ProfileMetadataRequest{Endpoint: tc.endpoint, CompatibilityProfile: compatibility.NeMoSpeechV1}); result.ErrorKind != "invalid_settings" {
				t.Error("profile metadata accepted invalid endpoint")
			}
			if result := client.ListVoices(t.Context(), inference.VoicesRequest{Endpoint: tc.endpoint, CompatibilityProfile: compatibility.KokoroFastAPI}); result.ErrorKind != "invalid_settings" {
				t.Error("voices accepted invalid endpoint")
			}
		})
	}
}

func TestMissingInputPrecedesTransport(t *testing.T) {
	client := inference.NewWithHTTPClient(&http.Client{Transport: securityTransport(func(*http.Request) (*http.Response, error) {
		t.Error("incomplete request reached transport")
		return nil, io.EOF
	})})
	endpoint := inference.Endpoint{BaseURL: securityBase}
	cases := []struct {
		name, kind string
		send       func() error
	}{
		{"empty recording", "invalid_file", func() error {
			_, err := client.Transcribe(t.Context(), inference.TranscriptionRequest{Endpoint: endpoint, Model: "fixture"})
			return err
		}},
		{"chat without model", "invalid_settings", func() error {
			_, err := client.ChatCompletion(t.Context(), inference.ChatRequest{Endpoint: endpoint, Model: " ", UserPrompt: "text"})
			return err
		}},
		{"speech without model", "invalid_settings", func() error {
			_, err := client.SynthesizeSpeech(t.Context(), inference.SpeechRequest{Endpoint: endpoint, Voice: "voice", Input: "text"})
			return err
		}},
		{"speech without text", "invalid_settings", func() error {
			_, err := client.SynthesizeSpeech(t.Context(), inference.SpeechRequest{Endpoint: endpoint, Model: "fixture", Voice: "voice", Input: " \n"})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if failure, ok := errors.AsType[*inference.Error](tc.send()); !ok || failure.Kind != tc.kind {
				t.Errorf("error = %v, want kind %q", failure, tc.kind)
			}
		})
	}
}

type admissionReader struct{ t *testing.T }

func (r admissionReader) Read([]byte) (int, error) {
	r.t.Error("invalid endpoint consumed audio")
	return 0, io.EOF
}

func TestInjectedClientConfigurationIsSnapshottedAndCannotRedirect(t *testing.T) {
	calls := 0
	source := &http.Client{
		Transport: securityTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls != 1 || r.URL.String() != securityBase+"/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer "+securityKey {
				t.Error("unexpected credential route")
			}
			return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}),
		CheckRedirect: func(*http.Request, []*http.Request) error { t.Error("caller redirect policy was used"); return nil },
	}
	client := inference.NewWithHTTPClient(source)
	source.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
		t.Error("later client mutation changed active configuration")
		return nil, io.EOF
	})
	_, err := client.Transcribe(t.Context(), inference.TranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: securityBase, APIKey: securityKey}, Model: "fixture", WAV: []byte("RIFF")})
	failure, ok := errors.AsType[*inference.Error](err)
	if !ok || failure.Status != http.StatusTemporaryRedirect || calls != 1 {
		t.Fatalf("redirect result = %v, calls=%d", err, calls)
	}
}

func TestProfileMetadataKeepsOneHeaderSnapshotAcrossProbes(t *testing.T) {
	headers := map[string]string{"X-Tenant": "captured"}
	calls := 0
	client := inference.NewWithHTTPClient(&http.Client{Transport: securityTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("X-Tenant") != "captured" {
			t.Error("metadata mixed endpoint snapshots")
		}
		headers["X-Tenant"] = "later"
		body := `{"data":[{"id":"fixture","capability":"transcription"}]}`
		if calls == 2 {
			body = `{"version":"fixture"}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})})
	result := client.TestProfileMetadata(t.Context(), inference.ProfileMetadataRequest{Endpoint: inference.Endpoint{BaseURL: securityBase, Headers: headers}, CompatibilityProfile: compatibility.NeMoSpeechV1, Role: compatibility.Transcription, Model: "fixture"})
	if result.ErrorKind != "" || calls != 2 || result.ServerVersion != "fixture" {
		t.Fatalf("metadata result=%+v calls=%d", result, calls)
	}
}

func TestEndpointSerializationOmitsCredentialsAndHeaders(t *testing.T) {
	endpoint := inference.Endpoint{BaseURL: securityBase, APIKey: securityKey, Headers: map[string]string{"X-Tenant": "private-header"}}
	data, err := json.Marshal(inference.ChatRequest{Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), securityKey) || strings.Contains(string(data), "private-header") {
		t.Fatal("serialized request exposed private transport values")
	}
}

package realtime

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func validOptions() Options {
	return Options{
		BaseURL: "https://inference.example/v1", AuthenticationMode: AuthenticationModeNone,
		CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.Nemotron35,
		Model: "fixture-model", Language: "auto",
	}
}

func TestInvalidOptionsNeverReachTransport(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Options)
		key    string
	}{
		{name: "empty endpoint", change: func(o *Options) { o.BaseURL = "" }},
		{name: "unapproved HTTP", change: func(o *Options) { o.BaseURL = "http://inference.example/v1" }},
		{name: "unsupported scheme", change: func(o *Options) { o.BaseURL = "file://inference.example/v1" }},
		{name: "userinfo", change: func(o *Options) { o.BaseURL = "https://secret@inference.example/v1" }},
		{name: "query", change: func(o *Options) { o.BaseURL += "?secret=value" }},
		{name: "empty query", change: func(o *Options) { o.BaseURL += "?" }},
		{name: "fragment", change: func(o *Options) { o.BaseURL += "#secret" }},
		{name: "oversize endpoint", change: func(o *Options) { o.BaseURL += strings.Repeat("x", 2048) }},
		{name: "unknown authentication", change: func(o *Options) { o.AuthenticationMode = "automatic" }},
		{name: "missing credential", change: func(o *Options) { o.AuthenticationMode = AuthenticationModeAPIKey }},
		{name: "credential newline", change: func(o *Options) { o.AuthenticationMode = AuthenticationModeAPIKey }, key: "private\r\nheader"},
		{name: "oversize credential", change: func(o *Options) { o.AuthenticationMode = AuthenticationModeAPIKey }, key: strings.Repeat("x", 4097)},
		{name: "empty model", change: func(o *Options) { o.Model = " " }},
		{name: "oversize model", change: func(o *Options) { o.Model = strings.Repeat("x", 201) }},
		{name: "control in model", change: func(o *Options) { o.Model = "model\n" }},
		{name: "reserved authorization", change: func(o *Options) { o.Headers = map[string]string{"Authorization": "private"} }},
		{name: "secret header", change: func(o *Options) { o.Headers = map[string]string{"X-Api-Key": "private"} }},
		{name: "upgrade header", change: func(o *Options) { o.Headers = map[string]string{"Sec-WebSocket-Key": "private"} }},
		{name: "newline header", change: func(o *Options) { o.Headers = map[string]string{"X-Label": "private\n"} }},
		{name: "duplicate header", change: func(o *Options) { o.Headers = map[string]string{"X-Label": "one", "x-label": "two"} }},
		{name: "oversize header", change: func(o *Options) { o.Headers = map[string]string{"X-Label": strings.Repeat("x", 4097)} }},
		{name: "generic profile", change: func(o *Options) { o.ModelProfile = modelprofile.Generic }},
		{name: "wrong backend", change: func(o *Options) { o.CompatibilityProfile = compatibility.VLLM }},
		{name: "invalid language", change: func(o *Options) { o.Language = "unsupported" }},
		{name: "untrained locale", change: func(o *Options) { o.Language = "sr-RS" }},
		{name: "invalid vocabulary", change: func(o *Options) { o.Nemotron.Vocabulary = strings.Repeat("x", 129) }},
		{name: "invalid boost", change: func(o *Options) { o.Nemotron.Boost = math.NaN() }},
		{name: "unsupported options", change: func(o *Options) { o.TranscriptionOptions.Prompt = "private" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validOptions()
			tc.change(&cfg)
			client := NewWithHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Error("invalid request reached transport")
				return nil, errors.New("unexpected transport")
			})})
			if _, err := client.Open(t.Context(), cfg, tc.key, nil); err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal("invalid request was accepted or reflected sensitive content")
			}
		})
	}
}

func TestInjectedTransportCannotRedirectCredentials(t *testing.T) {
	var calls atomic.Int32
	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if calls.Add(1) != 1 || r.URL.Host != "inference.example" || r.URL.Path != "/v1/audio/transcriptions/realtime" || r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("X-Deployment") != "fixture" {
				t.Error("unexpected request or redirect reached transport")
			}
			return &http.Response{StatusCode: http.StatusTemporaryRedirect, Status: "307 Temporary Redirect", Header: http.Header{"Location": []string{"https://other.example/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}),
		CheckRedirect: func(*http.Request, []*http.Request) error { t.Error("caller redirect handler used"); return nil },
	}
	cfg := validOptions()
	cfg.AuthenticationMode = AuthenticationModeAPIKey
	cfg.Headers = map[string]string{"X-Deployment": "fixture"}
	if _, err := NewWithHTTPClient(httpClient).Open(t.Context(), cfg, "fixture-key", nil); err == nil {
		t.Fatal("redirect accepted")
	}
	if calls.Load() != 1 || httpClient.CheckRedirect == nil || len(cfg.Headers) != 1 {
		t.Fatal("client or caller headers modified")
	}
}

func TestUnauthenticatedRequestDoesNotRetainUnusedCredential(t *testing.T) {
	server := credentialFixture(t, modelprofile.Nemotron35, "", func(ctx context.Context, conn *websocket.Conn) {
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"unused-key"}`))
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"input_audio_buffer.committed"}`))
	})
	cfg := credentialFixtureConfig(server, modelprofile.Nemotron35, "")
	session, err := Open(t.Context(), cfg, "unused-key", nil)
	if err != nil {
		t.Fatal(err)
	}
	session.Input().Close()
	result := session.Wait()
	if result.Err != nil || result.Text != "unused-key" {
		t.Fatal("unused credential affected unauthenticated result")
	}
}

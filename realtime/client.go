package realtime

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"path"
	"time"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/pcm"
)

// Open starts a session using the default HTTP transport. It has the same
// lifecycle and callback requirements as [Client.Open].
func Open(parent context.Context, cfg Options, key string, publish func(Update)) (*Session, error) {
	return NewWithHTTPClient(nil).Open(parent, cfg, key, publish)
}

// Client uses a snapshot of HTTP client settings for WebSocket upgrades.
// Construct it with [NewWithHTTPClient]. The caller owns the transport.
type Client struct{ http *http.Client }

// NewWithHTTPClient snapshots client configuration and always denies redirects.
// Nil selects the standard HTTP transport. A supplied transport remains shared.
func NewWithHTTPClient(client *http.Client) *Client {
	if client == nil {
		client = &http.Client{}
	}
	return &Client{http: httptransport.SnapshotClient(client)}
}

// Open validates cfg, connects, and sends the session configuration. NeMo and
// llama.cpp acknowledge configuration before Open returns. vLLM can report a model
// error later through [Session.Failed]. The key is sent only in the upgrade
// header when cfg selects [AuthenticationModeAPIKey].
//
// If publish is non-nil, it runs synchronously in the response reader and
// must return promptly. It must never wait for the session to finish.
// Canceling parent stops network work. The caller must still stop capture
// and close [Session.Input] before waiting for the result.
//
// A failure is an [Error]. Check its Status for a refused connection, such as
// 401 for a rejected key.
func (c *Client) Open(parent context.Context, cfg Options, key string, publish func(Update)) (*Session, error) {
	if err := cfg.Validate(key); err != nil {
		return nil, err
	}
	// Each request owns its headers; later option changes do not affect it.
	cfg.Headers = maps.Clone(cfg.Headers)
	if cfg.AuthenticationMode == AuthenticationModeNone {
		key = ""
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Host == "" {
		return nil, &Error{Kind: KindInvalidSettings, Message: "invalid realtime endpoint"}
	}
	contract, err := compatibility.Resolve(cfg.CompatibilityProfile, compatibility.Realtime)
	if err != nil {
		return nil, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	u.Path = path.Join(u.Path, contract.Path)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	headers := http.Header{}
	for name, value := range cfg.Headers {
		headers.Set(name, value)
	}
	if cfg.AuthenticationMode == AuthenticationModeAPIKey {
		headers.Set("Authorization", "Bearer "+key)
	}
	if cfg.CompatibilityProfile == compatibility.LlamaCPP {
		// A server with several models picks one from the query.
		u.RawQuery = url.Values{"model": {cfg.Model}}.Encode()
	}
	ctx, cancel := context.WithCancelCause(parent)
	setup, stopSetup := context.WithTimeout(ctx, 10*time.Second)
	defer stopSetup()
	conn, response, err := websocket.Dial(setup, u.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: headers})
	headers.Del("Authorization")
	if err != nil {
		failure := connectionFailure(setup, err, "could not connect to the realtime server")
		cancel(nil)
		if response != nil {
			if response.Body != nil {
				_ = response.Body.Close()
			}
			// The server answered. Report why without exposing its response.
			if response.StatusCode == http.StatusSwitchingProtocols {
				failure = &Error{Kind: KindUnexpectedResponse, Message: "the server did not accept a WebSocket connection"}
			} else {
				failure = &Error{Kind: KindHTTP, Status: response.StatusCode, Message: "the realtime server refused the connection"}
			}
		}
		return nil, failure
	}
	conn.SetReadLimit(MaxTranscriptBytes + 4096)
	fail := func(err error) (*Session, error) {
		cancel(nil)
		_ = conn.CloseNow()
		return nil, err
	}
	created, err := readEvent(setup, conn)
	if err != nil {
		return fail(err)
	}
	if created.Type != "session.created" {
		return fail(&Error{Kind: KindUnexpectedResponse, Message: "realtime server configuration was not accepted"})
	}
	s := &Session{conn: conn, ctx: ctx, cancel: cancel, pipe: pcm.NewFramePipe(), failed: make(chan struct{}), done: make(chan struct{})}
	if cfg.CompatibilityProfile == compatibility.VLLM {
		if err := configureVLLM(setup, conn, cfg.Model); err != nil {
			return fail(err)
		}
		s.backend = compatibility.VLLM
		s.modelProfile = cfg.ModelProfile
	} else if cfg.CompatibilityProfile == compatibility.LlamaCPP {
		if err := configureLlama(setup, conn); err != nil {
			return fail(err)
		}
		s.backend = compatibility.LlamaCPP
	} else if err := configureNeMo(setup, conn, cfg, created); err != nil {
		return fail(err)
	}
	go s.run(key, publish, cfg.OnFailure)
	return s, nil
}

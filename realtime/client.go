package realtime

import (
	"context"
	"errors"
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

// Open admits the exact selected contract and completes configuration before
// microphone capture starts. Credentials travel only in the upgrade header.
func Open(parent context.Context, cfg Options, key string, publish func(Update)) (*Session, error) {
	return NewWithHTTPClient(nil).Open(parent, cfg, key, publish)
}

// Client owns an immutable HTTP-client snapshot for WebSocket upgrades.
// Construct with NewWithHTTPClient; callers retain ownership of its transport.
type Client struct{ http *http.Client }

// NewWithHTTPClient snapshots client configuration and always denies redirects.
// Nil selects the standard HTTP transport. A supplied transport remains shared.
func NewWithHTTPClient(client *http.Client) *Client {
	if client == nil {
		client = &http.Client{}
	}
	return &Client{http: httptransport.SnapshotClient(client)}
}

// Open validates and snapshots one selected realtime request before connecting.
// Publish runs synchronously in the response reader and must return promptly.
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
		return nil, errors.New("invalid realtime endpoint")
	}
	contract, err := compatibility.Resolve(cfg.CompatibilityProfile, compatibility.Realtime)
	if err != nil {
		return nil, err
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
	ctx, cancel := context.WithCancel(parent)
	setup, stopSetup := context.WithTimeout(ctx, 10*time.Second)
	defer stopSetup()
	conn, response, err := websocket.Dial(setup, u.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: headers})
	headers.Del("Authorization")
	if err != nil {
		cancel()
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, errors.New("could not connect to the realtime server")
	}
	conn.SetReadLimit(MaxTranscriptBytes + 4096)
	fail := func(err error) (*Session, error) {
		cancel()
		_ = conn.CloseNow()
		return nil, err
	}
	created, err := readEvent(setup, conn)
	if err != nil || created.Type != "session.created" {
		return fail(errors.New("realtime server configuration was not accepted"))
	}
	s := &Session{conn: conn, ctx: ctx, cancel: cancel, pipe: pcm.NewFramePipe(), failed: make(chan struct{}), done: make(chan struct{})}
	if cfg.CompatibilityProfile == compatibility.VLLM {
		if err := configureVLLM(setup, conn, cfg.Model); err != nil {
			return fail(err)
		}
		s.backend = compatibility.VLLM
		s.modelProfile = cfg.ModelProfile
	} else if err := configureNeMo(setup, conn, cfg, created); err != nil {
		return fail(err)
	}
	go s.run(key, publish, cfg.OnFailure)
	return s, nil
}

package inference

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
)

// All callers use an admitted endpoint snapshot. Protocol headers are reserved
// during admission, including Accept, which selects the response decoder.
func (e Endpoint) applyHeaders(req *http.Request) {
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	for name, value := range e.Headers {
		req.Header.Set(name, value)
	}
}

func (e Endpoint) post(ctx context.Context, path string, body io.ReadCloser, size int64, contentType, accept string) (*http.Request, error) {
	target, err := endpoint(e.BaseURL, path)
	if err != nil {
		body.Close()
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		body.Close()
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", accept)
	e.applyHeaders(req)
	return req, nil
}

// requestPayload shares one encoded request between the operation and the
// transport. The transport may read a body after Do returns, or reopen it to
// replay a request that never reached a stale pooled connection. The last
// holder to release the payload clears it.
type requestPayload struct {
	mu      sync.Mutex
	data    []byte
	holders int
}

// The caller holds the new payload until it calls release.
func newRequestPayload(data []byte) *requestPayload {
	return &requestPayload{data: data, holders: 1}
}

func (p *requestPayload) open() (io.ReadCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.holders == 0 {
		return nil, errors.New("request payload was released")
	}
	p.holders++
	return &payloadReader{payload: p}, nil
}

func (p *requestPayload) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.releaseLocked()
}

func (p *requestPayload) releaseLocked() {
	if p.holders--; p.holders == 0 {
		clear(p.data)
		p.data = nil
	}
}

// payloadReader is one body. The payload mutex guards its fields because a
// transport may close a body while another goroutine reads it.
type payloadReader struct {
	payload *requestPayload
	offset  int
	closed  bool
}

func (r *payloadReader) Read(b []byte) (int, error) {
	r.payload.mu.Lock()
	defer r.payload.mu.Unlock()
	if r.closed {
		return 0, http.ErrBodyReadAfterClose
	}
	if r.offset >= len(r.payload.data) {
		return 0, io.EOF
	}
	n := copy(b, r.payload.data[r.offset:])
	r.offset += n
	return n, nil
}

func (r *payloadReader) Close() error {
	r.payload.mu.Lock()
	defer r.payload.mu.Unlock()
	if !r.closed {
		r.closed = true
		r.payload.releaseLocked()
	}
	return nil
}

func (e Endpoint) postPayload(ctx context.Context, path string, payload *requestPayload, contentType, accept string) (*http.Request, error) {
	size := int64(len(payload.data))
	body, err := payload.open()
	if err != nil {
		return nil, err
	}
	req, err := e.post(ctx, path, body, size, contentType, accept)
	if err != nil {
		return nil, err
	}
	req.GetBody = payload.open
	return req, nil
}

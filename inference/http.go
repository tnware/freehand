package inference

import (
	"context"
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

// A RoundTripper may keep reading the request after Do returns. Transfer the
// buffer to the transport and clear it only on Close, synchronized with Read.
type requestBuffer struct {
	mu     sync.Mutex
	data   []byte
	offset int
}

func (b *requestBuffer) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.offset >= len(b.data) {
		return 0, io.EOF
	}
	n := copy(p, b.data[b.offset:])
	b.offset += n
	return n, nil
}

func (b *requestBuffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.data)
	b.data = nil
	return nil
}

func (e Endpoint) postBytes(ctx context.Context, path string, data []byte, contentType, accept string) (*http.Request, error) {
	return e.post(ctx, path, &requestBuffer{data: data}, int64(len(data)), contentType, accept)
}

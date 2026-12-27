package inference

import (
	"net/http"

	"go.tnw.sh/freehand/internal/httptransport"
)

const maxResponse = 1 << 20

// Client owns immutable HTTP client configuration. Every operation receives its
// complete endpoint, credential, profile, and task snapshot in a request value.
// Construct one with [New] or [NewWithHTTPClient]. The zero value is unusable.
// A Client is safe for concurrent operations. Do not mutate a supplied transport
// while it is in use. The host owns request deadlines and credential storage.
type Client struct{ http *http.Client }

// New returns a client with its own HTTP connection pool. Set the overall
// request deadline on the context passed to each operation.
func New() *Client { return NewWithHTTPClient(nil) }

// NewWithHTTPClient snapshots client settings and always denies redirects.
// The caller retains ownership of the shared transport. Passing nil is
// equivalent to calling [New].
func NewWithHTTPClient(client *http.Client) *Client {
	return &Client{http: httptransport.SnapshotClient(client)}
}

// CloseIdleConnections releases pooled idle connections without interrupting
// active requests. With an injected transport this affects its shared pool.
func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

func endpoint(base, suffix string) (string, error) { return httptransport.Join(base, suffix) }
func zeroBytes(value []byte)                       { clear(value) }

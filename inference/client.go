package inference

import (
	"net/http"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/modelprofile"
)

const maxResponse = 1 << 20

// Client owns immutable HTTP client configuration. Every operation receives its
// complete endpoint, credential, profile, and task snapshot in a request value.
// Construct one with New or NewWithHTTPClient; the zero value is not usable.
// A Client is safe for concurrent operations. Do not mutate a supplied transport
// while it is in use. The host owns request deadlines and credential storage.
type Client struct{ http *http.Client }

func New() *Client { return NewWithHTTPClient(nil) }

// NewWithHTTPClient snapshots client settings and always denies redirects.
// The caller retains ownership of an injected transport; it is shared, not cloned.
// Nil selects the library's bounded idle-connection transport.
func NewWithHTTPClient(client *http.Client) *Client {
	return &Client{http: httptransport.SnapshotClient(client)}
}

// CloseIdleConnections releases pooled idle connections without interrupting
// active requests. With an injected transport this affects its shared pool.
func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

func resolveContract(profile modelprofile.ID, backend compatibility.ID, role compatibility.Role) (compatibility.Contract, error) {
	contract, err := modelprofile.Resolve(profile, backend, role)
	if err != nil {
		return compatibility.Contract{}, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	return contract.Backend, nil
}

func endpoint(base, suffix string) (string, error) { return httptransport.Join(base, suffix) }
func zeroBytes(value []byte)                       { clear(value) }

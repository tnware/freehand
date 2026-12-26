package inference

import (
	"io"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/modelprofile"
)

// Endpoint is one request's selected transport and transient credentials.
// APIKey is the only bearer-credential input. Headers cannot override protocol
// or authentication headers. Both secrets and custom headers are excluded from
// JSON. Do not persist or log request values. Callers must not mutate Headers
// concurrently with admission; admitted requests own a copy.
type Endpoint struct {
	BaseURL           string
	AllowInsecureHTTP bool
	APIKey            string            `json:"-"`
	Headers           map[string]string `json:"-"`
}

func (e Endpoint) snapshot() (Endpoint, error) {
	if _, err := httptransport.ParseEndpoint(e.BaseURL, e.AllowInsecureHTTP); err != nil {
		return Endpoint{}, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	if err := httptransport.ValidateKey(e.APIKey); err != nil {
		return Endpoint{}, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	headers, err := httptransport.Headers(e.Headers)
	if err != nil {
		return Endpoint{}, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	e.Headers = headers
	return e, nil
}

type TranscriptionRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	ModelProfile         modelprofile.ID
	Options              compatibility.TranscriptionOptions
	Model                string
	Language             string
	WAV                  []byte `json:"-"`
}

// FileTranscriptionRequest borrows Reader until TranscribeFile returns. The host
// owns closing it. Read and callbacks must return promptly; canceling a context
// cannot interrupt an arbitrary io.Reader. If Read can block, the host must
// arrange for cancellation to close/unblock it before waiting for this method.
type FileTranscriptionRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	ModelProfile         modelprofile.ID
	Options              compatibility.TranscriptionOptions
	Model                string
	Language             string
	Filename             string
	Size                 int64
	Reader               io.Reader `json:"-"`
	Stream               bool
	Callbacks            FileTranscriptionCallbacks `json:"-"`
}

type ChatRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	ModelProfile         modelprofile.ID
	Options              compatibility.CleanupOptions
	Model                string
	SystemPrompt         string
	UserPrompt           string
}

type MetadataRequest struct {
	Endpoint   Endpoint
	HealthPath string
	Model      string
}

type ProfileMetadataRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	Role                 compatibility.Role
	HealthPath           string
	Model                string
}

type VoicesRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	Model                string
}

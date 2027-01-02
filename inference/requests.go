package inference

import (
	"io"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/modelprofile"
)

// Endpoint identifies the server and credentials for one operation. BaseURL
// includes the API prefix, such as https://speech.example/v1. Plain HTTP
// requires AllowInsecureHTTP even for a loopback address.
//
// APIKey is the only bearer-credential input. Headers cannot override protocol
// or authentication headers. Both secrets and custom headers are excluded from
// JSON. Do not persist or log request values. The client copies Headers at
// the start of a call. Do not mutate the map while it is being copied.
type Endpoint struct {
	// BaseURL is the address that request routes are appended to.
	BaseURL string
	// AllowInsecureHTTP permits an http:// BaseURL.
	AllowInsecureHTTP bool
	// APIKey is sent as a bearer token. Leave it empty to send none.
	APIKey string `json:"-"`
	// Headers adds up to 32 custom headers to every request.
	Headers map[string]string `json:"-"`
}

func (e Endpoint) snapshot() (Endpoint, error) {
	if _, err := httptransport.ParseEndpoint(e.BaseURL, e.AllowInsecureHTTP); err != nil {
		return Endpoint{}, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	if err := httptransport.ValidateKey(e.APIKey); err != nil {
		return Endpoint{}, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	headers, err := httptransport.Headers(e.Headers)
	if err != nil {
		return Endpoint{}, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	e.Headers = headers
	return e, nil
}

// TranscriptionRequest describes a WAV recording up to 8 MiB. Zero profile IDs
// select the generic server and model contracts. Model is required unless the
// selected server contract uses an already loaded model.
type TranscriptionRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID
	// Options holds optional controls. The profiles decide which are allowed.
	Options compatibility.TranscriptionOptions
	// Model is the name the server knows the model by.
	Model string
	// Language is a code such as "en". Leave it empty for the server default
	// or use "auto" for the profile's automatic behavior.
	Language string
	// WAV is the complete recording, including its header.
	WAV []byte `json:"-"`
}

// FileTranscriptionRequest describes a stored recording. Set Size to the exact
// positive number of bytes available from Reader. Stream requests incremental
// transcript events from a backend and model that support file streaming.
//
// [Client.TranscribeFile] borrows Reader until it returns. The caller closes
// the reader. If Read can block, arrange to unblock it on cancellation because
// a context alone cannot interrupt an arbitrary [io.Reader].
type FileTranscriptionRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID
	// Options holds optional controls. The profiles decide which are allowed.
	Options compatibility.TranscriptionOptions
	// Model is the name the server knows the model by.
	Model string
	// Language is a code such as "en". Leave it empty for the server default
	// or use "auto" for the profile's automatic behavior.
	Language string
	// Filename is sent to the server, which may use its extension to detect
	// the audio format. Pass a base name to keep local paths private.
	Filename string
	// Size is the exact number of bytes in Reader.
	Size int64
	// Reader supplies the audio file.
	Reader io.Reader `json:"-"`
	// Diarization requests speaker attribution on a qualified completed file.
	// If the server omits usable labels, Text remains available and the
	// returned Diarization is nil. No second request is made.
	Diarization bool
	// Stream asks for partial text through Callbacks.Delta. It cannot be
	// combined with Diarization.
	Stream bool
	// Callbacks reports progress. Every callback is optional.
	Callbacks FileTranscriptionCallbacks `json:"-"`
}

// ChatRequest carries an explicit chat instruction and input. Callers choose
// whether to run cleanup and retain the original text on failure.
type ChatRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID
	// Options holds optional controls. The profiles decide which are allowed.
	Options compatibility.CleanupOptions
	// Model is the name the server knows the model by.
	Model string
	// SystemPrompt is the instruction for the model. With Messages, it is sent
	// first unless they already start with a system message.
	SystemPrompt string
	// UserPrompt is the text to work on. It is not sent with Messages.
	UserPrompt string
	// Messages is a conversation to send instead of UserPrompt, oldest first.
	// Leave it empty to send SystemPrompt and UserPrompt.
	Messages []ChatMessage
}

// ChatMessage is one message of a conversation in [ChatRequest].
type ChatMessage struct {
	// Role is the author: "system", "user", or "assistant".
	Role string
	// Content is the text of the message. It must not be blank.
	Content string
}

// MetadataRequest selects a model inventory or health check. Leave HealthPath
// empty to check whether Model appears in the inventory. A nonempty HealthPath
// selects a health check relative to the endpoint's API prefix.
type MetadataRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// HealthPath is a health route such as "/health", or empty to list models.
	HealthPath string
	// Model is the name to look for in the model list.
	Model string
}

// ProfileMetadataRequest adds backend and role selection to a metadata check.
// For NeMo, leave Role empty to include models across all advertised tasks.
type ProfileMetadataRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// Role limits a NeMo model list to one task.
	Role compatibility.Role
	// HealthPath is a health route such as "/health", or empty to list models.
	HealthPath string
	// Model is the name to look for in the model list.
	Model string
}

// VoicesRequest selects a speech backend for voice discovery. Supply Model
// for a model-specific lookup on NeMo or Speaches. Check [VoicesResult.Scope]
// before associating the returned voices with a model.
type VoicesRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// Model is the name the server knows the model by.
	Model string
}

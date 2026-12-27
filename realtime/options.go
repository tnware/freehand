package realtime

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/modelprofile"
)

// AuthenticationMode explicitly selects whether a request sends a bearer token.
type AuthenticationMode string

const (
	// AuthenticationModeAPIKey sends the key passed to [Open] as a bearer token.
	AuthenticationModeAPIKey AuthenticationMode = "api-key"
	// AuthenticationModeNone ignores the key passed to [Open].
	AuthenticationModeNone AuthenticationMode = "none"
)

// Options configures one recording. Set both profiles, the model name,
// and an explicit authentication mode. BaseURL includes the API prefix,
// such as https://speech.example/v1. Plain HTTP requires AllowInsecureHTTP.
//
// An empty Language requests automatic detection. Only NeMo accepts a
// language hint. Use TranscriptionOptions.NeMo for its live controls and
// Nemotron for vocabulary hints. [Open] rejects completed-file settings.
type Options struct {
	// CompatibilityProfile selects the server's protocol. There is no default.
	CompatibilityProfile compatibility.ID
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID
	// BaseURL is an http or https address, even though sessions use WebSockets.
	BaseURL string
	// AllowInsecureHTTP permits an http:// BaseURL.
	AllowInsecureHTTP bool
	// AuthenticationMode states whether to send the key passed to [Open].
	AuthenticationMode AuthenticationMode
	// Model is the name the server knows the model by. NeMo must have this
	// model loaded already.
	Model string
	// Language is a locale such as "en-US" for NeMo, "auto", or empty.
	Language string
	// Headers adds up to 32 custom headers to the connection request.
	Headers map[string]string
	// TranscriptionOptions accepts only its NeMo controls in a live session.
	TranscriptionOptions compatibility.TranscriptionOptions
	// Nemotron holds phrases for the Nemotron model to favor.
	Nemotron modelprofile.NemotronOptions
	// OnFailure runs once before Failed closes on a session error. Use it to
	// invalidate queued work. It may race with publish and must not block,
	// wait for the session, or depend on its input producer stopping.
	OnFailure func()
}

// Validate rejects unsupported contracts and unsafe transport values before any
// network operation. Application-specific ownership and policy remain with the
// host. A failure is an [Error] of kind [KindInvalidSettings].
func (o Options) Validate(key string) error {
	if err := o.validate(key); err != nil {
		return &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	return nil
}

func (o Options) validate(key string) error {
	if _, err := httptransport.ParseEndpoint(o.BaseURL, o.AllowInsecureHTTP); err != nil {
		return err
	}
	switch o.AuthenticationMode {
	case AuthenticationModeNone:
	case AuthenticationModeAPIKey:
		if key == "" || httptransport.ValidateKey(key) != nil {
			return errors.New("realtime credential is missing or invalid")
		}
	default:
		return errors.New("realtime authentication mode is invalid")
	}
	if strings.TrimSpace(o.Model) == "" || len(o.Model) > 200 || !utf8.ValidString(o.Model) || strings.ContainsFunc(o.Model, unicode.IsControl) {
		return errors.New("realtime model must be valid text of at most 200 bytes")
	}
	if _, err := httptransport.Headers(o.Headers); err != nil {
		return err
	}
	contract, err := modelprofile.Resolve(o.ModelProfile, o.CompatibilityProfile, compatibility.Realtime)
	if err != nil {
		return err
	}
	if err := modelprofile.ValidateLanguage(o.ModelProfile, compatibility.Realtime, o.Language, nil); err != nil {
		return err
	}
	opts := o.TranscriptionOptions
	if !contract.Capabilities.NeMoTranscriptionControls && opts.NeMo != (compatibility.NeMoOptions{}) {
		return errors.New("this realtime profile does not support NeMo controls")
	}
	if err := opts.NeMo.Validate(); err != nil {
		return err
	}
	opts.NeMo = compatibility.NeMoOptions{}
	if opts != (compatibility.TranscriptionOptions{}) {
		return errors.New("completed transcription settings are unavailable in realtime")
	}
	if o.ModelProfile == modelprofile.Nemotron35 {
		return modelprofile.ValidateNemotronOptions(o.Nemotron)
	}
	if o.Nemotron != (modelprofile.NemotronOptions{}) {
		return errors.New("realtime vocabulary strength requires the Nemotron model profile")
	}
	return nil
}

package realtime

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/httptransport"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/speechlanguage"
)

// AuthenticationMode explicitly selects whether a request sends a bearer token.
type AuthenticationMode string

const (
	AuthenticationModeAPIKey AuthenticationMode = "api-key"
	AuthenticationModeNone   AuthenticationMode = "none"
)

// Options is one immutable inference request, independent of application settings.
// Credentials are passed separately to Open and are never returned in results.
// TranscriptionOptions may include valid completed-transcription options; only
// the selected realtime protocol's qualified controls are transmitted.
type Options struct {
	CompatibilityProfile compatibility.ID
	ModelProfile         modelprofile.ID
	BaseURL              string
	AllowInsecureHTTP    bool
	AuthenticationMode   AuthenticationMode
	Model                string
	Language             string
	Headers              map[string]string
	TranscriptionOptions compatibility.TranscriptionOptions
	Nemotron             modelprofile.NemotronOptions
	// OnFailure runs once before Failed closes on a session error. Use it to
	// invalidate queued work. It may race with publish and must not block,
	// wait for the session, or depend on its input producer stopping.
	OnFailure func()
}

// Validate rejects unsupported contracts and unsafe transport values before any
// network operation. Application-specific ownership and policy remain with the host.
func (o Options) Validate(key string) error {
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
	if _, err := modelprofile.Resolve(o.ModelProfile, o.CompatibilityProfile, compatibility.Realtime); err != nil {
		return err
	}
	if err := speechlanguage.Validate(o.Language); err != nil {
		return err
	}
	if err := modelprofile.ValidateTranscription(o.ModelProfile, o.CompatibilityProfile, o.Language, o.TranscriptionOptions); err != nil {
		return err
	}
	if o.ModelProfile == modelprofile.Nemotron35 {
		return modelprofile.ValidateNemotron(o.Language, o.Nemotron)
	}
	if o.Nemotron != (modelprofile.NemotronOptions{}) {
		return errors.New("realtime vocabulary strength requires the Nemotron model profile")
	}
	return nil
}

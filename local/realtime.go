package local

import (
	"context"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/realtime"
)

// RealtimeOptions configures one recording. The zero value uses the model's
// defaults. Transport, authentication and model identity come from the engine.
type RealtimeOptions struct {
	// Language is an optional language hint for models that accept it.
	Language string
	// NeMo controls punctuation, normalization, profanity and endpointing.
	NeMo compatibility.NeMoOptions
	// Nemotron configures custom vocabulary for the streaming model.
	Nemotron modelprofile.NemotronOptions
	// OnFailure runs before Session.Failed closes. It must not block.
	OnFailure func()
}

// ForEndpoint prepares a credential-free session for hosts sharing a manager.
// Resolve the realtime role for each recording and pass an empty key to realtime.Open.
func (o RealtimeOptions) ForEndpoint(ep managedruntime.ResolvedEndpoint) (realtime.Options, error) {
	if err := ep.Validate(compatibility.Realtime); err != nil {
		return realtime.Options{}, err
	}
	return realtime.Options{
		BaseURL:              ep.BaseURL,
		AllowInsecureHTTP:    true,
		AuthenticationMode:   realtime.AuthenticationModeNone,
		CompatibilityProfile: ep.Contract.CompatibilityProfile,
		ModelProfile:         ep.Contract.ModelProfile,
		Model:                ep.Model,
		Language:             o.Language,
		TranscriptionOptions: compatibility.TranscriptionOptions{NeMo: o.NeMo},
		Nemotron:             o.Nemotron,
		OnFailure:            o.OnFailure,
	}, nil
}

// OpenRealtime opens one recording on the running engine. The caller owns
// capture. Stop the producer and close Session.Input before calling Wait,
// including after failure, context cancellation or Engine.Close. A non-nil
// publish callback runs synchronously and must return promptly.
func (e *Engine) OpenRealtime(ctx context.Context, opts RealtimeOptions, publish func(realtime.Update)) (*realtime.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ep, err := e.resolve(compatibility.Realtime)
	if err != nil {
		return nil, err
	}
	cfg, err := opts.ForEndpoint(ep)
	if err != nil {
		return nil, err
	}
	ctx, cancel := e.requestContext(ctx)
	session, err := realtime.Open(ctx, cfg, "", publish)
	if err != nil {
		cancel()
		return nil, err
	}
	// Detach the engine cancellation hook after each recording. Input
	// belongs to the producer and can remain open during capture shutdown.
	go func() {
		select {
		case <-session.Done():
		case <-ctx.Done():
		}
		cancel()
	}()
	return session, nil
}

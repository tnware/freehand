package managedruntime

import (
	"net/url"
	"strconv"

	"go.tnw.sh/freehand/compatibility"
)

// ValidateFor checks the identity, task, profiles and loopback address of a
// resolved snapshot. A running model may have fewer capabilities than its
// catalog entry. Check optional features on the returned live contract.
// This cannot detect a later restart. Resolve again when admitting new work.
func (e ResolvedEndpoint) ValidateFor(i Instance, role compatibility.Role) error {
	c, err := QualifyInstance(i, role)
	if err != nil || e.InstanceID != i.ID || e.Provider != i.Provider || e.CatalogModel != i.ModelForRole(role) {
		return ErrNotReady
	}
	return e.validate(c)
}

// Validate checks the role, catalog profiles and transport of a snapshot from
// [Manager.ResolveFor]. Use [ResolvedEndpoint.ValidateFor] for a saved selection.
func (e ResolvedEndpoint) Validate(role compatibility.Role) error {
	c, err := Qualify(e.Provider, e.CatalogModel, role)
	if err != nil {
		return ErrNotReady
	}
	return e.validate(c)
}

func (e ResolvedEndpoint) validate(c Contract) error {
	role := c.Role
	live := e.Contract
	if live.ModelProfile != c.ModelProfile || live.CompatibilityProfile != c.CompatibilityProfile || live.Behavior.ID != c.Behavior.ID {
		return ErrNotReady
	}
	if role == compatibility.Transcription && live.Behavior.Capabilities.FileDiarization && !c.Behavior.Capabilities.FileDiarization {
		return ErrNotReady
	}
	if e.Contract.Role != role || e.Generation == 0 || e.Model == "" || e.InstanceID == "" {
		return ErrNotReady
	}
	if role == compatibility.Realtime && !e.Contract.Behavior.Capabilities.Realtime {
		return ErrNotReady
	}
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ErrNotReady
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return ErrNotReady
	}
	return nil
}

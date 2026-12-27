package compatibility

import "errors"

// MaxCleanupOutputTokens bounds Freehand's optional request override, not the
// model's context window or the server's own generation limit.
const MaxCleanupOutputTokens = 65536

// CleanupOptions contains only values so each job owns a coherent snapshot.
// Disabled limits may retain a valid number locally, but send no request field.
type CleanupOptions struct {
	// LimitOutputTokens sends MaxOutputTokens with the request.
	LimitOutputTokens bool `json:"limitOutputTokens"`
	// MaxOutputTokens is the limit, up to [MaxCleanupOutputTokens].
	MaxOutputTokens int `json:"maxOutputTokens"`
	// DisableReasoning asks the server to skip the model's reasoning.
	DisableReasoning bool `json:"disableReasoning"`
}

// ValidateCleanupOptions checks chat generation controls against a server profile.
func ValidateCleanupOptions(id ID, options CleanupOptions) error {
	contract, err := Resolve(id, PostProcessing)
	if err != nil {
		return err
	}
	return contract.ValidateCleanupOptions(options)
}

// ValidateCleanupOptions checks a resolved contract, including any model restrictions.
func (contract Contract) ValidateCleanupOptions(options CleanupOptions) error {
	if options.MaxOutputTokens < 0 || options.MaxOutputTokens > MaxCleanupOutputTokens || (options.LimitOutputTokens && options.MaxOutputTokens == 0) {
		return errors.New("cleanup output limit must be between 1 and 65536 tokens when enabled; a disabled limit may also be zero")
	}
	if options.LimitOutputTokens && !contract.Capabilities.CleanupOutputLimit {
		return errors.New("cleanup output limits are unavailable for this profile")
	}
	if options.DisableReasoning && !contract.Capabilities.CleanupDisableReasoning {
		return errors.New("disabling cleanup reasoning requires a qualified llama.cpp or vLLM profile; turn off the override before choosing another profile")
	}
	return nil
}

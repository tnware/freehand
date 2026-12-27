package modelprofile

import (
	"errors"
	"fmt"
	"slices"
)

// S1MiniSystemInstruction is the trained S1-mini v1 normalization instruction.
const S1MiniSystemInstruction = "You are a text normalizer for speech-to-text transcripts. The input begins with a control line specifying the styling, structure, and context settings; clean the transcript to match those settings and output only the cleaned text."

// S1MiniOptions contains the exact trained control vocabulary.
type S1MiniOptions struct {
	// Styling is one of [S1MiniStylingValues].
	Styling string
	// Structure is one of [S1MiniStructureValues].
	Structure string
	// Context is one of [S1MiniContextValues].
	Context string
}

// S1MiniStylingValues lists the accepted levels of formality.
func S1MiniStylingValues() []string {
	return []string{"casual", "semi-casual", "semi-formal", "formal"}
}

// S1MiniStructureValues lists the accepted output formats.
func S1MiniStructureValues() []string { return []string{"prose", "lists"} }

// S1MiniContextValues lists the accepted writing contexts.
func S1MiniContextValues() []string { return []string{"general", "email"} }

// ValidateS1Mini requires a trained value for each of the three controls.
func ValidateS1Mini(options S1MiniOptions) error {
	if !slices.Contains(S1MiniStylingValues(), options.Styling) {
		return errors.New("S1-mini styling is invalid")
	}
	if !slices.Contains(S1MiniStructureValues(), options.Structure) {
		return errors.New("S1-mini structure is invalid")
	}
	if !slices.Contains(S1MiniContextValues(), options.Context) {
		return errors.New("S1-mini context is invalid")
	}
	return nil
}

// BuildS1MiniPrompts preserves the trained control line and rejects untrained values.
func BuildS1MiniPrompts(raw string, options S1MiniOptions) (system, user string, err error) {
	if err := ValidateS1Mini(options); err != nil {
		return "", "", err
	}
	return S1MiniSystemInstruction, fmt.Sprintf("[Styling: %s] [Structure: %s] [Context: %s]\n%s", options.Styling, options.Structure, options.Context, raw), nil
}

func s1MiniProfile() Profile {
	p := genericCleanup()
	p.ID = S1Mini
	p.Name = "S1-mini by Superwhisper"
	p.Description = "English-only cleanup with a fixed prompt and trained output controls. Reasoning must be off; unknown input language is assumed English."
	p.Language = "en"
	p.AssumeUnknownLanguage = "en"
	p.ReasoningOffRequired = true
	return p
}

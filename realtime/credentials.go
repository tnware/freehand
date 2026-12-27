package realtime

import "strings"

// credentialGuard is scoped to one immutable request. Check both wire text and
// presentation text: parsing model markers or joining deltas can create a match
// that was absent from an individual event.
type credentialGuard string

func (key credentialGuard) check(values ...string) error {
	if key != "" {
		for _, value := range values {
			if strings.Contains(value, string(key)) {
				return &Error{Kind: KindCredentialReflection, Message: "realtime transcription response rejected"}
			}
		}
	}
	return nil
}

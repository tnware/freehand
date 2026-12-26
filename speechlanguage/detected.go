package speechlanguage

import (
	"slices"
	"strings"
)

// MergeDetected normalizes both inputs into at most eight distinct languages
// without modifying either input. Overflow is represented as multiple languages
// (ISO 639 mul), never silently classified as English.
func MergeDetected(left, right []string) []string {
	var result []string
	for _, input := range [][]string{left, right} {
		for _, value := range input {
			value = strings.TrimSpace(value)
			if Unspecified(value) || Validate(value) != nil || slices.Contains(result, value) {
				continue
			}
			if len(result) >= 8 {
				if !slices.Contains(result, "mul") {
					result[7] = "mul"
				}
				continue
			}
			result = append(result, value)
		}
	}
	return result
}

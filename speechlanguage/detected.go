package speechlanguage

import (
	"slices"
	"strings"
)

// MergeDetected combines left then right in first-seen order, leaving both
// inputs unchanged. It trims whitespace and skips invalid, unspecified, and
// duplicate values. Comparisons between retained codes are case-sensitive.
//
// The result holds at most eight codes. If more distinct codes appear, the
// last slot becomes "mul" (multiple languages) unless "mul" is already present.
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

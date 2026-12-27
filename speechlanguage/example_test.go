package speechlanguage_test

import (
	"fmt"

	"go.tnw.sh/freehand/speechlanguage"
)

func ExampleMergeDetected() {
	first := []string{"en", "fr"}
	next := []string{"fr", "auto", "de"}
	fmt.Println(speechlanguage.MergeDetected(first, next))
	// Output: [en fr de]
}

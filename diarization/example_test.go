package diarization_test

import (
	"fmt"

	"go.tnw.sh/freehand/diarization"
)

// Group already labeled words, then correct a turn without changing the source.
func ExampleGroup() {
	result, err := diarization.Group(diarization.Transcript{
		Text: "Ready to go? Yes. Great!",
		Words: []diarization.Unit{
			{Text: "Ready", SpeakerID: "a"},
			{Text: "to", SpeakerID: "a"},
			{Text: "go", SpeakerID: "a"},
			{Text: "Yes", SpeakerID: "b"},
			{Text: "Great"},
		},
	})
	if err != nil {
		panic(err)
	}
	if err := result.Rename("a", "Sam"); err != nil {
		panic(err)
	}
	// After listening, Sam confirms the last turn was theirs.
	if err := result.Reassign(2, "a"); err != nil {
		panic(err)
	}
	text, err := result.Format(diarization.FormatOptions{View: diarization.Combined})
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output:
	// Sam: Ready to go?
	// Speaker 2: Yes.
	// Sam: Great!
}

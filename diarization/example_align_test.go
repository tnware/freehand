package diarization_test

import (
	"fmt"

	"go.tnw.sh/freehand/diarization"
)

// Combine timed words with speaker activity measured separately. Both inputs
// describe the same recording and count seconds from its start.
func ExampleAlign() {
	transcript := diarization.Transcript{
		RecordingID: "meeting",
		Text:        "Hey, Jo! Yes?",
		Words: []diarization.Unit{
			{Text: "Hey", Timing: &diarization.Span{Start: 0, End: 0.5}},
			{Text: "Jo", Timing: &diarization.Span{Start: 0.6, End: 1}},
			{Text: "Yes", Timing: &diarization.Span{Start: 2, End: 2.5}},
		},
	}
	activity := diarization.Activity{
		RecordingID: "meeting",
		Intervals: []diarization.Interval{
			{SpeakerID: "a", Span: diarization.Span{Start: 0, End: 1}},
			{SpeakerID: "b", Span: diarization.Span{Start: 2, End: 3}},
		},
	}
	result, err := diarization.Align(transcript, activity)
	if err != nil {
		panic(err)
	}
	if err := result.Rename("b", "Jo"); err != nil {
		panic(err)
	}
	text, err := result.Format(diarization.FormatOptions{View: diarization.Combined, Timestamps: true})
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output:
	// [00:00] Speaker 1: Hey, Jo!
	// [00:02] Jo: Yes?
}

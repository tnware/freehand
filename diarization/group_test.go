package diarization_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	d "go.tnw.sh/freehand/diarization"
)

func timed(text string, start, end float64) d.Unit {
	return d.Unit{Text: text, Timing: &d.Span{Start: start, End: end}}
}

func ExampleAlign() {
	t := d.Transcript{RecordingID: "one", Text: "Hey, Jo! Yes?", Words: []d.Unit{
		timed("Hey", 0, 0.5), timed("Jo", 0.6, 1), timed("Yes", 2, 2.5),
	}}
	a := d.Activity{RecordingID: "one", Intervals: []d.Interval{
		{SpeakerID: "a", Span: d.Span{Start: 0, End: 1}},
		{SpeakerID: "b", Span: d.Span{Start: 2, End: 3}},
	}}
	r, err := d.Align(t, a)
	if err != nil {
		panic(err)
	}
	if err = r.Rename("b", "Jo"); err != nil {
		panic(err)
	}
	labelled, err := r.Format(d.FormatOptions{View: d.Combined, Timestamps: true})
	if err != nil {
		panic(err)
	}
	fmt.Println(labelled)
	// Output:
	// [00:00] Speaker 1: Hey, Jo!
	// [00:02] Jo: Yes?
}

func TestGroupUntimedWordsKeepKnownSpeakerAndMeasuredRange(t *testing.T) {
	words := []d.Unit{{Text: "I"}, timed("paid", .2, .6), {Text: "$20"}, timed("for", .7, 1), {Text: "it"}, timed("Later", 3, 4)}
	for i := range words {
		words[i].SpeakerID = "a"
	}
	r, err := d.Group(d.Transcript{Text: "I paid $20 for it. Later.", Words: words})
	if err != nil || len(r.Turns) != 2 || r.Turns[0].Text != "I paid $20 for it." ||
		r.Turns[0].Timing == nil || *r.Turns[0].Timing != (d.Span{Start: .2, End: 1}) || r.Words[2].Timing != nil {
		t.Fatalf("unexpected grouping: %+v, %v", r.Turns, err)
	}
}

func TestAlignAmbiguousOverlappingAndMissingActivity(t *testing.T) {
	source := d.Transcript{RecordingID: "one", Text: "One two three four five six", Words: []d.Unit{
		timed("One", 0, 1), timed("two", 1, 2), timed("three", 2, 3), timed("four", 3, 4), {Text: "five"},
		{Text: "six", SpeakerID: "c", Timing: &d.Span{Start: 4, End: 5}},
	}}
	a := d.Activity{RecordingID: "one", Intervals: []d.Interval{
		{SpeakerID: "b", Span: d.Span{Start: 1.5, End: 3}},
		{SpeakerID: "a", Span: d.Span{Start: 0, End: 1.8}},
		{SpeakerID: "a", Span: d.Span{Start: 0.1, End: 0.6}},
		{SpeakerID: "a", Span: d.Span{Start: 4, End: 5}},
	}}
	r, err := d.Align(source, a)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"a", "", "b", "", "", "c"} {
		if r.Words[i].SpeakerID != want {
			t.Errorf("word %d got %q want %q", i, r.Words[i].SpeakerID, want)
		}
	}
	if r.Activity[0].Start != 0 || a.Intervals[0].Start != 1.5 || source.Words[0].SpeakerID != "" {
		t.Fatal("mutated inputs or lost chronology")
	}
	if len(r.Activity) != 4 || r.Turns[4].Timing != nil {
		t.Fatal("invented or lost timing")
	}
	original := r.Clone()
	if err = r.Reassign(0, "b"); err != nil {
		t.Fatal(err)
	}
	if r.Words[0].SpeakerID != "a" || r.Turns[0].OriginalSpeakerID != "a" || !slices.Equal(r.Activity, original.Activity) {
		t.Fatal("correction changed source")
	}
	r.Words[0].Timing.Start = .2
	r.Turns[0].Timing.Start = .3
	if original.Words[0].Timing.Start != 0 || original.Turns[0].Timing.Start != 0 || source.Words[0].Timing.Start != 0 {
		t.Fatal("timing aliases escaped")
	}
	for _, id := range []string{"", "two"} {
		if _, err = d.Align(source, d.Activity{RecordingID: id}); err == nil {
			t.Error("accepted uncorrelated recording")
		}
	}
	silent, err := d.Align(source, d.Activity{RecordingID: "one"})
	if err != nil || silent.Words[0].SpeakerID != "" {
		t.Fatal("silence fabricated attribution")
	}
	if view, err := silent.Format(d.FormatOptions{View: d.WhoSpokeWhen}); err != nil || view != "" {
		t.Fatal("turn times replaced measured silence", view, err)
	}
}

func TestSegmentsAndCorrections(t *testing.T) {
	source := d.Transcript{RecordingID: "r", Text: "  こんにちは！\nÇa va ? Sí.  ", Segments: []d.Unit{
		timed("こんにちは！", 0, 1), timed("Ça va ?", 1.125, 2), {Text: "Sí.", SpeakerID: "z"},
	}}
	a := d.Activity{RecordingID: "r", Intervals: []d.Interval{
		{SpeakerID: "x", Span: d.Span{Start: 0, End: 2}},
	}}
	r, err := d.Align(source, a)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Turns) != 3 || r.Turns[1].SpeakerID != "x" || r.Turns[2].Timing != nil {
		t.Fatalf("segment turns %+v", r.Turns)
	}
	for _, id := range []string{"x", "z"} {
		if err = r.Rename(id, " Léa "); err != nil {
			t.Fatal(err)
		}
	}
	if r.DisplayName("x") == r.DisplayName("z") {
		t.Fatal("duplicate labels merged")
	}
	if err = r.Rename("z", ""); err != nil {
		t.Fatal(err)
	}
	if err = r.Reassign(1, "z"); err != nil {
		t.Fatal(err)
	}
	assertFormat := func(view string, stamps bool, want string) {
		t.Helper()
		got, err := r.Format(d.FormatOptions{View: view, Timestamps: stamps})
		if err != nil || got != want {
			t.Errorf("got %q, %v want %q", got, err, want)
		}
	}
	assertFormat(d.WordsOnly, true, source.Text)
	assertFormat(d.Combined, true, "[00:00] Léa: こんにちは！\n[00:01.125] Speaker 1: Ça va ?\nSpeaker 1: Sí.")
	assertFormat(d.WhoSpokeWhen, false, "Léa  00:00–00:02")
	r.ResetAssignments()
	assertFormat(d.Combined, false, "Léa: こんにちは！\nLéa: Ça va ?\nSpeaker 1: Sí.")
	if r.Reassign(-1, "z") == nil || r.Reassign(3, "z") == nil || r.Reassign(0, "other") == nil ||
		r.Rename("x", "a\nb") == nil || r.Rename("x", strings.Repeat("名", 49)) == nil || r.Rename("other", "name") == nil {
		t.Error("accepted invalid edit")
	}
}

func TestGroupSourceAndPause(t *testing.T) {
	r, err := d.Group(d.Transcript{Text: "今、何時？  です", Words: []d.Unit{
		timed("今", 0, .25), timed("何時", .3, 1), timed("です", 4, 5),
	}})
	if err != nil || len(r.Turns) != 2 || r.Turns[0].Text != "今、何時？" || r.Turns[0].Timing.End != 1 || len(r.Activity) != 0 {
		t.Fatalf("unexpected grouping %+v %v", r, err)
	}
	label, err := r.Format(d.FormatOptions{View: d.WhoSpokeWhen})
	if err != nil || label != "Unknown  00:00–00:01\nUnknown  00:04–00:05" {
		t.Fatal(label, err)
	}
	if _, err = d.Group(d.Transcript{Text: "Lost words", Words: []d.Unit{{Text: "words"}}}); !errors.Is(err, d.ErrTextMismatch) {
		t.Error("lost content silently")
	}
}

func TestGroupOpeningPunctuation(t *testing.T) {
	source := d.Transcript{Text: `Yes. “Indeed!” (Really?) "Sure." OK.`, Words: []d.Unit{
		{Text: "Yes", SpeakerID: "a"},
		{Text: "Indeed", SpeakerID: "b"},
		{Text: "Really", SpeakerID: "a"},
		{Text: "Sure", SpeakerID: "b"},
		{Text: "OK", SpeakerID: "a"},
	}}
	r, err := d.Group(source)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Yes.", "“Indeed!”", "(Really?)", `"Sure."`, "OK."}
	if len(r.Turns) != len(want) {
		t.Fatalf("got %d turns, want %d", len(r.Turns), len(want))
	}
	for i, turn := range r.Turns {
		if turn.Text != want[i] {
			t.Errorf("turn %d got %q, want %q", i, turn.Text, want[i])
		}
	}
}

func TestResultActivityJSON(t *testing.T) {
	source := d.Transcript{RecordingID: "one", Words: []d.Unit{timed("Hello", 0, 1)}}
	grouped, err := d.Group(source)
	if err != nil {
		t.Fatal(err)
	}
	silent, err := d.Align(source, d.Activity{RecordingID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	measured, err := d.Align(source, d.Activity{RecordingID: "one", Intervals: []d.Interval{
		{SpeakerID: "a", Start: 0, End: 2},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []d.Result{grouped, silent, measured} {
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var restored d.Result
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		view := d.FormatOptions{View: d.WhoSpokeWhen}
		want, err := result.Format(view)
		if err != nil {
			t.Fatal(err)
		}
		got, err := restored.Format(view)
		if err != nil || got != want {
			t.Errorf("timeline after JSON round trip got %q, %v, want %q", got, err, want)
		}
	}
}

func TestInvalidOrOversizedInput(t *testing.T) {
	for _, s := range []d.Span{{Start: -1, End: 1}, {Start: 1, End: 1}, {Start: 1, End: 0}, {End: math.Inf(1)}, {Start: math.NaN(), End: 2}} {
		if _, err := d.Group(d.Transcript{Words: []d.Unit{{Text: "x", Timing: &s}}}); err == nil {
			t.Errorf("accepted %+v", s)
		}
		if (d.Activity{Intervals: []d.Interval{{Span: s}}}).Validate() == nil {
			t.Error("invalid activity")
		}
	}
	for _, source := range []d.Transcript{
		{Words: make([]d.Unit, d.MaxUnits+1)}, {Text: strings.Repeat("x", d.MaxTextBytes+1)},
		{Words: []d.Unit{{Text: "x", SpeakerID: "a\nb"}}}, {Text: "\xff"}, {Segments: []d.Unit{{}}},
	} {
		if _, err := d.Group(source); err == nil {
			t.Error("accepted invalid transcript")
		}
	}
	var a d.Activity
	for i := range d.MaxSpeakers + 1 {
		a.Intervals = append(a.Intervals, d.Interval{SpeakerID: fmt.Sprint(i), Span: d.Span{End: 1}})
	}
	if a.Validate() == nil {
		t.Error("accepted too many speakers")
	}
}

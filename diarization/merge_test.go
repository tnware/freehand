package diarization_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	d "go.tnw.sh/freehand/diarization"
)

func spoken(speaker, text string, start, end float64) d.Unit {
	u := timed(text, start, end)
	u.SpeakerID = speaker
	return u
}

func mustGroup(t *testing.T, source d.Transcript) d.Result {
	t.Helper()
	r, err := d.Group(source)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func turnTexts(r d.Result) []string {
	var out []string
	for _, turn := range r.Turns {
		out = append(out, turn.Text)
	}
	return out
}

func TestMergeTracksChronologically(t *testing.T) {
	mic := mustGroup(t, d.Transcript{RecordingID: "mic", Segments: []d.Unit{spoken("me", "Hello.", 0, 1), spoken("me", "Fine.", 4, 5)}})
	if err := mic.Rename("me", "Ana"); err != nil {
		t.Fatal(err)
	}
	system, err := d.Align(
		d.Transcript{RecordingID: "system", Words: []d.Unit{timed("How", 2, 2.5), timed("so?", 2.5, 3), timed("Good.", 6, 7)}},
		d.Activity{RecordingID: "system", Intervals: []d.Interval{{SpeakerID: "1", Span: d.Span{Start: 2, End: 3}}, {SpeakerID: "2", Span: d.Span{Start: 6, End: 7}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := system.Reassign(1, "1"); err != nil {
		t.Fatal(err)
	}
	micBefore, systemBefore := mic.Clone(), system.Clone()

	r, err := d.Merge("meeting", mic, system)
	if err != nil {
		t.Fatal(err)
	}
	assertFormat := func(r d.Result, view, want string) {
		t.Helper()
		got, err := r.Format(d.FormatOptions{View: view, Timestamps: true})
		if err != nil || got != want {
			t.Errorf("got %q, %v want %q", got, err, want)
		}
	}
	if r.RecordingID != "meeting" || len(r.Words) != 3 || len(r.Segments) != 2 {
		t.Fatalf("lost source data: %+v", r)
	}
	assertFormat(r, d.WordsOnly, "Hello.\nHow so?\nFine.\nGood.")
	assertFormat(r, d.Combined, "[00:00] Ana: Hello.\n[00:02] Speaker 2: How so?\n[00:04] Ana: Fine.\n[00:06] Speaker 2: Good.")
	assertFormat(r, d.WhoSpokeWhen, "Speaker 2  00:02–00:03\nSpeaker 3  00:06–00:07")

	// Every edit works on the merged result without reaching the inputs.
	r.ResetAssignments()
	if err := r.Rename("2", "Ben"); err != nil {
		t.Fatal(err)
	}
	if err := r.Reassign(0, "2"); err != nil {
		t.Fatal(err)
	}
	assertFormat(r, d.Combined, "[00:00] Ben: Hello.\n[00:02] Speaker 2: How so?\n[00:04] Ana: Fine.\n[00:06] Ben: Good.")
	r.Turns[0].Timing.Start, r.Words[0].Timing.Start, r.Activity[0].Start = .5, 2.1, 2.1
	if !reflect.DeepEqual(mic, micBefore) || !reflect.DeepEqual(system, systemBefore) {
		t.Fatal("merge aliases or changes its inputs")
	}
}

func TestMergeKeepsUntimedItemsInContext(t *testing.T) {
	first := mustGroup(t, d.Transcript{Segments: []d.Unit{{Text: "a0"}, timed("a1", 1, 2), {Text: "a2"}, timed("a5", 5, 6)}})
	second := mustGroup(t, d.Transcript{Segments: []d.Unit{timed("b1", 1, 2), timed("b3", 3, 4)}})
	untimed := mustGroup(t, d.Transcript{Text: "c"})
	r, err := d.Merge("", untimed, first, second)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(turnTexts(r), " "); got != "a0 a1 a2 b1 b3 a5 c" {
		t.Fatalf("turn order %q", got)
	}
	if r.Turns[0].Timing != nil || r.Turns[6].Timing != nil || r.Activity != nil {
		t.Fatal("invented timing or activity")
	}
}

func TestMergeSpeakerNames(t *testing.T) {
	named := func(id, name string) d.Result { return d.Result{Speakers: []d.Speaker{{ID: id, Name: name}}} }
	r, err := d.Merge("r", named("a", ""), named("b", "Ben"), named("a", "Ana"), named("b", "Bea"), named("a", "Ana"), named("b", "Ben"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []d.Speaker{{ID: "a", Name: "Ana"}, {ID: "b"}}; !reflect.DeepEqual(r.Speakers, want) {
		t.Fatalf("got %+v, want %+v", r.Speakers, want)
	}
}

func TestMergeKeepsMeasuredSilence(t *testing.T) {
	r, err := d.Merge("r", d.Result{}, d.Result{Activity: []d.Interval{}})
	if err != nil || r.Activity == nil || len(r.Activity) != 0 {
		t.Fatalf("activity %#v: %v", r.Activity, err)
	}
}

func TestMergeAcceptsInputAtLimits(t *testing.T) {
	half := d.Result{
		Words: make([]d.Unit, d.MaxUnits/2), Turns: make([]d.Turn, d.MaxUnits/2), Activity: make([]d.Interval, d.MaxUnits/2),
	}
	for i := range half.Words {
		// Both inputs share every speaker, so together they are at the limit.
		id := fmt.Sprint(i % d.MaxSpeakers)
		half.Words[i] = d.Unit{Text: "x", SpeakerID: id}
		half.Turns[i] = d.Turn{Text: "x", SpeakerID: id, OriginalSpeakerID: id}
		half.Activity[i] = d.Interval{SpeakerID: id, Span: d.Span{End: 1}}
	}
	r, err := d.Merge("r", half, half)
	if err != nil || len(r.Words) != d.MaxUnits || len(r.Turns) != d.MaxUnits || len(r.Activity) != d.MaxUnits || len(r.Speakers) != d.MaxSpeakers {
		t.Fatalf("words=%d turns=%d activity=%d speakers=%d: %v", len(r.Words), len(r.Turns), len(r.Activity), len(r.Speakers), err)
	}

	// Words and turns have separate text budgets. A line break joins the turns.
	text := strings.Repeat("x", d.MaxTextBytes/2)
	r, err = d.Merge("r",
		d.Result{Words: []d.Unit{{Text: text}}, Turns: []d.Turn{{Text: text}}},
		d.Result{Words: []d.Unit{{Text: text}}, Turns: []d.Turn{{Text: text[1:]}}},
	)
	if err != nil || len(r.Text) != d.MaxTextBytes {
		t.Fatalf("text=%d: %v", len(r.Text), err)
	}
}

func TestMergeRejectsInvalidOrOversizedInput(t *testing.T) {
	half := strings.Repeat("x", d.MaxTextBytes/2)
	units := make([]d.Unit, d.MaxUnits/2+1)
	turns := make([]d.Turn, len(units))
	intervals := make([]d.Interval, len(units))
	for i := range units {
		units[i].Text = "x"
		intervals[i].End = 1
	}
	var speakers [2]d.Result
	for i := range d.MaxSpeakers + 1 {
		speakers[i%2].Speakers = append(speakers[i%2].Speakers, d.Speaker{ID: fmt.Sprint(i)})
	}
	full := d.Result{Speakers: append(slices.Clone(speakers[0].Speakers), speakers[1].Speakers...)[:d.MaxSpeakers]}
	for name, inputs := range map[string][]d.Result{
		"no results":           nil,
		"too many units":       {{Words: units}, {Segments: units}},
		"too many turns":       {{Turns: turns}, {Turns: turns}},
		"too much speech":      {{Activity: intervals}, {Activity: intervals}},
		"too much text":        {{Turns: []d.Turn{{Text: half}}}, {Turns: []d.Turn{{Text: half}}}},
		"too much speech text": {{Words: []d.Unit{{Text: half}}}, {Segments: []d.Unit{{Text: half}, {Text: "x"}}}},
		"too many people":      speakers[:],
		"extra unit speaker":   {full, {Words: []d.Unit{{Text: "x", SpeakerID: "extra"}}}},
		"extra turn speaker":   {full, {Turns: []d.Turn{{Text: "x", OriginalSpeakerID: "extra"}}}},
		"extra active speaker": {full, {Activity: []d.Interval{{SpeakerID: "extra", Span: d.Span{End: 1}}}}},
		"empty speaker":        {{Speakers: []d.Speaker{{}}}},
		"invalid name":         {{Speakers: []d.Speaker{{ID: "a", Name: "a\nb"}}}},
		"invalid speaker":      {{Turns: []d.Turn{{Text: "x", SpeakerID: "a\nb"}}}},
		"invalid timing":       {{Turns: []d.Turn{{Text: "x", Timing: &d.Span{Start: 2, End: 1}}}}},
		"invalid activity":     {{Activity: []d.Interval{{}}}},
	} {
		if _, err := d.Merge("r", inputs...); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if _, err := d.Merge("a\nb", d.Result{}); err == nil {
		t.Error("accepted invalid recording ID")
	}
}

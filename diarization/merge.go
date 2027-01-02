package diarization

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
)

// Merge combines results that share a time origin, such as separate
// microphone and system audio tracks, into one chronological [Result].
// Inputs are not modified and may have different recording IDs. The merged
// result takes recordingID.
//
// All inputs share one speaker ID namespace: the same ID means the same
// speaker. Give each track distinct IDs before merging if its recognizer
// numbers speakers independently. Names are kept, except that a speaker with
// conflicting names returns to the default label. Corrections to turns are
// kept and can still be reset.
//
// Turns, words and segments are ordered by start time, with ties in argument
// order. Untimed ones stay beside their timed neighbors from the same input,
// and inputs without any times go last. [Result.Text] holds one turn per line.
//
// Activity combines the measured intervals of every input that has them. It
// stays nil only if no input was measured. Turn times never stand in for
// missing measurements, so [WhoSpokeWhen] omits speakers from unmeasured
// inputs when another input has activity.
//
// The package limits apply to the merged result.
func Merge(recordingID string, results ...Result) (Result, error) {
	if !validLabel(recordingID) {
		return Result{}, errors.New("invalid recording ID")
	}
	if len(results) == 0 {
		return Result{}, errors.New("no results to merge")
	}
	if err := checkMergeLimits(results); err != nil {
		return Result{}, err
	}
	merged := Result{RecordingID: recordingID}
	if err := merged.mergeSpeakers(results); err != nil {
		return Result{}, err
	}

	var words, segments [][]Unit
	var turns [][]Turn
	for _, r := range results {
		words = append(words, r.Words)
		segments = append(segments, r.Segments)
		turns = append(turns, r.Turns)
		if r.Activity != nil {
			if merged.Activity == nil {
				// Keep measured silence distinct from missing measurements.
				merged.Activity = []Interval{}
			}
			merged.Activity = append(merged.Activity, r.Activity...)
		}
	}
	unitTiming := func(u Unit) *Span { return u.Timing }
	units, err := Transcript{
		RecordingID: recordingID,
		Words:       chronological(words, unitTiming),
		Segments:    chronological(segments, unitTiming),
	}.snapshot()
	if err != nil {
		return Result{}, err
	}
	merged.Words, merged.Segments = units.Words, units.Segments
	for _, s := range units.Speakers {
		if err := merged.addSpeaker(s.ID); err != nil {
			return Result{}, err
		}
	}

	if err := (Activity{RecordingID: recordingID, Intervals: merged.Activity}).Validate(); err != nil {
		return Result{}, err
	}
	slices.SortStableFunc(merged.Activity, func(x, y Interval) int { return cmp.Compare(x.Start, y.Start) })
	for _, iv := range merged.Activity {
		if err := merged.addSpeaker(iv.SpeakerID); err != nil {
			return Result{}, err
		}
	}

	merged.Turns = chronological(turns, func(t Turn) *Span { return t.Timing })
	if err := merged.adoptTurns(); err != nil {
		return Result{}, err
	}
	return merged, nil
}

// checkMergeLimits rejects inputs whose combination exceeds the package limits
// before Merge copies or sorts them. Shared speakers count once.
func checkMergeLimits(results []Result) error {
	units, turns, intervals := 0, 0, 0
	for _, r := range results {
		units += len(r.Words) + len(r.Segments)
		turns += len(r.Turns)
		intervals += len(r.Activity)
		if units > MaxUnits || turns > MaxUnits || intervals > MaxUnits {
			return errors.New("too many units, turns, or activity intervals")
		}
	}
	// Turns repeat the units' text, so each has its own budget. Turns also
	// count the line breaks between them in Result.Text.
	unitText, turnText := 0, -1
	var roster Result
	for _, r := range results {
		for _, s := range r.Speakers {
			if err := roster.addSpeaker(s.ID); err != nil {
				return err
			}
		}
		for _, items := range [][]Unit{r.Words, r.Segments} {
			for _, u := range items {
				if unitText += len(u.Text); unitText > MaxTextBytes {
					return errors.New("too much text")
				}
				if err := roster.addSpeaker(u.SpeakerID); err != nil {
					return err
				}
			}
		}
		for _, t := range r.Turns {
			if turnText += len(t.Text) + 1; turnText > MaxTextBytes {
				return errors.New("too much text")
			}
			for _, id := range []string{t.SpeakerID, t.OriginalSpeakerID} {
				if err := roster.addSpeaker(id); err != nil {
					return err
				}
			}
		}
		for _, iv := range r.Activity {
			if err := roster.addSpeaker(iv.SpeakerID); err != nil {
				return err
			}
		}
	}
	return nil
}

// mergeSpeakers builds the roster in input order, which default labels follow.
func (r *Result) mergeSpeakers(results []Result) error {
	conflicts := map[string]bool{}
	for _, source := range results {
		for _, s := range source.Speakers {
			if s.ID == "" {
				return errors.New("invalid speaker ID")
			}
			if err := r.addSpeaker(s.ID); err != nil {
				return err
			}
			name := strings.TrimSpace(s.Name)
			if name == "" || conflicts[s.ID] {
				continue
			}
			if current := r.Speakers[r.index(s.ID)].Name; current != "" && current != name {
				conflicts[s.ID] = true
				name = ""
			}
			if err := r.Rename(s.ID, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// adoptTurns validates and detaches merged turns and derives Text from them.
// checkMergeLimits has already bounded their number and text.
func (r *Result) adoptTurns() error {
	var text strings.Builder
	for i := range r.Turns {
		t := &r.Turns[i]
		if !validText(t.Text) || (t.Timing != nil && !t.Timing.valid()) {
			return errors.New("invalid turn")
		}
		for _, id := range []string{t.SpeakerID, t.OriginalSpeakerID} {
			if err := r.addSpeaker(id); err != nil {
				return err
			}
		}
		t.Timing = copySpan(t.Timing)
		if line := strings.TrimSpace(t.Text); line != "" {
			if text.Len() > 0 {
				text.WriteByte('\n')
			}
			text.WriteString(line)
		}
	}
	r.Text = text.String()
	return nil
}

// chronological joins sources in stable start order. An untimed item sorts
// with the timed item before it in its source, or the first one after it if
// there is none, so a missing time never moves it away from its context.
func chronological[T any](sources [][]T, timing func(T) *Span) []T {
	type entry struct {
		item  T
		start float64
	}
	var entries []entry
	for _, items := range sources {
		start := math.Inf(1)
		if i := slices.IndexFunc(items, func(item T) bool { return timing(item) != nil }); i >= 0 {
			start = timing(items[i]).Start
		}
		for _, item := range items {
			if span := timing(item); span != nil {
				start = span.Start
			}
			entries = append(entries, entry{item, start})
		}
	}
	slices.SortStableFunc(entries, func(x, y entry) int { return cmp.Compare(x.start, y.start) })
	var out []T
	for _, e := range entries {
		out = append(out, e.item)
	}
	return out
}

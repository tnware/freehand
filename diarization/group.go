package diarization

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrTextMismatch means the transcript cannot be faithfully divided among its units.
var ErrTextMismatch = errors.New("transcript units do not match source text")

// Group derives turns from words, or from segments if words are absent.
// Adjacent words from the same speaker share a turn unless a measured
// pause lasts at least 1.5 seconds. Segment boundaries always start a turn.
//
// Supply Text to retain the original spacing and punctuation. The units
// must match in order and case, with only punctuation or whitespace in
// the gaps. Otherwise Group returns [ErrTextMismatch]. With no Text, Group
// joins units with spaces for display and leaves [Result.Text] empty.
func Group(t Transcript) (Result, error) {
	r, err := t.snapshot()
	if err != nil {
		return Result{}, err
	}
	if err = r.group(); err != nil {
		return Result{}, err
	}
	return r, nil
}

// Validate checks a standalone segmentation, allowing silence, overlap, and
// anonymous activity. Sort order is immaterial.
func (a Activity) Validate() error {
	if !validLabel(a.RecordingID) || len(a.Intervals) > MaxUnits {
		return errors.New("invalid or oversized activity")
	}
	var roster Result
	for _, iv := range a.Intervals {
		if !iv.Span.valid() {
			return errors.New("invalid activity interval")
		}
		if err := roster.addSpeaker(iv.SpeakerID); err != nil {
			return err
		}
	}
	return nil
}

// Align fills only missing attributions, and only when exactly one known
// speaker overlaps a timed unit and there is no anonymous overlap. Silence,
// ambiguity and untimed units stay unknown. Inputs must have the same nonempty
// recording key and time origin. Existing source labels are never overwritten.
func Align(t Transcript, a Activity) (Result, error) {
	if strings.TrimSpace(t.RecordingID) == "" || a.RecordingID != t.RecordingID {
		return Result{}, errors.New("recording IDs must match")
	}
	if err := a.Validate(); err != nil {
		return Result{}, err
	}
	r, err := t.snapshot()
	if err != nil {
		return Result{}, err
	}
	// A non-nil empty slice represents measured silence, distinct from Group.
	r.Activity = append([]Interval{}, a.Intervals...)
	slices.SortStableFunc(r.Activity, func(x, y Interval) int { return cmp.Compare(x.Start, y.Start) })
	// Union each speaker's runs for logarithmic overlap checks. Preserve the
	// original measurements, including simultaneous speakers, on the result.
	tracks := map[string][]Span{}
	for _, iv := range r.Activity {
		if err := r.addSpeaker(iv.SpeakerID); err != nil {
			return Result{}, err
		}
		spans := tracks[iv.SpeakerID]
		if n := len(spans); n > 0 && iv.Start <= spans[n-1].End {
			spans[n-1].End = max(spans[n-1].End, iv.End)
		} else {
			tracks[iv.SpeakerID] = append(spans, iv.Span)
		}
	}
	for _, units := range [][]Unit{r.Words, r.Segments} {
		for i, u := range units {
			if u.SpeakerID == "" && u.Timing != nil {
				units[i].SpeakerID = uniqueOverlap(*u.Timing, tracks)
			}
		}
	}
	if err = r.group(); err != nil {
		return Result{}, err
	}
	return r, nil
}

func uniqueOverlap(t Span, tracks map[string][]Span) string {
	var id string
	for speaker, spans := range tracks {
		// Find the first span whose end lies strictly after the start.
		i, _ := slices.BinarySearchFunc(spans, t.Start, func(s Span, start float64) int {
			if s.End <= start {
				return -1
			}
			return 1
		})
		if i < len(spans) && spans[i].Start < t.End {
			if id != "" || speaker == "" {
				return ""
			}
			id = speaker
		}
	}
	return id
}

func (r *Result) group() error {
	units := r.Words
	if len(units) == 0 {
		units = r.Segments
	}
	if len(units) == 0 {
		if r.Text != "" {
			r.Turns = []Turn{{Text: r.Text}}
		}
		return nil
	}
	text, starts, err := sourceOffsets(r.Text, units)
	if err != nil {
		return err
	}
	for i := 0; i < len(units); {
		u := units[i]
		timing := copySpan(u.Timing)
		j := i + 1
		// Keep segment boundaries and pauses as separate correction targets.
		for len(r.Words) > 0 && j < len(units) && units[j].SpeakerID == u.SpeakerID {
			next := units[j].Timing
			// Untimed normalized words can belong to the same known speaker.
			// Only measured words contribute to the range. Keep unknown,
			// untimed text separate from a timed but unattributed run.
			if u.SpeakerID == "" && (timing == nil) != (next == nil) {
				break
			}
			if timing == nil {
				timing = copySpan(next)
			} else if next != nil {
				if next.Start-timing.End >= 1.5 {
					break
				}
				timing.Start = min(timing.Start, next.Start)
				timing.End = max(timing.End, next.End)
			}
			j++
		}
		r.Turns = append(r.Turns, Turn{
			Text:   strings.TrimSpace(text[starts[i]:starts[j]]),
			Timing: timing, SpeakerID: u.SpeakerID, OriginalSpeakerID: u.SpeakerID,
		})
		i = j
	}
	return nil
}

func sourceOffsets(text string, units []Unit) (string, []int, error) {
	starts := make([]int, len(units)+1)
	if text == "" {
		var b strings.Builder
		for i, u := range units {
			if i > 0 {
				b.WriteByte(' ')
			}
			starts[i] = b.Len()
			b.WriteString(u.Text)
		}
		starts[len(units)] = b.Len()
		return b.String(), starts, nil
	}
	cursor := 0
	for i, u := range units {
		token := strings.TrimSpace(u.Text)
		at := strings.Index(text[cursor:], token)
		if at < 0 {
			return "", nil, ErrTextMismatch
		}
		boundary, ok := gapBoundary(text[cursor : cursor+at])
		if !ok {
			return "", nil, ErrTextMismatch
		}
		if i > 0 {
			starts[i] = cursor + boundary
		}
		cursor += at + len(token)
	}
	if _, ok := gapBoundary(text[cursor:]); !ok {
		return "", nil, ErrTextMismatch
	}
	starts[len(units)] = len(text)
	return text, starts, nil
}

// gapBoundary rejects missing speech and returns the byte offset where
// opening punctuation belongs to the following unit. A straight quote
// can face either way, so treat it as opening only after whitespace.
func gapBoundary(gap string) (int, bool) {
	boundary := 0
	afterSpace := false
	for i, r := range gap {
		if unicode.IsSpace(r) {
			afterSpace = true
			continue
		}
		if !unicode.IsPunct(r) {
			return 0, false
		}
		opens := unicode.In(r, unicode.Ps, unicode.Pi) || (afterSpace && (r == '"' || r == '\''))
		if !opens {
			boundary = i + utf8.RuneLen(r)
		}
		afterSpace = false
	}
	return boundary, true
}

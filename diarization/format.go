package diarization

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Rename changes one speaker throughout this result. An empty name resets it.
func (r *Result) Rename(id, name string) error {
	i := r.index(id)
	if i < 0 || id == "" {
		return errors.New("unknown speaker")
	}
	if !validLabel(name) || utf8.RuneCountInString(name) > MaxNameRunes {
		return errors.New("choose a single-line name of up to 48 characters")
	}
	r.Speakers[i].Name = strings.TrimSpace(name)
	return nil
}

// Reassign changes one turn without altering source units or activity. An
// empty ID marks it unknown. Reuse OriginalSpeakerID to undo one correction.
func (r *Result) Reassign(index int, id string) error {
	if index < 0 || index >= len(r.Turns) {
		return errors.New("unknown turn")
	}
	if id != "" && r.index(id) < 0 {
		return errors.New("unknown speaker")
	}
	r.Turns[index].SpeakerID = id
	return nil
}

// ResetAssignments undoes turn corrections without resetting display names.
func (r *Result) ResetAssignments() {
	for i := range r.Turns {
		r.Turns[i].SpeakerID = r.Turns[i].OriginalSpeakerID
	}
}

// DisplayName returns a local default or name, disambiguating duplicate labels.
func (r Result) DisplayName(id string) string {
	return speakerLabel(r.labels(), id)
}

func speakerLabel(labels map[string]string, id string) string {
	if label := labels[id]; label != "" {
		return label
	}
	return "Unknown"
}

func (r Result) labels() map[string]string {
	counts := map[string]int{"Unknown": 1}
	labels := map[string]string{}
	for i, s := range r.Speakers {
		label := s.Name
		if label == "" {
			label = "Speaker " + strconv.Itoa(i+1)
		}
		counts[label]++
		labels[s.ID] = label
	}
	for i, s := range r.Speakers {
		label := labels[s.ID]
		if counts[label] > 1 {
			suffix := " (" + strconv.Itoa(i+1) + ")"
			for counts[label] > 0 {
				label += suffix
			}
			counts[label]++
			labels[s.ID] = label
		}
	}
	return labels
}

const (
	// WordsOnly returns the supplied transcript text verbatim, even if empty.
	WordsOnly = "words"
	// Combined shows one line per turn with the current speaker label.
	Combined = "combined"
	// WhoSpokeWhen lists measured activity, falling back to turn times
	// only when no activity was supplied. Measured silence yields no lines.
	WhoSpokeWhen = "activity"
)

// FormatOptions requires a View of [WordsOnly], [Combined], or [WhoSpokeWhen].
// Timestamps adds known start times to [Combined]. Unknown times never
// default to zero.
type FormatOptions struct {
	// View selects the layout.
	View string
	// Timestamps adds start times to [Combined].
	Timestamps bool
}

// Format returns the original text or a presentation of the current edits.
// WhoSpokeWhen uses measured activity when present, otherwise turn timings.
// It never infers changes to measured activity from a turn correction.
func (r Result) Format(o FormatOptions) (string, error) {
	switch o.View {
	case WordsOnly:
		return r.Text, nil
	case Combined, WhoSpokeWhen:
	default:
		return "", errors.New("unknown transcript view")
	}
	if len(r.Turns) > MaxUnits || len(r.Activity) > MaxUnits || len(r.Speakers) > MaxSpeakers {
		return "", errors.New("oversized result")
	}
	labels := r.labels()
	var b strings.Builder
	line := func(id, text string, span *Span) error {
		if span != nil && !span.valid() {
			return errors.New("invalid timestamp")
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		if o.View == Combined && o.Timestamps && span != nil {
			b.WriteString("[" + timestamp(span.Start) + "] ")
		}
		b.WriteString(speakerLabel(labels, id))
		if o.View == WhoSpokeWhen {
			b.WriteString("  ")
			if span == nil {
				b.WriteString("Time unavailable")
			} else {
				b.WriteString(timestamp(span.Start) + "–" + timestamp(span.End))
			}
		} else {
			b.WriteString(": ")
			if len(text) > MaxTextBytes {
				return errors.New("oversized turn")
			}
			b.WriteString(text)
		}
		if b.Len() > MaxTextBytes {
			return errors.New("formatted result is too large")
		}
		return nil
	}
	if o.View == WhoSpokeWhen && r.Activity != nil {
		for _, iv := range r.Activity {
			if err := line(iv.SpeakerID, "", &iv.Span); err != nil {
				return "", err
			}
		}
	} else {
		for _, t := range r.Turns {
			if err := line(t.SpeakerID, t.Text, t.Timing); err != nil {
				return "", err
			}
		}
	}
	return b.String(), nil
}

func timestamp(seconds float64) string {
	ms := int64(math.Round(seconds * 1000))
	s := ms / 1000
	stamp := fmt.Sprintf("%02d:%02d", s/60, s%60)
	if s >= 3600 {
		stamp = fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	if ms%1000 != 0 {
		stamp += strings.TrimRight(fmt.Sprintf(".%03d", ms%1000), "0")
	}
	return stamp
}

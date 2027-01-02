// Package diarization groups words or segments into speaker turns and
// matches timed transcripts to speaker activity. It works offline on data
// from any recognizer. For audio uploads, see [go.tnw.sh/freehand/inference].
//
// # Building turns
//
// Use [Group] when the recognizer already labels speakers. Supply the
// original [Transcript.Text] and words in reading order. If there are no
// words, each segment becomes a turn. An empty speaker ID means unknown.
//
// Use [Align] when the transcript and speaker activity come from separate
// sources. Give them the same nonempty RecordingID, time origin, and speaker
// ID namespace. Times are seconds from the start of the recording. Only
// unambiguous overlaps fill missing labels. An ID identifies a speaker
// within one recording and cannot identify that person in other recordings.
//
// Use [Merge] to combine results from separate tracks of one recording.
//
// # Reviewing a transcript
//
// Use [Result.Rename] to name a speaker or [Result.Reassign] to correct
// one turn. Call [Result.Clone] before editing a shared result. Corrections
// leave the source text, recognition units, and measured activity intact.
// Choose a view explicitly when calling [Result.Format].
package diarization

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits apply to one recording. Words and segments share the unit and
// text budgets. Activity has a separate limit of MaxUnits intervals.
const (
	MaxUnits     = 100_000
	MaxSpeakers  = 64
	MaxTextBytes = 8 << 20
	MaxNameRunes = 48
)

// Span is a half-open interval in seconds from the start of the recording.
// A nil *Span means no time was reported. Zero is a valid start.
type Span struct {
	// Start is the first moment, in seconds.
	Start float64 `json:"start"`
	// End is the moment just after the last, in seconds.
	End float64 `json:"end"`
}

func (s Span) valid() bool {
	return s.Start >= 0 && s.Start < s.End && s.End <= 7*24*60*60
}

// Unit represents one word or one segment. SpeakerID is scoped to the
// recording. The empty ID means unattributed.
type Unit struct {
	// Text is the word or segment.
	Text string `json:"text"`
	// SpeakerID is the speaker, or empty when unknown.
	SpeakerID string `json:"speakerId"`
	// Timing is the time it covers, or nil when unknown.
	Timing *Span `json:"timing"`
}

// Transcript retains the authoritative text separately from recognition
// units. RecordingID is a caller-supplied correlation key for [Align].
type Transcript struct {
	// RecordingID must match the activity's ID in [Align].
	RecordingID string
	// Text is the complete transcript.
	Text string
	// Words is the recognized words in reading order.
	Words []Unit
	// Segments is the recognized segments in reading order.
	Segments []Unit
}

// Interval describes measured voice activity. Multiple speakers may overlap.
type Interval struct {
	// SpeakerID names the speaker within this recording.
	SpeakerID string `json:"speakerId"`
	// Span is the time the speaker was heard.
	Span
}

// Activity is an independent segmentation of a recording. No intervals
// denotes silence. The caller supplies the recording key, never a voice ID.
type Activity struct {
	// RecordingID must match the transcript's ID in [Align].
	RecordingID string
	// Intervals is the times when each speaker was heard.
	Intervals []Interval
}

// Speaker has a stable result-local ID and an optional editable name.
type Speaker struct {
	// ID identifies the speaker within this recording.
	ID string `json:"id"`
	// Name is a name set by [Result.Rename], or empty for the default label.
	Name string `json:"name"`
}

// Turn has a stable index even when adjacent turns are reassigned to the
// same speaker. Its optional timing describes transcript coverage only.
type Turn struct {
	// Text is the words of the turn.
	Text string `json:"text"`
	// SpeakerID is the current speaker, or empty when unknown.
	SpeakerID string `json:"speakerId"`
	// OriginalSpeakerID is the speaker before any correction.
	OriginalSpeakerID string `json:"originalSpeakerId"`
	// Timing is the time the turn covers, or nil when unknown.
	Timing *Span `json:"timing"`
}

// Result keeps source units and measured activity independent of corrections.
// Use [Group], [Align] or [Merge] to construct it and [Result.Clone] before editing.
type Result struct {
	// RecordingID is the ID supplied with the transcript.
	RecordingID string `json:"recordingId"`
	// Text is the original transcript text, or the turns joined by [Merge].
	Text string `json:"text"`
	// Words is the recognizer's words, unaffected by corrections.
	Words []Unit `json:"words"`
	// Segments is the recognizer's segments, unaffected by corrections.
	Segments []Unit `json:"segments"`
	// Activity is nil (omitted in JSON) without measurements. A non-nil
	// empty slice (an empty JSON array) represents measured silence.
	Activity []Interval `json:"activity,omitzero"`
	// Speakers is the speakers in this recording and their names.
	Speakers []Speaker `json:"speakers"`
	// Turns is the transcript split by speaker, in reading order.
	Turns []Turn `json:"turns"`
}

func copySpan(s *Span) *Span {
	if s == nil {
		return nil
	}
	return new(*s)
}

func copyUnits(units []Unit) []Unit {
	out := slices.Clone(units)
	for i := range out {
		out[i].Timing = copySpan(out[i].Timing)
	}
	return out
}

// Clone returns a fully detached snapshot.
func (r Result) Clone() Result {
	r.Words = copyUnits(r.Words)
	r.Segments = copyUnits(r.Segments)
	r.Activity = slices.Clone(r.Activity)
	r.Speakers = slices.Clone(r.Speakers)
	r.Turns = slices.Clone(r.Turns)
	for i := range r.Turns {
		r.Turns[i].Timing = copySpan(r.Turns[i].Timing)
	}
	return r
}

func validLabel(s string) bool {
	return len(s) <= 256 && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) < 0
}

func validText(s string) bool {
	return len(s) <= MaxTextBytes && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (r *Result) addSpeaker(id string) error {
	if id == "" {
		return nil
	}
	if !validLabel(id) || strings.TrimSpace(id) != id {
		return errors.New("invalid speaker ID")
	}
	if r.index(id) >= 0 {
		return nil
	}
	if len(r.Speakers) >= MaxSpeakers {
		return errors.New("too many speakers")
	}
	r.Speakers = append(r.Speakers, Speaker{ID: id})
	return nil
}

func (r Result) index(id string) int {
	return slices.IndexFunc(r.Speakers, func(s Speaker) bool { return s.ID == id })
}

func (t Transcript) snapshot() (Result, error) {
	if !validLabel(t.RecordingID) || !validText(t.Text) || len(t.Words)+len(t.Segments) > MaxUnits {
		return Result{}, errors.New("invalid or oversized transcript")
	}
	r := Result{RecordingID: t.RecordingID, Text: t.Text}
	total := 0
	for _, units := range [][]Unit{t.Words, t.Segments} {
		for _, u := range units {
			total += len(u.Text)
			if total > MaxTextBytes || !validText(u.Text) || strings.TrimSpace(u.Text) == "" || (u.Timing != nil && !u.Timing.valid()) {
				return Result{}, errors.New("invalid or oversized transcript unit")
			}
			if err := r.addSpeaker(u.SpeakerID); err != nil {
				return Result{}, err
			}
		}
	}
	r.Words = copyUnits(t.Words)
	r.Segments = copyUnits(t.Segments)
	return r, nil
}

package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
	"go.tnw.sh/freehand/speechlanguage"
)

func configureNeMo(ctx context.Context, conn *websocket.Conn, cfg Options, created wireEvent) error {
	if cfg.Model != "" && created.Session.Model != cfg.Model {
		return &Error{Kind: KindUnexpectedResponse, Message: "the realtime server loaded a different model; refresh its model selection"}
	}
	if cfg.Language == "" {
		cfg.Language = "auto"
	}
	phrases := []string{}
	for line := range strings.SplitSeq(cfg.Nemotron.Vocabulary, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			phrases = append(phrases, line)
		}
	}
	nemo := cfg.TranscriptionOptions.NeMo
	options := map[string]any{"sample_rate": pcm.SampleRate, "language": cfg.Language, "automatic_punctuation": !nemo.DisablePunctuation, "verbatim": !nemo.Normalize, "profanity_filter": nemo.ProfanityFilter, "speaker_diarization": false}
	if nemo.EndpointingMilliseconds != 0 {
		options["endpointing_ms"] = nemo.EndpointingMilliseconds
	}
	if len(phrases) > 0 {
		options["speech_contexts"] = []any{map[string]any{"phrases": phrases, "boost": cfg.Nemotron.Boost}}
	}
	message, _ := json.Marshal(map[string]any{"type": "session.update", "session": options})
	if err := conn.Write(ctx, websocket.MessageText, message); err != nil {
		return connectionFailure(ctx, err, "realtime server configuration could not be sent")
	}
	updated, err := readEvent(ctx, conn)
	if err != nil {
		return err
	}
	if updated.Type != "session.updated" {
		return &Error{Kind: KindUnexpectedResponse, Message: "realtime server configuration was not accepted"}
	}
	return nil
}

func (s *Session) readNeMo(guard credentialGuard, publish func(Update)) Result {
	update := Update{Turn: 1}
	var languages []string
	seen := make(map[string][32]byte)
	for {
		event, err := readEvent(s.ctx, s.conn)
		if err != nil {
			return Result{Err: err}
		}
		switch event.Type {
		case "conversation.item.input_audio_transcription.delta":
			if len(update.Final)+len(update.Partial)+len(event.Delta) > MaxTranscriptBytes {
				return Result{Err: &Error{Kind: KindResponseTooLarge, Message: "live transcript exceeded its size limit"}}
			}
			update.Finalized = false
			update.EventID = ""
			update.Partial += event.Delta
			if err := guard.check(update.Partial, update.Final+" "+update.Partial); err != nil {
				return Result{Err: err}
			}
			if event.Delta != "" && publish != nil {
				publish(update)
			}
		case "conversation.item.input_audio_transcription.completed":
			if event.Transcript == nil {
				return Result{Err: &Error{Kind: KindMalformedResponse, Message: "realtime final was missing its transcript"}}
			}
			// The qualified server assigns event_id before sending each final.
			// Retain only bounded IDs and payload digests, never duplicate text.
			if len(event.EventID) > 256 {
				return Result{Err: &Error{Kind: KindMalformedResponse, Message: "realtime final event identity exceeded its limit"}}
			}
			if event.EventID != "" {
				if err := guard.check(event.EventID); err != nil {
					return Result{Err: err}
				}
				payload, _ := json.Marshal([]any{event.Transcript, event.Language, event.Languages})
				digest := sha256.Sum256(payload)
				if prior, ok := seen[event.EventID]; ok {
					if prior != digest {
						return Result{Err: &Error{Kind: KindMalformedResponse, Message: "realtime final event identity was reused"}}
					}
					continue
				}
				if len(seen) >= 1024 {
					return Result{Err: &Error{Kind: KindResponseTooLarge, Message: "live transcript exceeded its turn limit"}}
				}
				seen[event.EventID] = digest
			}
			if err := guard.check(append(event.Languages, event.Language, *event.Transcript)...); err != nil {
				return Result{Err: err}
			}
			text, detected := modelprofile.StripNemotronLanguageTag(*event.Transcript)
			for _, candidate := range append(event.Languages, event.Language, detected) {
				if speechlanguage.Unspecified(candidate) {
					continue
				}
				// Structured fields are optional in newer servers. Retain only qualified
				// locale codes; unknown evidence blocks language-restricted cleanup without
				// publishing arbitrary peer strings or reflected credentials.
				if modelprofile.ValidateNemotron(candidate, modelprofile.NemotronOptions{}) != nil {
					candidate = "mul"
				}
				languages = speechlanguage.MergeDetected(languages, []string{candidate})
			}
			if len(update.Final)+len(text)+1 > MaxTranscriptBytes || update.Turn > 1024 {
				return Result{Err: &Error{Kind: KindResponseTooLarge, Message: "live transcript exceeded its size limit"}}
			}
			update.Final = strings.TrimSpace(update.Final + " " + text)
			if err := guard.check(update.Final); err != nil {
				return Result{Err: err}
			}
			update.Partial = ""
			update.Finalized = true
			update.EventID = event.EventID
			update.Turn++
			if publish != nil {
				publish(update)
			}
		case "input_audio_buffer.committed":
			if !s.committed.Load() || update.Turn == 1 || update.Partial != "" {
				return Result{Err: &Error{Kind: KindIncompleteResponse, Message: "realtime completion was missing its final transcript"}}
			}
			return Result{Text: update.Final, Languages: languages}
		case "error", "input_audio_buffer.cleared":
			return Result{Err: &Error{Kind: KindResponse, Message: "realtime server could not finish this recording"}}
		}
	}
}

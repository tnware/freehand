package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/pcm"
)

// The server resamples to the rate its model needs.
func configureLlama(ctx context.Context, conn *websocket.Conn) error {
	message := `{"type":"session.update","session":{"type":"transcription","audio":{"input":{"format":{"type":"audio/pcm","rate":` + strconv.Itoa(pcm.SampleRate) + `}}}}}`
	if conn.Write(ctx, websocket.MessageText, []byte(message)) != nil {
		return errors.New("realtime server configuration was not accepted")
	}
	kind, reply, err := conn.Read(ctx)
	var updated struct {
		Type    string `json:"type"`
		Session struct {
			Audio struct {
				Input struct {
					Format struct {
						Rate int `json:"rate"`
					} `json:"format"`
				} `json:"input"`
			} `json:"audio"`
		} `json:"session"`
	}
	if err != nil || kind != websocket.MessageText || json.Unmarshal(reply, &updated) != nil || updated.Type != "session.updated" || updated.Session.Audio.Input.Format.Rate != pcm.SampleRate {
		return errors.New("realtime server configuration was not accepted")
	}
	return nil
}

// llama.cpp b13171 sends new text for one item and completes it after the final
// commit. It never revises earlier text. Only that completion is deliverable.
func (s *Session) readLlama(guard credentialGuard, publish func(Update)) Result {
	raw := ""
	for {
		event, err := readEvent(s.ctx, s.conn)
		if err != nil {
			return Result{Err: err}
		}
		switch event.Type {
		case "conversation.item.input_audio_transcription.delta":
			if len(raw)+len(event.Delta) > MaxTranscriptBytes {
				return Result{Err: errors.New("live transcript exceeded its size limit")}
			}
			raw += event.Delta
			text := strings.TrimSpace(raw)
			if err := guard.check(raw, text); err != nil {
				return Result{Err: err}
			}
			if publish != nil {
				publish(Update{Partial: text, Turn: 1})
			}
		case "conversation.item.input_audio_transcription.completed":
			if !s.committed.Load() || event.Transcript == nil {
				return Result{Err: errors.New("realtime server finished before recording stopped")}
			}
			if len(*event.Transcript) > MaxTranscriptBytes {
				return Result{Err: errors.New("live transcript exceeded its size limit")}
			}
			text := strings.TrimSpace(*event.Transcript)
			if err := guard.check(*event.Transcript, text); err != nil {
				return Result{Err: err}
			}
			if publish != nil {
				publish(Update{Final: text, Turn: 2})
			}
			return Result{Text: text}
		case "error":
			return Result{Err: errors.New("realtime server could not finish this recording")}
		}
	}
}

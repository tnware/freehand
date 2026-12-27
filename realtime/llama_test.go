package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

func TestLlamaProtocolAndFinalAuthority(t *testing.T) {
	const delta = `{"type":"conversation.item.input_audio_transcription.delta","item_id":"item_1","content_index":0,"delta":%s}`
	const completed = `{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_1","content_index":0,"transcript":" Two words."}`
	for scenario, stop := range map[string]string{
		"final":        completed,
		"missing-text": `{"type":"conversation.item.input_audio_transcription.completed"}`,
		"disconnect":   "",
		"error":        `{"type":"error","error":{"message":"private peer content"}}`,
		"early-final":  "",
		"oversize":     "",
		"wrong-rate":   "",
		"not-live":     "",
	} {
		t.Run(scenario, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/realtime" || r.URL.Query().Get("model") != "fixture-model" {
					t.Errorf("wrong upgrade: %s", r.URL)
				}
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(r.Context(), testwait.Limit)
				defer cancel()
				send := func(value string) { _ = c.Write(ctx, websocket.MessageText, []byte(value)) }
				if scenario == "not-live" {
					send(`{"type":"error","error":{"message":"The current model does not support realtime transcription."}}`)
					return
				}
				send(`{"type":"session.created","session":{"audio":{"input":{"format":{"type":"audio/pcm","rate":24000}}}}}`)
				_, b, err := c.Read(ctx)
				if err != nil {
					return
				}
				reply := strings.Replace(string(b), "session.update", "session.updated", 1)
				if scenario == "wrong-rate" {
					reply = strings.Replace(reply, "16000", "24000", 1)
				}
				send(reply)
				if scenario == "early-final" {
					send(completed)
					return
				}
				for {
					_, b, err := c.Read(ctx)
					if err != nil {
						return
					}
					var event struct {
						Type, Audio string
						Final       bool
					}
					if json.Unmarshal(b, &event) != nil {
						t.Error("expected JSON audio")
						return
					}
					if event.Type == "input_audio_buffer.append" {
						if frame, err := base64.StdEncoding.DecodeString(event.Audio); err != nil || len(frame) != pcm.FrameBytes {
							t.Error("wrong PCM frame")
						}
						text := []string{" Two", " words"}
						if scenario == "oversize" {
							text = []string{strings.Repeat("x", MaxTranscriptBytes), "x"}
						}
						for _, part := range text {
							value, _ := json.Marshal(part)
							send(strings.Replace(delta, "%s", string(value), 1))
						}
						continue
					}
					if event.Type != "input_audio_buffer.commit" || !event.Final {
						t.Error("wrong stop")
					}
					if stop != "" {
						send(stop)
					}
					return
				}
			}))
			defer server.Close()
			cfg := fixtureConfig(server)
			cfg.CompatibilityProfile, cfg.ModelProfile, cfg.Language = compatibility.LlamaCPP, modelprofile.VoxtralRealtime, "auto"
			var updates []Update
			s, err := Open(t.Context(), cfg, "fixture-key", func(u Update) { updates = append(updates, u) })
			if scenario == "wrong-rate" || scenario == "not-live" {
				if err == nil {
					t.Fatal("unusable session accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "early-final" {
				<-s.Failed()
			} else if !s.Input().WritePCM(make([]byte, pcm.FrameBytes)) {
				t.Fatal("frame refused")
			}
			s.Input().Close()
			result := s.Wait()
			if scenario != "final" {
				if result.Err == nil || result.Text != "" || strings.Contains(result.Err.Error(), "private") {
					t.Fatalf("unsafe failure: %#v", result)
				}
				return
			}
			if result.Err != nil || result.Text != "Two words." || result.AudioMilliseconds != 20 {
				t.Fatalf("wrong final: %#v", result)
			}
			if len(updates) != 3 || updates[0].Partial != "Two" || updates[1].Partial != "Two words" || updates[2].Final != "Two words." {
				t.Fatalf("wrong previews: %#v", updates)
			}
		})
	}
}

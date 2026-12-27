package realtime

import (
	"strings"
	"testing"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/modelprofile"
)

func BenchmarkRealtimeDelta(b *testing.B) {
	s := Session{modelProfile: modelprofile.Qwen3ASR}
	message := []byte(`{"type":"transcription.delta","delta":"word "}`)
	prefix := "language English<asr_text>" + strings.Repeat("word ", 512)
	b.ReportAllocs()
	for b.Loop() {
		e, err := decodeEvent(websocket.MessageText, message)
		if err != nil {
			b.Fatal(err)
		}
		text, _ := s.transcriptText(prefix+e.Delta, false)
		if text == "" {
			b.Fatal("empty preview")
		}
	}
}

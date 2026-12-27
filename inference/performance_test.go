package inference

import (
	"bytes"
	"io"
	"mime/multipart"
	"strings"
	"testing"

	"go.tnw.sh/freehand/compatibility"
)

func BenchmarkMultipartUpload(b *testing.B) {
	contract, err := compatibility.Resolve(compatibility.Generic, compatibility.Transcription)
	if err != nil {
		b.Fatal(err)
	}
	form := transcriptionForm{filename: "fixture.wav", model: "model", language: "en", stream: true, contract: contract}
	audio := make([]byte, 8<<20)
	b.SetBytes(int64(len(audio)))
	b.ReportAllocs()
	for b.Loop() {
		w := multipart.NewWriter(io.Discard)
		r := &progressReader{reader: bytes.NewReader(audio), total: int64(len(audio))}
		if err := form.write(w, r); err != nil {
			b.Fatal(err)
		}
		if err := w.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkResponseMetadata(b *testing.B) {
	body := []byte(`{"text":"result","language":"en","usage":{"input_tokens":32,"output_tokens":8},"timings":{"predicted_ms":12}}`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := decodeTranscriptionJSON(body, ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFileStream(b *testing.B) {
	const delta = "data: {\"type\":\"transcript.text.delta\",\"delta\":\"word \"}\n\n"
	const done = "data: {\"type\":\"transcript.text.done\",\"text\":\"final\"}\n\n"
	data := strings.Repeat(delta, 512) + done
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := readTranscriptionSSE(b.Context(), strings.NewReader(data), "fixture-key", nil); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzTranscriptionFinality(f *testing.F) {
	f.Add("data: {\"type\":\"transcript.text.delta\",\"delta\":\"draft\"}\n\n")
	f.Add("data: {\"type\":\"transcript.text.done\",\"text\":\"final\"}\n\n")
	f.Add("data: {\"text\":\"segment\"}\n\n")
	f.Fuzz(func(t *testing.T, body string) {
		if len(body) > 64<<10 {
			return
		}
		const key = "fixture-key"
		var preview strings.Builder
		result, err := readTranscriptionSSE(t.Context(), strings.NewReader(body), key, func(s string) { preview.WriteString(s) })
		if strings.Contains(preview.String(), key) || strings.Contains(result.Text, key) {
			t.Fatal("credential in output")
		}
		if err == nil {
			late := "\n\ndata: {\"type\":\"transcript.text.delta\",\"delta\":\"late\"}\n\n"
			if _, err := readTranscriptionSSE(t.Context(), strings.NewReader(body+late), key, nil); err == nil {
				t.Fatal("accepted unfinished or post-final data")
			}
		}
	})
}

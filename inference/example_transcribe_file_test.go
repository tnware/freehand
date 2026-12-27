package inference_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/diarization"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

// Request speaker labels in the same upload as transcription.
func ExampleClient_TranscribeFile_diarization() {
	// A local fixture stands in for NeMo with Parakeet and a diarizer loaded.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("diarization") != "true" {
			http.Error(w, "missing diarization", http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"text":"Ready? Yes.","words":[
			{"word":"Ready","start":0,"end":0.8,"speaker":1},
			{"word":"Yes","start":1,"end":1.5,"speaker":2}]}`)
	}))
	defer server.Close()
	wav, err := pcm.PCM16WAV(make([]byte, 2*pcm.SampleRate*2), pcm.SampleRate, 1)
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	result, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint:             inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true},
		CompatibilityProfile: compatibility.NeMoSpeechV1,
		ModelProfile:         modelprofile.ParakeetTDT,
		Diarization:          true,
		Filename:             "meeting.wav",
		Reader:               bytes.NewReader(wav),
		Size:                 int64(len(wav)),
	})
	if err != nil {
		panic(err)
	}
	if result.Diarization == nil {
		// The server returned a transcript without usable speaker labels.
		fmt.Println(result.Text)
		return
	}
	text, err := result.Diarization.Format(diarization.FormatOptions{
		View: diarization.Combined, Timestamps: true,
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output:
	// [00:00] Speaker 1: Ready?
	// [00:01] Speaker 2: Yes.
}

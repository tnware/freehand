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
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

// Measure overlapping speech without requesting a transcript.
func ExampleClient_DiarizeFile() {
	// A local fixture stands in for NeMo with Nemotron 3 Diarization loaded.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"segments":[
			{"speaker":1,"start":0,"end":1.2},
			{"speaker":2,"start":1,"end":2}]}`)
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
	activity, err := client.DiarizeFile(ctx, inference.DiarizationRequest{
		Endpoint:             inference.Endpoint{BaseURL: server.URL + "/v1", AllowInsecureHTTP: true},
		CompatibilityProfile: compatibility.NeMoSpeechV1,
		ModelProfile:         modelprofile.Nemotron3Diarization,
		RecordingID:          "meeting",
		Filename:             "meeting.wav",
		Reader:               bytes.NewReader(wav),
		Size:                 int64(len(wav)),
	})
	if err != nil {
		panic(err)
	}
	for _, interval := range activity.Intervals {
		fmt.Printf("Speaker %s from %.1fs to %.1fs\n", interval.SpeakerID, interval.Start, interval.End)
	}
	// Output:
	// Speaker 1 from 0.0s to 1.2s
	// Speaker 2 from 1.0s to 2.0s
}

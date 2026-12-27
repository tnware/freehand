package inference

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/diarization"
	"go.tnw.sh/freehand/modelprofile"
)

func TestSpeakerFileContracts(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-token" || r.ContentLength <= 0 {
			t.Error("invalid envelope")
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || string(b) != "wav" {
			t.Error("wrong audio")
		}
		switch r.URL.Path {
		case "/prefix/v1/audio/transcriptions":
			if r.FormValue("response_format") != "verbose_json" || r.FormValue("diarization") != "true" || r.FormValue("stream") != "" || r.FormValue("model") != "" || r.FormValue("max_speaker_count") != "" {
				t.Error("wrong recognition options")
			}
			w.Header().Set("X-Request-ID", "recognition")
			io.WriteString(w, `{"text":"Hi, Zoë! OK.","duration":3,"words":[
    {"word":"Hi","start":0,"end":0.8,"speaker":2},
    {"word":"Zoë","start":1,"end":1.8,"speaker":1},
    {"word":"OK"}]}`)
		case "/prefix/v1/audio/diarizations":
			if len(r.MultipartForm.Value) != 0 {
				t.Error("unexpected fields")
			}
			io.WriteString(w, `{"segments":[{"start":0,"end":1.4,"speaker":2},{"start":1,"end":2,"speaker":1}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	ep := Endpoint{BaseURL: server.URL + "/prefix/v1", APIKey: "fixture-token", AllowInsecureHTTP: true}
	client := New()
	for _, profile := range []modelprofile.ID{modelprofile.Nemotron35, modelprofile.ParakeetTDT} {
		req := FileTranscriptionRequest{Endpoint: ep, CompatibilityProfile: compatibility.NeMoSpeechV1,
			ModelProfile: profile, Diarization: true, Size: 3, Reader: strings.NewReader("wav"), Filename: "file.wav"}
		result, err := client.TranscribeFile(t.Context(), req)
		if err != nil || result.Diarization == nil {
			t.Fatal(err)
		}
		d := result.Diarization
		if len(d.Turns) != 3 || d.Turns[1].Text != "Zoë!" || d.Turns[2].SpeakerID != "" || d.Turns[2].Timing != nil || d.Turns[0].SpeakerID != "2" || d.Text != result.Text || len(d.Activity) != 0 || result.Metadata.RequestCount != 1 {
			t.Fatalf("wrong transcript %+v", d)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("automatic second request")
	}
	req := DiarizationRequest{Endpoint: ep, CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.Sortformer,
		RecordingID: "local", Reader: strings.NewReader("wav"), Filename: "file.wav", Size: 3}
	a, err := client.DiarizeFile(t.Context(), req)
	if err != nil || len(a.Intervals) != 2 || a.RecordingID != "local" || a.Intervals[0].SpeakerID != "2" || calls.Load() != 3 {
		t.Fatal(a, err)
	}
	_, err = diarization.Align(diarization.Transcript{RecordingID: "local", Text: "Hi", Words: []diarization.Unit{{Text: "Hi", Timing: &diarization.Span{End: .8}}}}, a)
	if err != nil {
		t.Fatal(err)
	}
}

func TestSpeakerAdmissionBeforeUpload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected upload") }))
	defer server.Close()
	ep := Endpoint{AllowInsecureHTTP: true, BaseURL: server.URL}
	c := New()
	for _, tc := range []struct {
		name    string
		backend compatibility.ID
		model   modelprofile.ID
		stream  bool
	}{
		{"generic", compatibility.Generic, modelprofile.Generic, false},
		{"generic model", compatibility.NeMoSpeechV1, modelprofile.Generic, false},
		{"stream", compatibility.NeMoSpeechV1, modelprofile.Nemotron35, true},
		{"other backend", compatibility.VLLM, modelprofile.Qwen3ASR, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := strings.NewReader("wav")
			_, err := c.TranscribeFile(t.Context(), FileTranscriptionRequest{Endpoint: ep, Model: "m", ModelProfile: tc.model, CompatibilityProfile: tc.backend, Stream: tc.stream, Diarization: true, Size: 3, Reader: reader})
			if err == nil || reader.Len() != 3 {
				t.Fatal("unqualified recognition admitted")
			}
		})
	}
	req := DiarizationRequest{Endpoint: ep, ModelProfile: modelprofile.Sortformer, Size: 3, Reader: strings.NewReader("wav")}
	if _, err := c.DiarizeFile(t.Context(), req); err == nil {
		t.Fatal("standalone generic")
	}
	req.CompatibilityProfile = compatibility.NeMoSpeechV1
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.DiarizeFile(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSpeakerResponseBoundsAndRecovery(t *testing.T) {
	for _, payload := range []string{
		`{"text":"hello"}`, `{"text":"hello","words":[]}`, `{"text":"hello","words":[{"word":"hello"}]}`,
		`{"text":"hello","words":[{"word":"different","speaker":1}]}`,
		`{"text":"hello","words":null}`,
		`{"text":"hello","words":[{"word":"hello","start":1}]}`,
		`{"text":"hello","words":[{"word":"hello","speaker":-1}]}`,
		`{"text":"hello","words":[{"word":"hello","speaker":9}]}`,
		`{"text":"hello","words":[{"word":"hello","speaker":"unknown"}]}`,
		`{"text":"hello","words":[{"word":"hello","start":2,"end":1}]}`,
	} {
		result, err := readSpeakerTranscript(t.Context(), strings.NewReader(payload), modelprofile.Nemotron35, "")
		if err != nil || result.Text != "hello" || result.Diarization != nil {
			t.Fatal(result, err)
		}
	}
	for _, payload := range []string{
		`{"text":"a","words":[`,
		`{"text":"fixture-token","words":null}`,
		`{"text":"a","words":[{"word":"a","start":1},{"word":"fixture-token"}]}`,
		`{"text":"a","words":[{"speaker":"invalid","word":"fixture-token"}]}`,
		`{"text":"a","words":[{"word":"fixture-token","speaker":1}]}`,
		`{"text":"a","words":[{"word":"a","speaker":2,"speaker":3}]}`,
		`{"text":"a","words":[` + strings.Repeat("{},", diarization.MaxUnits) + `{}]}`,
		strings.Repeat(" ", maxFileResponse+1),
	} {
		r, err := readSpeakerTranscript(t.Context(), strings.NewReader(payload), modelprofile.ParakeetTDT, "fixture-token")
		if err == nil || r.Diarization != nil || strings.Contains(err.Error(), "fixture-token") {
			t.Fatal("unsafe response accepted", err)
		}
	}
}

func TestSpeakerRejectionGuidance(t *testing.T) {
	for _, status := range []int{400, 401, 403, 413, 422, 429, 500} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			http.Error(w, "private peer response", status)
		}))
		_, err := New().TranscribeFile(t.Context(), FileTranscriptionRequest{
			Endpoint: Endpoint{AllowInsecureHTTP: true, BaseURL: s.URL}, CompatibilityProfile: compatibility.NeMoSpeechV1,
			ModelProfile: modelprofile.Nemotron35, Diarization: true, Size: 3, Reader: strings.NewReader("wav"),
		})
		s.Close()
		failure, ok := errors.AsType[*Error](err)
		if !ok || failure.Status != status || strings.Contains(failure.Message, "private") ||
			strings.Contains(failure.Message, "speaker model") != (status == 400 || status == 422) {
			t.Errorf("status %d: %v", status, err)
		}
	}
}

func TestStandaloneSegments(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"silence", `{"segments":[]}`, true},
		{"missing", `{}`, false},
		{"null", `{"segments":null}`, false},
		{"no speaker", `{"segments":[{"start":0,"end":1}]}`, false},
		{"empty span", `{"segments":[{"start":2,"end":2,"speaker":1}]}`, false},
		{"over capacity", `{"segments":[{"start":0,"end":2,"speaker":5}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			req := DiarizationRequest{Endpoint: Endpoint{BaseURL: s.URL, AllowInsecureHTTP: true}, CompatibilityProfile: compatibility.NeMoSpeechV1,
				ModelProfile: modelprofile.Sortformer, Reader: strings.NewReader("wav"), Size: 3}
			if _, err := New().DiarizeFile(t.Context(), req); (err == nil) != tc.ok {
				t.Fatal(err)
			}
		})
	}
}

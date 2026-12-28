package managedruntime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/local"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/pcm"
)

func TestLocalFileLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	var requests atomic.Int32
	entered := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Method != "POST" || r.Header.Get("Authorization") != "" || r.FormValue("model") != "" {
			t.Error("wrong managed request")
		}
		file, h, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		file.Close()
		if h.Filename != "audio.wav" {
			t.Error("unexpected filename")
		}
		if requests.Add(1) == 3 {
			close(entered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"text":"fixture"}`))
	}))
	defer server.Close()
	defer cancel()
	f := managedruntime.LocalProviderFixture(t, managedruntime.NeMoSpeechCPP, server.URL+"/v1")
	o := local.Options{Directory: t.TempDir(), Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt"}
	if e, err := local.Open(ctx, o); e != nil || !errors.Is(err, managedruntime.ErrNotInstalled) || len(f.Downloads) != 0 || f.Launches != 0 {
		t.Fatal("implicit setup", err)
	}
	if err := (local.Installer{Backend: "cpu"}).Install(ctx, o); err != nil || f.Backend != "cpu" || !slices.Equal(f.Downloads, []string{o.Model}) || f.Launches != 0 {
		t.Fatal("setup", err)
	}

	f.StartEntered = make(chan struct{})
	aborted, abort := context.WithCancel(ctx)
	go func() {
		select {
		case <-f.StartEntered:
			abort()
		case <-ctx.Done():
		}
	}()
	if e, err := local.Open(aborted, o); e != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled startup", err)
	}
	abort()
	f.StartEntered = nil
	startup, stop := context.WithCancel(ctx)
	engine, err := local.Open(startup, o)
	stop()
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	byID := o
	byID.InstanceID = string(o.Provider)
	if _, err := local.Open(ctx, byID); !errors.Is(err, managedruntime.ErrInstallationInUse) {
		t.Fatal("installation identity", err)
	}
	if _, err := engine.OpenRealtime(ctx, local.RealtimeOptions{}, nil); err == nil || requests.Load() != 0 {
		t.Fatal("file-only model opened a live session")
	}
	path := filepath.Join(t.TempDir(), "audio.wav")
	if _, err := engine.TranscribeFile(ctx, path); !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), path) {
		t.Fatal("missing file classification or privacy")
	}
	if err := os.WriteFile(path, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.TranscribeFileWithOptions(ctx, path, local.FileOptions{Diarization: true}); err == nil || requests.Load() != 0 {
		t.Fatal("sent label request without a companion", err)
	}
	if _, err := engine.TranscribeFileWithOptions(ctx, path, local.FileOptions{MaxBytes: 2}); err == nil {
		t.Fatal("accepted oversized fixture")
	}
	if _, err := engine.TranscribeFile(startup, path); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled request", err)
	}
	for range 2 {
		if res, err := engine.TranscribeFile(ctx, path); err != nil || res.Text != "fixture" {
			t.Fatal("transcription", err)
		}
	}
	if f.Launches != 2 || requests.Load() != 2 {
		t.Fatal("did not reuse the server")
	}
	done := make(chan error, 1)
	go func() { _, err := engine.TranscribeFile(ctx, path); done <- err }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("shutdown accepted partial result")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := engine.TranscribeFile(ctx, path); !errors.Is(err, managedruntime.ErrNotReady) {
		t.Fatal("closed engine", err)
	}
	next, err := local.Open(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	f.Exit()
	if _, err := next.TranscribeFile(ctx, path); !errors.Is(err, managedruntime.ErrNotReady) {
		t.Fatal("reused dead endpoint", err)
	}
}

func TestLocalSpeakerSelection(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("diarization") != "true" {
			t.Error("labels not requested")
		}
		if calls.Add(1) == 1 {
			w.Write([]byte(`{"text":"Ready","words":[{"word":"Ready","start":0,"end":0.5,"speaker":1}]}`))
		} else {
			w.Write([]byte(`{"text":"Ready"}`))
		}
	}))
	defer server.Close()
	f := managedruntime.LocalProviderFixture(t, managedruntime.NeMoSpeechCPP, server.URL+"/v1")
	o := local.Options{Directory: t.TempDir(), Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt", DiarizationModel: "sortformer"}
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	defer cancel()
	var steps []string
	installer := local.Installer{Completed: func(op managedruntime.Operation) {
		steps = append(steps, op.Kind+op.Model)
	}}
	if err := installer.Install(ctx, o); err != nil || !slices.Equal(f.Downloads, []string{o.Model, o.DiarizationModel}) {
		t.Fatal("companion selection", err)
	}
	if !slices.Equal(steps, []string{"startup", "install", "download" + o.Model, "download" + o.DiarizationModel}) {
		t.Fatal("unexpected setup completion order", steps)
	}
	e, err := local.Open(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	path := filepath.Join(t.TempDir(), "audio.wav")
	if err := os.WriteFile(path, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		res, err := e.TranscribeFileWithOptions(ctx, path, local.FileOptions{Diarization: true})
		if err != nil || res.Text != "Ready" || (res.Diarization != nil) != want {
			t.Fatal("unexpected speaker result", err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("extra uploads")
	}
}

func TestLocalSpeechVoicePerRevision(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	defer cancel()
	audio, err := pcm.PCM16WAV(make([]byte, 320), 16000, 1)
	if err != nil {
		t.Fatal(err)
	}
	voices := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Voice, Language, Model string }
		if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "loaded speech" || req.Language != "en-US" {
			t.Error("wrong speech request")
		}
		voices <- req.Voice
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(audio)
	}))
	defer server.Close()
	f := managedruntime.LocalProviderFixture(t, managedruntime.NeMoSpeechCPP, server.URL+"/v1")
	o := local.Options{Directory: t.TempDir(), Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt", SpeechModel: "magpie-tts"}
	if err := local.Install(ctx, o); err != nil || !slices.Equal(f.Downloads, []string{o.Model, o.SpeechModel}) {
		t.Fatal("speech setup", err)
	}
	request := local.SpeechRequest{Voice: "John", Language: "en-US", Input: "fixture"}
	for _, want := range []string{"2", "John"} {
		f.SwappedVoices = want == "2"
		e, err := local.Open(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		got, err := e.SynthesizeSpeech(ctx, request)
		closeErr := e.Close()
		if err != nil || closeErr != nil || !bytes.Equal(got, audio) {
			t.Fatal("speech response", err, closeErr)
		}
		select {
		case voice := <-voices:
			if voice != want {
				t.Errorf("voice %q, want %q", voice, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestLocalInterruptedInstallReleasesOwnership(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), testwait.Limit)
	defer stop()
	f := managedruntime.LocalProviderFixture(t, managedruntime.NeMoSpeechCPP, "")
	o := local.Options{Directory: t.TempDir(), Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt"}
	aborted, cancel := context.WithCancel(ctx)
	defer cancel()
	installer := local.Installer{OpenArtifact: func(work context.Context, _ managedruntime.ArtifactRequest) (io.ReadCloser, error) {
		cancel()
		<-work.Done()
		return nil, work.Err()
	}}
	if err := installer.Install(aborted, o); !errors.Is(err, context.Canceled) || errors.Is(err, managedruntime.ErrOperationFailed) {
		t.Fatal("interrupted download", err)
	}
	installer.OpenArtifact = func(context.Context, managedruntime.ArtifactRequest) (io.ReadCloser, error) {
		return nil, &os.PathError{Op: "open", Path: "private-cache", Err: os.ErrPermission}
	}
	err := installer.Install(ctx, o)
	if !errors.Is(err, os.ErrPermission) || !errors.Is(err, managedruntime.ErrOperationFailed) || strings.Contains(err.Error(), "private-cache") {
		t.Fatal("lost failure classification or exposed source path")
	}
	if err := local.Install(ctx, o); err != nil || !slices.Equal(f.Downloads, []string{o.Model}) || f.Launches != 0 {
		t.Fatal("retry after failed download", err)
	}
}

func TestSharedManagerSpeechUsesOnlyOwnedTransport(t *testing.T) {
	c, err := managedruntime.Qualify(managedruntime.NeMoSpeechCPP, "magpie-tts", compatibility.Speech)
	if err != nil {
		t.Fatal(err)
	}
	ep := managedruntime.ResolvedEndpoint{InstanceID: "speech", Provider: managedruntime.NeMoSpeechCPP, Generation: 1, CatalogModel: "magpie-tts", BaseURL: "http://127.0.0.1:4321/v1", Model: "loaded", Contract: c}
	draft := inference.SpeechRequest{Endpoint: inference.Endpoint{BaseURL: "https://example.test", APIKey: "secret", Headers: map[string]string{"Private": "secret"}}, Voice: "John", Input: "fixture", Speed: 1}
	got, err := local.SpeechRequestFor(ep, draft)
	if err != nil || got.Endpoint.BaseURL != ep.BaseURL || !got.Endpoint.AllowInsecureHTTP || got.Endpoint.APIKey != "" || len(got.Endpoint.Headers) != 0 || got.Model != ep.Model || got.Voice != draft.Voice || got.Speed != draft.Speed || got.Input != draft.Input {
		t.Fatal("speech crossed transports or lost request options", err)
	}
	ep.BaseURL = draft.Endpoint.BaseURL
	if _, err := local.SpeechRequestFor(ep, draft); !errors.Is(err, managedruntime.ErrNotReady) {
		t.Fatal("accepted remote speech endpoint", err)
	}
}

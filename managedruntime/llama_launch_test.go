package managedruntime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/modelprofile"
)

const (
	loadedSpeech  = `{"id":"qwen3-asr-0.6b","status":{"value":"loaded"}}`
	loadedCleanup = `{"id":"s1-mini","status":{"value":"loaded"}}`
)

// An installed runtime with small stand-ins for every pinned file. Its server
// answers the metadata routes with inventory.
func llamaFixture(t *testing.T, root string, inventory *string) (*ggmlAdapter, *[]string) {
	t.Helper()
	g := llamaProvider
	if !g.descriptor().Supported {
		t.Skip("No binary for this host")
	}
	pin := func(s modelSpec) modelSpec {
		s.size, s.sha256 = int64(len(s.filename)), fmt.Sprintf("%x", sha256.Sum256([]byte(s.filename)))
		return s
	}
	g.specs, g.speech = maps.Clone(g.specs), maps.Clone(g.speech)
	for id, spec := range g.specs {
		g.specs[id] = pin(spec)
	}
	for id, speech := range g.speech {
		speech.encoder = pin(speech.encoder)
		g.speech[id] = speech
	}
	archive := zipFixture(t, map[string]string{g.Executable: "test executable, not run"})
	client := &http.Client{Transport: provenanceTransport(func(r *http.Request) (*http.Response, error) {
		body := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if r.URL.Host == "github.com" {
			body = string(archive)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	g.release.SHA256, g.release.Size = fmt.Sprintf("%x", sha256.Sum256(archive)), int64(len(archive))
	if err := artifact.Install(t.Context(), root, artifact.Bundle{Archives: []artifact.Asset{g.release}, Executable: g.Executable}, artifact.HTTPSource(client), nil); err != nil {
		t.Fatal(err)
	}
	a := g.newAdapter(root, artifact.HTTPSource(client)).(*ggmlAdapter)
	a.listenerOwner = func(int, int) (bool, error) { return true, nil }
	arguments := &[]string{}
	a.launch = func(_ context.Context, _ string, args []string, _ string, env []string) (processHandle, error) {
		*arguments = append(slices.Clone(args), env...)
		l, err := net.Listen("tcp4", "127.0.0.1:"+args[slices.Index(args, "--port")+1])
		if err != nil {
			return nil, err
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/health":
				_, _ = w.Write([]byte(`{"status":"ok"}`))
			case "/v1/models":
				_, _ = w.Write([]byte(`{"data":[` + *inventory + `]}`))
			default:
				t.Errorf("unexpected request to %s", r.URL.Path)
			}
		})}
		p := &fakeProcess{done: make(chan struct{}), pid: 123}
		p.closeJob = func() { _ = server.Close() }
		go func() { _ = server.Serve(l); close(p.done) }()
		return p, nil
	}
	return a, arguments
}

func TestLlamaSpeechDownloadsAndRemovesBothFiles(t *testing.T) {
	root := t.TempDir()
	a, _ := llamaFixture(t, root, new(string))
	files := a.recipe.files("qwen3-asr-0.6b")
	total := files[0].size + files[1].size
	var last AcquisitionProgress
	err := a.Pull(t.Context(), "qwen3-asr-0.6b", func(p AcquisitionProgress) {
		if p.Phase == "downloading" && (p.TotalBytes != total || p.Bytes < last.Bytes) {
			t.Errorf("two files must report as one download: %+v after %+v", p, last)
		}
		if p.Phase == "downloading" {
			last = p
		}
	})
	if err != nil || last.Bytes != total {
		t.Fatalf("progress=%+v err=%v", last, err)
	}
	installed := func() bool {
		_, models, err := a.Inspect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return models[slices.IndexFunc(models, func(m Model) bool { return m.ID == "qwen3-asr-0.6b" })].Installed
	}
	if !installed() {
		t.Fatal("complete model is not installed")
	}
	if err := os.Remove(files[1].path(root)); err != nil {
		t.Fatal(err)
	}
	if installed() {
		t.Fatal("model without its audio encoder counts as installed")
	}
	if err := a.RemoveModel(t.Context(), "qwen3-asr-0.6b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(files[0].path(root)); !os.IsNotExist(err) {
		t.Fatal("removal left a model file", err)
	}
}

func TestLlamaServesSpeechAndCleanupTogether(t *testing.T) {
	root := t.TempDir()
	i := Instance{ID: "llama", Name: "Local", Provider: LlamaCPP, Model: "qwen3-asr-0.6b", CleanupModel: "s1-mini"}
	inventory := loadedCleanup + "," + loadedSpeech
	m := NewManager(ManagerOptions{Directory: root, Instances: []Instance{i}})
	directory := instanceDirectory(root, i.ID)
	a, launched := llamaFixture(t, directory, &inventory)
	for _, model := range []string{i.Model, i.CleanupModel} {
		if err := a.Pull(t.Context(), model, nil); err != nil {
			t.Fatal(err)
		}
	}
	m.workers[i.ID].adapter = a
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, i.ID, "installed")
	if err := m.Start(InstanceRequest{InstanceID: i.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, i.ID, "running")

	speech, err := m.ResolveFor(i, compatibility.Transcription)
	if err != nil || speech.Model != i.Model || speech.Contract.ModelProfile != modelprofile.Qwen3ASR {
		t.Fatalf("speech lease=%+v err=%v", speech, err)
	}
	cleanup, err := m.ResolveFor(i, compatibility.PostProcessing)
	if err != nil || cleanup.Model != i.CleanupModel || cleanup.Contract.ModelProfile != modelprofile.S1Mini || cleanup.BaseURL != speech.BaseURL {
		t.Fatalf("cleanup lease=%+v err=%v", cleanup, err)
	}

	// Only the selected files are offered, and nothing from the user's own cache.
	preset, err := os.ReadFile(llamaPresetPath(directory))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(preset), filepath.ToSlash(root)) || strings.Count(string(preset), "load-on-startup = true") != 2 {
		t.Fatalf("unexpected preset:\n%s", preset)
	}
	for _, id := range []string{i.Model, i.CleanupModel} {
		for _, file := range a.recipe.files(id) {
			if !strings.Contains(string(preset), "/"+file.revision+"/"+file.filename+"\n") {
				t.Fatalf("%s is missing from the preset:\n%s", file.filename, preset)
			}
		}
	}
	if !slices.Contains(*launched, "LLAMA_CACHE="+llamaCache(directory)) || slices.Contains(*launched, "-m") {
		t.Fatalf("unexpected launch: %q", *launched)
	}
	if entries, err := os.ReadDir(llamaCache(directory)); err != nil || len(entries) != 0 {
		t.Fatalf("model cache must be empty: %v %v", entries, err)
	}

	alone := i
	alone.CleanupModel = ""
	if err := m.SetInstance(alone); err != nil {
		t.Fatal(err)
	}
	if st := m.Instances()[0]; st.Status.State != "stopped" || st.ActiveCleanupModel != "" {
		t.Fatalf("selection change kept the old server: %+v", st)
	}
	if _, err := m.ResolveFor(alone, compatibility.PostProcessing); err == nil {
		t.Fatal("removed cleanup model remained available")
	}
}

func TestLlamaReadinessNeedsEverySelectedModel(t *testing.T) {
	for name, tc := range map[string]struct {
		inventory string
		ready     bool
		failed    bool
	}{
		"both loaded":   {inventory: loadedSpeech + "," + loadedCleanup, ready: true},
		"still loading": {inventory: loadedSpeech + `,{"id":"s1-mini","status":{"value":"loading"}}`},
		"no status":     {inventory: loadedSpeech + `,{"id":"s1-mini"}`},
		"one missing":   {inventory: loadedSpeech},
		"listed twice":  {inventory: loadedSpeech + "," + loadedSpeech},
		"foreign model": {inventory: loadedSpeech + `,{"id":"someone/else","status":{"value":"loaded"}}`},
		"extra model":   {inventory: loadedSpeech + "," + loadedCleanup + `,{"id":"someone/else","status":{"value":"unloaded"}}`},
		"failed":        {inventory: loadedSpeech + `,{"id":"s1-mini","status":{"value":"unloaded","exit_code":1,"failed":true}}`, failed: true},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"data":[` + tc.inventory + `]}`))
			}))
			defer server.Close()
			ready, err := llamaModelsReady(t.Context(), server.Client(), server.URL, []string{"qwen3-asr-0.6b", "s1-mini"})
			if ready != tc.ready || (err != nil) != tc.failed {
				t.Fatalf("ready=%t err=%v", ready, err)
			}
		})
	}
}

func TestLlamaSpeechNeedsCurrentRuntime(t *testing.T) {
	if _, ok := previousRecipes[platformRecipeKey{LlamaCPP, runtime.GOOS, runtime.GOARCH, "cpu"}]; !ok {
		t.Skip("No binary for this host")
	}
	a, _ := previousGGMLFixture(t, llamaProvider, "cpu")
	a.recipe.models, a.recipe.specs = llamaProvider.models, maps.Clone(llamaProvider.specs)
	_, models, err := a.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range models {
		if model.RequiresUpdate != (model.ID != "s1-mini") {
			t.Fatalf("%s: requires update=%t", model.ID, model.RequiresUpdate)
		}
	}
	if err := a.Pull(t.Context(), "qwen3-asr-0.6b", nil); !errors.Is(err, ErrUpdateRequired) {
		t.Fatalf("downloaded a model the installed runtime cannot load: %v", err)
	}
}

func TestLlamaCleanupSelection(t *testing.T) {
	row := func(provider ProviderID, model, cleanup string) Instance {
		return Instance{ID: "one", Name: "One", Provider: provider, Model: model, CleanupModel: cleanup}
	}
	for _, valid := range []Instance{row(LlamaCPP, "s1-mini", ""), row(LlamaCPP, "qwen3-asr-1.7b", ""), row(LlamaCPP, "voxtral-mini-realtime", "s1-mini")} {
		if err := ValidateInstance(valid); err != nil {
			t.Fatalf("%+v: %v", valid, err)
		}
	}
	for _, invalid := range []Instance{row(LlamaCPP, "s1-mini", "s1-mini"), row(LlamaCPP, "qwen3-asr-0.6b", "qwen3-asr-1.7b"), row(LlamaCPP, "qwen3-asr-0.6b", "unknown"), row(WhisperCPP, "base", "s1-mini")} {
		if ValidateInstance(invalid) == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
	if _, err := Qualify(LlamaCPP, "voxtral-mini-realtime", compatibility.Transcription); err == nil {
		t.Fatal("Voxtral cannot transcribe files with llama.cpp")
	}
}

func TestLlamaWarmUpUsesSelectedModel(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/audio/transcriptions" || r.FormValue("model") != "qwen3-asr-0.6b" {
			t.Errorf("unexpected warm-up: %s model=%q", r.URL.Path, r.FormValue("model"))
		}
		_, _ = w.Write([]byte(`{"text":""}`))
	}))
	defer server.Close()
	if err := llamaProvider.warmLlama(t.Context(), server.URL, "qwen3-asr-0.6b"); err != nil || requests != 1 {
		t.Fatalf("requests=%d err=%v", requests, err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := llamaProvider.warmLlama(ctx, server.URL, "qwen3-asr-0.6b"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ignored cancellation: %v", err)
	}
}

func TestLlamaRealtimeWarmUpWaitsForTheModel(t *testing.T) {
	for reply, ok := range map[string]bool{
		`{"type":"conversation.item.input_audio_transcription.completed","transcript":""}`: true,
		`{"type":"error","error":{"message":"private peer content"}}`:                      false,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/realtime" || r.URL.Query().Get("model") != "voxtral-mini-realtime" {
				t.Errorf("unexpected warm-up: %s", r.URL)
			}
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			conn.SetReadLimit(1 << 20)
			for {
				_, data, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				if strings.Contains(string(data), `"final":true`) {
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"input_audio_buffer.committed"}`))
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(reply))
				}
			}
		}))
		if err := llamaProvider.warmLlama(t.Context(), server.URL, "voxtral-mini-realtime"); (err == nil) != ok {
			t.Fatalf("%s: %v", reply, err)
		}
		server.Close()
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/managedruntime"
)

func TestUsageNeverStartsSetup(t *testing.T) {
	data := t.TempDir()
	base := []string{"-data", data, "-provider", "whisper-cpp", "-model", "tiny.en"}
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"-help"}, 0},
		{"no files", nil, 2},
		{"empty provider", []string{"-provider=", "-setup"}, 2},
		{"empty instance", []string{"-instance=", "-setup", "-cache", data}, 2},
		{"empty directory", []string{"-data=", "-setup"}, 2},
		{"missing model", []string{"-model=", "-setup"}, 2},
		{"setup with audio", []string{"-setup", "file.wav"}, 2},
		{"backend without setup", []string{"-backend", "cuda", "file.wav"}, 2},
		{"unknown backend", []string{"-backend", "typo", "-setup"}, 2},
		{"empty backend", []string{"-backend=", "-setup"}, 2},
		{"cache without setup", []string{"-cache", data, "file.wav"}, 2},
		{"empty cache must stay offline", []string{"-cache=", "-setup"}, 2},
		{"wrong role", []string{"-provider", "llama-cpp", "-model", "s1-mini", "-setup"}, 2},
		{"invalid timeout", []string{"-timeout", "0", "-setup"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			if got := execute(append(base, tc.args...), &out, &diag); got != tc.code || out.Len() != 0 || diag.Len() == 0 {
				t.Fatalf("exit %d, stdout=%q stderr=%q", got, out.String(), diag.String())
			}
		})
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) > 0 {
		t.Fatalf("unexpected setup: %v %v", entries, err)
	}
}

func TestRuntimeFileFailure(t *testing.T) {
	for _, op := range []string{"mkdir", "open", "write"} {
		err := &os.PathError{Op: op, Path: "private", Err: os.ErrInvalid}
		if !runtimeFileFailure(errors.Join(managedruntime.ErrOperationFailed, err)) {
			t.Errorf("missing storage guidance for %s", op)
		}
		if runtimeFileFailure(err) {
			t.Errorf("treated unrelated %s failure as a runtime failure", op)
		}
	}
	if !runtimeFileFailure(errors.Join(managedruntime.ErrOperationFailed, os.ErrPermission)) {
		t.Fatal("missing guidance for permission failure")
	}
}

func TestCacheMissDisclosesOnlyAvailableSource(t *testing.T) {
	pin := managedruntime.ArtifactRequest{Filename: "engine.zip", URL: "https://example.invalid/engine.zip"}
	if msg := (&cacheMiss{pin}).Error(); !strings.Contains(msg, pin.URL) {
		t.Fatal(msg)
	}
	pin.URL = ""
	if msg := (&cacheMiss{pin}).Error(); strings.Contains(msg, "Official source") {
		t.Fatal(msg)
	}
}

func TestOfflineAndUninstalled(t *testing.T) {
	data, cache := t.TempDir(), t.TempDir()
	base := []string{"-data", data, "-provider", "whisper-cpp", "-model", "tiny.en"}
	for _, tc := range []struct {
		name    string
		args    []string
		message string
	}{
		{"uninstalled", []string{"file.wav"}, "-setup"},
		{"cache miss", []string{"-setup", "-cache", cache}, "offline cache"},
		// Setup must get past the damage and try to install a good engine.
		{"damaged engine", []string{"-setup", "-cache", cache}, "offline cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "damaged engine" {
				runtime := filepath.Join(data, "managed-runtimes", "whisper-cpp", "runtime")
				if err := os.MkdirAll(runtime, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(runtime, ".backend"), []byte("damaged"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out, diag bytes.Buffer
			code := execute(append(base, tc.args...), &out, &diag)
			if code != 1 || out.Len() != 0 || (!strings.Contains(diag.String(), tc.message) && !strings.Contains(diag.String(), managedruntime.ErrUnsupported.Error())) || strings.Contains(diag.String(), cache) {
				t.Fatalf("exit %d, stdout=%q stderr=%q", code, out.String(), diag.String())
			}
		})
	}
}

func TestTranscribeWritesOnlyCompletedResults(t *testing.T) {
	var out bytes.Buffer
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "one.wav"), filepath.Join(dir, "two.wav"), "reject.wav", "skipped.wav"}
	failed := errors.New("fixture")
	calls := 0
	err := batch(t.Context(), func(ctx context.Context, name string) (inference.TranscriptionResult, error) {
		calls++
		if name == "reject.wav" {
			return inference.TranscriptionResult{Text: "partial"}, failed
		}
		return inference.TranscriptionResult{Text: "first\nsecond"}, nil
	}, files, &out)
	if !errors.Is(err, failed) || calls != 3 {
		t.Fatalf("batch: %v, calls %d", err, calls)
	}
	lines := strings.Split(out.String(), "\n")
	if len(lines) != 3 || lines[2] != "" {
		t.Fatalf("unexpected JSON Lines: %q", out.String())
	}
	for n, base := range []string{"one.wav", "two.wav"} {
		var got map[string]string
		if err := json.Unmarshal([]byte(lines[n]), &got); err != nil || got["file"] != filepath.Join(dir, base) || got["text"] != "first\nsecond" {
			t.Fatalf("line %d: %v %v", n, got, err)
		}
	}
}

func TestDiscovery(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
		ids  []string
	}{
		{[]string{"providers"}, 0, []string{"llama-cpp", "nemo-speech-cpp", "whisper-cpp"}},
		{[]string{"models", "-provider", "llama-cpp"}, 0, []string{"qwen3-asr-0.6b", "qwen3-asr-1.7b"}},
		{[]string{"models", "-provider", "nemo-speech-cpp"}, 0, []string{"nemotron-3.5", "parakeet-tdt"}},
		{[]string{"backends"}, 2, nil},
		{[]string{"models", "-provider", "unknown"}, 2, nil},
		{[]string{"models", "-setup"}, 2, nil},
	} {
		var out, diag bytes.Buffer
		if code := execute(tc.args, &out, &diag); code != tc.want {
			t.Fatalf("%v: exit %d", tc.args, code)
		}
		var got []string
		for line := range strings.Lines(out.String()) {
			var e entry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatal(err)
			}
			if tc.args[0] == "providers" {
				got = append(got, string(e.Provider))
			} else {
				if string(e.Provider) != tc.args[2] {
					t.Fatal(e)
				}
				got = append(got, e.Model)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.ids) {
			t.Errorf("%v: ids %v", tc.args, got)
		}
	}
}

func TestBackendDiscovery(t *testing.T) {
	var out, diag bytes.Buffer
	lookup := func(_ *managedruntime.Manager, r managedruntime.ProviderRequest) (managedruntime.BinaryOptions, error) {
		return managedruntime.BinaryOptions{
			Provider: r.Provider, Supported: true, RecommendedBackend: "cpu",
			Options: []managedruntime.BinaryOption{{Backend: "cpu", Supported: true, Available: true}, {Backend: "cuda", Supported: true}},
		}, nil
	}
	if code := discover("backends", []string{"-provider", "whisper-cpp"}, &out, &diag, lookup); code != 0 || diag.Len() > 0 {
		t.Fatal(code, diag.String())
	}
	var got managedruntime.BinaryOptions
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Provider != "whisper-cpp" || got.RecommendedBackend != "cpu" || len(got.Options) != 2 || !got.Options[0].Available || got.Options[1].Available {
		t.Fatal(got, err)
	}
}

func TestUniqueFileModelSelection(t *testing.T) {
	m := managedruntime.NewManager(managedruntime.ManagerOptions{})
	defer m.Close()
	catalog := m.Providers()
	for id, want := range map[string]managedruntime.ProviderID{"tiny.en": managedruntime.WhisperCPP, "parakeet-tdt": managedruntime.NeMoSpeechCPP, "qwen3-asr-0.6b": managedruntime.LlamaCPP, "tiny.": "", "s1-mini": "", "voxtral-mini-realtime": ""} {
		if got := uniqueProvider(catalog, id); got != want {
			t.Fatalf("%s: %q", id, got)
		}
	}
	for _, p := range catalog {
		if p.ID == managedruntime.WhisperCPP {
			p.ID = "other"
			p.Supported = !p.Supported
			catalog = append(catalog, p)
			break
		}
	}
	if uniqueProvider(catalog, "tiny.en") != "" {
		t.Fatal("ambiguous provider chosen")
	}
}

func TestBatchDefaultsUseDedicatedCache(t *testing.T) {
	// Managed storage rejects symlinked ancestors, including /var on macOS.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData"} {
		t.Setenv(name, root)
	}
	cache, err := os.UserCacheDir()
	if err != nil || !strings.HasPrefix(cache, root) {
		t.Fatal("test cache is not isolated")
	}
	want := filepath.Join(cache, "freehand-transcribe")
	if got := defaultDataDir(); got != want {
		t.Fatalf("default directory %q, want %q", got, want)
	}
	var out, diag bytes.Buffer
	if code := execute([]string{"-model", "parakeet-tdt", "-setup", "-cache", t.TempDir()}, &out, &diag); code != 1 || out.Len() != 0 {
		t.Fatalf("offline setup exit %d", code)
	}
	m := managedruntime.NewManager(managedruntime.ManagerOptions{})
	defer m.Close()
	for _, p := range m.Providers() {
		if p.ID == managedruntime.NeMoSpeechCPP && p.Supported {
			if _, err := os.Stat(filepath.Join(want, "managed-runtimes", ".nemo-speech-cpp.lock")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

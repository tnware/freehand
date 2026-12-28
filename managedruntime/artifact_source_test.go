package managedruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

type trackedStream struct {
	io.Reader
	closed *int
}

func (s trackedStream) Close() error {
	(*s.closed)++
	return nil
}

func TestManagerUsesOnlyHostArtifacts(t *testing.T) {
	// Give the current host a synthetic recipe. No executable is launched.
	key := platformRecipeKey{WhisperCPP, runtime.GOOS, runtime.GOARCH, "cpu"}
	old, exists := platformRecipes[key]
	recipe := whisperProvider.platformRecipe
	recipe.Required = nil
	platformRecipes[key] = recipe
	t.Cleanup(func() {
		if exists {
			platformRecipes[key] = old
		} else {
			delete(platformRecipes, key)
		}
	})
	g := whisperProvider
	data := zipFixture(t, map[string]string{g.Executable: "fixture"})
	g.release = artifact.Asset{Backend: "cpu", URL: "https://example.invalid/test.zip", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	spec := g.specs["tiny.en"]
	spec.size, spec.sha256 = 7, fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	g.models = []Model{{ID: "tiny.en"}}
	g.specs = map[string]modelSpec{"tiny.en": spec}
	// A fixture ID avoids overriding a production provider globally.
	id := ProviderID("test-source")
	providers[id] = g
	t.Cleanup(func() { delete(providers, id) })
	i := Instance{ID: "speech", Name: "Speech", Provider: id, Model: "tiny.en"}
	closed, calls := 0, 0
	var sourceErr error
	model := "corrupt"
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{i},
		OpenArtifact: func(ctx context.Context, r ArtifactRequest) (io.ReadCloser, error) {
			calls++
			if _, ok := ctx.Deadline(); !ok {
				return nil, errors.New("missing timeout")
			}
			switch r.SHA256 {
			case g.release.SHA256:
				if r.Filename != "test.zip" || r.URL != g.release.URL || r.SizeBytes != g.release.Size {
					return nil, errors.New("wrong archive pin")
				}
				return trackedStream{bytes.NewReader(data), &closed}, nil
			case spec.sha256:
				if sourceErr != nil {
					return nil, sourceErr
				}
				if r.Filename != spec.filename || r.URL != spec.source(FreehandHuggingFace).URL || r.SizeBytes != 7 {
					return nil, errors.New("wrong model pin")
				}
				return trackedStream{strings.NewReader(model), &closed}, nil
			default:
				return nil, errors.New("unexpected artifact")
			}
		},
	})
	defer m.Close()
	join := func(err error) error {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.WaitOperation(t.Context(), i.ID, 0)
		return err
	}
	if err := join(m.Initialize(t.Context())); err != nil || calls != 0 {
		t.Fatalf("inspect: %v calls=%d", err, calls)
	}
	if err := join(m.Install(InstanceRequest{InstanceID: i.ID})); err != nil {
		t.Fatal(err)
	}
	r := ModelRequest{InstanceID: i.ID, Model: i.Model}
	sourceErr = fmt.Errorf("private source: %w", context.Canceled)
	failed, err := m.BeginDownloadModel(r)
	if err != nil {
		t.Fatal(err)
	}
	_, err = failed.Wait(t.Context())
	op := m.Instances()[0].Status.Operation
	if !errors.Is(err, ErrOperationFailed) || !errors.Is(err, context.Canceled) ||
		op.Outcome != OutcomeFailed || op.Error == "" || strings.Contains(op.Error, "private source") {
		t.Fatalf("source cancellation lost its failure: %+v %v", op, err)
	}
	sourceErr = nil
	if err := join(m.DownloadModel(r)); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("corrupt: %v", err)
	}
	if original, err := failed.Wait(t.Context()); original.ID != op.ID || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrOperationFailed) {
		t.Fatal("superseded failure changed", err)
	}
	if _, err := os.Stat(spec.path(instanceDirectory(m.directory, i.ID))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("model published: %v", err)
	}
	model = "fixture"
	for range 2 {
		if err := join(m.DownloadModel(r)); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 || closed != 3 || !m.Instances()[0].Status.Models[0].Installed {
		t.Fatalf("calls=%d closed=%d", calls, closed)
	}
	// A damaged file is downloaded again. A killed download leaves its stage.
	file := spec.path(instanceDirectory(m.directory, i.ID))
	stage := filepath.Join(filepath.Dir(file), downloadStagePrefix+"123")
	for _, name := range []string{file, stage} {
		if err := os.WriteFile(name, []byte("damaged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := join(m.DownloadModel(r)); err != nil || calls != 5 || !m.Instances()[0].Status.Models[0].Installed {
		t.Fatalf("damaged model was not replaced: %v calls=%d", err, calls)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("abandoned download kept: %v", err)
	}
}

func TestHostNeMoAcquisitionIncludesVerifiedCompanions(t *testing.T) {
	root := t.TempDir()
	a, calls := managedSpeechBundleFixture(t, root)
	missing := errors.New("offline cache miss")
	miss := true
	opened := 0
	a.source = func(ctx context.Context, pin artifact.Request) (io.ReadCloser, error) {
		wantURL := ""
		if nemotron := nemoByID["nemotron-3.5"].modelSpec; pin.Filename == nemotron.filename {
			wantURL = nemotron.source(FreehandHuggingFace).URL
		}
		if pin.URL != wantURL || pin.SizeBytes != 7 || pin.Filename == "" {
			return nil, errors.New("invalid NeMo pin")
		}
		if pin.Filename == testMagpie.members[0].name && miss {
			return nil, missing
		}
		opened++
		return io.NopCloser(strings.NewReader("fixture")), nil
	}
	if err := a.Pull(t.Context(), "magpie-tts", nil); !errors.Is(err, missing) {
		t.Fatalf("lost source error: %v", err)
	}
	if err := currentNeMoModel("magpie-tts").verify(t.Context(), root); err == nil {
		t.Fatal("accepted incomplete bundle")
	}
	// Simulate abrupt process exit after creating a tokenizer staging file.
	stale, err := os.CreateTemp(testMagpie.tokenizerDirectory(root), ".download-")
	if err != nil {
		t.Fatal(err)
	}
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	miss = false
	for _, id := range []string{"magpie-tts", "nemotron-3.5"} {
		if err := a.Pull(t.Context(), id, nil); err != nil {
			t.Fatal(err)
		}
		if err := currentNeMoModel(id).verify(t.Context(), root); err != nil {
			t.Fatal(err)
		}
	}
	if opened != 3+len(testMagpie.members) || strings.Contains(strings.Join(*calls, " "), "model pull") {
		t.Fatalf("opened=%d calls=%v", opened, *calls)
	}
}

func TestBuiltInPullRecoversInterruptedHostTokenizer(t *testing.T) {
	root := t.TempDir()
	a, calls := managedSpeechBundleFixture(t, root)
	dir := testMagpie.tokenizerDirectory(root)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".download-123"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.Pull(t.Context(), "magpie-tts", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*calls, " "), "model pull") {
		t.Fatal("retry did not use the built-in downloader")
	}
	if err := currentNeMoModel("magpie-tts").verify(t.Context(), root); err != nil {
		t.Fatal(err)
	}
}

func TestHostArchiveRejectsInvalidStream(t *testing.T) {
	data := zipFixture(t, map[string]string{"server": "test"})
	pin := artifact.Asset{Backend: "cpu", URL: "https://example.invalid/runtime.zip", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	bundle := artifact.Bundle{Archives: []artifact.Asset{pin}, Executable: "server"}
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{
		{"short", data[:len(data)-1], ErrIntegrity},
		{"oversized", append(bytes.Clone(data), 1), ErrIntegrity},
		{"wrong hash", make([]byte, len(data)), ErrIntegrity},
		{"canceled", data, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			root := t.TempDir()
			closed := 0
			err := installBundle(ctx, root, bundle, func(context.Context, artifact.Request) (io.ReadCloser, error) {
				if tc.want == context.Canceled {
					cancel()
				}
				return trackedStream{bytes.NewReader(tc.body), &closed}, nil
			}, nil)
			if !errors.Is(err, tc.want) || closed != 1 {
				t.Fatalf("err=%v closed=%d", err, closed)
			}
			if _, err := os.Stat(filepath.Join(root, "runtime")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("published failed install: %v", err)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("left staging files: %v %v", entries, err)
			}
		})
	}
}

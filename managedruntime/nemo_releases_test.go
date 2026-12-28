package managedruntime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// Leaves a v0.1.0 runtime and its Nemotron file on disk, as an application
// update would find them. Only archive and model bytes are replaced.
func previousInstallationFixture(t *testing.T) (*nemoAdapter, *[]string, string) {
	t.Helper()
	root := t.TempDir()
	a, calls := managedAdapterFixture(t, root)
	key := platformRecipeKey{NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, "cpu"}
	originalRecipe, existed := previousRecipes[key]
	recipe := previousNeMoRecipe("cpu", "windows-x86_64-cpu", "", 0)
	data := zipFixture(t, map[string]string{recipe.Executable: "previous fixture, never executed"})
	recipe.Archives[0].SHA256, recipe.Archives[0].Size = fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data))
	previousRecipes[key] = recipe
	originalModel := previousNeMoModels["nemotron-3.5"]
	model := originalModel
	model.size, model.sha256 = 8, fmt.Sprintf("%x", sha256.Sum256([]byte("previous")))
	previousNeMoModels["nemotron-3.5"] = model
	t.Cleanup(func() {
		previousNeMoModels["nemotron-3.5"] = originalModel
		if existed {
			previousRecipes[key] = originalRecipe
		} else {
			delete(previousRecipes, key)
		}
	})
	client := &http.Client{Transport: provenanceTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	if err := artifact.Install(t.Context(), root, recipe.Bundle, artifact.HTTPSource(client), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(model.directory(root), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model.path(root), []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	return a, calls, root
}

func TestPreviousNeMoInstallationKeepsWorking(t *testing.T) {
	a, calls, root := previousInstallationFixture(t)
	s := newTestWorker(t, false)
	s.status.Supported, s.adapter, s.provider = true, a, nemoProvider{}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.startup(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitWorker(t, s, "installed")
	st := s.GetStatus()
	if st.Version != previousNeMoVersion || !st.UpdateAvailable || !st.Models[0].Installed || !st.Models[0].UpdateAvailable {
		t.Fatalf("previous installation is not usable and updatable: %+v", st)
	}
	previous := previousNeMoModels["nemotron-3.5"].path(root)
	launched := previousNeMoModels["nemotron-3.5"].path(nemoPath(root))
	installed, err := a.installation(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	launch := a.launch
	a.launch = func(ctx context.Context, exe string, args []string, dir string, env []string) (processHandle, error) {
		if exe != installed.executable || !slices.Contains(args, launched) {
			t.Errorf("started %s with %v", exe, args)
		}
		return launch(ctx, exe, args, dir, env)
	}
	p, _, err := a.Start(t.Context(), "nemotron-3.5")
	if err != nil {
		t.Fatal(err)
	}
	p.Kill()
	*calls = nil
	for _, pull := range []func() error{
		func() error { return a.Pull(t.Context(), "nemotron-3.5", nil) },
		func() error { _, err := s.DownloadModel("nemotron-3.5"); return err },
	} {
		if err := pull(); !errors.Is(err, ErrUpdateRequired) {
			t.Fatalf("mixed a current model with the previous runtime: %v", err)
		}
	}
	if st := s.GetStatus(); st.State != "installed" {
		t.Fatalf("refused download disturbed the runtime: %+v", st)
	}
	if _, err := os.Stat(previous); err != nil || len(*calls) != 0 {
		t.Fatalf("refused download changed files or ran the runtime: %v %v", err, *calls)
	}
}

func TestInstallReplacesPreviousOrDamagedNeMoAndKeepsModels(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		t.Run(fmt.Sprintf("damaged=%t", damaged), func(t *testing.T) {
			a, _, root := previousInstallationFixture(t)
			key := platformRecipeKey{NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, "cpu"}
			installed, err := a.installation(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			unusable := previousNeMoModels["magpie-tts"].directory(root)
			if err := os.MkdirAll(unusable, 0700); err != nil {
				t.Fatal(err)
			}
			if damaged {
				if err := os.WriteFile(installed.executable, []byte("damaged"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			current := platformRecipes[key]
			if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
				// New installations on Apple Silicon always choose Metal.
				key.backend = "metal"
				original := platformRecipes[key]
				t.Cleanup(func() { platformRecipes[key] = original })
				current.Archives = slices.Clone(current.Archives)
				current.Archives[0].Backend = "metal"
				platformRecipes[key] = current
			}
			data := zipFixture(t, map[string]string{current.Executable: "fixture, never executed"})
			failing := errors.New("offline")
			offline := func(*http.Request) (*http.Response, error) { return nil, failing }
			serve := func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
			}
			for _, transport := range []func(*http.Request) (*http.Response, error){offline, serve} {
				client := &http.Client{Transport: provenanceTransport(transport)}
				a.source = artifact.HTTPSource(client)
				launch := a.launch
				a.launch = func(context.Context, string, []string, string, []string) (processHandle, error) {
					return nil, errors.New("no NVIDIA driver")
				}
				_, err = a.Install(t.Context(), nil)
				a.launch = launch
				if err != nil && !errors.Is(err, failing) {
					t.Fatal(err)
				}
				if errors.Is(err, failing) && !damaged {
					if previous, err := a.installation(t.Context()); err != nil || !previous.outdated() {
						t.Fatalf("failed update lost the working runtime: %+v %v", previous, err)
					}
					if _, err := os.Stat(unusable); err != nil {
						t.Fatalf("failed update removed a working model: %v", err)
					}
				}
			}
			if installed, err = a.installation(t.Context()); err != nil || installed.outdated() {
				t.Fatalf("runtime was not updated: %+v %v", installed, err)
			}
			if _, err := os.Stat(unusable); !os.IsNotExist(err) {
				t.Fatalf("a model the new runtime cannot load still uses disk space: %v", err)
			}
			// The previous model still works, then the current one replaces it.
			previous := previousNeMoModels["nemotron-3.5"]
			if model, err := installed.installedModel(t.Context(), root, "nemotron-3.5"); err != nil || model.revision != previous.revision {
				t.Fatalf("update dropped the downloaded model: %v", err)
			}
			a.source = nil
			if err := a.Pull(t.Context(), "nemotron-3.5", nil); err != nil {
				t.Fatal(err)
			}
			if model, err := installed.installedModel(t.Context(), root, "nemotron-3.5"); err != nil || model.revision != nemoByID["nemotron-3.5"].modelSpec.revision {
				t.Fatalf("current model was not selected: %v", err)
			}
			if _, err := os.Stat(previous.directory(root)); !os.IsNotExist(err) {
				t.Fatalf("superseded model still uses disk space: %v", err)
			}
		})
	}
}

// Every pinned archive must have a distinct size, or an installation could be
// checked against the wrong release.
func TestReleasesAreDistinguishable(t *testing.T) {
	for key, previous := range previousRecipes {
		current, ok := platformRecipes[key]
		if !ok || current.Archives[0].Size == previous.Archives[0].Size || current.version == previous.version {
			t.Fatalf("%+v cannot be told apart from its replacement", key)
		}
		for _, recipe := range []platformRecipe{current, previous} {
			for _, archive := range recipe.Archives {
				if tag := strings.TrimPrefix(recipe.version, "v"); !strings.Contains(archive.URL, "/"+tag+"/") && !strings.Contains(archive.URL, "/v"+tag+"/") {
					t.Fatalf("wrong release URL for %s: %s", recipe.version, archive.URL)
				}
			}
		}
	}
	for key := range platformRecipes {
		if key.provider == LlamaCPP && key.backend == "vulkan" {
			continue // New in this release.
		}
		if _, ok := previousRecipes[key]; !ok {
			t.Fatalf("%+v installations from v0.1.0 are not recognized", key)
		}
	}
	if len(currentNeMoModel("magpie-tts").members) != len(previousNeMoModels["magpie-tts"].members) || slices.Equal(currentNeMoModel("magpie-tts").members, previousNeMoModels["magpie-tts"].members) {
		t.Fatal("Magpie tokenizer pins were not kept per release")
	}
}

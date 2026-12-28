package managedruntime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// Leaves a v0.1.0 runtime and one model on disk, as an application update would
// find them. Only archive and model bytes are replaced. The source serves the
// current release's archives, or fails while *offline is set.
func previousGGMLFixture(t *testing.T, g ggmlProvider, backend string) (a *ggmlAdapter, offline *bool) {
	t.Helper()
	if !g.descriptor().Supported {
		t.Skip("No binary for this host")
	}
	key := platformRecipeKey{g.id, runtime.GOOS, runtime.GOARCH, backend}
	files := map[string][]byte{}
	bundle := func(b artifact.Bundle, version string) artifact.Bundle {
		b.Archives = slices.Clone(b.Archives[:1])
		names := map[string]string{b.Executable: version + ", never executed"}
		for _, required := range b.Required {
			names[required] = version
		}
		data := zipFixture(t, names)
		b.Archives[0].SHA256, b.Archives[0].Size = fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data))
		files[b.Archives[0].URL] = data
		return b
	}
	original, originalCurrent := previousRecipes[key], platformRecipes[key]
	t.Cleanup(func() { previousRecipes[key], platformRecipes[key] = original, originalCurrent })
	previous, current := original, originalCurrent
	previous.Bundle = bundle(previous.Bundle, previous.version)
	current.Bundle = bundle(current.Bundle, current.version)
	previousRecipes[key], platformRecipes[key] = previous, current
	switch backend {
	case "cpu":
		g.release = current.Archives[0]
	case "cuda":
		g.cuda = current.Bundle
	}

	id := g.models[0].ID
	model := g.specs[id]
	model.size, model.sha256 = 7, fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	g.specs = map[string]modelSpec{id: model}
	g.models = g.models[:1]

	offline = new(bool)
	client := &http.Client{Transport: provenanceTransport(func(r *http.Request) (*http.Response, error) {
		data, ok := files[r.URL.String()]
		if *offline || !ok {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	root := t.TempDir()
	if err := artifact.Install(t.Context(), root, previous.Bundle, artifact.HTTPSource(client), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(model.directory(root), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model.path(root), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a = g.newAdapter(root, artifact.HTTPSource(client)).(*ggmlAdapter)
	a.launch = func(_ context.Context, exe string, _ []string, _ string, _ []string) (processHandle, error) {
		if !strings.Contains(exe, "nvidia-smi") {
			return nil, errors.New("not started")
		}
		p := &fakeProcess{done: make(chan struct{}), closeJob: func() {}}
		_, _ = p.stdout.Write([]byte("999.0, 9.0\n"))
		close(p.done)
		return p, nil
	}
	return a, offline
}

func eachPreviousGGML(t *testing.T, test func(*testing.T, ggmlProvider, string)) {
	for _, g := range []ggmlProvider{llamaProvider, whisperProvider} {
		for _, backend := range hostBackends(g.id) {
			if _, ok := previousRecipes[platformRecipeKey{g.id, runtime.GOOS, runtime.GOARCH, backend}]; !ok {
				continue
			}
			t.Run(string(g.id)+"/"+backend, func(t *testing.T) { test(t, g, backend) })
		}
	}
}

func TestPreviousGGMLInstallationKeepsWorking(t *testing.T) {
	eachPreviousGGML(t, func(t *testing.T, g ggmlProvider, backend string) {
		a, _ := previousGGMLFixture(t, g, backend)
		previous := previousRecipes[platformRecipeKey{g.id, runtime.GOOS, runtime.GOARCH, backend}]
		s := newTestWorker(t, false)
		s.status.Supported, s.adapter, s.provider = true, a, a.recipe
		t.Cleanup(func() { _ = s.Close() })
		if err := s.startup(t.Context()); err != nil {
			t.Fatal(err)
		}
		waitWorker(t, s, "installed")
		st := s.GetStatus()
		if st.Version != previous.version || !st.UpdateAvailable || st.Backend != backend || !st.Models[0].Installed || st.Models[0].RequiresUpdate {
			t.Fatalf("previous installation is not usable and updatable: %+v", st)
		}
		var started string
		launch := a.launch
		a.launch = func(ctx context.Context, exe string, args []string, dir string, env []string) (processHandle, error) {
			started = exe
			return launch(ctx, exe, args, dir, env)
		}
		id := a.recipe.models[0].ID
		_, _, _ = a.Start(t.Context(), id)
		if want := filepath.Join(a.root, "runtime", filepath.FromSlash(previous.Executable)); started != want {
			t.Fatalf("started %q, want %q", started, want)
		}
		// These model files work with either release, so nothing forces an update.
		if _, err := s.DownloadModel(id); err != nil {
			t.Fatalf("the previous runtime refused a model it can load: %v", err)
		}
		waitWorker(t, s, "installed")
	})
}

func TestInstallReplacesPreviousOrDamagedGGMLAndKeepsBackendAndModels(t *testing.T) {
	eachPreviousGGML(t, func(t *testing.T, g ggmlProvider, backend string) {
		for _, damaged := range []bool{false, true} {
			t.Run(fmt.Sprintf("damaged=%t", damaged), func(t *testing.T) {
				a, offline := previousGGMLFixture(t, g, backend)
				before, err := a.installation(t.Context())
				if err != nil || !a.outdated(before) {
					t.Fatalf("previous installation not recognized: %+v %v", before, err)
				}
				if damaged {
					if err := os.WriteFile(before.executable, []byte("damaged"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				*offline = true
				if _, err := a.Install(t.Context(), nil); err == nil {
					t.Fatal("offline update succeeded")
				}
				if after, err := a.installation(t.Context()); !damaged && (err != nil || after != before) {
					t.Fatalf("failed update lost the working runtime: %+v %v", after, err)
				}
				*offline = false
				if got, err := a.Install(t.Context(), nil); err != nil || got != backend {
					t.Fatalf("update changed the chosen binary: %q %v", got, err)
				}
				after, err := a.installation(t.Context())
				if err != nil || a.outdated(after) || after.backend != backend {
					t.Fatalf("runtime was not updated: %+v %v", after, err)
				}
				if _, models, err := a.Inspect(t.Context()); err != nil || !models[0].Installed {
					t.Fatalf("update dropped the downloaded model: %v", err)
				}
				*offline = true
				if _, err := a.Install(t.Context(), nil); err != nil {
					t.Fatalf("a current runtime was downloaded again: %v", err)
				}
			})
		}
	})
}

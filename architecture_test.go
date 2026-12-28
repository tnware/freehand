package freehand_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestIndependentModule checks the complete resolved graph, including test-only
// dependencies. GOWORK=off prevents an adjacent application from hiding a leak.
func TestIndependentModule(t *testing.T) {
	for name, args := range map[string][]string{
		"packages": {"list", "-mod=readonly", "-deps", "-test", "-f", "{{.ImportPath}}", "./..."},
		"modules":  {"list", "-mod=readonly", "-m", "-f", "{{.Path}}", "all"},
	} {
		t.Run(name, func(t *testing.T) {
			for dependency := range strings.Lines(goList(t, args...)) {
				dependency = strings.TrimSpace(dependency)
				for _, forbidden := range []string{
					"github.com/tnware/freehand-stt",
					"github.com/wailsapp/",
					"github.com/wailsio/",
					"modernc.org/sqlite",
					"github.com/mattn/go-sqlite3",
				} {
					if strings.Contains(dependency, forbidden) {
						t.Errorf("library depends on application/UI/persistence package %q", dependency)
					}
				}
			}
		})
	}
}

func TestClientsDoNotImportRuntimeManagement(t *testing.T) {
	dependencies := goList(t, "list", "-mod=readonly", "-deps", "-f", "{{.ImportPath}}",
		"./diarization", "./inference", "./realtime", "./compatibility", "./modelprofile", "./pcm", "./speechlanguage")
	for dependency := range strings.Lines(dependencies) {
		if strings.Contains(dependency, "go.tnw.sh/freehand/managedruntime") {
			t.Errorf("portable clients depend on native runtime management: %s", dependency)
		}
	}
}

func goList(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("independent dependency inspection failed: %v\n%s", err, output)
	}
	return string(output)
}

// TestPackageDirection inspects imports across every target OS, including files
// not built on this host. Examples may compose packages; production packages
// may only depend on the lower-level owners documented in ARCHITECTURE.md.
func TestPackageDirection(t *testing.T) {
	const module = "go.tnw.sh/freehand/"
	allowed := map[string][]string{
		".":                                {},
		"speechlanguage":                   {},
		"diarization":                      {},
		"pcm":                              {},
		"compatibility":                    {"speechlanguage"},
		"modelprofile":                     {"compatibility", "speechlanguage"},
		"internal/httptransport":           {},
		"internal/testwait":                {},
		"inference":                        {"compatibility", "modelprofile", "speechlanguage", "pcm", "diarization", "internal/httptransport"},
		"realtime":                         {"compatibility", "modelprofile", "speechlanguage", "pcm", "internal/httptransport"},
		"managedruntime":                   {"compatibility", "modelprofile", "speechlanguage", "pcm", "managedruntime/internal/artifact", "managedruntime/internal/process"},
		"managedruntime/internal/artifact": {},
		"managedruntime/internal/process":  {},
		"local":                            {"managedruntime", "inference", "compatibility", "modelprofile", "realtime"},
		"cmd/freehand-transcribe":          {"compatibility", "inference", "managedruntime", "local"},
	}
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "examples" || entry.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		owner := filepath.ToSlash(filepath.Dir(path))
		dependencies, known := allowed[owner]
		if !known {
			t.Errorf("%s: document the new package's dependency boundary", path)
			return nil
		}
		source, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range source.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if dependency, local := strings.CutPrefix(imported, module); local && !slices.Contains(dependencies, dependency) {
				t.Errorf("%s: %s must not depend on %s", path, owner, dependency)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

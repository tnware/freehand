package managedruntime

import (
	"context"
	"path/filepath"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// modelSpec pins a provider-qualified model and its owned cache location.
type modelSpec struct {
	repo, revision, filename, sha256 string
	size                             int64
}

func (m modelSpec) directory(root string) string {
	return filepath.Join(root, "models", filepath.FromSlash(m.repo), m.revision)
}
func (m modelSpec) path(root string) string { return filepath.Join(m.directory(root), m.filename) }

// check verifies the installed file, reusing the last result while it is unchanged.
func (m modelSpec) check(ctx context.Context, root string) error {
	checks := artifact.OpenChecks(root)
	defer checks.Save()
	return checks.File(ctx, m.path(root), m.size, m.sha256)
}

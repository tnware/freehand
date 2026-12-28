package managedruntime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"testing/synctest"

	"go.tnw.sh/freehand/internal/testwait"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

type recoveringAdapter struct {
	workerAdapter
	root string
}

func (a *recoveringAdapter) Inspect(ctx context.Context) (string, []Model, error) {
	if err := artifact.Recover(a.root); err != nil {
		return "", nil, err
	}
	return a.workerAdapter.Inspect(ctx)
}

func TestInstallationOwnershipThroughRetirement(t *testing.T) {
	dir := t.TempDir()
	i := Instance{ID: LegacyInstanceID, Name: "Local", Provider: NeMoSpeechCPP, Model: "parakeet-tdt"}
	root := instanceDirectory(dir, i.ID)
	open := func(want error) *Manager {
		m := NewManager(ManagerOptions{Directory: dir, Instances: []Instance{i}})
		t.Cleanup(func() { _ = m.Close() })
		w := m.workers[i.ID]
		w.status.Supported = true
		w.adapter = &recoveringAdapter{root: root}
		if err := m.Initialize(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := m.WaitOperation(t.Context(), i.ID, 0); !errors.Is(err, want) {
			t.Fatalf("inspection: %v, want %v", err, want)
		}
		return m
	}
	first := open(nil)
	if err := os.MkdirAll(filepath.Join(root, ".runtime-previous"), 0700); err != nil {
		t.Fatal(err)
	}
	second := open(ErrInstallationInUse)
	if err := second.Remove(InstanceRequest{InstanceID: i.ID}); !errors.Is(err, ErrInstallationInUse) {
		t.Fatalf("bypassed ownership: %v", err)
	}
	if err := second.RefreshCatalog(InstanceRequest{InstanceID: i.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.WaitOperation(t.Context(), i.ID, 0); !errors.Is(err, ErrInstallationInUse) {
		t.Fatal("refresh bypassed ownership", err)
	}
	other, err := lockInstallation(instanceDirectory(dir, "other"))
	if err != nil {
		t.Fatal(err)
	}
	other.Close()

	// A deleted worker can still have child monitors or file operations.
	w := first.workers[i.ID]
	w.wg.Add(1)
	func() {
		defer w.wg.Done()
		if err := first.DeleteInstance(InstanceRequest{InstanceID: i.ID}); err != nil {
			t.Fatal(err)
		}
		open(ErrInstallationInUse)
		if _, err := os.Stat(filepath.Join(root, ".runtime-previous")); err != nil {
			t.Fatal("contending inspection recovered files")
		}
	}()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.RefreshCatalog(InstanceRequest{InstanceID: i.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.WaitOperation(t.Context(), i.ID, 0); err != nil {
		t.Fatal("could not reacquire", err)
	}
	if _, err := os.Stat(filepath.Join(root, "runtime")); err != nil {
		t.Fatal("successor failed to recover", err)
	}
}

func TestInstallationLockProcessExit(t *testing.T) {
	const key = "FREEHAND_TEST_LOCK_ROOT"
	if root := os.Getenv(key); root != "" {
		file, err := lockInstallation(root)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		fmt.Print("!")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0) // The OS must release the lock even without Close.
	}
	root := instanceDirectory(t.TempDir(), "voice")
	ctx, cancel := context.WithTimeout(t.Context(), testwait.Limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInstallationLockProcessExit$")
	cmd.Env = append(os.Environ(), key+"="+root)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	_, readErr := io.ReadFull(out, ready[:])
	second, lockErr := lockInstallation(root)
	if second != nil {
		second.Close()
	}
	in.Close()
	if err := cmd.Wait(); err != nil || readErr != nil || ready[0] != '!' || !errors.Is(lockErr, ErrInstallationInUse) {
		t.Fatalf("owner %v, signal %v, contender %v", err, readErr, lockErr)
	}
	f, err := lockInstallation(root)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestInstallationLockRejectsUnsafePath(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err == nil {
		if _, err := lockInstallation(filepath.Join(link, "voice")); !errors.Is(err, ErrUnsafePath) {
			t.Fatal("followed symlink", err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".voice.lock"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := lockInstallation(filepath.Join(dir, "voice")); !errors.Is(err, ErrUnsafePath) {
		t.Fatal(err)
	}
}

func TestShutdownReleasesDrainedInstallationsIndependently(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ready")
	file, err := lockInstallation(root)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	synctest.Test(t, func(t *testing.T) {
		blocked, ready := &worker{}, &worker{lockFile: file}
		blocked.wg.Add(1)
		defer blocked.wg.Done()
		// The host's wait has expired while the first worker is still draining.
		if err := waitWorkers([]*worker{blocked, ready}, 0); err == nil {
			t.Fatal("unexpected shutdown success")
		}
		synctest.Wait()
		next, err := lockInstallation(root)
		if err != nil {
			t.Fatal("unrelated installation retained", err)
		}
		next.Close()
	})
}

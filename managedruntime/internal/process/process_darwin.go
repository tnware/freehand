//go:build darwin

package process

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const supervisorArgument = "--freehand-runtime-supervisor"

var supervisorReady atomic.Bool

// RunSupervisor handles the private re-exec mode before host startup. Normal
// calls register the host entrypoint; missing registration fails closed instead
// of accidentally launching another full copy of the host application.
func RunSupervisor(args []string) (exitCode int, handled bool) {
	if len(args) > 1 && args[1] == supervisorArgument {
		return runRuntimeSupervisor(args[2:]), true
	}
	supervisorReady.Store(true)
	return 0, false
}

func runRuntimeSupervisor(args []string) int {
	if len(args) < 1 || !filepath.IsAbs(args[0]) {
		return 125
	}
	life, ready := os.NewFile(3, "lifetime"), os.NewFile(4, "ready")
	for _, f := range []*os.File{life, ready} {
		st, err := f.Stat()
		if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
			return 125
		}
		unix.CloseOnExec(int(f.Fd()))
	}
	kq, err := unix.Kqueue()
	if err != nil {
		return 125
	}
	defer unix.Close(kq)
	unix.CloseOnExec(kq)
	child := exec.Command(args[0], args[1:]...)
	child.Env = os.Environ()
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if child.Start() != nil {
		return 125
	}
	return superviseRuntimeChild(kq, child, life, ready)
}

// The caller transfers the started child without reaping it first.
func superviseRuntimeChild(kq int, child *exec.Cmd, life, ready *os.File) int {
	pid := child.Process.Pid
	// Observe exit without reaping the group leader. Its reserved PID prevents
	// group-ID reuse until descendants have been killed and Wait reaps it.
	changes := []unix.Kevent_t{
		{Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_ENABLE, Fflags: unix.NOTE_EXIT},
		{Ident: uint64(life.Fd()), Filter: unix.EVFILT_READ, Flags: unix.EV_ADD | unix.EV_ENABLE},
	}
	_, err := unix.Kevent(kq, changes[:1], nil, nil)
	// XNU's EVFILT_PROC attach returns ESRCH once the child has exited, even
	// while its unreaped PID is still reserved. Only this registration error
	// means there is no exit event left to await; other failures stay fatal.
	exited := err == unix.ESRCH
	if exited {
		err = nil
	} else if err == nil {
		_, err = unix.Kevent(kq, changes[1:], nil, nil)
	}
	if err == nil {
		var message [8]byte
		binary.LittleEndian.PutUint64(message[:], uint64(pid))
		_, err = ready.Write(message[:])
	}
	ready.Close()
	if err == nil && !exited {
		events := make([]unix.Kevent_t, 2)
		for {
			_, err = unix.Kevent(kq, nil, events, nil)
			if err != unix.EINTR {
				break
			}
		}
	}
	// Lifetime-pipe EOF covers Stop, cancellation, Quit, and parent SIGKILL.
	// Natural child exit also closes any surviving descendants (e.g. curl).
	_ = unix.Kill(-pid, unix.SIGKILL)
	waitErr := child.Wait()
	if err != nil {
		return 125
	}
	if waitErr != nil {
		if code := child.ProcessState.ExitCode(); code >= 0 {
			return code
		}
		return 125
	}
	return 0
}

func startOwnedProcess(cmd *exec.Cmd) (func(), int, error) {
	if !supervisorReady.Load() {
		return nil, 0, ErrSupervisorRequired
	}
	self, err := os.Executable()
	if err != nil {
		return nil, 0, err
	}
	lifeRead, lifeWrite, err := os.Pipe()
	if err != nil {
		return nil, 0, err
	}
	defer lifeRead.Close()
	readyRead, readyWrite, err := os.Pipe()
	if err != nil {
		lifeWrite.Close()
		return nil, 0, err
	}
	defer readyRead.Close()
	defer readyWrite.Close()
	cmd.Args = append([]string{self, supervisorArgument, cmd.Path}, cmd.Args[1:]...)
	cmd.Path = self
	cmd.ExtraFiles = []*os.File{lifeRead, readyWrite}
	// Ctrl+C reaches the whole foreground group. The supervisor must outlive
	// the host to stop the engine, so give it a group of its own.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = cmd.Start(); err != nil {
		lifeWrite.Close()
		return nil, 0, err
	}
	lifeRead.Close()
	readyWrite.Close()
	_ = readyRead.SetReadDeadline(time.Now().Add(5 * time.Second))
	var message [8]byte
	_, err = io.ReadFull(readyRead, message[:])
	pid := binary.LittleEndian.Uint64(message[:])
	if err != nil || pid == 0 || pid > 1<<31-1 {
		lifeWrite.Close()
		_ = cmd.Wait()
		return nil, 0, errors.New("could not supervise the managed runtime process")
	}
	return func() { _ = lifeWrite.Close() }, int(pid), nil
}

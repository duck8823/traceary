//go:build unix

package filesystem

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/xerrors"
)

// configureCodexAppServerProcess starts the app-server in its own process
// group. Codex installed through npm runs a node shim that spawns the native
// binary, so killing only the direct child could leave the server running.
func configureCodexAppServerProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killCodexAppServerProcessGroup(cmd) }
}

// killCodexAppServerProcessGroup sends SIGKILL to the app-server's process
// group. A group that has already exited is not an error.
func killCodexAppServerProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return xerrors.Errorf("failed to kill codex app-server process group: %w", err)
	}
	return nil
}

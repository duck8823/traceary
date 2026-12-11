//go:build !unix

package filesystem

import (
	"errors"
	"os"
	"os/exec"

	"golang.org/x/xerrors"
)

// configureCodexAppServerProcess keeps the default process setup: process
// groups are Unix-only, so only the direct child is stopped here.
func configureCodexAppServerProcess(*exec.Cmd) {}

// killCodexAppServerProcessGroup kills the direct child.
func killCodexAppServerProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return xerrors.Errorf("failed to kill codex app-server: %w", err)
	}
	return nil
}

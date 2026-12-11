//go:build unix

package filesystem_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// Through an npm node shim the server is a grandchild. Stopping the reader
// must reach it, and stopping must stay bounded even when the server ignores
// stdin EOF.
func TestCodexAppServerRateLimitReader_StopsTheWholeProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "pid")
	t.Setenv(fakeCodexMarkerEnv, marker)
	started := time.Now()
	if _, err := fakeCodexReader(t, "shim").ReadWindows(context.Background()); err != nil {
		t.Fatalf("ReadWindows() error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("ReadWindows() took %s; shutdown must be bounded", elapsed)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("app-server grandchild %d survived the reader", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

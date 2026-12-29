package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
)

// panicMemoryUsecase has no implementation, so any use of it fails the test.
type panicMemoryUsecase struct{ usecase.MemoryUsecase }

func TestAutomaticMemoryExtractionOffByDefault(t *testing.T) {
	newRequest := func(sessionID string) hookMemoryExtractRequest {
		return hookMemoryExtractRequest{
			SessionID:      types.SessionID(sessionID),
			Workspace:      types.Workspace("traceary"),
			DBPath:         filepath.Join(t.TempDir(), "traceary.db"),
			SourceBoundary: "turn_boundary",
		}
	}
	setup := func(t *testing.T) string {
		t.Helper()
		t.Setenv("HOME", t.TempDir())
		stateDir := t.TempDir()
		t.Setenv(hookStateDirEnvKey, stateDir)
		return filepath.Join(stateDir, "memory-extract")
	}
	queued := func(t *testing.T) int {
		t.Helper()
		jobs, unreadable, err := scanHookMemoryExtractJobs()
		if err != nil {
			t.Fatalf("scanHookMemoryExtractJobs() error = %v", err)
		}
		return len(jobs) + len(unreadable)
	}

	t.Run("a session boundary queues nothing and starts no worker", func(t *testing.T) {
		setup(t)
		launched := 0
		c := &RootCLI{memory: panicMemoryUsecase{}, hookMemoryExtractLauncher: func(string) error {
			launched++
			return nil
		}}
		c.scheduleHookMemoryExtract(newRequest("session-1"))
		if got := queued(t); got != 0 || launched != 0 {
			t.Fatalf("queued = %d, launched = %d, want 0 and 0", got, launched)
		}
	})

	t.Run("older requests are discarded, a held lock is kept", func(t *testing.T) {
		queueDir := setup(t)
		path, err := enqueueHookMemoryExtract(newRequest("older"), time.Now().UTC())
		if err != nil {
			t.Fatalf("enqueueHookMemoryExtract() error = %v", err)
		}
		for name, body := range map[string]string{path + ".rerun": "{}", path + ".lock": "", filepath.Join(queueDir, "broken.json"): "{"} {
			if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
				t.Fatalf("WriteFile(%s) error = %v", name, err)
			}
		}
		(&RootCLI{memory: panicMemoryUsecase{}}).scheduleHookMemoryExtract(newRequest("current"))
		if got := queued(t); got != 0 {
			t.Fatalf("queued = %d, want 0", got)
		}
		if _, err := os.Stat(path + ".rerun"); !os.IsNotExist(err) {
			t.Fatalf("rerun marker still present: %v", err)
		}
		if _, err := os.Stat(path + ".lock"); err != nil {
			t.Fatalf("recent lock was removed: %v", err)
		}
	})

	t.Run("a worker that was already launched extracts nothing", func(t *testing.T) {
		setup(t)
		path, err := enqueueHookMemoryExtract(newRequest("older"), time.Now().UTC())
		if err != nil {
			t.Fatalf("enqueueHookMemoryExtract() error = %v", err)
		}
		if err := (&RootCLI{memory: panicMemoryUsecase{}}).runHookMemoryExtractWorker(context.Background(), path); err != nil {
			t.Fatalf("runHookMemoryExtractWorker() error = %v", err)
		}
	})

	t.Run("doctor passes and reports older requests", func(t *testing.T) {
		setup(t)
		check := (&RootCLI{}).inspectHookMemoryExtractDiagnostics(time.Now().UTC())
		if check.Status != doctorStatusPass || check.Message != "automatic memory extraction is off" {
			t.Fatalf("check = %+v, want a plain pass", check)
		}
		if _, err := enqueueHookMemoryExtract(newRequest("older"), time.Now().UTC().Add(-time.Hour)); err != nil {
			t.Fatalf("enqueueHookMemoryExtract() error = %v", err)
		}
		check = (&RootCLI{}).inspectHookMemoryExtractDiagnostics(time.Now().UTC())
		if check.Status != doctorStatusPass || !strings.Contains(check.Message, "1 older queued request(s)") {
			t.Fatalf("check = %+v, want a pass that counts the older request", check)
		}
	})
}

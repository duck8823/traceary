package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestRequeueHookSpoolDeadLetters_ReplaysInTheOrderReceived(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv(hookStateDirEnvKey, stateDir)
	spoolDir := filepath.Join(stateDir, "spool")
	deadDir := filepath.Join(spoolDir, hookSpoolDeadDirName)
	if err := os.MkdirAll(deadDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	// Dead-letter names follow the time of failure, not the time of receipt.
	received := map[string]time.Time{
		"child":   now.Add(-2 * time.Hour),
		"parent":  now.Add(-3 * time.Hour),
		"end":     now.Add(-time.Hour),
		"undated": {},
		"skewed":  now.Add(time.Hour),
	}
	i := 0
	for payload, createdAt := range received {
		record, err := json.Marshal(hookSpoolRecord{
			SchemaVersion: hookSpoolSchemaVersion, Command: "prompt", Client: "claude", Payload: payload,
			CreatedAt: createdAt, AttemptCount: hookSpoolRetryLimit, LastError: "database is locked",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deadDir, fmt.Sprintf("dead-%d.json", i)), record, 0o600); err != nil {
			t.Fatal(err)
		}
		i++
	}

	letters, err := scanHookSpoolDeadLetters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, requeued, err := requeueHookSpoolDeadLetters(letters, now, time.Now().Add(time.Hour))
	if err != nil || requeued != len(received) {
		t.Fatalf("requeued = %d, err = %v, want %d", requeued, err, len(received))
	}
	paths, err := filepath.Glob(filepath.Join(spoolDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var record hookSpoolRecord
		if err := json.Unmarshal(data, &record); err != nil {
			t.Fatal(err)
		}
		got = append(got, record.Payload)
	}
	// Records without a usable time share the requeue time and come last.
	if diff := cmp.Diff([]string{"parent", "child", "end"}, got[:3]); diff != "" {
		t.Fatalf("replay order mismatch (-want +got):\n%s", diff)
	}
}

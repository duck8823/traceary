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
	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
)

const migrationLastError = "failed to initialize store: store has unapplied data-dependent migrations (39); run `traceary doctor --fix`"

// deadLetterDir points the hook state at an empty directory and returns its
// dead-letter directory.
func deadLetterDir(t *testing.T) string {
	t.Helper()
	stateDir := t.TempDir()
	t.Setenv(hookStateDirEnvKey, stateDir)
	dir := filepath.Join(stateDir, "spool", hookSpoolDeadDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func promptDeadLetter(prompt, lastError string) hookSpoolRecord {
	return hookSpoolRecord{
		SchemaVersion: hookSpoolSchemaVersion,
		Command:       "prompt",
		Client:        "claude",
		Payload:       fmt.Sprintf(`{"prompt":%q,"session_id":"s-dead","cwd":"/tmp"}`, prompt),
		CreatedAt:     time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		AttemptCount:  hookSpoolRetryLimit,
		LastError:     lastError,
	}
}

func writeDeadLetterFile(t *testing.T, dir, name string, record hookSpoolRecord, modifiedAt time.Time) {
	t.Helper()
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	writeRawDeadLetter(t, dir, name, data, modifiedAt)
}

func writeRawDeadLetter(t *testing.T, dir, name string, data []byte, modifiedAt time.Time) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
		t.Fatal(err)
	}
}

func jsonNames(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, filepath.Base(path))
	}
	return names
}

func TestHookSpoolDeadLetterRequeueable(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"failed to ping SQLite DB: context deadline exceeded":                true,
		"Kimi usage session index scan cancelled: context deadline exceeded": true,
		"failed to insert hook delivery ledger row: database is locked":      true,
		migrationLastError:                             true,
		"invalid Kimi usage record metadata":           true,
		"conflicting duplicate Claude assistant usage": true,
		"failed to load Claude usage source: Claude usage source exceeds 104857600-byte limit": true,
		"failed to load Codex usage source: Codex usage source exceeds 104857600-byte limit":   true,
		"invalid Claude usage JSON event": false,
		"":                                false,
	}
	for lastError, want := range cases {
		if got := hookSpoolDeadLetterRequeueable(lastError); got != want {
			t.Fatalf("hookSpoolDeadLetterRequeueable(%q) = %t, want %t", lastError, got, want)
		}
	}
}

func TestFixHookSpool_DeletesOnlyAgedDeadLettersWithoutAnEvent(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	aged := now.Add(-hookSpoolDeadRetention - time.Hour)

	writeDeadLetterFile(t, dir, "unknown-error.json", promptDeadLetter("x", "invalid Claude usage JSON event"), aged)
	writeRawDeadLetter(t, dir, "newer-schema.json", []byte(`{"schema_version":2,"payload":"{}"}`), aged)
	writeDeadLetterFile(t, dir, "wrapped-newer-schema.json", hookSpoolRecord{SchemaVersion: hookSpoolSchemaVersion, Payload: `{"schema_version":2}`}, aged)
	writeRawDeadLetter(t, dir, "fresh-broken.json", []byte(`{"schema`), now)
	writeRawDeadLetter(t, dir, "aged-broken.json", []byte(`{"schema`), aged)
	writeDeadLetterFile(t, dir, "aged-wrapped-broken.json", hookSpoolRecord{SchemaVersion: hookSpoolSchemaVersion, Payload: `{"schema`}, aged)
	writeRawDeadLetter(t, dir, "aged-empty.json", []byte(`{"schema_version":1}`), aged)
	before := jsonNames(t, dir)

	if _, err := (&RootCLI{}).fixHookSpoolRequeueThenDrain(context.Background(), now, true); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(before, jsonNames(t, dir)); diff != "" {
		t.Fatalf("dry-run changed dead letters (-want +got):\n%s", diff)
	}

	result, err := (&RootCLI{}).fixHookSpoolRequeueThenDrain(context.Background(), now, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"fresh-broken.json", "newer-schema.json", "unknown-error.json", "wrapped-newer-schema.json"}
	if diff := cmp.Diff(want, jsonNames(t, dir)); diff != "" {
		t.Fatalf("dead letters mismatch (-want +got):\n%s", diff)
	}
	if result.Metrics["pruned_dead"] != 3 || result.Metrics["dead_remaining"] != 4 {
		t.Fatalf("metrics = %v, want pruned_dead=3 dead_remaining=4", result.Metrics)
	}
}

func TestFixHookSpool_RecoversAgedMigrationFailuresBeyondOneBatch(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	aged := now.Add(-hookSpoolDeadRetention - time.Hour)
	total := hookSpoolDeadRequeueLimit + 7
	for i := range total {
		writeDeadLetterFile(t, dir, fmt.Sprintf("m-%04d.json", i), promptDeadLetter(fmt.Sprint(i), migrationLastError), aged)
	}
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

	result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now, false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"requeued": total, "skipped_nontransient": 0, "replayed": total, "failed": 0, "remaining": 0, "unreadable": 0,
		"pruned_dead": 0, "dead_remaining": 0, "dead_recoverable": 0, "pruned_tmp": 0,
	}
	if diff := cmp.Diff(want, result.Metrics); diff != "" {
		t.Fatalf("metrics mismatch (-want +got):\n%s", diff)
	}
	if events.logCalls != total {
		t.Fatalf("logCalls = %d, want %d", events.logCalls, total)
	}
}

func TestFixHookSpool_LeavesUnreachedDeadLettersInPlace(t *testing.T) {
	dir := deadLetterDir(t)
	total := hookSpoolDeadRequeueLimit + 7
	for i := range total {
		writeDeadLetterFile(t, dir, fmt.Sprintf("m-%04d.json", i), promptDeadLetter(fmt.Sprint(i), migrationLastError), time.Now())
	}
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	origin := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	hookSpoolDeadRequeueClock = func() time.Time {
		// The wall is reached once the first batch has been replayed.
		if events.logCalls >= hookSpoolDeadRequeueLimit {
			return origin.Add(hookSpoolDeadRequeueDoctorWall)
		}
		return origin
	}
	t.Cleanup(func() { hookSpoolDeadRequeueClock = nil })

	result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), origin, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Metrics["replayed"] != hookSpoolDeadRequeueLimit || result.Metrics["remaining"] != 0 || result.Metrics["dead_recoverable"] != 7 {
		t.Fatalf("metrics = %v, want one replayed batch and 7 unreached", result.Metrics)
	}
	if got := len(jsonNames(t, dir)); got != 7 {
		t.Fatalf("dead letters = %d, want 7", got)
	}
}

func TestFixHookSpool_FailedRecoveryReturnsBehindUntriedDeadLetters(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	writeDeadLetterFile(t, dir, "first.json", promptDeadLetter("first", migrationLastError), now)
	events := &spoolEventUsecaseStub{logErr: xerrors.New("invalid Kimi usage record metadata")}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

	result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now, false)
	if err != nil {
		t.Fatal(err)
	}
	if events.logCalls != 1 || result.Metrics["failed"] != 1 || result.Metrics["remaining"] != 0 || result.Metrics["dead_remaining"] != 1 {
		t.Fatalf("logCalls = %d metrics = %v, want one failed attempt back in dead/", events.logCalls, result.Metrics)
	}

	later := promptDeadLetter("later", migrationLastError)
	later.CreatedAt = later.CreatedAt.Add(time.Hour)
	writeDeadLetterFile(t, dir, "later.json", later, now)
	letters, err := scanHookSpoolDeadLetters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var counts []int
	for _, letter := range filterHookSpoolDeadLetters(letters, hookSpoolDeadLetterRecoverable) {
		counts = append(counts, letter.requeueCount)
	}
	if diff := cmp.Diff([]int{0, 1}, counts); diff != "" {
		t.Fatalf("requeue counts mismatch (-want +got):\n%s", diff)
	}
}

func TestFixHookSpool_StopsWithoutUsingAttemptsWhileTheStoreIsUnavailable(t *testing.T) {
	for name, storeErr := range map[string]error{
		"offline migrations": &apptypes.OfflineMigrationsRequiredError{Versions: []int64{39}},
		"maintenance":        &apptypes.StoreMaintenancePendingError{},
	} {
		t.Run(name, func(t *testing.T) {
			dir := deadLetterDir(t)
			now := time.Now().UTC()
			writeDeadLetterFile(t, dir, "dead.json", promptDeadLetter("dead", migrationLastError), now)
			pending := promptDeadLetter("pending", "")
			pending.AttemptCount = 1
			writeDeadLetterFile(t, filepath.Dir(dir), "a.json", pending, now)
			writeDeadLetterFile(t, filepath.Dir(dir), "b.json", pending, now)
			events := &spoolEventUsecaseStub{logErr: xerrors.Errorf("failed to initialize store: %w", storeErr)}
			root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

			result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now, false)
			if err != nil {
				t.Fatal(err)
			}
			if events.logCalls != 1 || result.Metrics["failed"] != 0 || result.Metrics["remaining"] != 2 || result.Metrics["requeued"] != 0 || result.Metrics["dead_recoverable"] != 1 {
				t.Fatalf("logCalls = %d metrics = %v, want the backlog untouched after one try", events.logCalls, result.Metrics)
			}
			if diff := cmp.Diff([]string{"a.json", "b.json"}, jsonNames(t, filepath.Dir(dir))); diff != "" {
				t.Fatalf("pending records mismatch (-want +got):\n%s", diff)
			}
			data, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "a.json"))
			if err != nil {
				t.Fatal(err)
			}
			var record hookSpoolRecord
			if err := json.Unmarshal(data, &record); err != nil {
				t.Fatal(err)
			}
			if record.AttemptCount != 1 {
				t.Fatalf("attempts = %d, want 1", record.AttemptCount)
			}
		})
	}
}

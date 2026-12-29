package cli

import (
	"context"
	"encoding/json"
	"errors"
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
		"failed to ping SQLite DB: context deadline exceeded":                                  true,
		"Kimi usage session index scan cancelled: context deadline exceeded":                   true,
		"failed to insert hook delivery ledger row: database is locked":                        true,
		"failed to save event: database table is locked":                                       true,
		"failed to save event: SQLITE_BUSY":                                                    true,
		migrationLastError:                                                                     true,
		"invalid Kimi usage record metadata":                                                   true,
		"conflicting duplicate Claude assistant usage":                                         true,
		"failed to load Claude usage source: Claude usage source exceeds 104857600-byte limit": true,
		"failed to load Codex usage source: Codex usage source exceeds 104857600-byte limit":   true,
		"failed to load Codex usage source: failed to scan Codex usage source":                 true,
		"session s-1 registration metadata conflicts with recorded identity":                   true,
		"cannot start session s-1 with itself as parent: invalid session state":                true,
		"parent session not found: s-1":                                                        true,
		"cannot end session s-1: invalid session state":                                        true,
		"unsupported hook spool command: muse":                                                 true,
		"session s-1 already ended with terminal reason \"x\" under a different delivery":      false,
		"invalid Claude usage JSON event":                                                      false,
		"":                                                                                     false,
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
		"pruned_dead": 0, "duplicates": 0, "dead_remaining": 0, "dead_recoverable": 0, "pruned_tmp": 0,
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

func TestFixHookSpool_OffersTheFixForFewUntriedDeadLetters(t *testing.T) {
	retried := promptDeadLetter("retried", migrationLastError)
	retried.RequeueCount = 1
	for name, tt := range map[string]struct {
		record hookSpoolRecord
		want   string
	}{
		"untried recoverable": {record: promptDeadLetter("untried", migrationLastError), want: doctorStatusWarn},
		"already retried":     {record: retried, want: doctorStatusPass},
		"unknown failure":     {record: promptDeadLetter("unknown", "prompt is empty"), want: doctorStatusPass},
	} {
		t.Run(name, func(t *testing.T) {
			writeDeadLetterFile(t, deadLetterDir(t), "dead.json", tt.record, time.Now())
			root := NewRootCLI()
			for mode, check := range map[string]doctorCheck{
				"metadata": root.inspectHookSpoolFilesystemMetadata(),
				"full":     root.inspectHookSpoolDiagnostics([]string{"claude"}),
			} {
				if check.Status != tt.want || check.AutoFixAvailable != (tt.want == doctorStatusWarn) {
					t.Fatalf("%s: status = %s fix = %v, want %s", mode, check.Status, check.AutoFixAvailable, tt.want)
				}
			}
		})
	}
}

func TestFixHookSpool_UsesTheSharedApplyDeadline(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	writeDeadLetterFile(t, dir, "dead.json", promptDeadLetter("dead", migrationLastError), now)
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	ctx := context.WithValue(context.Background(), doctorApplyDeadlineContextKey{}, now.Add(-time.Second))

	result, err := root.fixHookSpoolRequeueThenDrain(ctx, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if events.logCalls != 0 || result.Metrics["dead_recoverable"] != 1 {
		t.Fatalf("logCalls = %d metrics = %v, want nothing started", events.logCalls, result.Metrics)
	}
}

func TestRequeueHookSpoolDeadLetters_StopsAtTheDeadlineWithinABatch(t *testing.T) {
	dir := deadLetterDir(t)
	start := time.Now().UTC()
	for i := range 3 {
		writeDeadLetterFile(t, dir, fmt.Sprintf("%d.json", i), promptDeadLetter(fmt.Sprint(i), migrationLastError), start)
	}
	letters, err := scanHookSpoolDeadLetters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ticks := 0
	hookSpoolDeadRequeueClock = func() time.Time { ticks++; return start.Add(time.Duration(ticks) * time.Second) }
	t.Cleanup(func() { hookSpoolDeadRequeueClock = nil })
	handled, moved, err := requeueHookSpoolDeadLetters(letters, start, start.Add(2500*time.Millisecond))
	if err != nil || handled != 2 || moved != 2 {
		t.Fatalf("handled = %d moved = %d err = %v, want 2", handled, moved, err)
	}
	if dead := jsonNames(t, dir); len(dead) != 1 {
		t.Fatalf("dead = %v, want the unreached letter", dead)
	}
}

func TestRequeueHookSpoolDeadLetters_ConcurrentClaimsSeeEachRecordOnceAndComplete(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	const total = 300
	for i := range total {
		// Older than the stale claim age, which stale recovery must not act on.
		writeDeadLetterFile(t, dir, fmt.Sprintf("%03d.json", i), promptDeadLetter(fmt.Sprint(i), migrationLastError), now.Add(-time.Hour))
	}
	letters, err := scanHookSpoolDeadLetters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, _, err := requeueHookSpoolDeadLetters(letters, now, now.Add(time.Hour))
			done <- err
		}()
	}
	seen := map[string]int{}
	for finished := 0; finished < 2 || len(jsonNames(t, filepath.Dir(dir))) > 0; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			finished++
		default:
		}
		if err := recoverStaleClaimedHookSpoolRecords(time.Now()); err != nil {
			t.Fatal(err)
		}
		paths, err := listHookSpoolRecordPaths()
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			claimed, ok, err := claimHookSpoolRecord(path)
			if err != nil || !ok {
				t.Fatalf("claim = %v err = %v", ok, err)
			}
			record, readable, err := loadClaimedHookSpoolRecord(claimed, readHookSpoolFile)
			if err != nil || !readable || shouldDeadLetter(record.AttemptCount) {
				t.Fatalf("attempts = %d readable = %v err = %v, want a complete record", record.AttemptCount, readable, err)
			}
			seen[record.Payload]++
			if err := os.Remove(claimed); err != nil {
				t.Fatal(err)
			}
		}
	}
	for payload, count := range seen {
		if count != 1 {
			t.Fatalf("%s seen %d times", payload, count)
		}
	}
	if len(seen) != total {
		t.Fatalf("seen = %d, want %d", len(seen), total)
	}
}

func TestRecoverStaleClaimedHookSpoolRecords_IgnoresAnUnfinishedRewrite(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	old := time.Now().Add(-time.Hour)
	record := promptDeadLetter("one", "")
	writeDeadLetterFile(t, spool, "a.json.claim-01", record, old)
	writeDeadLetterFile(t, spool, "a.json.claim-01.tmp", record, old)
	if err := recoverStaleClaimedHookSpoolRecords(time.Now()); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"a.json"}, jsonNames(t, spool)); diff != "" {
		t.Fatalf("pending mismatch (-want +got):\n%s", diff)
	}
}

func TestDrainHookSpoolRecordsUntil_TriesEveryRecordWhenAFullRoundFails(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	const total = 201
	for i := range total {
		record := promptDeadLetter(fmt.Sprint(i), "")
		record.AttemptCount = 0
		writeDeadLetterFile(t, spool, fmt.Sprintf("%04d.json", i), record, time.Now())
	}
	events := &spoolEventUsecaseStub{logErr: xerrors.New("prompt is empty")}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	result := root.drainHookSpoolRecordsUntil(context.Background(), total, hookSpoolDrainPolicy{deadline: time.Now().Add(time.Hour)})
	if events.logCalls < total || result.Failed < total || result.Remaining != total {
		t.Fatalf("logCalls = %d result = %+v, want all %d tried", events.logCalls, result, total)
	}
}

func TestFixHookSpool_ReplaysOneOfTwoIdenticalDeadLetters(t *testing.T) {
	dir := deadLetterDir(t)
	now := time.Now().UTC()
	writeDeadLetterFile(t, dir, "a.json", promptDeadLetter("same", migrationLastError), now)
	writeDeadLetterFile(t, dir, "b.json", promptDeadLetter("same", migrationLastError), now)
	later := promptDeadLetter("same", migrationLastError)
	later.CreatedAt = later.CreatedAt.Add(time.Microsecond)
	writeDeadLetterFile(t, dir, "c.json", later, now)
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

	if _, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now, true); err != nil {
		t.Fatal(err)
	}
	if dead := jsonNames(t, dir); len(dead) != 3 {
		t.Fatalf("dead = %v, want a dry run to keep all", dead)
	}
	result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now, false)
	if err != nil {
		t.Fatal(err)
	}
	if events.logCalls != 2 || result.Metrics["duplicates"] != 1 || result.Metrics["dead_remaining"] != 0 {
		t.Fatalf("logCalls = %d metrics = %v, want the same prompt recorded once per delivery", events.logCalls, result.Metrics)
	}
}

func TestRewriteHookSpoolRecord_DoesNotRecreateALostClaim(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	path := filepath.Join(spool, "a.json.claim-01")
	if err := rewriteHookSpoolRecord(path, promptDeadLetter("lost", "")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if entries, err := os.ReadDir(spool); err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v err = %v, want only dead/", entries, err)
	}
}

func TestClaimHookSpoolRecord_LeavesTheTargetOfASymlinkUntouched(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	outside := t.TempDir()
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	writeRawDeadLetter(t, outside, "target.json", []byte("{}"), old)
	link := filepath.Join(spool, "link.json")
	if err := os.Symlink(filepath.Join(outside, "target.json"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, ok, err := claimHookSpoolRecord(link); err != nil || !ok {
		t.Fatalf("claim = %v err = %v", ok, err)
	}
	info, err := os.Stat(filepath.Join(outside, "target.json"))
	if err != nil || !info.ModTime().Equal(old) {
		t.Fatalf("target mtime = %v err = %v, want %v", info.ModTime(), err, old)
	}
}

func TestFixHookSpool_RestoresAnAbandonedClaim(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	record := promptDeadLetter("abandoned", "")
	record.AttemptCount = 0
	writeDeadLetterFile(t, spool, "a.json.claim-01", record, time.Now().Add(-time.Hour))
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	if check := root.inspectHookSpoolFilesystemMetadata(); !check.AutoFixAvailable {
		t.Fatalf("status = %s, want the fix offered", check.Status)
	}
	if _, err := root.fixHookSpoolRequeueThenDrain(context.Background(), time.Now().UTC(), false); err != nil {
		t.Fatal(err)
	}
	if events.logCalls != 1 {
		t.Fatalf("logCalls = %d, want the claim replayed", events.logCalls)
	}
}

func TestHookSpoolDeliveryKeyOf_DiffersByWorkspace(t *testing.T) {
	t.Parallel()
	workspace, unknown := "github.com/example/repo", ""
	keys := map[hookSpoolDeliveryKey]bool{}
	for _, change := range []func(*hookSpoolRecord){
		func(*hookSpoolRecord) {},
		func(r *hookSpoolRecord) { r.ResolvedWorkspace = &unknown },
		func(r *hookSpoolRecord) { r.ResolvedWorkspace = &workspace },
		func(r *hookSpoolRecord) { r.WorkspaceCaptureFailed = true },
	} {
		record := promptDeadLetter("same", "")
		change(&record)
		keys[hookSpoolDeliveryKeyOf(record)] = true
	}
	if len(keys) != 4 {
		t.Fatalf("distinct keys = %d, want 4", len(keys))
	}
}

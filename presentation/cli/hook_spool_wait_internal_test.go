package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"
)

const busyLastError = "failed to save event: database is locked (5) (SQLITE_BUSY)"

func waitName(notBefore time.Time, suffix string) string {
	return hookSpoolWaitPrefix + notBefore.UTC().Format(hookSpoolWaitTimeLayout) + "-" + suffix + ".json"
}

func readSpoolFile(t *testing.T, path string) hookSpoolRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record hookSpoolRecord
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestRequeueHookSpoolRecord_BusyRecordWaitsWithGrowingDelays(t *testing.T) {
	dir := deadLetterDir(t)
	spool := filepath.Dir(dir)
	record := promptDeadLetter("busy", "")
	record.AttemptCount = 0
	writeDeadLetterFile(t, spool, "a.json", record, time.Now())

	for range hookSpoolRetryLimit - 1 {
		path := filepath.Join(spool, jsonNames(t, spool)[0])
		if err := requeueHookSpoolRecord(path, busyLastError); err != nil {
			t.Fatal(err)
		}
		if name := jsonNames(t, spool)[0]; !strings.HasPrefix(name, "zz-retry-") {
			t.Fatalf("name = %q, want an immediate retry", name)
		}
	}
	var got []time.Duration
	for {
		path := filepath.Join(spool, jsonNames(t, spool)[0])
		if err := requeueHookSpoolRecord(path, busyLastError); err != nil {
			t.Fatal(err)
		}
		names := jsonNames(t, spool)
		if len(names) == 0 {
			break
		}
		notBefore, ok := hookSpoolWaitUntil(names[0])
		if !ok {
			t.Fatalf("name = %q, want a waiting record", names[0])
		}
		got = append(got, time.Until(notBefore).Round(time.Minute))
		waiting := readSpoolFile(t, filepath.Join(spool, names[0]))
		// An older release only knows attempt_count and must still replay it.
		if shouldDeadLetter(waiting.AttemptCount) || waiting.WaitCount != len(got) {
			t.Fatalf("attempts = %d waits = %d, want a replayable record with %d waits", waiting.AttemptCount, waiting.WaitCount, len(got))
		}
	}
	if diff := cmp.Diff(hookSpoolWaitDelays[:], got); diff != "" {
		t.Fatalf("delays mismatch (-want +got):\n%s", diff)
	}
	if names := jsonNames(t, dir); len(names) != 1 {
		t.Fatalf("dead = %v, want the record after the last wait", names)
	}
}

func TestRequeueHookSpoolRecord_OtherFailureNeverWaits(t *testing.T) {
	for name, waits := range map[string]int{"first exhaustion": 0, "after a wait": 1} {
		t.Run(name, func(t *testing.T) {
			dir := deadLetterDir(t)
			spool := filepath.Dir(dir)
			record := promptDeadLetter("other", busyLastError)
			record.AttemptCount = hookSpoolRetryLimit - 1
			record.WaitCount = waits
			writeDeadLetterFile(t, spool, "a.json", record, time.Now())
			if err := requeueHookSpoolRecord(filepath.Join(spool, "a.json"), "prompt is empty"); err != nil {
				t.Fatal(err)
			}
			if pending, dead := jsonNames(t, spool), jsonNames(t, dir); len(pending) != 0 || len(dead) != 1 {
				t.Fatalf("pending = %v dead = %v, want a dead letter", pending, dead)
			}
		})
	}
}

func TestDrainHookSpoolRecords_HookSkipsWaitingRecordsUntilTheirTime(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	now := time.Now()
	record := promptDeadLetter("waiting", busyLastError)
	record.AttemptCount = hookSpoolRetryLimit - 1
	later := waitName(now.Add(time.Hour), "later")
	writeDeadLetterFile(t, spool, waitName(now.Add(-time.Minute), "due"), record, now)
	writeDeadLetterFile(t, spool, later, record, now.Add(-time.Hour))
	writeDeadLetterFile(t, spool, "zz-wait-unknown.json", record, now)
	events := &spoolEventUsecaseStub{}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

	replayed, failed := root.drainHookSpoolRecords(context.Background(), 5)
	if replayed != 2 || failed != 0 {
		t.Fatalf("replayed = %d failed = %d, want the due and the unreadable name", replayed, failed)
	}
	if diff := cmp.Diff([]string{later}, jsonNames(t, spool)); diff != "" {
		t.Fatalf("pending mismatch (-want +got):\n%s", diff)
	}
}

func TestDrainHookSpoolRecords_HookStopsAfterTheFirstBusyFailure(t *testing.T) {
	for name, tt := range map[string]struct {
		err   error
		calls int
	}{
		"busy store":    {err: xerrors.New(busyLastError), calls: 1},
		"other failure": {err: xerrors.New("prompt is empty"), calls: 3},
	} {
		t.Run(name, func(t *testing.T) {
			spool := filepath.Dir(deadLetterDir(t))
			record := promptDeadLetter("pending", "")
			record.AttemptCount = 0
			for _, file := range []string{"a.json", "b.json", "c.json"} {
				writeDeadLetterFile(t, spool, file, record, time.Now())
			}
			events := &spoolEventUsecaseStub{logErr: tt.err}
			root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
			if _, failed := root.drainHookSpoolRecords(context.Background(), 5); failed != tt.calls || events.logCalls != tt.calls {
				t.Fatalf("failed = %d calls = %d, want %d", failed, events.logCalls, tt.calls)
			}
			if names := jsonNames(t, spool); len(names) != 3 {
				t.Fatalf("pending = %v, want all three kept", names)
			}
		})
	}
}

func TestFixHookSpool_RetriesWaitingRecordsOncePerRun(t *testing.T) {
	for name, tt := range map[string]struct {
		err       error
		remaining int
		waits     int
	}{
		"store is free again": {},
		"store is still busy": {err: xerrors.New(busyLastError), remaining: 1, waits: 3},
	} {
		t.Run(name, func(t *testing.T) {
			spool := filepath.Dir(deadLetterDir(t))
			now := time.Now()
			record := promptDeadLetter("waiting", busyLastError)
			record.AttemptCount = hookSpoolRetryLimit - 1
			record.WaitCount = 2
			writeDeadLetterFile(t, spool, waitName(now.Add(5*time.Hour), "a"), record, now.Add(-time.Hour))
			events := &spoolEventUsecaseStub{logErr: tt.err}
			root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))

			result, err := root.fixHookSpoolRequeueThenDrain(context.Background(), now.UTC(), false)
			if err != nil {
				t.Fatal(err)
			}
			if events.logCalls != 1 || result.Metrics["remaining"] != tt.remaining {
				t.Fatalf("calls = %d metrics = %v, want one try", events.logCalls, result.Metrics)
			}
			names := jsonNames(t, spool)
			if len(names) != tt.remaining {
				t.Fatalf("pending = %v, want %d", names, tt.remaining)
			}
			if tt.remaining > 0 {
				if got := readSpoolFile(t, filepath.Join(spool, names[0])); got.WaitCount != tt.waits {
					t.Fatalf("waits = %d, want %d", got.WaitCount, tt.waits)
				}
			}
		})
	}
}

func TestFixHookSpool_ReachesWaitingRecordsBehindManyFailures(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	old := time.Now().Add(-time.Hour)
	const total = 201
	for i := range total {
		record := promptDeadLetter(fmt.Sprint(i), busyLastError)
		record.AttemptCount = hookSpoolRetryLimit - 1
		writeDeadLetterFile(t, spool, waitName(old.Add(5*time.Hour), fmt.Sprintf("%04d", i)), record, old)
	}
	events := &spoolEventUsecaseStub{logErr: xerrors.New(busyLastError)}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	if _, err := root.fixHookSpoolRequeueThenDrain(context.Background(), time.Now().UTC(), false); err != nil {
		t.Fatal(err)
	}
	if events.logCalls != total {
		t.Fatalf("logCalls = %d, want each of %d records tried once", events.logCalls, total)
	}
}

func TestFixHookSpool_ReachesWaitingRecordsBehindOrdinaryFailures(t *testing.T) {
	spool := filepath.Dir(deadLetterDir(t))
	old := time.Now().Add(-time.Hour)
	const total = 200
	for i := range total {
		record := promptDeadLetter(fmt.Sprint(i), "")
		record.AttemptCount = 0
		writeDeadLetterFile(t, spool, fmt.Sprintf("a-%04d.json", i), record, old)
	}
	waiting := promptDeadLetter("waiting", busyLastError)
	waiting.AttemptCount = hookSpoolRetryLimit - 1
	waiting.WaitCount = 1
	writeDeadLetterFile(t, spool, waitName(old.Add(5*time.Hour), "a"), waiting, old)
	events := &spoolEventUsecaseStub{logErr: xerrors.New("some other failure")}
	root := NewRootCLI(WithStoreManagement(&spoolStoreManagementStub{}), WithEvent(events))
	if _, err := root.fixHookSpoolRequeueThenDrain(context.Background(), time.Now().UTC(), false); err != nil {
		t.Fatal(err)
	}
	if events.logCalls != total+1 {
		t.Fatalf("logCalls = %d, want each of %d records tried once", events.logCalls, total+1)
	}
}

func TestIsHookSpoolStoreBusy(t *testing.T) {
	t.Parallel()
	for lastError, want := range map[string]bool{
		busyLastError: true,
		"failed to save event: database table is locked":      true,
		"failed to save event: SQLITE_BUSY":                   true,
		"failed to ping SQLite DB: context deadline exceeded": true,
		"prompt is empty": false,
	} {
		if got := isHookSpoolStoreBusy(lastError); got != want {
			t.Fatalf("isHookSpoolStoreBusy(%q) = %t, want %t", lastError, got, want)
		}
	}
}

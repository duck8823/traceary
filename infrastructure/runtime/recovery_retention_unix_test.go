//go:build darwin || linux

package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// TestRecoveryRetentionKeepsSequentialResumeChainsRecoverable drives the real
// resume journal path past the 1,024-record bound: every run still gets its
// recovery record because the oldest consumed units are retired in the same
// write, and the newest record stays resumable.
func TestRecoveryRetentionKeepsSequentialResumeChainsRecoverable(t *testing.T) {
	ctx := context.Background()
	h := newRecoveryHistory(t)
	last := domain.MaxLaunchRequests - 1
	for i := range last {
		h.launch(i, domain.RunExited, false)
		h.record(i, true)
		h.attempt(i, i+1, domain.ResumeConfirmed)
	}
	h.resumable(last)
	store, root := h.write()
	const extra = 3
	for n := last + 1; n <= last+extra; n++ {
		records, err := store.ListRecovery(ctx)
		if err != nil {
			t.Fatal(err)
		}
		origin, err := domain.RecoveryRecordFrom(records[len(records)-1])
		if err != nil {
			t.Fatal(err)
		}
		attempt, err := domain.NewResumeAttempt(fmt.Sprintf("chain-%d", n), origin, historyIdentity(n))
		if err != nil {
			t.Fatal(err)
		}
		if _, fresh, err := store.ReserveResume(ctx, attempt.Snapshot()); err != nil || !fresh {
			t.Fatalf("run %d reserve: %v %v", n, fresh, err)
		}
		b := h.base
		descriptor, err := domain.LaunchDescriptorOf(historyIdentity(n), b.Target, b.Profile)
		if err != nil {
			t.Fatal(err)
		}
		if err = store.ReserveLaunch(ctx, descriptor.Snapshot()); err != nil {
			t.Fatal(err)
		}
		if err = descriptor.Started(1000 + n); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
			t.Fatal(err)
		}
		before := attempt.Snapshot()
		if err = attempt.MarkStarted(); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveResume(ctx, before, attempt.Snapshot()); err != nil {
			t.Fatal(err)
		}
		successor, err := domain.NewRecoveryRecord(h.binding(n))
		if err != nil {
			t.Fatal(err)
		}
		if err = store.SaveRecovery(ctx, successor.Snapshot()); err != nil {
			t.Fatalf("run %d lost its recovery record: %v", n, err)
		}
		before = attempt.Snapshot()
		if err = attempt.Confirm(h.binding(n)); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveResume(ctx, before, attempt.Snapshot()); err != nil {
			t.Fatal(err)
		}
		if err = descriptor.Exit(0); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
			t.Fatal(err)
		}
		if err = successor.ObserveOwnedExit(historyIdentity(n), 0); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveRecovery(ctx, successor.Snapshot()); err != nil {
			t.Fatal(err)
		}
	}
	doc, _ := readRecoveryFile(t, root)
	runs := recordRuns(doc)
	got := map[string]any{
		"version": doc.Version, "records": len(doc.Records), "attempts": len(doc.Attempts),
		"retired_records": doc.RetiredRecords.Retired, "retired_attempts": doc.RetiredAttempts.Retired,
		"first": runs[0], "last": runs[len(runs)-1],
	}
	want := map[string]any{
		"version": retentionVersion, "records": domain.MaxLaunchRequests, "attempts": domain.MaxLaunchRequests - 1,
		"retired_records": uint64(extra), "retired_attempts": uint64(extra),
		"first": historyIdentity(extra).Run, "last": historyIdentity(last + extra).Run,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("recovery retention mismatch (-want +got):\n%s", diff)
	}
	if doc.RetiredRecords.Revision != *doc.Revision-2 {
		t.Fatalf("summary revision %d does not pin the retiring write (document %d)", doc.RetiredRecords.Revision, *doc.Revision)
	}
	audit, err := OpenMetadataStore(root, MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	export, err := audit.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]uint64{extra, extra}, []uint64{export.RetiredRecoveryRecords, export.RetiredResumeAttempts}); diff != "" {
		t.Fatalf("export retired counts (-want +got):\n%s", diff)
	}
}

// TestRecoveryRetentionNeverRetiresRecoverableOrUncertainUnits seeds a full
// record list whose oldest unit is made ineligible by exactly one fact. The next
// eligible unit (index 1) must be retired instead, never the candidate.
func TestRecoveryRetentionNeverRetiresRecoverableOrUncertainUnits(t *testing.T) {
	const candidate, control, successor, controlSuccessor, other = 0, 1, 5000, 5001, 5002
	for _, tc := range []struct {
		name string
		seed func(h *recoveryHistory)
	}{
		{name: "an eligible candidate is retired first", seed: func(h *recoveryHistory) { h.consumedUnit(candidate, successor) }},
		{name: "a settled unit is preferred over an older never resumed record", seed: func(h *recoveryHistory) { h.resumable(candidate) }},
		{name: "a settled unit is preferred over an older record with only failed-before-start attempts", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.attempt(candidate, successor, domain.ResumeFailedBeforeStart)
		}},
		{name: "a reserved attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.attempt(candidate, successor, domain.ResumeReserved)
		}},
		{name: "a started attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunExited, false)
			h.attempt(candidate, successor, domain.ResumeStarted)
		}},
		{name: "an unknown attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunExited, false)
			h.attempt(candidate, successor, domain.ResumeUnknown)
		}},
		{name: "a confirmed attempt with a live successor keeps the conversation", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunLive, false)
			h.attempt(candidate, successor, domain.ResumeConfirmed)
		}},
		{name: "a confirmed attempt with a publication-uncertain successor is kept", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunExited, true)
			h.attempt(candidate, successor, domain.ResumeConfirmed)
		}},
		{name: "a publication-uncertain origin launch is kept", seed: func(h *recoveryHistory) {
			h.launch(candidate, domain.RunExited, true)
			h.record(candidate, true)
			h.launch(successor, domain.RunExited, false)
			h.attempt(candidate, successor, domain.ResumeConfirmed)
		}},
		{name: "a record read as the successor receipt of an unknown attempt is kept", seed: func(h *recoveryHistory) {
			h.consumedUnit(candidate, successor)
			h.resumable(other)
			h.attempt(other, candidate, domain.ResumeUnknown)
		}},
		{name: "an unexited record is kept", seed: func(h *recoveryHistory) {
			h.launch(candidate, domain.RunLive, false)
			h.record(candidate, false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRecoveryHistory(t)
			tc.seed(h)
			h.consumedUnit(control, controlSuccessor)
			h.attempt(control, other+1, domain.ResumeFailedBeforeStart)
			for i := len(h.recovery.Records); i < domain.MaxLaunchRequests; i++ {
				h.resumable(10 + i)
			}
			store, root := h.write()
			h.launch(9000, domain.RunExited, false)
			snapshot := h.execution.Launches[len(h.execution.Launches)-1]
			if err := store.ReserveLaunch(t.Context(), mustDomainSnapshot(t, snapshot, domain.RunReserved)); err != nil {
				t.Fatal(err)
			}
			running := mustDomainSnapshot(t, snapshot, domain.RunLive)
			if err := store.SaveLaunch(t.Context(), running); err != nil {
				t.Fatal(err)
			}
			record, err := domain.NewRecoveryRecord(h.binding(9000))
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SaveRecovery(t.Context(), record.Snapshot()); err != nil {
				t.Fatalf("admission with an eligible unit failed: %v", err)
			}
			doc, _ := readRecoveryFile(t, root)
			runs := recordRuns(doc)
			kept, retiredAttempts := historyIdentity(candidate).Run, uint64(2)
			if tc.name == "an eligible candidate is retired first" {
				kept, retiredAttempts = historyIdentity(control).Run, 1
			}
			got := []any{runs[0], len(runs), doc.RetiredRecords.Retired, doc.RetiredAttempts.Retired}
			if diff := cmp.Diff([]any{kept, domain.MaxLaunchRequests, uint64(1), retiredAttempts}, got); diff != "" {
				t.Fatalf("retirement selected the wrong unit (-want +got):\n%s", diff)
			}
		})
	}
}

// mustDomainSnapshot returns the reserved or live form of a seeded exited launch.
func mustDomainSnapshot(t *testing.T, row launchRecord, state domain.RunState) domain.RunSnapshot {
	t.Helper()
	snapshot, err := row.domainSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := domain.LaunchDescriptorOf(snapshot.Identity, snapshot.Target, snapshot.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if state == domain.RunLive {
		if err = descriptor.Started(snapshot.PID); err != nil {
			t.Fatal(err)
		}
	}
	return descriptor.Snapshot()
}

// TestRecoveryRetentionRejectsVisiblyWhenNothingIsEligible proves both bounds
// refuse the new entry with the limit error and leave the document unchanged
// when no unit is settled or dormant: every record belongs to a live run, or
// the only dormant unit is the admitted attempt's own origin.
func TestRecoveryRetentionRejectsVisiblyWhenNothingIsEligible(t *testing.T) {
	for _, kind := range []string{"records", "attempts"} {
		t.Run(kind, func(t *testing.T) {
			h := newRecoveryHistory(t)
			if kind == "records" {
				for i := range domain.MaxLaunchRequests {
					h.launch(i, domain.RunLive, false)
					h.record(i, false)
				}
				h.launch(9000, domain.RunExited, false)
			} else {
				h.resumable(0)
				for i := range domain.MaxLaunchRequests {
					h.attempt(0, 2000+i, domain.ResumeFailedBeforeStart)
				}
			}
			store, root := h.write()
			_, before := readRecoveryFile(t, root)
			var err error
			if kind == "records" {
				var record *domain.RecoveryRecord
				record, err = domain.NewRecoveryRecord(h.binding(9000))
				if err != nil {
					t.Fatal(err)
				}
				err = store.SaveRecovery(t.Context(), record.Snapshot())
			} else {
				origin, ferr := domain.RecoveryRecordFrom(mustRecord(t, h.recovery.Records[0]))
				if ferr != nil {
					t.Fatal(ferr)
				}
				attempt, ferr := domain.NewResumeAttempt("overflow", origin, historyIdentity(9500))
				if ferr != nil {
					t.Fatal(ferr)
				}
				_, _, err = store.ReserveResume(t.Context(), attempt.Snapshot())
			}
			if !errors.Is(err, domain.ErrLimit) {
				t.Fatalf("overflow without a settled unit: %v", err)
			}
			_, after := readRecoveryFile(t, root)
			if !bytes.Equal(before, after) {
				t.Fatal("rejected admission changed recovery.json")
			}
		})
	}
}

func mustRecord(t *testing.T, row recoveryRecord) domain.RecoveryRecordState {
	t.Helper()
	record, err := row.domainRecord()
	if err != nil {
		t.Fatal(err)
	}
	return record.Snapshot()
}

// TestRecoveryRetentionAdmitsAttemptsByRetiringASettledUnit covers the attempt
// bound: a full attempt list admits a new attempt by retiring the oldest settled
// unit, never the proposal's own origin.
func TestRecoveryRetentionAdmitsAttemptsByRetiringASettledUnit(t *testing.T) {
	h := newRecoveryHistory(t)
	h.consumedUnit(0, 1)
	h.resumable(2)
	for i := len(h.recovery.Attempts); i < domain.MaxLaunchRequests; i++ {
		h.attempt(2, 3000+i, domain.ResumeFailedBeforeStart)
	}
	store, root := h.write()
	origin, err := domain.RecoveryRecordFrom(mustRecord(t, h.recovery.Records[1]))
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := domain.NewResumeAttempt("admitted", origin, historyIdentity(9500))
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh, err := store.ReserveResume(t.Context(), attempt.Snapshot()); err != nil || !fresh {
		t.Fatalf("attempt admission: %v %v", fresh, err)
	}
	doc, _ := readRecoveryFile(t, root)
	got := []any{recordRuns(doc), len(doc.Attempts), doc.Version, doc.RetiredRecords.Retired, doc.RetiredAttempts.Retired}
	want := []any{[]string{historyIdentity(2).Run}, domain.MaxLaunchRequests, retentionVersion, uint64(1), uint64(1)}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("attempt retention mismatch (-want +got):\n%s", diff)
	}
}

// TestRecoveryRetentionSummaryIsBoundToItsVersion mirrors the #2509 envelope
// rules: version 2 always carries the record summary (the attempt and dormant
// summaries only once something of that kind was retired), version 1 carries
// none, and a version-1-only reader refuses retained history as unsupported.
func TestRecoveryRetentionSummaryIsBoundToItsVersion(t *testing.T) {
	h := newRecoveryHistory(t)
	h.consumedUnit(0, 1)
	h.resumable(2)
	retired := uint64(1)
	execution := h.execution
	revision := uint64(len(h.recovery.Records)+len(h.recovery.Attempts)) + 3
	h.recovery.Revision = &revision
	valid := h.recovery
	valid.Version = retentionVersion
	valid.RetiredRecords = &retentionRecord{Retired: retired, Revision: revision}
	valid.RetiredAttempts = &retentionRecord{Retired: retired, Revision: revision}
	valid.RetiredDormant = &retentionRecord{Retired: retired, Revision: revision}
	executionRevision := uint64(len(execution.Profiles) + len(execution.Launches) + 1)
	execution.Revision = &executionRevision
	data, err := encodeRecovery(valid, execution)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := decodeRecovery(data, execution)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(valid, loaded); diff != "" {
		t.Fatalf("version-2 round trip (-want +got):\n%s", diff)
	}
	recordsOnly := valid
	recordsOnly.RetiredAttempts, recordsOnly.RetiredDormant = nil, nil
	body, err := json.Marshal(recordsOnly)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decodeRecovery(body, execution); err != nil {
		t.Fatalf("version 2 with only a record summary rejected: %v", err)
	}
	legacy := strictDocument{maxArray: defaultUniqueArrayBound, invalid: domain.ErrInvalid, unsupported: domain.ErrUnsupported, version: documentVersion, accepts: acceptVersions(retentionFreeVersion)}
	var old recoveryEnvelope
	if err = legacy.decode(data, &old); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("version-1 reader accepted retained history: %v", err)
	}
	for name, mutate := range map[string]func(*recoveryEnvelope){
		"version 2 without summaries":        func(d *recoveryEnvelope) { d.RetiredRecords, d.RetiredAttempts, d.RetiredDormant = nil, nil, nil },
		"version 2 without a record summary": func(d *recoveryEnvelope) { d.RetiredRecords = nil },
		"dormant exceeding retired records": func(d *recoveryEnvelope) {
			d.RetiredDormant = &retentionRecord{Retired: retired + 1, Revision: revision}
		},
		"dormant revision beyond document":     func(d *recoveryEnvelope) { d.RetiredDormant = &retentionRecord{Retired: 1, Revision: revision + 1} },
		"zero dormant count with a summary":    func(d *recoveryEnvelope) { d.RetiredDormant = &retentionRecord{Retired: 0, Revision: 1} },
		"version 1 with summaries":             func(d *recoveryEnvelope) { d.Version = retentionFreeVersion },
		"summary exceeding consumed revisions": func(d *recoveryEnvelope) { d.RetiredRecords = &retentionRecord{Retired: revision, Revision: revision} },
		"attempt summary exceeding consumed revisions": func(d *recoveryEnvelope) {
			d.RetiredAttempts = &retentionRecord{Retired: revision, Revision: revision}
		},
		"summary revision beyond document":  func(d *recoveryEnvelope) { d.RetiredAttempts = &retentionRecord{Retired: 1, Revision: revision + 1} },
		"zero retired count with a summary": func(d *recoveryEnvelope) { d.RetiredRecords = &retentionRecord{Retired: 0, Revision: 1} },
	} {
		t.Run(name, func(t *testing.T) {
			doc := valid
			mutate(&doc)
			body, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decodeRecovery(body, execution); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("inconsistent retention metadata accepted: %v", err)
			}
		})
	}
}

// TestRecoveryRetentionSurvivesOfflineForget keeps the cumulative summary and
// version when an offline forget clears the remaining records.
func TestRecoveryRetentionSurvivesOfflineForget(t *testing.T) {
	ctx := context.Background()
	h := newRecoveryHistory(t)
	h.consumedUnit(0, 1)
	for i := 2; i <= domain.MaxLaunchRequests; i++ {
		h.resumable(i)
	}
	store, root := h.write()
	// The first admission retires the settled unit, the second a dormant one.
	for _, run := range []int{9000, 9001} {
		h.launch(run, domain.RunExited, false)
		if err := store.ReserveLaunch(ctx, mustDomainSnapshot(t, h.execution.Launches[len(h.execution.Launches)-1], domain.RunReserved)); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveLaunch(ctx, mustDomainSnapshot(t, h.execution.Launches[len(h.execution.Launches)-1], domain.RunLive)); err != nil {
			t.Fatal(err)
		}
		record, err := domain.NewRecoveryRecord(h.binding(run))
		if err != nil {
			t.Fatal(err)
		}
		if err = store.SaveRecovery(ctx, record.Snapshot()); err != nil {
			t.Fatal(err)
		}
	}
	audit, err := OpenMetadataStore(root, MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	export, err := audit.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := domain.MetadataForgetConfirmationOf(export.Digest, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = audit.Forget(ctx, confirmation); err != nil {
		t.Fatalf("forget: %v", err)
	}
	doc, _ := readRecoveryFile(t, root)
	if doc.RetiredDormant == nil {
		t.Fatal("forget dropped the dormant retention summary")
	}
	got := []any{doc.Version, len(doc.Records), doc.RetiredRecords.Retired, doc.RetiredAttempts.Retired, doc.RetiredDormant.Retired}
	if diff := cmp.Diff([]any{retentionVersion, 0, uint64(2), uint64(1), uint64(1)}, got); diff != "" {
		t.Fatalf("forget dropped the retention summary (-want +got):\n%s", diff)
	}
}

// TestRecoveryUnitClassGuardsUnreachableStates pins the defensive rules that
// the codec already makes unreachable through the store: an unexited record
// never counts as consumed, and the unit of an explicitly kept origin (the
// proposal being admitted) is never selected, settled or dormant.
func TestRecoveryUnitClassGuardsUnreachableStates(t *testing.T) {
	h := newRecoveryHistory(t)
	h.consumedUnit(0, 1)
	runs := map[string]domain.RunSnapshot{}
	for _, row := range h.execution.Launches {
		snapshot, err := row.domainSnapshot()
		if err != nil {
			t.Fatal(err)
		}
		runs[row.Identity.Run] = snapshot
	}
	attempt, err := h.recovery.Attempts[0].domainAttempt()
	if err != nil {
		t.Fatal(err)
	}
	exited := mustRecord(t, h.recovery.Records[0])
	unexited := exited
	unexited.ExitObserved, unexited.ExitCode = false, 0
	got := []recoveryUnitClass{
		classifyRecoveryUnit(exited, []domain.ResumeAttemptState{attempt.Snapshot()}, runs),
		classifyRecoveryUnit(unexited, []domain.ResumeAttemptState{attempt.Snapshot()}, runs),
		classifyRecoveryUnit(exited, nil, runs),
		classifyRecoveryUnit(unexited, nil, runs),
	}
	if diff := cmp.Diff([]recoveryUnitClass{recoveryUnitSettled, recoveryUnitKept, recoveryUnitDormant, recoveryUnitKept}, got); diff != "" {
		t.Fatalf("unit classification (-want +got):\n%s", diff)
	}
	revision := uint64(10)
	h.recovery.Revision = &revision
	for _, attempts := range [][]resumeAttemptRecord{h.recovery.Attempts, {}} {
		doc := h.recovery
		doc.Attempts = attempts
		if err := retireRecoveryUnit(&doc, h.execution, historyIdentity(0).Run, false); !errors.Is(err, domain.ErrLimit) {
			t.Fatalf("kept origin was retired: %v", err)
		}
		if err := retireRecoveryUnit(&doc, h.execution, "", false); err != nil || len(doc.Records) != 0 {
			t.Fatalf("eligible unit not retired: %v %d", err, len(doc.Records))
		}
	}
}

//go:build darwin || linux

package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// TestRecoveryRetentionKeepsSequentialNeverResumedRunsRecorded drives the real
// launch path past the 1,024-record bound with runs that are never resumed:
// every new run still gets its recovery record because the oldest dormant unit
// is retired in the same write. The oldest run becomes non-resumable while the
// newest stays resumable.
func TestRecoveryRetentionKeepsSequentialNeverResumedRunsRecorded(t *testing.T) {
	ctx := context.Background()
	h := newRecoveryHistory(t)
	for i := range domain.MaxLaunchRequests {
		h.resumable(i)
	}
	store, root := h.write()
	const extra = 3
	last := domain.MaxLaunchRequests - 1 + extra
	for n := domain.MaxLaunchRequests; n <= last; n++ {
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
		record, err := domain.NewRecoveryRecord(h.binding(n))
		if err != nil {
			t.Fatal(err)
		}
		if err = store.SaveRecovery(ctx, record.Snapshot()); err != nil {
			t.Fatalf("run %d lost its recovery record: %v", n, err)
		}
		if err = descriptor.Exit(0); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
			t.Fatal(err)
		}
		if err = record.ObserveOwnedExit(historyIdentity(n), 0); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveRecovery(ctx, record.Snapshot()); err != nil {
			t.Fatal(err)
		}
	}
	doc, _ := readRecoveryFile(t, root)
	runs := recordRuns(doc)
	got := map[string]any{
		"version": doc.Version, "records": len(doc.Records), "attempts_summary": doc.RetiredAttempts == nil,
		"retired_records": doc.RetiredRecords.Retired, "retired_dormant": doc.RetiredDormant.Retired,
		"first": runs[0], "last": runs[len(runs)-1],
	}
	want := map[string]any{
		"version": retentionVersion, "records": domain.MaxLaunchRequests, "attempts_summary": true,
		"retired_records": uint64(extra), "retired_dormant": uint64(extra),
		"first": historyIdentity(extra).Run, "last": historyIdentity(last).Run,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("dormant retention mismatch (-want +got):\n%s", diff)
	}
	records, err := store.ListRecovery(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newest, err := domain.RecoveryRecordFrom(records[len(records)-1])
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := domain.NewResumeAttempt("resume-newest", newest, historyIdentity(last+1))
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh, err := store.ReserveResume(ctx, attempt.Snapshot()); err != nil || !fresh {
		t.Fatalf("newest run is no longer resumable: %v %v", fresh, err)
	}
	if slices.ContainsFunc(records, func(r domain.RecoveryRecordState) bool { return r.Binding.Snapshot().Identity == historyIdentity(0) }) {
		t.Fatal("oldest never resumed run is still listed as resumable")
	}
	audit, err := OpenMetadataStore(root, MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	export, err := audit.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]uint64{extra, 0, extra}, []uint64{export.RetiredRecoveryRecords, export.RetiredResumeAttempts, export.RetiredDormantRecoveryRecords}); diff != "" {
		t.Fatalf("export retired counts (-want +got):\n%s", diff)
	}
}

// TestRecoveryRetentionNeverRetiresActiveUnitsAsDormant seeds a full record
// list with no settled unit: the oldest unit is a dormant candidate made
// ineligible by exactly one fact, the next is a dormant control, and the rest
// belong to live runs. The control must be retired instead of the candidate.
func TestRecoveryRetentionNeverRetiresActiveUnitsAsDormant(t *testing.T) {
	const candidate, control, successor, other = 0, 1, 5000, 5002
	for _, tc := range []struct {
		name           string
		seed           func(h *recoveryHistory)
		retired        int
		retiredAttempt bool
	}{
		{name: "an eligible never resumed candidate is retired first", seed: func(h *recoveryHistory) { h.resumable(candidate) }, retired: candidate},
		{name: "an eligible candidate with only failed-before-start attempts is retired first", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.attempt(candidate, successor, domain.ResumeFailedBeforeStart)
		}, retired: candidate, retiredAttempt: true},
		{name: "a record named as successor only by a confirmed attempt is retired", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(other, domain.RunExited, true)
			h.record(other, true)
			h.attempt(other, candidate, domain.ResumeConfirmed)
		}, retired: candidate},
		{name: "an unexited record is kept", seed: func(h *recoveryHistory) {
			h.launch(candidate, domain.RunLive, false)
			h.record(candidate, false)
		}, retired: control},
		{name: "a publication-uncertain origin launch is kept", seed: func(h *recoveryHistory) {
			h.launch(candidate, domain.RunExited, true)
			h.record(candidate, true)
		}, retired: control},
		{name: "a reserved attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.attempt(candidate, successor, domain.ResumeReserved)
		}, retired: control},
		{name: "a started attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunExited, false)
			h.attempt(candidate, successor, domain.ResumeStarted)
		}, retired: control},
		{name: "an unknown attempt is never forgotten", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.launch(successor, domain.RunExited, false)
			h.attempt(candidate, successor, domain.ResumeUnknown)
		}, retired: control},
		{name: "a record read as the successor receipt of an unknown attempt is kept", seed: func(h *recoveryHistory) {
			h.resumable(candidate)
			h.resumable(other)
			h.attempt(other, candidate, domain.ResumeUnknown)
		}, retired: control},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRecoveryHistory(t)
			tc.seed(h)
			h.resumable(control)
			for i := len(h.recovery.Records); i < domain.MaxLaunchRequests; i++ {
				h.launch(10+i, domain.RunLive, false)
				h.record(10+i, false)
			}
			store, root := h.write()
			h.launch(9000, domain.RunExited, false)
			snapshot := h.execution.Launches[len(h.execution.Launches)-1]
			if err := store.ReserveLaunch(t.Context(), mustDomainSnapshot(t, snapshot, domain.RunReserved)); err != nil {
				t.Fatal(err)
			}
			if err := store.SaveLaunch(t.Context(), mustDomainSnapshot(t, snapshot, domain.RunLive)); err != nil {
				t.Fatal(err)
			}
			record, err := domain.NewRecoveryRecord(h.binding(9000))
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SaveRecovery(t.Context(), record.Snapshot()); err != nil {
				t.Fatalf("admission with a dormant unit failed: %v", err)
			}
			doc, _ := readRecoveryFile(t, root)
			runs := recordRuns(doc)
			got := []any{slices.Contains(runs, historyIdentity(tc.retired).Run), len(runs), doc.RetiredRecords.Retired, doc.RetiredDormant.Retired, doc.RetiredAttempts != nil}
			if diff := cmp.Diff([]any{false, domain.MaxLaunchRequests, uint64(1), uint64(1), tc.retiredAttempt}, got); diff != "" {
				t.Fatalf("dormant retirement selected the wrong unit (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRecoveryRetentionNeverRetiresTheResumedOrigin fills the attempt bound
// with failed attempts of two dormant units. Admitting a resume of either one
// retires the other, never the origin being resumed.
func TestRecoveryRetentionNeverRetiresTheResumedOrigin(t *testing.T) {
	for _, origin := range []int{0, 1} {
		t.Run(fmt.Sprintf("origin %d", origin), func(t *testing.T) {
			h := newRecoveryHistory(t)
			h.resumable(0)
			h.resumable(1)
			for i := range domain.MaxLaunchRequests {
				h.attempt(i%2, 2000+i, domain.ResumeFailedBeforeStart)
			}
			store, root := h.write()
			attempt, err := domain.NewResumeAttempt("resume-origin", mustRecordFrom(t, h, origin), historyIdentity(9000))
			if err != nil {
				t.Fatal(err)
			}
			if _, fresh, err := store.ReserveResume(t.Context(), attempt.Snapshot()); err != nil || !fresh {
				t.Fatalf("resume of a dormant origin rejected: %v %v", fresh, err)
			}
			doc, _ := readRecoveryFile(t, root)
			got := []any{recordRuns(doc), len(doc.Attempts), doc.RetiredDormant.Retired, doc.RetiredAttempts.Retired}
			want := []any{[]string{historyIdentity(origin).Run}, domain.MaxLaunchRequests/2 + 1, uint64(1), uint64(domain.MaxLaunchRequests / 2)}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("resumed origin retention (-want +got):\n%s", diff)
			}
		})
	}
}

func mustRecordFrom(t *testing.T, h *recoveryHistory, i int) *domain.RecoveryRecord {
	t.Helper()
	record, err := domain.RecoveryRecordFrom(mustRecord(t, h.recovery.Records[i]))
	if err != nil {
		t.Fatal(err)
	}
	return record
}

// TestRecoveryRetentionRetiredDormantRunCannotResume proves a resume naming a
// retired dormant origin is refused before anything is reserved.
func TestRecoveryRetentionRetiredDormantRunCannotResume(t *testing.T) {
	h := newRecoveryHistory(t)
	h.resumable(0)
	retired := mustRecordFrom(t, h, 0)
	h.recovery.Records = h.recovery.Records[:0]
	h.resumable(1)
	store, root := h.write()
	_, before := readRecoveryFile(t, root)
	attempt, err := domain.NewResumeAttempt("resume-retired", retired, historyIdentity(9000))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.ReserveResume(t.Context(), attempt.Snapshot()); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("resume of a retired run was not refused: %v", err)
	}
	if _, after := readRecoveryFile(t, root); string(before) != string(after) {
		t.Fatal("refused resume changed the recovery document")
	}
}

// TestRecoveryRetentionAttemptBoundSkipsUnitsWithoutAttempts reproduces the
// lock-out where the attempt bound retired the oldest dormant unit although it
// held no attempt: nothing was freed, the write was refused and the same unit
// was chosen forever. Only a unit holding attempts may be retired for it.
func TestRecoveryRetentionAttemptBoundSkipsUnitsWithoutAttempts(t *testing.T) {
	h := newRecoveryHistory(t)
	h.resumable(0)
	h.resumable(1)
	for i := range domain.MaxLaunchRequests {
		h.attempt(1, 2000+i, domain.ResumeFailedBeforeStart)
	}
	h.resumable(2)
	store, root := h.write()
	attempt, err := domain.NewResumeAttempt("resume-newest", mustRecordFrom(t, h, 2), historyIdentity(9000))
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh, err := store.ReserveResume(t.Context(), attempt.Snapshot()); err != nil || !fresh {
		t.Fatalf("attempt bound locked out: %v %v", fresh, err)
	}
	doc, _ := readRecoveryFile(t, root)
	got := []any{recordRuns(doc), len(doc.Attempts), doc.RetiredRecords.Retired, doc.RetiredAttempts.Retired, doc.RetiredDormant.Retired}
	want := []any{[]string{historyIdentity(0).Run, historyIdentity(2).Run}, 1, uint64(1), uint64(domain.MaxLaunchRequests), uint64(1)}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("attempt-bound retention (-want +got):\n%s", diff)
	}
}

// TestRecoveryRetentionRecordBoundIsExact admits records into a document one
// below and then at the bound: below it nothing is retired, at it exactly one
// unit is.
func TestRecoveryRetentionRecordBoundIsExact(t *testing.T) {
	ctx := context.Background()
	h := newRecoveryHistory(t)
	for i := range domain.MaxLaunchRequests - 1 {
		h.resumable(i)
	}
	store, root := h.write()
	var got []any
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
		doc, _ := readRecoveryFile(t, root)
		retired := uint64(0)
		if doc.RetiredRecords != nil {
			retired = doc.RetiredRecords.Retired
		}
		got = append(got, len(doc.Records), retired)
	}
	if diff := cmp.Diff([]any{domain.MaxLaunchRequests, uint64(0), domain.MaxLaunchRequests, uint64(1)}, got); diff != "" {
		t.Fatalf("record bound boundary (-want +got):\n%s", diff)
	}
}

// TestRecoveryRetentionAttemptBoundPrefersSettledUnits pins the class order on
// the attempt-bound path: an older dormant unit that holds attempts is retired
// only when no settled unit exists, so ReserveResume never makes a resumable
// run non-resumable while history compaction alone would free a slot.
func TestRecoveryRetentionAttemptBoundPrefersSettledUnits(t *testing.T) {
	const dormant, settled, origin = 0, 1, 2
	for _, tc := range []struct {
		name        string
		withSettled bool
		wantRuns    []string
		wantDormant uint64
	}{
		{name: "a settled unit is retired before an older dormant unit holding attempts", withSettled: true, wantRuns: []string{historyIdentity(dormant).Run, historyIdentity(origin).Run}},
		{name: "the dormant unit is retired only without a settled unit", wantRuns: []string{historyIdentity(origin).Run}, wantDormant: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRecoveryHistory(t)
			h.resumable(dormant)
			h.attempt(dormant, 4000, domain.ResumeFailedBeforeStart)
			if tc.withSettled {
				h.consumedUnit(settled, 5000)
			}
			h.resumable(origin)
			for i := len(h.recovery.Attempts); i < domain.MaxLaunchRequests; i++ {
				h.attempt(origin, 6000+i, domain.ResumeFailedBeforeStart)
			}
			store, root := h.write()
			attempt, err := domain.NewResumeAttempt("admitted", mustRecordFrom(t, h, len(h.recovery.Records)-1), historyIdentity(9000))
			if err != nil {
				t.Fatal(err)
			}
			if _, fresh, err := store.ReserveResume(t.Context(), attempt.Snapshot()); err != nil || !fresh {
				t.Fatalf("attempt admission: %v %v", fresh, err)
			}
			doc, _ := readRecoveryFile(t, root)
			retiredDormant := uint64(0)
			if doc.RetiredDormant != nil {
				retiredDormant = doc.RetiredDormant.Retired
			}
			got := []any{recordRuns(doc), len(doc.Attempts), doc.RetiredRecords.Retired, doc.RetiredAttempts.Retired, retiredDormant}
			want := []any{tc.wantRuns, domain.MaxLaunchRequests, uint64(1), uint64(1), tc.wantDormant}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("attempt-bound class order (-want +got):\n%s", diff)
			}
		})
	}
}

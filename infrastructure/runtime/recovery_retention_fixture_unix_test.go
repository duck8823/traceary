//go:build darwin || linux

package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// recoveryHistory builds canonical execution and recovery documents for one
// synthetic conversation, so retention tests can seed a full journal and then
// drive the real store operations against it.
type recoveryHistory struct {
	t         *testing.T
	base      domain.RecoveryBindingState
	execution executionEnvelope
	recovery  recoveryEnvelope
	requests  int
}

func newRecoveryHistory(t *testing.T) *recoveryHistory {
	t.Helper()
	doc, execution := recoveryCodecFixture(t)
	record, err := doc.Records[0].domainRecord()
	if err != nil {
		t.Fatal(err)
	}
	zero := uint64(0)
	return &recoveryHistory{
		t:         t,
		base:      record.Snapshot().Binding.Snapshot(),
		execution: executionEnvelope{Version: 1, Revision: &zero, Profiles: execution.Profiles, Launches: []launchRecord{}},
		recovery:  recoveryEnvelope{Version: 1, Revision: new(uint64), Records: []recoveryRecord{}, Attempts: []resumeAttemptRecord{}},
	}
}

func historyIdentity(i int) domain.LaunchIdentity {
	return domain.LaunchIdentity{Run: fmt.Sprintf("%032x", i+1), Generation: fmt.Sprintf("%032x", i+1+1<<40), Epoch: fmt.Sprintf("%032x", 7)}
}

func (h *recoveryHistory) binding(i int) domain.RecoveryBinding {
	h.t.Helper()
	state := h.base
	state.Identity, state.PID = historyIdentity(i), 1000+i
	binding, err := domain.RecoveryBindingOf(state)
	if err != nil {
		h.t.Fatal(err)
	}
	return binding
}

// launch records run i in the given state; exited runs exit with code 0.
func (h *recoveryHistory) launch(i int, state domain.RunState, uncertain bool) domain.RunSnapshot {
	h.t.Helper()
	b := h.base
	descriptor, err := domain.LaunchDescriptorOf(historyIdentity(i), b.Target, b.Profile)
	if err != nil {
		h.t.Fatal(err)
	}
	if state != domain.RunReserved {
		if err = descriptor.Started(1000 + i); err != nil {
			h.t.Fatal(err)
		}
	}
	if state == domain.RunExited {
		if err = descriptor.Exit(0); err != nil {
			h.t.Fatal(err)
		}
	}
	if uncertain {
		_ = descriptor.MarkUncertain()
	}
	h.execution.Launches = append(h.execution.Launches, recordLaunch(descriptor.Snapshot()))
	return descriptor.Snapshot()
}

// record stores the recovery record of run i, with an observed exit code 0.
func (h *recoveryHistory) record(i int, exited bool) {
	h.t.Helper()
	record, err := domain.NewRecoveryRecord(h.binding(i))
	if err != nil {
		h.t.Fatal(err)
	}
	if exited {
		if err = record.ObserveOwnedExit(historyIdentity(i), 0); err != nil {
			h.t.Fatal(err)
		}
	}
	h.recovery.Records = append(h.recovery.Records, recordRecovery(record.Snapshot()))
}

// attempt stores a resume attempt from run origin to run next in phase.
func (h *recoveryHistory) attempt(origin, next int, phase domain.ResumePhase) {
	h.t.Helper()
	h.requests++
	state := domain.ResumeAttemptState{RequestID: fmt.Sprintf("request-%d", h.requests), Binding: h.binding(origin), Next: historyIdentity(next), Phase: phase}
	if phase == domain.ResumeConfirmed {
		state.Confirmed = h.binding(next)
	}
	if _, err := domain.ResumeAttemptFrom(state); err != nil {
		h.t.Fatal(err)
	}
	h.recovery.Attempts = append(h.recovery.Attempts, recordResume(state))
}

// consumedUnit adds run origin with its record, consumed by a confirmed resume
// whose successor run next exited.
func (h *recoveryHistory) consumedUnit(origin, next int) {
	h.launch(origin, domain.RunExited, false)
	h.launch(next, domain.RunExited, false)
	h.record(origin, true)
	h.attempt(origin, next, domain.ResumeConfirmed)
}

// resumable adds an exited run whose record was never resumed.
func (h *recoveryHistory) resumable(i int) {
	h.launch(i, domain.RunExited, false)
	h.record(i, true)
}

// write persists both documents to a fresh metadata root and opens a store.
func (h *recoveryHistory) write() (*ExecutionStore, string) {
	h.t.Helper()
	_, root := recoveryMetadataFixture(h.t)
	executionRevision := uint64(len(h.execution.Profiles) + len(h.execution.Launches) + 1)
	h.execution.Revision = &executionRevision
	recoveryRevision := uint64(len(h.recovery.Records) + len(h.recovery.Attempts) + 1)
	h.recovery.Revision = &recoveryRevision
	for name, value := range map[string]any{"execution.json": h.execution, "recovery.json": h.recovery} {
		data, err := json.Marshal(value)
		if err != nil {
			h.t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			h.t.Fatal(err)
		}
	}
	store, err := OpenExecutionStore(root, MaxRegistryBytes)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err = store.ListRecovery(h.t.Context()); err != nil {
		h.t.Fatalf("seeded recovery history is invalid: %v", err)
	}
	return store, root
}

func readRecoveryFile(t *testing.T, root string) (recoveryEnvelope, []byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "recovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc recoveryEnvelope
	if err = json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc, data
}

func recordRuns(doc recoveryEnvelope) []string {
	runs := make([]string, 0, len(doc.Records))
	for _, r := range doc.Records {
		runs = append(runs, r.Binding.Identity.Run)
	}
	return runs
}

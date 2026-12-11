//go:build darwin || linux

package runtime

import (
	"encoding/json"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// Envelope versions. Version 2 is written only once a retention transition has
// compacted settled records; it carries the mandatory retention summary. An older
// reader therefore refuses compacted metadata as unsupported instead of silently
// treating a partial history as complete.
const (
	retentionFreeVersion = 1
	retentionVersion     = 2
)

// retentionRecord is the durable, auditable summary of an explicit retention
// transition. It counts settled records removed from a document and pins the
// document revision that committed the latest removal. It never contains
// removed content, so compaction cannot leak terminal bytes or prompts.
type retentionRecord struct {
	Retired  uint64 `json:"retired"`
	Revision uint64 `json:"revision"`
}

// retentionEnvelopeVersion is the only version a document with this summary may carry.
func retentionEnvelopeVersion(r *retentionRecord) int {
	if r == nil {
		return retentionFreeVersion
	}
	return retentionVersion
}

// validRetention binds the summary to its envelope version and revision.
func validRetention(version int, r *retentionRecord, revision uint64) bool {
	if version != retentionEnvelopeVersion(r) {
		return false
	}
	return r == nil || r.Retired > 0 && r.Revision > 0 && r.Revision <= revision
}

// recordRetirement accounts for removed settled records in the SAME atomic write
// that removes them; nextRevision is the revision that write will commit.
func recordRetirement(r **retentionRecord, count int, nextRevision uint64) {
	if count <= 0 {
		return
	}
	if *r == nil {
		*r = &retentionRecord{}
	}
	(*r).Retired += uint64(count)
	(*r).Revision = nextRevision
}

// launchReferences returns every run still referenced by another durable
// document. A referenced record is never compacted, even when settled: recovery
// records and resume attempts keep their runs until their own unit is retired
// (see retireRecoveryUnit), control receipt groups keep
// their exact binding, and interruptions describe a previous epoch.
func (s *ExecutionStore) launchReferences(fd int, execution executionEnvelope) (map[string]bool, error) {
	recovery, _, err := s.readRecovery(fd, execution)
	if err != nil {
		return nil, err
	}
	controls, _, _, err := s.readControls(fd)
	if err != nil {
		return nil, err
	}
	lifecycle, _, err := s.readLifecycle(fd)
	if err != nil {
		return nil, err
	}
	return referencedLaunches(recovery, controls, lifecycle)
}

// referencedLaunches collects the run of every recovery record, both the bound
// and the next run of every resume attempt, every control receipt group and
// every interruption from already validated documents.
func referencedLaunches(recovery recoveryEnvelope, controls controlEnvelope, lifecycle lifecycleEnvelope) (map[string]bool, error) {
	references := map[string]bool{}
	for _, row := range recovery.Records {
		references[row.Binding.Identity.Run] = true
	}
	for _, row := range recovery.Attempts {
		attempt, err := row.domainAttempt()
		if err != nil {
			return nil, err
		}
		state := attempt.Snapshot()
		references[state.Binding.Snapshot().Identity.Run] = true
		references[state.Next.Run] = true
	}
	for _, group := range controls.Runs {
		references[group.Selection.Run] = true
	}
	for _, record := range lifecycle.Interrupted {
		references[record.Selection.Run] = true
	}
	return references, nil
}

// admitLaunch enforces the unsettled bound and, only when the retained history
// is full, retires the oldest settled unreferenced records as one recorded
// transition. Unsettled or referenced records are never selected; if nothing is
// eligible the launch is rejected instead of evicting evidence.
func (s *ExecutionStore) admitLaunch(fd int, doc *executionEnvelope, candidate launchRecord) error {
	unsettled := 0
	settled := make([]bool, len(doc.Launches))
	for i, r := range doc.Launches {
		snapshot, err := r.domainSnapshot()
		if err != nil {
			return err
		}
		settled[i] = snapshot.Settled()
		if !settled[i] {
			unsettled++
		}
	}
	if unsettled >= domain.MaxLaunchRequests {
		return domain.ErrLimit
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return domain.ErrInvalid
	}
	single, err := json.Marshal(candidate)
	if err != nil {
		return domain.ErrInvalid
	}
	// Retirement adds a bounded summary; reserve its encoded size up front.
	size := int64(len(encoded)+len(single)) + 128
	if len(doc.Launches) < domain.MaxRetainedLaunchRecords && size <= maxExecutionBytes {
		return nil
	}
	references, err := s.launchReferences(fd, *doc)
	if err != nil {
		return err
	}
	kept := make([]launchRecord, 0, len(doc.Launches))
	retired := 0
	for i, r := range doc.Launches {
		full := len(doc.Launches)-retired >= domain.MaxRetainedLaunchRecords || size > maxExecutionBytes
		if full && settled[i] && !references[r.Identity.Run] {
			row, err := json.Marshal(r)
			if err != nil {
				return domain.ErrInvalid
			}
			size -= int64(len(row) + 1)
			retired++
			continue
		}
		kept = append(kept, r)
	}
	if len(kept) >= domain.MaxRetainedLaunchRecords || size > maxExecutionBytes {
		return domain.ErrLimit
	}
	doc.Launches = kept
	recordRetirement(&doc.Retired, retired, *doc.Revision+1)
	doc.Version = retentionEnvelopeVersion(doc.Retired)
	return nil
}

// retireControlGroup compacts the oldest control group whose run is settled and
// whose receipts are all terminal. Pending/unknown receipts are never forgotten;
// without an eligible group the new control is rejected instead.
func (s *ExecutionStore) retireControlGroup(fd int, doc *controlEnvelope) error {
	execution, _, err := s.read(fd)
	if err != nil {
		return err
	}
	settled := make(map[string]bool, len(execution.Launches))
	for _, r := range execution.Launches {
		snapshot, err := r.domainSnapshot()
		if err != nil {
			return err
		}
		settled[snapshot.Identity.Run] = snapshot.Settled()
	}
	for i, group := range doc.Runs {
		if !settled[group.Selection.Run] || !controlGroupTerminal(group) {
			continue
		}
		doc.Runs = append(doc.Runs[:i:i], doc.Runs[i+1:]...)
		recordRetirement(&doc.Retired, 1, *doc.Revision+1)
		doc.Version = retentionEnvelopeVersion(doc.Retired)
		return nil
	}
	return domain.ErrLimit
}

func controlGroupTerminal(group controlRunRecord) bool {
	for _, r := range group.Receipts {
		switch domain.ControlOutcome(r.Outcome) {
		case domain.ControlDelivered, domain.ControlRejected:
		default:
			return false
		}
	}
	return true
}

// retireShutdown compacts the oldest terminal shutdown record of a PREVIOUS
// epoch. Current-epoch, pending and unknown outcomes are never compacted.
func retireShutdown(doc *lifecycleEnvelope) error {
	for i, record := range doc.Shutdowns {
		if record.Binding.Epoch == doc.Epoch {
			continue
		}
		switch domain.ShutdownOutcome(record.Outcome) {
		case domain.ShutdownDraining, domain.ShutdownRejected:
		default:
			continue
		}
		doc.Shutdowns = append(doc.Shutdowns[:i:i], doc.Shutdowns[i+1:]...)
		recordRetirement(&doc.Retired, 1, *doc.Revision+1)
		doc.Version = retentionEnvelopeVersion(doc.Retired)
		return nil
	}
	return domain.ErrLimit
}

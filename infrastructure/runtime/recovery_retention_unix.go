//go:build darwin || linux

package runtime

import (
	domain "github.com/duck8823/traceary/domain/runtime"
)

// retireRecoveryUnit compacts the oldest settled recovery unit: one recovery
// record together with every resume attempt whose origin is that record. Units
// are retired whole, because an attempt alone keeps its origin from being
// resumed again and keeps its request ID from being replayed, and a record alone
// would leave its attempts dangling. keep names an origin run that must stay,
// for example the origin of the attempt being admitted. Without an eligible
// unit the new record or attempt is rejected with the limit error instead.
func retireRecoveryUnit(doc *recoveryEnvelope, execution executionEnvelope, keep string) error {
	runs := make(map[string]domain.RunSnapshot, len(execution.Launches))
	for _, row := range execution.Launches {
		snapshot, err := row.domainSnapshot()
		if err != nil {
			return err
		}
		runs[snapshot.Identity.Run] = snapshot
	}
	attempts := make([]domain.ResumeAttemptState, 0, len(doc.Attempts))
	for _, row := range doc.Attempts {
		attempt, err := row.domainAttempt()
		if err != nil {
			return err
		}
		attempts = append(attempts, attempt.Snapshot())
	}
	for i, row := range doc.Records {
		record, err := row.domainRecord()
		if err != nil {
			return err
		}
		state := record.Snapshot()
		origin := state.Binding.Snapshot().Identity.Run
		if origin == keep || !recoveryUnitSettled(state, attempts, runs) {
			continue
		}
		kept := make([]resumeAttemptRecord, 0, len(doc.Attempts))
		for j, attempt := range attempts {
			if attempt.Binding.Snapshot().Identity.Run != origin {
				kept = append(kept, doc.Attempts[j])
			}
		}
		next := *doc.Revision + 1
		recordRetirement(&doc.RetiredAttempts, len(doc.Attempts)-len(kept), next)
		recordRetirement(&doc.RetiredRecords, 1, next)
		doc.Records = append(doc.Records[:i:i], doc.Records[i+1:]...)
		doc.Attempts = kept
		doc.Version = retentionEnvelopeVersion(doc.RetiredRecords)
		return nil
	}
	return domain.ErrLimit
}

// recoveryUnitSettled reports whether a recovery record and its attempts can no
// longer contribute to any resume, conversation serialization or request
// deduplication. Every rule errs toward keeping the unit:
//   - the record's own owned exit was observed (an unexited record may still be
//     sealed by its live owner) and its launch is settled;
//   - a confirmed attempt consumed the origin, which permanently refuses any
//     further attempt for it, so the record is no longer resumable;
//   - every attempt of the origin is final (confirmed or failed before start);
//     reserved, started and unknown outcomes are never forgotten;
//   - each confirmed successor launch is settled, so the conversation is idle;
//   - no other non-confirmed attempt names the origin as its successor, because
//     the conversation activity of such an attempt reads this record as its
//     successor exit receipt.
func recoveryUnitSettled(record domain.RecoveryRecordState, attempts []domain.ResumeAttemptState, runs map[string]domain.RunSnapshot) bool {
	binding := record.Binding.Snapshot()
	if !record.ExitObserved {
		return false
	}
	if run, found := runs[binding.Identity.Run]; !found || run.Identity != binding.Identity || !run.Settled() {
		return false
	}
	consumed := false
	for _, attempt := range attempts {
		if attempt.Binding.Snapshot().Identity.Run != binding.Identity.Run {
			if attempt.Next.Run == binding.Identity.Run && attempt.Phase != domain.ResumeConfirmed {
				return false
			}
			continue
		}
		switch attempt.Phase {
		case domain.ResumeConfirmed:
			next, found := runs[attempt.Next.Run]
			if !found || next.Identity != attempt.Next || !next.Settled() {
				return false
			}
			consumed = true
		case domain.ResumeFailedBeforeStart:
		default:
			return false
		}
	}
	return consumed
}

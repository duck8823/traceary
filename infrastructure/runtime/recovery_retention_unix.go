//go:build darwin || linux

package runtime

import (
	domain "github.com/duck8823/traceary/domain/runtime"
)

// recoveryUnitClass orders recovery units by what retiring them costs.
type recoveryUnitClass int

const (
	// recoveryUnitKept may still matter to a live, pending or uncertain
	// operation and is never retired.
	recoveryUnitKept recoveryUnitClass = iota
	// recoveryUnitSettled was consumed by a confirmed resume whose successor
	// settled; retiring it loses no resume capability.
	recoveryUnitSettled
	// recoveryUnitDormant was never resumed (at most failed before start). It
	// is still resumable; retiring it makes that run non-resumable, so it is
	// chosen only when no settled unit exists.
	recoveryUnitDormant
)

// retireRecoveryUnit compacts one recovery unit: a recovery record together
// with every resume attempt whose origin is that record. Units are retired
// whole, because an attempt alone keeps its origin from being resumed again and
// keeps its request ID from being replayed, and a record alone would leave its
// attempts dangling. The oldest settled unit goes first; only without one the
// oldest dormant unit goes, so the newest records stay resumable. keep names an
// origin run that must stay, for example the origin of the attempt being
// admitted. freeAttempt is set when the attempt bound triggered retirement:
// only units holding at least one attempt free an attempt slot, so a dormant
// unit without attempts is skipped instead of being retired for nothing (and
// chosen again on every later admission). Any retired unit frees a record
// slot. Without any eligible unit the new entry is rejected instead.
func retireRecoveryUnit(doc *recoveryEnvelope, execution executionEnvelope, keep string, freeAttempt bool) error {
	runs := make(map[string]domain.RunSnapshot, len(execution.Launches))
	for _, row := range execution.Launches {
		snapshot, err := row.domainSnapshot()
		if err != nil {
			return err
		}
		runs[snapshot.Identity.Run] = snapshot
	}
	attempts := make([]domain.ResumeAttemptState, 0, len(doc.Attempts))
	held := make(map[string]int, len(doc.Records))
	for _, row := range doc.Attempts {
		attempt, err := row.domainAttempt()
		if err != nil {
			return err
		}
		attempts = append(attempts, attempt.Snapshot())
		held[attempt.Snapshot().Binding.Snapshot().Identity.Run]++
	}
	dormant := -1
	for i, row := range doc.Records {
		record, err := row.domainRecord()
		if err != nil {
			return err
		}
		state := record.Snapshot()
		run := state.Binding.Snapshot().Identity.Run
		if run == keep || (freeAttempt && held[run] == 0) {
			continue
		}
		switch classifyRecoveryUnit(state, attempts, runs) {
		case recoveryUnitSettled:
			retireRecoveryUnitAt(doc, attempts, i, false)
			return nil
		case recoveryUnitDormant:
			if dormant < 0 {
				dormant = i
			}
		}
	}
	if dormant < 0 {
		return domain.ErrLimit
	}
	retireRecoveryUnitAt(doc, attempts, dormant, true)
	return nil
}

// retireRecoveryUnitAt removes record i and its attempts and accounts for them
// in the SAME write; dormant retirements are also counted separately because
// they made a resumable run non-resumable.
func retireRecoveryUnitAt(doc *recoveryEnvelope, attempts []domain.ResumeAttemptState, i int, dormant bool) {
	origin := doc.Records[i].Binding.Identity.Run
	kept := make([]resumeAttemptRecord, 0, len(doc.Attempts))
	for j, attempt := range attempts {
		if attempt.Binding.Snapshot().Identity.Run != origin {
			kept = append(kept, doc.Attempts[j])
		}
	}
	next := *doc.Revision + 1
	recordRetirement(&doc.RetiredAttempts, len(doc.Attempts)-len(kept), next)
	recordRetirement(&doc.RetiredRecords, 1, next)
	if dormant {
		recordRetirement(&doc.RetiredDormant, 1, next)
	}
	doc.Records = append(doc.Records[:i:i], doc.Records[i+1:]...)
	doc.Attempts = kept
	doc.Version = retentionEnvelopeVersion(doc.RetiredRecords)
}

// classifyRecoveryUnit decides whether a recovery record and its attempts may
// be retired. Every rule errs toward keeping the unit. Both retirable classes
// require that
//   - the record's own owned exit was observed (an unexited record may still be
//     sealed by its live owner) and its launch is settled;
//   - every attempt of the origin is final (confirmed or failed before start);
//     reserved, started and unknown outcomes are never forgotten;
//   - no other non-confirmed attempt names the origin as its successor, because
//     the conversation activity of such an attempt reads this record as its
//     successor exit receipt.
//
// A unit with a confirmed attempt is settled when each confirmed successor
// launch is settled (the conversation is idle); a confirmed attempt
// permanently refuses further attempts for the origin, so nothing resumable is
// lost. A unit without any confirmed attempt is dormant: still resumable.
func classifyRecoveryUnit(record domain.RecoveryRecordState, attempts []domain.ResumeAttemptState, runs map[string]domain.RunSnapshot) recoveryUnitClass {
	binding := record.Binding.Snapshot()
	if !record.ExitObserved {
		return recoveryUnitKept
	}
	if run, found := runs[binding.Identity.Run]; !found || run.Identity != binding.Identity || !run.Settled() {
		return recoveryUnitKept
	}
	consumed := false
	for _, attempt := range attempts {
		if attempt.Binding.Snapshot().Identity.Run != binding.Identity.Run {
			if attempt.Next.Run == binding.Identity.Run && attempt.Phase != domain.ResumeConfirmed {
				return recoveryUnitKept
			}
			continue
		}
		switch attempt.Phase {
		case domain.ResumeConfirmed:
			next, found := runs[attempt.Next.Run]
			if !found || next.Identity != attempt.Next || !next.Settled() {
				return recoveryUnitKept
			}
			consumed = true
		case domain.ResumeFailedBeforeStart:
		default:
			return recoveryUnitKept
		}
	}
	if consumed {
		return recoveryUnitSettled
	}
	return recoveryUnitDormant
}

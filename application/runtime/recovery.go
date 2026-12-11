package runtime

import (
	"context"
	"errors"
	"time"

	domain "github.com/duck8823/traceary/domain/runtime"
	"golang.org/x/xerrors"
)

// ErrRecoveryJournalTimeout is the stable cause kept for a run whose qualified
// recovery record could not be written within its budget. It deliberately does
// not wrap context.DeadlineExceeded: the deadline belonged to the exit-time
// write, not to the later resume request that reports it, so a caller must not
// read it as its own timeout. Over the daemon protocol it answers "rejected".
var ErrRecoveryJournalTimeout = errors.New("recovery record write timed out; the run cannot be resumed")

// recoveryStepBudget bounds each exit-time recovery step on its own: reading
// the native binding and writing the record. A slow binding source therefore
// never consumes the time the journal write needs.
const recoveryStepBudget = 2 * time.Second

// RecoveryBindingSource belongs to the actual owned native child adapter, not
// hook/client observations. At explicit resume confirmation or after Wait, it returns metadata only if its exact
// supported native CLI/source, conversation, target and model/provider verify.
// Missing/delayed/unsupported evidence must return an error. Implementations
// must honor the bounded context and never resume, adopt, signal or replay input.
type RecoveryBindingSource interface {
	RecoveryBinding(context.Context) (domain.RecoveryBinding, error)
}

// RecoveryRecorder persists application-produced receipts. No public protocol
// may expose it as a client-supplied exit/verified flag or raw binding write.
type RecoveryRecorder interface {
	SaveRecovery(context.Context, domain.RecoveryRecordState) error
}

// persistOwnedRecovery is reached only after actual Wait AND durable execution
// exit. Optional native evidence never changes a normal launch/exit outcome.
// Publication uncertainty is not liveness: a separately observed exact owned
// exit can still qualify; missing exit proof can never be replaced by a PID.
// It returns only a journal failure to persist a qualified record; absent or
// unqualified native evidence is not a failure and returns nil.
func (s *Runtime) persistOwnedRecovery(child OwnedChild, snapshot domain.RunSnapshot, expected domain.RecoveryBinding, published bool) error {
	source, ok := child.(RecoveryBindingSource)
	if !ok {
		return nil
	}
	journal, ok := s.journal.(RecoveryRecorder)
	if !ok {
		return nil
	}
	binding, err := readRecoveryBinding(source)
	if err != nil {
		return nil
	}
	state := binding.Snapshot()
	if state.Identity != snapshot.Identity || state.Target != snapshot.Target || state.Profile != snapshot.Profile || state.PID != snapshot.PID || snapshot.State != domain.RunExited {
		return nil
	}
	if expected != (domain.RecoveryBinding{}) {
		wanted := expected.Snapshot()
		wanted.Identity = snapshot.Identity
		wanted.PID = snapshot.PID
		if published {
			// A published interactive run may explicitly change model after its
			// original resume was confirmed. Keep every identity/provider field
			// exact and record the actual final model for the next recovery.
			// An unknown/unpublished startup still requires the original model.
			wanted.Model = state.Model
		}
		verified, err := domain.RecoveryBindingOf(wanted)
		if err != nil || verified != binding {
			return nil
		}
	}
	record, err := domain.NewRecoveryRecord(binding)
	if err != nil {
		return nil
	}
	if err := record.ObserveOwnedExit(snapshot.Identity, snapshot.ExitCode); err != nil {
		return nil
	}
	// Failure means recovery remains unavailable. Never rewrite process history,
	// automatically retry this write, or mark a normal exit as a native failure.
	// The caller keeps the failure so a later Resume reports it, not "changed".
	ctx, cancel := context.WithTimeout(context.Background(), recoveryStepBudget)
	defer cancel()
	if err := journal.SaveRecovery(ctx, record.Snapshot()); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return xerrors.Errorf("persist owned recovery record: %w", ErrRecoveryJournalTimeout)
		}
		return xerrors.Errorf("persist owned recovery record: %w", err)
	}
	return nil
}

// readRecoveryBinding asks the owned child for its native binding within its
// own budget. A late answer is treated like a missing one.
func readRecoveryBinding(source RecoveryBindingSource) (domain.RecoveryBinding, error) {
	ctx, cancel := context.WithTimeout(context.Background(), recoveryStepBudget)
	defer cancel()
	binding, err := source.RecoveryBinding(ctx)
	if err != nil {
		return domain.RecoveryBinding{}, xerrors.Errorf("read owned recovery binding: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return domain.RecoveryBinding{}, xerrors.Errorf("read owned recovery binding: %w", err)
	}
	return binding, nil
}

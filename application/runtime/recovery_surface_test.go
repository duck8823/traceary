package runtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"
)

// TestRuntimeResumeSurfacesAnUnpersistedRecoveryRecord proves that a store
// refusal at owned exit is not silently dropped: resuming that run reports the
// journal failure instead of an unexplained change, and never starts anything.
func TestRuntimeResumeSurfacesAnUnpersistedRecoveryRecord(t *testing.T) {
	for _, tc := range []struct {
		name      string
		recordErr error
		want      error
	}{
		{name: "a refused record reports the limit", recordErr: domain.ErrLimit, want: domain.ErrLimit},
		{name: "another store failure is reported as is", recordErr: domain.ErrUnsafe, want: domain.ErrUnsafe},
		{name: "a timed out write reports a stable cause", recordErr: xerrors.Errorf("fixture store lease: %w", context.DeadlineExceeded), want: app.ErrRecoveryJournalTimeout},
		{name: "a canceled write reports the same stable cause", recordErr: xerrors.Errorf("fixture store lease: %w", context.Canceled), want: app.ErrRecoveryJournalTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, request, factory, journal, _ := resumeFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result, err := owner.Resume(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			journal.mu.Lock()
			journal.recordErr = tc.recordErr
			journal.mu.Unlock()
			factory.child.finish()
			if err = owner.AwaitIdle(ctx); err != nil {
				t.Fatal(err)
			}
			other := result.Selection
			other.Identity.Generation = strings.Repeat("9", 32)
			stranger := app.ResumeRequest{Epoch: request.Epoch, Selection: other, RequestID: "resume-other-generation", WorkLossAcknowledged: true}
			if _, err = owner.Resume(ctx, stranger); !errors.Is(err, domain.ErrChanged) {
				t.Fatalf("another generation of the run reported its persistence failure: %v", err)
			}
			next := app.ResumeRequest{Epoch: request.Epoch, Selection: result.Selection, RequestID: "resume-successor", WorkLossAcknowledged: true}
			_, err = owner.Resume(ctx, next)
			if !errors.Is(err, tc.want) || errors.Is(err, domain.ErrChanged) {
				t.Fatalf("unpersisted recovery record was not surfaced: %v", err)
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				t.Fatalf("an exit-time timeout reads as the resume caller's own deadline: %v", err)
			}
			if factory.calls.Load() != 1 {
				t.Fatal("a resume without a durable record started a native process")
			}
		})
	}
}

// TestRuntimeResumeRefusesARetiredDormantRun proves that once retention has
// retired a never-resumed run's record, resuming that run answers changed and
// never starts a native process.
func TestRuntimeResumeRefusesARetiredDormantRun(t *testing.T) {
	owner, request, factory, journal, _ := resumeFixture(t)
	journal.mu.Lock()
	journal.records = nil
	journal.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := owner.Resume(ctx, request); !errors.Is(err, domain.ErrChanged) {
		t.Fatalf("resume of a retired run was not refused as changed: %v", err)
	}
	if factory.calls.Load() != 0 {
		t.Fatal("a resume of a retired run started a native process")
	}
}

// TestRuntimeRecoveryStepsHaveTheirOwnBudget proves that a slow native binding
// read does not shorten the budget of the recovery record write that follows.
func TestRuntimeRecoveryStepsHaveTheirOwnBudget(t *testing.T) {
	const delay = 600 * time.Millisecond
	owner, request, factory, journal, _ := resumeFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := owner.Resume(ctx, request); err != nil {
		t.Fatal(err)
	}
	factory.child.delay.Store(int64(delay))
	factory.child.finish()
	if err := owner.AwaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	journal.mu.Lock()
	budget := journal.recordBudget
	records := len(journal.records)
	journal.mu.Unlock()
	// A shared budget would leave at most 2s - 600ms; an own one nearly 2s.
	got := []any{records, budget > 2*time.Second-delay/2}
	if diff := cmp.Diff([]any{2, true}, got); diff != "" {
		t.Fatalf("record write budget %v (-want +got):\n%s", budget, diff)
	}
}

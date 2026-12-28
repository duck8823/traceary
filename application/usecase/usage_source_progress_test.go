package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type usageCursorRepositoryFake struct {
	saved map[string]application.UsageSourceProgress
	saves int
}

func (r *usageCursorRepositoryFake) FindProgress(
	_ context.Context, client types.Client, sessionID types.SessionID,
) (types.Optional[application.UsageSourceProgress], error) {
	if progress, ok := r.saved[client.String()+"/"+sessionID.String()]; ok {
		return types.Some(progress), nil
	}
	return types.None[application.UsageSourceProgress](), nil
}

func (r *usageCursorRepositoryFake) SaveProgress(
	_ context.Context, client types.Client, sessionID types.SessionID,
	_ application.UsageSourceCursor, progress application.UsageSourceProgress, _ time.Time,
) error {
	if r.saved == nil {
		r.saved = map[string]application.UsageSourceProgress{}
	}
	r.saved[client.String()+"/"+sessionID.String()] = progress
	r.saves++
	return nil
}

type claudeUsageSourceFunc func(application.ClaudeUsageLoadCriteria) application.ClaudeUsageLoadResult

func (f claudeUsageSourceFunc) Load(
	_ context.Context, criteria application.ClaudeUsageLoadCriteria,
) (application.ClaudeUsageLoadResult, error) {
	return f(criteria), nil
}

type codexUsageSourceFunc func(application.CodexUsageLoadCriteria) application.CodexUsageLoadResult

func (f codexUsageSourceFunc) Load(
	_ context.Context, criteria application.CodexUsageLoadCriteria,
) (application.CodexUsageLoadResult, error) {
	return f(criteria), nil
}

// failingUsageRepository rejects every write.
type failingUsageRepository struct {
	codexUsageRepositoryFake
	err error
}

func (r *failingUsageRepository) Record(context.Context, *model.UsageObservation) (model.UsageObservationTransition, error) {
	return "", r.err
}

func (r *failingUsageRepository) RecordExclusive(
	context.Context, types.UsageExclusivityKey, *model.UsageObservation, *model.UsageObservation,
) (model.UsageObservationTransition, error) {
	return "", r.err
}

func usageProgressAt(offset int64) application.UsageSourceProgress {
	return application.UsageSourceProgress{Cursor: application.UsageSourceCursor{Offset: offset, Fingerprint: "f"}}
}

func claudeCallSample(input int64) application.ClaudeUsageSample {
	return application.ClaudeUsageSample{
		RecordID: "transcript_calls:call-1", SourceName: "transcript_calls", SourceVersion: "schema-v1",
		Scope: types.UsageScopeCall, ObservedAt: time.Date(2026, 7, 23, 2, 3, 4, 0, time.UTC),
		TerminalCode: types.UsageTerminalSuccess, Available: true,
		Counters: application.ClaudeUsageCounters{InputTokens: &input},
	}
}

func TestUsageCapture_ResumesFromTheSavedCursor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		capture func(*[]int64, application.UsageSourceCursorRepository) error
	}{
		{name: "claude", capture: func(offsets *[]int64, cursors application.UsageSourceCursorRepository) error {
			source := claudeUsageSourceFunc(func(c application.ClaudeUsageLoadCriteria) application.ClaudeUsageLoadResult {
				*offsets = append(*offsets, c.Cursor.Offset)
				return application.ClaudeUsageLoadResult{
					Mode: application.ClaudeUsageModeTranscriptCalls, BoundaryObserved: true, Progress: usageProgressAt(100),
				}
			})
			_, err := usecase.NewClaudeUsageCaptureUsecase(source, &codexUsageRepositoryFake{}, cursors).Capture(
				context.Background(), usecase.ClaudeUsageCaptureInput{SessionID: "session-1"})
			if err != nil {
				return xerrors.Errorf("capture: %w", err)
			}
			return nil
		}},
		{name: "codex", capture: func(offsets *[]int64, cursors application.UsageSourceCursorRepository) error {
			source := codexUsageSourceFunc(func(c application.CodexUsageLoadCriteria) application.CodexUsageLoadResult {
				*offsets = append(*offsets, c.Cursor.Offset)
				return application.CodexUsageLoadResult{BoundaryObserved: true, Progress: usageProgressAt(100)}
			})
			_, err := usecase.NewCodexUsageCaptureUsecase(source, &codexUsageRepositoryFake{}, cursors).Capture(
				context.Background(), usecase.CodexUsageCaptureInput{SessionID: "session-1"})
			if err != nil {
				return xerrors.Errorf("capture: %w", err)
			}
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var offsets []int64
			cursors := &usageCursorRepositoryFake{}
			for range 2 {
				if err := tt.capture(&offsets, cursors); err != nil {
					t.Fatalf("Capture() error = %v", err)
				}
			}
			if diff := cmp.Diff([]int64{0, 100}, offsets); diff != "" {
				t.Fatalf("read offsets mismatch (-want +got):\n%s", diff)
			}
			if cursors.saves != 1 {
				t.Fatalf("saves = %d, want only the changed position to be written", cursors.saves)
			}
		})
	}
}

func TestUsageCapture_KeepsTheCursorWhenItMustReadAgain(t *testing.T) {
	t.Parallel()
	writeErr := errors.New("store is busy")
	tests := []struct {
		name       string
		repository application.ClaudeUsageRepository
		result     application.ClaudeUsageLoadResult
		wantErr    error
	}{
		{name: "sample write failed", repository: &failingUsageRepository{err: writeErr}, wantErr: writeErr,
			result: application.ClaudeUsageLoadResult{Samples: []application.ClaudeUsageSample{claudeCallSample(1)}, Progress: usageProgressAt(100)}},
		{name: "transcript is missing", repository: &codexUsageRepositoryFake{}, result: application.ClaudeUsageLoadResult{SourceMissing: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.result.Mode = application.ClaudeUsageModeTranscriptCalls
			cursors := &usageCursorRepositoryFake{saved: map[string]application.UsageSourceProgress{"claude/session-1": usageProgressAt(40)}}
			_, err := usecase.NewClaudeUsageCaptureUsecase(claudeUsageSourceStub{result: tt.result}, tt.repository, cursors).Capture(
				context.Background(), usecase.ClaudeUsageCaptureInput{SessionID: "session-1"})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Capture() error = %v, want %v", err, tt.wantErr)
			}
			if diff := cmp.Diff(usageProgressAt(40), cursors.saved["claude/session-1"]); diff != "" {
				t.Fatalf("cursor mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUsageCapture_UnreadUsageIsNotRecordedAsUnavailable(t *testing.T) {
	t.Parallel()
	pending, blocked := usageProgressAt(100), usageProgressAt(100)
	pending.PendingBytes = 5
	blocked.BlockedReason = "line exceeds limit"
	tests := []struct {
		name            string
		progress        application.UsageSourceProgress
		awaiting        bool
		wantUnavailable int
	}{
		{name: "fully read without usage", progress: usageProgressAt(100), wantUnavailable: 1},
		{name: "read limit reached", progress: pending},
		{name: "unreadable record", progress: blocked},
		{name: "record still being written", progress: usageProgressAt(100), awaiting: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			claude, err := usecase.NewClaudeUsageCaptureUsecase(claudeUsageSourceStub{result: application.ClaudeUsageLoadResult{
				Mode: application.ClaudeUsageModeTranscriptCalls, Progress: tt.progress, AwaitingRecord: tt.awaiting,
			}}, &codexUsageRepositoryFake{}, &usageCursorRepositoryFake{}).Capture(
				context.Background(), usecase.ClaudeUsageCaptureInput{SessionID: "session-1", DeliveryID: "stop-1"})
			if err != nil {
				t.Fatal(err)
			}
			codex, err := usecase.NewCodexUsageCaptureUsecase(codexUsageSourceStub{result: application.CodexUsageLoadResult{
				Progress: tt.progress, AwaitingRecord: tt.awaiting,
			}}, &codexUsageRepositoryFake{}, &usageCursorRepositoryFake{}).Capture(
				context.Background(), usecase.CodexUsageCaptureInput{SessionID: "session-1", DeliveryID: "stop-1"})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]int{tt.wantUnavailable, tt.wantUnavailable}, []int{claude.Unavailable, codex.Unavailable}); diff != "" {
				t.Fatalf("unavailable observations mismatch (-want +got):\n%s", diff)
			}
			if claude.BlockedReason != tt.progress.BlockedReason || codex.PendingBytes != tt.progress.PendingBytes {
				t.Fatalf("claude = %+v, codex = %+v", claude, codex)
			}
		})
	}
}

// A call can be written again after the read that recorded it. Failing on the
// difference would stop the cursor in front of that call forever.
func TestClaudeUsageCapture_KeepsTheFirstOfDriftingReEmitsAcrossReads(t *testing.T) {
	t.Parallel()
	input := int64(10)
	source := claudeUsageSourceFunc(func(c application.ClaudeUsageLoadCriteria) application.ClaudeUsageLoadResult {
		return application.ClaudeUsageLoadResult{
			Mode: application.ClaudeUsageModeTranscriptCalls, BoundaryObserved: true,
			Samples:  []application.ClaudeUsageSample{claudeCallSample(input + c.Cursor.Offset)},
			Progress: usageProgressAt(c.Cursor.Offset + 100),
		}
	})
	repository, cursors := &codexUsageRepositoryFake{}, &usageCursorRepositoryFake{}
	sut := usecase.NewClaudeUsageCaptureUsecase(source, repository, cursors)
	for range 2 {
		if _, err := sut.Capture(context.Background(), usecase.ClaudeUsageCaptureInput{SessionID: "session-1"}); err != nil {
			t.Fatalf("Capture() error = %v", err)
		}
	}
	for _, observation := range repository.observations {
		if got, _ := observation.Counters().Input().Value(); got != input {
			t.Fatalf("recorded input = %d, want the first value %d", got, input)
		}
	}
	if got := cursors.saved["claude/session-1"].Cursor.Offset; got != 200 {
		t.Fatalf("cursor offset = %d, want 200", got)
	}
}

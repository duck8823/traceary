package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type claudeUsageSourceStub struct {
	result application.ClaudeUsageLoadResult
	err    error
}

func (s claudeUsageSourceStub) Load(
	context.Context,
	application.ClaudeUsageLoadCriteria,
) (application.ClaudeUsageLoadResult, error) {
	return s.result, s.err
}

func TestClaudeUsageCaptureUsecase_RecordsKnownZeroAndMissingFieldsOnce(t *testing.T) {
	t.Parallel()
	zero, input, cached, output := int64(0), int64(120), int64(80), int64(7)
	observedAt := time.Date(2026, 7, 23, 2, 3, 4, 0, time.UTC)
	source := claudeUsageSourceStub{result: application.ClaudeUsageLoadResult{
		Mode:             application.ClaudeUsageModeTranscriptCalls,
		BoundaryObserved: true,
		Samples: []application.ClaudeUsageSample{{
			RecordID: "transcript_calls:call-1", SourceName: "transcript_calls", SourceVersion: "schema-v1",
			Model: "claude-opus-4-1", Scope: types.UsageScopeCall, ObservedAt: observedAt,
			TerminalCode: types.UsageTerminalSuccess, Available: true,
			Counters: application.ClaudeUsageCounters{
				InputTokens: &input, CachedInputTokens: &cached, CacheWriteInputTokens: &zero,
				OutputTokens: &output,
			},
		}},
	}}
	repository := &codexUsageRepositoryFake{}
	sut := usecase.NewClaudeUsageCaptureUsecase(source, repository, &usageCursorRepositoryFake{})
	captureInput := usecase.ClaudeUsageCaptureInput{SessionID: "session-1", DeliveryID: "event_id:stop-1"}

	first, err := sut.Capture(context.Background(), captureInput)
	if err != nil {
		t.Fatalf("Capture() error = %v", err)
	}
	second, err := sut.Capture(context.Background(), captureInput)
	if err != nil {
		t.Fatalf("Capture() replay error = %v", err)
	}
	if first.Applied != 1 || second.AlreadyApplied != 1 || len(repository.observations) != 1 {
		t.Fatalf("first=%+v second=%+v observations=%d", first, second, len(repository.observations))
	}
	for _, observation := range repository.observations {
		descriptor := observation.Descriptor()
		if descriptor.Scope() != types.UsageScopeCall ||
			descriptor.Accounting() != types.UsageAccountingAdditive ||
			descriptor.Source().Provider() != "anthropic" ||
			descriptor.Source().Model() != "claude-opus-4-1" {
			t.Fatalf("descriptor = %+v", descriptor)
		}
		counters := observation.Counters()
		if value, known := counters.CacheWriteInput().Value(); !known || value != 0 {
			t.Fatalf("cache creation = (%d, %t), want known zero", value, known)
		}
		if counters.ReasoningOutput().State() != types.UsageValueUnavailable ||
			counters.Total().State() != types.UsageValueUnavailable {
			t.Fatalf("unreported counters were not unavailable: %+v", counters)
		}
	}
}

func TestClaudeUsageCaptureUsecase_LegacyTerminalSummaryExcludesCallEvidence(t *testing.T) {
	t.Parallel()
	input, output := int64(25), int64(5)
	observedAt := time.Date(2026, 7, 23, 2, 3, 4, 0, time.UTC)
	source := claudeUsageSourceStub{result: application.ClaudeUsageLoadResult{
		Mode:             application.ClaudeUsageModeOneShotStream,
		BoundaryObserved: true,
		Samples: []application.ClaudeUsageSample{
			{
				RecordID: "one_shot_stream:run-1", SourceName: "one_shot_stream", SourceVersion: "schema-v1",
				Scope: types.UsageScopeRun, ObservedAt: observedAt, TerminalCode: types.UsageTerminalSuccess,
				Available: true, Counters: application.ClaudeUsageCounters{InputTokens: &input, OutputTokens: &output},
			},
			{
				RecordID: "transcript_calls:call-1", SourceName: "transcript_calls", SourceVersion: "schema-v1",
				Scope: types.UsageScopeCall, ObservedAt: observedAt, TerminalCode: types.UsageTerminalSuccess,
				Available: true, Counters: application.ClaudeUsageCounters{InputTokens: &input, OutputTokens: &output},
			},
		},
	}}
	repository := &codexUsageRepositoryFake{}
	_, err := usecase.NewClaudeUsageCaptureUsecase(source, repository, &usageCursorRepositoryFake{}).Capture(
		context.Background(), usecase.ClaudeUsageCaptureInput{SessionID: "session-1"},
	)
	if err != nil {
		t.Fatalf("Capture() error = %v", err)
	}
	additive, excluded := 0, 0
	for _, observation := range repository.observations {
		switch observation.Descriptor().Accounting() {
		case types.UsageAccountingAdditive:
			additive++
			if observation.Descriptor().Scope() != types.UsageScopeRun {
				t.Fatalf("additive scope = %q, want run", observation.Descriptor().Scope())
			}
		case types.UsageAccountingExcluded:
			excluded++
		}
	}
	if additive != 1 || excluded != 1 {
		t.Fatalf("additive=%d excluded=%d", additive, excluded)
	}
}

func TestClaudeUsageCaptureUsecase_RecordsStableUnavailableBoundary(t *testing.T) {
	t.Parallel()
	repository := &codexUsageRepositoryFake{}
	sut := usecase.NewClaudeUsageCaptureUsecase(
		claudeUsageSourceStub{result: application.ClaudeUsageLoadResult{
			Mode: application.ClaudeUsageModeTranscriptCalls,
		}},
		repository, &usageCursorRepositoryFake{},
	)
	input := usecase.ClaudeUsageCaptureInput{
		SessionID: "session-1", DeliveryID: "event_id:stop-missing",
	}
	first, err := sut.Capture(context.Background(), input)
	if err != nil {
		t.Fatalf("Capture() error = %v", err)
	}
	second, err := sut.Capture(context.Background(), input)
	if err != nil {
		t.Fatalf("Capture() replay error = %v", err)
	}
	if first.Applied != 1 || first.Unavailable != 1 || second.AlreadyApplied != 1 {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	for _, observation := range repository.observations {
		if observation.Descriptor().Accounting() != types.UsageAccountingExcluded ||
			observation.Descriptor().Scope() != types.UsageScopeCall ||
			observation.Counters().Availability() != types.UsageAvailabilityUnavailable {
			t.Fatalf("unavailable observation = %+v", observation)
		}
		assertUnavailableObservationNotEpoch(t, observation)
	}
}

func TestClaudeUsageCaptureUsecase_RecordsOneShotUnavailableBoundaryAtRunScope(t *testing.T) {
	t.Parallel()
	repository := &codexUsageRepositoryFake{}
	sut := usecase.NewClaudeUsageCaptureUsecase(claudeUsageSourceStub{}, repository, &usageCursorRepositoryFake{})
	result, err := sut.CaptureHeadless(
		context.Background(),
		usecase.ClaudeUsageCaptureInput{
			SessionID: "session-1", DeliveryID: "session_run",
			FallbackSourceName: "one_shot_stream", FallbackTerminal: types.UsageTerminalAbortedStream,
		},
		application.ClaudeUsageLoadResult{Mode: application.ClaudeUsageModeOneShotStream},
	)
	if err != nil {
		t.Fatalf("CaptureHeadless() error = %v", err)
	}
	if result.Applied != 1 || result.Unavailable != 1 {
		t.Fatalf("result = %+v", result)
	}
	for _, observation := range repository.observations {
		if observation.Descriptor().Scope() != types.UsageScopeRun ||
			observation.Descriptor().Accounting() != types.UsageAccountingExcluded {
			t.Fatalf("one-shot fallback = %+v", observation)
		}
	}
}

// A transcript can repeat a call with other counters, and a later read does not
// know the first one. The recorded call stays and later calls are still recorded.
func TestClaudeUsageCaptureUsecase_ChangedReplay(t *testing.T) {
	t.Parallel()
	first, changed := int64(10), int64(11)
	loaded := func(mode application.ClaudeUsageCaptureMode, scope types.UsageScope, values map[string]*int64, ids ...string) application.ClaudeUsageLoadResult {
		result := application.ClaudeUsageLoadResult{Mode: mode, BoundaryObserved: true}
		for _, id := range ids {
			result.Samples = append(result.Samples, application.ClaudeUsageSample{
				RecordID: string(mode) + ":" + id, SourceName: string(mode), SourceVersion: "schema-v1",
				Scope: scope, ObservedAt: time.Date(2026, 7, 23, 2, 3, 4, 0, time.UTC),
				TerminalCode: types.UsageTerminalSuccess, Available: true,
				Counters: application.ClaudeUsageCounters{InputTokens: values[id], OutputTokens: values[id]},
			})
		}
		return result
	}
	input := usecase.ClaudeUsageCaptureInput{SessionID: "session-1", DeliveryID: "event_id:stop-1"}
	for _, mode := range []application.ClaudeUsageCaptureMode{
		application.ClaudeUsageModeTranscriptCalls, application.ClaudeUsageModeOneShotStream,
	} {
		t.Run("transcript keeps the first value in mode "+string(mode), func(t *testing.T) {
			t.Parallel()
			repository, cursors := &codexUsageRepositoryFake{}, &usageCursorRepositoryFake{}
			capture := func(result application.ClaudeUsageLoadResult) usecase.ClaudeUsageCaptureResult {
				t.Helper()
				got, err := usecase.NewClaudeUsageCaptureUsecase(claudeUsageSourceStub{result: result}, repository, cursors).
					Capture(context.Background(), input)
				if err != nil {
					t.Fatalf("Capture() error = %v", err)
				}
				return got
			}
			capture(loaded(mode, types.UsageScopeCall, map[string]*int64{"r1": &first}, "r1"))
			got := capture(loaded(mode, types.UsageScopeCall, map[string]*int64{"r1": &changed, "r2": &changed}, "r1", "r2"))
			if got.Applied != 1 || got.AlreadyApplied != 1 {
				t.Fatalf("result = %+v, want one applied and one already applied", got)
			}
		})
	}
	t.Run("headless run still rejects a changed summary", func(t *testing.T) {
		t.Parallel()
		sut := usecase.NewClaudeUsageCaptureUsecase(claudeUsageSourceStub{}, &codexUsageRepositoryFake{}, &usageCursorRepositoryFake{})
		mode := application.ClaudeUsageModeOneShotStream
		if _, err := sut.CaptureHeadless(context.Background(), input, loaded(mode, types.UsageScopeRun, map[string]*int64{"run": &first}, "run")); err != nil {
			t.Fatalf("CaptureHeadless() error = %v", err)
		}
		_, err := sut.CaptureHeadless(context.Background(), input, loaded(mode, types.UsageScopeRun, map[string]*int64{"run": &changed}, "run"))
		if !errors.Is(err, model.ErrConflictingUsageObservation) {
			t.Fatalf("CaptureHeadless(changed) error = %v, want a conflict", err)
		}
	})
}

package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// CodexUsageCaptureInput is one body-free Codex terminal boundary.
type CodexUsageCaptureInput struct {
	SessionID          types.SessionID
	DeliveryID         string
	FallbackSourceName string
	FallbackTerminal   types.UsageTerminalCode
}

// CodexUsageCaptureResult exposes idempotent write outcomes for diagnostics.
type CodexUsageCaptureResult struct {
	Applied        int
	AlreadyApplied int
	Unavailable    int
	// SourceMissing reports that the host transcript was not found.
	SourceMissing bool
	// PendingBytes and BlockedReason describe what the bounded read left behind.
	PendingBytes  int64
	BlockedReason string
}

// CodexUsageCaptureUsecase records mutually exclusive rollout or headless
// terminal observations in the provider-neutral usage ledger.
type CodexUsageCaptureUsecase interface {
	Capture(context.Context, CodexUsageCaptureInput) (CodexUsageCaptureResult, error)
	CaptureHeadless(context.Context, CodexUsageCaptureInput, application.CodexUsageLoadResult) (CodexUsageCaptureResult, error)
}

type codexUsageCaptureUsecase struct {
	source     application.CodexUsageSource
	repository application.CodexUsageRepository
	reader     usageSourceReader
}

// NewCodexUsageCaptureUsecase creates the Codex adapter boundary.
func NewCodexUsageCaptureUsecase(
	source application.CodexUsageSource,
	repository application.CodexUsageRepository,
	cursors application.UsageSourceCursorRepository,
) CodexUsageCaptureUsecase {
	return &codexUsageCaptureUsecase{
		source: source, repository: repository,
		reader: usageSourceReader{client: "codex", cursors: cursors},
	}
}

func (u *codexUsageCaptureUsecase) Capture(
	ctx context.Context,
	input CodexUsageCaptureInput,
) (CodexUsageCaptureResult, error) {
	if u.source == nil {
		return CodexUsageCaptureResult{}, xerrors.Errorf("Codex usage source must be configured")
	}
	previous, err := u.reader.find(ctx, input.SessionID)
	if err != nil {
		return CodexUsageCaptureResult{}, err
	}
	loaded, err := u.source.Load(ctx, application.CodexUsageLoadCriteria{SessionID: input.SessionID, Cursor: previous.Cursor})
	if err != nil {
		return CodexUsageCaptureResult{}, xerrors.Errorf("failed to load Codex usage source: %w", err)
	}
	result, err := u.captureLoaded(ctx, input, loaded, true)
	if err != nil || loaded.SourceMissing {
		return result, err
	}
	if err := u.reader.advance(ctx, input.SessionID, previous, loaded.Progress); err != nil {
		return result, err
	}
	return result, nil
}

func (u *codexUsageCaptureUsecase) CaptureHeadless(
	ctx context.Context,
	input CodexUsageCaptureInput,
	loaded application.CodexUsageLoadResult,
) (CodexUsageCaptureResult, error) {
	return u.captureLoaded(ctx, input, loaded, false)
}

// captureLoaded records loaded samples. keepFirstSeen is for rollouts, which can
// be read again from the start: a turn that was already recorded must not stop
// the turns after it from being recorded.
func (u *codexUsageCaptureUsecase) captureLoaded(
	ctx context.Context,
	input CodexUsageCaptureInput,
	loaded application.CodexUsageLoadResult,
	keepFirstSeen bool,
) (CodexUsageCaptureResult, error) {
	if u.repository == nil {
		return CodexUsageCaptureResult{}, xerrors.Errorf("Codex usage repository must be configured")
	}
	if _, err := types.SessionIDFrom(input.SessionID.String()); err != nil {
		return CodexUsageCaptureResult{}, xerrors.Errorf("invalid Codex usage session: %w", err)
	}
	result := CodexUsageCaptureResult{
		SourceMissing: loaded.SourceMissing,
		PendingBytes:  loaded.Progress.PendingBytes, BlockedReason: loaded.Progress.BlockedReason,
	}
	for _, sample := range loaded.Samples {
		transition, err := u.recordSample(ctx, input.SessionID, sample)
		if keepFirstSeen && errors.Is(err, model.ErrConflictingUsageObservation) {
			transition, err = model.UsageObservationTransitionAlreadyApplied, nil
		}
		if err != nil {
			return result, xerrors.Errorf("failed to reconcile Codex usage sample %q: %w", sample.RecordID, err)
		}
		countUsageTransition(&result, transition)
		if !sample.Available && transition == model.UsageObservationTransitionApplied {
			result.Unavailable++
		}
	}
	// Usage that is still unread is not unavailable.
	if loaded.BoundaryObserved || loaded.AwaitingRecord || loaded.Progress.Unfinished() ||
		strings.TrimSpace(input.DeliveryID) == "" {
		return result, nil
	}
	if err := u.recordUnavailableBoundary(ctx, input, &result); err != nil {
		return result, err
	}
	return result, nil
}

func (u *codexUsageCaptureUsecase) recordSample(
	ctx context.Context,
	sessionID types.SessionID,
	sample application.CodexUsageSample,
) (model.UsageObservationTransition, error) {
	if !sample.Available {
		observation, err := codexUsageObservation(
			sessionID, sample, types.UsageAccountingExcluded, types.None[types.UsageExclusivityKey](),
		)
		if err != nil {
			return "", err
		}
		transition, err := u.repository.Record(ctx, observation)
		if err != nil {
			return "", xerrors.Errorf("failed to record unavailable Codex usage: %w", err)
		}
		return transition, nil
	}
	if strings.TrimSpace(sample.SuppressionID) == "" {
		observation, err := codexUsageObservation(
			sessionID, sample, types.UsageAccountingAdditive, types.None[types.UsageExclusivityKey](),
		)
		if err != nil {
			return "", err
		}
		transition, err := u.repository.Record(ctx, observation)
		if err != nil {
			return "", xerrors.Errorf("failed to record additive Codex usage: %w", err)
		}
		return transition, nil
	}
	key, err := types.UsageExclusivityKeyFrom("codex:" + strings.TrimSpace(sample.SuppressionID))
	if err != nil {
		return "", xerrors.Errorf("invalid Codex additive exclusivity identity: %w", err)
	}
	exclusivity := types.Some(key)
	additive, err := codexUsageObservation(sessionID, sample, types.UsageAccountingAdditive, exclusivity)
	if err != nil {
		return "", err
	}
	excluded, err := codexUsageObservation(sessionID, sample, types.UsageAccountingExcluded, exclusivity)
	if err != nil {
		return "", err
	}
	transition, err := u.repository.RecordExclusive(ctx, key, additive, excluded)
	if err != nil {
		return "", xerrors.Errorf("failed to record mutually exclusive Codex usage: %w", err)
	}
	return transition, nil
}

func (u *codexUsageCaptureUsecase) recordUnavailableBoundary(
	ctx context.Context,
	input CodexUsageCaptureInput,
	result *CodexUsageCaptureResult,
) error {
	sourceName := strings.TrimSpace(input.FallbackSourceName)
	if sourceName == "" {
		sourceName = "stop_hook"
	}
	terminal := input.FallbackTerminal
	if terminal == "" {
		terminal = types.UsageTerminalUnknown
	}
	id, err := types.UsageObservationIDFrom("codex:" + sourceName + ":" + input.SessionID.String() + ":" + strings.TrimSpace(input.DeliveryID))
	if err != nil {
		return xerrors.Errorf("invalid Codex unavailable observation identity: %w", err)
	}
	source, err := types.UsageSourceOf("codex", sourceName, "schema-v1", "openai", "")
	if err != nil {
		return xerrors.Errorf("invalid Codex unavailable source: %w", err)
	}
	now, err := resolveUnavailableObservationTime(ctx, u.repository, id, time.Time{})
	if err != nil {
		return err
	}
	descriptor, err := model.NewUsageObservationDescriptor(
		id, input.SessionID, source, types.UsageScopeCall, types.UsageAccountingExcluded, now,
	)
	if err != nil {
		return xerrors.Errorf("invalid Codex unavailable descriptor: %w", err)
	}
	unavailable := types.UnavailableUsageValue()
	counters, err := types.UsageCountersOf(unavailable, unavailable, unavailable, unavailable, unavailable, unavailable)
	if err != nil {
		return xerrors.Errorf("invalid Codex unavailable counters: %w", err)
	}
	observation, err := model.NewFinalizedUsageObservation(
		descriptor, counters, types.UnavailableUsageCost(), terminal, now,
	)
	if err != nil {
		return xerrors.Errorf("invalid Codex unavailable observation: %w", err)
	}
	transition, err := u.repository.Record(ctx, observation)
	if err != nil {
		return xerrors.Errorf("failed to record Codex unavailable observation: %w", err)
	}
	countUsageTransition(result, transition)
	if transition == model.UsageObservationTransitionApplied {
		result.Unavailable++
	}
	return nil
}

func codexUsageObservation(
	sessionID types.SessionID,
	sample application.CodexUsageSample,
	accounting types.UsageAccounting,
	exclusivityKey types.Optional[types.UsageExclusivityKey],
) (*model.UsageObservation, error) {
	id, err := types.UsageObservationIDFrom("codex:" + strings.TrimSpace(sample.RecordID))
	if err != nil {
		return nil, xerrors.Errorf("invalid Codex usage identity: %w", err)
	}
	source, err := types.UsageSourceOf("codex", sample.SourceName, sample.SourceVersion, "openai", sample.Model)
	if err != nil {
		return nil, xerrors.Errorf("invalid Codex usage source: %w", err)
	}
	descriptor, err := model.NewUsageObservationDescriptor(
		id, sessionID, source, types.UsageScopeCall, accounting, sample.ObservedAt.UTC(),
	)
	if err != nil {
		return nil, xerrors.Errorf("invalid Codex usage descriptor: %w", err)
	}
	if key, present := exclusivityKey.Value(); present {
		descriptor, err = descriptor.WithExclusivityKey(key)
		if err != nil {
			return nil, xerrors.Errorf("invalid Codex usage exclusivity descriptor: %w", err)
		}
	}
	counters, err := codexUsageCounters(sample.Counters, sample.Available)
	if err != nil {
		return nil, err
	}
	terminal := sample.TerminalCode
	if terminal == "" {
		terminal = types.UsageTerminalUnknown
	}
	observation, err := model.NewFinalizedUsageObservation(
		descriptor, counters, types.UnavailableUsageCost(), terminal, sample.ObservedAt.UTC(),
	)
	if err != nil {
		return nil, xerrors.Errorf("invalid Codex usage observation: %w", err)
	}
	return observation, nil
}

func codexUsageCounters(raw application.CodexUsageCounters, available bool) (types.UsageCounters, error) {
	if !available {
		unavailable := types.UnavailableUsageValue()
		counters, err := types.UsageCountersOf(unavailable, unavailable, unavailable, unavailable, unavailable, unavailable)
		if err != nil {
			return types.UsageCounters{}, xerrors.Errorf("invalid unavailable Codex usage counters: %w", err)
		}
		return counters, nil
	}
	values := make([]types.UsageValue, 0, 6)
	for _, value := range []*int64{
		raw.InputTokens, raw.CachedInputTokens, raw.CacheWriteInputTokens,
		raw.OutputTokens, raw.ReasoningOutputTokens, raw.TotalTokens,
	} {
		if value == nil {
			values = append(values, types.UnavailableUsageValue())
			continue
		}
		known, err := types.KnownUsageValue(*value)
		if err != nil {
			return types.UsageCounters{}, xerrors.Errorf("invalid Codex usage counter: %w", err)
		}
		values = append(values, known)
	}
	counters, err := types.UsageCountersOf(values[0], values[1], values[2], values[3], values[4], values[5])
	if err != nil {
		return types.UsageCounters{}, xerrors.Errorf("invalid Codex usage counters: %w", err)
	}
	return counters, nil
}

func countUsageTransition(result *CodexUsageCaptureResult, transition model.UsageObservationTransition) {
	switch transition {
	case model.UsageObservationTransitionApplied:
		result.Applied++
	case model.UsageObservationTransitionAlreadyApplied:
		result.AlreadyApplied++
	}
}

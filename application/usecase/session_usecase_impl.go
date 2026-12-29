package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/queryservice"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type sessionUsecase struct {
	eventRepo    model.EventRepository
	sessionRepo  model.SessionRepository
	sessionQuery queryservice.SessionQueryService
	eventQuery   queryservice.EventQueryService
	refinement   SessionRefinementUsecase
}

// SessionUsecaseDependencies is the optional write-port for L2 refinements.
// session end --summary writes a refinement instead of sessions.summary (#1706).
type SessionUsecaseDependencies struct {
	Refinement SessionRefinementUsecase
}

// NewSessionUsecase creates a SessionUsecase.
func NewSessionUsecase(
	eventRepo model.EventRepository,
	sessionRepo model.SessionRepository,
	sessionQuery queryservice.SessionQueryService,
	eventQuery queryservice.EventQueryService,
	optionalDeps ...SessionUsecaseDependencies,
) SessionUsecase {
	usecase := &sessionUsecase{
		eventRepo:    eventRepo,
		sessionRepo:  sessionRepo,
		sessionQuery: sessionQuery,
		eventQuery:   eventQuery,
	}
	if len(optionalDeps) > 0 {
		usecase.refinement = optionalDeps[0].Refinement
	}
	return usecase
}

func (u *sessionUsecase) Start(ctx context.Context, client types.Client, agent types.Agent, sessionID types.SessionID, workspace types.Workspace, parentSessionID types.SessionID) (*model.Event, error) {
	return u.startWithRuntimeMode(ctx, client, agent, sessionID, workspace, parentSessionID, types.RuntimeModeInteractive, true)
}

func (u *sessionUsecase) StartWithRuntimeMode(ctx context.Context, client types.Client, agent types.Agent, sessionID types.SessionID, workspace types.Workspace, parentSessionID types.SessionID, runtimeMode types.RuntimeMode) (*model.Event, error) {
	return u.startWithRuntimeMode(ctx, client, agent, sessionID, workspace, parentSessionID, runtimeMode, false)
}

func (u *sessionUsecase) startWithRuntimeMode(ctx context.Context, client types.Client, agent types.Agent, sessionID types.SessionID, workspace types.Workspace, parentSessionID types.SessionID, runtimeMode types.RuntimeMode, ordinaryRegistration bool) (*model.Event, error) {
	if u.sessionRepo == nil {
		return nil, xerrors.Errorf("session repository is not configured")
	}
	validatedMode, err := types.RuntimeModeFrom(runtimeMode.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to start session: %w", err)
	}

	resolvedSessionID, _, err := u.resolveSessionStartID(sessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to start session: %w", err)
	}
	if _, err := types.AgentFrom(agent.String()); err != nil {
		return nil, xerrors.Errorf("failed to start session: %w", err)
	}
	resolvedParentSessionID, err := resolveOptionalParentSessionID(parentSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to start session: %w", err)
	}
	if resolvedParentSessionID != "" && resolvedParentSessionID == resolvedSessionID {
		return nil, xerrors.Errorf("cannot start session %s with itself as parent: %w", resolvedSessionID, model.ErrInvalidSessionState)
	}

	existing, err := u.sessionRepo.FindByID(ctx, resolvedSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to check session registration: %w", err)
	}
	if recorded, ok := existing.Value(); ok {
		// Public Start registers an ordinary grouping, preserving supported
		// historical mode metadata rather than managing runtime availability.
		if ordinaryRegistration && recorded.RuntimeMode() != types.RuntimeModeOneShot {
			validatedMode = recorded.RuntimeMode()
		}
		if validatedMode == types.RuntimeModeOneShot || recorded.RuntimeMode() == types.RuntimeModeOneShot || recorded.Client() != client || recorded.Agent() != agent || recorded.Workspace() != workspace || recorded.ParentSessionID() != resolvedParentSessionID || recorded.RuntimeMode() != validatedMode {
			return nil, xerrors.Errorf("session %s registration metadata conflicts with recorded identity: %w", resolvedSessionID, model.ErrInvalidSessionState)
		}
	}

	event, err := u.buildBoundaryEvent(
		ctx,
		types.EventKindSessionStarted,
		client,
		agent,
		resolvedSessionID,
		workspace,
		sessionStartDeliveryFields(resolvedParentSessionID)...,
	)
	if err != nil {
		return nil, xerrors.Errorf("failed to start session: %w", err)
	}

	session, err := model.NewSessionWithRuntimeModeAndParent(
		event.SessionID(), event.CreatedAt(), event.Client(), event.Agent(), event.Workspace(), validatedMode, resolvedParentSessionID,
	)
	if err != nil {
		return nil, xerrors.Errorf("failed to build session start: %w", err)
	}
	if err := u.sessionRepo.SaveBoundary(ctx, session, event); err != nil {
		return nil, xerrors.Errorf("failed to save session start: %w", err)
	}

	return event, nil
}

func (u *sessionUsecase) FinalizeOneShot(
	ctx context.Context,
	client types.Client,
	agent types.Agent,
	sessionID types.SessionID,
	workspace types.Workspace,
	reason types.TerminalReason,
	summary string,
) (model.SessionTerminalTransition, *model.Event, error) {
	if u.sessionRepo == nil {
		return "", nil, xerrors.Errorf("session repository is not configured")
	}
	resolvedSessionID, err := types.SessionIDFrom(strings.TrimSpace(sessionID.String()))
	if err != nil {
		return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
	}
	validatedReason, err := types.TerminalReasonFrom(reason.String())
	if err != nil || validatedReason == types.TerminalReasonLegacyUnknown {
		if err == nil {
			err = model.ErrInvalidSessionState
		}
		return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
	}
	existing, err := u.sessionRepo.FindByID(ctx, resolvedSessionID)
	if err != nil {
		return "", nil, xerrors.Errorf("failed to find one-shot session: %w", err)
	}
	session, ok := existing.Value()
	if !ok {
		return "", nil, xerrors.Errorf("cannot finalize session %s: %w", resolvedSessionID, model.ErrInvalidSessionState)
	}
	resolvedClient, resolvedAgent, resolvedWorkspace := inheritAttribution(client, agent, workspace, session)
	if _, err := types.AgentFrom(resolvedAgent.String()); err != nil {
		return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
	}
	if endedAt, ended := session.EndedAt().Value(); ended {
		transition, err := session.FinalizeOneShot(endedAt, validatedReason, summary)
		if err != nil {
			return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
		}
		return transition, nil, nil
	}

	finalizer, ok := u.sessionRepo.(model.OneShotSessionRepository)
	if !ok {
		return "", nil, xerrors.Errorf("one-shot supervisor repository is not configured")
	}

	event, err := u.buildBoundaryEvent(
		ctx,
		types.EventKindSessionEnded,
		resolvedClient,
		resolvedAgent,
		resolvedSessionID,
		resolvedWorkspace,
		"one_shot_finalization", "terminal_reason", validatedReason.String(), "summary", summary,
	)
	if err != nil {
		return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
	}
	transition, err := session.FinalizeOneShot(event.CreatedAt(), validatedReason, "")
	if err != nil {
		return "", nil, xerrors.Errorf("failed to finalize one-shot session: %w", err)
	}
	if err := finalizer.SaveOneShotBoundary(ctx, session, event); err != nil {
		if errors.Is(err, model.ErrInvalidSessionState) {
			transition, reconcileErr := u.reconcileOneShotTerminalState(ctx, resolvedSessionID, validatedReason)
			if reconcileErr == nil {
				return transition, nil, nil
			}
			return "", nil, reconcileErr
		}
		return "", nil, xerrors.Errorf("failed to save one-shot finalization: %w", err)
	}
	return transition, event, nil
}

func (u *sessionUsecase) reconcileOneShotTerminalState(ctx context.Context, sessionID types.SessionID, proposed types.TerminalReason) (model.SessionTerminalTransition, error) {
	latest, err := u.sessionRepo.FindByID(ctx, sessionID)
	if err != nil {
		return "", xerrors.Errorf("failed to reconcile one-shot finalization: %w", err)
	}
	session, ok := latest.Value()
	if !ok {
		return "", xerrors.Errorf("one-shot session disappeared during finalization: %w", model.ErrInvalidSessionState)
	}
	if session.RuntimeMode() != types.RuntimeModeOneShot {
		return "", model.ErrInvalidSessionState
	}
	current, terminal := session.TerminalReason().Value()
	if !terminal {
		return "", xerrors.Errorf("one-shot session remained active after terminal conflict: %w", model.ErrInvalidSessionState)
	}
	if current == proposed {
		return model.SessionTerminalTransitionAlreadyApplied, nil
	}
	return "", xerrors.Errorf(
		"session %s terminal reason %q conflicts with proposed reason %q: %w",
		sessionID, current, proposed, model.ErrConflictingTerminalState,
	)
}

func (u *sessionUsecase) StartChild(
	ctx context.Context,
	parent types.SessionID,
	childID types.SessionID,
	agent types.Agent,
	workspace types.Workspace,
	spawnEventID types.EventID,
	kind string,
	startedAt time.Time,
) (*model.Event, error) {
	if u.sessionRepo == nil {
		return nil, xerrors.Errorf("session repository is not configured")
	}

	parentID, err := types.SessionIDFrom(parent.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to start child session: %w", err)
	}
	resolvedChildID, err := types.SessionIDFrom(childID.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to start child session: %w", err)
	}
	if parentID == resolvedChildID {
		return nil, xerrors.Errorf("cannot start child session %s with itself as parent: %w", resolvedChildID, model.ErrInvalidSessionState)
	}
	resolvedAgent, err := types.AgentFrom(agent.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to start child session: %w", err)
	}
	if strings.TrimSpace(kind) == "" {
		return nil, xerrors.Errorf("failed to start child session: subagent kind must not be empty")
	}
	if spawnEventID.String() == "" {
		return nil, xerrors.Errorf("failed to start child session: spawn event ID must not be empty")
	}
	if startedAt.IsZero() {
		startedAt = apptypes.OccurrenceClock(ctx).Now()
	}

	parentResult, err := u.sessionRepo.FindByID(ctx, parentID)
	if err != nil {
		return nil, xerrors.Errorf("failed to find parent session: %w", err)
	}
	parentSession, ok := parentResult.Value()
	if !ok {
		return nil, xerrors.Errorf("parent session not found: %s", parentID)
	}

	spawnOrder, err := u.sessionRepo.NextChildSpawnOrder(ctx, parentID)
	if err != nil {
		return nil, xerrors.Errorf("failed to allocate child spawn order: %w", err)
	}
	event, err := u.buildBoundaryEventAt(
		ctx,
		types.EventKindSessionStarted,
		parentSession.Client(),
		resolvedAgent,
		resolvedChildID,
		workspace,
		startedAt,
		childSessionStartDeliveryFields(parentID, spawnEventID, strings.TrimSpace(kind))...,
	)
	if err != nil {
		return nil, xerrors.Errorf("failed to start child session: %w", err)
	}
	session := model.NewChildSession(parentSession, resolvedChildID, startedAt, resolvedAgent, workspace, spawnEventID, strings.TrimSpace(kind), spawnOrder)
	if err := u.sessionRepo.SaveBoundary(ctx, session, event); err != nil {
		return nil, xerrors.Errorf("failed to save child session start: %w", err)
	}

	return event, nil
}

func (u *sessionUsecase) End(ctx context.Context, client types.Client, agent types.Agent, sessionID types.SessionID, workspace types.Workspace, summary string) (*model.Event, error) {
	if u.sessionRepo == nil {
		return nil, xerrors.Errorf("session repository is not configured")
	}

	resolvedSessionID, err := types.SessionIDFrom(sessionID.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to end session: %w", err)
	}

	existing, err := u.sessionRepo.FindByID(ctx, resolvedSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to find session for end: %w", err)
	}
	existingSession, ok := existing.Value()
	if !ok {
		return nil, xerrors.Errorf("cannot end session %s: %w", resolvedSessionID, model.ErrInvalidSessionState)
	}

	if existingSession.RuntimeMode() == types.RuntimeModeOneShot {
		return nil, model.ErrSupervisorOwnedSession
	}
	resolvedClient, resolvedAgent, resolvedWorkspace := inheritAttribution(client, agent, workspace, existingSession)
	if _, err := types.AgentFrom(resolvedAgent.String()); err != nil {
		return nil, xerrors.Errorf("failed to end session: %w", err)
	}

	event, err := u.buildBoundaryEvent(
		ctx,
		types.EventKindSessionEnded,
		resolvedClient,
		resolvedAgent,
		resolvedSessionID,
		resolvedWorkspace,
		sessionEndDeliveryFields(summary)...,
	)
	if err != nil {
		return nil, xerrors.Errorf("failed to end session: %w", err)
	}

	if err := u.sessionRepo.SaveBoundary(ctx, existingSession, event); err != nil {
		return nil, xerrors.Errorf("failed to save session end: %w", err)
	}
	if err := u.writeEndRefinement(ctx, resolvedSessionID, event.EventID(), summary, "cli:session-end"); err != nil {
		return nil, err
	}

	return event, nil
}

func (u *sessionUsecase) writeEndRefinement(
	ctx context.Context,
	sessionID types.SessionID,
	coversTo types.EventID,
	summary string,
	producedBy string,
) error {
	trimmed := strings.TrimSpace(summary)
	if trimmed == "" || u.refinement == nil {
		return nil
	}
	if _, err := u.refinement.Refine(ctx, SessionRefineInput{
		SessionID:  sessionID,
		CoversTo:   coversTo,
		Summary:    trimmed,
		ProducedBy: producedBy,
		Degraded:   false,
	}); err != nil {
		return xerrors.Errorf("failed to record session refinement: %w", err)
	}
	return nil
}

func (u *sessionUsecase) Label(ctx context.Context, sessionID types.SessionID, label string) error {
	trimmedSessionID := strings.TrimSpace(sessionID.String())
	if trimmedSessionID == "" {
		return xerrors.Errorf("session ID must not be empty")
	}

	resolvedSessionID, err := types.SessionIDFrom(trimmedSessionID)
	if err != nil {
		return xerrors.Errorf("failed to resolve session ID: %w", err)
	}

	result, err := u.sessionRepo.FindByID(ctx, resolvedSessionID)
	if err != nil {
		return xerrors.Errorf("failed to find session: %w", err)
	}
	if _, ok := result.Value(); !ok {
		return xerrors.Errorf("session not found: %s", resolvedSessionID)
	}

	session, _ := result.Value()
	session.SetLabel(label)

	if err := u.sessionRepo.Save(ctx, session); err != nil {
		return xerrors.Errorf("failed to save session with label: %w", err)
	}

	return nil
}

func (u *sessionUsecase) SetModelIfEmpty(ctx context.Context, sessionID types.SessionID, modelName string) (bool, error) {
	trimmedSessionID := strings.TrimSpace(sessionID.String())
	if trimmedSessionID == "" {
		return false, xerrors.Errorf("session ID must not be empty")
	}
	if strings.TrimSpace(modelName) == "" {
		return false, nil
	}
	if u.sessionRepo == nil {
		return false, xerrors.Errorf("session repository is not configured")
	}
	resolvedSessionID, err := types.SessionIDFrom(trimmedSessionID)
	if err != nil {
		return false, xerrors.Errorf("failed to resolve session ID: %w", err)
	}
	updated, err := u.sessionRepo.UpdateModelIfEmpty(ctx, resolvedSessionID, modelName)
	if err != nil {
		return false, xerrors.Errorf("failed to update session model: %w", err)
	}
	return updated, nil
}

func (u *sessionUsecase) List(ctx context.Context, criteria apptypes.SessionListCriteria) ([]apptypes.SessionSummary, error) {
	if criteria.Limit() <= 0 {
		return nil, xerrors.Errorf("limit must be greater than or equal to 1")
	}
	if criteria.Offset() < 0 {
		return nil, xerrors.Errorf("offset must be greater than or equal to 0")
	}

	summaries, err := u.sessionQuery.ListSummaries(ctx, criteria.Limit(), criteria.Offset(), criteria.SessionID(), criteria.Workspace(), criteria.Client(), criteria.Agent(), criteria.Label(), false, criteria.From(), criteria.To())
	if err != nil {
		return nil, xerrors.Errorf("failed to list sessions: %w", err)
	}
	return summaries, nil
}

func (u *sessionUsecase) FindEndedSessionIDs(ctx context.Context, sessionIDs []types.SessionID) (map[types.SessionID]struct{}, error) {
	if u.sessionRepo == nil {
		return nil, xerrors.Errorf("session repository is not configured")
	}
	ended, err := u.sessionRepo.FindEndedSessionIDs(ctx, sessionIDs)
	if err != nil {
		return nil, xerrors.Errorf("failed to find ended sessions: %w", err)
	}
	return ended, nil
}

func (u *sessionUsecase) Tree(ctx context.Context, workspace types.Workspace, rootSessionID types.SessionID, limit int) ([]apptypes.SessionSummary, error) {
	if limit <= 0 {
		return nil, xerrors.Errorf("limit must be greater than or equal to 1")
	}
	trimmedRootID := strings.TrimSpace(rootSessionID.String())
	if trimmedRootID != "" {
		resolvedRootID, err := types.SessionIDFrom(trimmedRootID)
		if err != nil {
			return nil, xerrors.Errorf("failed to resolve root session ID: %w", err)
		}
		rootSessionID = resolvedRootID
	}

	summaries, err := u.sessionQuery.ListTreeSummaries(ctx, limit, workspace, rootSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to list sessions for tree: %w", err)
	}
	return summaries, nil
}

func (u *sessionUsecase) Lineage(ctx context.Context, sessionID types.SessionID) ([]apptypes.SessionSummary, error) {
	trimmedSessionID := strings.TrimSpace(sessionID.String())
	if trimmedSessionID == "" {
		return nil, xerrors.Errorf("session ID must not be empty")
	}
	resolvedSessionID, err := types.SessionIDFrom(trimmedSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to resolve session ID: %w", err)
	}

	summaries, err := u.sessionQuery.LineageOf(ctx, resolvedSessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to get session lineage: %w", err)
	}
	return summaries, nil
}

func (u *sessionUsecase) Active(ctx context.Context, criteria apptypes.SessionLookupCriteria) (types.Optional[*model.Event], error) {
	result, err := u.sessionQuery.FindLatest(ctx, criteria.Client(), criteria.Agent(), criteria.Workspace(), false)
	if err != nil {
		return types.None[*model.Event](), xerrors.Errorf("failed to find active session: %w", err)
	}
	return result, nil
}

func (u *sessionUsecase) Latest(ctx context.Context, criteria apptypes.SessionLookupCriteria) (types.Optional[*model.Event], error) {
	result, err := u.sessionQuery.FindLatest(ctx, criteria.Client(), criteria.Agent(), criteria.Workspace(), false)
	if err != nil {
		return types.None[*model.Event](), xerrors.Errorf("failed to find latest session: %w", err)
	}
	return result, nil
}

func (u *sessionUsecase) Handoff(ctx context.Context, sessionID types.SessionID, workspace types.Workspace, recent int) (types.Optional[apptypes.HandoffSummary], error) {
	builder, err := newContextPackBuilder(u.sessionQuery, u.eventQuery, nil)
	if err != nil {
		return types.None[apptypes.HandoffSummary](), xerrors.Errorf("failed to initialize handoff context builder: %w", err)
	}

	result, err := builder.Build(ctx, apptypes.NewContextPackCriteriaBuilder().
		SessionID(sessionID).
		Workspace(workspace).
		RecentCommandsLimit(recent).
		MemoryLimit(0).
		Build())
	if err != nil {
		return types.None[apptypes.HandoffSummary](), xerrors.Errorf("failed to build handoff context pack: %w", err)
	}
	if _, ok := result.Value(); !ok {
		return types.None[apptypes.HandoffSummary](), nil
	}

	pack, _ := result.Value()
	return types.Some(apptypes.HandoffSummaryFromContextPack(pack)), nil
}

// resolveSessionStartID returns the session ID for a session start, generating
// a new one when the caller passed an empty value. The boolean return reports
// whether the ID was generated (true) or supplied by the caller (false).
func (u *sessionUsecase) resolveSessionStartID(sessionID types.SessionID) (types.SessionID, bool, error) {
	trimmedValue := strings.TrimSpace(sessionID.String())
	if trimmedValue == "" {
		generated, err := newSessionID()
		if err != nil {
			return types.SessionID(""), false, xerrors.Errorf("failed to generate session ID: %w", err)
		}
		return generated, true, nil
	}

	resolved, err := types.SessionIDFrom(trimmedValue)
	if err != nil {
		return types.SessionID(""), false, xerrors.Errorf("failed to convert session ID: %w", err)
	}
	return resolved, false, nil
}

func resolveOptionalParentSessionID(parentSessionID types.SessionID) (types.SessionID, error) {
	trimmedValue := strings.TrimSpace(parentSessionID.String())
	if trimmedValue == "" {
		return types.SessionID(""), nil
	}
	resolved, err := types.SessionIDFrom(trimmedValue)
	if err != nil {
		return types.SessionID(""), xerrors.Errorf("failed to convert parent session ID: %w", err)
	}
	return resolved, nil
}

// buildBoundaryEvent constructs the session start/end event.
func (u *sessionUsecase) buildBoundaryEvent(
	ctx context.Context,
	kind types.EventKind,
	client types.Client,
	agent types.Agent,
	sessionID types.SessionID,
	workspace types.Workspace,
	semanticFields ...string,
) (*model.Event, error) {
	eventID, err := newEventID()
	if err != nil {
		return nil, xerrors.Errorf("failed to generate event ID: %w", err)
	}
	event, err := model.NewEventWithClock(eventID, kind, client, agent, sessionID, workspace, sessionBoundaryBody(kind), apptypes.OccurrenceClock(ctx))
	if err != nil {
		return nil, xerrors.Errorf("failed to build session boundary event: %w", err)
	}
	event.SetSourceHook(apptypes.SourceHookFromContext(ctx))
	if err := attachHookDelivery(ctx, event, semanticFields...); err != nil {
		return nil, err
	}
	return event, nil
}

func (u *sessionUsecase) buildBoundaryEventAt(
	ctx context.Context,
	kind types.EventKind,
	client types.Client,
	agent types.Agent,
	sessionID types.SessionID,
	workspace types.Workspace,
	createdAt time.Time,
	semanticFields ...string,
) (*model.Event, error) {
	eventID, err := newEventID()
	if err != nil {
		return nil, xerrors.Errorf("failed to generate event ID: %w", err)
	}
	event := model.EventOf(eventID, kind, client, agent, sessionID, workspace, sessionBoundaryBody(kind), createdAt)
	event.SetSourceHook(apptypes.SourceHookFromContext(ctx))
	if err := attachHookDelivery(ctx, event, semanticFields...); err != nil {
		return nil, err
	}
	return event, nil
}

func sessionStartDeliveryFields(parentSessionID types.SessionID) []string {
	return []string{"session_start", "parent_session_id", parentSessionID.String()}
}

func childSessionStartDeliveryFields(parentSessionID types.SessionID, spawnEventID types.EventID, kind string) []string {
	return []string{
		"child_session_start",
		"parent_session_id", parentSessionID.String(),
		"spawn_event_id", spawnEventID.String(),
		"subagent_kind", kind,
	}
}

func sessionEndDeliveryFields(summary string) []string {
	return []string{"session_end", "summary", summary}
}

// inheritAttribution fills empty caller-provided fields from the stored
// session aggregate. Explicit caller values always win over the stored
// aggregate.
func inheritAttribution(
	client types.Client,
	agent types.Agent,
	workspace types.Workspace,
	stored *model.Session,
) (types.Client, types.Agent, types.Workspace) {
	resolvedClient := types.Client(strings.TrimSpace(client.String()))
	resolvedAgent := types.Agent(strings.TrimSpace(agent.String()))
	resolvedWorkspace := types.Workspace(strings.TrimSpace(workspace.String()))

	if resolvedClient.String() == "" {
		resolvedClient = stored.Client()
	}
	if resolvedAgent.String() == "" {
		resolvedAgent = stored.Agent()
	}
	if resolvedWorkspace.String() == "" {
		resolvedWorkspace = stored.Workspace()
	}
	return resolvedClient, resolvedAgent, resolvedWorkspace
}

func sessionBoundaryBody(eventKind types.EventKind) string {
	switch eventKind {
	case types.EventKindSessionStarted:
		return "session started"
	case types.EventKindSessionEnded:
		return "session ended"
	default:
		return "session boundary"
	}
}

// CaptureOneShotStart returns the authoritative acquired boundary for nested
// host capture without interpreting host attribution as registration metadata.
func (u *sessionUsecase) CaptureOneShotStart(ctx context.Context, sessionID, parentSessionID types.SessionID) (*model.Event, error) {
	if u.sessionRepo == nil || u.eventQuery == nil {
		return nil, xerrors.Errorf("one-shot capture binding lookup is not configured")
	}
	stored, err := u.sessionRepo.FindByID(ctx, sessionID)
	if err != nil {
		return nil, xerrors.Errorf("failed to inspect one-shot capture binding: %w", err)
	}
	session, present := stored.Value()
	if !present || session.RuntimeMode() != types.RuntimeModeOneShot || session.ParentSessionID() != parentSessionID {
		return nil, xerrors.Errorf("nested capture does not match an acquired one-shot binding: %w", model.ErrInvalidSessionState)
	}
	starts, err := u.eventQuery.ListRecent(ctx, 2, 0, types.EventKindSessionStarted, session.Client(), session.Agent(), sessionID, session.Workspace(), false, time.Time{}, time.Time{}, "")
	if err != nil {
		return nil, xerrors.Errorf("failed to retrieve acquired one-shot start: %w", err)
	}
	if len(starts) != 1 || starts[0] == nil {
		return nil, xerrors.Errorf("acquired one-shot start boundary is missing or ambiguous: %w", model.ErrInvalidSessionState)
	}
	return starts[0], nil
}

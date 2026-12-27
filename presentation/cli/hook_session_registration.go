package cli

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// hookSessionSourceCompact is the SessionStart source hosts report after they
// compacted the context of a session that was already running.
const hookSessionSourceCompact = "compact"

// isHookCompactSessionStart reports whether a SessionStart payload continues a
// running session instead of registering a new one.
func isHookCompactSessionStart(payload []byte) bool {
	return strings.TrimSpace(hookPayloadString(payload, "source", "")) == hookSessionSourceCompact
}

// isHookSubagentCompactSessionStart reports whether the compacted context
// belongs to a subagent. Such a payload names the root in session_id and the
// subagent only in agent_id.
func isHookSubagentCompactSessionStart(payload []byte) bool {
	return isHookCompactSessionStart(payload) &&
		strings.TrimSpace(hookPayloadString(payload, "agent_id", "")) != ""
}

// continueHookSubagentSession keeps the compacting subagent's child session
// alive. The child was registered by SubagentStart, so there is nothing to
// record, and the root's identity and active-subagent state must stay as they
// are because the root and its other subagents are still running.
func (c *RootCLI) continueHookSubagentSession(payload []byte, client string) error {
	rootSessionID, err := resolveHookParentSessionID(payload, client)
	if err != nil {
		return err
	}
	toolUseID := "agent-" + strings.TrimSpace(hookPayloadString(payload, "agent_id", ""))
	active, err := findHookActiveSubagentStateForTool(client, rootSessionID, toolUseID)
	if err != nil {
		return err
	}
	if active.ChildSessionID == "" {
		slog.Debug("compacting subagent has no active child session", "client", client, "session_id", rootSessionID)
		return nil
	}
	c.maintainHookActivityLeases(active.ChildSessionID)
	return nil
}

// registerHookSession records the start boundary of a session that is not a
// continuation and returns the registered session ID.
func (c *RootCLI) registerHookSession(
	ctx context.Context,
	payload []byte,
	client string,
	agent types.Agent,
	sessionID types.SessionID,
	workspace types.Workspace,
	runtimeMode types.RuntimeMode,
) (types.SessionID, error) {
	parentSessionID := types.SessionID(strings.TrimSpace(os.Getenv("TRACEARY_PARENT_SESSION_ID")))
	if parentSessionID == "" && runtimeMode != types.RuntimeModeOneShot {
		inferredParentSessionID, err := c.inferHookParentSessionID(ctx, payload, client, agent, workspace)
		if err != nil {
			return "", err
		}
		parentSessionID = inferredParentSessionID
	}
	var event *model.Event
	var err error
	if runtimeMode == types.RuntimeModeOneShot {
		capture, ok := c.session.(usecase.OneShotCaptureUsecase)
		if !ok {
			return "", xerrors.Errorf("one-shot capture binding lookup is not configured")
		}
		event, err = capture.CaptureOneShotStart(ctx, sessionID, parentSessionID)
	} else {
		event, err = c.session.Start(ctx, types.Client("hook"), agent, sessionID, workspace, parentSessionID)
	}
	if err != nil {
		return "", xerrors.Errorf("failed to record hook session start: %w", err)
	}
	return event.SessionID(), nil
}

// isRecordedHookSession reports whether sessionID is already registered, so a
// compact can continue it under its recorded identity.
func (c *RootCLI) isRecordedHookSession(ctx context.Context, sessionID types.SessionID) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	summaries, err := c.session.List(ctx, apptypes.NewSessionListCriteriaBuilder(1).
		SessionID(sessionID).
		Build())
	if err != nil {
		return false, xerrors.Errorf("failed to look up the compacted session: %w", err)
	}
	return len(summaries) == 1, nil
}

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

// hookSessionSourceResume is the SessionStart source hosts report when a session
// is reopened, possibly from another working directory.
const hookSessionSourceResume = "resume"

func isHookResumeSessionStart(payload []byte) bool {
	return strings.TrimSpace(hookPayloadString(payload, "source", "")) == hookSessionSourceResume
}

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

// resolveHookCompactingSubagent returns the child session of the subagent named
// by agent_id, or no session when that subagent cannot be identified. Hosts
// without a verified link fall back to the root's sole active child.
func resolveHookCompactingSubagent(payload []byte, client string) (types.SessionID, error) {
	rootSessionID, err := resolveHookParentSessionID(payload, client)
	if err != nil || rootSessionID == "" {
		return "", err
	}
	if client == claudeHookClient {
		return findClaudeSubagentSession(payload, rootSessionID)
	}
	active, err := findHookActiveSubagentStateForTool(client, rootSessionID, "agent-"+hookClaudeSubagentID(payload))
	if err != nil || active.ChildSessionID != "" {
		return active.ChildSessionID, err
	}
	descendants, err := readHookActiveSubagentDescendants(client, rootSessionID, 0)
	if err != nil || len(descendants) != 1 {
		return "", err
	}
	return descendants[0], nil
}

func readHookActiveSubagentDescendants(client string, parentSessionID types.SessionID, depth int) ([]types.SessionID, error) {
	if depth >= 32 || parentSessionID == "" {
		return nil, nil
	}
	children, err := readHookActiveSubagentChildren(client, parentSessionID)
	if err != nil {
		return nil, err
	}
	descendants := make([]types.SessionID, 0, len(children))
	for _, child := range children {
		nested, err := readHookActiveSubagentDescendants(client, child, depth+1)
		if err != nil {
			return nil, err
		}
		descendants = append(append(descendants, child), nested...)
	}
	return descendants, nil
}

// resolveHookCompactSessionID returns the session whose context is compacted.
// Claude names a compacting subagent in agent_id and omits it for the root, so
// a surviving subagent must neither receive the root's digest nor stand in for
// the root. An unidentifiable subagent yields no session.
// Other hosts do not make that distinction and keep the shared attribution.
func resolveHookCompactSessionID(ctx context.Context, payload []byte, client string) (types.SessionID, error) {
	if client != "claude" {
		return resolveHookSessionID(ctx, payload, client)
	}
	if strings.TrimSpace(hookPayloadString(payload, "agent_id", "")) == "" {
		return resolveHookParentSessionID(payload, client)
	}
	return resolveHookCompactingSubagent(payload, client)
}

// continueHookSubagentSession keeps the compacting subagent's child session
// alive. The child was registered by SubagentStart, so there is nothing to
// record, and the root's identity and running subagents must stay as they are.
func (c *RootCLI) continueHookSubagentSession(payload []byte, client string) error {
	childSessionID, err := resolveHookCompactingSubagent(payload, client)
	if err != nil {
		return err
	}
	if childSessionID == "" {
		slog.Debug("compacting subagent has no identifiable child session", "client", client)
		return nil
	}
	c.maintainHookActivityLeases(childSessionID)
	return nil
}

// ownsHookProcessState reports whether a session start may set the per-process
// session and workspace. A live delivery describes the process it runs in. A
// replayed one can belong to another session, so it must not take over a process
// that already has one. A process without a session accepts only the start of a
// session that is not registered yet, so call this before registering it.
func (c *RootCLI) ownsHookProcessState(ctx context.Context, client string, sessionID types.SessionID) (bool, error) {
	if !isHookSpoolReplay(ctx) {
		return true, nil
	}
	current, err := readHookSessionState(client)
	if err != nil {
		return false, err
	}
	if current != "" {
		return current == sessionID, nil
	}
	recorded, err := c.isRecordedHookSession(ctx, sessionID)
	return !recorded, err
}

// releaseHookProcessState clears the per-process session and workspace when a
// session ends. The replayed end of another session leaves them in place.
func releaseHookProcessState(ctx context.Context, client string, sessionID types.SessionID) error {
	if isHookSpoolReplay(ctx) {
		current, err := readHookSessionState(client)
		if err != nil {
			return err
		}
		if current != sessionID {
			return nil
		}
	}
	if err := clearHookSessionState(client); err != nil {
		return err
	}
	return clearHookWorkspaceState(client)
}

func syncHookWorkspaceState(client string, workspace types.Workspace) error {
	if workspace == "" {
		return clearHookWorkspaceState(client)
	}
	return writeHookWorkspaceState(client, workspace)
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
// compact or resume can continue it under its recorded identity.
func (c *RootCLI) isRecordedHookSession(ctx context.Context, sessionID types.SessionID) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	summaries, err := c.session.List(ctx, apptypes.NewSessionListCriteriaBuilder(1).
		SessionID(sessionID).
		Build())
	if err != nil {
		return false, xerrors.Errorf("failed to look up the continued session: %w", err)
	}
	return len(summaries) == 1, nil
}

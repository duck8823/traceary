package cli

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/duck8823/traceary/domain/types"
)

const claudeHookClient = "claude"

// hookClaudeSubagentID returns the agent_id Claude Code adds to hooks that fire
// inside a subagent. The main session omits it, so an empty result means the
// event belongs to the root.
func hookClaudeSubagentID(payload []byte) string {
	return strings.TrimSpace(hookPayloadString(payload, "agent_id", ""))
}

// resolveClaudeHookSessionID attributes an event to its sender. A subagent that
// is active, or whose stop never arrived, must not receive the root's events.
func resolveClaudeHookSessionID(payload []byte, rootSessionID types.SessionID) (types.SessionID, error) {
	if hookClaudeSubagentID(payload) == "" {
		return rootSessionID, nil
	}
	childSessionID, err := findClaudeSubagentSession(payload, rootSessionID)
	if err != nil || childSessionID != "" {
		return childSessionID, err
	}
	return synthesizeHookChildSessionID(rootSessionID, resolveClaudeSubagentKey(payload)), nil
}

// findClaudeSubagentSession returns the child session of the subagent that sent
// the payload, or an empty ID when nothing links the subagent to a registered
// child. Other running subagents are never used as a guess.
func findClaudeSubagentSession(payload []byte, rootSessionID types.SessionID) (types.SessionID, error) {
	key := resolveClaudeSubagentKey(payload)
	active, err := findHookActiveSubagentStateForTool(claudeHookClient, rootSessionID, key)
	if err != nil || active.ChildSessionID != "" {
		return active.ChildSessionID, err
	}
	if readClaudeSubagentToolUseID(payload) == "" {
		return "", nil
	}
	// The child ID derives from the tool use ID, so it stays known after the
	// marker expired or was cleared.
	return synthesizeHookChildSessionID(rootSessionID, key), nil
}

// resolveClaudeSubagentKey returns the identity a subagent's child session is
// registered under. PreToolUse only knows tool_use_id and later hooks only know
// agent_id; the host metadata links the two. Agents without a tool use, such as
// workflow agents, are known by agent_id alone.
func resolveClaudeSubagentKey(payload []byte) string {
	if toolUseID := readClaudeSubagentToolUseID(payload); toolUseID != "" {
		return toolUseID
	}
	return "agent-" + hookClaudeSubagentID(payload)
}

// readClaudeSubagentToolUseID reads the tool use that started the subagent from
// agent-<id>.meta.json, which Claude Code writes next to the subagent transcript
// when the subagent starts. Missing or unreadable metadata yields an empty ID.
func readClaudeSubagentToolUseID(payload []byte) string {
	path := claudeSubagentMetadataPath(payload)
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		slog.Debug("claude subagent metadata is not available", "error", err)
		return ""
	}
	var metadata struct {
		ToolUseID string `json:"toolUseId"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		slog.Debug("claude subagent metadata cannot be decoded", "error", err)
		return ""
	}
	return strings.TrimSpace(metadata.ToolUseID)
}

// isClaudeInternalAgentStop reports a stop of an agent Claude Code runs for
// itself, such as for prompt suggestions. The host names no type for it and
// links it to no tool use, so its missing start was not a missed one.
func isClaudeInternalAgentStop(payload []byte) bool {
	return hookClaudeSubagentID(payload) != "" &&
		strings.TrimSpace(hookPayloadString(payload, "agent_type", "")) == "" &&
		strings.TrimSpace(hookPayloadString(payload, "subagent_type", "")) == "" &&
		strings.TrimSpace(hookPayloadString(payload, "tool_use_id", "")) == "" &&
		readClaudeSubagentToolUseID(payload) == ""
}

func claudeSubagentMetadataPath(payload []byte) string {
	const transcriptExt = ".jsonl"
	if own := strings.TrimSpace(hookPayloadString(payload, "agent_transcript_path", "")); strings.HasSuffix(own, transcriptExt) {
		return strings.TrimSuffix(own, transcriptExt) + ".meta.json"
	}
	agentID := hookClaudeSubagentID(payload)
	root := strings.TrimSpace(hookPayloadString(payload, "transcript_path", ""))
	if agentID == "" || filepath.Base(agentID) != agentID || !strings.HasSuffix(root, transcriptExt) {
		return ""
	}
	return filepath.Join(strings.TrimSuffix(root, transcriptExt), "subagents", "agent-"+agentID+".meta.json")
}

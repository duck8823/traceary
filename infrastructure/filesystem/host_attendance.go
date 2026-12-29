package filesystem

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
)

const (
	claudeEntrypointEnv = "CLAUDE_CODE_ENTRYPOINT"
	// claudeSDKEntrypointPrefix covers `claude -p` and the Agent SDK.
	claudeSDKEntrypointPrefix = "sdk"
	// codexThreadEnv names the Codex session that runs this command.
	codexThreadEnv = "CODEX_THREAD_ID"
)

type hostAttendance struct {
	codex *codexUsageSource
}

// NewHostAttendance reads the host signals that say nobody can answer. They are
// observed host details, not documented contracts, so anything unknown counts
// as attended.
func NewHostAttendance() usecase.HostAttendance {
	return newHostAttendanceWithHomeDir(osUserHomeDir)
}

func newHostAttendanceWithHomeDir(userHomeDir func() (string, error)) *hostAttendance {
	return &hostAttendance{codex: newCodexUsageSourceWithHomeDir(userHomeDir)}
}

// IsUnattended reports a clear unattended signal for the session, or for the
// Codex session this command runs in: a headless run must not act for a user
// by naming someone else's session.
func (h *hostAttendance) IsUnattended(_ context.Context, sessionID types.SessionID) bool {
	if strings.HasPrefix(strings.TrimSpace(os.Getenv(claudeEntrypointEnv)), claudeSDKEntrypointPrefix) {
		return true
	}
	named, running := sessionID.String(), strings.TrimSpace(os.Getenv(codexThreadEnv))
	return h.isUnattendedCodexRollout(named) || (running != named && h.isUnattendedCodexRollout(running))
}

func (h *hostAttendance) isUnattendedCodexRollout(sessionID string) bool {
	if sessionID == "" || filepath.Base(sessionID) != sessionID {
		return false
	}
	root, err := h.codex.resolveSessionsRoot()
	if err != nil {
		slog.Debug("codex sessions not found", "error", err)
		return false
	}
	rollouts, err := findCodexRollouts(root, sessionID)
	if err != nil {
		slog.Debug("codex sessions not listed", "error", err)
		return false
	}
	for _, rollout := range rollouts {
		source, err := readCodexSessionSource(rollout)
		if err != nil {
			// Another rollout of the same session may still be readable.
			slog.Debug("codex session source not read", "error", err)
			continue
		}
		if isUnattendedCodexSource(source) {
			return true
		}
	}
	return false
}

// readCodexSessionSource reads session_meta.source from the first rollout line.
func readCodexSessionSource(path string) (json.RawMessage, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, xerrors.Errorf("failed to inspect Codex rollout: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, xerrors.Errorf("codex rollout is not a regular file")
	}
	file, err := os.Open(path) // #nosec G304 -- the path was listed under the Codex sessions root.
	if err != nil {
		return nil, xerrors.Errorf("failed to open Codex rollout: %w", err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			slog.Debug("failed to close resource", "error", err)
		}
	}()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), defaultCodexUsageMaxLineBytes)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return nil, xerrors.Errorf("failed to read Codex rollout: %w", err)
		}
		return nil, nil
	}
	var line struct {
		Type    string `json:"type"`
		Payload struct {
			Source json.RawMessage `json:"source"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
		return nil, xerrors.Errorf("failed to parse Codex session meta: %w", err)
	}
	if line.Type != "session_meta" {
		return nil, nil
	}
	return line.Payload.Source, nil
}

// isUnattendedCodexSource recognizes "exec" and {"subagent": ...}.
func isUnattendedCodexSource(source json.RawMessage) bool {
	var name string
	if err := json.Unmarshal(source, &name); err == nil {
		return name == "exec"
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(source, &object); err != nil {
		return false
	}
	_, subagent := object["subagent"]
	return subagent
}

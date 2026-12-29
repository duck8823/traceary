package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
)

// newHookAntigravityCommand wires the hidden Antigravity hook runtime
// entrypoints. Antigravity's hook payloads use camelCase fields
// (conversationId, workspacePaths, transcriptPath, toolCall.*, stepIdx) that
// differ from the snake_case fields the shared runtime resolves, so each
// subcommand normalizes the payload into the internal shape before reusing the
// shared session / audit / transcript logic. Each subcommand also writes the
// JSON output contract Antigravity expects on stdout.
func (c *RootCLI) newHookAntigravityCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "antigravity <pre-invocation|pre-tool-use|post-tool-use|stop>",
		Short:  "Runtime entrypoints for Antigravity hooks",
		Hidden: true,
	}
	cmd.AddCommand(c.newHookAntigravityEventCommand("pre-invocation", c.runHookAntigravityPreInvocation))
	cmd.AddCommand(c.newHookAntigravityEventCommand("pre-tool-use", c.runHookAntigravityPreToolUse))
	cmd.AddCommand(c.newHookAntigravityEventCommand("post-tool-use", c.runHookAntigravityPostToolUse))
	cmd.AddCommand(c.newHookAntigravityEventCommand("stop", c.runHookAntigravityStop))
	cmd.AddCommand(c.newHookAntigravityStatuslineCommand())

	return cmd
}

func (c *RootCLI) newHookAntigravityStatuslineCommand() *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:    "statusline",
		Short:  "Record body-free Antigravity status-line usage",
		Hidden: true,
		Args:   noArgsLocalized(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runHookBestEffort("antigravity statusline", func() error {
				return c.runHookAntigravityStatusline(cmd.Context(), cmd.InOrStdin(), dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	return cmd
}

func (c *RootCLI) runHookAntigravityStatusline(
	ctx context.Context,
	input io.Reader,
	dbPath string,
) error {
	ctx = withHookSpoolReceipt(ctx, input)
	if c.storeManagement == nil || c.antigravityUsage == nil {
		return xerrors.Errorf("Antigravity usage capture dependencies are not configured")
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}
	if _, err := c.antigravityUsage.CaptureStatus(ctx, input); err != nil {
		return xerrors.Errorf("failed to capture Antigravity status-line usage: %w", err)
	}
	return nil
}

func (c *RootCLI) newHookAntigravityEventCommand(
	event string,
	run func(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error,
) *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    event,
		Short:  "Record Antigravity " + event + " hook events",
		Hidden: true,
		Args:   noArgsLocalized(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runHookDurably(cmd.Context(), "antigravity "+event, hookInvocationSpec{Command: "antigravity", Client: antigravityHookClient, Action: event, DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return run(cmd.Context(), cmd.OutOrStdout(), input, dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

// antigravityHookClient is the canonical client name used for Antigravity hook
// state files and recorded events.
const antigravityHookClient = "antigravity"

// runHookAntigravityPreInvocation starts or refreshes a Traceary session keyed
// by conversationId. PreInvocation fires before every model call, so this is
// idempotent: an existing session is treated as already started. Wake
// summaries are returned as a transient system message at most once per
// conversation.
func (c *RootCLI) runHookAntigravityPreInvocation(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	response := map[string]any{}
	defer func() { _ = writeAntigravityJSON(output, response) }()

	if c.storeManagement == nil || c.session == nil {
		return nil
	}
	ctx = apptypes.WithSourceHook(ctx, "pre_invocation")

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	sessionID := types.SessionID(strings.TrimSpace(hookPayloadString(payload, "conversationId", "")))
	if sessionID == "" {
		return nil
	}
	// Register activity before database work and GC lease competition. Routing
	// state is long-lived for Antigravity, so a separate short lease is the
	// source of truth for automatic-GC protection.
	if err := recordHookSessionActivity(sessionID); err != nil {
		slog.Debug("antigravity session activity registration failed", "error", err)
	}

	// Idempotent: if the persisted hook state already points at this
	// conversation, the session is started — just refresh workspace state.
	existingState, err := readHookSessionState(antigravityHookClient)
	if err != nil {
		return err
	}

	normalized := normalizeAntigravityPayload(antigravityNormalizeOptions{
		sessionID: sessionID.String(),
		cwd:       antigravityWorkspaceCwd(payload),
		eventID:   "conversation:" + sessionID.String(),
	})
	ctx = withResolvedHookDelivery(ctx, normalized, "antigravity")

	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}

	workspace, err := resolveHookWorkspace(ctx, normalized, antigravityHookClient, existingState == sessionID)
	if err != nil {
		return err
	}
	agent, err := types.AgentFrom(antigravityHookClient)
	if err != nil {
		return xerrors.Errorf("failed to resolve antigravity agent: %w", err)
	}

	// Always pass a re-fire through the delivery ledger. Besides suppressing
	// the boundary event, this lets a changed cwd become one supplemental
	// observation without changing the session's canonical workspace.
	if _, err := c.session.Start(ctx, types.Client("hook"), agent, sessionID, workspace, ""); err != nil {
		// A pre-v0.30 session has no delivery ledger row. Keep the historical
		// invalid-state compatibility path so upgrading cannot break its next
		// PreInvocation.
		return xerrors.Errorf("failed to register Antigravity grouping: %w", err)
	}
	ownsProcessState, err := ownsHookProcessState(ctx, antigravityHookClient, sessionID, false)
	if err != nil {
		return err
	}
	if ownsProcessState && existingState != sessionID {
		if err := writeHookSessionState(antigravityHookClient, sessionID); err != nil {
			return err
		}
	}
	if err := clearHookSessionEndMarker(antigravityHookClient, sessionID); err != nil {
		return err
	}

	canonicalWorkspace, err := c.canonicalHookSessionWorkspace(ctx, sessionID, workspace)
	if err != nil {
		return err
	}
	if ownsProcessState && canonicalWorkspace != "" {
		if err := writeHookWorkspaceState(antigravityHookClient, canonicalWorkspace); err != nil {
			return err
		}
	}
	c.maintainHookActivityLeases(sessionID)
	if output == nil {
		return nil
	}
	var wakeText string
	c.injectWakeSummaries(ctx, antigravityHookClient, sessionID, workspace, resolvedDBPath, func(text string) error {
		wakeText = text
		return nil
	})
	if wakeText != "" {
		response["injectSteps"] = []map[string]any{{"ephemeralMessage": wakeText}}
	}
	return nil
}

// runHookAntigravityPreToolUse persists the proposed run_command details keyed
// by conversationId + stepIdx so PostToolUse — which carries no command args —
// can pair them when recording the audit. It never blocks: output is always
// {"decision":"allow"}.
func (c *RootCLI) runHookAntigravityPreToolUse(_ context.Context, output io.Writer, input io.Reader, _ string) error {
	defer func() { _ = writeAntigravityJSON(output, map[string]any{"decision": "allow"}) }()

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	toolName := strings.TrimSpace(hookPayloadString(payload, "toolCall.name", ""))
	if toolName != "run_command" {
		return nil
	}
	conversationID := strings.TrimSpace(hookPayloadString(payload, "conversationId", ""))
	stepIdx := strings.TrimSpace(hookPayloadString(payload, "stepIdx", ""))
	command := hookPayloadString(payload, "toolCall.args.CommandLine", "")
	if conversationID == "" || stepIdx == "" || strings.TrimSpace(command) == "" {
		return nil
	}
	cwd := hookPayloadString(payload, "toolCall.args.Cwd", "")
	return writeAntigravityPendingCommand(conversationID, stepIdx, antigravityPendingCommand{Command: command, Cwd: cwd})
}

// runHookAntigravityPostToolUse pairs the PostToolUse step with the command
// persisted by PreToolUse and records a command audit. It fails soft and emits
// {} when no pending command is available (e.g. a non-run_command tool, or a
// PostToolUse without a matching PreToolUse).
func (c *RootCLI) runHookAntigravityPostToolUse(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	defer func() { _ = writeAntigravityJSON(output, map[string]any{}) }()

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	conversationID := strings.TrimSpace(hookPayloadString(payload, "conversationId", ""))
	stepIdx := strings.TrimSpace(hookPayloadString(payload, "stepIdx", ""))
	if conversationID == "" || stepIdx == "" {
		return nil
	}
	pending, ok, err := readAntigravityPendingCommand(conversationID, stepIdx)
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(pending.Command) == "" {
		return nil
	}
	// Pair the persisted command with the PostToolUse error/cwd and reuse the
	// shared audit path through a normalized snake_case payload.
	normalized := normalizeAntigravityPayload(antigravityNormalizeOptions{
		sessionID:   conversationID,
		cwd:         firstNonEmpty(pending.Cwd, antigravityWorkspaceCwd(payload)),
		toolUseID:   "step:" + stepIdx,
		toolName:    "run_command",
		toolCommand: pending.Command,
		errMessage:  hookPayloadString(payload, "error", ""),
	})
	if err := c.runHookAudit(ctx, bytes.NewReader(normalized), antigravityHookClient, dbPath); err != nil {
		return err
	}
	return clearAntigravityPendingCommand(conversationID, stepIdx)
}

// runHookAntigravityStop records the final assistant turn (best effort, from
// transcriptPath) and a turn boundary. Like Codex, Antigravity's Stop is a
// per-execution boundary rather than a hard session end, so the session row is
// kept open (memory auto-extract still fires). Output keeps the agent stopped
// with {"decision":""}.
func (c *RootCLI) runHookAntigravityStop(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	envelope := map[string]any{"decision": ""}
	defer func() { _ = writeAntigravityJSON(output, envelope) }()

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	sessionID := strings.TrimSpace(hookPayloadString(payload, "conversationId", ""))
	transcriptPath := hookPayloadString(payload, "transcriptPath", "")
	turn, turnState := readLastAntigravityCompletedTurn(transcriptPath)
	normalized := normalizeAntigravityPayload(antigravityNormalizeOptions{
		sessionID:        sessionID,
		cwd:              antigravityWorkspaceCwd(payload),
		transcriptPath:   transcriptPath,
		promptText:       turn.Prompt,
		transcriptBlocks: turn.Blocks,
		turnResolved:     turnState != antigravityTurnSchemaAbsent,
		promptID:         turn.StepID,
		stopHookActive:   hookPayloadBool(payload, "stop_hook_active"),
	})

	// Antigravity exposes no direct prompt field on PreInvocation. Recover the
	// latest USER_INPUT at Stop, then persist prompt and response in their
	// conversational order before recording the turn boundary.
	promptErr := c.runHookPrompt(ctx, bytes.NewReader(normalized), antigravityHookClient, dbPath)
	if promptErr != nil {
		slog.Debug("antigravity stop prompt failed", "session_id", sessionID, "error", promptErr)
	}
	recorded, transcriptErr := c.runHookTranscript(ctx, bytes.NewReader(normalized), antigravityHookClient, dbPath)
	if transcriptErr != nil {
		slog.Debug("antigravity stop transcript failed", "session_id", sessionID, "error", transcriptErr)
	}
	fullyIdle := true
	var idlePayload map[string]json.RawMessage
	if json.Unmarshal(payload, &idlePayload) == nil {
		if raw, exists := idlePayload["fullyIdle"]; exists {
			var idle *bool
			if err := json.Unmarshal(raw, &idle); err != nil || idle == nil {
				fullyIdle = false
			} else {
				fullyIdle = *idle
			}
		}
	}
	if fullyIdle && output != nil && recorded {
		req, ok := c.consolidationRequestIfDue(ctx, antigravityHookClient, normalized, dbPath)
		if ok && c.recordConsolidationRequest(ctx, req, types.ConsolidationDeliveryAdditionalContext) {
			envelope = antigravityStopEnvelope(req, true)
		}
	}
	if !fullyIdle {
		return errors.Join(promptErr, transcriptErr)
	}
	if err := c.runHookSession(ctx, nil, bytes.NewReader(normalized), antigravityHookClient, "stop", dbPath); err != nil {
		return err
	}
	var usageErr error
	if c.antigravityUsage != nil && sessionID != "" && strings.TrimSpace(turn.StepID) != "" {
		_, usageErr = c.antigravityUsage.CaptureStopUnavailable(
			ctx,
			usecase.AntigravityUsageStopInput{
				SessionID:  types.SessionID(sessionID),
				BoundaryID: "turn:" + strings.TrimSpace(turn.StepID),
			},
		)
	}
	return errors.Join(promptErr, transcriptErr, usageErr)
}

// antigravityNormalizeOptions carries the resolved values used to build a
// normalized snake_case payload from an Antigravity hook payload.
type antigravityNormalizeOptions struct {
	sessionID        string
	cwd              string
	transcriptPath   string
	promptText       string
	transcriptBlocks []apptypes.EventBodyBlock
	turnResolved     bool
	eventID          string
	promptID         string
	toolUseID        string
	toolName         string
	toolCommand      string
	errMessage       string
	stopHookActive   bool
}

// normalizeAntigravityPayload builds an internal snake_case payload from the
// Antigravity camelCase payload so the shared runtime helpers
// (resolveHookSessionID, resolveHookWorkspace, runHookAudit, runHookTranscript)
// can consume it unchanged.
func normalizeAntigravityPayload(opts antigravityNormalizeOptions) []byte {
	normalized := map[string]any{}
	if opts.sessionID != "" {
		normalized["session_id"] = opts.sessionID
	}
	if opts.cwd != "" {
		normalized["cwd"] = opts.cwd
	}
	if opts.transcriptPath != "" {
		normalized["transcript_path"] = opts.transcriptPath
	}
	if opts.promptText != "" {
		normalized["prompt"] = opts.promptText
	}
	if opts.turnResolved {
		normalized["antigravity_turn_resolved"] = true
		normalized["antigravity_transcript_blocks"] = opts.transcriptBlocks
	}
	if opts.eventID != "" {
		normalized["event_id"] = opts.eventID
	}
	if opts.promptID != "" {
		normalized["prompt_id"] = opts.promptID
	}
	if opts.toolUseID != "" {
		normalized["tool_use_id"] = opts.toolUseID
	}
	if opts.toolName != "" {
		normalized["tool_name"] = opts.toolName
	}
	if opts.toolCommand != "" {
		normalized["tool_input"] = map[string]any{"command": opts.toolCommand}
	}
	if strings.TrimSpace(opts.errMessage) != "" {
		normalized["error"] = opts.errMessage
	}
	if opts.stopHookActive {
		normalized["stop_hook_active"] = true
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// antigravityWorkspaceCwd returns a filesystem path used as the cwd for
// workspace detection.
//
// Antigravity exposes workspacePaths (an array of absolute mounted workspace
// roots) rather than a single cwd on common-field payloads. Current CLI
// versions (agy 1.1.x) still fire hooks when workspacePaths is empty — for
// example in untrusted workspaces or some headless print-mode paths — while
// setting the hook process working directory to the hooks.json directory
// (~/.gemini/config or a plugin package dir). Relying only on the hook process
// cwd therefore loses the real project and records events with an empty
// workspace, which then disappear from default `traceary list` / doctor
// workspace filters.
//
// Resolution order:
//  1. First non-empty entry in payload workspacePaths
//  2. Parent-process cwd chain (skip Antigravity/Gemini config dirs; prefer a
//     path that looks like a git work tree)
//  3. Empty string (caller treats this as "no workspace")
func antigravityWorkspaceCwd(payload []byte) string {
	if path := firstAntigravityWorkspacePath(payload); path != "" {
		return path
	}
	return resolveAntigravityFallbackWorkspaceCwd()
}

// firstAntigravityWorkspacePath returns the first non-empty workspacePaths
// entry from an Antigravity hook payload.
func firstAntigravityWorkspacePath(payload []byte) string {
	value, ok := lookupHookPayloadValue(payload, "workspacePaths")
	if !ok || value == nil {
		return ""
	}
	paths, ok := value.([]any)
	if !ok {
		return ""
	}
	for _, entry := range paths {
		if path, ok := entry.(string); ok && strings.TrimSpace(path) != "" {
			return strings.TrimSpace(path)
		}
	}
	return ""
}

// resolveAntigravityFallbackWorkspaceCwd walks the parent process chain and
// returns the first cwd that looks like a user workspace rather than an
// Antigravity/Gemini configuration directory.
func resolveAntigravityFallbackWorkspaceCwd() string {
	const maxParents = 8
	pid := antigravityParentPIDFunc()
	var candidates []string
	seen := map[int]struct{}{}
	for i := 0; i < maxParents && pid > 1; i++ {
		if _, ok := seen[pid]; ok {
			break
		}
		seen[pid] = struct{}{}
		cwd, err := antigravityProcessCwdFunc(pid)
		if err == nil {
			cwd = strings.TrimSpace(cwd)
			if cwd != "" && !isAntigravityNonWorkspaceCwd(cwd) {
				candidates = append(candidates, cwd)
			}
		}
		parent, err := antigravityLookupParentPID(pid)
		if err != nil || parent <= 1 || parent == pid {
			break
		}
		pid = parent
	}
	for _, candidate := range candidates {
		if looksLikeGitWorkTree(candidate) {
			return candidate
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// isAntigravityNonWorkspaceCwd reports directories that Antigravity uses as
// hook process cwd (config roots / plugin package dirs) rather than the user's
// project workspace.
func isAntigravityNonWorkspaceCwd(path string) bool {
	cleaned := filepath.Clean(path)
	base := filepath.Base(cleaned)
	if base == "hooks" || base == "plugins" || base == "traceary" || base == "config" {
		// Only reject when the path is clearly under a Gemini/Antigravity tree.
		lower := strings.ToLower(cleaned)
		if strings.Contains(lower, string(filepath.Separator)+".gemini"+string(filepath.Separator)) ||
			strings.Contains(lower, string(filepath.Separator)+"antigravity-cli"+string(filepath.Separator)) ||
			strings.HasSuffix(lower, string(filepath.Separator)+".gemini") {
			return true
		}
	}
	lower := strings.ToLower(cleaned)
	markers := []string{
		string(filepath.Separator) + ".gemini" + string(filepath.Separator) + "config",
		string(filepath.Separator) + ".gemini" + string(filepath.Separator) + "antigravity-cli" + string(filepath.Separator) + "plugins",
		string(filepath.Separator) + ".gemini" + string(filepath.Separator) + "config" + string(filepath.Separator) + "plugins",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func looksLikeGitWorkTree(path string) bool {
	info, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// defaultAntigravityProcessCwd resolves a process cwd on the current OS.
func defaultAntigravityProcessCwd(pid int) (string, error) {
	if pid <= 0 {
		return "", xerrors.Errorf("invalid pid %d", pid)
	}
	if runtime.GOOS == "linux" {
		target, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "cwd"))
		if err != nil {
			return "", xerrors.Errorf("read process cwd for pid %d: %w", pid, err)
		}
		return target, nil
	}
	// macOS and other BSDs: lsof reports the cwd as an "n<path>" field.
	output, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return "", xerrors.Errorf("lsof process cwd for pid %d: %w", pid, err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "n") {
			return strings.TrimSpace(strings.TrimPrefix(line, "n")), nil
		}
	}
	return "", xerrors.Errorf("cwd not found for pid %d", pid)
}

func antigravityLookupParentPID(pid int) (int, error) {
	info, err := hookParentProcessLookup(pid)
	if err != nil {
		return 0, err
	}
	return info.parentPID, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func antigravityStopEnvelope(req consolidationRequest, ok bool) map[string]any {
	if !ok {
		return map[string]any{"decision": ""}
	}
	return map[string]any{
		"decision": "continue",
		"reason":   formatConsolidationReason(req.SessionID, req.Result, req.AtEventID),
	}
}

func writeAntigravityJSON(output io.Writer, value map[string]any) error {
	if output == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return xerrors.Errorf("failed to marshal antigravity hook output: %w", err)
	}
	if _, err := output.Write(encoded); err != nil {
		return xerrors.Errorf("failed to write antigravity hook output: %w", err)
	}
	return nil
}

// antigravityPendingCommand is the run_command detail persisted by PreToolUse
// and paired by PostToolUse.
type antigravityPendingCommand struct {
	Command string `json:"command"`
	Cwd     string `json:"cwd,omitempty"`
}

// antigravityPendingStaleAfter bounds how long an unpaired PreToolUse pending
// command file is kept. PostToolUse normally consumes and clears it within
// seconds, but a cancelled, interrupted, or never-delivered PostToolUse would
// otherwise leak the file forever. Writes opportunistically prune siblings
// older than this so the antigravity-pending directory does not grow unbounded.
const antigravityPendingStaleAfter = 24 * time.Hour

func antigravityPendingCommandPath(conversationID, stepIdx string) (string, error) {
	stateDir, err := resolveHookStateDir()
	if err != nil {
		return "", err
	}
	key := sanitizeHookStateKey(conversationID) + "-" + sanitizeHookStateKey(stepIdx)
	return filepath.Join(stateDir, "antigravity-pending", key), nil
}

func writeAntigravityPendingCommand(conversationID, stepIdx string, pending antigravityPendingCommand) error {
	statePath, err := antigravityPendingCommandPath(conversationID, stepIdx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return xerrors.Errorf("failed to create antigravity pending state directory: %w", err)
	}
	// Opportunistically drop stale siblings left by PreToolUse steps whose
	// PostToolUse never paired them (cancelled / interrupted / missing).
	pruneStaleAntigravityPendingCommands(filepath.Dir(statePath))
	data, err := json.Marshal(pending)
	if err != nil {
		return xerrors.Errorf("failed to encode antigravity pending command: %w", err)
	}
	if err := os.WriteFile(statePath, data, 0o600); err != nil {
		return xerrors.Errorf("failed to write antigravity pending command: %w", err)
	}
	return nil
}

func readAntigravityPendingCommand(conversationID, stepIdx string) (antigravityPendingCommand, bool, error) {
	statePath, err := antigravityPendingCommandPath(conversationID, stepIdx)
	if err != nil {
		return antigravityPendingCommand{}, false, err
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return antigravityPendingCommand{}, false, nil
		}
		return antigravityPendingCommand{}, false, xerrors.Errorf("failed to read antigravity pending command: %w", err)
	}
	var pending antigravityPendingCommand
	if err := json.Unmarshal(data, &pending); err != nil {
		return antigravityPendingCommand{}, false, nil
	}
	return pending, true, nil
}

func clearAntigravityPendingCommand(conversationID, stepIdx string) error {
	statePath, err := antigravityPendingCommandPath(conversationID, stepIdx)
	if err != nil {
		return err
	}
	if err := os.Remove(statePath); err != nil && !os.IsNotExist(err) {
		return xerrors.Errorf("failed to clear antigravity pending command: %w", err)
	}
	return nil
}

// pruneStaleAntigravityPendingCommands removes pending command files in
// pendingDir whose modification time is older than antigravityPendingStaleAfter.
// It is best effort: directory and per-file errors are ignored so a cleanup
// failure never blocks recording the current step.
func pruneStaleAntigravityPendingCommands(pendingDir string) {
	entries, err := os.ReadDir(pendingDir)
	if err != nil {
		return
	}
	now := antigravityPendingNowFunc()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) <= antigravityPendingStaleAfter {
			continue
		}
		_ = os.Remove(filepath.Join(pendingDir, entry.Name()))
	}
}

// extractAntigravityTranscript resolves the Antigravity transcriptPath and
// leniently reads the final assistant turn. Antigravity's transcript.jsonl
// per-line schema is not part of the public hook contract, so the extractor
// tries several plausible assistant-turn shapes and fails soft otherwise. Only
// the documented transcriptPath hook field is read — no private app data.
func extractAntigravityTranscript(payload []byte) ([]apptypes.EventBodyBlock, bool) {
	if _, resolved := lookupHookPayloadValue(payload, "antigravity_turn_resolved"); resolved {
		var normalized struct {
			Blocks []apptypes.EventBodyBlock `json:"antigravity_transcript_blocks"`
		}
		if err := json.Unmarshal(payload, &normalized); err != nil || len(normalized.Blocks) == 0 {
			return nil, false
		}
		return normalized.Blocks, true
	}
	transcriptPath := strings.TrimSpace(hookPayloadString(payload, "transcript_path", ""))
	if transcriptPath == "" {
		return nil, false
	}
	return readLastAssistantTranscriptBlocksLenient(transcriptPath)
}

// readLastAssistantTranscriptBlocksLenient scans a JSONL transcript for the
// last assistant turn across several plausible shapes:
//
//   - Claude-style envelope: {"type":"assistant","message":{"role":"assistant","content":[{type,text|thinking}]}}
//   - flat role + content array: {"role":"assistant","content":[{type,text}]}
//   - flat role + content string: {"role":"assistant","content":"…"}
//   - flat role + text string: {"role":"assistant","text":"…"}
//
// Returns ok=false on IO/parse failure so callers can silently skip.
func readLastAssistantTranscriptBlocksLenient(path string) ([]apptypes.EventBodyBlock, bool) {
	file, err := os.Open(path) // #nosec G304 -- path supplied by the host Stop hook
	if err != nil {
		slog.Debug("failed to open antigravity transcript file", "path", path, "error", err)
		return nil, false
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var lastBlocks []apptypes.EventBodyBlock
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var entry antigravityTranscriptLine
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}
		if !entry.isAssistant() {
			continue
		}
		if blocks := entry.blocks(); len(blocks) > 0 {
			lastBlocks = blocks
		}
	}
	if err := scanner.Err(); err != nil {
		slog.Debug("failed while scanning antigravity transcript file", "path", path, "error", err)
		return nil, false
	}
	return lastBlocks, len(lastBlocks) > 0
}

// antigravityTranscriptLine is a lenient view over a JSONL transcript row. It
// accepts both the nested Claude-style envelope and a flat role/content shape.
type antigravityTranscriptLine struct {
	Type      string                        `json:"type"`
	Source    string                        `json:"source"`
	Status    string                        `json:"status"`
	Role      string                        `json:"role"`
	Text      string                        `json:"text"`
	Thinking  string                        `json:"thinking"`
	Content   json.RawMessage               `json:"content"`
	Message   *antigravityTranscriptMessage `json:"message"`
	StepIndex json.RawMessage               `json:"step_index"`
}

// antigravityCompletedTurn keeps a prompt and assistant response from the same
// explicit user-input generation. A newer unfinished user input invalidates an
// older candidate instead of pairing the new prompt with a stale response.
type antigravityCompletedTurn struct {
	Prompt string
	Blocks []apptypes.EventBodyBlock
	StepID string
}

type antigravityTurnScanState uint8

const (
	antigravityTurnSchemaAbsent antigravityTurnScanState = iota
	antigravityTurnIncomplete
	antigravityTurnComplete
)

func readLastAntigravityCompletedTurn(path string) (antigravityCompletedTurn, antigravityTurnScanState) {
	file, err := os.Open(strings.TrimSpace(path)) // #nosec G304 -- path supplied by the host Stop hook
	if err != nil {
		return antigravityCompletedTurn{}, antigravityTurnSchemaAbsent
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var (
		latestPrompt     string
		latestGeneration int
		turnGeneration   int
		candidate        antigravityCompletedTurn
		sawCurrentSchema bool
	)
	for scanner.Scan() {
		var entry antigravityTranscriptLine
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		if entry.isCurrentSchemaRow() {
			sawCurrentSchema = true
		}
		if entry.isExplicitUserInputRow() {
			latestGeneration++
			latestPrompt = ""
			if entry.Status == "" || strings.EqualFold(entry.Status, "DONE") {
				blocks := antigravityContentBlocks(entry.Content)
				if len(blocks) == 1 && blocks[0].Type == apptypes.EventBodyBlockTypeText {
					latestPrompt = blocks[0].Text
				}
			}
			continue
		}
		if latestPrompt == "" || !entry.isCurrentAssistantResponse() {
			continue
		}
		if blocks := entry.blocks(); len(blocks) > 0 {
			candidate = antigravityCompletedTurn{Prompt: latestPrompt, Blocks: blocks, StepID: antigravityStepID(entry.StepIndex)}
			turnGeneration = latestGeneration
		}
	}
	if scanner.Err() != nil {
		return antigravityCompletedTurn{}, antigravityTurnIncomplete
	}
	if !sawCurrentSchema {
		return antigravityCompletedTurn{}, antigravityTurnSchemaAbsent
	}
	if turnGeneration == 0 || turnGeneration != latestGeneration {
		return antigravityCompletedTurn{}, antigravityTurnIncomplete
	}
	return candidate, antigravityTurnComplete
}

func antigravityStepID(raw json.RawMessage) string {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return ""
	}
	return "step:" + strings.Trim(value, `"`)
}

func (l antigravityTranscriptLine) isCurrentSchemaRow() bool {
	return strings.EqualFold(l.Type, "USER_INPUT") ||
		(strings.EqualFold(l.Source, "MODEL") && strings.HasSuffix(strings.ToUpper(l.Type), "_RESPONSE"))
}

func (l antigravityTranscriptLine) isCurrentAssistantResponse() bool {
	return strings.EqualFold(l.Source, "MODEL") &&
		strings.HasSuffix(strings.ToUpper(l.Type), "_RESPONSE") &&
		(l.Status == "" || strings.EqualFold(l.Status, "DONE"))
}

func (l antigravityTranscriptLine) isExplicitUserInputRow() bool {
	return strings.EqualFold(l.Type, "USER_INPUT") &&
		strings.EqualFold(l.Source, "USER_EXPLICIT")
}

type antigravityTranscriptMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

func (l antigravityTranscriptLine) isAssistant() bool {
	if strings.EqualFold(l.Type, "assistant") || strings.EqualFold(l.Role, "assistant") {
		return true
	}
	if l.Message != nil && strings.EqualFold(l.Message.Role, "assistant") {
		return true
	}
	return l.isCurrentAssistantResponse()
}

func (l antigravityTranscriptLine) blocks() []apptypes.EventBodyBlock {
	if l.Message != nil && len(l.Message.Content) > 0 {
		if blocks := antigravityContentBlocks(l.Message.Content); len(blocks) > 0 {
			return blocks
		}
	}
	var blocks []apptypes.EventBodyBlock
	if thinking := strings.TrimSpace(l.Thinking); thinking != "" {
		blocks = append(blocks, apptypes.EventBodyBlock{Type: apptypes.EventBodyBlockTypeThinking, Text: thinking})
	}
	if len(l.Content) > 0 {
		blocks = append(blocks, antigravityContentBlocks(l.Content)...)
	}
	if text := strings.TrimSpace(l.Text); text != "" {
		blocks = append(blocks, apptypes.EventBodyBlock{Type: apptypes.EventBodyBlockTypeText, Text: text})
	}
	return blocks
}

// extractAntigravityPrompt returns the most recent explicit user input from
// Antigravity's documented transcriptPath. Current CLI transcripts represent
// it as USER_INPUT / USER_EXPLICIT with a flat string content field.
func extractAntigravityPrompt(path string) (string, bool) {
	turn, state := readLastAntigravityCompletedTurn(path)
	return turn.Prompt, state == antigravityTurnComplete
}

// antigravityContentBlocks parses a content value that may be a plain string or
// an array of typed blocks. Unknown block types are skipped.
func antigravityContentBlocks(raw json.RawMessage) []apptypes.EventBodyBlock {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return []apptypes.EventBodyBlock{{Type: apptypes.EventBodyBlockTypeText, Text: strings.TrimSpace(text)}}
	}
	var items []transcriptContent
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil
	}
	return extractAssistantBlocks(items)
}

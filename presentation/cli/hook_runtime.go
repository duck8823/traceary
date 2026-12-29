package cli

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
)

const (
	hookStateDirEnvKey         = "TRACEARY_HOOK_STATE_DIR"
	hookAuditSuppressionEnvKey = "TRACEARY_NO_AUDIT"
	runtimeModeEnvKey          = "TRACEARY_RUNTIME_MODE"
	runtimeSessionIDEnvKey     = "TRACEARY_RUNTIME_SESSION_ID"
	codexUsageModeEnvKey       = "TRACEARY_CODEX_USAGE_MODE"
	codexUsageModeHeadless     = "headless_stream"
	claudeUsageModeEnvKey      = "TRACEARY_CLAUDE_USAGE_MODE"
	claudeUsageModeOneShot     = "one_shot_stream"
	geminiUsageModeEnvKey      = "TRACEARY_GEMINI_USAGE_MODE"
	geminiUsageModeOneShot     = "one_shot_stream"
	grokUsageModeEnvKey        = "TRACEARY_GROK_USAGE_MODE"
	grokUsageModeOneShot       = "one_shot_stream"
)

const hookActiveSubagentStateTTL = 24 * time.Hour

type hookParentProcessInfo struct {
	parentPID int
	command   string
}

type hookActiveSubagentState struct {
	Children map[string]hookActiveSubagentChild `json:"children"`
}

type hookActiveSubagentChild struct {
	ChildSessionID types.SessionID `json:"child_session_id"`
	// StartedAt orders the children: the latest one owns deliveries that name
	// no child.
	StartedAt time.Time `json:"started_at"`
	// RegisteredAt starts the lifetime of this entry. It is later than StartedAt
	// when the start was replayed, and absent in files of older versions.
	RegisteredAt time.Time `json:"registered_at,omitzero"`
}

func (c hookActiveSubagentChild) registeredAt() time.Time {
	if c.RegisteredAt.IsZero() {
		return c.StartedAt
	}
	return c.RegisteredAt
}

type hookResolvedActiveSubagent struct {
	ParentSessionID types.SessionID
	ToolUseID       string
	ChildSessionID  types.SessionID
}

var hookParentProcessLookup = defaultHookParentProcessLookup

func (c *RootCLI) newHookCommand() *cobra.Command {
	hookCmd := &cobra.Command{
		Use:    "hook",
		Short:  "Runtime entrypoints used by packaged Traceary hooks",
		Hidden: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			if cmd.Name() == "passive" || (cmd.Name() == "interrupt" && cmd.Parent().Name() == "kimi") {
				return
			}
			maybeGCHookStateResidues()
		},
	}
	c.registerHookObservationFlags(hookCmd)
	hookCmd.AddCommand(c.newHookSessionCommand())
	hookCmd.AddCommand(c.newHookPassiveCommand())
	hookCmd.AddCommand(c.newHookAuditCommand())
	hookCmd.AddCommand(c.newHookCompactCommand())
	hookCmd.AddCommand(c.newHookSubagentStartCommand())
	hookCmd.AddCommand(c.newHookSubagentStopCommand())
	hookCmd.AddCommand(c.newHookPromptCommand())
	hookCmd.AddCommand(c.newHookTranscriptCommand())
	hookCmd.AddCommand(c.newHookUsageCommand())
	hookCmd.AddCommand(c.newHookQuotaCommand())
	hookCmd.AddCommand(c.newHookAntigravityCommand())
	hookCmd.AddCommand(c.newHookGrokCommand())
	hookCmd.AddCommand(c.newHookKimiCommand())
	hookCmd.AddCommand(c.newHookMuseCommand())
	hookCmd.AddCommand(c.newHookMemoryExtractWorkerCommand())

	return hookCmd
}

func (c *RootCLI) newHookSessionCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "session <client> <start|end|stop>",
		Short:  "Record hook-driven session lifecycle events",
		Hidden: true,
		Args:   exactArgsLocalized(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookDurably(cmd.Context(), "session", hookInvocationSpec{Command: "session", Client: args[0], Action: args[1], DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return c.runHookSession(cmd.Context(), cmd.OutOrStdout(), input, args[0], args[1], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookAuditCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "audit <client>",
		Short:  "Record hook-driven command audits",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookDurably(cmd.Context(), "audit", hookInvocationSpec{Command: "audit", Client: args[0], DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return c.runHookAudit(cmd.Context(), input, args[0], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookCompactCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "compact <client> <pre-compact|post-compact|session-start-compact>",
		Short:  "Record or emit compact hook state",
		Hidden: true,
		Args:   exactArgsLocalized(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookDurably(cmd.Context(), "compact", hookInvocationSpec{Command: "compact", Client: args[0], Action: args[1], DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return c.runHookCompact(cmd.Context(), cmd.OutOrStdout(), input, args[0], args[1], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookSubagentStartCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "subagent-start <client>",
		Short:  "Record a subagent-start boundary event",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookDurably(cmd.Context(), "subagent-start", hookInvocationSpec{Command: "subagent-start", Client: args[0], DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return c.runHookSubagentStart(cmd.Context(), input, args[0], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookSubagentStopCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "subagent-stop <client>",
		Short:  "Record a subagent-stop boundary event",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookDurably(cmd.Context(), "subagent-stop", hookInvocationSpec{Command: "subagent-stop", Client: args[0], DBPath: dbPath}, cmd.InOrStdin(), func(input io.Reader) error {
				return c.runHookSubagentStop(cmd.Context(), input, args[0], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookPromptCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "prompt <client>",
		Short:  "Record hook-driven prompt capture",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.runHookPromptWithConsolidation(cmd.Context(), cmd.OutOrStdout(), args[0], cmd.InOrStdin(), dbPath)
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookTranscriptCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "transcript <client>",
		Short:  "Record the last assistant message from a Stop-hook transcript_path",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Capture the payload from inside the durable run rather than
			// pre-reading stdin: runHookDurably owns the read, and reading it
			// out here would leave nothing for it on the error path.
			// Assign payload only when a transcript row was actually persisted
			// (recorded=true). runHookTranscript fails soft with (false, nil)
			// on unknown client / no extractable content / unresolved session,
			// and runHookBestEffort swallows hard errors — none of those must
			// still request consolidation. Inferring "a row was written" from
			// err==nil alone was #1681's CRITICAL defect; the same conflation
			// must not gate the #1674 pressure check.
			return c.runDurableHookThenMaybeConsolidate(
				cmd.Context(),
				"transcript",
				hookInvocationSpec{Command: "transcript", Client: args[0], DBPath: dbPath},
				cmd.InOrStdin(),
				args[0],
				dbPath,
				func(input io.Reader) ([]byte, error) {
					captured, err := readHookPayload(input)
					if err != nil {
						return nil, err
					}
					recorded, err := c.runHookTranscript(withHookSpoolReceipt(cmd.Context(), input), newExplicitHookPayloadReader(captured), args[0], dbPath)
					if err != nil {
						return nil, err
					}
					if recorded {
						return captured, nil
					}
					return nil, nil
				},
			)
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())

	return cmd
}

func (c *RootCLI) newHookUsageCommand() *cobra.Command {
	var dbPath string

	cmd := &cobra.Command{
		Use:    "usage <client>",
		Short:  "Record verified host usage metadata",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := strings.TrimSpace(args[0])
			if client == "codex" && strings.TrimSpace(os.Getenv(codexUsageModeEnvKey)) == codexUsageModeHeadless {
				return nil
			}
			if client == "claude" && strings.TrimSpace(os.Getenv(claudeUsageModeEnvKey)) == claudeUsageModeOneShot {
				return nil
			}
			if client == "gemini" && strings.TrimSpace(os.Getenv(geminiUsageModeEnvKey)) == geminiUsageModeOneShot {
				return nil
			}
			switch client {
			case "codex":
				return c.runCodexUsageHookDurably(cmd.Context(), cmd.InOrStdin(), client, dbPath)
			case "claude":
				return c.runClaudeUsageHookDurably(cmd.Context(), cmd.InOrStdin(), client, dbPath)
			case "gemini":
				return c.runGeminiUsageHookDurably(cmd.Context(), cmd.InOrStdin(), client, dbPath)
			default:
				return c.runHookUsage(cmd.Context(), cmd.InOrStdin(), client, dbPath)
			}
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	return cmd
}

func (c *RootCLI) runCodexUsageHookDurably(ctx context.Context, input io.Reader, client, dbPath string) error {
	payload, err := readHookPayload(input)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	sessionID, err := resolveHookUsageSessionID(payload, client)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	if sessionID == "" {
		return nil
	}
	minimal := struct {
		SessionID string `json:"session_id"`
		EventID   string `json:"event_id,omitempty"`
	}{
		SessionID: sessionID.String(),
		EventID:   strings.TrimSpace(hookPayloadString(payload, "event_id", "")),
	}
	sanitized, err := json.Marshal(minimal)
	if err != nil {
		return runHookBestEffort("usage", func() error { return xerrors.Errorf("failed to encode body-free Codex usage payload: %w", err) })
	}
	return c.runHookDurably(ctx, "usage", hookInvocationSpec{Command: "usage", Client: client, DBPath: dbPath}, newExplicitHookPayloadReader(sanitized), func(replay io.Reader) error {
		return c.runHookUsage(ctx, replay, client, dbPath)
	})
}

func (c *RootCLI) runClaudeUsageHookDurably(ctx context.Context, input io.Reader, client, dbPath string) error {
	payload, err := readHookPayload(input)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	sessionID, err := resolveHookUsageSessionID(payload, client)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	if sessionID == "" {
		return nil
	}
	minimal := struct {
		SessionID string `json:"session_id"`
		EventID   string `json:"event_id,omitempty"`
		ToolUseID string `json:"tool_use_id,omitempty"`
	}{
		SessionID: sessionID.String(),
		EventID:   strings.TrimSpace(hookPayloadString(payload, "event_id", "")),
		ToolUseID: strings.TrimSpace(hookPayloadString(payload, "tool_use_id", "")),
	}
	sanitized, err := json.Marshal(minimal)
	if err != nil {
		return runHookBestEffort("usage", func() error {
			return xerrors.Errorf("failed to encode body-free Claude usage payload: %w", err)
		})
	}
	return c.runHookDurably(
		ctx,
		"usage",
		hookInvocationSpec{Command: "usage", Client: client, DBPath: dbPath},
		newExplicitHookPayloadReader(sanitized),
		func(replay io.Reader) error {
			return c.runHookUsage(ctx, replay, client, dbPath)
		},
	)
}

func (c *RootCLI) runGeminiUsageHookDurably(ctx context.Context, input io.Reader, client, dbPath string) error {
	payload, err := readHookPayload(input)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	sessionID, err := resolveHookUsageSessionID(payload, client)
	if err != nil {
		return runHookBestEffort("usage", func() error { return err })
	}
	if sessionID == "" {
		return nil
	}
	timestamp, ok := canonicalGeminiHookTimestamp(hookPayloadString(payload, "timestamp", ""))
	if !ok {
		return nil
	}
	minimal := struct {
		SessionID string `json:"session_id"`
		Timestamp string `json:"timestamp,omitempty"`
	}{
		SessionID: sessionID.String(),
		Timestamp: timestamp,
	}
	sanitized, err := json.Marshal(minimal)
	if err != nil {
		return runHookBestEffort("usage", func() error {
			return xerrors.Errorf("failed to encode body-free Gemini usage payload: %w", err)
		})
	}
	return c.runHookDurably(
		ctx,
		"usage",
		hookInvocationSpec{Command: "usage", Client: client, DBPath: dbPath},
		newExplicitHookPayloadReader(sanitized),
		func(replay io.Reader) error {
			return c.runHookUsage(ctx, replay, client, dbPath)
		},
	)
}

func canonicalGeminiHookTimestamp(value string) (string, bool) {
	const maxTimestampBytes = 64
	if len(value) > maxTimestampBytes || strings.ContainsAny(value, "\r\n\x00") {
		return "", false
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return "", false
	}
	return parsed.UTC().Format(time.RFC3339Nano), true
}

func (c *RootCLI) runHookUsage(
	ctx context.Context,
	input io.Reader,
	client string,
	dbPath string,
) error {
	if client != "codex" && client != "claude" && client != "gemini" {
		return xerrors.Errorf("unsupported hook usage client: %s", client)
	}
	if c.storeManagement == nil {
		return xerrors.Errorf("usage capture store dependency is not configured")
	}
	if client == "codex" && c.codexUsage == nil {
		return xerrors.Errorf("Codex usage capture dependencies are not configured")
	}
	if client == "claude" && c.claudeUsage == nil {
		return xerrors.Errorf("Claude usage capture dependencies are not configured")
	}
	if client == "gemini" && c.geminiUsage == nil {
		return xerrors.Errorf("Gemini usage capture dependencies are not configured")
	}
	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	sourceHook := "stop"
	if client == "gemini" {
		sourceHook = "after_agent"
	}
	ctx = apptypes.WithSourceHook(ctx, sourceHook)
	deliveryID := resolveHookDeliveryNativeID(payload, client, sourceHook)
	sessionID, err := resolveQueuedHookUsageSessionID(payload, client)
	if err != nil {
		return err
	}
	if sessionID == "" {
		return nil
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}
	switch client {
	case "codex":
		result, err := c.codexUsage.Capture(ctx, usecase.CodexUsageCaptureInput{
			SessionID: sessionID, DeliveryID: deliveryID,
		})
		if err != nil {
			return xerrors.Errorf("failed to capture Codex usage: %w", err)
		}
		warnUncapturedUsage(client, sessionID, result.SourceMissing, result.BlockedReason)
	case "claude":
		result, err := c.claudeUsage.Capture(ctx, usecase.ClaudeUsageCaptureInput{
			SessionID: sessionID, DeliveryID: deliveryID,
		})
		if err != nil {
			return xerrors.Errorf("failed to capture Claude usage: %w", err)
		}
		warnUncapturedUsage(client, sessionID, result.SourceMissing, result.BlockedReason)
	case "gemini":
		var eventTime time.Time
		if raw, ok := canonicalGeminiHookTimestamp(hookPayloadString(payload, "timestamp", "")); ok {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, raw); parseErr == nil {
				eventTime = parsed
			}
		}
		_, err = c.geminiUsage.CaptureInteractiveUnavailable(ctx, usecase.GeminiUsageCaptureInput{
			SessionID: sessionID, DeliveryID: deliveryID, EventTime: eventTime,
		})
		if err != nil {
			return xerrors.Errorf("failed to capture Gemini usage availability: %w", err)
		}
	}
	return nil
}

func (c *RootCLI) runHookAudit(
	ctx context.Context,
	input io.Reader,
	client string,
	dbPath string,
) error {
	ctx = withHookSpoolReceipt(ctx, input)
	if c.storeManagement == nil {
		return xerrors.Errorf("initialize store usecase is not configured")
	}
	if c.event == nil {
		return xerrors.Errorf("record command audit usecase is not configured")
	}
	// Tag for #672: per-client audit is PostToolUse on Claude/Codex
	// and AfterTool on Gemini. The hook runtime does not yet know
	// whether Claude Code dispatched this via PostToolUse or the
	// PostToolUseFailure variant — both go through the same handler,
	// so we stamp the coarser "post_tool_use" for now; the exit-code
	// distinction remains recoverable via the command_audits table.
	if client == "gemini" {
		ctx = apptypes.WithSourceHook(ctx, "after_tool")
	} else {
		ctx = apptypes.WithSourceHook(ctx, "post_tool_use")
	}

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	ctx = withResolvedHookDelivery(ctx, payload, client)
	command := hookPayloadString(payload, "tool_input.command", "")
	if command == "" {
		command = hookPayloadString(payload, "tool_name", "")
	}
	if command == "" {
		return nil
	}
	if shouldSuppressHookAudit(payload, command) {
		return nil
	}

	sessionID, err := resolveHookSessionID(ctx, payload, client)
	if err != nil {
		return err
	}
	if sessionID == "" {
		return nil
	}
	workspace, err := resolveHookWorkspaceForAudit(ctx, payload, client)
	if err != nil {
		return err
	}
	agent, err := resolveHookAgent(client, payload)
	if err != nil {
		return err
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}

	auditInput := hookPayloadString(payload, "tool_input", "{}")
	if auditInput == "" || auditInput == "{}" {
		toolName := hookPayloadString(payload, "tool_name", "")
		if toolName != "" {
			encodedValue, err := marshalStableJSON(map[string]any{"tool_name": toolName})
			if err != nil {
				return err
			}
			auditInput = string(encodedValue)
		}
	}
	auditOutput := hookPayloadString(payload, "tool_response", "")
	if auditOutput == "" {
		auditOutput, err = buildHookFailureOutput(payload)
		if err != nil {
			return err
		}
	}

	maxInputBytes, err := resolveAuditMaxBytes(0, false, "TRACEARY_MAX_AUDIT_INPUT_BYTES", c.defaultAuditMaxInputBytes)
	if err != nil {
		return xerrors.Errorf("failed to resolve input byte limit: %w", err)
	}
	maxOutputBytes, err := resolveAuditMaxBytes(0, false, "TRACEARY_MAX_AUDIT_OUTPUT_BYTES", c.defaultAuditMaxOutputBytes)
	if err != nil {
		return xerrors.Errorf("failed to resolve output byte limit: %w", err)
	}

	auditCfg := apptypes.NewAuditRedactionBuilder().
		MaxInputBytes(maxInputBytes).
		MaxOutputBytes(maxOutputBytes).
		ExtraRedactPatterns(c.extraRedactPatterns).
		StructuredRules(c.structuredRedactRules).
		Build()
	failureReason := hookPayloadFailureReason(payload)
	toolName := hookPayloadString(payload, "tool_name", "")
	toolInput := map[string]any{}
	if value, ok := lookupHookPayloadValue(payload, "tool_input"); ok {
		if object, ok := value.(map[string]any); ok {
			toolInput = object
		}
	}
	_, _, err = c.event.Audit(
		ctx,
		apptypes.AuditInput{
			Command:       command,
			Input:         auditInput,
			Output:        auditOutput,
			Client:        types.Client("hook"),
			Agent:         agent,
			SessionID:     sessionID,
			Workspace:     workspace,
			ExitCode:      hookPayloadExitCode(payload),
			Failed:        failureReason.IsFailure(),
			FailureReason: failureReason,
			Host:          types.Client(client),
			ToolName:      toolName,
			ToolInput:     toolInput,
		},
		auditCfg,
	)

	if err != nil {
		return xerrors.Errorf("failed to record hook audit: %w", err)
	}

	return nil
}

func (c *RootCLI) runHookCompact(
	ctx context.Context,
	output io.Writer,
	input io.Reader,
	client string,
	action string,
	dbPath string,
) error {
	ctx = withHookSpoolReceipt(ctx, input)
	if c.storeManagement == nil {
		return xerrors.Errorf("initialize store usecase is not configured")
	}
	// Tag for #672: PreCompact and PostCompact both produce the
	// compact_summary kind, so source_hook carries the phase
	// without relying on body-prefix marker parsing. The
	// session-start-compact branch writes no event so tagging
	// there is a no-op.
	switch action {
	case "pre-compact":
		ctx = apptypes.WithSourceHook(ctx, "pre_compact")
	case "post-compact":
		ctx = apptypes.WithSourceHook(ctx, "post_compact")
	}

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	ctx = withResolvedHookDelivery(ctx, payload, client)
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}

	sessionID, err := resolveHookCompactSessionID(ctx, payload, client)
	if err != nil {
		return err
	}
	if sessionID == "" && action != "session-start-compact" {
		// The compacting subagent is unidentifiable. Keep the evidence under the
		// attribution every other event of that subagent already gets.
		sessionID, err = resolveHookSessionID(ctx, payload, client)
		if err != nil {
			return err
		}
	}

	switch action {
	case "post-compact":
		if c.event == nil || sessionID == "" {
			return nil
		}
		workspace, err := resolveHookWorkspace(ctx, payload, client, true)
		if err != nil {
			return err
		}
		agent, err := resolveHookAgent(client, payload)
		if err != nil {
			return err
		}
		// The real host digest (Claude) arrives here; Codex / Kimi / Grok
		// deliver marker-only payloads with an empty compact_summary field.
		compactSummary := hookPayloadString(payload, "compact_summary", "")
		body := compactSummary
		kind := types.EventKindCompactSummary
		if body == "" {
			body = hookPayloadString(payload, "trigger", "")
			if body == "" {
				body = "compact triggered"
				kind = types.EventKind("")
			}
		}
		wrote, err := c.event.Log(ctx, body, kind, types.Client("hook"), agent, sessionID, workspace, apptypes.LogRedaction{})
		if err != nil {
			return xerrors.Errorf("failed to record compact hook event: %w", err)
		}
		logged := wrote.Event()
		// Non-empty compact_summary is the sole discriminator — no
		// minimum-length heuristic. Marker-only hosts create no refinement.
		if logged != nil && strings.TrimSpace(compactSummary) != "" {
			c.applyPostCompactDigest(ctx, sessionID, logged.EventID(), compactSummary, client)
		}
		return nil
	case "pre-compact":
		// Claude Code 2026-01+ fires PreCompact before context is compacted.
		// Record the snapshot as a compact_summary with source_hook =
		// pre_compact. The real digest arrives at post-compact.
		// The real digest arrives at post-compact; do not write summary
		// material here (pre_compact_context is a before-compact snapshot,
		// not the host's compacted digest).
		// The context_pack_builder's post-compact loader filters so the
		// retrospective/handoff path only picks up the post-compact
		// summary, not this pre-compact snapshot.
		if c.event == nil || sessionID == "" {
			return nil
		}
		workspace, err := resolveHookWorkspace(ctx, payload, client, true)
		if err != nil {
			return err
		}
		agent, err := resolveHookAgent(client, payload)
		if err != nil {
			return err
		}
		preContext := hookPayloadString(payload, "pre_compact_context", "")
		if preContext == "" {
			preContext = hookPayloadString(payload, "trigger", "")
		}
		// source_hook = "pre_compact" (stamped via ctx) now discriminates
		// the snapshot from post-compact digests. We intentionally drop
		// the legacy `[phase:pre-compact]` body prefix: readers fall back
		// to the marker only for pre-#672 rows that lack source_hook.
		_, err = c.event.Log(ctx, preContext, types.EventKindCompactSummary, types.Client("hook"), agent, sessionID, workspace, apptypes.LogRedaction{})
		if err != nil {
			return xerrors.Errorf("failed to record pre-compact hook event: %w", err)
		}
		return nil
	case "session-start-compact":
		if output == nil || sessionID == "" {
			return nil
		}
		return c.printCompactSummaryWithOptions(ctx, output, compactSummaryOptions{
			sessionID:   sessionID.String(),
			recentCount: compactSummaryDefaultRecent,
			memoryLimit: compactSummaryDefaultRecent,
		})
	default:
		return xerrors.Errorf("unsupported hook compact action: %s", action)
	}
}

// applyPostCompactDigest stores a host-supplied compact digest as an L2
// refinement. The write is best-effort: sessions rows are created by the
// session-boundary hooks, not by event.Log, so a compact can legitimately
// arrive for a session that has no row; and the digest is opportunistic
// material covering a small fraction of events, with the gc fallback
// covering any range that never got one. Returning the error would
// re-spool the whole compact delivery for replay and risk a duplicate
// event, which is a worse trade than losing one opportunistic summary.
// The warn lines are the observability. sessions.summary is not written
// (#1706); list / handoff read session_refinements.
//
// coversTo names the event Log returned. On exact redelivery that id is
// the canonical existing row (#1710), so Refine can cover a persisted
// event. Hosts without a proven delivery ID still insert.
func (c *RootCLI) applyPostCompactDigest(
	ctx context.Context,
	sessionID types.SessionID,
	coversTo types.EventID,
	digest string,
	client string,
) {
	if c.sessionRefinement != nil {
		if _, err := c.sessionRefinement.Refine(ctx, usecase.SessionRefineInput{
			SessionID:         sessionID,
			CoversTo:          coversTo,
			Summary:           digest,
			ProducedBy:        "hook:post-compact:" + client,
			Degraded:          false,
			HasAgentReasoning: true,
		}); err != nil {
			slog.Warn(
				"post-compact session refinement failed",
				"session_id", sessionID,
				"error", err,
			)
		}
	}
}

func (c *RootCLI) runHookPrompt(
	ctx context.Context,
	input io.Reader,
	client string,
	dbPath string,
) error {
	ctx = withHookSpoolReceipt(ctx, input)
	if c.storeManagement == nil {
		return xerrors.Errorf("initialize store usecase is not configured")
	}
	if c.event == nil {
		return xerrors.Errorf("record log usecase is not configured")
	}
	// Gemini delivers prompts on `BeforeAgent`, while Claude / Codex use
	// `UserPromptSubmit`. Persist the host-specific source_hook so the
	// distinction remains recoverable downstream.
	switch client {
	case "gemini":
		ctx = apptypes.WithSourceHook(ctx, "before_agent")
	case "antigravity":
		// Antigravity does not expose prompt text directly on PreInvocation.
		// The Stop adapter recovers the latest USER_INPUT from transcriptPath.
		ctx = apptypes.WithSourceHook(ctx, "stop_transcript")
	default:
		ctx = apptypes.WithSourceHook(ctx, "user_prompt_submit")
	}

	payload, err := readHookPayload(input)
	if err != nil {
		return err
	}
	ctx = withResolvedHookDelivery(ctx, payload, client)
	promptText := hookPayloadString(payload, "prompt", "")
	if promptText == "" {
		return nil
	}
	sessionID, err := resolveHookSessionID(ctx, payload, client)
	if err != nil {
		return err
	}
	if sessionID == "" {
		return nil
	}
	workspace, err := resolveHookWorkspace(ctx, payload, client, true)
	if err != nil {
		return err
	}
	agent, err := resolveHookAgent(client, payload)
	if err != nil {
		return err
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}
	_, err = c.event.Log(ctx, promptText, types.EventKindPrompt, types.Client("hook"), agent, sessionID, workspace, apptypes.LogRedaction{})

	if err != nil {
		return xerrors.Errorf("failed to record hook prompt: %w", err)
	}

	return nil
}

// runHookTranscript records the last assistant-message turn as a
// `transcript` event. It reads Stop-hook stdin to find
// the last assistant turn and stores it as a `transcript` event. The
// exact extraction strategy is client-specific:
//
//   - Claude Code delivers a `transcript_path` pointing at a JSONL
//     file maintained by the host. We read the final assistant turn's
//     `text` and `thinking` blocks; tool-use blocks are excluded
//     because they are already captured by `command_executed` audits.
//   - Codex CLI's Stop event carries the final turn verbatim via
//     `last_assistant_message`, so there is no file to parse.
//   - Gemini CLI's AfterAgent event carries the final turn via
//     `prompt_response`, again as a plain string.
//
// All paths share the same redaction policy and event kind, so the
// downstream consumers (`traceary list --follow`, `report`, `get_context`)
// cannot distinguish between clients except by the recorded agent.
// If the host payload is missing or empty we fail soft — transcript
// capture is a nice-to-have, not a requirement for sessions to close
// cleanly.
//
// runHookTranscript is the single transcript-recording entry used by
// generic `hook transcript <client>` and by spool replay of
// command=transcript. Clients with a turn guard (today: Kimi) are
// dispatched to that guard so those paths inherit the same fail-open
// idempotency as the native Stop command (#1696). Other clients still
// extract through the registered extractor inside
// runHookTranscriptWithBlocks.
//
// Like runHookTranscriptWithBlocks, recorded is true only when a row was
// actually persisted. Callers that gate follow-up work on a successful write
// (transcript command consolidation, Kimi idempotency marks) must honour it
// rather than treating err==nil as proof of a store write.
func (c *RootCLI) runHookTranscript(
	ctx context.Context,
	input io.Reader,
	client string,
	dbPath string,
) (bool, error) {
	ctx = withHookSpoolReceipt(ctx, input)
	if recorder, ok := transcriptTurnRecorderFor(client); ok {
		payload, err := readHookPayload(input)
		if err != nil {
			return false, err
		}
		return recorder(c, ctx, payload, dbPath)
	}
	recorded, _, err := c.runHookTranscriptWithBlocks(ctx, input, client, dbPath, nil)
	return recorded, err
}

// transcriptTurnRecorderFor returns the per-client turn guard that must wrap
// persist, if any. The Kimi recorder is the only registration: its turn
// identity lives in the session wire log, not in the hook envelope. Adding
// another client means adding a resolver here, not wrapping each caller.
func transcriptTurnRecorderFor(client string) (func(*RootCLI, context.Context, []byte, string) (bool, error), bool) {
	if client == kimiHookClient {
		return (*RootCLI).runHookKimiTranscript, true
	}
	return nil, false
}

// runHookTranscriptWithBlocks is the shared implementation behind
// runHookTranscript. When blocks is non-empty, it is recorded as-is and the
// client's registered extractor never runs — this lets a caller that has
// already extracted a turn (Kimi's Stop-hook idempotency guard, #1681) pass
// those exact blocks straight through, so the wire log is read once per
// firing instead of twice, and so any idempotency fingerprint the caller
// computed over those blocks keys the exact content this call persists.
// When blocks is empty, behavior is unchanged from before this function
// existed: the extractor registered for client runs against payload.
//
// It reports recorded=true only when a row was actually persisted to the
// store, and recorded=false with a nil error on every fail-soft skip below
// (unknown client, no extractable content, unresolved session). Callers
// MUST NOT infer "a row was written" from "err == nil" alone — that
// conflation was #1681's CRITICAL defect: a caller marked a turn as
// recorded whenever this returned a nil error, even on firings where
// nothing was ever persisted, permanently losing every later redelivery of
// that turn.
func (c *RootCLI) runHookTranscriptWithBlocks(
	ctx context.Context,
	input io.Reader,
	client string,
	dbPath string,
	blocks []apptypes.EventBodyBlock,
) (bool, string, error) {
	ctx = withHookSpoolReceipt(ctx, input)
	if c.storeManagement == nil {
		return false, "", xerrors.Errorf("initialize store usecase is not configured")
	}
	if c.event == nil {
		return false, "", xerrors.Errorf("record log usecase is not configured")
	}
	// Tag for #672: transcript comes from Claude / Codex Stop or
	// Gemini AfterAgent. Downstream readers can distinguish via
	// source_hook without parsing the client's hook envelope.
	if client == "gemini" {
		ctx = apptypes.WithSourceHook(ctx, "after_agent")
	} else {
		ctx = apptypes.WithSourceHook(ctx, "stop")
	}

	payload, err := readHookPayload(input)
	if err != nil {
		return false, "", err
	}
	ctx = withResolvedHookDelivery(ctx, payload, client)
	if len(blocks) == 0 {
		extractor, ok := transcriptExtractorFor(client)
		if !ok {
			// Unknown client — silently skip so a packaged hook invoking an
			// unsupported client never aborts the host's Stop / SessionEnd
			// hook. New clients must register an extractor in
			// `transcriptExtractorFor` before their hook is wired.
			return false, "", nil
		}
		if client == claudeHookClient && isHookSpoolReplay(ctx) {
			extractor = extractReplayedClaudeTranscript
		}
		extracted, ok := extractor(payload)
		if !ok || len(extracted) == 0 {
			return false, "", nil
		}
		blocks = extracted
	}
	// Serialize the structured blocks into the canonical JSON
	// envelope Traceary persists for kind=transcript bodies. Readers
	// that consume blocks (replay, future memory extraction) get the
	// preserved thinking/text boundaries; legacy readers fall back
	// through apptypes.ExtractPlainBody.
	body, err := apptypes.MarshalEventBodyBlocks(blocks)
	if err != nil {
		return false, "", xerrors.Errorf("failed to serialize transcript blocks: %w", err)
	}
	// Transcript bodies can echo secrets the assistant saw earlier in
	// the turn (API keys from .env, Bearer tokens from header dumps,
	// private keys pasted into chat). Hand the operator-configured
	// extra_redact_patterns to EventUsecase.Log; the usecase parses
	// the JSON envelope, applies built-in + extra redactors to each
	// block's text field, and re-serializes — so the structure stays
	// intact for block-aware downstream readers.
	logCfg := apptypes.NewLogRedactionBuilder().
		ExtraRedactPatterns(c.extraRedactPatterns).
		StructuredRules(c.structuredRedactRules).
		Build()

	sessionID, err := resolveHookTranscriptSessionIDFunc(ctx, payload, client)
	if err != nil {
		return false, "", err
	}
	if sessionID == "" {
		return false, "", nil
	}
	workspace, err := resolveHookWorkspace(ctx, payload, client, true)
	if err != nil {
		return false, "", err
	}
	agent, err := resolveHookAgent(client, payload)
	if err != nil {
		return false, "", err
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return false, "", err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return false, "", xerrors.Errorf("failed to initialize store: %w", err)
	}
	wrote, err := c.event.Log(ctx, body, types.EventKindTranscript, types.Client("hook"), agent, sessionID, workspace, logCfg)
	if err != nil {
		return false, "", xerrors.Errorf("failed to record hook transcript: %w", err)
	}
	eventID := ""
	if event := wrote.Event(); event != nil {
		eventID = event.EventID().String()
	}
	return true, eventID, nil
}

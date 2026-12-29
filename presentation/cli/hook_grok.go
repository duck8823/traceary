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
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
)

const grokHookClient = "grok"

// newHookGrokCommand wires the native Grok Build hook protocol boundary. The
// adapter consumes the live-observed camelCase payload and delegates Traceary
// event semantics to the existing shared hook runtime.
func (c *RootCLI) newHookGrokCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "grok <session-start|user-prompt-submit|pre-tool-use|post-tool-use|stop|pre-compact|post-compact>",
		Short:  "Runtime entrypoints for Grok Build hooks",
		Hidden: true,
	}
	cmd.AddCommand(c.newHookGrokEventCommand("session-start", c.runHookGrokSessionStart))
	cmd.AddCommand(c.newHookGrokEventCommand("user-prompt-submit", c.runHookGrokUserPromptSubmit))
	cmd.AddCommand(c.newHookGrokEventCommand("pre-tool-use", c.runHookGrokPreToolUse))
	cmd.AddCommand(c.newHookGrokEventCommand("post-tool-use", c.runHookGrokPostToolUse))
	cmd.AddCommand(c.newHookGrokEventCommand("stop", c.runHookGrokStop))
	cmd.AddCommand(c.newHookGrokEventCommand("pre-compact", c.runHookGrokPreCompact))
	cmd.AddCommand(c.newHookGrokEventCommand("post-compact", c.runHookGrokPostCompact))
	cmd.AddCommand(c.newHookGrokTranscriptWorkerCommand())
	return cmd
}

func (c *RootCLI) runHookGrokPreCompact(ctx context.Context, _ io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	return c.runHookGrokCompact(ctx, input, "pre-compact", dbPath)
}

func (c *RootCLI) runHookGrokPostCompact(ctx context.Context, _ io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	return c.runHookGrokCompact(ctx, input, "post-compact", dbPath)
}

func (c *RootCLI) runHookGrokCompact(ctx context.Context, input io.Reader, action string, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	normalized, err := normalizeGrokHookPayload(input)
	if err != nil {
		return err
	}
	normalized, err = ensureGrokCompactTrigger(normalized)
	if err != nil {
		return err
	}
	return c.runHookCompact(ctx, nil, bytes.NewReader(normalized), grokHookClient, action, dbPath)
}

func ensureGrokCompactTrigger(payload []byte) ([]byte, error) {
	var normalized map[string]any
	if err := json.Unmarshal(payload, &normalized); err != nil {
		return nil, xerrors.Errorf("failed to decode normalized Grok compact payload: %w", err)
	}
	trigger, ok := normalized["trigger"].(string)
	if !ok || strings.TrimSpace(trigger) == "" {
		normalized["trigger"] = "unavailable"
	}
	encoded, err := marshalStableJSON(normalized)
	if err != nil {
		return nil, xerrors.Errorf("failed to normalize Grok compact trigger: %w", err)
	}
	return encoded, nil
}

func (c *RootCLI) newHookGrokEventCommand(
	action string,
	run func(context.Context, io.Writer, io.Reader, string) error,
) *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:    action,
		Short:  "Record Grok Build " + action + " hook events",
		Hidden: true,
		Args:   noArgsLocalized(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runHookDurably(cmd.Context(), "grok "+action, hookInvocationSpec{
				Command: "grok",
				Client:  grokHookClient,
				Action:  action,
				DBPath:  dbPath,
			}, cmd.InOrStdin(), func(input io.Reader) error {
				return run(cmd.Context(), cmd.OutOrStdout(), input, dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	return cmd
}

func (c *RootCLI) runHookGrokSessionStart(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	normalized, err := normalizeGrokHookPayload(input)
	if err != nil {
		return err
	}
	if strings.TrimSpace(hookPayloadString(normalized, "session_id", "")) == "" {
		return nil
	}
	// SessionStart stdout is the wake-injection channel for Grok (#1684).
	return c.runHookSession(ctx, output, bytes.NewReader(normalized), grokHookClient, "start", dbPath)
}

func (c *RootCLI) runHookGrokUserPromptSubmit(ctx context.Context, _ io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	normalized, err := normalizeGrokHookPayload(input)
	if err != nil {
		return err
	}
	return c.runHookPrompt(ctx, bytes.NewReader(normalized), grokHookClient, dbPath)
}

// PreToolUse is intentionally a validation-only boundary. Grok's verified
// PostToolUse payload already carries both input and result, so recording here
// would duplicate the completed audit. Exit 0 with no stdout is fail-open.
func (c *RootCLI) runHookGrokPreToolUse(_ context.Context, _ io.Writer, input io.Reader, _ string) error {
	_, err := normalizeGrokHookPayload(input)
	return err
}

func (c *RootCLI) runHookGrokPostToolUse(ctx context.Context, _ io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	normalized, err := normalizeGrokHookPayload(input)
	if err != nil {
		return err
	}
	return c.runHookAudit(ctx, bytes.NewReader(normalized), grokHookClient, dbPath)
}

func (c *RootCLI) runHookGrokStop(ctx context.Context, output io.Writer, input io.Reader, dbPath string) error {
	ctx = withHookSpoolReceipt(ctx, input)
	normalized, err := normalizeGrokHookPayload(input)
	if err != nil {
		return err
	}
	sessionID := hookPayloadString(normalized, "session_id", "")
	var transcriptErr error
	blocks, ready := extractGrokTranscript(normalized)
	if ready {
		// Persist the blocks this readiness check just read. Re-extracting
		// through runHookTranscript can fail-soft if the wire log is
		// truncated, rewritten, or removed between the two reads, and the
		// Stop path used to treat that as "nothing to schedule" (#1713).
		var recorded bool
		recorded, _, transcriptErr = c.runHookTranscriptWithBlocks(ctx, bytes.NewReader(normalized), grokHookClient, dbPath, blocks)
		if transcriptErr != nil {
			slog.Debug("grok stop transcript failed", "session_id", sessionID, "error", transcriptErr)
		}
		if output != nil && recorded {
			req, ok := c.consolidationRequestIfDue(ctx, grokHookClient, normalized, dbPath)
			if ok && c.recordConsolidationRequest(ctx, req, types.ConsolidationDeliveryAdditionalContext) {
				if envelope, writeOK := grokStopEnvelope(req, true); writeOK {
					if writeErr := writeGrokStopJSON(output, envelope); writeErr != nil {
						slog.Debug("grok stop consolidation envelope failed",
							"session_id", sessionID, "error", writeErr)
					}
				}
			}
		}
		if !recorded && hookPayloadString(normalized, "transcript_path", "") != "" {
			if scheduleErr := c.scheduleHookGrokTranscript(ctx, normalized, dbPath); scheduleErr != nil {
				slog.Debug("grok stop transcript scheduling failed", "session_id", sessionID, "error", scheduleErr)
				transcriptErr = errors.Join(transcriptErr, scheduleErr)
			}
		}
	} else if hookPayloadString(normalized, "transcript_path", "") != "" {
		transcriptErr = c.scheduleHookGrokTranscript(ctx, normalized, dbPath)
		if transcriptErr != nil {
			slog.Debug("grok stop transcript scheduling failed", "session_id", sessionID, "error", transcriptErr)
		}
	}
	boundaryErr := c.runHookSession(ctx, nil, bytes.NewReader(normalized), grokHookClient, "stop", dbPath)
	var usageErr error
	if !isTracearyOwnedGrokOneShot() && c.grokUsage != nil {
		sessionID, resolveErr := resolveHookSessionID(ctx, normalized, grokHookClient)
		if resolveErr != nil {
			usageErr = resolveErr
		} else if sessionID != "" {
			promptID := strings.TrimSpace(hookPayloadString(normalized, "prompt_id", ""))
			deliveryID := ""
			if promptID != "" {
				deliveryID = "prompt_id:" + promptID
			}
			if deliveryID != "" {
				resolvedDBPath, pathErr := resolveDBPath(dbPath)
				if pathErr != nil {
					usageErr = pathErr
				} else if c.storeManagement == nil {
					usageErr = xerrors.Errorf("usage capture store dependency is not configured")
				} else {
					c.applyDatabasePath(resolvedDBPath)
					if initializeErr := c.storeManagement.Initialize(ctx); initializeErr != nil {
						usageErr = xerrors.Errorf("failed to initialize store: %w", initializeErr)
					} else {
						_, usageErr = c.grokUsage.CaptureHookUnavailable(ctx, usecase.GrokUsageCaptureInput{
							SessionID:  sessionID,
							DeliveryID: deliveryID,
						})
					}
				}
			}
		}
	}
	return errors.Join(transcriptErr, boundaryErr, usageErr)
}

func grokStopEnvelope(req consolidationRequest, ok bool) (map[string]any, bool) {
	if !ok {
		return nil, false
	}
	return map[string]any{
		"decision": "block",
		"reason":   formatConsolidationReason(req.SessionID, req.Result, req.AtEventID),
	}, true
}

func writeGrokStopJSON(output io.Writer, value map[string]any) error {
	if output == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return xerrors.Errorf("failed to marshal grok stop envelope: %w", err)
	}
	if _, err := output.Write(encoded); err != nil {
		return xerrors.Errorf("failed to write grok stop envelope: %w", err)
	}
	return nil
}

func isTracearyOwnedGrokOneShot() bool {
	return strings.TrimSpace(os.Getenv(grokUsageModeEnvKey)) == grokUsageModeOneShot &&
		explicitOneShotRuntimeSessionID() != ""
}

// normalizeGrokHookPayload maps only fields proven by the versioned live
// contract into the shared snake_case hook envelope. Unknown fields remain at
// the host boundary and unavailable events are not synthesized.
func normalizeGrokHookPayload(input io.Reader) ([]byte, error) {
	payload, err := readHookPayload(input)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(payload)) == 0 {
		return []byte("{}"), nil
	}

	var source map[string]any
	if err := json.Unmarshal(payload, &source); err != nil {
		return nil, xerrors.Errorf("failed to decode Grok hook payload: %w", err)
	}
	normalized := map[string]any{}
	copyGrokHookField(normalized, "session_id", source, "sessionId")
	copyGrokHookField(normalized, "cwd", source, "cwd")
	if _, ok := normalized["cwd"]; !ok {
		copyGrokHookField(normalized, "cwd", source, "workspaceRoot")
	}
	copyGrokHookField(normalized, "transcript_path", source, "transcriptPath")
	copyGrokHookField(normalized, "prompt", source, "prompt")
	copyGrokHookField(normalized, "prompt_id", source, "promptId")
	copyGrokHookField(normalized, "trigger", source, "source")
	copyGrokHookField(normalized, "tool_name", source, "toolName")
	copyGrokHookField(normalized, "tool_use_id", source, "toolUseId")
	copyGrokHookField(normalized, "tool_input", source, "toolInput")
	copyGrokHookField(normalized, "tool_response", source, "toolResult")
	copyGrokHookField(normalized, "stop_hook_active", source, "stop_hook_active")
	copyGrokHookField(normalized, "stop_hook_active", source, "stopHookActive")
	if failureKind := grokToolFailureKind(source["toolResult"]); failureKind != "" {
		// The shared audit path needs only a structural failure signal. Keep the
		// fixed class here and preserve/redact the full result through
		// tool_response rather than duplicating a host path in the error field.
		normalized["error"] = "grok tool result: " + failureKind
		if failureKind == "PermissionDenied" {
			normalized["failure_reason"] = "hook_denied"
		}
	}

	encoded, err := marshalStableJSON(normalized)
	if err != nil {
		return nil, xerrors.Errorf("failed to normalize Grok hook payload: %w", err)
	}
	return encoded, nil
}

func copyGrokHookField(target map[string]any, targetName string, source map[string]any, sourceName string) {
	value, ok := source[sourceName]
	if !ok || value == nil {
		return
	}
	if stringValue, ok := value.(string); ok && strings.TrimSpace(stringValue) == "" {
		return
	}
	target[targetName] = value
}

func grokToolFailureKind(result any) string {
	object, ok := result.(map[string]any)
	if !ok {
		return ""
	}
	for _, kind := range []string{"FileNotFound", "PermissionDenied"} {
		if value, exists := object[kind]; exists && value != nil {
			if text, isString := value.(string); !isString || strings.TrimSpace(text) != "" {
				return kind
			}
		}
	}
	return ""
}

type grokTranscriptUpdate struct {
	Method string `json:"method"`
	Params struct {
		Update struct {
			SessionUpdate string `json:"sessionUpdate"`
			Content       struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
		Meta struct {
			PromptID string `json:"promptId"`
		} `json:"_meta"`
	} `json:"params"`
}

type grokTranscriptDisposition string

const (
	grokTranscriptReady       grokTranscriptDisposition = "ready"
	grokTranscriptDelayed     grokTranscriptDisposition = "delayed"
	grokTranscriptUnavailable grokTranscriptDisposition = "unavailable"
	grokTranscriptMalformed   grokTranscriptDisposition = "malformed"
)

// extractGrokTranscript reads Grok's updates.jsonl and joins the streamed
// agent_message_chunk rows for the Stop payload's promptId. Thought and tool
// rows are intentionally excluded from the persisted assistant transcript.
func extractGrokTranscript(payload []byte) ([]apptypes.EventBodyBlock, bool) {
	blocks, disposition := inspectGrokTranscript(payload)
	return blocks, disposition == grokTranscriptReady
}

// inspectGrokTranscript classifies only the availability of the final
// agent-message boundary. It deliberately does not surface a source path or
// body in its result: callers use the body only when ready, and queue
// diagnostics retain only the body-free disposition.
func inspectGrokTranscript(payload []byte) ([]apptypes.EventBodyBlock, grokTranscriptDisposition) {
	path := strings.TrimSpace(hookPayloadString(payload, "transcript_path", ""))
	if path == "" {
		return nil, grokTranscriptUnavailable
	}
	targetPromptID := strings.TrimSpace(hookPayloadString(payload, "prompt_id", ""))

	file, err := os.Open(path) // #nosec G304 -- path supplied by the Grok Stop hook
	if err != nil {
		slog.Debug("failed to open Grok transcript file", "path", path, "error", err)
		return nil, grokTranscriptUnavailable
	}
	defer func() { _ = file.Close() }()

	chunks := map[string]*strings.Builder{}
	lastPromptID := ""
	nonEmptyRows := 0
	malformedRows := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		nonEmptyRows++
		var row grokTranscriptUpdate
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			malformedRows++
			continue
		}
		if row.Method != "session/update" || row.Params.Update.SessionUpdate != "agent_message_chunk" || row.Params.Update.Content.Type != "text" {
			continue
		}
		promptID := strings.TrimSpace(row.Params.Meta.PromptID)
		if promptID == "" {
			continue
		}
		builder := chunks[promptID]
		if builder == nil {
			builder = &strings.Builder{}
			chunks[promptID] = builder
		}
		builder.WriteString(row.Params.Update.Content.Text)
		lastPromptID = promptID
	}
	if err := scanner.Err(); err != nil {
		slog.Debug("failed while scanning Grok transcript file", "path", path, "error", err)
		return nil, grokTranscriptMalformed
	}
	if targetPromptID == "" {
		targetPromptID = lastPromptID
	}
	builder := chunks[targetPromptID]
	if builder == nil {
		if nonEmptyRows > 0 && malformedRows == nonEmptyRows {
			return nil, grokTranscriptMalformed
		}
		return nil, grokTranscriptDelayed
	}
	text := strings.TrimSpace(builder.String())
	if text == "" {
		return nil, grokTranscriptDelayed
	}
	blocks := []apptypes.EventBodyBlock{{Type: apptypes.EventBodyBlockTypeText, Text: text}}
	// Tests replace the wire log after this read to pin that Stop/queue
	// persist these blocks and do not re-extract (#1713).
	invokeAfterInspectGrokTranscriptHook()
	return blocks, grokTranscriptReady
}

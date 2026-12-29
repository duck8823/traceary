package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	apptypes "github.com/duck8823/traceary/application/types"
	"golang.org/x/xerrors"
)

const (
	hookSpoolSchemaVersion = 1
	// hookSpoolReplayBatchLimit is the minimum opportunistic drain batch when
	// remaining host budget is outside the low-headroom window.
	hookSpoolReplayBatchLimit = 5
	// hookSpoolReplayBacklogCap is the maximum opportunistic drain batch when
	// pending backlog is large. Time allowance still wins (0 / 1 in reserve).
	hookSpoolReplayBacklogCap = 32
	// hookSpoolRetryLimit is the maximum number of delivery attempts for a
	// replayable spool record (first delivery + 2 retries). After this many
	// failed attempts the record is retained under spool/dead/ and excluded
	// from opportunistic drain so poison records cannot consume the batch.
	hookSpoolRetryLimit = 3
	// packagedHostBudget is the documented packaged host hook timeout. When
	// ctx has no deadline, remaining drain headroom is measured against this.
	packagedHostBudget = 10 * time.Second
	// hookSpoolDrainReserve is headroom kept for process exit after current
	// delivery. Opportunistic drain is skipped once remaining time is at or
	// below this reserve.
	hookSpoolDrainReserve = 2 * time.Second
	// hookSpoolDrainLowHeadroom is the remaining-time band where drain may
	// replay a single backlog record only (not a full batch).
	hookSpoolDrainLowHeadroom = 4 * time.Second
	// Packaged host hook budgets are 10 seconds. An in-flight record older than
	// one minute belongs to a process that did not finish its normal
	// success/failure transition and is safe to make replayable.
	hookSpoolInflightStaleAge = time.Minute
	// hookSpoolTmpStaleAge is how old a write-rename leftover (*.tmp) must
	// be before doctor counts it as stale_inflight. The publish window is
	// seconds; one hour is a generous bound so a live writer is never
	// counted (#2115).
	hookSpoolTmpStaleAge = time.Hour
	hookSpoolDeadDirName = "dead"
	// Dead-letter is append-only unless the operator runs doctor --fix, which
	// requeues recoverable records and prunes aged ones that carry no fact.
	hookSpoolDeadWarnCount    = 100
	hookSpoolDeadWarnBytes    = 10 * 1024 * 1024
	hookSpoolDeadRetention    = 14 * 24 * time.Hour
	hookSpoolDeadPruneLimit   = 200
	hookSpoolDeadRequeueLimit = 200
	// hookSpoolDeadRequeueDoctorWall bounds one whole doctor --fix apply
	// phase: dead-letter requeue, pending drain, and any later auto-fixes
	// share a single deadline. The per-batch cap stays
	// hookSpoolDeadRequeueLimit; loops continue while headroom remains,
	// matching hook-state residue / extract queue. The drain checks the wall
	// before each claim, so one in-flight replay may finish past the wall
	// (one-record slack) but a new SQLite replay never starts after it.
	hookSpoolDeadRequeueDoctorWall = 45 * time.Second
	// Claimed paths are pending/*.json.claim-<rand> so listHookSpoolRecordPaths
	// (suffix .json only) cannot pick them up while another process owns them.
	hookSpoolClaimMarker = ".claim-"
)

// hookSpoolDrainAllowance returns how many backlog records opportunistic drain
// may attempt given remaining host budget. Pure policy: no I/O.
//
//	remaining <= 2s → 0 (keep drainReserve for exit)
//	remaining <  4s → 1 (low headroom)
//	otherwise       → hookSpoolReplayBatchLimit
func hookSpoolDrainAllowance(remaining time.Duration) int {
	if remaining <= hookSpoolDrainReserve {
		return 0
	}
	if remaining < hookSpoolDrainLowHeadroom {
		return 1
	}
	return hookSpoolReplayBatchLimit
}

// hookSpoolBacklogDrainLimit scales opportunistic drain with pending count
// while preserving the 0 / 1 time-allowance bands.
func hookSpoolBacklogDrainLimit(pending int, remaining time.Duration) int {
	allowance := hookSpoolDrainAllowance(remaining)
	if allowance <= 1 {
		return allowance
	}
	if pending < 0 {
		pending = 0
	}
	scaled := pending / 100
	if scaled < hookSpoolReplayBatchLimit {
		scaled = hookSpoolReplayBatchLimit
	}
	if scaled > hookSpoolReplayBacklogCap {
		scaled = hookSpoolReplayBacklogCap
	}
	return scaled
}

// hookSpoolDrainRemaining is the wall-clock budget left for opportunistic
// drain. Prefer an explicit ctx deadline when the host provided one; otherwise
// assume the packaged 10s budget from startedAt.
func hookSpoolDrainRemaining(ctx context.Context, startedAt, now time.Time) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline.Sub(now)
	}
	return packagedHostBudget - now.Sub(startedAt)
}

type hookInvocationSpec struct {
	Command string
	Client  string
	Action  string
	DBPath  string
}

type hookSpoolRecord struct {
	SchemaVersion int       `json:"schema_version"`
	Command       string    `json:"command"`
	Client        string    `json:"client"`
	Action        string    `json:"action,omitempty"`
	DBPath        string    `json:"db_path,omitempty"`
	Payload       string    `json:"payload"`
	CreatedAt     time.Time `json:"created_at"`
	ReceiptID     string    `json:"receipt_id,omitempty"`
	// Private acquisition metadata: absent is legacy, empty is pinned unknown.
	ResolvedWorkspace      *string `json:"resolved_workspace,omitempty"`
	WorkspaceCaptureFailed bool    `json:"workspace_capture_failed,omitempty"`
	// AttemptCount tracks failed replay/requeue attempts. Missing field = 0
	// (never classified as a failed replay). schema_version stays 1.
	AttemptCount int `json:"attempt_count,omitempty"`
	// RequeueCount is how often doctor --fix moved the record out of dead/.
	RequeueCount int `json:"requeue_count,omitempty"`
	// WaitCount is how many delayed attempts a busy store has cost the record.
	WaitCount int `json:"wait_count,omitempty"`
	// LastError is the most recent replay/requeue failure message. Doctor must
	// never print payload bodies; this field is for operator inspection only.
	LastError string `json:"last_error,omitempty"`
	Path      string `json:"-"`
}

// shouldDeadLetter reports whether a spool record with the given attempt count
// has exhausted hookSpoolRetryLimit and must leave the replayable queue.
func shouldDeadLetter(attempt int) bool {
	return attempt >= hookSpoolRetryLimit
}

// explicitHookPayloadReader tells readHookPayload that the bytes came from a
// durable spool wrapper and must take precedence over TRACEARY_HOOK_INPUT.
type explicitHookPayloadReader struct {
	*bytes.Reader
	receiptID string
	workspace hookWorkspaceCapture
}
type hookSpoolReceiptContextKey struct{}

// hookSpoolReplayContextKey marks a delivery drained from the backlog. It may
// belong to another session than the process that replays it.
type hookSpoolReplayContextKey struct{}

func isHookSpoolReplay(ctx context.Context) bool {
	replay, _ := ctx.Value(hookSpoolReplayContextKey{}).(bool)
	return replay
}

// withHookSpoolReceipt also carries the trusted workspace acquisition across
// native normalization and reader re-wrapping. Plain readers preserve context.
func withHookSpoolReceipt(ctx context.Context, input io.Reader) context.Context {
	if reader, ok := input.(*explicitHookPayloadReader); ok {
		if reader.receiptID != "" {
			ctx = context.WithValue(ctx, hookSpoolReceiptContextKey{}, reader.receiptID)
		}
		if reader.workspace.value != nil || reader.workspace.failed {
			ctx = context.WithValue(ctx, hookWorkspaceCaptureContextKey{}, reader.workspace)
		}
	}
	return ctx
}

func newExplicitHookPayloadReader(payload []byte, receipt ...string) io.Reader {
	reader := &explicitHookPayloadReader{Reader: bytes.NewReader(payload)}
	if len(receipt) > 0 {
		reader.receiptID = receipt[0]
	}
	return reader
}

func (c *RootCLI) runHookDurably(
	ctx context.Context,
	name string,
	spec hookInvocationSpec,
	input io.Reader,
	run func(io.Reader) error,
) error {
	return runHookBestEffort(name, func() error {
		startedAt := time.Now()
		payload, err := readHookPayload(input)
		if err != nil {
			return err
		}
		// Acquire before any handler side effect; durable replay reuses it.
		var receipt [16]byte
		if _, err := rand.Read(receipt[:]); err != nil {
			return xerrors.Errorf("failed to acquire spool receipt: %w", err)
		}
		record := hookSpoolRecord{
			SchemaVersion: hookSpoolSchemaVersion,
			Command:       strings.TrimSpace(spec.Command),
			Client:        strings.TrimSpace(spec.Client),
			Action:        strings.TrimSpace(spec.Action),
			DBPath:        strings.TrimSpace(spec.DBPath),
			Payload:       string(payload),
			CreatedAt:     time.Now().UTC(),
			ReceiptID:     "spool:" + hex.EncodeToString(receipt[:]),
		}
		capture := captureHookWorkspace(ctx, spec, payload)
		record.ResolvedWorkspace = capture.value
		record.WorkspaceCaptureFailed = capture.failed
		path, err := persistCurrentHookSpoolRecord(record)
		if err != nil {
			// Preserve existing fail-soft behavior when the state directory is
			// unavailable. The operational error remains visible in debug logs;
			// successful persistence is the timeout-kill guarantee.
			slog.Debug("hook spool persistence failed", "command", spec.Command, "client", spec.Client, "error", err)
			primaryErr := run(record.payloadReader())
			if primaryErr == nil {
				c.deliverHookObservation(ctx, startedAt, spec, record)
			}
			return primaryErr
		}
		if err := ctx.Err(); err != nil {
			if promoteErr := promoteCurrentHookSpoolRecord(path); promoteErr != nil && !os.IsNotExist(promoteErr) {
				slog.Debug("cancelled current hook spool promotion failed", "path", path, "error", promoteErr)
			}
			return xerrors.Errorf("hook context cancelled after spool persistence: %w", err)
		}
		if err := run(record.payloadReader()); err != nil {
			if promoteErr := promoteCurrentHookSpoolRecord(path); promoteErr != nil && !os.IsNotExist(promoteErr) {
				slog.Debug("failed current hook spool promotion failed", "path", path, "error", promoteErr)
			}
			var pending *apptypes.StoreMaintenancePendingError
			if errors.As(err, &pending) {
				// Persist+promote already happened. Return host success without
				// clearing the spool or entering the opportunistic drain.
				return nil
			}
			return err
		}
		if err := clearCurrentHookSpoolRecord(path); err != nil {
			return xerrors.Errorf("failed to clear committed hook spool record: %w", err)
		}
		c.deliverHookObservation(ctx, startedAt, spec, record)
		// The current delivery is committed and its spool record is cleared
		// before backlog work can consume the remaining host timeout. Replay is
		// opportunistic and budget-capped: failures remain durable and never
		// change current delivery success. Drain is skipped entirely when the
		// remaining budget is inside the reserve window so host watchdogs do
		// not kill an already-successful hook.
		if !boundedPassiveHook(spec) && ctx.Err() == nil {
			if hookSpoolDrainEntryProbe != nil {
				hookSpoolDrainEntryProbe()
			}
			remaining := hookSpoolDrainRemaining(ctx, startedAt, time.Now())
			pending, pendingErr := countHookSpoolPendingPaths(time.Now().UTC())
			if pendingErr != nil {
				slog.Debug("hook spool drain pending count failed", "error", pendingErr)
				pending = 0
			}
			limit := hookSpoolBacklogDrainLimit(pending, remaining)
			if limit > 0 {
				if replayed, failed := c.drainHookSpoolRecords(ctx, limit); replayed > 0 || failed > 0 {
					slog.Debug("hook spool drain", "replayed", replayed, "failed", failed, "limit", limit, "pending", pending, "drained", replayed)
				}
			}
		}
		return nil
	})
}

// hookSpoolDrainEntryProbe fires when the opportunistic drain block is
// entered. Tests use it to prove the deferred maintenance-pending path
// never drains.
var hookSpoolDrainEntryProbe func()

type hookSpoolDrainResult struct {
	Replayed   int
	Failed     int
	Unreadable int
	Remaining  int
	// Halted is the store state that stopped the drain. The records are not at
	// fault, so the one being replayed went back without a failed attempt.
	Halted error
	Err    error
}

func (r *hookSpoolDrainResult) add(next hookSpoolDrainResult) {
	r.Replayed += next.Replayed
	r.Failed += next.Failed
	r.Unreadable += next.Unreadable
	r.Remaining = next.Remaining
	r.Halted = next.Halted
	r.Err = next.Err
}

// drainHookSpoolRecords replays up to limit pending spool records in filename
// queue order. A record is removed only after replay returns nil. A failed
// record increments attempt_count and is either moved to the retry tail or,
// after hookSpoolRetryLimit attempts, made to wait when the store was busy or
// retained under spool/dead/ otherwise. Returns counts of successful replays and
// retained failures.
func (c *RootCLI) drainHookSpoolRecords(ctx context.Context, limit int) (replayed, failed int) {
	result := c.drainHookSpoolRecordsDetailed(ctx, limit, hookSpoolDrainPolicy{})
	// Preserve the legacy aggregate used by opportunistic debug logging while
	// the structured result keeps replay failures and unreadable records
	// disjoint.
	return result.Replayed, result.Failed + result.Unreadable
}

// drainHookSpoolRecordsUntil gives every pending record one attempt, then
// repeats while a pass still replays something. It ends when the queue is empty
// or the shared doctor --fix deadline is reached. The deadline is taken by the caller
// (fixHookSpoolRequeueThenDrain) so requeue and drain share one wall; a zero
// deadline disables the wall check.
func (c *RootCLI) drainHookSpoolRecordsUntil(ctx context.Context, pending int, policy hookSpoolDrainPolicy) hookSpoolDrainResult {
	aggregated := hookSpoolDrainResult{}
	remaining := pending
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			aggregated.Err = xerrors.Errorf("hook spool drain cancelled: %w", err)
			return aggregated
		}
		if policy.expired() {
			aggregated.Remaining = remaining
			return aggregated
		}
		// One pass lists the queue once, so a failed record cannot take the turn
		// of an untried one.
		result := c.drainHookSpoolRecordsDetailed(ctx, remaining, policy)
		if result.Err != nil {
			aggregated.add(result)
			return aggregated
		}
		if result.Replayed == 0 && aggregated.Replayed > 0 {
			// The pass only retried records that were already counted.
			result.Failed, result.Unreadable = 0, 0
		}
		aggregated.add(result)
		if result.Replayed == 0 || result.Halted != nil {
			return aggregated
		}
		remaining = result.Remaining
	}
	return aggregated
}

func (c *RootCLI) drainHookSpoolRecordsDetailed(ctx context.Context, limit int, policy hookSpoolDrainPolicy) hookSpoolDrainResult {
	now := time.Now().UTC()
	if err := recoverStaleCurrentHookSpoolRecords(now); err != nil {
		return hookSpoolDrainResult{Err: err}
	}
	if err := recoverStaleClaimedHookSpoolRecords(now); err != nil {
		return hookSpoolDrainResult{Err: err}
	}
	if limit <= 0 {
		remaining, err := countHookSpoolPendingPaths(now)
		return hookSpoolDrainResult{Remaining: remaining, Err: err}
	}
	paths, err := listHookSpoolRecordPaths()
	if err != nil {
		return hookSpoolDrainResult{Err: err}
	}
	result := hookSpoolDrainResult{}
	claimed := 0
	for _, path := range paths {
		if claimed >= limit {
			break
		}
		if err := ctx.Err(); err != nil {
			break
		}
		// Doctor --fix wall: stop before claiming the next record once the
		// shared deadline is reached. An in-flight replay is never cancelled
		// mid-SQLite write (one-record slack); unclaimed records stay pending
		// and are counted in Remaining below.
		if policy.expired() {
			break
		}
		if !policy.selects(path, now) {
			continue
		}
		// Exclusive claim via same-directory rename (CAS). Concurrent drainers
		// that lose the race see IsNotExist and skip — no shared mutex.
		claimedPath, ok, claimErr := claimHookSpoolRecord(path)
		if claimErr != nil {
			slog.Debug("hook spool claim failed", "path", path, "error", claimErr)
			continue
		}
		if !ok {
			continue
		}
		claimed++
		record, readable, loadErr := loadClaimedHookSpoolRecord(claimedPath, readHookSpoolFile)
		if loadErr != nil || !readable {
			result.Unreadable++
			if requeueErr := requeueHookSpoolRecord(claimedPath, "unreadable hook spool record"); requeueErr != nil {
				slog.Debug("unreadable hook spool requeue failed", "path", claimedPath, "error", requeueErr)
			}
			continue
		}
		// Crash-safety: claimed records already at the retry cap still must
		// leave the replay queue without consuming a delivery attempt.
		if shouldDeadLetter(record.AttemptCount) {
			if moveErr := renameHookSpoolRecordToDead(claimedPath); moveErr != nil {
				slog.Debug("terminal hook spool claim move failed", "path", claimedPath, "error", moveErr)
			}
			continue
		}
		if err := c.replayHookSpoolRecord(ctx, record); err != nil {
			if isHookSpoolStoreUnavailable(err) {
				if renameErr := os.Rename(claimedPath, path); renameErr != nil {
					slog.Debug("hook spool claim release failed", "path", claimedPath, "error", renameErr)
				}
				slog.Debug("hook spool drain stopped: store unavailable", "error", err)
				result.Halted = err
				break
			}
			result.Failed++
			slog.Debug("hook spool replay failed", "path", claimedPath, "command", record.Command, "client", record.Client, "error", err)
			// Observed last_error classes that still hit this path and
			// eventually dead-letter after the retry cap:
			//  1. "invalid Kimi usage record metadata" — still fail-closed
			//     for broken turn records (non-turn scopes are skipped)
			//  2. "conflicting duplicate Claude assistant usage" — historical
			//     last_error; Load now keeps first-seen and continues
			if requeueErr := requeueHookSpoolRecord(claimedPath, err.Error()); requeueErr != nil {
				slog.Debug("failed hook spool requeue failed", "path", claimedPath, "error", requeueErr)
			}
			if policy.stopsAfter(err) {
				break
			}
			continue
		}
		if err := os.Remove(claimedPath); err != nil && !os.IsNotExist(err) {
			result.Failed++
			slog.Debug("hook spool clear failed after replay", "path", claimedPath, "error", err)
			if requeueErr := requeueHookSpoolRecord(claimedPath, err.Error()); requeueErr != nil {
				slog.Debug("committed hook spool requeue failed", "path", claimedPath, "error", requeueErr)
			}
			continue
		}
		result.Replayed++
	}
	result.Remaining, result.Err = countHookSpoolRecordPaths()
	return result
}

// Spool replay passes a nil writer, not io.Discard: wake injection (#1684) marks
// the session as injected once it has written, so a discarded write would
// consume the marker and silence the live firing. A nil writer makes injection
// a no-op.
func (c *RootCLI) replayHookSpoolRecord(ctx context.Context, record hookSpoolRecord) error {
	// A backlog record must not inherit another delivery's acquisition context.
	ctx = context.WithValue(ctx, hookWorkspaceCaptureContextKey{}, hookWorkspaceCapture{value: record.ResolvedWorkspace, failed: record.WorkspaceCaptureFailed})
	ctx = context.WithValue(ctx, hookSpoolReceiptContextKey{}, record.ReceiptID)
	ctx = context.WithValue(ctx, hookSpoolReplayContextKey{}, true)
	ctx = apptypes.WithOccurredAt(ctx, record.CreatedAt)
	// Hooks fall back to the session of the current process. For a replay that is
	// the session that drains the backlog, not the one the delivery came from.
	if hookPayloadString([]byte(record.Payload), "session_id", "") == "" &&
		hookPayloadString([]byte(record.Payload), "sessionId", "") == "" &&
		hookPayloadString([]byte(record.Payload), "conversationId", "") == "" {
		return xerrors.New("replayed delivery names no session")
	}
	input := record.payloadReader()
	dbPath := record.DBPath
	client := record.Client
	action := record.Action
	switch strings.TrimSpace(record.Command) {
	case "passive":
		return c.runHookPassive(ctx, input, client, action, dbPath)
	case "session":
		return c.runHookSession(ctx, nil, input, client, action, dbPath)
	case "audit":
		return c.runHookAudit(ctx, input, client, dbPath)
	case "compact":
		return c.runHookCompact(ctx, nil, input, client, action, dbPath)
	case "subagent-start":
		return c.runHookSubagentStart(ctx, input, client, dbPath)
	case "subagent-stop":
		return c.runHookSubagentStop(ctx, input, client, dbPath)
	case "prompt":
		return c.runHookPrompt(ctx, input, client, dbPath)
	case "transcript":
		_, err := c.runHookTranscript(ctx, input, client, dbPath)
		return err
	case "usage":
		return c.runHookUsage(ctx, input, client, dbPath)
	case "antigravity":
		return c.replayAntigravitySpoolRecord(ctx, input, action, dbPath)
	case "grok":
		return c.replayGrokSpoolRecord(ctx, input, action, dbPath)
	case "kimi":
		return c.replayKimiSpoolRecord(ctx, input, action, dbPath)
	case "muse":
		return c.replayMuseSpoolRecord(ctx, input, action, dbPath)
	default:
		return xerrors.Errorf("unsupported hook spool command: %s", record.Command)
	}
}

func (c *RootCLI) replayAntigravitySpoolRecord(ctx context.Context, input io.Reader, action, dbPath string) error {
	switch strings.TrimSpace(action) {
	case "pre-invocation":
		return c.runHookAntigravityPreInvocation(ctx, nil, input, dbPath)
	case "pre-tool-use":
		return c.runHookAntigravityPreToolUse(ctx, nil, input, dbPath)
	case "post-tool-use":
		return c.runHookAntigravityPostToolUse(ctx, nil, input, dbPath)
	case "stop":
		return c.runHookAntigravityStop(ctx, nil, input, dbPath)
	default:
		return xerrors.Errorf("unsupported antigravity spool action: %s", action)
	}
}

func (c *RootCLI) replayGrokSpoolRecord(ctx context.Context, input io.Reader, action, dbPath string) error {
	switch strings.TrimSpace(action) {
	case "session-start":
		return c.runHookGrokSessionStart(ctx, nil, input, dbPath)
	case "user-prompt-submit":
		return c.runHookGrokUserPromptSubmit(ctx, nil, input, dbPath)
	case "pre-tool-use":
		return c.runHookGrokPreToolUse(ctx, nil, input, dbPath)
	case "post-tool-use":
		return c.runHookGrokPostToolUse(ctx, nil, input, dbPath)
	case "stop":
		return c.runHookGrokStop(ctx, nil, input, dbPath)
	case "pre-compact":
		return c.runHookGrokPreCompact(ctx, nil, input, dbPath)
	case "post-compact":
		return c.runHookGrokPostCompact(ctx, nil, input, dbPath)
	default:
		return xerrors.Errorf("unsupported grok spool action: %s", action)
	}
}

// nil writer for the same reason as replayGrokSpoolRecord.
func (c *RootCLI) replayKimiSpoolRecord(ctx context.Context, input io.Reader, action, dbPath string) error {
	switch strings.TrimSpace(action) {
	case "session-start":
		return c.runHookKimiSessionStart(ctx, nil, input, dbPath)
	case "session-end":
		return c.runHookKimiSessionEnd(ctx, nil, input, dbPath)
	case "user-prompt-submit":
		return c.runHookKimiUserPromptSubmit(ctx, nil, input, dbPath)
	case "pre-tool-use":
		return c.runHookKimiPreToolUse(ctx, nil, input, dbPath)
	case "post-tool-use":
		return c.runHookKimiPostToolUse(ctx, nil, input, dbPath)
	case "post-tool-use-failure":
		return c.runHookKimiPostToolUseFailure(ctx, nil, input, dbPath)
	case "stop":
		// Spool replay only needs durable side effects; consolidation is a
		// live host-facing exit and is owned by newHookKimiStopCommand.
		_, _, err := c.runHookKimiStop(ctx, input, dbPath)
		return err

	case "subagent-stop":
		return c.runHookKimiSubagentStop(ctx, nil, input, dbPath)
	case "pre-compact":
		return c.runHookKimiPreCompact(ctx, nil, input, dbPath)
	case "post-compact":
		return c.runHookKimiPostCompact(ctx, nil, input, dbPath)
	default:
		return xerrors.Errorf("unsupported kimi spool action: %s", action)
	}
}

// nil writer for the same reason as replayGrokSpoolRecord. Muse hooks spool
// with Command "muse" (hook_muse.go); without this branch, deferred records
// fail as unsupported hook spool command: muse.
func (c *RootCLI) replayMuseSpoolRecord(ctx context.Context, input io.Reader, action, dbPath string) error {
	switch strings.TrimSpace(action) {
	case "session-start":
		return c.runHookMuseSessionStart(ctx, nil, input, dbPath)
	case "user-prompt-submit":
		return c.runHookMuseUserPromptSubmit(ctx, nil, input, dbPath)
	case "pre-tool-use":
		return c.runHookMusePreToolUse(ctx, nil, input, dbPath)
	case "post-tool-use":
		return c.runHookMusePostToolUse(ctx, nil, input, dbPath)
	case "post-tool-use-failure":
		return c.runHookMusePostToolUseFailure(ctx, nil, input, dbPath)
	case "stop":
		return c.runHookMuseStop(ctx, nil, input, dbPath)
	case "pre-compact":
		return c.runHookMusePreCompact(ctx, nil, input, dbPath)
	case "post-compact":
		return c.runHookMusePostCompact(ctx, nil, input, dbPath)
	default:
		return xerrors.Errorf("unsupported muse spool action: %s", action)
	}
}

func persistHookSpoolRecord(record hookSpoolRecord) (string, error) {
	return persistHookSpoolRecordWithSuffix(record, ".json")
}

func persistCurrentHookSpoolRecord(record hookSpoolRecord) (string, error) {
	return persistHookSpoolRecordWithSuffix(record, ".inflight")
}

func persistHookSpoolRecordWithSuffix(record hookSpoolRecord, suffix string) (string, error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", xerrors.Errorf("failed to create hook spool directory: %w", err)
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", xerrors.Errorf("failed to generate hook spool ID: %w", err)
	}
	base := fmt.Sprintf(
		"%s-%s-%s%s",
		record.CreatedAt.Format("20060102T150405.000000000Z"),
		sanitizeHookStateKey(record.Client),
		hex.EncodeToString(random),
		suffix,
	)
	path := filepath.Join(dir, base)
	tmpPath := path + ".tmp"
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return "", xerrors.Errorf("failed to encode hook spool record: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return "", xerrors.Errorf("failed to write hook spool record: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return "", xerrors.Errorf("failed to publish hook spool record: %w", err)
	}
	return path, nil
}

func replayablePathForCurrentHookSpool(path string) string {
	return strings.TrimSuffix(path, ".inflight") + ".json"
}

func promoteCurrentHookSpoolRecord(path string) error {
	if !strings.HasSuffix(path, ".inflight") {
		return xerrors.New("current hook spool path must end with .inflight")
	}
	if err := os.Rename(path, replayablePathForCurrentHookSpool(path)); err != nil {
		return xerrors.Errorf("failed to promote current hook spool record: %w", err)
	}
	return nil
}

func clearCurrentHookSpoolRecord(path string) error {
	if err := os.Remove(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return xerrors.Errorf("failed to remove in-flight hook spool record: %w", err)
	}
	// A stale-recovery race may already have promoted the record. A successful
	// current commit owns that duplicate and may safely clear it as well.
	if err := os.Remove(replayablePathForCurrentHookSpool(path)); err != nil && !os.IsNotExist(err) {
		return xerrors.Errorf("failed to remove promoted current hook spool record: %w", err)
	}
	return nil
}

func recoverStaleCurrentHookSpoolRecords(now time.Time) error {
	dir, err := hookSpoolDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".inflight") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return xerrors.Errorf("failed to inspect in-flight hook spool record: %w", err)
		}
		if now.Sub(info.ModTime()) < hookSpoolInflightStaleAge {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := promoteCurrentHookSpoolRecord(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// isHookSpoolClaimFile reports whether name is a drain claim
// (basename.json.claim-<rand>) that listHookSpoolRecordPaths must ignore.
func isHookSpoolClaimFile(name string) bool {
	idx := strings.LastIndex(name, hookSpoolClaimMarker)
	if idx < 0 || strings.HasSuffix(name, ".tmp") {
		// A *.claim-*.tmp is an unfinished rewrite. The claim next to it still
		// holds the record, so restoring both would replay it twice.
		return false
	}
	return strings.HasSuffix(name[:idx], ".json")
}

// touchHookSpoolRecord sets the mtime to now. It leaves a symlink alone, because
// os.Chtimes would change the file it points to.
func touchHookSpoolRecord(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err //nolint:wrapcheck // callers test for os.IsNotExist
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	now := time.Now()
	return os.Chtimes(path, now, now) //nolint:wrapcheck // callers test for os.IsNotExist
}

// claimHookSpoolRecord exclusively claims a pending *.json record by renaming
// it to a non-replayable claim path in the same directory. ok=false means
// another worker already claimed or removed the path (lost CAS).
func claimHookSpoolRecord(path string) (claimedPath string, ok bool, err error) {
	if strings.TrimSpace(path) == "" {
		return "", false, xerrors.New("hook spool path is required")
	}
	if !strings.HasSuffix(path, ".json") {
		return "", false, xerrors.New("hook spool claim source must end with .json")
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", false, xerrors.Errorf("failed to generate hook spool claim ID: %w", err)
	}
	claimedPath = path + hookSpoolClaimMarker + hex.EncodeToString(random)
	// Rename preserves the mtime. Bump it first, so that a long-pending record
	// is never visible as a stale claim that another process may restore.
	if err := touchHookSpoolRecord(path); err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		slog.Debug("hook spool claim chtimes failed", "path", path, "error", err)
	}
	if err := os.Rename(path, claimedPath); err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, xerrors.Errorf("failed to claim hook spool record: %w", err)
	}
	return claimedPath, true, nil
}

// recoverStaleClaimedHookSpoolRecords returns claim files left by a killed
// process to the replayable *.json queue after hookSpoolInflightStaleAge.
func recoverStaleClaimedHookSpoolRecords(now time.Time) error {
	dir, err := hookSpoolDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !isHookSpoolClaimFile(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			// Its owner finished after the directory was read.
			continue
		}
		if err != nil {
			return xerrors.Errorf("failed to inspect claimed hook spool record: %w", err)
		}
		if now.Sub(info.ModTime()) < hookSpoolInflightStaleAge {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := releaseStaleClaimedHookSpoolRecord(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func releaseStaleClaimedHookSpoolRecord(claimedPath string) error {
	base := filepath.Base(claimedPath)
	idx := strings.LastIndex(base, hookSpoolClaimMarker)
	if idx < 0 || !strings.HasSuffix(base[:idx], ".json") {
		return xerrors.New("claimed hook spool path is malformed")
	}
	restored := filepath.Join(filepath.Dir(claimedPath), base[:idx])
	if _, err := os.Lstat(restored); err == nil {
		// Basename already occupied; never rename-over another record.
		return renameHookSpoolRecordToRetryTail(claimedPath)
	} else if !os.IsNotExist(err) {
		return xerrors.Errorf("failed to inspect restored hook spool path: %w", err)
	}
	if err := os.Rename(claimedPath, restored); err != nil {
		if os.IsNotExist(err) {
			return xerrors.Errorf("claimed hook spool record disappeared during release: %w", err)
		}
		// Race: basename appeared between Lstat and Rename.
		return renameHookSpoolRecordToRetryTail(claimedPath)
	}
	return nil
}

// loadClaimedHookSpoolRecord reads a path already owned via claimHookSpoolRecord.
// readable=false means the bytes could not be parsed as a schema v1 record
// (caller should dead-letter / requeue without following symlinks).
func loadClaimedHookSpoolRecord(
	claimedPath string,
	readFile func(string) ([]byte, error),
) (hookSpoolRecord, bool, error) {
	data, err := readFile(claimedPath)
	if err != nil {
		return hookSpoolRecord{}, false, err
	}
	var record hookSpoolRecord
	if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != hookSpoolSchemaVersion {
		return hookSpoolRecord{}, false, nil
	}
	record.Path = claimedPath
	return record, true, nil
}

func hookSpoolDir() (string, error) {
	stateDir, err := resolveHookStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(stateDir, "spool"), nil
}

func hookSpoolDeadDir() (string, error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hookSpoolDeadDirName), nil
}

func listHookSpoolRecordPaths() ([]string, error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		// Skip spool/dead/** and any other subdirectory; only top-level
		// replayable *.json files are candidates for drain.
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(paths)
	return paths, nil
}

func countHookSpoolRecordPaths() (int, error) {
	paths, err := listHookSpoolRecordPaths()
	return len(paths), err
}

func countHookSpoolPendingPaths(now time.Time) (int, error) {
	paths, err := listHookSpoolRecordPaths()
	if err != nil {
		return 0, err
	}
	dir, err := hookSpoolDir()
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return len(paths), nil
	}
	if err != nil {
		return 0, xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	count := len(paths)
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".inflight") && !isHookSpoolClaimFile(entry.Name())) {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, xerrors.Errorf("failed to inspect in-flight hook spool record: %w", err)
		}
		if now.Sub(info.ModTime()) >= hookSpoolInflightStaleAge {
			count++
		}
	}
	return count, nil
}

func loadHookSpoolReplayBatch(
	limit int,
	readFile func(string) ([]byte, error),
) ([]hookSpoolRecord, []string, error) {
	if limit <= 0 {
		return nil, nil, nil
	}
	paths, err := listHookSpoolRecordPaths()
	if err != nil {
		return nil, nil, err
	}
	if len(paths) > limit {
		paths = paths[:limit]
	}
	records := make([]hookSpoolRecord, 0, len(paths))
	unreadable := make([]string, 0)
	for _, path := range paths {
		data, err := readFile(path)
		if err != nil {
			unreadable = append(unreadable, path)
			continue
		}
		var record hookSpoolRecord
		if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != hookSpoolSchemaVersion {
			unreadable = append(unreadable, path)
			continue
		}
		// Records already at the retry cap must not consume drain budget.
		// They should already live under spool/dead/; this is a crash-safety filter.
		if shouldDeadLetter(record.AttemptCount) {
			continue
		}
		record.Path = path
		records = append(records, record)
	}
	return records, unreadable, nil
}

// writeHookSpoolRecordAtomic replaces path with the encoded record via
// same-directory tmp + rename so a crash leaves either the previous or the
// new content at path, never two distinct replayable files for one update.
func writeHookSpoolRecordAtomic(path string, record hookSpoolRecord) error {
	return publishHookSpoolRecord(path, record, false)
}

// rewriteHookSpoolRecord replaces a record this process owns. It fails when the
// record is gone: a process that was suspended may have lost its claim to stale
// recovery, and writing the file again would create a second copy.
func rewriteHookSpoolRecord(path string, record hookSpoolRecord) error {
	return publishHookSpoolRecord(path, record, true)
}

func publishHookSpoolRecord(path string, record hookSpoolRecord, mustExist bool) error {
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return xerrors.Errorf("failed to encode hook spool record: %w", err)
	}
	encoded = append(encoded, '\n')
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return xerrors.Errorf("failed to write hook spool record: %w", err)
	}
	if mustExist {
		if _, err := os.Lstat(path); err != nil {
			_ = os.Remove(tmpPath)
			return xerrors.Errorf("hook spool record is no longer owned: %w", err)
		}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return xerrors.Errorf("failed to publish hook spool record: %w", err)
	}
	return nil
}

// requeueHookSpoolRecord increments attempt_count after a failed replay or
// unreadable load, then renames the record to the retry tail. When
// shouldDeadLetter reports true, a record that failed on a busy store waits for
// a delayed attempt and any other moves to spool/dead/. lastError is stored
// for operator inspection and must never be treated as a payload body by doctor.
//
// Transition safety: update the JSON in place (tmp + rename over the original),
// then rename that single file to zz-retry-*, zz-wait-* or spool/dead/*. Never write a
// second replayable path and delete the original — a crash between those steps
// would leave two copies of the same event.
//
// Unreadable paths (including external symlinks) must not be opened with a
// link-following API. They are renamed into spool/dead/ without copying content
// so the next drain cannot replay an external target payload.
func requeueHookSpoolRecord(path string, lastError string) error {
	if strings.TrimSpace(path) == "" {
		return xerrors.New("hook spool path is required")
	}
	data, err := readHookSpoolFile(path)
	if err != nil {
		// Do not fall back to os.ReadFile: that would follow symlinks and could
		// copy an external target into a new regular retry JSON.
		return renameHookSpoolRecordToDead(path)
	}
	record, ok := parseHookSpoolRecordForRequeue(data)
	if !ok {
		// Preserve raw bytes from the nofollow regular-file read only.
		record = hookSpoolRecord{
			SchemaVersion: hookSpoolSchemaVersion,
			Payload:       string(data),
			CreatedAt:     time.Now().UTC(),
		}
	}
	record.AttemptCount++
	if trimmed := strings.TrimSpace(lastError); trimmed != "" {
		record.LastError = trimmed
	}
	record.Path = ""
	exhausted := shouldDeadLetter(record.AttemptCount)
	wait, waits := time.Duration(0), false
	if exhausted {
		if wait, waits = hookSpoolNextWait(record); waits {
			// Leave one attempt, so that a release that does not know waiting
			// records replays this one instead of discarding it.
			record.AttemptCount = hookSpoolRetryLimit - 1
			record.WaitCount++
		}
	}

	// 1) Atomically update the single original path in place.
	if err := rewriteHookSpoolRecord(path, record); err != nil {
		return err
	}
	// 2) Rename that one file to its place in the queue or to dead/.
	if waits {
		return renameHookSpoolRecordToWait(path, time.Now().Add(wait))
	}
	if exhausted {
		return renameHookSpoolRecordToDead(path)
	}
	return renameHookSpoolRecordToRetryTail(path)
}

func parseHookSpoolRecordForRequeue(data []byte) (hookSpoolRecord, bool) {
	var record hookSpoolRecord
	if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != hookSpoolSchemaVersion {
		return hookSpoolRecord{}, false
	}
	return record, true
}

func renameHookSpoolRecordToRetryTail(path string) error {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return xerrors.Errorf("failed to generate hook spool retry ID: %w", err)
	}
	name := fmt.Sprintf(
		"zz-retry-%s-%s.json",
		time.Now().UTC().Format("20060102T150405.000000000Z"),
		hex.EncodeToString(random),
	)
	newPath := filepath.Join(filepath.Dir(path), name)
	if err := os.Rename(path, newPath); err != nil {
		return xerrors.Errorf("failed to move hook spool record to retry tail: %w", err)
	}
	return nil
}

func renameHookSpoolRecordToDead(path string) error {
	deadDir, err := hookSpoolDeadDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(deadDir, 0o700); err != nil {
		return xerrors.Errorf("failed to create hook spool dead-letter directory: %w", err)
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return xerrors.Errorf("failed to generate hook spool dead-letter ID: %w", err)
	}
	name := fmt.Sprintf(
		"dead-%s-%s.json",
		time.Now().UTC().Format("20060102T150405.000000000Z"),
		hex.EncodeToString(random),
	)
	newPath := filepath.Join(deadDir, name)
	if err := os.Rename(path, newPath); err != nil {
		return xerrors.Errorf("failed to move hook spool record to dead-letter: %w", err)
	}
	return nil
}

// hookSpoolFilesystemStats is a metadata-only view of the spool directory.
// It uses directory entry counts and byte sizes only; it never opens record
// payloads. Required for the ≥2 GiB doctor large-store early path.
type hookSpoolFilesystemStats struct {
	PendingCount       int
	PendingBytes       int64
	StaleInflightCount int
	StaleInflightBytes int64
	DeadCount          int
	DeadBytes          int64
}

func inspectHookSpoolFilesystemStats(now time.Time) (hookSpoolFilesystemStats, error) {
	var stats hookSpoolFilesystemStats
	dir, err := hookSpoolDir()
	if err != nil {
		return stats, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return stats, nil
	}
	if err != nil {
		return stats, xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	for _, entry := range entries {
		if addErr := addHookSpoolFilesystemEntry(&stats, dir, entry, now); addErr != nil {
			return stats, addErr
		}
	}
	return stats, nil
}

func addHookSpoolFilesystemEntry(stats *hookSpoolFilesystemStats, dir string, entry os.DirEntry, now time.Time) error {
	name := entry.Name()
	path := filepath.Join(dir, name)
	if entry.IsDir() {
		if name != hookSpoolDeadDirName {
			return nil
		}
		deadCount, deadBytes, deadErr := countDirJSONEntries(path)
		if deadErr != nil {
			return deadErr
		}
		stats.DeadCount = deadCount
		stats.DeadBytes = deadBytes
		return nil
	}
	info, infoErr := entry.Info()
	if infoErr != nil {
		// A write-rename can remove *.tmp between ReadDir and Info.
		if os.IsNotExist(infoErr) && (strings.HasSuffix(name, ".tmp") || isHookSpoolClaimFile(name)) {
			return nil
		}
		return xerrors.Errorf("failed to inspect hook spool entry: %w", infoErr)
	}
	switch {
	case strings.HasSuffix(name, ".json"):
		stats.PendingCount++
		stats.PendingBytes += info.Size()
	case strings.HasSuffix(name, ".inflight"), isHookSpoolClaimFile(name):
		if now.Sub(info.ModTime()) >= hookSpoolInflightStaleAge {
			stats.StaleInflightCount++
			stats.StaleInflightBytes += info.Size()
		}
	case strings.HasSuffix(name, ".tmp"):
		if now.Sub(info.ModTime()) >= hookSpoolTmpStaleAge {
			stats.StaleInflightCount++
			stats.StaleInflightBytes += info.Size()
		}
	}
	return nil
}

func countDirJSONEntries(dir string) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, xerrors.Errorf("failed to read directory: %w", err)
	}
	count := 0
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return 0, 0, xerrors.Errorf("failed to inspect directory entry: %w", infoErr)
		}
		count++
		total += info.Size()
	}
	return count, total, nil
}

func hookSpoolDeadOverThreshold(stats hookSpoolFilesystemStats) bool {
	return stats.DeadCount >= hookSpoolDeadWarnCount || stats.DeadBytes >= hookSpoolDeadWarnBytes
}

func pruneHookSpoolOrphanTmpFiles(now time.Time, dryRun bool) (pruned, remaining int, err error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return 0, 0, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	cutoff := now.Add(-hookSpoolDeadRetention)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			if os.IsNotExist(infoErr) {
				continue
			}
			return pruned, remaining, xerrors.Errorf("failed to inspect hook spool tmp file: %w", infoErr)
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		if pruned >= hookSpoolDeadPruneLimit {
			remaining++
			continue
		}
		if dryRun {
			pruned++
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			return pruned, remaining, xerrors.Errorf("failed to prune orphan hook spool tmp file: %w", removeErr)
		}
		pruned++
	}
	return pruned, remaining, nil
}

// inspectHookSpoolFilesystemMetadata builds a doctor check from directory
// metadata only (entry counts + byte sizes). Safe on the large-store early
// path: inspect opens no SQLite. --fix requeues transient dead letters by
// reading last_error envelope fields only, then drains pending records via
// the shared fixer; that spool replay may open SQLite (never dbstat or
// capacity), while --fix --dry-run performs no file moves and opens nothing.
func (c *RootCLI) inspectHookSpoolFilesystemMetadata() doctorCheck {
	const name = "hook-spool"
	stats, err := inspectHookSpoolFilesystemStats(time.Now().UTC())
	if err != nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusFail,
			Message: localizef("failed to inspect hook spool metadata: %v", "hook spool メタデータの検査に失敗しました: %v", err),
		}
	}
	pendingTotal := stats.PendingCount + stats.StaleInflightCount
	if pendingTotal == 0 && stats.DeadCount == 0 {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusPass,
			Message: Localize("no pending or terminal hook spool files (metadata-only, store-independent)", "未処理および terminal の hook spool file はありません (metadata-only, store-independent)"),
		}
	}
	status := doctorStatusPass
	if pendingTotal > 0 || hookSpoolDeadNeedsFix(stats) {
		status = doctorStatusWarn
	}
	check := doctorCheck{
		Name:   name,
		Status: status,
		Message: localizef(
			"hook spool files (metadata-only, store-independent): pending=%d (%s), stale_inflight=%d (%s), dead=%d (%s)",
			"hook spool files (metadata-only, store-independent): pending=%d (%s), stale_inflight=%d (%s), dead=%d (%s)",
			stats.PendingCount,
			formatByteSize(stats.PendingBytes),
			stats.StaleInflightCount,
			formatByteSize(stats.StaleInflightBytes),
			stats.DeadCount,
			formatByteSize(stats.DeadBytes),
		),
		Hint: Localize(
			"metadata-only counts from the hook spool directory (no payload bodies). Pending records drain on later hook invocations. `traceary doctor --fix` drains pending records, requeues recoverable dead letters in batches (spool replay may open SQLite; `--fix --dry-run` does not), and prunes orphan *.tmp leftovers and dead letters without a recordable event once they are older than 14 days. Other dead letters are kept.",
			"hook spool ディレクトリのメタデータのみの件数です（payload body は読みません）。未処理 record は後続 hook で drain されます。`traceary doctor --fix` は未処理 record を drain し、復旧できる dead-letter を小分けに再キューし（spool replay は SQLite を開くことがあります。`--fix --dry-run` は開きません）、14 日より古い orphan *.tmp と、記録できる event を持たない dead-letter を prune します。それ以外の dead-letter は残します。",
		),
	}
	if status == doctorStatusWarn {
		check.FixCommand = "traceary doctor --fix"
		check.AutoFixAvailable = true
		check.StructuredFixFunc = func(ctx context.Context, dryRun bool) (doctorFixResult, error) {
			return c.fixHookSpoolRequeueThenDrain(ctx, time.Now().UTC(), dryRun)
		}
		check.FixFunc = func(ctx context.Context, dryRun bool) (string, error) {
			result, err := c.fixHookSpoolRequeueThenDrain(ctx, time.Now().UTC(), dryRun)
			return result.Action, err
		}
	}
	return check
}

func scanHookSpoolRecords(clients []string) ([]hookSpoolRecord, []string, error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, xerrors.Errorf("failed to read hook spool directory: %w", err)
	}
	allowed := make(map[string]struct{}, len(clients))
	for _, client := range clients {
		allowed[strings.TrimSpace(client)] = struct{}{}
	}
	records := []hookSpoolRecord{}
	unreadable := []string{}
	for _, entry := range entries {
		// spool/dead/** is terminal retention and is reported via metadata, not
		// as pending replay candidates.
		if entry.IsDir() {
			continue
		}
		isReplayable := strings.HasSuffix(entry.Name(), ".json")
		if !isReplayable && strings.HasSuffix(entry.Name(), ".inflight") {
			info, infoErr := entry.Info()
			if infoErr != nil {
				unreadable = append(unreadable, filepath.Join(dir, entry.Name()))
				continue
			}
			isReplayable = time.Since(info.ModTime()) >= hookSpoolInflightStaleAge
		}
		if !isReplayable {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := readHookSpoolFile(path)
		if err != nil {
			unreadable = append(unreadable, path)
			continue
		}
		var record hookSpoolRecord
		if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != hookSpoolSchemaVersion {
			unreadable = append(unreadable, path)
			continue
		}
		if shouldDeadLetter(record.AttemptCount) {
			// Terminal records left in the pending directory must not appear as
			// drain candidates; dead/ is the retained location after requeue.
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[record.Client]; !ok {
				continue
			}
		}
		record.Path = path
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt.After(records[j].CreatedAt) })
	sort.Strings(unreadable)
	return records, unreadable, nil
}

func (c *RootCLI) inspectHookSpoolDiagnostics(clients []string) doctorCheck {
	records, unreadable, err := scanHookSpoolRecords(clients)
	return c.inspectHookSpoolDiagnosticsFromScan(records, unreadable, err)
}

func (c *RootCLI) inspectHookSpoolDiagnosticsFromScan(
	records []hookSpoolRecord,
	unreadable []string,
	err error,
) doctorCheck {
	const name = "hook-spool"
	if err != nil {
		return doctorCheck{Name: name, Status: doctorStatusFail, Message: localizef("failed to inspect hook spool: %v", "hook spool の検査に失敗しました: %v", err)}
	}
	stats, statsErr := inspectHookSpoolFilesystemStats(time.Now().UTC())
	if statsErr != nil {
		return doctorCheck{Name: name, Status: doctorStatusFail, Message: localizef("failed to inspect hook spool metadata: %v", "hook spool メタデータの検査に失敗しました: %v", statsErr)}
	}
	if len(records) == 0 && len(unreadable) == 0 && stats.DeadCount == 0 && stats.StaleInflightCount == 0 {
		return doctorCheck{
			Name:   name,
			Status: doctorStatusPass,
			Message: localizef(
				"no decoded pending hook spool records for the selected doctor client(s); filesystem pending files (store-independent)=%d",
				"選択中の doctor client 向け decoded pending hook spool record はありません。filesystem pending files (store-independent)=%d",
				stats.PendingCount,
			),
		}
	}
	structuredFix := func(ctx context.Context, dryRun bool) (doctorFixResult, error) {
		return c.fixHookSpoolRequeueThenDrain(ctx, time.Now().UTC(), dryRun)
	}
	latest := "-"
	if len(records) > 0 {
		latest = fmt.Sprintf("client=%s command=%s action=%s created_at=%s path=%s", emptyAsDash(records[0].Client), emptyAsDash(records[0].Command), emptyAsDash(records[0].Action), records[0].CreatedAt.Format(time.RFC3339Nano), records[0].Path)
	}
	status := doctorStatusPass
	if len(records) > 0 || len(unreadable) > 0 || hookSpoolDeadNeedsFix(stats) || stats.StaleInflightCount > 0 {
		status = doctorStatusWarn
	}
	message := localizef(
		"found %d decoded pending hook spool record(s) for the selected doctor client(s), %d terminal dead-letter record(s), %d unreadable record(s), and %d stale inflight file(s); filesystem pending files (store-independent)=%d; latest %s",
		"選択中の doctor client 向け decoded pending hook spool record が %d 件、terminal dead-letter が %d 件、読めない record が %d 件、stale inflight が %d 件あります。filesystem pending files (store-independent)=%d。latest %s",
		len(records), stats.DeadCount, len(unreadable), stats.StaleInflightCount, stats.PendingCount, latest,
	)
	check := doctorCheck{
		Name:    name,
		Status:  status,
		Message: message,
		Hint: Localize(
			"records are drained automatically on later hook invocations (bounded batch). After 3 failed attempts a record is retained under spool/dead/; if the store was busy, it is first retried for about a week with growing delays. Run `traceary doctor --fix` to drain pending and waiting records now, requeue recoverable dead letters, and prune orphan *.tmp leftovers and dead letters without a recordable event once they are older than 14 days. Other dead letters are kept, and nothing is deleted without --fix.",
			"record は後続 hook 呼び出し時に bounded batch で自動 drain されます。3 回失敗すると spool/dead/ に保持されます。store の混雑が原因の場合は、その前に間隔を延ばしながら約 1 週間再試行します。`traceary doctor --fix` で未処理と待機中の record をすぐに drain し、復旧できる dead-letter を再キューし、14 日より古い orphan *.tmp と、記録できる event を持たない dead-letter を prune します。それ以外の dead-letter は残し、--fix なしでは何も削除しません。",
		),
	}
	if status == doctorStatusWarn {
		check.FixCommand = "traceary doctor --fix"
		check.AutoFixAvailable = true
		check.FixFunc = func(ctx context.Context, dryRun bool) (string, error) {
			result, err := structuredFix(ctx, dryRun)
			return result.Action, err
		}
		check.StructuredFixFunc = structuredFix
	}
	return check
}

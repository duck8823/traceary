package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
)

// hookSpoolDeadLetterClass decides what doctor --fix does with a dead letter.
type hookSpoolDeadLetterClass int

const (
	// hookSpoolDeadLetterKept holds a delivery that was not recorded and that
	// replay is not known to recover. It is never deleted automatically.
	hookSpoolDeadLetterKept hookSpoolDeadLetterClass = iota
	// hookSpoolDeadLetterRecoverable failed for a reason that a later replay
	// can get past.
	hookSpoolDeadLetterRecoverable
	// hookSpoolDeadLetterDisposable carries nothing that could be recorded.
	hookSpoolDeadLetterDisposable
	// hookSpoolDeadLetterDuplicate is an exact copy of another dead letter.
	// Concurrent drains of older releases could leave two. Replaying both would
	// record the delivery twice.
	hookSpoolDeadLetterDuplicate
)

// hookSpoolDeadLetter describes one file in spool/dead/ without its payload, so
// a large backlog stays cheap to hold.
type hookSpoolDeadLetter struct {
	path         string
	class        hookSpoolDeadLetterClass
	createdAt    time.Time
	modifiedAt   time.Time
	requeueCount int
	delivery     hookSpoolDeliveryKey
}

// hookSpoolDeliveryKey identifies a delivery by its content. The zero value
// means that the file does not say when the delivery was received.
type hookSpoolDeliveryKey [sha256.Size]byte

func hookSpoolDeliveryKeyOf(record hookSpoolRecord) hookSpoolDeliveryKey {
	if record.CreatedAt.IsZero() {
		return hookSpoolDeliveryKey{}
	}
	workspace := "unresolved"
	if record.ResolvedWorkspace != nil {
		workspace = "resolved:" + *record.ResolvedWorkspace
	}
	hash := sha256.New()
	for _, field := range []string{
		record.Client, record.Command, record.Action, record.DBPath,
		record.CreatedAt.UTC().Format(time.RFC3339Nano), record.ReceiptID, record.Payload,
		workspace, strconv.FormatBool(record.WorkspaceCaptureFailed),
	} {
		_, _ = fmt.Fprintf(hash, "%d:%s", len(field), field)
	}
	return hookSpoolDeliveryKey(hash.Sum(nil))
}

// hookSpoolDeadLetterRequeueable reports whether a dead-letter last_error is
// safe to move back to pending. The set is conservative: store-timeout / lock /
// ping / pending-migration classes, plus the usage load errors, the session
// registration conflicts and the missing replay commands that later releases
// fixed. Matching is case-insensitive and looks at last_error
// only.
func hookSpoolDeadLetterRequeueable(lastError string) bool {
	msg := strings.ToLower(strings.TrimSpace(lastError))
	if msg == "" {
		return false
	}
	for _, marker := range []string{
		"context deadline exceeded",
		"sqlite_busy",
		"database is locked",
		"database table is locked",
		"failed to ping sqlite db",
		"unapplied data-dependent migrations",
		"failed to scan codex usage source",
		"failed to scan claude usage source",
		"registration metadata conflicts",
		"itself as parent",
		"parent session not found",
		"cannot end session",
		"unsupported hook spool command: muse",
		"invalid kimi usage record metadata",
		"conflicting duplicate claude assistant usage",
		"claude usage source exceeds",
		"codex usage source exceeds",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// classifyHookSpoolDeadLetter reads the envelope of a dead letter. A record of
// another schema version is kept: another Traceary version may understand it.
func classifyHookSpoolDeadLetter(data []byte) (hookSpoolDeadLetterClass, hookSpoolRecord) {
	var record hookSpoolRecord
	if !json.Valid(data) {
		return hookSpoolDeadLetterDisposable, record
	}
	if err := json.Unmarshal(data, &record); err != nil || record.SchemaVersion != hookSpoolSchemaVersion {
		return hookSpoolDeadLetterKept, record
	}
	switch {
	case strings.TrimSpace(record.Payload) == "":
		return hookSpoolDeadLetterDisposable, record
	case strings.TrimSpace(record.Command) == "":
		// The drain wraps a file it cannot parse in a record without a command.
		if json.Valid([]byte(record.Payload)) {
			return hookSpoolDeadLetterKept, record
		}
		return hookSpoolDeadLetterDisposable, record
	case hookSpoolDeadLetterRequeueable(record.LastError):
		return hookSpoolDeadLetterRecoverable, record
	default:
		return hookSpoolDeadLetterKept, record
	}
}

// scanHookSpoolDeadLetters reads spool/dead/ once. Recoverable records that were
// requeued least often come first, then the oldest delivery, so records that
// keep failing do not block the others and a session start precedes the events
// that depend on it.
func scanHookSpoolDeadLetters(ctx context.Context) ([]hookSpoolDeadLetter, error) {
	dir, err := hookSpoolDir()
	if err != nil {
		return nil, err
	}
	deadDir := filepath.Join(dir, hookSpoolDeadDirName)
	entries, err := os.ReadDir(deadDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, xerrors.Errorf("failed to read hook spool dead-letter directory: %w", err)
	}
	letters := make([]hookSpoolDeadLetter, 0, len(entries))
	// os.ReadDir sorts by name, so concurrent scans keep the same copy.
	seen := map[hookSpoolDeliveryKey]bool{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, xerrors.Errorf("hook spool dead-letter scan cancelled: %w", err)
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, xerrors.Errorf("failed to inspect dead-letter file: %w", err)
		}
		letter := hookSpoolDeadLetter{path: filepath.Join(deadDir, entry.Name()), modifiedAt: info.ModTime()}
		if entry.Type()&os.ModeSymlink != 0 {
			letter.class = hookSpoolDeadLetterDisposable
		} else if data, err := readHookSpoolFile(letter.path); err == nil {
			class, record := classifyHookSpoolDeadLetter(data)
			letter.class = class
			letter.createdAt = record.CreatedAt
			letter.requeueCount = record.RequeueCount
			if class == hookSpoolDeadLetterRecoverable {
				letter.delivery = hookSpoolDeliveryKeyOf(record)
				if letter.delivery != (hookSpoolDeliveryKey{}) {
					if seen[letter.delivery] {
						letter.class = hookSpoolDeadLetterDuplicate
					}
					seen[letter.delivery] = true
				}
			}
		}
		letters = append(letters, letter)
	}
	sort.SliceStable(letters, func(i, j int) bool {
		if letters[i].requeueCount != letters[j].requeueCount {
			return letters[i].requeueCount < letters[j].requeueCount
		}
		return letters[i].createdAt.Before(letters[j].createdAt)
	})
	return letters, nil
}

func filterHookSpoolDeadLetters(letters []hookSpoolDeadLetter, class hookSpoolDeadLetterClass) []hookSpoolDeadLetter {
	var filtered []hookSpoolDeadLetter
	for _, letter := range letters {
		if letter.class == class {
			filtered = append(filtered, letter)
		}
	}
	return filtered
}

// hookSpoolRequeueTime orders requeued records by when they were received, so a
// session start is replayed before the events that depend on it.
func hookSpoolRequeueTime(record hookSpoolRecord, now time.Time) time.Time {
	if record.CreatedAt.IsZero() || record.CreatedAt.After(now) {
		return now
	}
	return record.CreatedAt
}

// hookSpoolDeadNeedsFix reports whether doctor should offer --fix for the dead
// letters. Below the size threshold it reads the few files to find records that
// --fix has not tried yet, so that the rest of a run that was cut short stays
// reachable.
func hookSpoolDeadNeedsFix(stats hookSpoolFilesystemStats) bool {
	if hookSpoolDeadOverThreshold(stats) {
		return true
	}
	if stats.DeadCount == 0 {
		return false
	}
	letters, err := scanHookSpoolDeadLetters(context.Background())
	if err != nil {
		slog.Debug("hook spool dead-letter scan failed", "error", err)
		return false
	}
	for _, letter := range filterHookSpoolDeadLetters(letters, hookSpoolDeadLetterRecoverable) {
		if letter.requeueCount == 0 {
			return true
		}
	}
	return false
}

// requeueHookSpoolDeadLetters moves letters back to the pending queue until the
// deadline and returns how many it handled and how many moved. Each gets one attempt: a record that fails again goes
// straight back to dead/ instead of holding up the backlog.
func requeueHookSpoolDeadLetters(letters []hookSpoolDeadLetter, now, deadline time.Time) (handled, requeued int, err error) {
	for _, letter := range letters {
		if !hookSpoolDeadRequeueNow().Before(deadline) {
			break
		}
		handled++
		data, err := readHookSpoolFile(letter.path)
		if err != nil {
			// Another doctor may have taken the file since the scan.
			continue
		}
		class, record := classifyHookSpoolDeadLetter(data)
		if class != hookSpoolDeadLetterRecoverable {
			continue
		}
		random := make([]byte, 8)
		if _, err := rand.Read(random); err != nil {
			return handled, requeued, xerrors.Errorf("failed to generate hook spool requeue ID: %w", err)
		}
		dest := filepath.Join(filepath.Dir(filepath.Dir(letter.path)), fmt.Sprintf(
			"zz-retry-%s-%s.json",
			hookSpoolRequeueTime(record, now).UTC().Format("20060102T150405.000000000Z"),
			hex.EncodeToString(random),
		))
		// Take the record under a claim name, which no drain picks up before the
		// rewrite is complete. After a crash here, stale claim recovery restores
		// a record at its retry limit, and the next drain returns it to dead/
		// with last_error intact.
		claimed := dest + hookSpoolClaimMarker + hex.EncodeToString(random)
		if err := touchHookSpoolRecord(letter.path); err != nil && !os.IsNotExist(err) {
			return handled, requeued, xerrors.Errorf("failed to requeue hook spool dead-letter: %w", err)
		}
		if err := os.Rename(letter.path, claimed); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return handled, requeued, xerrors.Errorf("failed to requeue hook spool dead-letter: %w", err)
		}
		record.AttemptCount = hookSpoolRetryLimit - 1
		record.RequeueCount++
		record.Path = ""
		if err := rewriteHookSpoolRecord(claimed, record); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return handled, requeued, err
		}
		if err := os.Rename(claimed, dest); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return handled, requeued, xerrors.Errorf("failed to publish requeued hook spool record: %w", err)
		}
		requeued++
	}
	return handled, requeued, nil
}

// pruneHookSpoolDeadLetters deletes disposable dead letters past the retention
// window. Every other dead letter is the only copy of a delivery.
func pruneHookSpoolDeadLetters(letters []hookSpoolDeadLetter, now time.Time, dryRun bool) (int, error) {
	cutoff := now.Add(-hookSpoolDeadRetention)
	pruned := 0
	for _, letter := range filterHookSpoolDeadLetters(letters, hookSpoolDeadLetterDisposable) {
		if pruned >= hookSpoolDeadPruneLimit {
			break
		}
		if !letter.modifiedAt.Before(cutoff) {
			continue
		}
		if !dryRun {
			if err := os.Remove(letter.path); err != nil && !os.IsNotExist(err) {
				return pruned, xerrors.Errorf("failed to prune dead-letter file: %w", err)
			}
		}
		pruned++
	}
	return pruned, nil
}

// removeHookSpoolDeadLetterDuplicates deletes the copies before anything is
// replayed: a copy that outlived its original could no longer be recognized.
func removeHookSpoolDeadLetterDuplicates(duplicates []hookSpoolDeadLetter) error {
	for _, letter := range duplicates {
		if err := os.Remove(letter.path); err != nil && !os.IsNotExist(err) {
			return xerrors.Errorf("failed to remove duplicate dead-letter file: %w", err)
		}
	}
	return nil
}

// isHookSpoolStoreUnavailable reports whether no delivery can be recorded until
// an operator action on the store finishes. Trying further records would only
// use up their attempts.
func isHookSpoolStoreUnavailable(err error) bool {
	var offline *apptypes.OfflineMigrationsRequiredError
	var maintenance *apptypes.StoreMaintenancePendingError
	return errors.As(err, &offline) || errors.As(err, &maintenance)
}

// hookSpoolDeadRequeueClock is the wall clock used by doctor --fix requeue
// loops. Tests replace it; production leaves it nil so time.Now.UTC is used.
var hookSpoolDeadRequeueClock func() time.Time

func hookSpoolDeadRequeueNow() time.Time {
	if hookSpoolDeadRequeueClock != nil {
		return hookSpoolDeadRequeueClock()
	}
	return time.Now().UTC()
}

// drainHookSpoolBacklog drains the pending queue, then moves recoverable dead
// letters through it one batch at a time. A run that is cut short therefore
// leaves at most one batch for later hooks to replay; the rest stays in dead/.
// It returns how many letters were requeued and how many were not reached.
func (c *RootCLI) drainHookSpoolBacklog(
	ctx context.Context,
	now time.Time,
	pending int,
	recoverable []hookSpoolDeadLetter,
	deadline time.Time,
) (requeued, unreached int, result hookSpoolDrainResult) {
	result = c.drainHookSpoolRecordsUntil(ctx, pending, deadline)
	for len(recoverable) > 0 && result.Err == nil && result.Halted == nil &&
		ctx.Err() == nil && hookSpoolDeadRequeueNow().Before(deadline) {
		batch := recoverable[:min(len(recoverable), hookSpoolDeadRequeueLimit)]
		handled, moved, err := requeueHookSpoolDeadLetters(batch, now, deadline)
		requeued += moved
		recoverable = recoverable[handled:]
		if err != nil {
			result.Err = err
			break
		}
		result.add(c.drainHookSpoolRecordsDetailed(ctx, len(batch), deadline))
	}
	return requeued, len(recoverable), result
}

// fixHookSpoolRequeueThenDrain is the shared doctor --fix body for both the
// full-scan and the large-store metadata-only hook-spool checks: drain pending
// records, move recoverable dead letters through the queue, then prune aged
// disposable dead letters and orphan tmp files. Dry-run performs no file moves
// and does not open SQLite. Apply may open SQLite only for spool replay, never
// for dbstat or store capacity. Apply uses the shared 45s deadline; the drain
// checks it before each claim and lets one in-flight replay finish. The Action
// always reports remaining= and dead_recoverable= so a wall hit never hides
// leftover records.
func (c *RootCLI) fixHookSpoolRequeueThenDrain(ctx context.Context, now time.Time, dryRun bool) (doctorFixResult, error) {
	deadline := time.Time{}
	if !dryRun {
		deadline = hookSpoolDeadRequeueNow().Add(hookSpoolDeadRequeueDoctorWall)
		if shared, ok := ctx.Value(doctorApplyDeadlineContextKey{}).(time.Time); ok {
			deadline = shared
		}
	}
	pending, err := countHookSpoolPendingPaths(now)
	if err != nil {
		return doctorFixResult{}, err
	}
	letters, err := scanHookSpoolDeadLetters(ctx)
	if err != nil {
		return doctorFixResult{}, err
	}
	recoverable := filterHookSpoolDeadLetters(letters, hookSpoolDeadLetterRecoverable)
	duplicates := filterHookSpoolDeadLetters(letters, hookSpoolDeadLetterDuplicate)
	skipped := len(letters) - len(recoverable) - len(duplicates)
	if !dryRun {
		if err := removeHookSpoolDeadLetterDuplicates(duplicates); err != nil {
			return doctorFixResult{}, err
		}
	}
	pruned, err := pruneHookSpoolDeadLetters(letters, now, dryRun)
	if err != nil {
		return doctorFixResult{}, err
	}
	prunedTmp, _, err := pruneHookSpoolOrphanTmpFiles(now, dryRun)
	if err != nil {
		return doctorFixResult{}, err
	}
	if dryRun {
		return doctorFixResult{Action: localizef(
			"would requeue %d recoverable dead-letter(s), skip %d other(s), drain up to %d pending hook spool record(s), prune %d aged dead-letter file(s) without a recordable event, remove %d duplicate dead-letter file(s), and prune %d orphan tmp file(s)",
			"復旧できる dead-letter %d 件を再キューし、その他 %d 件をスキップし、未処理 hook spool record 最大 %d 件を drain し、記録できる event を持たない古い dead-letter %d 件、重複した dead-letter %d 件、orphan tmp %d 件を prune します",
			len(recoverable),
			skipped,
			pending+len(recoverable),
			pruned,
			len(duplicates),
			prunedTmp,
		)}, nil
	}
	requeued, unreached, result := c.drainHookSpoolBacklog(ctx, now, pending, recoverable, deadline)
	stats, err := inspectHookSpoolFilesystemStats(now)
	if err != nil {
		return doctorFixResult{}, err
	}
	action := localizef(
		"drained hook spool: requeued=%d skipped_nontransient=%d replayed=%d failed=%d unreadable=%d remaining=%d; pruned_dead=%d duplicates=%d dead_remaining=%d dead_recoverable=%d pruned_tmp=%d",
		"hook spool を drain しました: requeued=%d skipped_nontransient=%d replayed=%d failed=%d unreadable=%d remaining=%d; pruned_dead=%d duplicates=%d dead_remaining=%d dead_recoverable=%d pruned_tmp=%d",
		requeued,
		skipped,
		result.Replayed,
		result.Failed,
		result.Unreadable,
		result.Remaining,
		pruned,
		len(duplicates),
		stats.DeadCount,
		unreached,
		prunedTmp,
	)
	if result.Halted != nil {
		action += localizef("; stopped: %v", "; 停止理由: %v", result.Halted)
	} else if unreached > 0 {
		action += Localize("; run `traceary doctor --fix` again to continue", "; 続きは `traceary doctor --fix` を再実行してください")
	}
	fixed := doctorFixResult{
		Action: action,
		Metrics: map[string]int{
			"requeued":             requeued,
			"skipped_nontransient": skipped,
			"replayed":             result.Replayed,
			"failed":               result.Failed,
			"remaining":            result.Remaining,
			"unreadable":           result.Unreadable,
			"pruned_dead":          pruned,
			"duplicates":           len(duplicates),
			"dead_remaining":       stats.DeadCount,
			"dead_recoverable":     unreached,
			"pruned_tmp":           prunedTmp,
		},
	}
	// Even on a drain error the populated result is returned so the operator
	// sees the counts (including remaining=) alongside the error.
	return fixed, result.Err
}

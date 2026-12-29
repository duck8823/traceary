package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
)

// hookSpoolDeadLetter describes one file in spool/dead/ without its payload, so
// a large backlog stays cheap to hold.
type hookSpoolDeadLetter struct {
	path         string
	class        hookSpoolDeadLetterClass
	createdAt    time.Time
	modifiedAt   time.Time
	requeueCount int
}

// hookSpoolDeadLetterRequeueable reports whether a dead-letter last_error is
// safe to move back to pending. The set is conservative: store-timeout / lock /
// ping / pending-migration classes, plus the load errors that #2050, #2051 and
// #2557 made replayable. Matching is case-insensitive and looks at last_error
// only.
func hookSpoolDeadLetterRequeueable(lastError string) bool {
	msg := strings.ToLower(strings.TrimSpace(lastError))
	if msg == "" {
		return false
	}
	if isHookSpoolStoreBusy(msg) {
		return true
	}
	for _, marker := range []string{
		"unapplied data-dependent migrations",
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

// requeueHookSpoolDeadLetters moves letters back to the pending queue and
// returns how many moved. Each gets one attempt: a record that fails again goes
// back to dead/, or waits when the store was busy, instead of holding up the
// backlog.
func requeueHookSpoolDeadLetters(letters []hookSpoolDeadLetter, now time.Time) (int, error) {
	requeued := 0
	for _, letter := range letters {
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
			return requeued, xerrors.Errorf("failed to generate hook spool requeue ID: %w", err)
		}
		dest := filepath.Join(filepath.Dir(filepath.Dir(letter.path)), fmt.Sprintf(
			"zz-retry-%s-%s.json",
			hookSpoolRequeueTime(record, now).UTC().Format("20060102T150405.000000000Z"),
			hex.EncodeToString(random),
		))
		// Rename first: a crash before the rewrite leaves a record at its retry
		// limit, which the next drain returns to dead/ with last_error intact.
		if err := os.Rename(letter.path, dest); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return requeued, xerrors.Errorf("failed to requeue hook spool dead-letter: %w", err)
		}
		record.AttemptCount = hookSpoolRetryLimit - 1
		record.RequeueCount++
		record.Path = ""
		if err := writeHookSpoolRecordAtomic(dest, record); err != nil {
			return requeued, err
		}
		requeued++
	}
	return requeued, nil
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
	policy hookSpoolDrainPolicy,
) (requeued, unreached int, result hookSpoolDrainResult) {
	result = c.drainHookSpoolRecordsUntil(ctx, pending, policy)
	for len(recoverable) > 0 && result.Err == nil && result.Halted == nil &&
		ctx.Err() == nil && !policy.expired() {
		batch := recoverable[:min(len(recoverable), hookSpoolDeadRequeueLimit)]
		moved, err := requeueHookSpoolDeadLetters(batch, now)
		requeued += moved
		if err != nil {
			result.Err = err
			break
		}
		recoverable = recoverable[len(batch):]
		result.add(c.drainHookSpoolRecordsDetailed(ctx, len(batch), policy))
	}
	return requeued, len(recoverable), result
}

// fixHookSpoolRequeueThenDrain is the shared doctor --fix body for both the
// full-scan and the large-store metadata-only hook-spool checks: drain pending
// records, move recoverable dead letters through the queue, then prune aged
// disposable dead letters and orphan tmp files. Dry-run performs no file moves
// and does not open SQLite. Apply may open SQLite only for spool replay, never
// for dbstat or store capacity. Apply takes one 45s deadline up front; the drain
// checks it before each claim and lets one in-flight replay finish. The Action
// always reports remaining= and dead_recoverable= so a wall hit never hides
// leftover records.
func (c *RootCLI) fixHookSpoolRequeueThenDrain(ctx context.Context, now time.Time, dryRun bool) (doctorFixResult, error) {
	policy := hookSpoolDrainPolicy{doctorStartedAt: time.Now()}
	if !dryRun {
		policy.deadline = hookSpoolDeadRequeueNow().Add(hookSpoolDeadRequeueDoctorWall)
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
	skipped := len(letters) - len(recoverable)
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
			"would requeue %d recoverable dead-letter(s), skip %d other(s), drain up to %d pending hook spool record(s), prune %d aged dead-letter file(s) without a recordable event, and prune %d orphan tmp file(s)",
			"復旧できる dead-letter %d 件を再キューし、その他 %d 件をスキップし、未処理 hook spool record 最大 %d 件を drain し、記録できる event を持たない古い dead-letter %d 件と orphan tmp %d 件を prune します",
			len(recoverable),
			skipped,
			pending+len(recoverable),
			pruned,
			prunedTmp,
		)}, nil
	}
	requeued, unreached, result := c.drainHookSpoolBacklog(ctx, now, pending, recoverable, policy)
	stats, err := inspectHookSpoolFilesystemStats(now)
	if err != nil {
		return doctorFixResult{}, err
	}
	action := localizef(
		"drained hook spool: requeued=%d skipped_nontransient=%d replayed=%d failed=%d unreadable=%d remaining=%d; pruned_dead=%d dead_remaining=%d dead_recoverable=%d pruned_tmp=%d",
		"hook spool を drain しました: requeued=%d skipped_nontransient=%d replayed=%d failed=%d unreadable=%d remaining=%d; pruned_dead=%d dead_remaining=%d dead_recoverable=%d pruned_tmp=%d",
		requeued,
		skipped,
		result.Replayed,
		result.Failed,
		result.Unreadable,
		result.Remaining,
		pruned,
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
			"dead_remaining":       stats.DeadCount,
			"dead_recoverable":     unreached,
			"pruned_tmp":           prunedTmp,
		},
	}
	// Even on a drain error the populated result is returned so the operator
	// sees the counts (including remaining=) alongside the error.
	return fixed, result.Err
}

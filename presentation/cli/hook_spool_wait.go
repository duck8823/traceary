package cli

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/xerrors"
)

const (
	// hookSpoolWaitPrefix names a pending record that waits for a busy store:
	// zz-wait-<not before>-<random>.json. The retry time is in the name so that
	// a hook can skip the record without opening it. A release that does not
	// know the prefix replays the record like any other pending one.
	hookSpoolWaitPrefix     = "zz-wait-"
	hookSpoolWaitTimeLayout = "20060102T150405.000000000Z"
)

// hookSpoolWaitDelays are the waits after the immediate attempts, about a week
// in total. The store can stay busy for hours, for example during a compaction.
var hookSpoolWaitDelays = [...]time.Duration{
	10 * time.Minute,
	time.Hour,
	6 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
	24 * time.Hour,
}

// hookSpoolStoreBusyMarkers are the last_error fragments of a store that could
// not be reached in time. The delivery itself is not at fault.
var hookSpoolStoreBusyMarkers = []string{
	"context deadline exceeded",
	"sqlite_busy",
	"database is locked",
	"database table is locked",
	"failed to ping sqlite db",
}

func isHookSpoolStoreBusy(lastError string) bool {
	msg := strings.ToLower(lastError)
	for _, marker := range hookSpoolStoreBusyMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// hookSpoolNextWait returns how long a record that used up its immediate
// attempts waits before the next one. It reports false when the record must
// become a dead letter.
func hookSpoolNextWait(record hookSpoolRecord) (time.Duration, bool) {
	if !isHookSpoolStoreBusy(record.LastError) || record.WaitCount >= len(hookSpoolWaitDelays) {
		return 0, false
	}
	return hookSpoolWaitDelays[max(record.WaitCount, 0)], true
}

func renameHookSpoolRecordToWait(path string, notBefore time.Time) error {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return xerrors.Errorf("failed to generate hook spool wait ID: %w", err)
	}
	name := fmt.Sprintf("%s%s-%s.json", hookSpoolWaitPrefix, notBefore.UTC().Format(hookSpoolWaitTimeLayout), hex.EncodeToString(random))
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), name)); err != nil {
		return xerrors.Errorf("failed to move hook spool record to wait: %w", err)
	}
	return nil
}

// hookSpoolWaitUntil reads the retry time from the file name. It reports false
// for a name that is not a waiting record, which is then an ordinary pending one.
func hookSpoolWaitUntil(path string) (time.Time, bool) {
	rest, ok := strings.CutPrefix(filepath.Base(path), hookSpoolWaitPrefix)
	if !ok {
		return time.Time{}, false
	}
	stamp, _, _ := strings.Cut(rest, "-")
	notBefore, err := time.Parse(hookSpoolWaitTimeLayout, stamp)
	if err != nil {
		return time.Time{}, false
	}
	return notBefore, true
}

// hookSpoolDrainPolicy is what differs between a hook, which drains with the
// time its host left it, and doctor --fix.
type hookSpoolDrainPolicy struct {
	// deadline stops claiming further records. Zero means no wall.
	deadline time.Time
	// doctorStartedAt makes the drain retry waiting records early, except those
	// that started to wait during this same run. Zero means a hook, which also
	// stops at the first busy failure: the next record would fail the same way
	// and use up the host's time.
	doctorStartedAt time.Time
}

func (p hookSpoolDrainPolicy) expired() bool {
	return !p.deadline.IsZero() && !hookSpoolDeadRequeueNow().Before(p.deadline)
}

func (p hookSpoolDrainPolicy) stopsAfter(err error) bool {
	return p.doctorStartedAt.IsZero() && isHookSpoolStoreBusy(err.Error())
}

func (p hookSpoolDrainPolicy) selects(path string, now time.Time) bool {
	notBefore, waiting := hookSpoolWaitUntil(path)
	if !waiting || !now.Before(notBefore) {
		return true
	}
	if p.doctorStartedAt.IsZero() {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Debug("waiting hook spool record not inspected", "path", path, "error", err)
		}
		return false
	}
	return info.ModTime().Before(p.doctorStartedAt)
}

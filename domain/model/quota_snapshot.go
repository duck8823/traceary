package model

import (
	"context"
	"math"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/domain/types"
)

// QuotaSnapshot is the latest host-reported quota for one host bucket. It
// carries only the remaining percentage, reset time, capture time and source:
// never a raw payload, account identifier, email or credential.
type QuotaSnapshot struct {
	host             types.QuotaHost
	bucket           types.QuotaBucket
	window           types.QuotaWindow
	remainingPercent types.Optional[float64]
	resetsAt         types.Optional[time.Time]
	disabled         bool
	capturedAt       time.Time
	source           types.QuotaSource
}

// QuotaSnapshotInput groups the validated constructor fields.
type QuotaSnapshotInput struct {
	Host             types.QuotaHost
	Bucket           types.QuotaBucket
	Window           types.QuotaWindow
	RemainingPercent types.Optional[float64]
	ResetsAt         types.Optional[time.Time]
	Disabled         bool
	CapturedAt       time.Time
	Source           types.QuotaSource
}

// QuotaSnapshotOf validates and creates a snapshot value.
func QuotaSnapshotOf(input QuotaSnapshotInput) (QuotaSnapshot, error) {
	if _, err := types.QuotaHostOf(input.Host.String()); err != nil {
		return QuotaSnapshot{}, xerrors.Errorf("invalid quota snapshot host: %w", err)
	}
	if _, err := types.QuotaBucketOf(input.Bucket.String()); err != nil {
		return QuotaSnapshot{}, xerrors.Errorf("invalid quota snapshot bucket: %w", err)
	}
	if _, err := types.QuotaWindowOf(input.Window.String()); err != nil {
		return QuotaSnapshot{}, xerrors.Errorf("invalid quota snapshot window: %w", err)
	}
	expected, err := types.QuotaSourceFor(input.Host)
	if err != nil || expected != input.Source {
		return QuotaSnapshot{}, xerrors.Errorf("quota source %q does not belong to host %q: %w", input.Source, input.Host, types.ErrInvalidQuota)
	}
	if remaining, ok := input.RemainingPercent.Value(); ok {
		if math.IsNaN(remaining) || remaining < 0 || remaining > 100 {
			return QuotaSnapshot{}, xerrors.Errorf("quota remaining percent must be within 0..100: %w", types.ErrInvalidQuota)
		}
	}
	if input.CapturedAt.IsZero() {
		return QuotaSnapshot{}, xerrors.Errorf("quota captured-at is required: %w", types.ErrInvalidQuota)
	}
	resetsAt := input.ResetsAt
	if reset, ok := resetsAt.Value(); ok {
		if reset.IsZero() {
			return QuotaSnapshot{}, xerrors.Errorf("quota reset time must not be zero: %w", types.ErrInvalidQuota)
		}
		resetsAt = types.Some(reset.UTC())
	}
	return QuotaSnapshot{
		host:             input.Host,
		bucket:           input.Bucket,
		window:           input.Window,
		remainingPercent: input.RemainingPercent,
		resetsAt:         resetsAt,
		disabled:         input.Disabled,
		capturedAt:       input.CapturedAt.UTC(),
		source:           input.Source,
	}, nil
}

// Host returns the host.
func (s QuotaSnapshot) Host() types.QuotaHost { return s.host }

// Bucket returns the bucket identifier.
func (s QuotaSnapshot) Bucket() types.QuotaBucket { return s.bucket }

// Window returns the window classification.
func (s QuotaSnapshot) Window() types.QuotaWindow { return s.window }

// RemainingPercent returns the remaining share, when the host reported one.
func (s QuotaSnapshot) RemainingPercent() types.Optional[float64] { return s.remainingPercent }

// ResetsAt returns the next reset time, when the host reported one.
func (s QuotaSnapshot) ResetsAt() types.Optional[time.Time] { return s.resetsAt }

// Disabled reports whether the host marked the bucket disabled.
func (s QuotaSnapshot) Disabled() bool { return s.disabled }

// CapturedAt returns when Traceary captured the value.
func (s QuotaSnapshot) CapturedAt() time.Time { return s.capturedAt }

// Source returns the host-owned source.
func (s QuotaSnapshot) Source() types.QuotaSource { return s.source }

// StatusAt evaluates freshness at now. A window whose reset time has passed
// is stale even if it was captured recently, because the host has rolled the
// window over and the stored percentage no longer describes it.
func (s QuotaSnapshot) StatusAt(now time.Time, maxAge time.Duration) types.QuotaStatus {
	if s.disabled {
		return types.QuotaStatusDisabled
	}
	if reset, ok := s.resetsAt.Value(); ok && !reset.After(now) {
		return types.QuotaStatusStale
	}
	if now.Sub(s.capturedAt) > maxAge {
		return types.QuotaStatusStale
	}
	_, remainingKnown := s.remainingPercent.Value()
	_, resetKnown := s.resetsAt.Value()
	if !remainingKnown || !resetKnown {
		return types.QuotaStatusPartial
	}
	return types.QuotaStatusCurrent
}

// QuotaSameWindowTolerance treats two reset times this close as the same
// window. Hosts that report a relative reset (Antigravity
// reset_in_seconds) yield a reset that drifts by a few seconds between
// captures; real windows are hours long, so a new window never resets within
// this tolerance of the previous one.
const QuotaSameWindowTolerance = time.Minute

// QuotaUnchangedRefreshInterval bounds how often an unchanged value is
// rewritten only to refresh its capture time. Statusline hosts redraw many
// times per minute; within this interval an identical value is not written.
const QuotaUnchangedRefreshInterval = time.Minute

// QuotaSupersession is the outcome of comparing an incoming snapshot with the
// stored one for the same host bucket.
type QuotaSupersession string

const (
	// QuotaSupersessionReplace stores the incoming snapshot.
	QuotaSupersessionReplace QuotaSupersession = "replace"
	// QuotaSupersessionKeepNewerCapture keeps a stored snapshot captured
	// after the incoming one.
	QuotaSupersessionKeepNewerCapture QuotaSupersession = "keep_newer_capture"
	// QuotaSupersessionKeepStaleWindow keeps a stored window that is still
	// open while the incoming snapshot describes a window that had already
	// ended (or does not say which window it describes).
	QuotaSupersessionKeepStaleWindow QuotaSupersession = "keep_stale_window"
	// QuotaSupersessionKeepStoredUsage keeps the stored value of the same
	// window when the incoming one reports more remaining (or an unknown
	// remaining value): usage never decreases within a window, so the
	// incoming value is older information.
	QuotaSupersessionKeepStoredUsage QuotaSupersession = "keep_stored_usage"
	// QuotaSupersessionKeepUnchanged skips rewriting an identical value that
	// was captured less than QuotaUnchangedRefreshInterval ago.
	QuotaSupersessionKeepUnchanged QuotaSupersession = "keep_unchanged"
)

// Replaces reports whether the incoming snapshot is written.
func (s QuotaSupersession) Replaces() bool { return s == QuotaSupersessionReplace }

// SupersessionOf decides whether s replaces stored, the snapshot currently
// kept for the same host bucket. A statusline payload is the host's last
// API response, so an idle session may report an old value with a fresh
// capture time. The rule therefore never relies on capture time alone:
//
//   - a capture older than the stored one never replaces it;
//   - otherwise a change of the disabled flag always replaces it;
//   - while the stored window is still open at s's capture time, a snapshot
//     whose window had already ended, or whose reset is unknown, is stale;
//   - within the same window (resets within QuotaSameWindowTolerance), the
//     remaining percent never increases, and a known value is never replaced
//     by an unknown one;
//   - a reset later than the stored one is a new window; an earlier reset
//     that is still in the future means the host moved the reset, and is
//     accepted;
//   - an identical value is rewritten at most once per
//     QuotaUnchangedRefreshInterval, only to refresh its capture time.
//
// The outcome is the same whether or not idle sessions redraw: a redraw
// either repeats the stored value (refreshing its capture time at most once
// per interval) or carries older usage, which is kept out.
func (s QuotaSnapshot) SupersessionOf(stored QuotaSnapshot) QuotaSupersession {
	if s.host != stored.host || s.bucket != stored.bucket {
		return QuotaSupersessionReplace
	}
	if s.capturedAt.Before(stored.capturedAt) {
		return QuotaSupersessionKeepNewerCapture
	}
	if s.disabled != stored.disabled {
		// A host turning a bucket off (or back on) may report no usage or
		// reset at all; the flag change itself is news, so it is written
		// whatever the window says.
		return QuotaSupersessionReplace
	}
	if storedReset, ok := stored.resetsAt.Value(); ok && storedReset.After(s.capturedAt) {
		reset, known := s.resetsAt.Value()
		if !known || !reset.After(s.capturedAt) {
			return QuotaSupersessionKeepStaleWindow
		}
		if sameQuotaWindow(reset, storedReset) && !s.keepsUsageOf(stored) {
			return QuotaSupersessionKeepStoredUsage
		}
	}
	if s.sameValueAs(stored) && s.capturedAt.Sub(stored.capturedAt) < QuotaUnchangedRefreshInterval {
		return QuotaSupersessionKeepUnchanged
	}
	return QuotaSupersessionReplace
}

// keepsUsageOf reports whether s reports at least the usage of stored in the
// same window: its remaining percent is known and not above the stored one.
func (s QuotaSnapshot) keepsUsageOf(stored QuotaSnapshot) bool {
	storedRemaining, ok := stored.remainingPercent.Value()
	if !ok {
		return true
	}
	remaining, ok := s.remainingPercent.Value()
	return ok && remaining <= storedRemaining
}

func (s QuotaSnapshot) sameValueAs(other QuotaSnapshot) bool {
	if s.window != other.window || s.disabled != other.disabled || s.source != other.source {
		return false
	}
	remaining, remainingKnown := s.remainingPercent.Value()
	otherRemaining, otherRemainingKnown := other.remainingPercent.Value()
	if remainingKnown != otherRemainingKnown || remaining != otherRemaining {
		return false
	}
	// A relative reset drifts by seconds between captures of one window, so
	// resets within QuotaSameWindowTolerance count as the same value.
	reset, resetKnown := s.resetsAt.Value()
	otherReset, otherResetKnown := other.resetsAt.Value()
	return resetKnown == otherResetKnown && (!resetKnown || sameQuotaWindow(reset, otherReset))
}

func sameQuotaWindow(a, b time.Time) bool {
	diff := a.Sub(b)
	return diff <= QuotaSameWindowTolerance && diff >= -QuotaSameWindowTolerance
}

// QuotaSnapshotRepository persists the latest snapshot per host bucket.
type QuotaSnapshotRepository interface {
	// SaveLatest stores each snapshot that replaces the stored one for the
	// same host bucket (see QuotaSnapshot.SupersessionOf) and returns how
	// many were written. The comparison and the write are atomic.
	SaveLatest(ctx context.Context, snapshots []QuotaSnapshot) (int, error)
	// ListLatest returns every stored snapshot.
	ListLatest(ctx context.Context) ([]QuotaSnapshot, error)
}

// BindingQuotaSnapshot returns the window that limits the host first: among
// the current snapshots (known remaining value, future reset, fresh, not
// disabled) the one with the lowest remaining percent. Ties go to the earliest
// reset, then to the bucket name so the choice is deterministic. Stale,
// partial and disabled windows never bind, so an unknown value is never shown
// as the host's remaining quota; ok is false when no window is current.
func BindingQuotaSnapshot(snapshots []QuotaSnapshot, now time.Time, maxAge time.Duration) (QuotaSnapshot, bool) {
	var (
		binding QuotaSnapshot
		found   bool
	)
	for _, snapshot := range snapshots {
		if snapshot.StatusAt(now, maxAge) != types.QuotaStatusCurrent {
			continue
		}
		if !found || bindsBefore(snapshot, binding) {
			binding = snapshot
			found = true
		}
	}
	return binding, found
}

// bindsBefore reports whether a limits the host before b. Both are current,
// so the remaining percent and reset time are known.
func bindsBefore(a, b QuotaSnapshot) bool {
	aRemaining, _ := a.remainingPercent.Value()
	bRemaining, _ := b.remainingPercent.Value()
	if aRemaining != bRemaining {
		return aRemaining < bRemaining
	}
	aReset, _ := a.resetsAt.Value()
	bReset, _ := b.resetsAt.Value()
	if !aReset.Equal(bReset) {
		return aReset.Before(bReset)
	}
	return a.bucket < b.bucket
}

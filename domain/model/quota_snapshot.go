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

// QuotaSnapshotRepository persists the latest snapshot per host bucket.
type QuotaSnapshotRepository interface {
	// SaveLatest upserts each snapshot. A snapshot older than the stored one
	// for the same host bucket is ignored.
	SaveLatest(ctx context.Context, snapshots []QuotaSnapshot) error
	// ListLatest returns every stored snapshot.
	ListLatest(ctx context.Context) ([]QuotaSnapshot, error)
}

package usecase

import (
	"context"
	"io"
	"math"
	"sort"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// QuotaStaleAfter is how long a captured quota is reported as current.
// Statusline captures refresh on every host render, and the Codex read is
// explicit, so an older value is shown as stale instead of current.
const QuotaStaleAfter = 6 * time.Hour

// QuotaUsecase captures host-owned weekly quota and reads the latest snapshot.
type QuotaUsecase interface {
	// CaptureStatusline records quota from one host statusline payload.
	CaptureStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (int, error)
	// RefreshCodex asks the Codex app-server for its weekly windows.
	RefreshCodex(ctx context.Context) (int, error)
	// Report evaluates the latest snapshot. refreshErrors attaches explicit
	// refresh failures to their host without hiding stored values.
	Report(ctx context.Context, refreshErrors map[types.QuotaHost]string) (apptypes.QuotaReport, error)
}

// QuotaUsecaseDependencies wires the host-owned sources.
type QuotaUsecaseDependencies struct {
	Statusline map[types.QuotaHost]application.QuotaStatuslineSource
	Codex      application.CodexRateLimitReader
	Repository model.QuotaSnapshotRepository
	Clock      types.Clock
}

type quotaUsecase struct {
	deps QuotaUsecaseDependencies
}

// NewQuotaUsecase creates the quota use case.
func NewQuotaUsecase(deps QuotaUsecaseDependencies) QuotaUsecase {
	if deps.Clock == nil {
		deps.Clock = types.SystemClock{}
	}
	return &quotaUsecase{deps: deps}
}

func (u *quotaUsecase) CaptureStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (int, error) {
	if u.deps.Repository == nil {
		return 0, xerrors.Errorf("quota repository is not configured")
	}
	source, ok := u.deps.Statusline[host]
	if !ok || source == nil {
		return 0, xerrors.Errorf("no statusline quota source for host %q: %w", host, types.ErrInvalidQuota)
	}
	now := u.deps.Clock.Now().UTC()
	readings, err := source.Decode(ctx, input, now)
	if err != nil {
		return 0, xerrors.Errorf("failed to decode %s statusline quota: %w", host, err)
	}
	return u.save(ctx, host, readings, now)
}

func (u *quotaUsecase) RefreshCodex(ctx context.Context) (int, error) {
	if u.deps.Repository == nil || u.deps.Codex == nil {
		return 0, xerrors.Errorf("codex quota dependencies are not configured")
	}
	readings, err := u.deps.Codex.ReadWeekly(ctx)
	if err != nil {
		return 0, xerrors.Errorf("failed to read codex rate limits: %w", err)
	}
	return u.save(ctx, types.QuotaHostCodex, readings, u.deps.Clock.Now().UTC())
}

func (u *quotaUsecase) save(ctx context.Context, host types.QuotaHost, readings []application.QuotaReading, now time.Time) (int, error) {
	if len(readings) == 0 {
		return 0, nil
	}
	source, err := types.QuotaSourceFor(host)
	if err != nil {
		return 0, xerrors.Errorf("invalid quota host: %w", err)
	}
	snapshots := make([]model.QuotaSnapshot, 0, len(readings))
	for _, reading := range readings {
		snapshot, err := model.QuotaSnapshotOf(model.QuotaSnapshotInput{
			Host:             host,
			Bucket:           reading.Bucket,
			Window:           reading.Window,
			RemainingPercent: reading.RemainingPercent,
			ResetsAt:         reading.ResetsAt,
			Disabled:         reading.Disabled,
			CapturedAt:       now,
			Source:           source,
		})
		if err != nil {
			return 0, xerrors.Errorf("invalid %s quota reading: %w", host, err)
		}
		snapshots = append(snapshots, snapshot)
	}
	if err := u.deps.Repository.SaveLatest(ctx, snapshots); err != nil {
		return 0, xerrors.Errorf("failed to save %s quota: %w", host, err)
	}
	return len(snapshots), nil
}

func (u *quotaUsecase) Report(ctx context.Context, refreshErrors map[types.QuotaHost]string) (apptypes.QuotaReport, error) {
	if u.deps.Repository == nil {
		return apptypes.QuotaReport{}, xerrors.Errorf("quota repository is not configured")
	}
	snapshots, err := u.deps.Repository.ListLatest(ctx)
	if err != nil {
		return apptypes.QuotaReport{}, xerrors.Errorf("failed to list quota snapshots: %w", err)
	}
	now := u.deps.Clock.Now().UTC()
	sort.SliceStable(snapshots, func(i, j int) bool {
		if snapshots[i].Host() != snapshots[j].Host() {
			return snapshots[i].Host() < snapshots[j].Host()
		}
		return snapshots[i].Bucket() < snapshots[j].Bucket()
	})
	report := apptypes.QuotaReport{
		GeneratedAt:       now.Format(time.RFC3339),
		StaleAfterSeconds: int64(QuotaStaleAfter / time.Second),
		Hosts:             []apptypes.QuotaHostView{},
		Unclassified:      []apptypes.QuotaBucketRow{},
	}
	weekly := map[types.QuotaHost][]apptypes.QuotaBucketRow{}
	for _, snapshot := range snapshots {
		row := quotaBucketRow(snapshot, now)
		if snapshot.Window() == types.QuotaWindowWeekly {
			weekly[snapshot.Host()] = append(weekly[snapshot.Host()], row)
			continue
		}
		report.Unclassified = append(report.Unclassified, row)
	}
	for _, host := range types.QuotaHosts() {
		buckets := weekly[host]
		if buckets == nil {
			buckets = []apptypes.QuotaBucketRow{}
		}
		report.Hosts = append(report.Hosts, apptypes.QuotaHostView{
			Host:         host.String(),
			Status:       quotaHostStatus(buckets),
			RefreshError: refreshErrors[host],
			Buckets:      buckets,
		})
	}
	return report, nil
}

func quotaBucketRow(snapshot model.QuotaSnapshot, now time.Time) apptypes.QuotaBucketRow {
	row := apptypes.QuotaBucketRow{
		Host:       snapshot.Host().String(),
		Bucket:     snapshot.Bucket().String(),
		Window:     snapshot.Window().String(),
		Status:     snapshot.StatusAt(now, QuotaStaleAfter).String(),
		CapturedAt: snapshot.CapturedAt().Format(time.RFC3339),
		AgeSeconds: int64(math.Max(0, now.Sub(snapshot.CapturedAt()).Seconds())),
		Source:     snapshot.Source().String(),
	}
	if remaining, ok := snapshot.RemainingPercent().Value(); ok {
		rounded := math.Round(remaining*100) / 100
		row.RemainingPercent = &rounded
	}
	if reset, ok := snapshot.ResetsAt().Value(); ok {
		formatted := reset.Format(time.RFC3339)
		row.ResetsAt = &formatted
	}
	return row
}

func quotaHostStatus(buckets []apptypes.QuotaBucketRow) string {
	if len(buckets) == 0 {
		return types.QuotaStatusMissing.String()
	}
	status := buckets[0].Status
	for _, bucket := range buckets[1:] {
		if bucket.Status != status {
			return "mixed"
		}
	}
	return status
}

package usecase

import (
	"context"
	"io"
	"math"
	"sort"
	"strconv"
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

// QuotaUsecase captures host-owned quota windows and reads the latest snapshot.
type QuotaUsecase interface {
	// CaptureStatusline records quota from one host statusline payload.
	CaptureStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (int, error)
	// DecodeStatusline decodes one host statusline payload without touching
	// the store, so a caller can read its input fully before opening it.
	DecodeStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (QuotaCapture, error)
	// SaveCapture records a decoded capture and returns how many windows
	// were written (an unchanged value is not rewritten).
	SaveCapture(ctx context.Context, capture QuotaCapture) (int, error)
	// RefreshCodex asks the Codex app-server for its rate-limit windows.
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

// QuotaCapture is one decoded host statusline payload waiting to be saved.
type QuotaCapture struct {
	host       types.QuotaHost
	readings   []application.QuotaReading
	capturedAt time.Time
}

// Empty reports whether the payload carried no quota window.
func (c QuotaCapture) Empty() bool { return len(c.readings) == 0 }

func (u *quotaUsecase) CaptureStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (int, error) {
	capture, err := u.DecodeStatusline(ctx, host, input)
	if err != nil {
		return 0, err
	}
	return u.SaveCapture(ctx, capture)
}

func (u *quotaUsecase) DecodeStatusline(ctx context.Context, host types.QuotaHost, input io.Reader) (QuotaCapture, error) {
	source, ok := u.deps.Statusline[host]
	if !ok || source == nil {
		return QuotaCapture{}, xerrors.Errorf("no statusline quota source for host %q: %w", host, types.ErrInvalidQuota)
	}
	now := u.deps.Clock.Now().UTC()
	readings, err := source.Decode(ctx, input, now)
	if err != nil {
		return QuotaCapture{}, xerrors.Errorf("failed to decode %s statusline quota: %w", host, err)
	}
	return QuotaCapture{host: host, readings: readings, capturedAt: now}, nil
}

func (u *quotaUsecase) SaveCapture(ctx context.Context, capture QuotaCapture) (int, error) {
	if capture.Empty() {
		return 0, nil
	}
	if u.deps.Repository == nil {
		return 0, xerrors.Errorf("quota repository is not configured")
	}
	return u.save(ctx, capture.host, capture.readings, capture.capturedAt)
}

func (u *quotaUsecase) RefreshCodex(ctx context.Context) (int, error) {
	if u.deps.Repository == nil || u.deps.Codex == nil {
		return 0, xerrors.Errorf("codex quota dependencies are not configured")
	}
	readings, err := u.deps.Codex.ReadWindows(ctx)
	if err != nil {
		return 0, xerrors.Errorf("failed to read codex rate limits: %w", err)
	}
	return u.save(ctx, types.QuotaHostCodex, readings, u.deps.Clock.Now().UTC())
}

// save validates each reading on its own: a bad bucket (invalid ID, zero
// reset time, out-of-range value) is reported through
// application.QuotaRejectedReadingsError while the valid buckets of the same
// capture are still recorded.
func (u *quotaUsecase) save(ctx context.Context, host types.QuotaHost, readings []application.QuotaReading, now time.Time) (int, error) {
	if len(readings) == 0 {
		return 0, nil
	}
	source, err := types.QuotaSourceFor(host)
	if err != nil {
		return 0, xerrors.Errorf("invalid quota host: %w", err)
	}
	snapshots := make([]model.QuotaSnapshot, 0, len(readings))
	var rejected []application.QuotaRejectedReading
	for index, reading := range readings {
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
			rejected = append(rejected, rejectedQuotaReading(index, reading.Bucket))
			continue
		}
		snapshots = append(snapshots, snapshot)
	}
	saved := 0
	if len(snapshots) > 0 {
		written, err := u.deps.Repository.SaveLatest(ctx, snapshots)
		if err != nil {
			return 0, xerrors.Errorf("failed to save %s quota: %w", host, err)
		}
		saved = written
	}
	if len(rejected) > 0 {
		return saved, xerrors.Errorf("partial %s quota capture: %w", host, &application.QuotaRejectedReadingsError{
			Host: host, Saved: saved, Rejected: rejected,
		})
	}
	return saved, nil
}

func rejectedQuotaReading(index int, bucket types.QuotaBucket) application.QuotaRejectedReading {
	if _, err := types.QuotaBucketOf(bucket.String()); err != nil {
		return application.QuotaRejectedReading{Bucket: "#" + strconv.Itoa(index+1), Reason: application.QuotaRejectedInvalidBucket}
	}
	return application.QuotaRejectedReading{Bucket: bucket.String(), Reason: application.QuotaRejectedInvalidValue}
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
		if a, b := quotaWindowOrder(snapshots[i].Window()), quotaWindowOrder(snapshots[j].Window()); a != b {
			return a < b
		}
		return snapshots[i].Bucket() < snapshots[j].Bucket()
	})
	report := apptypes.QuotaReport{
		GeneratedAt:       now.Format(time.RFC3339),
		StaleAfterSeconds: int64(QuotaStaleAfter / time.Second),
		Hosts:             []apptypes.QuotaHostView{},
	}
	byHost := map[types.QuotaHost][]model.QuotaSnapshot{}
	for _, snapshot := range snapshots {
		byHost[snapshot.Host()] = append(byHost[snapshot.Host()], snapshot)
	}
	for _, host := range types.QuotaHosts() {
		hostSnapshots := byHost[host]
		windows := make([]apptypes.QuotaWindowRow, 0, len(hostSnapshots))
		for _, snapshot := range hostSnapshots {
			windows = append(windows, quotaWindowRow(snapshot, now))
		}
		view := apptypes.QuotaHostView{
			Host:         host.String(),
			Status:       quotaHostStatus(windows),
			RefreshError: refreshErrors[host],
			Windows:      windows,
		}
		if binding, ok := model.BindingQuotaSnapshot(hostSnapshots, now, QuotaStaleAfter); ok {
			row := quotaWindowRow(binding, now)
			view.Binding = &row
		}
		report.Hosts = append(report.Hosts, view)
	}
	return report, nil
}

// quotaWindowOrder lists the shorter documented window first, then the
// weekly window, then windows the host does not classify.
func quotaWindowOrder(window types.QuotaWindow) int {
	switch window {
	case types.QuotaWindowFiveHour:
		return 0
	case types.QuotaWindowWeekly:
		return 1
	default:
		return 2
	}
}

func quotaWindowRow(snapshot model.QuotaSnapshot, now time.Time) apptypes.QuotaWindowRow {
	row := apptypes.QuotaWindowRow{
		Host:       snapshot.Host().String(),
		Bucket:     snapshot.Bucket().String(),
		WindowKind: snapshot.Window().String(),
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

func quotaHostStatus(windows []apptypes.QuotaWindowRow) string {
	if len(windows) == 0 {
		return types.QuotaStatusMissing.String()
	}
	status := windows[0].Status
	for _, window := range windows[1:] {
		if window.Status != status {
			return "mixed"
		}
	}
	return status
}

package usecase_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type quotaClock struct{ now time.Time }

func (c *quotaClock) Now() time.Time { return c.now }

type memoryQuotaRepository struct {
	saved   []model.QuotaSnapshot
	saveErr error
}

func (r *memoryQuotaRepository) SaveLatest(_ context.Context, snapshots []model.QuotaSnapshot) (int, error) {
	if r.saveErr != nil {
		return 0, r.saveErr
	}
	r.saved = append(r.saved, snapshots...)
	return len(snapshots), nil
}

func (r *memoryQuotaRepository) ListLatest(context.Context) ([]model.QuotaSnapshot, error) {
	return append([]model.QuotaSnapshot(nil), r.saved...), nil
}

type stubStatuslineSource struct {
	readings []application.QuotaReading
	err      error
}

func (s stubStatuslineSource) Decode(context.Context, io.Reader, time.Time) ([]application.QuotaReading, error) {
	return s.readings, s.err
}

type stubCodexReader struct {
	readings []application.QuotaReading
	err      error
}

func (s stubCodexReader) ReadWindows(context.Context) ([]application.QuotaReading, error) {
	return s.readings, s.err
}

func floatPtr(v float64) *float64 { return &v }
func stringPtr(v string) *string  { return &v }

func TestQuotaUsecase_CaptureAndReportKeepsHostsIndependent(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	clock := &quotaClock{now: start}
	repo := &memoryQuotaRepository{}
	reset := start.Add(72 * time.Hour)
	uc := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{
		Statusline: map[types.QuotaHost]application.QuotaStatuslineSource{
			types.QuotaHostClaude: stubStatuslineSource{readings: []application.QuotaReading{
				{Bucket: "seven_day", Window: types.QuotaWindowWeekly, RemainingPercent: types.Some(58.8), ResetsAt: types.Some(reset)},
				{Bucket: "five_hour", Window: types.QuotaWindowFiveHour, RemainingPercent: types.Some(77.0), ResetsAt: types.Some(start.Add(4 * time.Hour))},
			}},
			types.QuotaHostAntigravity: stubStatuslineSource{readings: []application.QuotaReading{
				{Bucket: "gemini-pool", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(93.78)},
				{Bucket: "shared-pool", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(40.0)},
			}},
		},
		Codex:      stubCodexReader{err: &application.QuotaReadError{Code: application.QuotaReadErrorTimeout}},
		Repository: repo,
		Clock:      clock,
	})
	ctx := context.Background()
	if n, err := uc.CaptureStatusline(ctx, types.QuotaHostClaude, strings.NewReader("{}")); err != nil || n != 2 {
		t.Fatalf("CaptureStatusline(claude) = %d, %v", n, err)
	}
	if n, err := uc.CaptureStatusline(ctx, types.QuotaHostAntigravity, strings.NewReader("{}")); err != nil || n != 2 {
		t.Fatalf("CaptureStatusline(antigravity) = %d, %v", n, err)
	}
	_, refreshErr := uc.RefreshCodex(ctx)
	if application.QuotaReadErrorCode(refreshErr) != application.QuotaReadErrorTimeout {
		t.Fatalf("RefreshCodex() error = %v", refreshErr)
	}
	clock.now = start.Add(time.Minute)
	report, err := uc.Report(ctx, map[types.QuotaHost]string{types.QuotaHostCodex: application.QuotaReadErrorTimeout})
	if err != nil {
		t.Fatal(err)
	}
	claudeWeekly := apptypes.QuotaWindowRow{
		Host: "claude", Bucket: "seven_day", WindowKind: "weekly", Status: "current",
		RemainingPercent: floatPtr(58.8), ResetsAt: stringPtr("2026-12-14T00:00:00Z"),
		CapturedAt: "2026-12-11T00:00:00Z", AgeSeconds: 60, Source: "claude_statusline",
	}
	want := apptypes.QuotaReport{
		GeneratedAt:       "2026-12-11T00:01:00Z",
		StaleAfterSeconds: 21600,
		Hosts: []apptypes.QuotaHostView{
			{Host: "claude", Status: "current", Binding: &claudeWeekly, Windows: []apptypes.QuotaWindowRow{
				{
					Host: "claude", Bucket: "five_hour", WindowKind: "five_hour", Status: "current",
					RemainingPercent: floatPtr(77), ResetsAt: stringPtr("2026-12-11T04:00:00Z"),
					CapturedAt: "2026-12-11T00:00:00Z", AgeSeconds: 60, Source: "claude_statusline",
				},
				claudeWeekly,
			}},
			{Host: "codex", Status: "missing", RefreshError: "timeout", Windows: []apptypes.QuotaWindowRow{}},
			{Host: "antigravity", Status: "partial", Windows: []apptypes.QuotaWindowRow{
				{
					Host: "antigravity", Bucket: "gemini-pool", WindowKind: "unclassified", Status: "partial",
					RemainingPercent: floatPtr(93.78),
					CapturedAt:       "2026-12-11T00:00:00Z", AgeSeconds: 60, Source: "antigravity_statusline",
				},
				{
					Host: "antigravity", Bucket: "shared-pool", WindowKind: "unclassified", Status: "partial",
					RemainingPercent: floatPtr(40),
					CapturedAt:       "2026-12-11T00:00:00Z", AgeSeconds: 60, Source: "antigravity_statusline",
				},
			}},
		},
	}
	if diff := cmp.Diff(want, report); diff != "" {
		t.Fatalf("Report() mismatch (-want +got):\n%s", diff)
	}

	clock.now = reset.Add(time.Second)
	report, err = uc.Report(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Hosts[0].Windows[1].Status; got != "stale" {
		t.Fatalf("claude weekly status after reset = %q, want stale", got)
	}
	if report.Hosts[0].Binding != nil {
		t.Fatalf("claude binding after every window went stale = %+v, want nil", report.Hosts[0].Binding)
	}
}

func TestQuotaUsecase_CaptureStatuslineFailures(t *testing.T) {
	t.Parallel()
	decodeErr := errors.New("decode")
	tests := []struct {
		name   string
		host   types.QuotaHost
		source application.QuotaStatuslineSource
		repo   *memoryQuotaRepository
		want   int
		fails  bool
	}{
		{name: "host without statusline source", host: types.QuotaHostCodex, repo: &memoryQuotaRepository{}, fails: true},
		{name: "decode error", host: types.QuotaHostClaude, source: stubStatuslineSource{err: decodeErr}, repo: &memoryQuotaRepository{}, fails: true},
		{name: "no quota yet writes nothing", host: types.QuotaHostClaude, source: stubStatuslineSource{}, repo: &memoryQuotaRepository{saveErr: errors.New("must not save")}},
		{name: "invalid bucket rejected", host: types.QuotaHostClaude, source: stubStatuslineSource{readings: []application.QuotaReading{{Bucket: "bad bucket", Window: types.QuotaWindowWeekly}}}, repo: &memoryQuotaRepository{}, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sources := map[types.QuotaHost]application.QuotaStatuslineSource{}
			if tt.source != nil {
				sources[tt.host] = tt.source
			}
			uc := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{Statusline: sources, Repository: tt.repo, Clock: &quotaClock{now: time.Unix(1, 0)}})
			n, err := uc.CaptureStatusline(context.Background(), tt.host, strings.NewReader(""))
			if tt.fails != (err != nil) || n != tt.want {
				t.Fatalf("CaptureStatusline() = %d, %v", n, err)
			}
		})
	}
}

// One bad bucket (zero reset time, invalid ID) must not drop the valid
// buckets of the same capture, and the rejection must be reported without
// echoing an invalid ID.
func TestQuotaUsecase_CaptureStatuslineRecordsValidBucketsAndReportsRejected(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	repo := &memoryQuotaRepository{}
	uc := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{
		Statusline: map[types.QuotaHost]application.QuotaStatuslineSource{
			types.QuotaHostAntigravity: stubStatuslineSource{readings: []application.QuotaReading{
				{Bucket: "gemini/pro", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(50.0), ResetsAt: types.Some(now.Add(time.Hour))},
				{Bucket: "zero-reset", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(10.0), ResetsAt: types.Some(time.Time{})},
				{Bucket: "PRIVATE id with spaces", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(20.0)},
				{Bucket: "shared-pool", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(40.0)},
			}},
		},
		Repository: repo,
		Clock:      &quotaClock{now: now},
	})
	n, err := uc.CaptureStatusline(context.Background(), types.QuotaHostAntigravity, strings.NewReader("{}"))
	if n != 2 {
		t.Fatalf("CaptureStatusline() saved = %d, want 2 (err %v)", n, err)
	}
	var rejected *application.QuotaRejectedReadingsError
	if !errors.As(err, &rejected) {
		t.Fatalf("CaptureStatusline() error = %v, want QuotaRejectedReadingsError", err)
	}
	wantRejected := []application.QuotaRejectedReading{
		{Bucket: "zero-reset", Reason: application.QuotaRejectedInvalidValue},
		{Bucket: "#3", Reason: application.QuotaRejectedInvalidBucket},
	}
	if diff := cmp.Diff(wantRejected, rejected.Rejected); diff != "" {
		t.Fatalf("rejected mismatch (-want +got):\n%s", diff)
	}
	if rejected.Saved != 2 || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("rejected error = %v", err)
	}
	var saved []string
	for _, snapshot := range repo.saved {
		saved = append(saved, snapshot.Bucket().String())
	}
	if diff := cmp.Diff([]string{"gemini/pro", "shared-pool"}, saved); diff != "" {
		t.Fatalf("saved buckets mismatch (-want +got):\n%s", diff)
	}
}

package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	_ "modernc.org/sqlite"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/sqlite"
)

type quotaRow struct {
	Host      string
	Bucket    string
	Window    string
	Remaining *float64
	ResetsAt  *string
	Disabled  bool
	Captured  string
	Source    string
}

func quotaRows(t *testing.T, snapshots []model.QuotaSnapshot) []quotaRow {
	t.Helper()
	rows := make([]quotaRow, 0, len(snapshots))
	for _, s := range snapshots {
		row := quotaRow{
			Host: s.Host().String(), Bucket: s.Bucket().String(), Window: s.Window().String(),
			Disabled: s.Disabled(), Captured: s.CapturedAt().Format(time.RFC3339Nano), Source: s.Source().String(),
		}
		if v, ok := s.RemainingPercent().Value(); ok {
			row.Remaining = &v
		}
		if v, ok := s.ResetsAt().Value(); ok {
			formatted := v.Format(time.RFC3339Nano)
			row.ResetsAt = &formatted
		}
		rows = append(rows, row)
	}
	return rows
}

func mustQuotaSnapshot(t *testing.T, host types.QuotaHost, bucket types.QuotaBucket, window types.QuotaWindow, remaining types.Optional[float64], reset types.Optional[time.Time], at time.Time) model.QuotaSnapshot {
	t.Helper()
	source, err := types.QuotaSourceFor(host)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := model.QuotaSnapshotOf(model.QuotaSnapshotInput{
		Host: host, Bucket: bucket, Window: window, RemainingPercent: remaining, ResetsAt: reset, CapturedAt: at, Source: source,
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestQuotaSnapshotDatasource_SaveLatestKeepsNewestPerBucket(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	database := sqlite.NewDatabase(dbPath, onDiskSQLiteMigrations(t))
	if err := sqlite.NewStoreManagementDatasource(database).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	ds := sqlite.NewQuotaSnapshotDatasource(database)
	t0 := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	reset := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	fiveHourReset := time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC)

	if _, err := ds.SaveLatest(ctx, []model.QuotaSnapshot{
		mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(60.0), types.Some(reset), t0),
		mustQuotaSnapshot(t, types.QuotaHostClaude, "five_hour", types.QuotaWindowFiveHour, types.Some(20.0), types.Some(fiveHourReset), t0),
		mustQuotaSnapshot(t, types.QuotaHostAntigravity, "shared-x", types.QuotaWindowUnclassified, types.None[float64](), types.None[time.Time](), t0),
	}); err != nil {
		t.Fatal(err)
	}
	// Newer capture replaces; an older capture arriving late is ignored.
	if _, err := ds.SaveLatest(ctx, []model.QuotaSnapshot{
		mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(55.5), types.Some(reset), t0.Add(time.Minute)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.SaveLatest(ctx, []model.QuotaSnapshot{
		mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(99.0), types.Some(reset), t0.Add(-time.Minute)),
	}); err != nil {
		t.Fatal(err)
	}
	got, err := ds.ListLatest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	remaining := 55.5
	resetText := "2026-12-14T00:00:00Z"
	fiveHourRemaining := 20.0
	fiveHourResetText := "2026-12-11T05:00:00Z"
	// Two windows of one host are kept as separate rows; updating the weekly
	// window never touches the five-hour row.
	want := []quotaRow{
		{Host: "antigravity", Bucket: "shared-x", Window: "unclassified", Captured: "2026-12-11T01:00:00Z", Source: "antigravity_statusline"},
		{Host: "claude", Bucket: "five_hour", Window: "five_hour", Remaining: &fiveHourRemaining, ResetsAt: &fiveHourResetText, Captured: "2026-12-11T01:00:00Z", Source: "claude_statusline"},
		{Host: "claude", Bucket: "seven_day", Window: "weekly", Remaining: &remaining, ResetsAt: &resetText, Captured: "2026-12-11T01:01:00Z", Source: "claude_statusline"},
	}
	if diff := cmp.Diff(want, quotaRows(t, got)); diff != "" {
		t.Fatalf("ListLatest() mismatch (-want +got):\n%s", diff)
	}

	// Only the allowlisted columns exist: no payload/account/email column.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('quota_snapshots') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, name)
	}
	wantColumns := []string{"host", "bucket", "window_kind", "remaining_percent", "resets_at", "disabled", "captured_at", "source"}
	if diff := cmp.Diff(wantColumns, columns); diff != "" {
		t.Fatalf("quota_snapshots columns mismatch (-want +got):\n%s", diff)
	}
}

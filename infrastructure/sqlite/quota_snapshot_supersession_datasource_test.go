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

func newQuotaDatasource(t *testing.T) (*sqlite.QuotaSnapshotDatasource, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	database := sqlite.NewDatabase(dbPath, onDiskSQLiteMigrations(t))
	if err := sqlite.NewStoreManagementDatasource(database).Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	return sqlite.NewQuotaSnapshotDatasource(database), dbPath
}

// An idle Claude session reports its last API response with a fresh capture
// time. The stored value must never move back to more remaining quota within
// one window, and an unchanged redraw must not be written.
func TestQuotaSnapshotDatasource_SaveLatestKeepsStaleCapturesOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := newQuotaDatasource(t)
	t0 := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	reset := t0.Add(48 * time.Hour)
	weekly := func(remaining float64, resetsAt, at time.Time) model.QuotaSnapshot {
		return mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(remaining), types.Some(resetsAt), at)
	}
	type stored struct {
		Remaining float64
		ResetsAt  string
		Captured  string
	}
	steps := []struct {
		name      string
		snapshots []model.QuotaSnapshot
		wantSaved int
		want      stored
	}{
		{
			name:      "first capture is written",
			snapshots: []model.QuotaSnapshot{weekly(40, reset, t0)},
			wantSaved: 1,
			want:      stored{Remaining: 40, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T01:00:00Z"},
		},
		{
			name:      "idle session with more remaining in the same window is kept out",
			snapshots: []model.QuotaSnapshot{weekly(60, reset, t0.Add(time.Hour))},
			want:      stored{Remaining: 40, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T01:00:00Z"},
		},
		{
			name:      "idle session from an ended window is kept out",
			snapshots: []model.QuotaSnapshot{weekly(95, t0.Add(-time.Hour), t0.Add(2*time.Hour))},
			want:      stored{Remaining: 40, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T01:00:00Z"},
		},
		{
			name:      "unchanged redraw within the refresh interval is not written",
			snapshots: []model.QuotaSnapshot{weekly(40, reset, t0.Add(30*time.Second))},
			want:      stored{Remaining: 40, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T01:00:00Z"},
		},
		{
			name:      "lower remaining replaces, and a stale reading later in the batch does not",
			snapshots: []model.QuotaSnapshot{weekly(30, reset, t0.Add(3*time.Hour)), weekly(45, reset, t0.Add(3*time.Hour+time.Second))},
			wantSaved: 1,
			want:      stored{Remaining: 30, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T04:00:00Z"},
		},
		{
			name:      "unchanged value after the refresh interval refreshes the capture time",
			snapshots: []model.QuotaSnapshot{weekly(30, reset, t0.Add(3*time.Hour+2*time.Minute))},
			wantSaved: 1,
			want:      stored{Remaining: 30, ResetsAt: "2026-12-13T01:00:00Z", Captured: "2026-12-11T04:02:00Z"},
		},
		{
			name:      "a later reset is a new window",
			snapshots: []model.QuotaSnapshot{weekly(100, reset.Add(7*24*time.Hour), t0.Add(4*time.Hour))},
			wantSaved: 1,
			want:      stored{Remaining: 100, ResetsAt: "2026-12-20T01:00:00Z", Captured: "2026-12-11T05:00:00Z"},
		},
	}
	for _, step := range steps {
		saved, err := ds.SaveLatest(ctx, step.snapshots)
		if err != nil {
			t.Fatalf("%s: SaveLatest() error = %v", step.name, err)
		}
		if saved != step.wantSaved {
			t.Fatalf("%s: SaveLatest() saved = %d, want %d", step.name, saved, step.wantSaved)
		}
		rows, err := ds.ListLatest(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%s: ListLatest() = %d rows, %v", step.name, len(rows), err)
		}
		row := quotaRows(t, rows)[0]
		got := stored{Remaining: *row.Remaining, ResetsAt: *row.ResetsAt, Captured: row.Captured}
		if diff := cmp.Diff(step.want, got); diff != "" {
			t.Fatalf("%s: stored mismatch (-want +got):\n%s", step.name, diff)
		}
	}
}

// captured_at and resets_at must stay fixed-width so a lexical comparison
// orders them (#1185). RFC3339Nano drops trailing zeros: "…:00Z" sorts after
// "…:00.5Z" although it is earlier.
func TestQuotaSnapshotDatasource_StoresFixedWidthTimestamps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, dbPath := newQuotaDatasource(t)
	t0 := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	reset := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for _, snapshot := range []model.QuotaSnapshot{
		mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(40.0), types.Some(reset), t0),
		mustQuotaSnapshot(t, types.QuotaHostClaude, "seven_day", types.QuotaWindowWeekly, types.Some(39.0), types.Some(reset), t0.Add(500*time.Millisecond)),
	} {
		if saved, err := ds.SaveLatest(ctx, []model.QuotaSnapshot{snapshot}); err != nil || saved != 1 {
			t.Fatalf("SaveLatest() = %d, %v", saved, err)
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var remaining float64
	var capturedAt, resetsAt string
	if err := db.QueryRowContext(ctx, `SELECT remaining_percent, captured_at, resets_at FROM quota_snapshots`).Scan(&remaining, &capturedAt, &resetsAt); err != nil {
		t.Fatal(err)
	}
	want := []any{39.0, "2026-12-11T01:00:00.500000000Z", "2026-12-14T00:00:00.000000000Z"}
	if diff := cmp.Diff(want, []any{remaining, capturedAt, resetsAt}); diff != "" {
		t.Fatalf("stored timestamps mismatch (-want +got):\n%s", diff)
	}
}

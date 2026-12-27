package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	_ "modernc.org/sqlite"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

func newUsageSourceCursorStore(t *testing.T) (*UsageSourceCursorDatasource, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	database := NewDatabase(dbPath, os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
	if err := NewStoreManagementDatasource(database).Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	raw, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return NewUsageSourceCursorDatasource(database), raw
}

func TestUsageSourceCursorDatasource_SaveAndFind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sut, _ := newUsageSourceCursorStore(t)
	now := time.Date(2026, 12, 27, 1, 2, 3, 0, time.UTC)

	got, err := sut.FindProgress(ctx, "codex", "session")
	if err != nil {
		t.Fatalf("FindProgress(never read) error = %v", err)
	}
	if _, present := got.Value(); present {
		t.Fatal("FindProgress(never read) returned a position")
	}

	first := application.UsageSourceProgress{
		Cursor:       application.UsageSourceCursor{Offset: 10, Fingerprint: "a", ParserState: `{"turn":1}`},
		PendingBytes: 5,
	}
	second := application.UsageSourceProgress{
		Cursor:        application.UsageSourceCursor{Offset: 15, Fingerprint: "b", ParserState: `{"turn":2}`},
		BlockedReason: "record too large",
	}
	other := application.UsageSourceProgress{Cursor: application.UsageSourceCursor{Offset: 99, Fingerprint: "c"}}
	for _, save := range []struct {
		client   types.Client
		progress application.UsageSourceProgress
	}{{"codex", first}, {"claude", other}, {"codex", second}} {
		if err := sut.SaveProgress(ctx, save.client, "session", save.progress, now); err != nil {
			t.Fatalf("SaveProgress(%s) error = %v", save.client, err)
		}
	}
	for client, want := range map[types.Client]application.UsageSourceProgress{"codex": second, "claude": other} {
		found, err := sut.FindProgress(ctx, client, "session")
		if err != nil {
			t.Fatalf("FindProgress(%s) error = %v", client, err)
		}
		progress, present := found.Value()
		if !present {
			t.Fatalf("FindProgress(%s) returned nothing", client)
		}
		if diff := cmp.Diff(want, progress); diff != "" {
			t.Errorf("FindProgress(%s) mismatch (-want +got):\n%s", client, diff)
		}
	}
}

func TestUsageSourceCursorDatasource_ListUnfinishedSince(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sut, raw := newUsageSourceCursorStore(t)
	since := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	for _, row := range []struct {
		session  types.SessionID
		progress application.UsageSourceProgress
		at       time.Time
	}{
		{"finished", application.UsageSourceProgress{}, since.Add(3 * time.Hour)},
		{"expired", application.UsageSourceProgress{PendingBytes: 1}, since.Add(-time.Nanosecond)},
		{"boundary", application.UsageSourceProgress{PendingBytes: 2}, since},
		// A fractional second sorts after the whole second it belongs to.
		{"fraction", application.UsageSourceProgress{BlockedReason: "blocked"}, since.Add(time.Millisecond)},
		{"latest", application.UsageSourceProgress{PendingBytes: 3}, since.Add(time.Hour)},
	} {
		if err := sut.SaveProgress(ctx, "claude", row.session, row.progress, row.at); err != nil {
			t.Fatalf("SaveProgress(%s) error = %v", row.session, err)
		}
	}

	want := []application.UnfinishedUsageSource{
		{Client: "claude", SessionID: "latest", PendingBytes: 3, UpdatedAt: since.Add(time.Hour)},
		{Client: "claude", SessionID: "fraction", BlockedReason: "blocked", UpdatedAt: since.Add(time.Millisecond)},
		{Client: "claude", SessionID: "boundary", PendingBytes: 2, UpdatedAt: since},
	}
	for _, tt := range []struct {
		name  string
		limit int
		want  []application.UnfinishedUsageSource
	}{
		{"returns unfinished sources in the window, latest first", 10, want},
		{"stops at the limit", 2, want[:2]},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sut.ListUnfinishedSince(ctx, since, tt.limit)
			if err != nil {
				t.Fatalf("ListUnfinishedSince() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ListUnfinishedSince() mismatch (-want +got):\n%s", diff)
			}
		})
	}
	t.Run("uses the partial index", func(t *testing.T) {
		plan := strings.Join(explainConsolidationQueryPlan(
			t, raw, listUnfinishedUsageSourcesQuery, formatMemoryValidityTimestamp(since), 10,
		), "\n")
		if !strings.Contains(plan, "SEARCH usage_source_cursors USING INDEX idx_usage_source_cursors_unfinished") {
			t.Fatalf("plan does not search the partial index:\n%s", plan)
		}
	})
}

func TestUsageSourceCursorDatasource_RejectsInvalidRows(t *testing.T) {
	t.Parallel()
	sut, _ := newUsageSourceCursorStore(t)
	for _, tt := range []struct {
		name     string
		client   types.Client
		session  types.SessionID
		progress application.UsageSourceProgress
	}{
		{"unsupported client", "grok", "s", application.UsageSourceProgress{}},
		{"empty session", "codex", "", application.UsageSourceProgress{}},
		{"negative offset", "codex", "s", application.UsageSourceProgress{Cursor: application.UsageSourceCursor{Offset: -1}}},
		{"negative pending bytes", "codex", "s", application.UsageSourceProgress{PendingBytes: -1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := sut.SaveProgress(context.Background(), tt.client, tt.session, tt.progress, time.Now()); err == nil {
				t.Fatal("SaveProgress() accepted an invalid row")
			}
		})
	}
}

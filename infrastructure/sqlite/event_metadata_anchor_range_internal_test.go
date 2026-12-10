package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

type anchorRangeFixtureRow struct {
	id, workspace, sessionID, sourceHook string
	createdAt                            time.Time
}

func newAnchorRangeFixture(t *testing.T) (*Database, *sql.DB, []anchorRangeFixtureRow) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	migrations := os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations"))
	database := NewDatabase(dbPath, migrations)
	if err := NewStoreManagementDatasource(database).Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	base := time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)
	rows := make([]anchorRangeFixtureRow, 0, 60)
	for i := range 60 {
		row := anchorRangeFixtureRow{
			id:        fmt.Sprintf("event-%03d", i),
			workspace: []string{"repo-current", "repo-other"}[i%2],
			sessionID: []string{"session-1", "session-2", "session-3"}[i%3],
			// Pairs share a timestamp so the (created_at, id) keyset tie-break matters.
			createdAt: base.Add(time.Duration(i/2) * time.Second),
		}
		if i%4 == 0 {
			row.sourceHook = "stop"
		}
		rows = append(rows, row)
		if _, err := db.ExecContext(ctx, `INSERT INTO events(id, kind, client, agent, session_id, workspace, body, created_at, source_hook)
			VALUES (?, 'note', 'hook', 'codex', ?, ?, '', ?, NULLIF(?, ''))`,
			row.id, row.sessionID, row.workspace, row.createdAt.Format(time.RFC3339Nano), row.sourceHook); err != nil {
			t.Fatalf("insert %s: %v", row.id, err)
		}
	}
	return database, db, rows
}

// expectedAnchorRangeIDs is the reference membership: every filter applied
// independently, newest first, ties broken by descending ID.
func expectedAnchorRangeIDs(rows []anchorRangeFixtureRow, criteria apptypes.EventListCriteria) []string {
	matched := make([]anchorRangeFixtureRow, 0, len(rows))
	anchor := criteria.PageAnchor()
	for _, row := range rows {
		switch {
		case criteria.Workspace() != "" && row.workspace != criteria.Workspace().String():
		case criteria.SessionID() != "" && row.sessionID != criteria.SessionID().String():
		case criteria.SourceHook() != "" && row.sourceHook != criteria.SourceHook():
		case !criteria.From().IsZero() && row.createdAt.Before(criteria.From()):
		case !criteria.To().IsZero() && !row.createdAt.Before(criteria.To()):
		case !anchor.IsZero() && (row.createdAt.After(anchor.CreatedAt()) ||
			row.createdAt.Equal(anchor.CreatedAt()) && row.id >= anchor.EventID().String()):
		default:
			matched = append(matched, row)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].createdAt.Equal(matched[j].createdAt) {
			return matched[i].createdAt.After(matched[j].createdAt)
		}
		return matched[i].id > matched[j].id
	})
	ids := make([]string, 0, criteria.Limit())
	for _, row := range matched {
		if len(ids) == criteria.Limit() {
			break
		}
		ids = append(ids, row.id)
	}
	return ids
}

func TestListRecentMetadataKeepsResultsForRangeAndAnchorCombinations(t *testing.T) {
	database, _, rows := newAnchorRangeFixture(t)
	base := time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return base.Add(time.Duration(seconds) * time.Second) }
	anchor := func(seconds int, id string) apptypes.EventPageAnchor {
		value, err := apptypes.EventPageAnchorOf(at(seconds), types.EventID(id))
		if err != nil {
			t.Fatalf("EventPageAnchorOf() error = %v", err)
		}
		return value
	}
	workspace := types.Workspace("repo-current")
	tests := []struct {
		name     string
		criteria apptypes.EventListCriteria
	}{
		{"unbounded", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).Build()},
		{"from only", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(20)).Build()},
		{"to only", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).To(at(10)).Build()},
		{"from and to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(3)).To(at(10)).Build()},
		{"empty window", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(100)).To(at(200)).Build()},
		{"anchor without range", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).PageAnchor(anchor(12, "event-024")).Build()},
		{"anchor before to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(2)).To(at(25)).PageAnchor(anchor(12, "event-024")).Build()},
		{"anchor tie before to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(2)).To(at(25)).PageAnchor(anchor(12, "event-025")).Build()},
		{"anchor equal to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(2)).To(at(12)).PageAnchor(anchor(12, "event-024")).Build()},
		// A same-timestamp row with a smaller ID (event-024) sits below this anchor
		// but at the bound, so dropping the bound for anchor == to would leak it.
		{"anchor tie equal to across workspaces", apptypes.NewEventListCriteriaBuilder(7).From(at(2)).To(at(12)).PageAnchor(anchor(12, "event-025")).Build()},
		{"anchor after to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(2)).To(at(8)).PageAnchor(anchor(12, "event-024")).Build()},
		{"anchor below from", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).From(at(20)).To(at(25)).PageAnchor(anchor(12, "event-024")).Build()},
		{"anchor with to only", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).To(at(25)).PageAnchor(anchor(12, "event-024")).Build()},
		{"workspace session anchor before to", apptypes.NewEventListCriteriaBuilder(7).Workspace(workspace).SessionID("session-1").From(at(0)).To(at(25)).PageAnchor(anchor(20, "event-040")).Build()},
		{"session anchor before to", apptypes.NewEventListCriteriaBuilder(7).SessionID("session-2").To(at(25)).PageAnchor(anchor(20, "event-040")).Build()},
		{"all workspaces anchor before to", apptypes.NewEventListCriteriaBuilder(7).From(at(1)).To(at(25)).PageAnchor(anchor(20, "event-040")).Build()},
		{"source hook anchor before to", apptypes.NewEventListCriteriaBuilder(7).SourceHook("stop").To(at(25)).PageAnchor(anchor(20, "event-040")).Build()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewEventDatasource(database).ListRecentMetadata(context.Background(), tt.criteria)
			if err != nil {
				t.Fatalf("ListRecentMetadata() error = %v", err)
			}
			gotIDs := make([]string, 0, len(got))
			for _, row := range got {
				gotIDs = append(gotIDs, row.EventID().String())
			}
			if diff := cmp.Diff(expectedAnchorRangeIDs(rows, tt.criteria), gotIDs); diff != "" {
				t.Fatalf("metadata page mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAnchoredRangePageSeeksFromAnchorInsteadOfUpperBound(t *testing.T) {
	_, db, _ := newAnchorRangeFixture(t)
	base := time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)
	anchor, err := apptypes.EventPageAnchorOf(base.Add(5*time.Second), types.EventID("event-010"))
	if err != nil {
		t.Fatalf("EventPageAnchorOf() error = %v", err)
	}
	tests := []struct {
		name      string
		criteria  apptypes.EventListCriteria
		wantIndex string // empty when the planner may pick either scope index
	}{
		{"workspace history page", apptypes.NewEventListCriteriaBuilder(65).Workspace("repo-current").From(base).To(base.Add(time.Hour)).PageAnchor(anchor).Build(), "idx_event_metadata_workspace_created_at_norm_id_desc"},
		{"workspace session page", apptypes.NewEventListCriteriaBuilder(65).Workspace("repo-current").SessionID("session-1").From(base).To(base.Add(time.Hour)).PageAnchor(anchor).Build(), ""},
		{"session page", apptypes.NewEventListCriteriaBuilder(65).SessionID("session-1").From(base).To(base.Add(time.Hour)).PageAnchor(anchor).Build(), "idx_event_metadata_session_created_at_norm_id_desc"},
		{"source hook page", apptypes.NewEventListCriteriaBuilder(65).SourceHook("stop").From(base).To(base.Add(time.Hour)).PageAnchor(anchor).Build(), "idx_event_metadata_source_hook_created_at_norm_id_desc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var plan []string
			explain := func(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
				plan = explainQueryPlan(t, db, query, args...)
				return db.QueryContext(ctx, query, args...)
			}
			rows, err := queryRecentEventMetadataWith(
				context.Background(), explain, tt.criteria,
				formatMetadataOptionalTimestamp(tt.criteria.From()),
				formatMetadataOptionalTimestamp(tt.criteria.To()),
				tt.criteria.Limit(), tt.criteria.Offset(),
			)
			if err != nil {
				t.Fatalf("queryRecentEventMetadataWith() error = %v", err)
			}
			_ = rows.Close()
			if tt.wantIndex != "" {
				assertPlanUsesOrderedIndex(t, plan, tt.wantIndex)
			}
			if joined := strings.Join(plan, "\n"); strings.Contains(joined, "USE TEMP B-TREE") {
				t.Fatalf("anchored range page sorts outside its ordering index:\n%s", joined)
			}
			if joined := strings.Join(plan, "\n"); !strings.Contains(joined, "(created_at_norm,id)<(?,?)") {
				t.Fatalf("anchored range page must seek from the keyset anchor, not the window upper bound:\n%s", joined)
			}
		})
	}
}

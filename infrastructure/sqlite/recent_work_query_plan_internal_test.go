package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A store has no planner statistics, so SQLite prefers the kind index for an
// equality on kind. One session's rows then cost a read of every row of that
// kind in the store (#2577).
func TestSessionScopedHandoffQueriesUseSessionIndex(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := NewDatabase(filepath.Join(t.TempDir(), "traceary.db"), os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
	if err := NewStoreManagementDatasource(database).Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	db, err := database.open(ctx)
	if err != nil {
		t.Fatalf("open() error = %v", err)
	}
	defer database.release(db)

	tests := []struct {
		name  string
		query string
		args  []any
	}{
		{name: "recent work ranking", query: listRecentWorkCandidatesQuery, args: []any{"workspace", ""}},
		{name: "recent work content", query: selectRecentWorkSessionQuery, args: []any{"session"}},
		{name: "first prompts", query: selectFirstPromptIDsQuery, args: []any{"session", 5}},
		{name: "recent commands", query: selectRecentCommandPreviewsQuery, args: []any{"session", 5}},
		{name: "latest compact summary", query: selectLatestPostCompactSummaryQuery, args: []any{"session", "", "", "", "", "", "", 32}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tt.query, tt.args...)
			if err != nil {
				t.Fatalf("EXPLAIN QUERY PLAN error = %v", err)
			}
			defer func() { _ = rows.Close() }()
			var plan strings.Builder
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatalf("Scan() error = %v", err)
				}
				plan.WriteString(detail + "\n")
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("rows error = %v", err)
			}
			if !strings.Contains(plan.String(), "idx_event_metadata_session_created_at_norm_id_desc (session_id=?") {
				t.Errorf("plan does not use the session index:\n%s", plan.String())
			}
			if strings.Contains(plan.String(), "idx_event_metadata_kind") || strings.Contains(plan.String(), "SCAN e") || strings.Contains(plan.String(), "SCAN m") {
				t.Errorf("plan reads rows of other sessions:\n%s", plan.String())
			}
		})
	}
}

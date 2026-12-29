package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type cutoffClock struct{ at time.Time }

func (c cutoffClock) Now() time.Time { return c.at }

type cutoffFixture struct {
	path        string
	events      *EventDatasource
	sessions    *SessionDatasource
	refinements *SessionRefinementDatasource
}

func newCutoffFixture(t *testing.T) cutoffFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cutoff.db")
	database := NewDatabase(path, preparedMigrations(t))
	if err := NewStoreManagementDatasource(database).Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return cutoffFixture{
		path:        path,
		events:      NewEventDatasource(database),
		sessions:    NewSessionDatasource(database),
		refinements: NewSessionRefinementDatasource(database),
	}
}

func (fx cutoffFixture) event(t *testing.T, id, session, workspace, body string, kind types.EventKind, at time.Time) *model.Event {
	t.Helper()
	event, err := model.NewEventWithClock(
		types.EventID(id), kind, types.Client("cli"), types.Agent("codex"),
		types.SessionID(session), types.Workspace(workspace), body, cutoffClock{at},
	)
	if err != nil {
		t.Fatalf("NewEventWithClock(%s): %v", id, err)
	}
	return event
}

func (fx cutoffFixture) seedSession(t *testing.T, id, workspace string, started time.Time) {
	t.Helper()
	session := model.NewSession(types.SessionID(id), started, types.Client("cli"), types.Agent("codex"), types.Workspace(workspace))
	boundary := fx.event(t, id+"-start", id, workspace, "session started", types.EventKindSessionStarted, started)
	if err := fx.sessions.SaveBoundary(context.Background(), session, boundary); err != nil {
		t.Fatalf("SaveBoundary(%s): %v", id, err)
	}
}

func (fx cutoffFixture) seedNote(t *testing.T, id, session, workspace, body string, at time.Time) {
	t.Helper()
	if err := fx.events.Save(context.Background(), fx.event(t, id, session, workspace, body, types.EventKindNote, at)); err != nil {
		t.Fatalf("Save(%s): %v", id, err)
	}
}

func (fx cutoffFixture) seedAudit(t *testing.T, id, session, workspace, output string, failed bool, at time.Time) {
	t.Helper()
	event := fx.event(t, id, session, workspace, "", types.EventKindCommandExecuted, at)
	audit := model.CommandAuditOf(types.EventID(id), "run", "", output, false, false, types.None[int](), failed)
	if err := fx.events.SaveWithAudit(context.Background(), event, audit); err != nil {
		t.Fatalf("SaveWithAudit(%s): %v", id, err)
	}
}

func (fx cutoffFixture) seedRefinement(t *testing.T, session, summary string, at time.Time) {
	t.Helper()
	start := types.EventID(session + "-start")
	row, err := model.NewSessionRefinement(types.SessionID(session), 1, start, start, summary, "", "agent", at, false)
	if err != nil {
		t.Fatalf("NewSessionRefinement(%s): %v", session, err)
	}
	if written, err := fx.refinements.SaveIfAdvances(context.Background(), row, 0); err != nil || !written {
		t.Fatalf("SaveIfAdvances(%s) = %v, %v", session, written, err)
	}
}

func (fx cutoffFixture) open(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", directSQLiteRWDSN(fx.path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// fullScanHits returns every hit in result order. Pass a limit of math.MaxInt:
// the page never fills, so the scan reads the whole range.
func fullScanHits(t *testing.T, db *sql.DB, criteria *apptypes.EventSearchCriteriaBuilder) []twoTierHit {
	t.Helper()
	all := criteria.Build()
	phrase := apptypes.SearchPhraseOf(all.Query())
	applied := twoTierDisposition(all) == apptypes.RefinementDispositionApplied
	var refinement []twoTierHit
	if applied {
		var err error
		if refinement, err = queryTwoTierRefinementHits(context.Background(), db, all, phrase); err != nil {
			t.Fatal(err)
		}
	}
	events, sessions, err := scanTwoTierFallback(context.Background(), db, all, phrase, refinement, applied)
	if err != nil {
		t.Fatal(err)
	}
	return mergeTwoTierHits(refinement, events, sessions, 0, math.MaxInt)
}

func hitNames(hits []twoTierHit) (events, sessions []string) {
	events, sessions = []string{}, []string{}
	for _, hit := range hits {
		if hit.kind == twoTierResultKindEvent {
			events = append(events, hit.eventID)
		} else {
			sessions = append(sessions, fmt.Sprintf("%s/%s", hit.sessionID, hit.tier))
		}
	}
	return events, sessions
}

func pageNames(page apptypes.TwoTierSearchPage) (events, sessions []string) {
	events, sessions = []string{}, []string{}
	for _, hit := range page.Events() {
		events = append(events, hit.Event().EventID().String())
	}
	for _, hit := range page.Sessions() {
		sessions = append(sessions, fmt.Sprintf("%s/%s", hit.SessionID(), hit.Tier()))
	}
	return events, sessions
}

func TestSearchTwoTier_PagesMatchFullScan(t *testing.T) {
	t.Parallel()
	fx := newCutoffFixture(t)
	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	random := rand.New(rand.NewPCG(2579, 1))
	bodies := []string{"cutoff-term here", "cutoffs only", "検索の引き継ぎ", "unrelated"}
	for s := range 24 {
		session, workspace := fmt.Sprintf("s%02d", s), fmt.Sprintf("ws%d", s%3)
		// Few distinct start times and steps, so that many hits share a time.
		started := base.Add(time.Duration(random.IntN(20)) * time.Minute)
		fx.seedSession(t, session, workspace, started)
		for e := range 12 {
			// A third of the events are older than the start of their session.
			at := started.Add(time.Duration(random.IntN(30)-10) * time.Minute)
			if random.IntN(4) == 0 {
				at = at.Add(500 * time.Millisecond)
			}
			id, body := fmt.Sprintf("e%02d-%02d", (s*7)%24, e), bodies[random.IntN(len(bodies))]
			if e%3 == 0 {
				fx.seedAudit(t, id, session, workspace, body, random.IntN(2) == 0, at)
			} else {
				fx.seedNote(t, id, session, workspace, body, at)
			}
		}
		if s%5 == 0 {
			fx.seedRefinement(t, session, bodies[random.IntN(3)], started.Add(5*time.Minute))
		}
	}
	db := fx.open(t)

	for _, tc := range []struct {
		name string
		with func(*apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder
	}{
		{"no filter", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder { return b }},
		{"workspace", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder {
			return b.Workspace(types.Workspace("ws1"))
		}},
		{"session", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder {
			return b.SessionID(types.SessionID("s07"))
		}},
		{"from and to", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder {
			return b.From(base.Add(2 * time.Minute)).To(base.Add(15 * time.Minute))
		}},
		{"kind", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder {
			return b.Kind(types.EventKindNote)
		}},
		{"failures", func(b *apptypes.EventSearchCriteriaBuilder) *apptypes.EventSearchCriteriaBuilder {
			return b.FailuresOnly(true)
		}},
	} {
		for _, query := range []string{"cutoff-term", "引き継ぎ", "no-such-term"} {
			t.Run(tc.name+" "+query, func(t *testing.T) {
				criteria := func(limit int) *apptypes.EventSearchCriteriaBuilder {
					return tc.with(apptypes.NewEventSearchCriteriaBuilder(limit).Query(query))
				}
				full := fullScanHits(t, db, criteria(math.MaxInt))
				if query != "no-such-term" && len(full) == 0 {
					t.Fatal("fixture has no hits for this case")
				}
				canonical, err := queryCanonicalSearchEventIDs(context.Background(), db, criteria(math.MaxInt).Build())
				if err != nil {
					t.Fatal(err)
				}
				for _, limit := range []int{1, 4, 20} {
					for offset := 0; offset <= len(full)+limit; offset += limit {
						want := full[min(offset, len(full)):min(offset+limit, len(full))]
						wantEvents, wantSessions := hitNames(want)
						page, err := fx.events.SearchTwoTier(context.Background(), criteria(limit).Offset(offset).Build())
						if err != nil {
							t.Fatal(err)
						}
						gotEvents, gotSessions := pageNames(page)
						if diff := cmp.Diff(wantEvents, gotEvents); diff != "" {
							t.Fatalf("limit %d offset %d events (-full +page):\n%s", limit, offset, diff)
						}
						if diff := cmp.Diff(wantSessions, gotSessions); diff != "" {
							t.Fatalf("limit %d offset %d sessions (-full +page):\n%s", limit, offset, diff)
						}
						ids, err := queryCanonicalSearchEventIDs(context.Background(), db, criteria(limit).Offset(offset).Build())
						if err != nil {
							t.Fatal(err)
						}
						wantIDs := canonical[min(offset, len(canonical)):min(offset+limit, len(canonical))]
						if diff := cmp.Diff(wantIDs, ids); diff != "" {
							t.Fatalf("limit %d offset %d canonical ids (-full +page):\n%s", limit, offset, diff)
						}
					}
				}
			})
		}
	}
}

func TestSearchTwoTier_FindsSessionWhoseOnlyMatchIsOlderThanItsStart(t *testing.T) {
	t.Parallel()
	fx := newCutoffFixture(t)
	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	fx.seedSession(t, "busy", "ws", base)
	for i := range 10 {
		fx.seedNote(t, fmt.Sprintf("busy-%d", i), "busy", "ws", "late-term", base.Add(time.Duration(i+1)*time.Hour))
	}
	fx.seedSession(t, "late", "ws", base.Add(24*time.Hour))
	fx.seedNote(t, "late-old", "late", "ws", "late-term", base.Add(-time.Hour))

	check := func(t *testing.T) {
		t.Helper()
		page, err := fx.events.SearchTwoTier(context.Background(), apptypes.NewEventSearchCriteriaBuilder(3).Query("late-term").Build())
		if err != nil {
			t.Fatal(err)
		}
		events, sessions := pageNames(page)
		if diff := cmp.Diff([]string{"busy-9", "busy-8"}, events); diff != "" {
			t.Fatalf("events (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]string{"late/fallback"}, sessions); diff != "" {
			t.Fatalf("sessions (-want +got):\n%s", diff)
		}
	}
	check(t)
	// A store that has not finished filling started_at_norm.
	if _, err := fx.open(t).Exec(`UPDATE sessions SET started_at_norm = '' WHERE session_id = 'late'`); err != nil {
		t.Fatal(err)
	}
	check(t)
}

func TestScanTwoTierFallback_StopsWhenPageIsFull(t *testing.T) {
	t.Parallel()
	fx := newCutoffFixture(t)
	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	fx.seedSession(t, "s", "ws", base)
	for i := range 50 {
		fx.seedNote(t, fmt.Sprintf("e%02d", i), "s", "ws", "stop-term", base.Add(time.Duration(i+1)*time.Minute))
	}
	db := fx.open(t)
	criteria := apptypes.NewEventSearchCriteriaBuilder(3).Offset(2).Query("stop-term").Build()
	events, _, err := scanTwoTierFallback(context.Background(), db, criteria, apptypes.SearchPhraseOf("stop-term"), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 {
		t.Fatalf("scan collected %d events, want offset + limit = 5", len(events))
	}
}

func TestTwoTierLateSessionQueries_UseSessionIndexes(t *testing.T) {
	t.Parallel()
	db := newCutoffFixture(t).open(t)
	criteria := apptypes.NewEventSearchCriteriaBuilder(5).Query("x").Workspace(types.Workspace("ws")).Build()
	scanSQL, scanArgs := buildTwoTierLateSessionScanQuery(criteria, "s", "2026")
	for _, tc := range []struct {
		name, sql string
		args      []any
		want      []string
	}{
		{"candidates", twoTierLateSessionsQuery, []any{"2026"}, []string{
			"idx_sessions_started_at_norm_id_desc (started_at_norm=?)",
			"idx_sessions_started_at_norm_id_desc (started_at_norm>?)",
			"idx_events_session_created_at_norm_id_desc (session_id=? and created_at_norm<?)",
		}},
		{"events", scanSQL, scanArgs, []string{"session_id=? and created_at_norm<?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := db.Query("EXPLAIN QUERY PLAN "+tc.sql, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = rows.Close() }()
			var plan strings.Builder
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatal(err)
				}
				plan.WriteString(strings.ToLower(detail) + "\n")
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(plan.String(), want) {
					t.Fatalf("plan does not contain %q:\n%s", want, plan.String())
				}
			}
		})
	}
}

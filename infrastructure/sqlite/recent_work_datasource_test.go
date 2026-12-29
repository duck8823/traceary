package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/sqlite"
)

type recentWorkStore struct {
	sessions    *sqlite.SessionDatasource
	events      *sqlite.EventDatasource
	refinements *sqlite.SessionRefinementDatasource
}

func newRecentWorkStore(ctx context.Context, t *testing.T) recentWorkStore {
	t.Helper()
	database := sqlite.NewDatabase(filepath.Join(t.TempDir(), "traceary.db"), onDiskSQLiteMigrations(t))
	if err := sqlite.NewStoreManagementDatasource(database).Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	return recentWorkStore{
		sessions:    sqlite.NewSessionDatasource(database),
		events:      sqlite.NewEventDatasource(database),
		refinements: sqlite.NewSessionRefinementDatasource(database),
	}
}

// start records a session that has only its start event.
func (s recentWorkStore) start(ctx context.Context, t *testing.T, id string, workspace types.Workspace, at time.Time, parentID string) {
	t.Helper()
	session := model.NewSession(types.SessionID(id), at, "cli", "codex", workspace)
	if parentID != "" {
		found, err := s.sessions.FindByID(ctx, types.SessionID(parentID))
		if err != nil {
			t.Fatalf("FindByID(%s) error = %v", parentID, err)
		}
		parent, ok := found.Value()
		if !ok {
			t.Fatalf("parent session %s not found", parentID)
		}
		session = model.NewChildSession(parent, types.SessionID(id), at, "codex", workspace, types.EventID(id+"-spawn"), "explore", 1)
	}
	boundary := model.EventOf(types.EventID(id+"-start"), types.EventKindSessionStarted, "cli", "codex", types.SessionID(id), workspace, "session started", at)
	if err := s.sessions.SaveBoundary(ctx, session, boundary); err != nil {
		t.Fatalf("SaveBoundary(%s) error = %v", id, err)
	}
}

func (s recentWorkStore) record(ctx context.Context, t *testing.T, id, eventID string, kind types.EventKind, workspace types.Workspace, body string, at time.Time) {
	t.Helper()
	event := model.EventOf(types.EventID(id+"-"+eventID), kind, "cli", "codex", types.SessionID(id), workspace, body, at)
	if err := s.events.Save(ctx, event); err != nil {
		t.Fatalf("Save(%s) error = %v", eventID, err)
	}
}

// work records a session with one prompt and one answer.
func (s recentWorkStore) work(ctx context.Context, t *testing.T, id string, workspace types.Workspace, startedAt, lastAt time.Time, prompt string) {
	t.Helper()
	s.start(ctx, t, id, workspace, startedAt, "")
	s.record(ctx, t, id, "prompt", types.EventKindPrompt, workspace, prompt, startedAt.Add(time.Second))
	s.record(ctx, t, id, "answer", types.EventKindTranscript, workspace, "done", lastAt)
}

func TestContextUsecase_LatestHandoff_SelectsLatestWork(t *testing.T) {
	t.Parallel()

	const ws = types.Workspace("github.com/duck8823/traceary")
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }

	tests := []struct {
		name           string
		seed           func(ctx context.Context, t *testing.T, store recentWorkStore)
		workspace      types.Workspace
		calling        []types.SessionID
		wantSession    string
		wantCandidates []string
	}{
		{
			name: "a nearly empty subagent started later does not hide its parent",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "parent", ws, at(0), at(10), "Fix the importer")
				store.start(ctx, t, "child", ws, at(20), "parent")
				store.record(ctx, t, "child", "prompt", types.EventKindPrompt, ws, "Look around", at(21))
				store.record(ctx, t, "child", "answer", types.EventKindTranscript, ws, "ok", at(22))
			},
			workspace:   ws,
			wantSession: "parent",
		},
		{
			name: "the latest activity wins over the latest start",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "started-first", ws, at(0), at(60), "Long task")
				store.work(ctx, t, "started-last", ws, at(30), at(40), "Short task")
			},
			workspace:      ws,
			wantSession:    "started-first",
			wantCandidates: []string{"started-last"},
		},
		{
			name: "calling sessions are left out",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "previous", ws, at(0), at(10), "Previous task")
				store.work(ctx, t, "calling-inner", ws, at(20), at(30), "Take over")
				store.work(ctx, t, "calling-outer", ws, at(20), at(40), "Take over")
			},
			workspace:   ws,
			calling:     []types.SessionID{"calling-inner", "calling-outer"},
			wantSession: "previous",
		},
		{
			name: "sessions without a prompt and a result are skipped",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "work", ws, at(0), at(10), "Real task")
				store.start(ctx, t, "only-started", ws, at(20), "")
				store.start(ctx, t, "only-prompt", ws, at(30), "")
				store.record(ctx, t, "only-prompt", "prompt", types.EventKindPrompt, ws, "Hello", at(31))
				store.start(ctx, t, "only-answer", ws, at(40), "")
				store.record(ctx, t, "only-answer", "answer", types.EventKindTranscript, ws, "Hello", at(41))
			},
			workspace:   ws,
			wantSession: "work",
		},
		{
			name: "a session with a stored summary is enough",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "work", ws, at(0), at(10), "Real task")
				seedWakeSession(ctx, t, store.sessions, store.events, store.refinements, "summarized", ws, at(20), "Ship the parser", false, "")
			},
			workspace:      ws,
			wantSession:    "summarized",
			wantCandidates: []string{"work"},
		},
		{
			name: "three other sessions are offered at most",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				for i, id := range []string{"one", "two", "three", "four", "five"} {
					store.work(ctx, t, id, ws, at(i), at(100+i), "Task "+id)
				}
				store.work(ctx, t, "elsewhere", "github.com/example/other", at(0), at(200), "Other task")
			},
			workspace:      ws,
			wantSession:    "five",
			wantCandidates: []string{"four", "three", "two"},
		},
		{
			name: "a subdirectory falls back to the parent session that worked in it",
			seed: func(ctx context.Context, t *testing.T, store recentWorkStore) {
				store.work(ctx, t, "in-subdirectory", "/work/project", at(0), at(10), "Task")
				store.record(ctx, t, "in-subdirectory", "command", types.EventKindCommandExecuted, "/work/project/sub", "", at(9))
				store.work(ctx, t, "elsewhere-in-project", "/work/project", at(20), at(30), "Task")
			},
			workspace:   "/work/project/sub",
			wantSession: "in-subdirectory",
		},
		{
			name:      "nothing is returned when no session matches",
			seed:      func(context.Context, *testing.T, recentWorkStore) {},
			workspace: ws,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			store := newRecentWorkStore(ctx, t)
			tt.seed(ctx, t, store)
			sut := usecase.NewContextUsecase(store.sessions, store.events, nil)

			got, err := sut.LatestHandoff(ctx, apptypes.NewContextPackCriteriaBuilder().Workspace(tt.workspace).Build(), tt.calling)
			if err != nil {
				t.Fatalf("LatestHandoff() error = %v", err)
			}
			gotSession := ""
			if pack, ok := got.Pack.Value(); ok {
				gotSession = pack.SessionID().String()
			}
			if diff := cmp.Diff(tt.wantSession, gotSession); diff != "" {
				t.Errorf("session mismatch (-want +got):\n%s", diff)
			}
			var gotCandidates []string
			for _, candidate := range got.Candidates {
				gotCandidates = append(gotCandidates, candidate.SessionID.String())
			}
			if diff := cmp.Diff(tt.wantCandidates, gotCandidates); diff != "" {
				t.Errorf("candidates mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestContextUsecase_LatestHandoff_DescribesCandidates(t *testing.T) {
	t.Parallel()

	const ws = types.Workspace("github.com/duck8823/traceary")
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store := newRecentWorkStore(ctx, t)
	store.work(ctx, t, "latest", ws, base, base.Add(4*time.Hour), "Latest task")
	seedWakeSession(ctx, t, store.sessions, store.events, store.refinements, "summarized", ws, base.Add(2*time.Hour), "## Motivation\nShip the parser", false, "")
	store.start(ctx, t, "prompted", ws, base, "")
	store.record(ctx, t, "prompted", "notice", types.EventKindPrompt, ws, "<task-notification>finished</task-notification>", base.Add(time.Minute))
	store.record(ctx, t, "prompted", "prompt", types.EventKindPrompt, ws, "Fix the importer\nwith tests", base.Add(2*time.Minute))
	store.record(ctx, t, "prompted", "answer", types.EventKindTranscript, ws, "done", base.Add(time.Hour))

	got, err := usecase.NewContextUsecase(store.sessions, store.events, nil).
		LatestHandoff(ctx, apptypes.NewContextPackCriteriaBuilder().Workspace(ws).Build(), nil)
	if err != nil {
		t.Fatalf("LatestHandoff() error = %v", err)
	}
	want := []apptypes.HandoffCandidate{
		{SessionID: "summarized", Agent: "codex", LastActivityAt: base.Add(2*time.Hour + time.Second), Description: "Ship the parser"},
		{SessionID: "prompted", Agent: "codex", LastActivityAt: base.Add(time.Hour), Description: "Fix the importer"},
	}
	if diff := cmp.Diff(want, got.Candidates); diff != "" {
		t.Errorf("candidates mismatch (-want +got):\n%s", diff)
	}
}

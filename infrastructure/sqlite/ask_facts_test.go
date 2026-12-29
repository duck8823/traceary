package sqlite_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/sqlite"
)

type attendanceStub bool

func (s attendanceStub) IsUnattended(context.Context, types.SessionID) bool { return bool(s) }

type askFactsFixture struct {
	sessionRefinementFixture
	memory usecase.MemoryUsecase
}

func newAskFactsFixture(t *testing.T) askFactsFixture {
	t.Helper()
	fx := newSessionRefinementFixture(t)
	memories := sqlite.NewMemoryDatasource(sqlite.NewDatabase(fx.dbPath, onDiskSQLiteMigrations(t)))
	return askFactsFixture{sessionRefinementFixture: fx, memory: usecase.NewMemoryUsecase(memories, memories, nil, usecase.MemoryUsecaseDependencies{
		Audience: usecase.NewSessionAudience(fx.sessions, attendanceStub(false)),
	})}
}

func (fx askFactsFixture) seed(t *testing.T, id string) types.SessionID {
	t.Helper()
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	return seedRefinementSession(context.Background(), t, fx.sessions, fx.events, id, []eventSeed{
		{id: id + "-1", at: at}, {id: id + "-2", at: at.Add(time.Minute)}, {id: id + "-3", at: at.Add(2 * time.Minute)},
	})
}

func (fx askFactsFixture) refine(t *testing.T, id types.SessionID, event, summary string, unattended bool, facts ...string) model.SessionRefineResult {
	t.Helper()
	uc := usecase.NewSessionRefinementUsecase(fx.sessions, fx.sut, fx.events, types.SystemClock{},
		usecase.SessionRefinementDependencies{
			Audience: usecase.NewSessionAudience(fx.sessions, attendanceStub(unattended)), SettledFacts: fx.sut,
		})
	result, err := uc.Refine(context.Background(), usecase.SessionRefineInput{
		SessionID: id, Summary: summary, ProducedBy: "agent",
		CoversTo: types.EventID(id.String() + "-" + event), AskFacts: facts,
	})
	if err != nil {
		t.Fatalf("Refine() error = %v", err)
	}
	return result
}

func (fx askFactsFixture) count(t *testing.T, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", fx.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertAsk(t *testing.T, result model.SessionRefineResult, want ...string) {
	t.Helper()
	got := result.AskFacts()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("AskFacts() mismatch (-want +got):\n%s", diff)
	}
}

func TestSessionRefine_AsksEachFactOnce(t *testing.T) {
	t.Parallel()
	fx := newAskFactsFixture(t)
	first, second := fx.seed(t, "ask-a"), fx.seed(t, "ask-b")

	assertAsk(t, fx.refine(t, first, "1", "one", false, "Use tabs"), "Use tabs")
	// The replayed range is not stored, so nothing may be asked.
	assertAsk(t, fx.refine(t, first, "1", "again", false, "Use spaces"))
	// The agent's new text dropped the asked line; Traceary keeps it.
	result := fx.refine(t, first, "2", "two", false, "use  tabs.", "Ship on Friday")
	assertAsk(t, result, "Ship on Friday")
	if diff := cmp.Diff("two\n\nAsked to remember: Use tabs\nAsked to remember: Ship on Friday", result.Refinement().Summary()); diff != "" {
		t.Fatalf("Summary() mismatch (-want +got):\n%s", diff)
	}
	// Another session of the same workspace.
	assertAsk(t, fx.refine(t, second, "1", "one", false, "USE TABS"))
	if got := fx.count(t, "session_refinements"); got != 2 {
		t.Fatalf("session_refinements rows = %d, want one per session", got)
	}
	if got := fx.count(t, "memories"); got != 0 {
		t.Fatalf("memories rows = %d, want 0 before a yes", got)
	}
}

func TestSessionRefine_UnattendedRunNeitherAsksNorRecords(t *testing.T) {
	t.Parallel()
	fx := newAskFactsFixture(t)
	headless, attended := fx.seed(t, "ask-headless"), fx.seed(t, "ask-attended")

	result := fx.refine(t, headless, "1", "one", true, "Use tabs")
	assertAsk(t, result)
	if result.Refinement().Summary() != "one" {
		t.Fatalf("Summary() = %q, want no asked line", result.Refinement().Summary())
	}
	assertAsk(t, fx.refine(t, attended, "1", "one", false, "Use tabs"), "Use tabs")
}

func TestSessionRefine_SubagentSessionDoesNotAsk(t *testing.T) {
	t.Parallel()
	fx := newAskFactsFixture(t)
	parent, child := fx.seed(t, "ask-parent"), fx.seed(t, "ask-child")
	db, err := sql.Open("sqlite", fx.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`UPDATE sessions SET parent_session_id = ? WHERE session_id = ?`, parent.String(), child.String()); err != nil {
		t.Fatal(err)
	}
	assertAsk(t, fx.refine(t, child, "1", "one", false, "Use tabs"))

	for _, sessionID := range []string{child.String(), "never-recorded"} {
		ref, err := types.EvidenceRefFrom(types.EvidenceRefKindSession, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.memory.RememberConfirmed(context.Background(), types.MemoryTypePreference,
			types.WorkspaceScopeOf("ws"), "Use tabs", []types.EvidenceRef{ref}, nil); err == nil {
			t.Fatalf("RememberConfirmed(%s) error = nil, want no confirming user", sessionID)
		}
	}
	if got := fx.count(t, "memories"); got != 0 {
		t.Fatalf("memories rows = %d, want 0", got)
	}
}

func TestMemoryUsecase_RememberConfirmed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newAskFactsFixture(t)
	sessionID := fx.seed(t, "ask-confirm")
	scope := types.WorkspaceScopeOf("ws")
	session, err := types.EvidenceRefFrom(types.EvidenceRefKindSession, sessionID.String())
	if err != nil {
		t.Fatal(err)
	}
	evidence := []types.EvidenceRef{session}

	if _, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypePreference, scope, "Use tabs", nil, nil); err == nil {
		t.Fatal("RememberConfirmed() without session evidence error = nil")
	}
	saved, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypePreference, scope, "Use tabs", evidence, nil)
	if err != nil {
		t.Fatalf("RememberConfirmed() error = %v", err)
	}
	summary := saved.Summary()
	if summary.Status() != types.MemoryStatusAccepted || summary.Confidence() != types.ConfidenceVerified ||
		summary.Source() != types.MemorySourceRememberIntent {
		t.Fatalf("saved = %s/%s/%s", summary.Status(), summary.Confidence(), summary.Source())
	}
	again, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypePreference, scope, "use tabs.", evidence, nil)
	if err != nil {
		t.Fatalf("second RememberConfirmed() error = %v", err)
	}
	if again.Summary().MemoryID() != summary.MemoryID() {
		t.Fatal("the accepted memory was not reused")
	}

	// A waiting candidate, here without evidence, becomes the accepted memory.
	candidate, err := fx.memory.Propose(ctx, types.MemoryTypeDecision, scope, "Ship on Friday", types.MemorySourceManual, nil, nil)
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	accepted, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypeDecision, scope, "Ship on Friday", evidence, nil)
	if err != nil {
		t.Fatalf("RememberConfirmed(candidate) error = %v", err)
	}
	if accepted.Summary().MemoryID() != candidate.Summary().MemoryID() || accepted.Summary().Status() != types.MemoryStatusAccepted {
		t.Fatalf("candidate was not accepted in place: %s", accepted.Summary().Status())
	}
	if got := fx.count(t, "memories"); got != 2 {
		t.Fatalf("memories rows = %d, want 2", got)
	}

	rejected, err := fx.memory.Propose(ctx, types.MemoryTypeLesson, scope, "Skip reviews", types.MemorySourceManual, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.memory.Reject(ctx, rejected.Summary().MemoryID()); err != nil {
		t.Fatal(err)
	}
	// Accepted and rejected facts are settled; a different one is not.
	assertAsk(t, fx.refine(t, sessionID, "1", "one", false, "Use tabs", "skip reviews", "New fact"), "New fact")
}

func TestSessionRefine_SettledFactsFollowTheirScope(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newAskFactsFixture(t)
	here, there := fx.seed(t, "ask-here"), fx.seed(t, "ask-there")
	db, err := sql.Open("sqlite", fx.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`UPDATE sessions SET workspace = 'other' WHERE session_id = ?`, there.String()); err != nil {
		t.Fatal(err)
	}
	ref, err := types.EvidenceRefFrom(types.EvidenceRefKindSession, here.String())
	if err != nil {
		t.Fatal(err)
	}
	agent := types.AgentScopeOf("codex")
	for fact, scope := range map[string]types.MemoryScope{"Workspace fact": types.WorkspaceScopeOf("ws"), "Agent fact": agent} {
		if _, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypeDecision, scope, fact, []types.EvidenceRef{ref}, nil); err != nil {
			t.Fatalf("RememberConfirmed(%s) error = %v", fact, err)
		}
	}
	assertAsk(t, fx.refine(t, here, "1", "one", false, "Asked here"), "Asked here")
	assertAsk(t, fx.refine(t, there, "1", "one", false, "Asked here", "Workspace fact", "Agent fact"), "Asked here", "Workspace fact")
}

func TestMemoryUsecase_RememberConfirmed_UnattendedMainSession(t *testing.T) {
	t.Parallel()
	fx := newAskFactsFixture(t)
	sessionID := fx.seed(t, "ask-unattended")
	memories := sqlite.NewMemoryDatasource(sqlite.NewDatabase(fx.dbPath, onDiskSQLiteMigrations(t)))
	unattended := usecase.NewMemoryUsecase(memories, memories, nil, usecase.MemoryUsecaseDependencies{
		Audience: usecase.NewSessionAudience(fx.sessions, attendanceStub(true)),
	})
	ref, err := types.EvidenceRefFrom(types.EvidenceRefKindSession, sessionID.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unattended.RememberConfirmed(context.Background(), types.MemoryTypeDecision,
		types.WorkspaceScopeOf("ws"), "Use tabs", []types.EvidenceRef{ref}, nil); err == nil {
		t.Fatal("RememberConfirmed() error = nil, want no confirming user")
	}
	if got := fx.count(t, "memories"); got != 0 {
		t.Fatalf("memories rows = %d, want 0", got)
	}
}

func TestMemoryUsecase_RememberConfirmed_HiddenAndRejectedBecomeNewRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newAskFactsFixture(t)
	sessionID := fx.seed(t, "ask-new-rows")
	scope := types.WorkspaceScopeOf("ws")
	ref, err := types.EvidenceRefFrom(types.EvidenceRefKindSession, sessionID.String())
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := fx.memory.Propose(ctx, types.MemoryTypeDecision, scope, "Hidden fact", types.MemorySourceExtractedHidden, []types.EvidenceRef{ref}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := fx.memory.Propose(ctx, types.MemoryTypeDecision, scope, "Rejected fact", types.MemorySourceManual, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.memory.Reject(ctx, rejected.Summary().MemoryID()); err != nil {
		t.Fatal(err)
	}
	for _, old := range []struct {
		fact string
		id   types.MemoryID
	}{{"Hidden fact", hidden.Summary().MemoryID()}, {"Rejected fact", rejected.Summary().MemoryID()}} {
		saved, err := fx.memory.RememberConfirmed(ctx, types.MemoryTypeDecision, scope, old.fact, []types.EvidenceRef{ref}, nil)
		if err != nil {
			t.Fatalf("RememberConfirmed(%s) error = %v", old.fact, err)
		}
		if saved.Summary().MemoryID() == old.id || saved.Summary().Status() != types.MemoryStatusAccepted {
			t.Fatalf("%s: want a new accepted memory, got %s", old.fact, saved.Summary().Status())
		}
	}
}

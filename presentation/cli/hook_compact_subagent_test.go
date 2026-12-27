package cli_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application/usecase"
	sqliteinfra "github.com/duck8823/traceary/infrastructure/sqlite"
	"github.com/duck8823/traceary/presentation/cli"
)

const (
	compactRoot   = "019f8c18-6729-7bd1-bcfa-2e330f334de0"
	compactChildA = compactRoot + ":sub:toolu_a"
	compactChildB = compactRoot + ":sub:toolu_b"
)

type compactHookHarness struct {
	t        *testing.T
	db       *sqliteinfra.Database
	dbPath   string
	stateDir string
}

func newCompactHookHarness(t *testing.T) *compactHookHarness {
	t.Helper()
	stateDir := t.TempDir()
	t.Setenv("TRACEARY_HOOK_STATE_DIR", stateDir)
	t.Setenv("TRACEARY_HOOK_STATE_KEY", "compact-key")
	t.Setenv("TRACEARY_WORKSPACE", "example/workspace")
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	db := sqliteinfra.NewDatabase(dbPath, os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
	return &compactHookHarness{t: t, db: db, dbPath: dbPath, stateDir: stateDir}
}

func (h *compactHookHarness) run(payload string, args ...string) string {
	h.t.Helper()
	events := sqliteinfra.NewEventDatasource(h.db)
	sessions := sqliteinfra.NewSessionDatasource(h.db)
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(usecase.NewStoreManagementUsecase(sqliteinfra.NewStoreManagementDatasource(h.db))),
		cli.WithSession(usecase.NewSessionUsecase(events, sessions, sessions, events)),
		cli.WithEvent(usecase.NewEventUsecase(events, events)),
		cli.WithContext(usecase.NewContextUsecase(sessions, events, sqliteinfra.NewMemoryDatasource(h.db))),
		cli.WithDatabasePathSetter(h.db.SetPath),
	).Command()
	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetIn(strings.NewReader(payload))
	rootCmd.SetArgs(append(append([]string{"hook"}, args...), "--db-path", h.dbPath))
	if err := rootCmd.Execute(); err != nil {
		h.t.Fatalf("hook %v error = %v", args, err)
	}
	return stdout.String()
}

func (h *compactHookHarness) startRootWith(toolUseIDs ...string) {
	h.t.Helper()
	h.run(`{"session_id":"`+compactRoot+`","source":"startup"}`, "session", "claude", "start")
	for _, id := range toolUseIDs {
		// The packaged Claude hook registers children from PreToolUse, which
		// knows tool_use_id but not the agent_id the compact later reports.
		h.run(`{"session_id":"`+compactRoot+`","tool_use_id":"`+id+`","tool_name":"Agent","tool_input":{"subagent_type":"reviewer"}}`,
			"subagent-start", "claude")
	}
}

func (h *compactHookHarness) leasePath(sessionID string) string {
	digest := sha256.Sum256([]byte(sessionID))
	return filepath.Join(h.stateDir, "session-activity", hex.EncodeToString(digest[:])+".lease")
}

func compactPayload(agentID string) string {
	if agentID == "" {
		return `{"session_id":"` + compactRoot + `","source":"compact"}`
	}
	return `{"session_id":"` + compactRoot + `","source":"compact","agent_id":"` + agentID + `","agent_type":"reviewer"}`
}

func TestRootCLI_HookCompactResume_DescribesTheCompactedSession(t *testing.T) {
	tests := []struct {
		name        string
		children    []string
		agentID     string
		wantSession string
	}{
		{name: "root compact ignores a surviving subagent", children: []string{"toolu_a"}, wantSession: compactRoot},
		{name: "sole active subagent receives its own summary", children: []string{"toolu_a"}, agentID: "a1b2c3", wantSession: compactChildA},
		{name: "ambiguous subagent receives no other agent's summary", children: []string{"toolu_a", "toolu_b"}, agentID: "a1b2c3"},
		{name: "subagent without active state does not receive the root summary", agentID: "a1b2c3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			h.startRootWith(tt.children...)
			h.run(compactPayload(tt.agentID), "session", "claude", "start")

			got := h.run(compactPayload(tt.agentID), "compact", "claude", "session-start-compact")
			got, _, _ = strings.Cut(strings.TrimPrefix(got, "[Traceary] Session "), " resumed after compact")
			if diff := cmp.Diff(tt.wantSession, got); diff != "" {
				t.Fatalf("resumed session mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRootCLI_HookSessionStart_SubagentCompactRenewsOnlyItsLease(t *testing.T) {
	tests := []struct {
		name     string
		children []string
		want     map[string]bool
	}{
		{name: "child registered by tool use id", children: []string{"toolu_a"}, want: map[string]bool{compactChildA: true}},
		{name: "ambiguous children are not guessed", children: []string{"toolu_a", "toolu_b"}, want: map[string]bool{compactChildA: false, compactChildB: false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			h.startRootWith(tt.children...)
			for child := range tt.want {
				if err := os.Remove(h.leasePath(child)); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			h.run(compactPayload("a1b2c3"), "session", "claude", "start")

			got := map[string]bool{}
			for child := range tt.want {
				_, err := os.Stat(h.leasePath(child))
				got[child] = err == nil
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("renewed leases mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// A compact spooled by one session can be replayed by another session's
// process, whose identity later events without session_id depend on.
func TestRootCLI_HookSessionStart_CompactKeepsAnotherSessionsProcessState(t *testing.T) {
	const other = "11111111-6729-7bd1-bcfa-2e330f334de0"
	h := newCompactHookHarness(t)
	h.startRootWith()
	h.run(`{"session_id":"`+other+`","source":"startup"}`, "session", "claude", "start")
	h.run(compactPayload(""), "session", "claude", "start")

	h.run(`{"prompt":"hello"}`, "prompt", "claude")
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var recorded string
	if err := db.QueryRow(`SELECT session_id FROM events WHERE kind = 'prompt'`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(other, recorded); diff != "" {
		t.Fatalf("prompt session mismatch (-want +got):\n%s", diff)
	}
}

// A process whose own startup was missed has no session yet; a replayed compact
// of another session must not become its identity.
func TestRootCLI_HookSessionStart_CompactDoesNotClaimAnEmptyProcess(t *testing.T) {
	h := newCompactHookHarness(t)
	h.startRootWith()
	otherProcess := t.TempDir()
	t.Setenv("TRACEARY_HOOK_STATE_DIR", otherProcess)
	h.run(compactPayload(""), "session", "claude", "start")

	entries, err := filepath.Glob(filepath.Join(otherProcess, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		body, err := os.ReadFile(entry)
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(body)) == compactRoot {
			t.Fatalf("replayed compact claimed the process state in %s", filepath.Base(entry))
		}
	}
}

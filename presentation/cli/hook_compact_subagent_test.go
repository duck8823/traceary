package cli_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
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
	spooled  string
	options  []cli.RootCLIOption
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
	return h.execute(payload, append(args, "--db-path", h.dbPath)...)
}

func (h *compactHookHarness) execute(payload string, args ...string) string {
	h.t.Helper()
	events := sqliteinfra.NewEventDatasource(h.db)
	sessions := sqliteinfra.NewSessionDatasource(h.db)
	rootCmd := newTestRootCLI(append([]cli.RootCLIOption{
		cli.WithStoreManagement(usecase.NewStoreManagementUsecase(sqliteinfra.NewStoreManagementDatasource(h.db))),
		cli.WithSession(usecase.NewSessionUsecase(events, sessions, sessions, events)),
		cli.WithEvent(usecase.NewEventUsecase(events, events)),
		cli.WithContext(usecase.NewContextUsecase(sessions, events, sqliteinfra.NewMemoryDatasource(h.db))),
		cli.WithDatabasePathSetter(h.db.SetPath),
	}, h.options...)...).Command()
	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetIn(strings.NewReader(payload))
	rootCmd.SetArgs(append([]string{"hook"}, args...))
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

func (h *compactHookHarness) subagentCompactPayload(agentID string) string {
	return strings.Replace(compactPayload(agentID), `"source"`, `"transcript_path":"`+h.transcriptPath()+`","source"`, 1)
}

func TestRootCLI_HookCompactResume_DescribesTheCompactedSession(t *testing.T) {
	tests := []struct {
		name        string
		children    []string
		agentID     string
		linkedTo    string
		wantSession string
	}{
		{name: "root compact ignores a surviving subagent", children: []string{"toolu_a"}, wantSession: compactRoot},
		{name: "subagent receives its own summary while another runs", children: []string{"toolu_a", "toolu_b"}, agentID: "a1b2c3", linkedTo: "toolu_a", wantSession: compactChildA},
		{name: "unidentified subagent receives no other agent's summary", children: []string{"toolu_a"}, agentID: "a1b2c3"},
		{name: "subagent without active state does not receive the root summary", agentID: "a1b2c3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			h.startRootWith(tt.children...)
			h.linkSubagent(tt.agentID, tt.linkedTo)
			h.run(h.subagentCompactPayload(tt.agentID), "session", "claude", "start")

			got := h.run(h.subagentCompactPayload(tt.agentID), "compact", "claude", "session-start-compact")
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
		linkedTo string
		want     map[string]bool
	}{
		{name: "child registered by tool use id", children: []string{"toolu_a", "toolu_b"}, linkedTo: "toolu_a", want: map[string]bool{compactChildA: true, compactChildB: false}},
		{name: "unidentified children are not guessed", children: []string{"toolu_a", "toolu_b"}, want: map[string]bool{compactChildA: false, compactChildB: false}},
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
			h.linkSubagent("a1b2c3", tt.linkedTo)
			h.run(h.subagentCompactPayload("a1b2c3"), "session", "claude", "start")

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

func (h *compactHookHarness) spoolRootStart(source string) {
	h.t.Helper()
	spool := filepath.Join(h.stateDir, "spool")
	if err := os.MkdirAll(spool, 0o700); err != nil {
		h.t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{
		"schema_version": 1, "command": "session", "client": "claude", "action": "start", "db_path": h.dbPath,
		"payload": `{"session_id":"` + compactRoot + `","source":"` + source + `"}`, "created_at": "2026-07-23T01:00:01Z",
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.spooled = filepath.Join(spool, "20260723T010001.000000000Z-1.json")
	if err := os.WriteFile(h.spooled, record, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// Events without session_id are attributed to the per-process session, so the
// recorded session shows which session owns the process after a compact.
func TestRootCLI_HookSessionStart_CompactAndProcessState(t *testing.T) {
	const other = "11111111-6729-7bd1-bcfa-2e330f334de0"
	tests := []struct {
		name string
		act  func(h *compactHookHarness)
		want []string
	}{
		{name: "live compact restores a missing process session", want: []string{compactRoot}, act: func(h *compactHookHarness) {
			h.run(compactPayload(""), "session", "claude", "start")
		}},
		{name: "replay keeps the session of the replaying process", want: []string{other}, act: func(h *compactHookHarness) {
			h.run(`{"session_id":"`+other+`","source":"startup"}`, "session", "claude", "start")
			h.spoolRootStart("compact")
			h.run(`{"session_id":"`+other+`","prompt":"drain"}`, "prompt", "claude")
		}},
		{name: "resume replay keeps the session of the replaying process", want: []string{other}, act: func(h *compactHookHarness) {
			h.run(`{"session_id":"`+other+`","source":"startup"}`, "session", "claude", "start")
			h.spoolRootStart("resume")
			h.run(`{"session_id":"`+other+`","prompt":"drain"}`, "prompt", "claude")
		}},
		{name: "replay does not claim a process without a session", act: func(h *compactHookHarness) {
			h.spoolRootStart("compact")
			h.run(`{"session_id":"`+other+`","prompt":"drain"}`, "prompt", "claude")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			h.startRootWith()
			// The state key stands for the process: switch to one without a session.
			t.Setenv("TRACEARY_HOOK_STATE_KEY", "another-process")
			tt.act(h)
			if h.spooled != "" {
				if _, err := os.Stat(h.spooled); !os.IsNotExist(err) {
					t.Fatalf("spooled compact was not replayed: %v", err)
				}
			}

			h.run(`{"prompt":"without session"}`, "prompt", "claude")
			if diff := cmp.Diff(tt.want, h.promptSessions("without session")); diff != "" {
				t.Fatalf("prompt sessions mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRootCLI_HookSessionStart_ResumeReplayKeepsRunningSubagents(t *testing.T) {
	h := newCompactHookHarness(t)
	h.startRootWith("toolu_a")
	h.spoolRootStart("resume")
	h.run(`{"session_id":"`+compactRoot+`","prompt":"drain"}`, "prompt", "claude")
	if _, err := os.Stat(h.spooled); !os.IsNotExist(err) {
		t.Fatalf("spooled resume was not replayed: %v", err)
	}
	active, err := os.ReadFile(filepath.Join(h.stateDir, "active-subagents", cli.HookSessionBoundStateFileName("claude", types.SessionID(compactRoot))))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(active), compactChildA) {
		t.Fatalf("active subagents = %s, want %s", active, compactChildA)
	}
}

func (h *compactHookHarness) promptSessions(prompt string) []string {
	h.t.Helper()
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT session_id FROM events WHERE kind = 'prompt' AND body LIKE '%' || ? || '%'`, prompt)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var sessions []string
	for rows.Next() {
		var session string
		if err := rows.Scan(&session); err != nil {
			h.t.Fatal(err)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return sessions
}

func TestRootCLI_HookSessionStart_CodexSubagentCompactRenewsItsLease(t *testing.T) {
	h := newCompactHookHarness(t)
	h.run(`{"session_id":"`+compactRoot+`","source":"startup"}`, "session", "codex", "start")
	h.run(`{"session_id":"`+compactRoot+`","agent_id":"a1","agent_type":"reviewer"}`, "subagent-start", "codex")
	child := h.leasePath(compactRoot + ":sub:agent-a1")
	if err := os.Remove(child); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	h.run(compactPayload("a1"), "session", "codex", "start")
	if _, err := os.Stat(child); err != nil {
		t.Fatalf("codex child lease was not renewed: %v", err)
	}
}

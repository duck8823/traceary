package cli_test

import (
	"bytes"
	"database/sql"
	"io/fs"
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

type hookSessionIdentity struct {
	SessionID string
	Agent     string
	Workspace string
	Parent    string
}

type hookCall struct {
	args    []string
	payload string
}

func TestRootCLI_HookSessionStart_KeepsTheRecordedIdentity(t *testing.T) {
	const root = "019f8c18-6729-7bd1-bcfa-2e330f334de0"
	const child = root + ":sub:agent-a1b2c3"
	sessionStart := []string{"hook", "session", "claude", "start"}
	// Shape of the live Claude Code payload, with the transcript path and
	// identifiers redacted: session_id is the root, agent_id the subagent.
	subagentCompact := func(cwd string) string {
		return `{"session_id":"` + root + `","transcript_path":"/redacted/transcript.jsonl","cwd":"` + cwd +
			`","agent_id":"a1b2c3","agent_type":"general-purpose","hook_event_name":"SessionStart","source":"compact","model":"claude-opus-4-1"}`
	}
	start := func(cwd, source string) string {
		return `{"session_id":"` + root + `","cwd":"` + cwd + `","hook_event_name":"SessionStart","source":"` + source + `"}`
	}
	subagentStart := func(cwd string) hookCall {
		return hookCall{
			args:    []string{"hook", "subagent-start", "claude"},
			payload: `{"session_id":"` + root + `","cwd":"` + cwd + `","agent_id":"a1b2c3","agent_type":"general-purpose","hook_event_name":"SubagentStart"}`,
		}
	}

	tests := []struct {
		name       string
		calls      func(home, other string) []hookCall
		want       func(home string) []hookSessionIdentity
		wantActive bool
		wantSpool  bool
	}{
		{
			name: "subagent compact without active subagent state",
			calls: func(home, _ string) []hookCall {
				return []hookCall{{sessionStart, start(home, "startup")}, {sessionStart, subagentCompact(home)}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{{SessionID: root, Agent: "claude", Workspace: home}}
			},
		},
		{
			name: "subagent compact with active subagent state",
			calls: func(home, other string) []hookCall {
				return []hookCall{{sessionStart, start(home, "startup")}, subagentStart(home), {sessionStart, subagentCompact(other)}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{
					{SessionID: root, Agent: "claude", Workspace: home},
					{SessionID: child, Agent: "claude/general-purpose", Workspace: home, Parent: root},
				}
			},
			wantActive: true,
		},
		{
			name: "root compact after the working directory changed",
			calls: func(home, other string) []hookCall {
				return []hookCall{{sessionStart, start(home, "startup")}, subagentStart(home), {sessionStart, start(other, "compact")}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{
					{SessionID: root, Agent: "claude", Workspace: home},
					{SessionID: child, Agent: "claude/general-purpose", Workspace: home, Parent: root},
				}
			},
			wantActive: true,
		},
		{
			name: "root compact of an unrecorded session registers it",
			calls: func(home, _ string) []hookCall {
				return []hookCall{{sessionStart, start(home, "compact")}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{{SessionID: root, Agent: "claude", Workspace: home}}
			},
		},
		{
			name: "resume after the working directory changed",
			calls: func(home, other string) []hookCall {
				return []hookCall{{sessionStart, start(home, "startup")}, subagentStart(home), {sessionStart, start(other, "resume")}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{
					{SessionID: root, Agent: "claude", Workspace: home},
					{SessionID: child, Agent: "claude/general-purpose", Workspace: home, Parent: root},
				}
			},
		},
		{
			name: "resume of an unrecorded session registers it",
			calls: func(home, _ string) []hookCall {
				return []hookCall{{sessionStart, start(home, "resume")}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{{SessionID: root, Agent: "claude", Workspace: home}}
			},
		},
		{
			name: "startup with a conflicting identity is still rejected",
			calls: func(home, other string) []hookCall {
				return []hookCall{{sessionStart, start(home, "startup")}, {sessionStart, start(other, "startup")}}
			},
			want: func(home string) []hookSessionIdentity {
				return []hookSessionIdentity{{SessionID: root, Agent: "claude", Workspace: home}}
			},
			wantSpool: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stateDir := t.TempDir()
			t.Setenv("TRACEARY_HOOK_STATE_DIR", stateDir)
			t.Setenv("TRACEARY_HOOK_STATE_KEY", "compact-key")
			t.Setenv("TRACEARY_WORKSPACE", "")
			home, other := t.TempDir(), t.TempDir()
			dbPath := filepath.Join(t.TempDir(), "traceary.db")
			db := sqliteinfra.NewDatabase(dbPath, os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
			events := sqliteinfra.NewEventDatasource(db)
			sessions := sqliteinfra.NewSessionDatasource(db)

			for _, call := range tt.calls(home, other) {
				rootCmd := newTestRootCLI(
					cli.WithStoreManagement(usecase.NewStoreManagementUsecase(sqliteinfra.NewStoreManagementDatasource(db))),
					cli.WithSession(usecase.NewSessionUsecase(events, sessions, sessions, events)),
					cli.WithEvent(usecase.NewEventUsecase(events, events)),
					cli.WithDatabasePathSetter(db.SetPath),
				).Command()
				rootCmd.SetOut(&bytes.Buffer{})
				rootCmd.SetErr(&bytes.Buffer{})
				rootCmd.SetIn(strings.NewReader(call.payload))
				rootCmd.SetArgs(append(append([]string{}, call.args...), "--db-path", dbPath))
				if err := rootCmd.Execute(); err != nil {
					t.Fatalf("Execute(%v) error = %v", call.args, err)
				}
			}

			if diff := cmp.Diff(tt.want(home), readHookSessionIdentities(t, dbPath)); diff != "" {
				t.Fatalf("recorded sessions mismatch (-want +got):\n%s", diff)
			}
			workspace, err := os.ReadFile(filepath.Join(stateDir, "claude-compact-key-repo"))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(home, string(workspace)); diff != "" {
				t.Fatalf("process workspace mismatch (-want +got):\n%s", diff)
			}
			activePath := filepath.Join(stateDir, "active-subagents", cli.HookSessionBoundStateFileName("claude", types.SessionID(root)))
			active, err := os.ReadFile(activePath)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got := strings.Contains(string(active), child); got != tt.wantActive {
				t.Fatalf("active subagent recorded = %t, want %t; state = %q", got, tt.wantActive, active)
			}
			if got := hookSpoolRecordPaths(t, stateDir); (len(got) > 0) != tt.wantSpool {
				t.Fatalf("spool records = %v, want any = %t", got, tt.wantSpool)
			}
		})
	}
}

func readHookSessionIdentities(t *testing.T, dbPath string) []hookSessionIdentity {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT session_id, agent, workspace, COALESCE(parent_session_id, '') FROM sessions ORDER BY session_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []hookSessionIdentity
	for rows.Next() {
		var row hookSessionIdentity
		if err := rows.Scan(&row.SessionID, &row.Agent, &row.Workspace, &row.Parent); err != nil {
			t.Fatal(err)
		}
		got = append(got, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func hookSpoolRecordPaths(t *testing.T, stateDir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(stateDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.Contains(path, "spool") && strings.HasSuffix(path, ".json") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

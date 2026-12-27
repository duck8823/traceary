package cli_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
	sqliteinfra "github.com/duck8823/traceary/infrastructure/sqlite"
	"github.com/duck8823/traceary/presentation/cli"
)

const usageRootSessionID = "019f8c18-6729-7bd1-bcfa-2e330f334de0"

// TestRootCLI_HookUsageCommand_RecordsRootUsageWhileSubagentIsActive keeps a
// Stop boundary bound to the payload's own session: the active child ID is
// synthesized by Traceary and never names a host transcript.
func TestRootCLI_HookUsageCommand_RecordsRootUsageWhileSubagentIsActive(t *testing.T) {
	tests := []struct {
		name   string
		client string
		write  func(t *testing.T, home string)
	}{
		{name: "claude transcript", client: "claude", write: func(t *testing.T, home string) {
			t.Helper()
			t.Setenv("CLAUDE_CONFIG_DIR", home)
			project := filepath.Join(home, "projects", "project")
			writeUsageTranscript(t, filepath.Join(project, usageRootSessionID+".jsonl"),
				`{"type":"assistant","sessionId":"`+usageRootSessionID+`","requestId":"request-root","timestamp":"2026-07-23T01:00:00Z","message":{"id":"message-root","model":"claude-opus-4-1","usage":{"input_tokens":100,"output_tokens":6}}}`)
			writeUsageTranscript(t, filepath.Join(project, usageRootSessionID, "subagents", "agent-a1.jsonl"),
				`{"type":"assistant","sessionId":"`+usageRootSessionID+`","requestId":"request-child","timestamp":"2026-07-23T01:00:00Z","message":{"id":"message-child","model":"claude-opus-4-1","usage":{"input_tokens":900,"output_tokens":90}}}`)
		}},
		{name: "codex rollout", client: "codex", write: func(t *testing.T, home string) {
			t.Helper()
			t.Setenv("CODEX_HOME", home)
			writeUsageTranscript(t, filepath.Join(home, "sessions", "2026", "07", "23", "rollout-"+usageRootSessionID+".jsonl"),
				`{"timestamp":"2026-07-23T01:00:00Z","type":"session_meta","payload":{"cli_version":"0.145.0"}}`,
				`{"timestamp":"2026-07-23T01:00:01Z","type":"turn_context","payload":{"turn_id":"turn-1","model":"gpt-5.6-sol"}}`,
				`{"timestamp":"2026-07-23T01:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":0,"output_tokens":6,"reasoning_output_tokens":0,"total_tokens":106}}}}`,
				`{"timestamp":"2026-07-23T01:00:03Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"turn-1"}}`)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run, dbPath := newUsageHookRunner(t, tt.client)
			tt.write(t, t.TempDir())
			run("session", tt.client, "start", `{"session_id":"`+usageRootSessionID+`"}`)
			run("subagent-start", tt.client, "", `{"session_id":"`+usageRootSessionID+`","agent_id":"a1","agent_type":"reviewer"}`)
			if got := readActiveUsageSubagents(t, tt.client); !strings.Contains(got, usageRootSessionID+":sub:agent-a1") {
				t.Fatalf("precondition: subagent is not active; state = %q", got)
			}
			// Two deliveries also prove the root rows stay idempotent.
			for range 2 {
				run("usage", tt.client, "", `{"session_id":"`+usageRootSessionID+`"}`)
			}

			want := []usageRow{{SessionID: usageRootSessionID, Input: 100, Output: 6}}
			if diff := cmp.Diff(want, readUsageRows(t, dbPath)); diff != "" {
				t.Fatalf("usage rows mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRootCLI_HookUsageReplay_UsesTheQueuedSession drains a queued boundary
// from a process that belongs to another session.
func TestRootCLI_HookUsageReplay_UsesTheQueuedSession(t *testing.T) {
	const wrapperSessionID = "11111111-6729-7bd1-bcfa-2e330f334de0"
	tests := []struct {
		name   string
		queued string
		want   string
		env    map[string]string
	}{
		{name: "one-shot wrapper drains an interactive boundary", queued: usageRootSessionID, want: usageRootSessionID, env: map[string]string{
			"TRACEARY_RUNTIME_MODE": "one_shot", "TRACEARY_RUNTIME_SESSION_ID": wrapperSessionID,
		}},
		{name: "record queued for an active child by an earlier version", queued: usageRootSessionID + ":sub:agent-a1", want: usageRootSessionID},
		{name: "record queued for a nested child", queued: usageRootSessionID + ":sub:toolu_a:sub:agent-b", want: usageRootSessionID},
		{name: "wrapper session ID that looks like a child", queued: "batch:sub:agent-retry", want: "batch:sub:agent-retry", env: map[string]string{
			"TRACEARY_RUNTIME_MODE": "one_shot", "TRACEARY_RUNTIME_SESSION_ID": "batch:sub:agent-retry",
		}},
		{name: "session ID that merely contains the separator", queued: "batch:sub:retry", want: "batch:sub:retry"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run, dbPath := newUsageHookRunner(t, "claude")
			home := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", home)
			writeUsageTranscript(t, filepath.Join(home, "projects", "project", tt.want+".jsonl"),
				`{"type":"assistant","sessionId":"`+tt.want+`","requestId":"request-root","timestamp":"2026-07-23T01:00:00Z","message":{"id":"message-root","model":"claude-opus-4-1","usage":{"input_tokens":100,"output_tokens":6}}}`)
			spool := filepath.Join(os.Getenv("TRACEARY_HOOK_STATE_DIR"), "spool")
			if err := os.MkdirAll(spool, 0o700); err != nil {
				t.Fatal(err)
			}
			record, err := json.Marshal(map[string]any{
				"schema_version": 1, "command": "usage", "client": "claude", "db_path": dbPath,
				"payload": `{"session_id":"` + tt.queued + `"}`, "created_at": "2026-07-23T01:00:01Z",
			})
			if err != nil {
				t.Fatal(err)
			}
			recordPath := filepath.Join(spool, "20260723T010001.000000000Z-1.json")
			if err := os.WriteFile(recordPath, record, 0o600); err != nil {
				t.Fatal(err)
			}
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			run("usage", "claude", "", `{"session_id":"22222222-6729-7bd1-bcfa-2e330f334de0"}`)

			want := []usageRow{{SessionID: tt.want, Input: 100, Output: 6}}
			if diff := cmp.Diff(want, readUsageRows(t, dbPath)); diff != "" {
				t.Fatalf("usage rows mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func readActiveUsageSubagents(t *testing.T, client string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("TRACEARY_HOOK_STATE_DIR"), "active-subagents",
		cli.HookSessionBoundStateFileName(client, types.SessionID(usageRootSessionID))))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRootCLI_HookUsageCommand_WarnsWhenTranscriptIsMissing(t *testing.T) {
	const warning = "hook usage source not found"
	tests := []struct {
		name     string
		present  bool
		wantWarn bool
	}{
		{name: "transcript has no usage yet", present: true, wantWarn: false},
		{name: "transcript does not exist", present: false, wantWarn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run, _ := newUsageHookRunner(t, "claude")
			home := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", home)
			if tt.present {
				writeUsageTranscript(t, filepath.Join(home, "projects", "project", usageRootSessionID+".jsonl"),
					`{"type":"user","sessionId":"`+usageRootSessionID+`"}`)
			}
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			run("usage", "claude", "", `{"session_id":"`+usageRootSessionID+`"}`)
			if got := strings.Contains(logs.String(), warning); got != tt.wantWarn {
				t.Fatalf("warned = %t, want %t; logs = %s", got, tt.wantWarn, logs.String())
			}
		})
	}
}

type usageRow struct {
	SessionID string
	Input     int64
	Output    int64
}

func newUsageHookRunner(t *testing.T, client string) (func(hook, client, action, payload string), string) {
	t.Helper()
	t.Setenv("TRACEARY_HOOK_STATE_DIR", t.TempDir())
	t.Setenv("TRACEARY_HOOK_STATE_KEY", client+"-usage-subagent")
	t.Setenv("TRACEARY_WORKSPACE", "example/workspace")
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	db := sqliteinfra.NewDatabase(dbPath, os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
	usageRepo := sqliteinfra.NewUsageObservationDatasource(db)
	events := sqliteinfra.NewEventDatasource(db)
	sessions := sqliteinfra.NewSessionDatasource(db)
	run := func(hook, client, action, payload string) {
		t.Helper()
		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(usecase.NewStoreManagementUsecase(sqliteinfra.NewStoreManagementDatasource(db))),
			cli.WithSession(usecase.NewSessionUsecase(events, sessions, sessions, events)),
			cli.WithEvent(usecase.NewEventUsecase(events, events)),
			cli.WithClaudeUsage(usecase.NewClaudeUsageCaptureUsecase(filesystem.NewClaudeUsageSource(), usageRepo, sqliteinfra.NewUsageSourceCursorDatasource(db))),
			cli.WithCodexUsage(usecase.NewCodexUsageCaptureUsecase(filesystem.NewCodexUsageSource(), usageRepo, sqliteinfra.NewUsageSourceCursorDatasource(db))),
			cli.WithDatabasePathSetter(db.SetPath),
		).Command()
		var stderr bytes.Buffer
		rootCmd.SetOut(&bytes.Buffer{})
		rootCmd.SetErr(&stderr)
		rootCmd.SetIn(strings.NewReader(payload))
		args := []string{"hook", hook, client}
		if action != "" {
			args = append(args, action)
		}
		rootCmd.SetArgs(append(args, "--db-path", dbPath))
		if err := rootCmd.ExecuteContext(context.Background()); err != nil {
			t.Fatalf("hook %s error = %v; stderr = %s", hook, err, stderr.String())
		}
	}
	return run, dbPath
}

func writeUsageTranscript(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readUsageRows(t *testing.T, dbPath string) []usageRow {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT session_id, input_tokens, output_tokens FROM usage_observations ORDER BY observation_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []usageRow
	for rows.Next() {
		var row usageRow
		if err := rows.Scan(&row.SessionID, &row.Input, &row.Output); err != nil {
			t.Fatal(err)
		}
		got = append(got, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

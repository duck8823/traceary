package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duck8823/traceary/domain/types"
)

func TestHostAttendance_IsUnattended(t *testing.T) {
	const sessionID = "0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000"
	tests := []struct {
		name       string
		entrypoint string
		rollout    string
		want       bool
	}{
		{name: "no signal"},
		{name: "claude terminal", entrypoint: "cli"},
		{name: "claude desktop", entrypoint: "claude-desktop"},
		{name: "claude print mode", entrypoint: "sdk-cli", want: true},
		{name: "agent sdk", entrypoint: "sdk-py", want: true},
		{name: "codex exec", rollout: `{"type":"session_meta","payload":{"source":"exec"}}`, want: true},
		{name: "codex subagent", rollout: `{"type":"session_meta","payload":{"source":{"subagent":{"thread_spawn":{}}}}}`, want: true},
		{name: "codex desktop", rollout: `{"type":"session_meta","payload":{"source":"vscode"}}`},
		{name: "codex without a source", rollout: `{"type":"session_meta","payload":{}}`},
		{name: "another first line", rollout: `{"type":"event","payload":{"source":"exec"}}`},
		{name: "unreadable first line", rollout: `not json`},
		{name: "long instructions before the source", want: true,
			rollout: `{"type":"session_meta","payload":{"base_instructions":"` + strings.Repeat("x", 200_000) + `","source":"exec"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codexHome := t.TempDir()
			t.Setenv("CODEX_HOME", codexHome)
			t.Setenv(claudeEntrypointEnv, tt.entrypoint)
			t.Setenv(codexThreadEnv, "")
			if tt.rollout != "" {
				day := filepath.Join(codexHome, "sessions", "2026", "12", "29")
				if err := os.MkdirAll(day, 0o700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(day, "rollout-2026-12-29T10-00-00-"+sessionID+".jsonl")
				if err := os.WriteFile(path, []byte(tt.rollout+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := NewHostAttendance().IsUnattended(context.Background(), types.SessionID(sessionID)); got != tt.want {
				t.Fatalf("IsUnattended() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHostAttendance_CodexRollouts(t *testing.T) {
	const (
		named   = "0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000"
		running = "0199aaaa-bbbb-7ccc-8ddd-eeeeffff1111"
		exec    = `{"type":"session_meta","payload":{"source":"exec"}}`
		vscode  = `{"type":"session_meta","payload":{"source":"vscode"}}`
	)
	tests := []struct {
		name    string
		running string
		files   map[string]string
		want    bool
	}{
		{name: "headless run names an attended session", running: running, want: true,
			files: map[string]string{"rollout-a-" + named: vscode, "rollout-a-" + running: exec}},
		{name: "attended run names an attended session", running: running,
			files: map[string]string{"rollout-a-" + named: vscode, "rollout-a-" + running: vscode}},
		{name: "running session without a rollout", running: running,
			files: map[string]string{"rollout-a-" + named: vscode}},
		{name: "a damaged rollout does not hide a readable one", want: true,
			files: map[string]string{"rollout-a-" + named: "not json", "rollout-b-" + named: exec}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codexHome := t.TempDir()
			t.Setenv("CODEX_HOME", codexHome)
			t.Setenv(claudeEntrypointEnv, "")
			t.Setenv(codexThreadEnv, tt.running)
			day := filepath.Join(codexHome, "sessions", "2026", "12", "29")
			if err := os.MkdirAll(day, 0o700); err != nil {
				t.Fatal(err)
			}
			for name, line := range tt.files {
				if err := os.WriteFile(filepath.Join(day, name+".jsonl"), []byte(line+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := NewHostAttendance().IsUnattended(context.Background(), types.SessionID(named)); got != tt.want {
				t.Fatalf("IsUnattended() = %v, want %v", got, tt.want)
			}
		})
	}
}

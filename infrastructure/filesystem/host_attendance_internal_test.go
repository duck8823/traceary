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

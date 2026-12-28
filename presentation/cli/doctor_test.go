package cli_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	_ "modernc.org/sqlite"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	infra "github.com/duck8823/traceary/infrastructure/sqlite"
	"github.com/duck8823/traceary/presentation/cli"
)

type doctorReport struct {
	DBPath            string                       `json:"db_path"`
	Clients           []string                     `json:"clients"`
	Mode              string                       `json:"mode"`
	OperatorCost      *apptypes.OperatorCostReport `json:"operator_cost"`
	WorkspaceIdentity json.RawMessage              `json:"workspace_identity"`
	Checks            []doctorCheck                `json:"checks"`
	Sections          []doctorSection              `json:"sections"`
	Summary           doctorSummary                `json:"summary"`
	ExitCode          int                          `json:"exit_code"`
	Fixes             []doctorFixLog               `json:"fixes"`
}

type operatorCostInspectorStub struct {
	report apptypes.OperatorCostReport
}

func (s operatorCostInspectorStub) InspectOperatorCost(context.Context, time.Time, int64) (apptypes.OperatorCostReport, error) {
	return s.report, nil
}

type panicCapacityInspector struct{ calls int }

func (p *panicCapacityInspector) InspectCapacity(context.Context) (apptypes.CapacityReport, error) {
	p.calls++
	panic("capacity inspector must not run for large store")
}

type doctorSection struct {
	Name   string        `json:"name"`
	Checks []doctorCheck `json:"checks"`
}

type doctorSummary struct {
	Pass int `json:"pass"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

type doctorCheck struct {
	Name             string `json:"name"`
	Status           string `json:"status"`
	Severity         string `json:"severity"`
	Section          string `json:"section"`
	Message          string `json:"message"`
	Hint             string `json:"hint"`
	FixCommand       string `json:"fix_command"`
	AutoFixAvailable bool   `json:"auto_fix_available"`
}

type doctorFixLog struct {
	Name    string         `json:"name"`
	Action  string         `json:"action"`
	Metrics map[string]int `json:"metrics"`
	Before  string         `json:"before"`
	After   string         `json:"after"`
	Error   string         `json:"error"`
}

func executeDoctorAllowWarnings(t *testing.T, cmd interface{ Execute() error }) {
	t.Helper()
	if err := cmd.Execute(); err != nil && !strings.Contains(err.Error(), "warning checks") && !strings.Contains(err.Error(), "failing checks") {
		t.Fatalf("Execute() error = %v", err)
	}
}

func TestRootCLI_DoctorCommand(t *testing.T) {
	projectDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	cli.SetUserHomeDirFunc(func() (string, error) {
		return homeDir, nil
	})
	t.Cleanup(cli.ResetUserHomeDirFunc)

	t.Run("all clients without config only warns", func(t *testing.T) {
		t.Setenv("TRACEARY_LANG", "en")
		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		if diff := cmp.Diff([]string{"claude", "codex", "gemini"}, report.Clients); diff != "" {
			t.Fatalf("report.Clients mismatch (-want +got):\n%s", diff)
		}
		if !initStub.initCalled {
			t.Fatalf("initCalled = false, want true")
		}
		gotStatuses := map[string]string{}
		for _, check := range report.Checks {
			gotStatuses[check.Name] = check.Status
		}
		gotSubset := map[string]string{
			"config":                   gotStatuses["config"],
			"claude-config":            gotStatuses["claude-config"],
			"codex-config":             gotStatuses["codex-config"],
			"gemini-config":            gotStatuses["gemini-config"],
			"claude-host-capabilities": gotStatuses["claude-host-capabilities"],
			"codex-host-capabilities":  gotStatuses["codex-host-capabilities"],
			"gemini-host-capabilities": gotStatuses["gemini-host-capabilities"],
			"gemini-compact-coverage":  gotStatuses["gemini-compact-coverage"],
		}
		wantStatuses := map[string]string{
			"config":                   "pass",
			"claude-config":            "warn",
			"codex-config":             "warn",
			"gemini-config":            "warn",
			"claude-host-capabilities": "pass",
			"codex-host-capabilities":  "pass",
			"gemini-host-capabilities": "pass",
			"gemini-compact-coverage":  "pass",
		}
		if diff := cmp.Diff(wantStatuses, gotSubset); diff != "" {
			t.Fatalf("doctor statuses mismatch (-want +got):\n%s", diff)
		}

		gotMessages := map[string]string{}
		for _, check := range report.Checks {
			gotMessages[check.Name] = check.Message
		}
		if msg := gotMessages["gemini-compact-coverage"]; !strings.Contains(msg, "no post-compress hook") || !strings.Contains(msg, "PreCompress") {
			t.Fatalf("gemini-compact-coverage message should explain the missing post-compress hook, got: %q", msg)
		}
		if msg := gotMessages["gemini-host-capabilities"]; !strings.Contains(msg, "prompt") || !strings.Contains(msg, "compact_summary") {
			t.Fatalf("gemini-host-capabilities message should list matrix-wired lifecycle events including prompt and compact_summary, got: %q", msg)
		}
	})

	t.Run("specific client without config warns", func(t *testing.T) {
		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		gotStatuses := map[string]string{}
		for _, check := range report.Checks {
			gotStatuses[check.Name] = check.Status
		}
		gotSubset := map[string]string{
			"config":        gotStatuses["config"],
			"claude-config": gotStatuses["claude-config"],
		}
		wantStatuses := map[string]string{
			"config":        "pass",
			"claude-config": "warn",
		}
		if diff := cmp.Diff(wantStatuses, gotSubset); diff != "" {
			t.Fatalf("doctor statuses mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("existing Traceary config passes", func(t *testing.T) {
		configDir := filepath.Join(homeDir, ".config", "traceary")
		if err := os.MkdirAll(configDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(`{"redact":{"extra_patterns":["internal_token"]}}`), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		writeCompleteClaudeProjectHookSettings(t, projectDir)

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		gotStatuses := map[string]string{}
		for _, check := range report.Checks {
			gotStatuses[check.Name] = check.Status
		}
		gotSubset := map[string]string{
			"config":        gotStatuses["config"],
			"claude-config": gotStatuses["claude-config"],
		}
		wantStatuses := map[string]string{
			"config":        "pass",
			"claude-config": "pass",
		}
		if diff := cmp.Diff(wantStatuses, gotSubset); diff != "" {
			t.Fatalf("doctor statuses mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("codex config missing UserPromptSubmit warns", func(t *testing.T) {
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		// Legacy v0.6.x surface: Traceary-managed SessionStart / Stop /
		// PostToolUse exist, but UserPromptSubmit is missing.
		legacy := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'start'"}]}],
				"SessionEnd": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'session_end'", "timeout": 3}]}],
				"Interrupt": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'interrupt'", "timeout": 3}]}],
				"SubagentStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-start' 'codex'"}]}],
				"SubagentStop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-stop' 'codex'"}]}],
				"PreCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'pre-compact'"}]}],
				"PostCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'post-compact'"}]}],
				"Stop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'stop'"}]}],
				"PostToolUse": [{"matcher": "", "hooks": [{"type": "command", "command": "'traceary' 'hook' 'audit' 'codex'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(legacy), 0o644); err != nil {
			t.Fatalf("WriteFile(legacy codex hooks) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		var codex doctorCheck
		for _, check := range report.Checks {
			if check.Name == "codex-config" {
				codex = check
			}
		}
		if codex.Status != "warn" {
			t.Fatalf("codex-config status = %q, want warn", codex.Status)
		}
		if !bytes.Contains([]byte(codex.Message), []byte("UserPromptSubmit")) {
			t.Fatalf("expected warn message to mention UserPromptSubmit, got %q", codex.Message)
		}
		if !bytes.Contains([]byte(codex.Message), []byte("Stop")) {
			t.Fatalf("expected warn message to mention Stop transcript gap, got %q", codex.Message)
		}
		if !bytes.Contains([]byte(codex.Message), []byte("durable-memory extraction")) {
			t.Fatalf("expected warn message to explain memory extraction impact, got %q", codex.Message)
		}
	})

	t.Run("codex config with user-managed UserPromptSubmit warns", func(t *testing.T) {
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		// User has a custom UserPromptSubmit hook that coincidentally
		// carries "hook" and "codex" tokens. Doctor must still warn: a
		// substring heuristic would misclassify this as a Traceary install.
		userManaged := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'start'"}]}],
				"SessionEnd": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'session_end'", "timeout": 3}]}],
				"Interrupt": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'interrupt'", "timeout": 3}]}],
				"SubagentStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-start' 'codex'"}]}],
				"SubagentStop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-stop' 'codex'"}]}],
				"PreCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'pre-compact'"}]}],
				"PostCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'post-compact'"}]}],
				"UserPromptSubmit": [{"hooks": [{"type": "command", "command": "'/usr/local/bin/custom-cli' 'hook' 'prompt' 'codex'"}]}],
				"Stop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'stop'"}]}],
				"PostToolUse": [{"matcher": "", "hooks": [{"type": "command", "command": "'traceary' 'hook' 'audit' 'codex'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(userManaged), 0o644); err != nil {
			t.Fatalf("WriteFile(user-managed codex hooks) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		var codex doctorCheck
		for _, check := range report.Checks {
			if check.Name == "codex-config" {
				codex = check
			}
		}
		if codex.Status != "warn" {
			t.Fatalf("codex-config status = %q, want warn (message: %q)", codex.Status, codex.Message)
		}
		if !bytes.Contains([]byte(codex.Message), []byte("UserPromptSubmit")) {
			t.Fatalf("expected warn message to flag UserPromptSubmit, got %q", codex.Message)
		}
	})

	t.Run("codex config with UserPromptSubmit passes", func(t *testing.T) {
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		complete := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'start'"}]}],
				"SessionEnd": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'session_end'", "timeout": 3}]}],
				"Interrupt": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'passive' 'codex' 'interrupt'", "timeout": 3}]}],
				"SubagentStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-start' 'codex'"}]}],
				"SubagentStop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-stop' 'codex'"}]}],
				"PreCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'pre-compact'"}]}],
				"PostCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'post-compact'"}]}],
				"UserPromptSubmit": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'prompt' 'codex'"}]}],
				"Stop": [{"hooks": [
					{"type": "command", "command": "'traceary' 'hook' 'usage' 'codex'"},
					{"type": "command", "command": "'traceary' 'hook' 'transcript' 'codex'"},
					{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'stop'"}
				]}],
				"PostToolUse": [{"matcher": "", "hooks": [{"type": "command", "command": "'traceary' 'hook' 'audit' 'codex'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(complete), 0o644); err != nil {
			t.Fatalf("WriteFile(complete codex hooks) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		for _, check := range report.Checks {
			if check.Name == "codex-config" && check.Status != "pass" {
				t.Fatalf("codex-config status = %q, want pass (message: %q)", check.Status, check.Message)
			}
		}
	})

	t.Run("codex config without passive lifecycle events warns", func(t *testing.T) {
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		partial := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'start'"}]}],
				"SubagentStart": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-start' 'codex'"}]}],
				"SubagentStop": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'subagent-stop' 'codex'"}]}],
				"PreCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'pre-compact'"}]}],
				"PostCompact": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'compact' 'codex' 'post-compact'"}]}],
				"UserPromptSubmit": [{"hooks": [{"type": "command", "command": "'traceary' 'hook' 'prompt' 'codex'"}]}],
				"Stop": [{"hooks": [
					{"type": "command", "command": "'traceary' 'hook' 'usage' 'codex'"},
					{"type": "command", "command": "'traceary' 'hook' 'transcript' 'codex'"},
					{"type": "command", "command": "'traceary' 'hook' 'session' 'codex' 'stop'"}
				]}],
				"PostToolUse": [{"matcher": "", "hooks": [{"type": "command", "command": "'traceary' 'hook' 'audit' 'codex'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(partial), 0o644); err != nil {
			t.Fatalf("WriteFile(partial codex hooks) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		found := false
		for _, check := range report.Checks {
			if check.Name != "codex-config" {
				continue
			}
			found = true
			if check.Status != "warn" || !strings.Contains(check.Message, "(SessionEnd, Interrupt)") {
				t.Fatalf("codex-config = %q %q, want warn naming SessionEnd and Interrupt", check.Status, check.Message)
			}
		}
		if !found {
			t.Fatal("codex-config check is missing")
		}
	})

	t.Run("codex config installed with non-canonical traceary-bin still passes", func(t *testing.T) {
		// Regression guard for #667: an operator running a dev build
		// via `--traceary-bin /tmp/traceary-qa` ends up with hook
		// commands whose binary basename is not `traceary`. Before the
		// fix, doctor's codex-config check rejected every such entry
		// because it only parsed the binary token, producing a
		// misleading "missing Traceary-managed events" warning. The
		// Name-aware extractor added in #667 treats the `traceary-*`
		// name prefix as a sufficient signal.
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		complete := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"name": "traceary-session-start", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'session' 'codex' 'start'"}]}],
				"SessionEnd": [{"hooks": [{"name": "traceary-session-end", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'passive' 'codex' 'session_end'", "timeout": 3}]}],
				"Interrupt": [{"hooks": [{"name": "traceary-interrupt", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'passive' 'codex' 'interrupt'", "timeout": 3}]}],
				"SubagentStart": [{"hooks": [{"name": "traceary-subagent-start", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'subagent-start' 'codex'"}]}],
				"SubagentStop": [{"hooks": [{"name": "traceary-subagent-stop", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'subagent-stop' 'codex'"}]}],
				"PreCompact": [{"hooks": [{"name": "traceary-compact-pre-compact", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'compact' 'codex' 'pre-compact'"}]}],
				"PostCompact": [{"hooks": [{"name": "traceary-compact-post-compact", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'compact' 'codex' 'post-compact'"}]}],
				"UserPromptSubmit": [{"hooks": [{"name": "traceary-prompt", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'prompt' 'codex'"}]}],
				"Stop": [{"hooks": [
					{"name": "traceary-usage", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'usage' 'codex'"},
					{"name": "traceary-transcript", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'transcript' 'codex'"},
					{"name": "traceary-session-stop", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'session' 'codex' 'stop'"}
				]}],
				"PostToolUse": [{"matcher": "", "hooks": [{"name": "traceary-audit", "type": "command", "command": "'/tmp/traceary-qa' 'hook' 'audit' 'codex'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(complete), 0o644); err != nil {
			t.Fatalf("WriteFile(non-canonical codex hooks) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		for _, check := range report.Checks {
			if check.Name == "codex-config" && check.Status != "pass" {
				t.Fatalf("codex-config status = %q, want pass for non-canonical --traceary-bin install (message: %q)", check.Status, check.Message)
			}
		}
	})

	t.Run("codex plugin enabled but hooks.json lacks Traceary entries warns about plugin_hooks fallback", func(t *testing.T) {
		// Regression for #967: Codex builds with `plugin_hooks=false`
		// (or any plugin host that does not materialize plugin-managed
		// hooks) leave hooks.json without Traceary entries even when
		// the Traceary plugin is enabled in config.toml. The doctor
		// must surface the manual fallback, not the generic "no
		// Traceary-managed hook" warning.
		codexDir := filepath.Join(homeDir, ".codex")
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		configTOML := `[features]
plugin_hooks = false

[plugins."traceary@local-traceary-plugins"]
enabled = true
`
		if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(configTOML), 0o644); err != nil {
			t.Fatalf("WriteFile(codex config.toml) error = %v", err)
		}
		// Non-Traceary user hooks already present in hooks.json.
		nonTraceary := `{
			"hooks": {
				"SessionStart": [{"hooks": [{"type": "command", "command": "'/usr/local/bin/custom' 'hook' 'session' 'start'"}]}],
				"Stop": [{"hooks": [{"type": "command", "command": "'/usr/local/bin/custom' 'hook' 'session' 'stop'"}]}]
			}
		}`
		if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(nonTraceary), 0o644); err != nil {
			t.Fatalf("WriteFile(codex hooks.json) error = %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(codexDir) })

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		var codex doctorCheck
		for _, check := range report.Checks {
			if check.Name == "codex-config" {
				codex = check
			}
		}
		if codex.Status != "warn" {
			t.Fatalf("codex-config status = %q, want warn (message: %q)", codex.Status, codex.Message)
		}
		if !strings.Contains(codex.Message, "traceary@local-traceary-plugins") {
			t.Fatalf("expected message to identify the enabled plugin key, got %q", codex.Message)
		}
		if !strings.Contains(codex.Message, "plugin_hooks") {
			t.Fatalf("expected message to mention plugin_hooks fallback path, got %q", codex.Message)
		}
		if !strings.Contains(codex.Message, "manual hook install") {
			t.Fatalf("expected message to explain manual hook install fallback, got %q", codex.Message)
		}
		if !strings.Contains(codex.Message, "duplicate event capture") {
			t.Fatalf("expected message to warn about duplicate event capture, got %q", codex.Message)
		}
		if !strings.Contains(codex.Message, "plugin_hooks = false") {
			t.Fatalf("expected message to surface the explicit [features].plugin_hooks=false flag, got %q", codex.Message)
		}
		if codex.Hint == "" {
			t.Fatalf("expected hint to be set, got empty (check=%+v)", codex)
		}
		if !strings.Contains(codex.FixCommand, "traceary hooks install --client codex --upgrade") {
			t.Fatalf("FixCommand = %q, want the manual fallback install command", codex.FixCommand)
		}
	})

	t.Run("invalid Traceary config fails doctor", func(t *testing.T) {
		configDir := filepath.Join(homeDir, ".config", "traceary")
		if err := os.MkdirAll(configDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte("{invalid}"), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		initStub := &storeManagementUsecaseStub{}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		err := rootCmd.Execute()
		if err == nil {
			t.Fatalf("Execute() error = nil, want non-nil")
		}

		report := decodeDoctorReport(t, stdout.Bytes())
		gotStatuses := map[string]string{}
		for _, check := range report.Checks {
			gotStatuses[check.Name] = check.Status
		}
		if diff := cmp.Diff(map[string]string{"config": "fail"}, map[string]string{"config": gotStatuses["config"]}); diff != "" {
			t.Fatalf("doctor statuses mismatch (-want +got):\n%s", diff)
		}
	})
}

func isolateLargeStoreDoctorEnvironment(t *testing.T) string {
	t.Helper()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_HOOK_STATE_DIR", t.TempDir())
	// Config inspection uses os.UserHomeDir directly; hook inspection uses the
	// injected resolver. Both must observe this test's home, not ambient files.
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)
	return t.TempDir()
}

func TestRootCLI_DoctorLargeStoreReturnsBoundedMetadataOnlyReport(t *testing.T) {
	projectDir := isolateLargeStoreDoctorEnvironment(t)
	t.Setenv("TRACEARY_LANG", "en")
	// The bounded large-store result intentionally still includes the normal
	// environment checks. Give the PATH check its healthy fixture so
	// --warnings-ok exercises the expected warning-only exit semantics rather
	// than inheriting a CI runner's unrelated missing `traceary` binary.
	setTracearyPathToCurrentExecutable(t)
	largeStore := filepath.Join(t.TempDir(), "large-metadata-only.db")
	file, err := os.OpenFile(largeStore, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("OpenFile() error = %v", err)
	}
	// A sparse fixture exercises the multi-GB decision path without allocating
	// a multi-GB test artifact. It intentionally is not a valid SQLite file:
	// doctor must return before trying to open or migrate it.
	if err := file.Truncate(2 << 30); err != nil {
		_ = file.Close()
		t.Fatalf("Truncate() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	rollbackPath := largeStore + ".rollback-deadbeef"
	if err := os.WriteFile(rollbackPath, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := &storeManagementUsecaseStub{}
	events := &eventUsecaseStub{}
	capacity := &panicCapacityInspector{}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(store),
		cli.WithEvent(events),
		cli.WithCapacityInspector(capacity),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	// --fix may unlink compact rollback siblings (filesystem only) but must
	// still not open SQLite or run InitializeAuthorized.
	rootCmd.SetArgs([]string{"doctor", "--db-path", largeStore, "--project-dir", projectDir, "--json", "--warnings-ok", "--fix"})

	started := time.Now()
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("bounded metadata-only doctor took %s, want <= 1s", elapsed)
	}
	report := decodeDoctorReport(t, stdout.Bytes())
	if report.Mode != "metadata_only_large_store" {
		t.Fatalf("report.Mode = %q, want metadata_only_large_store", report.Mode)
	}
	if store.initCalled {
		t.Fatal("large-store doctor initialized SQLite, want metadata-only outcome")
	}
	if events.listCalls != 0 {
		t.Fatalf("large-store doctor listed %d events, want no event/payload reads", events.listCalls)
	}
	if capacity.calls != 0 {
		t.Fatalf("large-store capacity calls=%d, want zero", capacity.calls)
	}
	capacityCheck := statusByName(report, "store-capacity")
	if capacityCheck.Status != "skip" || !strings.Contains(capacityCheck.Message, "filesystem-metadata-only") {
		t.Fatalf("store-capacity = %#v, want skip without opening SQLite", capacityCheck)
	}
	offline := statusByName(report, "offline-migrations")
	if offline.Status != "skip" || !strings.Contains(offline.Message, "filesystem-metadata-only") {
		t.Fatalf("offline-migrations = %#v, want skip without opening SQLite", offline)
	}
	oneOff := statusByName(report, "one-off-repairs")
	if oneOff.Status != "skip" || !strings.Contains(oneOff.Message, "filesystem-metadata-only") {
		t.Fatalf("one-off-repairs = %#v, want skip without opening SQLite", oneOff)
	}
	if store.authorizedCalled {
		t.Fatal("large-store doctor --fix called InitializeAuthorized with no pending versions")
	}
	check := statusByName(report, "large-store-diagnostics")
	if check.Status != "warn" || !strings.Contains(check.Message, "were not read") {
		t.Fatalf("large-store-diagnostics = %#v, want explicit metadata-only warning", check)
	}
	rollback := statusByName(report, "compact-rollback-copy")
	if rollback.Status != "pass" {
		t.Fatalf("compact-rollback-copy = %#v, want pass after --fix unlinked %s", rollback, rollbackPath)
	}
	if _, err := os.Lstat(rollbackPath); !os.IsNotExist(err) {
		t.Fatalf("rollback copy still present after metadata-only --fix: %v", err)
	}
	cost := statusByName(report, "store-operator-cost")
	if cost.Status != "skip" || report.OperatorCost == nil || report.OperatorCost.ResidentBytes != 2<<30 {
		t.Fatalf("operator cost = %#v report=%+v", cost, report.OperatorCost)
	}
	assertDoctorCheckNamesUnique(t, report)
	residueFixes := 0
	for _, fix := range report.Fixes {
		if fix.Name == "hook-state-residue" {
			residueFixes++
		}
	}
	if residueFixes > 1 {
		t.Fatalf("hook-state-residue fix ran %d times, want at most 1", residueFixes)
	}
}

func TestRootCLI_DoctorLargeStoreReportsO1PageSignals(t *testing.T) {
	projectDir := isolateLargeStoreDoctorEnvironment(t)
	t.Setenv("TRACEARY_LANG", "en")
	setTracearyPathToCurrentExecutable(t)
	largeStore := writeValidSparseLargeStore(t)
	store := &storeManagementUsecaseStub{}
	events := &eventUsecaseStub{}
	capacity := &panicCapacityInspector{}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(store),
		cli.WithEvent(events),
		cli.WithCapacityInspector(capacity),
		cli.WithPageMetadataInspector(infra.NewPageMetadataInspector()),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--db-path", largeStore, "--project-dir", projectDir, "--json", "--warnings-ok"})

	started := time.Now()
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("O(1) large-store doctor took %s, want <= 1s", elapsed)
	}
	report := decodeDoctorReport(t, stdout.Bytes())
	if report.Mode != "metadata_only_large_store" {
		t.Fatalf("report.Mode = %q, want metadata_only_large_store", report.Mode)
	}
	if store.initCalled {
		t.Fatal("large-store doctor initialized SQLite")
	}
	if events.listCalls != 0 {
		t.Fatalf("large-store doctor listed %d events", events.listCalls)
	}
	if capacity.calls != 0 {
		t.Fatalf("large-store capacity calls=%d, want zero", capacity.calls)
	}
	size := statusByName(report, "store-size")
	if strings.Contains(size.Message, "unknown") || strings.Contains(size.Message, "不明") {
		t.Fatalf("store-size still unknown: %#v", size)
	}
	if !strings.Contains(size.Message, "reclaimable=") {
		t.Fatalf("store-size = %#v, want reclaimable bytes", size)
	}
	capacityCheck := statusByName(report, "store-capacity")
	if capacityCheck.Status != "skip" || !strings.Contains(capacityCheck.Message, "filesystem-metadata-only") {
		t.Fatalf("store-capacity = %#v, want skip", capacityCheck)
	}
	diag := statusByName(report, "large-store-diagnostics")
	if diag.Status != "warn" || !strings.Contains(diag.Message, "were not read") {
		t.Fatalf("large-store-diagnostics = %#v", diag)
	}
	assertDoctorCheckNamesUnique(t, report)
}

func writeValidSparseLargeStore(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "valid-large.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("Open sqlite fixture: %v", err)
	}
	statements := []string{
		`PRAGMA journal_mode=WAL`,
		`CREATE TABLE scratch (payload BLOB)`,
		`INSERT INTO scratch(payload) VALUES (zeroblob(65536))`,
		`DELETE FROM scratch`,
	}
	for index, statement := range statements {
		if _, execErr := db.Exec(statement); execErr != nil {
			_ = db.Close()
			t.Fatalf("exec fixture statement %d: %v", index, execErr)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close sqlite fixture: %v", err)
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("OpenFile for truncate: %v", err)
	}
	if err := file.Truncate(2 << 30); err != nil {
		_ = file.Close()
		t.Fatalf("Truncate() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close truncated fixture: %v", err)
	}
	return path
}

func TestRootCLI_DoctorJSONIncludesOperatorCost(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")
	setTracearyPathToCurrentExecutable(t)
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	stub := operatorCostInspectorStub{report: apptypes.OperatorCostReport{
		SchemaVersion:                       "traceary.operator_cost/v1",
		WindowDays:                          30,
		ResidentBytes:                       1000,
		EventCount:                          10,
		SessionCount:                        2,
		UndiscardableSourceBytes:            400,
		FoldableSourceBytes:                 100,
		Amplification:                       2,
		EventsPerDay:                        1,
		ProjectedUndiscardableBytesPerMonth: 1200,
		Evidence:                            apptypes.OperatorCostEvidence{Status: "complete", Method: "event_metadata_projection"},
	}}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithOperatorCostInspector(stub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--db-path", dbPath, "--json", "--warnings-ok"})
	executeDoctorAllowWarnings(t, rootCmd)
	report := decodeDoctorReport(t, stdout.Bytes())
	if report.OperatorCost == nil || report.OperatorCost.SchemaVersion != "traceary.operator_cost/v1" {
		t.Fatalf("operator_cost = %+v", report.OperatorCost)
	}
	if report.OperatorCost.EventCount != 10 || report.OperatorCost.Amplification != 2 {
		t.Fatalf("operator_cost = %+v", report.OperatorCost)
	}
	check := statusByName(report, "store-operator-cost")
	if check.Status != "pass" || !strings.Contains(check.Message, "this store") {
		t.Fatalf("check = %#v", check)
	}
}

func TestRootCLI_DoctorLargeStoreReportsHookSpoolMetadataWithoutPayloadReads(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")
	setTracearyPathToCurrentExecutable(t)

	// Isolate the hook spool so doctor metadata counts come only from this fixture.
	stateDir := t.TempDir()
	t.Setenv("TRACEARY_HOOK_STATE_DIR", stateDir)
	spoolDir := filepath.Join(stateDir, "spool")
	deadDir := filepath.Join(spoolDir, "dead")
	if err := os.MkdirAll(deadDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	const secretPayload = "SECRET_LARGE_STORE_SPOOL_PAYLOAD"
	pendingPath := filepath.Join(spoolDir, "20260101T000000.000000000Z-claude-pending.json")
	if err := os.WriteFile(pendingPath, []byte(`{"schema_version":1,"command":"prompt","client":"claude","payload":"`+secretPayload+`","created_at":"2026-01-01T00:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile pending: %v", err)
	}
	deadPath := filepath.Join(deadDir, "dead-one.json")
	if err := os.WriteFile(deadPath, []byte(`{"schema_version":1,"attempt_count":3,"payload":"`+secretPayload+`"}`+"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile dead: %v", err)
	}

	largeStore := filepath.Join(t.TempDir(), "large-metadata-only.db")
	file, err := os.OpenFile(largeStore, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("OpenFile() error = %v", err)
	}
	if err := file.Truncate(2 << 30); err != nil {
		_ = file.Close()
		t.Fatalf("Truncate() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	store := &storeManagementUsecaseStub{}
	events := &eventUsecaseStub{}
	capacity := &panicCapacityInspector{}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(store),
		cli.WithEvent(events),
		cli.WithCapacityInspector(capacity),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--db-path", largeStore, "--json", "--warnings-ok"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	report := decodeDoctorReport(t, stdout.Bytes())
	if report.Mode != "metadata_only_large_store" {
		t.Fatalf("report.Mode = %q, want metadata_only_large_store", report.Mode)
	}
	if store.initCalled {
		t.Fatal("large-store doctor initialized SQLite, want metadata-only outcome")
	}
	if store.previewCalls != 0 {
		t.Fatalf("large-store default doctor previewed offline migrations %d times, want 0", store.previewCalls)
	}
	if events.listCalls != 0 {
		t.Fatalf("large-store doctor listed %d events, want no event/payload reads", events.listCalls)
	}
	offline := statusByName(report, "offline-migrations")
	if offline.Status != "skip" || !strings.Contains(offline.Message, "filesystem-metadata-only") {
		t.Fatalf("offline-migrations = %#v, want skip without opening SQLite", offline)
	}
	oneOff := statusByName(report, "one-off-repairs")
	if oneOff.Status != "skip" || !strings.Contains(oneOff.Message, "filesystem-metadata-only") {
		t.Fatalf("one-off-repairs = %#v, want skip without opening SQLite", oneOff)
	}

	spool := statusByName(report, "hook-spool")
	if spool.Status != "warn" {
		t.Fatalf("hook-spool status = %q, want warn (message=%q)", spool.Status, spool.Message)
	}
	if !strings.Contains(spool.Message, "pending=1") || !strings.Contains(spool.Message, "dead=1") {
		t.Fatalf("hook-spool message = %q, want pending and dead metadata counts", spool.Message)
	}
	if !strings.Contains(spool.Message, "metadata-only") || !strings.Contains(spool.Message, "store-independent") {
		t.Fatalf("hook-spool message = %q, want metadata-only store-independent file units", spool.Message)
	}
	if spool.FixCommand == "" || !strings.Contains(spool.FixCommand, "--db-path") {
		t.Fatalf("large-store hook-spool FixCommand = %q, want --db-path of the inspected store", spool.FixCommand)
	}
	if strings.Contains(spool.Message, secretPayload) || strings.Contains(spool.Hint, secretPayload) {
		t.Fatalf("large-store doctor leaked spool payload body: %#v", spool)
	}
	assertDoctorCheckNamesUnique(t, report)
}

func TestRootCLI_DoctorCommand_ClaudeHookCancellationDiagnostics(t *testing.T) {
	t.Run("passes when no pending marker exists", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("TRACEARY_LANG", "en")
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		check := statusByName(report, "claude-hook-cancellations")
		if got, want := check.Status, "pass"; got != want {
			t.Fatalf("claude-hook-cancellations status = %q, want %q (message=%q)", got, want, check.Message)
		}
	})

	t.Run("warns with durable marker evidence", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("TRACEARY_LANG", "en")
		t.Setenv("TRACEARY_HOOK_STATE_KEY", "doctor-cancel-key")
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)

		stateDir := filepath.Join(homeDir, ".config", "traceary", "hooks")
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(state) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(stateDir, "claude-doctor-cancel-key"), []byte("doctor-cancelled-session"), 0o600); err != nil {
			t.Fatalf("WriteFile(session state) error = %v", err)
		}

		hookCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithSession(&sessionUsecaseStub{endErr: errors.New("simulated cancellation")}),
		).Command()
		hookCmd.SetOut(&bytes.Buffer{})
		hookCmd.SetErr(&bytes.Buffer{})
		hookCmd.SetIn(strings.NewReader(fmt.Sprintf(`{"cwd":%q}`, projectDir)))
		hookCmd.SetArgs([]string{"hook", "session", "claude", "end"})
		if err := hookCmd.Execute(); err != nil {
			t.Fatalf("hook Execute() error = %v", err)
		}

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if err != nil {
			t.Fatalf("doctor Execute() error = %v", err)
		}
		check := statusByName(report, "claude-hook-cancellations")
		if got, want := check.Status, "warn"; got != want {
			t.Fatalf("claude-hook-cancellations status = %q, want %q (message=%q)", got, want, check.Message)
		}
		for _, want := range []string{
			"SessionEnd",
			"'traceary' 'hook' 'session' 'claude' 'end'",
			"doctor-cancelled-session",
			"started_at=",
			"path=",
			filepath.Join(stateDir, "diagnostics"),
		} {
			if !strings.Contains(check.Message, want) {
				t.Fatalf("claude-hook-cancellations message = %q, want substring %q", check.Message, want)
			}
		}
		if check.Hint == "" || !strings.Contains(check.Hint, "Traceary reached Claude SessionEnd") {
			t.Fatalf("claude-hook-cancellations hint = %q, want actionable cancellation hint", check.Hint)
		}
		if !strings.Contains(check.Hint, "doctor --fix") {
			t.Fatalf("claude-hook-cancellations hint = %q, want automatic doctor --fix path", check.Hint)
		}
	})

	t.Run("marker from another store is unknown, not actionable", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("TRACEARY_LANG", "en")
		t.Setenv("TRACEARY_HOOK_STATE_KEY", "doctor-other-store-key")
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)

		stateDir := filepath.Join(homeDir, ".config", "traceary", "hooks")
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(state) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(stateDir, "claude-doctor-other-store-key"), []byte("other-store-session"), 0o600); err != nil {
			t.Fatalf("WriteFile(session state) error = %v", err)
		}

		// The hook records the marker against a scratch store, distinct from
		// the store doctor below inspects (the default store under HOME).
		otherStoreDBPath := filepath.Join(t.TempDir(), "scratch.db")
		hookCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithSession(&sessionUsecaseStub{endErr: errors.New("simulated cancellation")}),
		).Command()
		hookCmd.SetOut(&bytes.Buffer{})
		hookCmd.SetErr(&bytes.Buffer{})
		hookCmd.SetIn(strings.NewReader(fmt.Sprintf(`{"cwd":%q}`, projectDir)))
		hookCmd.SetArgs([]string{"hook", "session", "claude", "end", "--db-path", otherStoreDBPath})
		if err := hookCmd.Execute(); err != nil {
			t.Fatalf("hook Execute() error = %v", err)
		}

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if err != nil {
			t.Fatalf("doctor Execute() error = %v", err)
		}
		check := statusByName(report, "claude-hook-cancellations")
		if got, want := check.Status, "warn"; got != want {
			t.Fatalf("claude-hook-cancellations status = %q, want %q (message=%q)", got, want, check.Message)
		}
		if strings.Contains(check.Message, "actionable") {
			t.Fatalf("claude-hook-cancellations message = %q, must not report a cross-store marker as actionable", check.Message)
		}
		if !strings.Contains(check.Message, "unknown store") {
			t.Fatalf("claude-hook-cancellations message = %q, want unknown-store wording", check.Message)
		}
		if check.AutoFixAvailable {
			t.Fatalf("claude-hook-cancellations must not offer a fix for a fresh unknown-store marker (not yet aged): %+v", check)
		}
	})

	t.Run("fix removes resolved and aged unknown-store markers", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("TRACEARY_LANG", "en")
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)

		stateDir := filepath.Join(homeDir, ".config", "traceary", "hooks")
		diagnosticsDir := filepath.Join(stateDir, "diagnostics")
		if err := os.MkdirAll(diagnosticsDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(diagnostics) error = %v", err)
		}
		agedUnknown := fmt.Sprintf(`{
  "schema_version": 1,
  "client": "claude",
  "host_event": "SessionEnd",
  "hook_command": "cmd",
  "session_id": "aged-unknown-session",
  "db_path": "/store/other.db",
  "status": "started",
  "started_at": %q
}
`, time.Now().UTC().Add(-15*24*time.Hour).Format(time.RFC3339Nano))
		agedPath := filepath.Join(diagnosticsDir, "claude-SessionEnd-aged-unknown.json")
		if err := os.WriteFile(agedPath, []byte(agedUnknown), 0o600); err != nil {
			t.Fatalf("WriteFile(aged unknown marker) error = %v", err)
		}

		report, err := executeDoctorJSON(t, []string{"doctor", "--fix", "--dry-run", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if err != nil {
			t.Fatalf("doctor --fix --dry-run Execute() error = %v", err)
		}
		check := statusByName(report, "claude-hook-cancellations")
		if !check.AutoFixAvailable {
			t.Fatalf("claude-hook-cancellations must offer a fix for an aged unknown-store marker: %+v", check)
		}
		if _, err := os.Stat(agedPath); err != nil {
			t.Fatalf("dry-run must not remove the marker: %v", err)
		}

		if _, err := executeDoctorJSON(t, []string{"doctor", "--fix", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"}); err != nil {
			t.Fatalf("doctor --fix Execute() error = %v", err)
		}
		if _, err := os.Stat(agedPath); !os.IsNotExist(err) {
			t.Fatalf("aged unknown-store marker survived --fix: err=%v", err)
		}
	})
}

func TestRootCLI_DoctorExitCodeMatrixAndJSONSections(t *testing.T) {
	t.Run("all pass exits zero", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeTracearyConfig(t, homeDir, `{"redact":{"extra_patterns":["internal_token"]}}`)
		writeClaudeHookSettings(t, projectDir)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if report.ExitCode != 0 {
			t.Fatalf("exit_code = %d, want 0", report.ExitCode)
		}
	})

	t.Run("warn without fail exits two", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})
		if got := doctorErrExitCode(err); got != 2 {
			t.Fatalf("ExitCode(error) = %d, want 2 (err=%v)", got, err)
		}
		if report.ExitCode != 2 || report.Summary.Warn == 0 || report.Summary.Fail != 0 {
			t.Fatalf("report summary = %+v exit_code=%d, want warn-only exit 2", report.Summary, report.ExitCode)
		}
		assertDoctorSectionShape(t, report)
	})

	t.Run("warnings-ok makes warning-only report exit zero", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		setTracearyPathToCurrentExecutable(t)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if report.ExitCode != 0 || report.Summary.Warn == 0 || report.Summary.Fail != 0 {
			t.Fatalf("report summary = %+v exit_code=%d, want warning-only exit 0", report.Summary, report.ExitCode)
		}
		assertDoctorSectionShape(t, report)
	})

	t.Run("fail exits one", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeTracearyConfig(t, homeDir, `{invalid}`)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})
		if got := doctorErrExitCode(err); got != 1 {
			t.Fatalf("ExitCode(error) = %d, want 1 (err=%v)", got, err)
		}
		if report.ExitCode != 1 || report.Summary.Fail == 0 {
			t.Fatalf("report summary = %+v exit_code=%d, want fail exit 1", report.Summary, report.ExitCode)
		}
	})

	t.Run("warnings-ok does not mask failures", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeTracearyConfig(t, homeDir, `{invalid}`)

		report, err := executeDoctorJSON(t, []string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json", "--warnings-ok"})
		if got := doctorErrExitCode(err); got != 1 {
			t.Fatalf("ExitCode(error) = %d, want 1 (err=%v)", got, err)
		}
		if report.ExitCode != 1 || report.Summary.Fail == 0 {
			t.Fatalf("report summary = %+v exit_code=%d, want fail exit 1", report.Summary, report.ExitCode)
		}
	})
}

func TestRootCLI_DoctorCodexMemoryActivationStatus(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	targetPath := filepath.Join(homeDir, ".codex", "memories", "traceary.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetCodex,
			TargetPath:     targetPath,
			State:          apptypes.MemoryActivationStatusMissing,
			Existing:       false,
			ActivatedCount: 2,
			Message:        "activation target file is missing",
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--json"})

	executeDoctorAllowWarnings(t, rootCmd)

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "codex-memory-activation")
	if check.Status != "warn" {
		t.Fatalf("codex-memory-activation status = %q, want warn (message: %q)", check.Status, check.Message)
	}
	if !strings.Contains(check.Message, targetPath) || !strings.Contains(check.Message, "--dry-run --diff") || !strings.Contains(check.FixCommand, "--apply") {
		t.Fatalf("unexpected activation doctor check: %+v", check)
	}
	if strings.Contains(check.FixCommand, "--db-path") {
		t.Fatalf("default-store doctor must not inject --db-path: %q", check.FixCommand)
	}
	if len(memoryStub.activationStatusCalls) != 1 {
		t.Fatalf("activation status calls = %d, want 1", len(memoryStub.activationStatusCalls))
	}
	call := memoryStub.activationStatusCalls[0]
	if call.Target != apptypes.MemoryBridgeTargetCodex || !call.IncludeGlobal {
		t.Fatalf("activation status criteria = %+v, want codex include global", call)
	}
	if len(call.Scopes) != 1 || call.Scopes[0].Kind() != types.MemoryScopeKindWorkspace || call.Scopes[0].Key() != projectDir {
		t.Fatalf("activation status scope = %+v, want workspace %s", call.Scopes, projectDir)
	}
}

func TestRootCLI_DoctorCodexMemoryActivationStatus_IncludesInspectedDBPath(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "inspected.db")
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	targetPath := filepath.Join(homeDir, ".codex", "memories", "traceary.md")
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(&memoryUsecaseStub{
			activationStatus: apptypes.MemoryActivationStatusResult{
				Target:         apptypes.MemoryBridgeTargetCodex,
				TargetPath:     targetPath,
				State:          apptypes.MemoryActivationStatusMissing,
				Existing:       false,
				ActivatedCount: 2,
				Message:        "activation target file is missing",
			},
		}),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "codex", "--project-dir", projectDir, "--db-path", dbPath, "--json"})

	executeDoctorAllowWarnings(t, rootCmd)

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "codex-memory-activation")
	if !strings.Contains(check.FixCommand, "--db-path") || !strings.Contains(check.FixCommand, dbPath) {
		t.Fatalf("FixCommand = %q, want inspected --db-path", check.FixCommand)
	}
	if !strings.Contains(check.Message, "--db-path") {
		t.Fatalf("message = %q, want backticked activate command to include --db-path", check.Message)
	}
	spool := statusByName(report, "hook-spool")
	if !strings.Contains(spool.Message, "store-independent") {
		t.Fatalf("hook-spool message = %q, want store-independent label", spool.Message)
	}
}

func TestRootCLI_DoctorClaudeMemoryActivationStatus(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	hostPath := filepath.Join(projectDir, "CLAUDE.md")
	externalPath := filepath.Join(projectDir, ".traceary", "memories", "claude.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetClaude,
			TargetPath:     hostPath,
			State:          apptypes.MemoryActivationStatusMissing,
			Existing:       false,
			ActivatedCount: 3,
			Message:        "host context import stub and external memory file are missing",
			HostContext: &apptypes.MemoryActivationComponent{
				Path:  hostPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
			ExternalMemory: &apptypes.MemoryActivationComponent{
				Path:  externalPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

	executeDoctorAllowWarnings(t, rootCmd)

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "claude-memory-activation")
	if check.Status != "warn" {
		t.Fatalf("claude-memory-activation status = %q, want warn (message: %q)", check.Status, check.Message)
	}
	if !strings.Contains(check.Message, hostPath) || !strings.Contains(check.Message, "--dry-run --diff") {
		t.Fatalf("unexpected activation doctor message: %+v", check)
	}
	if !strings.Contains(check.FixCommand, "--target claude") || !strings.Contains(check.FixCommand, "--apply") {
		t.Fatalf("FixCommand = %q, want claude apply remediation", check.FixCommand)
	}
	if len(memoryStub.activationStatusCalls) != 1 {
		t.Fatalf("activation status calls = %d, want 1", len(memoryStub.activationStatusCalls))
	}
	call := memoryStub.activationStatusCalls[0]
	if call.Target != apptypes.MemoryBridgeTargetClaude || !call.IncludeGlobal {
		t.Fatalf("activation status criteria = %+v, want claude include global", call)
	}
	if call.Root != projectDir {
		t.Fatalf("activation status Root = %q, want %q", call.Root, projectDir)
	}
}

func TestRootCLI_DoctorClaudeMemoryActivationInvalid(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	hostPath := filepath.Join(projectDir, "CLAUDE.md")
	externalPath := filepath.Join(projectDir, ".traceary", "memories", "claude.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetClaude,
			TargetPath:     hostPath,
			State:          apptypes.MemoryActivationStatusInvalid,
			Existing:       true,
			ActivatedCount: 1,
			Message:        "host context file invalid: refusing to overwrite newer Traceary managed block version v9",
			HostContext: &apptypes.MemoryActivationComponent{
				Path:    hostPath,
				State:   apptypes.MemoryActivationStatusInvalid,
				Message: "refusing to overwrite newer Traceary managed block version v9",
			},
			ExternalMemory: &apptypes.MemoryActivationComponent{
				Path:  externalPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

	_ = rootCmd.Execute()

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "claude-memory-activation")
	if check.Status != "fail" {
		t.Fatalf("claude-memory-activation status = %q, want fail", check.Status)
	}
	if !strings.Contains(check.Message, "invalid") {
		t.Fatalf("invalid claude activation message must mention invalid: %q", check.Message)
	}
	if check.FixCommand != "" {
		t.Fatalf("FixCommand = %q, want empty for invalid state", check.FixCommand)
	}
}

func TestRootCLI_DoctorGeminiMemoryActivationStatus(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	hostPath := filepath.Join(projectDir, "GEMINI.md")
	externalPath := filepath.Join(projectDir, ".traceary", "memories", "gemini.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetGemini,
			TargetPath:     hostPath,
			State:          apptypes.MemoryActivationStatusMissing,
			Existing:       false,
			ActivatedCount: 4,
			Message:        "host context import stub and external memory file are missing",
			HostContext: &apptypes.MemoryActivationComponent{
				Path:  hostPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
			ExternalMemory: &apptypes.MemoryActivationComponent{
				Path:  externalPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

	executeDoctorAllowWarnings(t, rootCmd)

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "gemini-memory-activation")
	if check.Status != "warn" {
		t.Fatalf("gemini-memory-activation status = %q, want warn (message: %q)", check.Status, check.Message)
	}
	if !strings.Contains(check.Message, hostPath) || !strings.Contains(check.Message, "--dry-run --diff") {
		t.Fatalf("unexpected activation doctor message: %+v", check)
	}
	if !strings.Contains(check.FixCommand, "--target gemini") || !strings.Contains(check.FixCommand, "--apply") {
		t.Fatalf("FixCommand = %q, want gemini apply remediation", check.FixCommand)
	}
	if len(memoryStub.activationStatusCalls) != 1 {
		t.Fatalf("activation status calls = %d, want 1", len(memoryStub.activationStatusCalls))
	}
	call := memoryStub.activationStatusCalls[0]
	if call.Target != apptypes.MemoryBridgeTargetGemini || !call.IncludeGlobal {
		t.Fatalf("activation status criteria = %+v, want gemini include global", call)
	}
	if call.Root != projectDir {
		t.Fatalf("activation status Root = %q, want %q", call.Root, projectDir)
	}
}

func TestRootCLI_DoctorGeminiMemoryActivationInSync(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	hostPath := filepath.Join(projectDir, "GEMINI.md")
	externalPath := filepath.Join(projectDir, ".traceary", "memories", "gemini.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetGemini,
			TargetPath:     hostPath,
			State:          apptypes.MemoryActivationStatusInSync,
			Existing:       true,
			ActivatedCount: 5,
			Message:        "activation pair is in sync",
			HostContext: &apptypes.MemoryActivationComponent{
				Path:  hostPath,
				State: apptypes.MemoryActivationStatusInSync,
			},
			ExternalMemory: &apptypes.MemoryActivationComponent{
				Path:  externalPath,
				State: apptypes.MemoryActivationStatusInSync,
			},
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

	executeDoctorAllowWarnings(t, rootCmd)

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "gemini-memory-activation")
	if check.Status != "pass" {
		t.Fatalf("gemini-memory-activation status = %q, want pass (message: %q)", check.Status, check.Message)
	}
	if !strings.Contains(check.Message, "in sync") {
		t.Fatalf("in_sync gemini activation message must mention in sync: %q", check.Message)
	}
	if check.FixCommand != "" {
		t.Fatalf("FixCommand = %q, want empty for in_sync state", check.FixCommand)
	}
}

func TestRootCLI_DoctorGeminiMemoryActivationInvalid(t *testing.T) {
	homeDir := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("TRACEARY_WORKSPACE", "")
	setTracearyPathToCurrentExecutable(t)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	hostPath := filepath.Join(projectDir, "GEMINI.md")
	externalPath := filepath.Join(projectDir, ".traceary", "memories", "gemini.md")
	memoryStub := &memoryUsecaseStub{
		activationStatus: apptypes.MemoryActivationStatusResult{
			Target:         apptypes.MemoryBridgeTargetGemini,
			TargetPath:     hostPath,
			State:          apptypes.MemoryActivationStatusInvalid,
			Existing:       true,
			ActivatedCount: 1,
			Message:        "host context file invalid: refusing to overwrite newer Traceary managed block version v9",
			HostContext: &apptypes.MemoryActivationComponent{
				Path:    hostPath,
				State:   apptypes.MemoryActivationStatusInvalid,
				Message: "refusing to overwrite newer Traceary managed block version v9",
			},
			ExternalMemory: &apptypes.MemoryActivationComponent{
				Path:  externalPath,
				State: apptypes.MemoryActivationStatusMissing,
			},
		},
	}
	rootCmd := newTestRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithMemory(memoryStub),
	).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

	_ = rootCmd.Execute()

	report := decodeDoctorReport(t, stdout.Bytes())
	check := statusByName(report, "gemini-memory-activation")
	if check.Status != "fail" {
		t.Fatalf("gemini-memory-activation status = %q, want fail", check.Status)
	}
	if !strings.Contains(check.Message, "invalid") {
		t.Fatalf("invalid gemini activation message must mention invalid: %q", check.Message)
	}
	if check.FixCommand != "" {
		t.Fatalf("FixCommand = %q, want empty for invalid state", check.FixCommand)
	}
}

func TestRootCLI_DoctorGeminiCoverage(t *testing.T) {
	t.Run("partial gemini config warns with autofix", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeLegacyGeminiProjectHookSettings(t, projectDir)

		rootCmd := newTestRootCLI(cli.WithStoreManagement(&storeManagementUsecaseStub{})).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "gemini-config")
		if check.Status != "warn" {
			t.Fatalf("gemini-config status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "prompt") || !strings.Contains(check.Message, "transcript") {
			t.Fatalf("gemini-config message = %q; want prompt/transcript gap", check.Message)
		}
		if !check.AutoFixAvailable {
			t.Fatalf("gemini-config AutoFixAvailable = false, want true")
		}
		if !strings.Contains(check.FixCommand, "doctor --fix --dry-run") {
			t.Fatalf("gemini-config FixCommand = %q, want doctor dry-run preview", check.FixCommand)
		}
	})

	t.Run("boundary only recent sessions warn when above threshold", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteGeminiProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: geminiCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "gemini-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("gemini-event-coverage status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "prompt/transcript") || !strings.Contains(check.Message, "67%") {
			t.Fatalf("gemini-event-coverage message = %q; want ratio evidence", check.Message)
		}
		if eventStub.listCriteria.Agent() != types.Agent("gemini") {
			t.Fatalf("List criteria agent = %q, want gemini", eventStub.listCriteria.Agent())
		}
		if wantWorkspace := types.Workspace(filepath.ToSlash(filepath.Clean(projectDir))); eventStub.listCriteria.Workspace() != wantWorkspace {
			t.Fatalf("List criteria workspace = %q, want %q", eventStub.listCriteria.Workspace(), wantWorkspace)
		}
		if eventStub.listCriteria.Limit() != 500 {
			t.Fatalf("List criteria limit = %d, want 500", eventStub.listCriteria.Limit())
		}
	})

	t.Run("coverage threshold flag can suppress expected warning", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteGeminiProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: geminiCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--coverage-threshold", "0.75", "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "gemini-event-coverage")
		if check.Status != "pass" {
			t.Fatalf("gemini-event-coverage status = %q, want pass (message=%q)", check.Status, check.Message)
		}
	})

	t.Run("audit only sessions still warn because prompt transcript coverage is missing", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteGeminiProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: geminiAuditOnlyCoverageEvents(3)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "gemini-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("gemini-event-coverage status = %q, want warn for audit-only sessions (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "prompt/transcript") || !strings.Contains(check.Message, "with_command=3") {
			t.Fatalf("gemini-event-coverage message = %q; want prompt/transcript gap and command evidence", check.Message)
		}
	})

	t.Run("small samples are reported as pass", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteGeminiProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: geminiCoverageEvents(2, 0)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "gemini-event-coverage")
		if check.Status != "pass" {
			t.Fatalf("gemini-event-coverage status = %q, want pass for small sample (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "minimum sample") {
			t.Fatalf("gemini-event-coverage message = %q; want minimum sample explanation", check.Message)
		}
	})

	t.Run("invalid threshold is rejected", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		rootCmd := newTestRootCLI(cli.WithStoreManagement(&storeManagementUsecaseStub{})).Command()
		rootCmd.SetOut(&bytes.Buffer{})
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "gemini", "--project-dir", projectDir, "--coverage-threshold", "1.5", "--json"})

		err := rootCmd.Execute()
		if err == nil {
			t.Fatalf("Execute() error = nil, want invalid threshold error")
		}
		if !strings.Contains(err.Error(), "--coverage-threshold") {
			t.Fatalf("Execute() error = %v, want --coverage-threshold", err)
		}
	})
}

func TestRootCLI_DoctorClaudeCoverage(t *testing.T) {
	t.Run("boundary only recent claude sessions warn in current workspace", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "claude-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("claude-event-coverage status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "prompt/transcript") || !strings.Contains(check.Message, "67%") {
			t.Fatalf("claude-event-coverage message = %q; want ratio evidence", check.Message)
		}
		if !strings.Contains(check.Hint, "hook cancellations") {
			t.Fatalf("claude-event-coverage hint = %q; want hook cancellation diagnostic hint", check.Hint)
		}
		if eventStub.listCriteria.Agent() != types.Agent("claude") {
			t.Fatalf("List criteria agent = %q, want claude", eventStub.listCriteria.Agent())
		}
		if wantWorkspace := types.Workspace(filepath.ToSlash(filepath.Clean(projectDir))); eventStub.listCriteria.Workspace() != wantWorkspace {
			t.Fatalf("List criteria workspace = %q, want %q", eventStub.listCriteria.Workspace(), wantWorkspace)
		}
	})

	t.Run("prompt only recent claude sessions warn about transcript gap", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeCompleteClaudeProjectHookSettings(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: claudePromptOnlyCoverageEvents(3)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "claude-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("claude-event-coverage status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Message, "100%") || !strings.Contains(check.Message, "with_prompt=3") || !strings.Contains(check.Message, "with_transcript=0") {
			t.Fatalf("claude-event-coverage message = %q; want prompt-only transcript gap evidence", check.Message)
		}
		if !strings.Contains(check.Hint, "hook cancellations") {
			t.Fatalf("claude-event-coverage hint = %q; want hook cancellation diagnostic hint", check.Hint)
		}
	})

	t.Run("plugin-managed hooks do not suggest writing project settings", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writePluginEnabledSettings(t, homeDir)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "claude-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("claude-event-coverage status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Hint, "plugin") {
			t.Fatalf("claude-event-coverage hint = %q; want plugin-managed diagnostic", check.Hint)
		}
		if strings.Contains(check.Hint, "first fix claude-config") || check.FixCommand != "" {
			t.Fatalf("claude-event-coverage remediation = hint %q fix %q; want no project-settings fix", check.Hint, check.FixCommand)
		}
	})

	t.Run("plugin-managed cached hook gaps suggest plugin update", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writePluginEnabledSettings(t, homeDir)
		writeClaudePluginCacheHooks(t, homeDir, `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'claude' 'start'"}]}
    ]
  }
}`)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		check := statusByName(report, "claude-event-coverage")
		if check.Status != "warn" {
			t.Fatalf("claude-event-coverage status = %q, want warn (message=%q)", check.Status, check.Message)
		}
		if !strings.Contains(check.Hint, "plugin-managed") || !strings.Contains(check.FixCommand, "claude plugin update traceary@traceary-plugins") {
			t.Fatalf("claude-event-coverage remediation = hint %q fix %q; want plugin update", check.Hint, check.FixCommand)
		}
		if strings.Contains(check.FixCommand, "traceary doctor") {
			t.Fatalf("claude-event-coverage FixCommand = %q; want no project settings fix", check.FixCommand)
		}
		claudeCfg := statusByName(report, "claude-config")
		if claudeCfg.AutoFixAvailable {
			t.Fatalf("claude-config AutoFixAvailable = true; plugin-managed remediation must not write project settings hooks")
		}
	})

	t.Run("plugin active with stale settings hooks does not suggest settings fix", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writePluginEnabledSettings(t, homeDir)
		writeClaudeProjectSessionOnlyHook(t, projectDir)
		writeClaudePluginCacheHooks(t, homeDir, `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'claude' 'start'"}]}
    ]
  }
}`)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(2, 1)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		configCheck := statusByName(report, "claude-config")
		if configCheck.Status != "warn" || !strings.Contains(configCheck.Message, "twice") {
			t.Fatalf("claude-config status/message = %q/%q; want double-registration warning", configCheck.Status, configCheck.Message)
		}
		coverage := statusByName(report, "claude-event-coverage")
		if coverage.Status != "warn" {
			t.Fatalf("claude-event-coverage status = %q, want warn (message=%q)", coverage.Status, coverage.Message)
		}
		if strings.Contains(coverage.FixCommand, "traceary doctor") {
			t.Fatalf("claude-event-coverage remediation = hint %q fix %q; want plugin/double-registration path, not settings fix", coverage.Hint, coverage.FixCommand)
		}
		if !strings.Contains(coverage.FixCommand, "claude plugin update traceary@traceary-plugins") {
			t.Fatalf("claude-event-coverage FixCommand = %q; want plugin update", coverage.FixCommand)
		}
	})

	t.Run("plugin-managed cached hook gaps warn before sample gate", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writePluginEnabledSettings(t, homeDir)
		writeClaudePluginCacheHooks(t, homeDir, `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'claude' 'start'"}]}
    ]
  }
}`)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(1, 0)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		claudeCfg := statusByName(report, "claude-config")
		if claudeCfg.Status != "warn" {
			t.Fatalf("claude-config status = %q, want warn (message=%q)", claudeCfg.Status, claudeCfg.Message)
		}
		if !strings.Contains(claudeCfg.Message, "installed plugin hook config") || !strings.Contains(claudeCfg.FixCommand, "claude plugin update traceary@traceary-plugins") {
			t.Fatalf("claude-config message/fix = %q / %q; want plugin cache remediation", claudeCfg.Message, claudeCfg.FixCommand)
		}
		coverage := statusByName(report, "claude-event-coverage")
		if coverage.Status != "pass" || !strings.Contains(coverage.Message, "not judged yet") {
			t.Fatalf("claude-event-coverage status/message = %q/%q; want sample gate pass while plugin config still warns", coverage.Status, coverage.Message)
		}
	})

	t.Run("settings-managed hook gaps warn before sample gate", func(t *testing.T) {
		homeDir := t.TempDir()
		projectDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)
		writeClaudeProjectSessionOnlyHook(t, projectDir)
		eventStub := &eventUsecaseStub{listEvents: claudeCoverageEvents(1, 0)}

		rootCmd := newTestRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(eventStub),
		).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		claudeCfg := statusByName(report, "claude-config")
		if claudeCfg.Status != "warn" {
			t.Fatalf("claude-config status = %q, want warn (message=%q)", claudeCfg.Status, claudeCfg.Message)
		}
		if !strings.Contains(claudeCfg.Message, "missing enrichment coverage") || !strings.Contains(claudeCfg.FixCommand, "--client claude") {
			t.Fatalf("claude-config message/fix = %q / %q; want static Claude enrichment remediation", claudeCfg.Message, claudeCfg.FixCommand)
		}
		coverage := statusByName(report, "claude-event-coverage")
		if coverage.Status != "pass" || !strings.Contains(coverage.Message, "not judged yet") {
			t.Fatalf("claude-event-coverage status/message = %q/%q; want sample gate pass while config still warns", coverage.Status, coverage.Message)
		}
	})
}

func TestRootCLI_DoctorStaleActiveSessions(t *testing.T) {
	projectDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	for _, count := range []int{0, 3} {
		initStub := &storeManagementUsecaseStub{staleResult: apptypes.CloseStaleSessionsResultOf(count)}
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "claude", "--project-dir", projectDir, "--json"})
		executeDoctorAllowWarnings(t, rootCmd)
		report := decodeDoctorReport(t, stdout.Bytes())
		for _, check := range report.Checks {
			if check.Name == "stale-active-sessions" {
				t.Fatal("obsolete lifecycle diagnostic remains")
			}
		}
		if len(initStub.staleCalls) != 0 {
			t.Fatal("doctor requested synthetic stale close")
		}
	}

}

func executeDoctorJSON(t *testing.T, args []string) (doctorReport, error) {
	t.Helper()
	rootCmd := newTestRootCLI(cli.WithStoreManagement(&storeManagementUsecaseStub{})).Command()
	stdout := &bytes.Buffer{}
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return decodeDoctorReport(t, stdout.Bytes()), err
}

func doctorErrExitCode(err error) int {
	if err == nil {
		return 0
	}
	if exitCoder, ok := err.(interface{ ExitCode() int }); ok {
		return exitCoder.ExitCode()
	}
	return -1
}

func assertDoctorSectionShape(t *testing.T, report doctorReport) {
	t.Helper()
	gotNames := make([]string, 0, len(report.Sections))
	for _, section := range report.Sections {
		gotNames = append(gotNames, section.Name)
		for _, check := range section.Checks {
			if check.Name == "" || check.Severity == "" || check.Message == "" {
				t.Fatalf("section %q contains incomplete check: %+v", section.Name, check)
			}
			switch check.Severity {
			case "PASS", "WARN", "FAIL":
			default:
				t.Fatalf("check %q severity = %q, want PASS/WARN/FAIL", check.Name, check.Severity)
			}
		}
	}
	wantNames := []string{"Environment", "Database", "Plugins", "Hooks"}
	if diff := cmp.Diff(wantNames, gotNames); diff != "" {
		t.Fatalf("section names mismatch (-want +got):\n%s", diff)
	}
}

func writeTracearyConfig(t *testing.T, homeDir, content string) {
	t.Helper()
	configDir := filepath.Join(homeDir, ".config", "traceary")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func writeClaudeHookSettings(t *testing.T, projectDir string) {
	t.Helper()
	settingsPath := filepath.Join(projectDir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "*",
        "hooks": [
          {
            "name": "traceary-session-start",
            "type": "command",
            "command": "'traceary' 'hook' 'session' 'claude' 'start'"
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "matcher": "*",
        "hooks": [
          {
            "name": "traceary-prompt",
            "type": "command",
            "command": "'traceary' 'hook' 'prompt' 'claude'"
          }
        ]
      }
    ],
    "Stop": [
      {
        "matcher": "*",
        "hooks": [
          {
            "name": "traceary-transcript",
            "type": "command",
            "command": "'traceary' 'hook' 'transcript' 'claude'"
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "name": "traceary-audit",
            "type": "command",
            "command": "'traceary' 'hook' 'audit' 'claude'"
          }
        ]
      }
    ],
    "PostToolUseFailure": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "name": "traceary-audit",
            "type": "command",
            "command": "'traceary' 'hook' 'audit' 'claude'"
          }
        ]
      }
    ]
  }
}
`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func writeClaudeProjectSessionOnlyHook(t *testing.T, projectDir string) {
	t.Helper()
	settingsPath := filepath.Join(projectDir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	content := `{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "'traceary' 'hook' 'session' 'claude' 'start'"
          }
        ]
      }
    ]
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func writeCompleteClaudeProjectHookSettings(t *testing.T, projectDir string) {
	t.Helper()
	settingsPath := filepath.Join(projectDir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	content := `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'claude' 'start'"}]}
    ],
    "SessionEnd": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-end", "type": "command", "command": "'traceary' 'hook' 'session' 'claude' 'end'"}]}
    ],
    "UserPromptSubmit": [
      {"matcher": "*", "hooks": [{"name": "traceary-prompt", "type": "command", "command": "'traceary' 'hook' 'prompt' 'claude'"}]}
    ],
    "Stop": [
      {"matcher": "*", "hooks": [{"name": "traceary-transcript", "type": "command", "command": "'traceary' 'hook' 'transcript' 'claude'"}]}
    ],
    "PostToolUse": [
      {"matcher": "Bash", "hooks": [{"name": "traceary-audit", "type": "command", "command": "'traceary' 'hook' 'audit' 'claude'"}]}
    ],
    "PostToolUseFailure": [
      {"matcher": "Bash", "hooks": [{"name": "traceary-audit", "type": "command", "command": "'traceary' 'hook' 'audit' 'claude'"}]}
    ],
    "PreCompact": [
      {"matcher": "*", "hooks": [{"name": "traceary-compact-pre-compact", "type": "command", "command": "'traceary' 'hook' 'compact' 'claude' 'pre-compact'"}]}
    ]
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(claude settings) error = %v", err)
	}
}

func writeClaudePluginCacheHooks(t *testing.T, homeDir, content string) {
	t.Helper()
	cacheDir := writeClaudePluginCacheVersionDir(t, homeDir)
	hooksPath := filepath.Join(cacheDir, "hooks", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(hooksPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(plugin cache hooks) error = %v", err)
	}
}

func writeClaudePluginCacheVersionDir(t *testing.T, homeDir string) string {
	t.Helper()
	cacheDir := filepath.Join(homeDir, ".claude", "plugins", "cache", "traceary-plugins", "traceary", "0.20.1")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(plugin cache version) error = %v", err)
	}
	return cacheDir
}

func writeClaudePluginMarketplaceHooks(t *testing.T, homeDir, content string) {
	t.Helper()
	hooksPath := filepath.Join(homeDir, ".claude", "plugins", "marketplaces", "traceary-plugins", "integrations", "claude-plugin", "hooks", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o755); err != nil {
		t.Fatalf("MkdirAll(plugin marketplace hooks) error = %v", err)
	}
	if err := os.WriteFile(hooksPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(plugin marketplace hooks) error = %v", err)
	}
}

func writeLegacyGeminiProjectHookSettings(t *testing.T, projectDir string) {
	t.Helper()
	settingsPath := filepath.Join(projectDir, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	content := `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'gemini' 'start'"}]}
    ],
    "SessionEnd": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-end", "type": "command", "command": "'traceary' 'hook' 'session' 'gemini' 'end'"}]}
    ],
    "AfterTool": [
      {"matcher": "run_shell_command", "hooks": [{"name": "traceary-audit", "type": "command", "command": "'traceary' 'hook' 'audit' 'gemini'"}]}
    ]
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(gemini legacy settings) error = %v", err)
	}
}

func writeCompleteGeminiProjectHookSettings(t *testing.T, projectDir string) {
	t.Helper()
	settingsPath := filepath.Join(projectDir, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	content := `{
  "hooks": {
    "SessionStart": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-start", "type": "command", "command": "'traceary' 'hook' 'session' 'gemini' 'start'"}]}
    ],
    "SessionEnd": [
      {"matcher": "*", "hooks": [{"name": "traceary-session-end", "type": "command", "command": "'traceary' 'hook' 'session' 'gemini' 'end'"}]}
    ],
    "BeforeAgent": [
      {"matcher": "*", "hooks": [{"name": "traceary-prompt", "type": "command", "command": "'traceary' 'hook' 'prompt' 'gemini'"}]}
    ],
    "AfterAgent": [
      {"matcher": "*", "hooks": [{"name": "traceary-transcript", "type": "command", "command": "'traceary' 'hook' 'transcript' 'gemini'"}]}
    ],
    "AfterTool": [
      {"matcher": "run_shell_command", "hooks": [{"name": "traceary-audit", "type": "command", "command": "'traceary' 'hook' 'audit' 'gemini'"}]}
    ],
    "PreCompress": [
      {"matcher": "*", "hooks": [{"name": "traceary-pre-compress", "type": "command", "command": "'traceary' 'hook' 'compact' 'gemini' 'pre-compact'"}]}
    ]
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(gemini settings) error = %v", err)
	}
}

func geminiCoverageEvents(boundaryOnly, enriched int) []*model.Event {
	return clientCoverageEvents(types.Agent("gemini"), boundaryOnly, enriched)
}

func claudeCoverageEvents(boundaryOnly, enriched int) []*model.Event {
	return clientCoverageEvents(types.Agent("claude"), boundaryOnly, enriched)
}

func claudePromptOnlyCoverageEvents(count int) []*model.Event {
	events := make([]*model.Event, 0, count*2)
	createdAt := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	for i := 0; i < count; i++ {
		sessionID := fmt.Sprintf("prompt-only-%d", i)
		events = append(events,
			model.EventOf(
				types.EventID(fmt.Sprintf("prompt-only-%d-start", i)),
				types.EventKindSessionStarted,
				types.Client("hook"),
				types.Agent("claude"),
				types.SessionID(sessionID),
				types.Workspace("duck8823/traceary"),
				"body",
				createdAt,
			),
			model.EventOf(
				types.EventID(fmt.Sprintf("prompt-only-%d-prompt", i)),
				types.EventKindPrompt,
				types.Client("hook"),
				types.Agent("claude"),
				types.SessionID(sessionID),
				types.Workspace("duck8823/traceary"),
				"body",
				createdAt,
			),
		)
	}
	return events
}

func clientCoverageEvents(agent types.Agent, boundaryOnly, enriched int) []*model.Event {
	events := make([]*model.Event, 0, boundaryOnly*2+enriched*3)
	createdAt := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	appendEvent := func(id string, kind types.EventKind, sessionID string) {
		events = append(events, model.EventOf(
			types.EventID(id),
			kind,
			types.Client("hook"),
			agent,
			types.SessionID(sessionID),
			types.Workspace("duck8823/traceary"),
			"body",
			createdAt,
		))
	}
	for i := 0; i < boundaryOnly; i++ {
		sessionID := fmt.Sprintf("boundary-%d", i)
		appendEvent(fmt.Sprintf("boundary-%d-start", i), types.EventKindSessionStarted, sessionID)
		appendEvent(fmt.Sprintf("boundary-%d-end", i), types.EventKindSessionEnded, sessionID)
	}
	for i := 0; i < enriched; i++ {
		sessionID := fmt.Sprintf("enriched-%d", i)
		appendEvent(fmt.Sprintf("enriched-%d-start", i), types.EventKindSessionStarted, sessionID)
		appendEvent(fmt.Sprintf("enriched-%d-prompt", i), types.EventKindPrompt, sessionID)
		appendEvent(fmt.Sprintf("enriched-%d-transcript", i), types.EventKindTranscript, sessionID)
	}
	return events
}

func geminiAuditOnlyCoverageEvents(count int) []*model.Event {
	events := make([]*model.Event, 0, count*2)
	createdAt := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	for i := 0; i < count; i++ {
		sessionID := fmt.Sprintf("audit-only-%d", i)
		events = append(events,
			model.EventOf(
				types.EventID(fmt.Sprintf("audit-only-%d-start", i)),
				types.EventKindSessionStarted,
				types.Client("hook"),
				types.Agent("gemini"),
				types.SessionID(sessionID),
				types.Workspace("duck8823/traceary"),
				"body",
				createdAt,
			),
			model.EventOf(
				types.EventID(fmt.Sprintf("audit-only-%d-command", i)),
				types.EventKindCommandExecuted,
				types.Client("hook"),
				types.Agent("gemini"),
				types.SessionID(sessionID),
				types.Workspace("duck8823/traceary"),
				"body",
				createdAt,
			),
		)
	}
	return events
}

func setTracearyPathToCurrentExecutable(t *testing.T) {
	t.Helper()
	current, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "traceary")
	if err := os.Symlink(current, link); err != nil {
		if err := os.WriteFile(link, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("failed to create traceary test executable: %v", err)
		}
	}
	t.Setenv("PATH", dir)
}

func assertDoctorCheckNamesUnique(t *testing.T, report doctorReport) {
	t.Helper()
	seen := make(map[string]int, len(report.Checks))
	for _, check := range report.Checks {
		if check.Name == "" {
			t.Fatal("doctor check has empty name")
		}
		seen[check.Name]++
	}
	var dupes []string
	for name, count := range seen {
		if count > 1 {
			dupes = append(dupes, name)
		}
	}
	if len(dupes) > 0 {
		t.Fatalf("duplicate doctor check names %v", dupes)
	}
}

func decodeDoctorReport(t *testing.T, data []byte) doctorReport {
	t.Helper()

	var report doctorReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	return report
}

func TestRootCLI_DoctorAntigravity(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")
	projectDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	cli.SetUserHomeDirFunc(func() (string, error) { return homeDir, nil })
	t.Cleanup(cli.ResetUserHomeDirFunc)

	// Ensure antigravity is not resolvable on PATH so the detector uses
	// bundle-path probing only (injected via package-level execLookPathFunc
	// through the production inspectAntigravityCapability path).
	t.Setenv("PATH", t.TempDir())

	initStub := &storeManagementUsecaseStub{}

	t.Run("doctor --client antigravity reports capability check and correct clients", func(t *testing.T) {
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "antigravity", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())

		if diff := cmp.Diff([]string{"antigravity"}, report.Clients); diff != "" {
			t.Fatalf("report.Clients mismatch (-want +got):\n%s", diff)
		}

		checkNames := make([]string, 0, len(report.Checks))
		for _, check := range report.Checks {
			checkNames = append(checkNames, check.Name)
		}

		// Must include the capability check.
		foundCapability := false
		var captureLevels doctorCheck
		for _, name := range checkNames {
			if name == "antigravity-capability" {
				foundCapability = true
			}
		}
		for _, check := range report.Checks {
			if check.Name == "antigravity-capture-levels" {
				captureLevels = check
			}
		}
		if !foundCapability {
			t.Fatalf("antigravity-capability check not found in report; checks: %v", checkNames)
		}
		if captureLevels.Name == "" {
			t.Fatalf("antigravity-capture-levels check not found in report; checks: %v", checkNames)
		}
		if captureLevels.Status != "pass" {
			t.Fatalf("antigravity-capture-levels status = %q, want pass", captureLevels.Status)
		}
		for _, want := range []string{"start_supported", "tool_audit_supported", "final_turn_supported", "agy --print", "antigravity-event-coverage"} {
			if !strings.Contains(captureLevels.Message, want) {
				t.Fatalf("antigravity-capture-levels message missing %q: %q", want, captureLevels.Message)
			}
		}

		// Must NOT include hook-config or coverage checks for OTHER clients.
		// The Antigravity route checks (antigravity-hooks-workspace /
		// antigravity-hooks-user / antigravity-cli-plugin / antigravity-hooks)
		// are expected instead (v0.21.4).
		forbidden := []string{"claude-config", "codex-config", "gemini-config"}
		for _, name := range checkNames {
			for _, f := range forbidden {
				if name == f {
					t.Fatalf("unexpected check %q found in antigravity doctor report; checks: %v", name, checkNames)
				}
			}
		}

		// The capability check is pass when an Antigravity install is detected
		// (the supported hooks/plugin contract) and warn otherwise; both are
		// valid depending on the test environment.
		for _, check := range report.Checks {
			if check.Name == "antigravity-capability" {
				if check.Status != "warn" && check.Status != "pass" {
					t.Fatalf("antigravity-capability status = %q, want warn or pass", check.Status)
				}
			}
		}
	})

	t.Run("doctor default clients unchanged by antigravity addition", func(t *testing.T) {
		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		if diff := cmp.Diff([]string{"claude", "codex", "gemini"}, report.Clients); diff != "" {
			t.Fatalf("default clients mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("not_installed path warns with non-empty capability message", func(t *testing.T) {
		// PATH is cleared (so no agy/antigravity CLI resolves) and the bundle
		// probe is forced to report "missing" so this subtest deterministically
		// exercises the not_installed path regardless of whether the host
		// machine actually has Antigravity installed.
		// The pure detector state assertions live in the internal unit tests;
		// this E2E subtest only validates the overall warn shape and message presence.
		cli.SetAntigravityBundleExistsFunc(func(string) bool { return false })
		t.Cleanup(cli.ResetAntigravityBundleExistsFunc)

		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "antigravity", "--project-dir", projectDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		for _, check := range report.Checks {
			if check.Name != "antigravity-capability" {
				continue
			}
			if check.Status != "warn" {
				t.Fatalf("antigravity-capability status = %q, want warn", check.Status)
			}
			if check.Message == "" {
				t.Fatalf("antigravity-capability message is empty")
			}
		}
	})

	t.Run("no route installed warns once via the antigravity-hooks summary", func(t *testing.T) {
		// Fresh home with no user-level hooks file and a project dir with no
		// workspace .agents/hooks.json, so every route is absent.
		freshHome := t.TempDir()
		cli.SetUserHomeDirFunc(func() (string, error) { return freshHome, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "antigravity", "--project-dir", t.TempDir(), "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		byName := indexDoctorChecks(report.Checks)

		if got := byName["antigravity-hooks-workspace"].Status; got != "skip" {
			t.Fatalf("workspace route status = %q, want skip (absent route must not warn)", got)
		}
		if got := byName["antigravity-hooks-user"].Status; got != "skip" {
			t.Fatalf("user route status = %q, want skip", got)
		}
		summary, ok := byName["antigravity-hooks"]
		if !ok {
			t.Fatalf("antigravity-hooks summary check missing; checks: %v", report.Checks)
		}
		if summary.Status != "warn" {
			t.Fatalf("summary status = %q, want warn", summary.Status)
		}
		if !strings.Contains(summary.Message, "no supported Antigravity hook route") {
			t.Fatalf("summary message missing actionable text: %q", summary.Message)
		}
	})

	t.Run("healthy user-level route makes workspace optional (no warn)", func(t *testing.T) {
		// A healthy user-level ~/.gemini/config/hooks.json with no workspace
		// file must NOT warn about the missing workspace route — this is the
		// regression #1236 fixes.
		freshHome := t.TempDir()
		cli.SetUserHomeDirFunc(func() (string, error) { return freshHome, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		userHooks := filepath.Join(freshHome, ".gemini", "config", "hooks.json")
		if err := os.MkdirAll(filepath.Dir(userHooks), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		const healthyUserHooks = `{
  "traceary": {
    "PreInvocation": [
      {"type": "command", "command": "'traceary' 'hook' 'antigravity' 'pre-invocation'", "timeout": 10}
    ]
  }
}`
		if err := os.WriteFile(userHooks, []byte(healthyUserHooks), 0o600); err != nil {
			t.Fatalf("write user hooks: %v", err)
		}

		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "antigravity", "--project-dir", t.TempDir(), "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		byName := indexDoctorChecks(report.Checks)

		if got := byName["antigravity-hooks-user"].Status; got != "pass" {
			t.Fatalf("user route status = %q, want pass", got)
		}
		if got := byName["antigravity-hooks-workspace"].Status; got != "skip" {
			t.Fatalf("workspace route status = %q, want skip (must not warn when user route healthy)", got)
		}
		summary := byName["antigravity-hooks"]
		if summary.Status != "pass" {
			t.Fatalf("summary status = %q, want pass; message: %q", summary.Status, summary.Message)
		}
		if !strings.Contains(summary.Message, "optional") {
			t.Fatalf("summary should note workspace hooks are optional: %q", summary.Message)
		}
	})

	t.Run("invalid workspace route fails the summary even with a healthy user route", func(t *testing.T) {
		// Safe semantics: a malformed workspace .agents/hooks.json is rejected
		// by Antigravity regardless of the healthy user-level route, so the
		// aggregate antigravity-hooks summary must FAIL rather than be masked
		// by the healthy sibling.
		freshHome := t.TempDir()
		cli.SetUserHomeDirFunc(func() (string, error) { return freshHome, nil })
		t.Cleanup(cli.ResetUserHomeDirFunc)

		userHooks := filepath.Join(freshHome, ".gemini", "config", "hooks.json")
		if err := os.MkdirAll(filepath.Dir(userHooks), 0o755); err != nil {
			t.Fatalf("mkdir user hooks: %v", err)
		}
		const healthyUserHooks = `{
  "traceary": {
    "PreInvocation": [
      {"type": "command", "command": "'traceary' 'hook' 'antigravity' 'pre-invocation'", "timeout": 10}
    ]
  }
}`
		if err := os.WriteFile(userHooks, []byte(healthyUserHooks), 0o600); err != nil {
			t.Fatalf("write user hooks: %v", err)
		}

		workspaceDir := t.TempDir()
		workspaceHooks := filepath.Join(workspaceDir, ".agents", "hooks.json")
		if err := os.MkdirAll(filepath.Dir(workspaceHooks), 0o755); err != nil {
			t.Fatalf("mkdir workspace hooks: %v", err)
		}
		// Not a JSON object — Antigravity will reject it.
		if err := os.WriteFile(workspaceHooks, []byte(`["not", "an", "object"]`), 0o600); err != nil {
			t.Fatalf("write workspace hooks: %v", err)
		}

		rootCmd := newTestRootCLI(cli.WithStoreManagement(initStub)).Command()
		stdout := &bytes.Buffer{}
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"doctor", "--client", "antigravity", "--project-dir", workspaceDir, "--json"})

		executeDoctorAllowWarnings(t, rootCmd)

		report := decodeDoctorReport(t, stdout.Bytes())
		byName := indexDoctorChecks(report.Checks)

		if got := byName["antigravity-hooks-user"].Status; got != "pass" {
			t.Fatalf("user route status = %q, want pass", got)
		}
		if got := byName["antigravity-hooks-workspace"].Status; got != "fail" {
			t.Fatalf("workspace route status = %q, want fail (malformed config)", got)
		}
		summary := byName["antigravity-hooks"]
		if summary.Status != "fail" {
			t.Fatalf("summary status = %q, want fail; message: %q", summary.Status, summary.Message)
		}
		if !strings.Contains(summary.Message, "invalid") {
			t.Fatalf("summary should explain the invalid route: %q", summary.Message)
		}
	})
}

func indexDoctorChecks(checks []doctorCheck) map[string]doctorCheck {
	byName := make(map[string]doctorCheck, len(checks))
	for _, check := range checks {
		byName[check.Name] = check
	}
	return byName
}

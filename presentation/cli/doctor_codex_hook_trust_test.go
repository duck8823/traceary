package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/infrastructure/filesystem"
)

var testCodexManagedKeyExtractor = filesystem.NewHooksInspector().ExtractManagedKeyFromEntry

func TestProbeCodexPluginHookTrustUsesHooksList(t *testing.T) {
	binDir := t.TempDir()
	codexPath := filepath.Join(binDir, "codex")
	script := `#!/usr/bin/python3
import json
import sys

initialize = json.loads(sys.stdin.readline())
assert initialize["id"] == 0
assert initialize["method"] == "initialize"
print(json.dumps({"id": 0, "result": {"userAgent": "synthetic"}}), flush=True)

hooks_list = json.loads(sys.stdin.readline())
assert hooks_list["id"] == 1
assert hooks_list["method"] == "hooks/list"
assert hooks_list["params"]["cwds"] == ["/tmp/project"]
commands = [
    "'traceary' 'hook' 'session' 'codex' 'start'",
    "'traceary' 'hook' 'subagent-start' 'codex'",
    "'traceary' 'hook' 'subagent-stop' 'codex'",
    "'traceary' 'hook' 'compact' 'codex' 'pre-compact'",
    "'traceary' 'hook' 'compact' 'codex' 'post-compact'",
    "'traceary' 'hook' 'prompt' 'codex'",
    "'traceary' 'hook' 'usage' 'codex'",
    "'traceary' 'hook' 'transcript' 'codex'",
    "'traceary' 'hook' 'session' 'codex' 'stop'",
    "'traceary' 'hook' 'audit' 'codex'",
    "'traceary' 'hook' 'passive' 'codex' 'session_end'",
    "'traceary' 'hook' 'passive' 'codex' 'interrupt'",
]
print(json.dumps({"id": 1, "result": {"data": [{
    "cwd": "/tmp/project",
    "hooks": [{"pluginId": "traceary@market", "enabled": True, "trustStatus": "trusted", "command": command} for command in commands],
    "warnings": [],
    "errors": []
}]}}), flush=True)
`
	if err := os.WriteFile(codexPath, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	t.Setenv("PATH", binDir)

	got := probeCodexPluginHookTrust(context.Background(), "/tmp/project", "traceary@market", testCodexManagedKeyExtractor)
	if got.Status != codexPluginHookTrustTrusted || got.HookCount != expectedCodexPluginHookCount() {
		t.Fatalf("probeCodexPluginHookTrust() = %+v, want trusted hook", got)
	}
}

func TestJSONRPCErrorPresent(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "absent", raw: "", want: false},
		{name: "null", raw: "null", want: false},
		{name: "error object", raw: `{"code":-32600}`, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := jsonRPCErrorPresent(json.RawMessage(tt.raw)); got != tt.want {
				t.Fatalf("jsonRPCErrorPresent(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestClassifyCodexPluginHookTrust(t *testing.T) {
	tests := []struct {
		name       string
		hooksJSON  string
		wantStatus codexPluginHookTrustStatus
		wantCount  int
	}{
		{
			name:       "all current hooks trusted",
			hooksJSON:  trustedCodexHooksJSON(t, "traceary@market", expectedCodexPluginHookCount()),
			wantStatus: codexPluginHookTrustTrusted,
			wantCount:  expectedCodexPluginHookCount(),
		},
		{
			name:       "trusted obsolete hook set is incomplete",
			hooksJSON:  trustedCodexHooksJSON(t, "traceary@market", expectedCodexPluginHookCount()-1),
			wantStatus: codexPluginHookTrustIncomplete,
			wantCount:  expectedCodexPluginHookCount() - 1,
		},
		{
			name:       "unexpected extra trusted hook is incomplete",
			hooksJSON:  trustedCodexHooksJSON(t, "traceary@market", expectedCodexPluginHookCount()+1),
			wantStatus: codexPluginHookTrustIncomplete,
			wantCount:  expectedCodexPluginHookCount() + 1,
		},
		{
			name:       "untrusted hook",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"untrusted"}]}]}`,
			wantStatus: codexPluginHookTrustUntrusted,
			wantCount:  1,
		},
		{
			name:       "modified hook takes precedence over untrusted",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"untrusted"},{"pluginId":"traceary@market","enabled":true,"trustStatus":"modified"}]}]}`,
			wantStatus: codexPluginHookTrustModified,
			wantCount:  2,
		},
		{
			name:       "disabled hook takes precedence",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"modified"},{"pluginId":"traceary@market","enabled":false,"trustStatus":"trusted"}]}]}`,
			wantStatus: codexPluginHookTrustDisabled,
			wantCount:  2,
		},
		{
			name:       "no plugin hook metadata is undetectable",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"other@market","enabled":true,"trustStatus":"trusted"}]}]}`,
			wantStatus: codexPluginHookTrustUndetectable,
			wantCount:  0,
		},
		{
			name:       "unknown trust status is undetectable",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"future"}]}]}`,
			wantStatus: codexPluginHookTrustUndetectable,
			wantCount:  1,
		},
		{
			name:       "partial load warning prevents trusted result",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"trusted"}],"warnings":["synthetic warning"]}]}`,
			wantStatus: codexPluginHookTrustUndetectable,
			wantCount:  0,
		},
		{
			name:       "partial load error prevents trusted result",
			hooksJSON:  `{"data":[{"hooks":[{"pluginId":"traceary@market","enabled":true,"trustStatus":"trusted"}],"errors":[{"path":"/tmp/plugin/hooks.json","message":"synthetic error"}]}]}`,
			wantStatus: codexPluginHookTrustUndetectable,
			wantCount:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response codexHooksListResponse
			if err := json.Unmarshal([]byte(tt.hooksJSON), &response); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			got := classifyCodexPluginHookTrust("traceary@market", response, testCodexManagedKeyExtractor)
			if got.Status != tt.wantStatus || got.HookCount != tt.wantCount {
				t.Fatalf("classifyCodexPluginHookTrust() = status %q count %d, want status %q count %d", got.Status, got.HookCount, tt.wantStatus, tt.wantCount)
			}
		})
	}
}

// TestClassifyCodexPluginHookTrust_NamesExtraCommand covers the case that
// motivated this diagnostic: Codex still trusts a command from a previous
// package generation (here, an old `traceary-compact.sh` phase name no
// package generation ships anymore) alongside every currently-expected
// command. Doctor should name the surplus command, not just report a count
// mismatch.
func TestClassifyCodexPluginHookTrust_NamesExtraCommand(t *testing.T) {
	response := codexHooksListResponse{}
	response.Data = append(response.Data, struct {
		Hooks    []codexHookListMetadata `json:"hooks"`
		Warnings []string                `json:"warnings"`
		Errors   []codexHookErrorInfo    `json:"errors"`
	}{Hooks: currentCodexHooks(t, "traceary@market")})
	response.Data[0].Hooks = append(response.Data[0].Hooks, codexHookListMetadata{
		PluginID:   "traceary@market",
		Enabled:    true,
		TrustState: "trusted",
		Command:    "TRACEARY_BIN='traceary' bash '/scripts/traceary-compact.sh' 'codex' 'legacy-phase'",
	})

	got := classifyCodexPluginHookTrust("traceary@market", response, testCodexManagedKeyExtractor)

	if got.Status != codexPluginHookTrustIncomplete {
		t.Fatalf("Status = %q, want %q", got.Status, codexPluginHookTrustIncomplete)
	}
	want := []string{"traceary-compact.sh:codex:legacy-phase"}
	if diff := cmpDiffStrings(got.ExtraCommands, want); diff != "" {
		t.Fatalf("ExtraCommands mismatch (-got +want):\n%s", diff)
	}
	if len(got.MissingCommands) != 0 {
		t.Fatalf("MissingCommands = %v, want empty", got.MissingCommands)
	}
}

// TestClassifyCodexPluginHookTrust_NamesMissingCommand covers an obsolete
// hook set (fewer commands than the package expects) naming which specific
// expected command is absent, not just the count.
func TestClassifyCodexPluginHookTrust_NamesMissingCommand(t *testing.T) {
	hooks := currentCodexHooks(t, "traceary@market")
	var withoutUsage []codexHookListMetadata
	for _, hook := range hooks {
		if strings.Contains(hook.Command, "'usage'") {
			continue
		}
		withoutUsage = append(withoutUsage, hook)
	}
	response := codexHooksListResponse{}
	response.Data = append(response.Data, struct {
		Hooks    []codexHookListMetadata `json:"hooks"`
		Warnings []string                `json:"warnings"`
		Errors   []codexHookErrorInfo    `json:"errors"`
	}{Hooks: withoutUsage})

	got := classifyCodexPluginHookTrust("traceary@market", response, testCodexManagedKeyExtractor)

	if got.Status != codexPluginHookTrustIncomplete {
		t.Fatalf("Status = %q, want %q", got.Status, codexPluginHookTrustIncomplete)
	}
	want := []string{"traceary-usage.sh:codex"}
	if diff := cmpDiffStrings(got.MissingCommands, want); diff != "" {
		t.Fatalf("MissingCommands mismatch (-got +want):\n%s", diff)
	}
	if len(got.ExtraCommands) != 0 {
		t.Fatalf("ExtraCommands = %v, want empty", got.ExtraCommands)
	}
}

// TestClassifyCodexPluginHookTrust_RequiresUsageInCurrentContract ensures an
// equally sized stale route cannot pass by replacing the current usage hook
// with another trusted command. Install ownership must use this same complete
// effective-contract evidence as doctor.
func TestClassifyCodexPluginHookTrust_RequiresUsageInCurrentContract(t *testing.T) {
	hooks := currentCodexHooks(t, "traceary@market")
	for i := range hooks {
		if strings.Contains(hooks[i].Command, "'usage'") {
			hooks[i].Command = "'traceary' 'hook' 'compact' 'codex' 'legacy-phase'"
		}
	}
	response := codexHooksListResponse{}
	response.Data = append(response.Data, struct {
		Hooks    []codexHookListMetadata `json:"hooks"`
		Warnings []string                `json:"warnings"`
		Errors   []codexHookErrorInfo    `json:"errors"`
	}{Hooks: hooks})

	got := classifyCodexPluginHookTrust("traceary@market", response, testCodexManagedKeyExtractor)
	if got.Status != codexPluginHookTrustIncomplete {
		t.Fatalf("Status = %q, want %q", got.Status, codexPluginHookTrustIncomplete)
	}
	if diff := cmpDiffStrings(got.MissingCommands, []string{"traceary-usage.sh:codex"}); diff != "" {
		t.Fatalf("MissingCommands mismatch (-got +want):\n%s", diff)
	}
}

// currentCodexHooks builds one enabled+trusted codexHookListMetadata entry
// per command in the shipped plugins/traceary/hooks.json, which is the same
// command text Codex's hooks/list reports. Reading the package keeps these
// tests from drifting away from what is actually installed.
func currentCodexHooks(t *testing.T, pluginKey string) []codexHookListMetadata {
	t.Helper()
	var hooks []codexHookListMetadata
	for _, commands := range packagedCodexHookCommands(t) {
		for _, command := range commands {
			hooks = append(hooks, codexHookListMetadata{
				PluginID:   pluginKey,
				Enabled:    true,
				TrustState: "trusted",
				Command:    command,
			})
		}
	}
	return hooks
}

// packagedCodexHookCommands returns the command strings in the shipped Codex
// plugin package, grouped by event.
func packagedCodexHookCommands(t *testing.T) map[string][]string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "..", "plugins", "traceary", "hooks.json"))
	if err != nil {
		t.Fatalf("ReadFile(packaged Codex hooks) error = %v", err)
	}
	var document struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(content, &document); err != nil {
		t.Fatalf("Unmarshal(packaged Codex hooks) error = %v", err)
	}
	commands := make(map[string][]string, len(document.Hooks))
	for event, entries := range document.Hooks {
		for _, entry := range entries {
			for _, hook := range entry.Hooks {
				commands[event] = append(commands[event], hook.Command)
			}
		}
	}
	return commands
}

// TestCodexManagedEventKeys_MatchPackagedHooks fails when a hook is added to
// or removed from the Codex plugin package without updating doctor.
func TestCodexManagedEventKeys_MatchPackagedHooks(t *testing.T) {
	packaged := map[string][]string{}
	packagedEvents := []string{}
	for event, commands := range packagedCodexHookCommands(t) {
		packagedEvents = append(packagedEvents, event)
		for _, command := range commands {
			key := testCodexManagedKeyExtractor("", command)
			if key == "" {
				t.Errorf("%s command %q is not recognized as Traceary-managed", event, command)
			}
			packaged[event] = append(packaged[event], key)
		}
	}
	if diff := cmp.Diff(packaged, codexManagedEventKeys); diff != "" {
		t.Errorf("codexManagedEventKeys mismatch (-packaged +doctor):\n%s", diff)
	}
	managedEvents := append([]string(nil), codexManagedEvents...)
	sort.Strings(packagedEvents)
	sort.Strings(managedEvents)
	if diff := cmp.Diff(packagedEvents, managedEvents); diff != "" {
		t.Errorf("codexManagedEvents mismatch (-packaged +doctor):\n%s", diff)
	}
}

func cmpDiffStrings(got, want []string) string {
	sortedGot := append([]string(nil), got...)
	sortedWant := append([]string(nil), want...)
	sort.Strings(sortedGot)
	sort.Strings(sortedWant)
	if len(sortedGot) != len(sortedWant) {
		return fmt.Sprintf("got %v, want %v", sortedGot, sortedWant)
	}
	for i := range sortedGot {
		if sortedGot[i] != sortedWant[i] {
			return fmt.Sprintf("got %v, want %v", sortedGot, sortedWant)
		}
	}
	return ""
}

// TestCodexPluginHookTrustCheck_NamesCommandDiff verifies the incomplete
// message names the specific extra/missing commands (issue 1975) rather than
// only reporting a bare count mismatch.
func TestCodexPluginHookTrustCheck_NamesCommandDiff(t *testing.T) {
	check := codexPluginHookTrustCheck(codexPluginHookTrustResult{
		PluginKey:       "traceary@market",
		Status:          codexPluginHookTrustIncomplete,
		HookCount:       11,
		ExtraCommands:   []string{"traceary-compact.sh:codex:legacy-phase"},
		MissingCommands: nil,
	})
	if !strings.Contains(check.Message, "extra: traceary-compact.sh:codex:legacy-phase") {
		t.Fatalf("Message = %q, want it to name the extra command", check.Message)
	}
}

// TestCodexPluginHookTrustCheck_IncompleteHintUsesHooksReview keeps the
// recovery hint on `/hooks`; Codex CLI has no `codex plugins refresh`.
func TestCodexPluginHookTrustCheck_IncompleteHintUsesHooksReview(t *testing.T) {
	check := codexPluginHookTrustCheck(codexPluginHookTrustResult{
		PluginKey: "traceary@market", Status: codexPluginHookTrustIncomplete,
	})
	if !strings.Contains(check.Hint, "`/hooks`") {
		t.Errorf("Hint = %q, want it to point at /hooks", check.Hint)
	}
	if strings.Contains(check.Hint, "codex plugins") {
		t.Errorf("Hint = %q, must not recommend a nonexistent Codex subcommand", check.Hint)
	}
}

func TestCodexPluginHookTrustCheck(t *testing.T) {
	tests := []struct {
		name        string
		status      codexPluginHookTrustStatus
		wantDoctor  string
		wantMessage string
		wantFix     string
	}{
		{name: "trusted", status: codexPluginHookTrustTrusted, wantDoctor: doctorStatusPass, wantMessage: "enabled and trusted"},
		{name: "incomplete", status: codexPluginHookTrustIncomplete, wantDoctor: doctorStatusWarn, wantMessage: "incomplete", wantFix: "codex"},
		{name: "untrusted", status: codexPluginHookTrustUntrusted, wantDoctor: doctorStatusWarn, wantMessage: "untrusted", wantFix: "codex"},
		{name: "modified", status: codexPluginHookTrustModified, wantDoctor: doctorStatusWarn, wantMessage: "modified", wantFix: "codex"},
		{name: "disabled", status: codexPluginHookTrustDisabled, wantDoctor: doctorStatusWarn, wantMessage: "disabled", wantFix: "codex"},
		{name: "undetectable", status: codexPluginHookTrustUndetectable, wantDoctor: doctorStatusWarn, wantMessage: "not a pass", wantFix: "codex"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := codexPluginHookTrustCheck(codexPluginHookTrustResult{
				PluginKey: "traceary@market", Status: tt.status, HookCount: 5, Reason: "synthetic probe result",
			})
			if check.Status != tt.wantDoctor {
				t.Fatalf("Status = %q, want %q", check.Status, tt.wantDoctor)
			}
			if !strings.Contains(check.Message, tt.wantMessage) {
				t.Fatalf("Message = %q, want substring %q", check.Message, tt.wantMessage)
			}
			if check.FixCommand != tt.wantFix {
				t.Fatalf("FixCommand = %q, want %q", check.FixCommand, tt.wantFix)
			}
		})
	}
}

func trustedCodexHooksJSON(t *testing.T, pluginKey string, count int) string {
	t.Helper()
	hooks := currentCodexHooks(t, pluginKey)
	if count < len(hooks) {
		hooks = hooks[:count]
	}
	for len(hooks) < count {
		hooks = append(hooks, codexHookListMetadata{
			PluginID: pluginKey, Enabled: true, TrustState: "trusted",
			Command: "'traceary' 'hook' 'compact' 'codex' 'legacy-phase'",
		})
	}
	response := map[string]any{"data": []map[string]any{{"hooks": hooks}}}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	return string(encoded)
}

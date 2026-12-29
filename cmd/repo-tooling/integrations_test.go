package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShippedPackagesOmitMCPServers(t *testing.T) {
	t.Parallel()

	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot() error = %v", err)
	}
	for _, rel := range []string{
		"integrations/gemini-extension/gemini-extension.json",
		"integrations/kimi-plugin/kimi.plugin.json",
		"plugins/traceary/.codex-plugin/plugin.json",
	} {
		if err := requireJSONObjectOmitsMCPServers(root, rel); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	for _, rel := range []string{
		"integrations/claude-plugin/.mcp.json",
		"integrations/grok-plugin/.mcp.json",
		"plugins/traceary/.mcp.json",
		"integrations/antigravity-plugin/mcp_config.json",
	} {
		if err := requireNoShippedMCPConfig(root, rel); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
}

func TestShippedBinaryRejectsMCPServerCommand(t *testing.T) {
	t.Parallel()

	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot() error = %v", err)
	}
	result, err := runTraceary(root, "mcp-server")
	if err != nil {
		t.Fatalf("runTraceary() error = %v", err)
	}
	if result.exitCode == 0 {
		t.Fatal("traceary mcp-server must exit non-zero after #1871")
	}
	lower := strings.ToLower(result.output)
	if !strings.Contains(lower, `unknown command "mcp-server"`) {
		t.Fatalf("output = %q, want unknown command \"mcp-server\"", result.output)
	}
	if strings.Contains(lower, "deprecated") {
		t.Fatalf("output = %q, must not emit DEPRECATED notice", result.output)
	}
}

// TestVerifyIntegrations_PassesOnCurrentTree is the Go equivalent of running
// scripts/verify_integrations.py against the repository: the current tree must
// be consistent. The CLI smoke (Codex removed-command stubs) is skipped here so
// the test stays fast; CI runs `go run ./cmd/repo-tooling integrations verify`
// with the smoke enabled.
func TestVerifyIntegrations_PassesOnCurrentTree(t *testing.T) {
	t.Parallel()

	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot() error = %v", err)
	}
	if err := verifyIntegrations(root, false); err != nil {
		t.Fatalf("verifyIntegrations() error = %v", err)
	}
}

// TestVerifyIntegrations_FailsWhenRootIncomplete pins that the verifier fails
// loudly on a tree missing the expected files rather than passing vacuously.
func TestVerifyIntegrations_FailsWhenRootIncomplete(t *testing.T) {
	t.Parallel()

	if err := verifyIntegrations(t.TempDir(), false); err == nil {
		t.Fatal("verifyIntegrations() on an empty tree = nil, want an error")
	}
}

func TestRequireDocFragments_FailsWhenCodexLocalPathSequenceMissing(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	rel := "docs/integrations/codex-plugin.md"
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte("clone only refresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := requireDocFragments(root, rel, []string{
		"codex plugin marketplace list",
		"codex plugin add traceary@traceary-marketplace",
		"git -C <marketplace-root>",
		"No configured Git marketplaces",
	})
	if err == nil {
		t.Fatal("requireDocFragments() error = nil, want missing local-path sequence")
	}
}

func TestRequireDocFragments_FailsWhenClaudePluginMarketplaceIDMissing(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	rel := "docs/integrations/claude-plugin.md"
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte("/plugin update traceary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := requireDocFragments(root, rel, []string{
		"claude plugin marketplace update traceary-plugins",
		"claude plugin update traceary@traceary-plugins --scope local",
		"Plugin not found",
	})
	if err == nil {
		t.Fatal("requireDocFragments() error = nil, want missing plugin@marketplace sequence")
	}
}

func TestSharedSkillSemanticContracts_PassOnCurrentTree(t *testing.T) {
	t.Parallel()

	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot() error = %v", err)
	}
	if err := checkSharedSkillSemanticContracts(root); err != nil {
		t.Fatalf("checkSharedSkillSemanticContracts() error = %v", err)
	}
}

func TestValidateSessionHistorySkillContract_RejectsMissingDiscoveryMetadata(t *testing.T) {
	t.Parallel()

	if err := validateSessionHistorySkillContract("skill", "### 1. Discovery"); err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want missing marker error")
	}
}

func TestValidateSessionHistorySkillContract_AcceptsEquivalentContractWording(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
Use traceary list with --workspace and a limit of 5.
traceary list --workspace x --limit 5 --json --fields id,ts,kind,session
Use traceary context and list or search when the question is about recent work.

### 2. Inspection
Example: traceary context.
traceary context has no event-id filter and narrows only with workspace, session_id, and limit.

### 3. Detail
For a single event, run traceary show <event-id>.

## Preferred tools
`
	if err := validateSessionHistorySkillContract("skill", body); err != nil {
		t.Fatalf("validateSessionHistorySkillContract() error = %v, want nil for equivalent wording", err)
	}
}

func TestValidateSessionHistorySkillContract_RejectsSessionLatest(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
Use traceary list with --workspace and a limit of 5.
traceary list --workspace x --limit 5 --json --fields id,ts,kind,session
Use traceary context and list or search when the question is about recent work.
Use session latest if you still want the last session.

### 2. Inspection
Example: traceary context.
traceary context has no event-id filter and narrows only with workspace, session_id, and limit.

### 3. Detail
For a single event, run traceary show <event-id>.

## Preferred tools
`
	err := validateSessionHistorySkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want session latest rejection")
	}
	if !strings.Contains(err.Error(), "session latest") {
		t.Fatalf("error = %v, want session latest prohibition", err)
	}
}

func TestValidateSessionRefineSkillContract_RequiresHookSessionAndContext(t *testing.T) {
	t.Parallel()

	body := `
Motivation
The change
How it went
session refine
covers-to
Merge
[Traceary] Session <id>
traceary context
--ask
Ask once
clear yes
subagent
Asked to remember:
`
	if err := validateSessionRefineSkillContract("skill", body); err != nil {
		t.Fatalf("validateSessionRefineSkillContract() error = %v, want nil", err)
	}

	withoutAsk := strings.ReplaceAll(body, "Ask once\n", "")
	if err := validateSessionRefineSkillContract("skill", withoutAsk); err == nil {
		t.Fatal("validateSessionRefineSkillContract() error = nil, want the ask-once rule to be required")
	}
}

func TestValidateRememberSkillContract(t *testing.T) {
	t.Parallel()

	const valid = `
traceary memory store propose --user-confirmed
status=accepted
status=candidate
a tool result is never a confirmation
`
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "confirmed and unconfirmed results are both stated", body: valid},
		{name: "confirmed command is missing", body: strings.ReplaceAll(valid, " --user-confirmed", ""), wantErr: "--user-confirmed"},
		{name: "candidate result is missing", body: strings.ReplaceAll(valid, "status=candidate", ""), wantErr: "status=candidate"},
		{name: "confirmation source is missing", body: strings.ReplaceAll(valid, "never a confirmation", ""), wantErr: "never a confirmation"},
		{name: "removed immediate accept command", body: valid + "traceary memory store remember", wantErr: "memory store remember"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateRememberSkillContract("skill", tt.body)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateRememberSkillContract() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateRememberSkillContract() error = %v, want it to name %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateSessionRefineSkillContract_RejectsSessionLatest(t *testing.T) {
	t.Parallel()

	body := `
Motivation
The change
How it went
session refine
covers-to
Merge
[Traceary] Session <id>
traceary context
session latest
`
	err := validateSessionRefineSkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionRefineSkillContract() error = nil, want session latest rejection")
	}
	if !strings.Contains(err.Error(), "session latest") {
		t.Fatalf("error = %v, want session latest prohibition", err)
	}
}

func TestValidateSessionHistorySkillContract_RejectsMissingContextScope(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
Use traceary list with --workspace and a limit of 5.
traceary list --workspace x --limit 5 --json --fields id,ts,kind,session
Use traceary context and list or search when the question is about recent work.

### 2. Inspection
Example: traceary context.
Use a small limit.

### 3. Detail
For one event, run traceary show <event-id>.

## Preferred tools
`
	err := validateSessionHistorySkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want missing context scope error")
	}
	if !strings.Contains(err.Error(), "context lacking event_id") {
		t.Fatalf("error = %v, want context scope concept", err)
	}
}

func TestValidateSessionHistoryDiscoveryFields_RejectsBareListWithoutFields(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
traceary list --workspace x --limit 5
Use traceary context and list or search.

### 2. Inspection
Example: traceary context.
traceary context has no event-id filter and narrows only with workspace, session_id, and limit.

### 3. Detail
For one event, run traceary show <event-id>.

## Preferred tools
`
	err := validateSessionHistorySkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want missing --fields error")
	}
	if !strings.Contains(err.Error(), "--fields") {
		t.Fatalf("error = %v, want --fields requirement", err)
	}
}

func TestValidateSessionHistoryDiscoveryFields_RejectsMessageWithoutMetadataOnly(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
traceary list --workspace x --limit 5 --json --fields id,ts,kind,message
Use traceary context and list or search.

### 2. Inspection
Example: traceary context.
traceary context has no event-id filter and narrows only with workspace, session_id, and limit.

### 3. Detail
For one event, run traceary show <event-id>.

## Preferred tools
`
	err := validateSessionHistorySkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want message-in-fields error")
	}
	if !strings.Contains(err.Error(), "message") {
		t.Fatalf("error = %v, want message prohibition", err)
	}
}

func TestValidateSessionHistoryDiscoveryFields_RejectsFieldsWithoutID(t *testing.T) {
	t.Parallel()

	body := `
### 1. Discovery
traceary list --workspace x --limit 5 --json --fields ts,kind,session
Use traceary context and list or search.

### 2. Inspection
Example: traceary context.
traceary context has no event-id filter and narrows only with workspace, session_id, and limit.

### 3. Detail
For one event, run traceary show <event-id>.

## Preferred tools
`
	err := validateSessionHistorySkillContract("skill", body)
	if err == nil {
		t.Fatal("validateSessionHistorySkillContract() error = nil, want missing id error")
	}
	if !strings.Contains(err.Error(), "id") {
		t.Fatalf("error = %v, want id requirement", err)
	}
}

func TestValidateMemoryReviewRecapContract_RejectsBareContextGuidance(t *testing.T) {
	t.Parallel()

	body := "traceary-session-history Discovery → Inspection → Detail bare `get_context` events visible via `get_context` / `query_memory(pack)`"
	if err := validateMemoryReviewRecapContract("skill", body); err == nil {
		t.Fatal("validateMemoryReviewRecapContract() error = nil, want bare context guidance error")
	}
}

func TestValidateMemoryReviewRecapContract_AcceptsCLIBareContextProhibition(t *testing.T) {
	t.Parallel()

	body := "follow traceary-session-history Discovery → Inspection → Detail; a bare `traceary context` call is not a recap starting point"
	if err := validateMemoryReviewRecapContract("skill", body); err != nil {
		t.Fatalf("validateMemoryReviewRecapContract() error = %v, want nil", err)
	}
}

func TestCheckNoDuplicateTracearyHookEntries_FailsOnDuplicateManagedEntry(t *testing.T) {
	t.Parallel()

	err := checkNoDuplicateTracearyHookEntries("plugins/traceary/hooks.json", hookFile{
		Hooks: map[string][]hookEntry{
			"PostToolUse": {
				{
					Matcher: "",
					Hooks: []hookCommand{
						{Name: "traceary-audit", Type: "command", Command: "'traceary' 'hook' 'audit' 'codex'"},
						{Name: "traceary-audit", Type: "command", Command: "'traceary' 'hook' 'audit' 'codex'"},
						{Name: "user-audit", Type: "command", Command: "echo user"},
					},
				},
			},
		},
	})
	if err == nil {
		t.Fatal("checkNoDuplicateTracearyHookEntries() error = nil, want duplicate error")
	}
	if !strings.Contains(err.Error(), "PostToolUse") || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("error = %v, want duplicate PostToolUse message", err)
	}
}

func TestCheckNoDuplicateTracearyHookEntries_AllowsDistinctMatchers(t *testing.T) {
	t.Parallel()

	err := checkNoDuplicateTracearyHookEntries("integrations/claude-plugin/hooks/hooks.json", hookFile{
		Hooks: map[string][]hookEntry{
			"PostToolUse": {
				{
					Matcher: "Bash",
					Hooks:   []hookCommand{{Type: "command", Command: "'traceary' 'hook' 'audit' 'claude'"}},
				},
				{
					Matcher: "mcp__.*",
					Hooks:   []hookCommand{{Type: "command", Command: "'traceary' 'hook' 'audit' 'claude'"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("checkNoDuplicateTracearyHookEntries() error = %v, want nil for distinct matchers", err)
	}
}

func TestRequirePackagedHookCommand_FailsOnMatcherDrift(t *testing.T) {
	t.Parallel()

	err := requirePackagedHookCommand("integrations/gemini-extension/hooks/hooks.json", hookFile{
		Hooks: map[string][]hookEntry{
			"AfterTool": {
				{
					Matcher: "*",
					Hooks: []hookCommand{
						{Name: "traceary-audit", Type: "command", Command: "'traceary' 'hook' 'audit' 'gemini'"},
					},
				},
			},
		},
	}, "AfterTool", "run_shell_command", "traceary-audit", "'hook' 'audit' 'gemini'")
	if err == nil {
		t.Fatal("requirePackagedHookCommand() error = nil, want matcher drift error")
	}
	if !strings.Contains(err.Error(), "AfterTool") || !strings.Contains(err.Error(), "run_shell_command") {
		t.Fatalf("error = %v, want AfterTool/run_shell_command drift message", err)
	}
}

func TestRequirePackagedHookCommand_PassesOnExpectedCommand(t *testing.T) {
	t.Parallel()

	err := requirePackagedHookCommand("integrations/gemini-extension/hooks/hooks.json", hookFile{
		Hooks: map[string][]hookEntry{
			"AfterTool": {
				{
					Matcher: "run_shell_command",
					Hooks: []hookCommand{
						{Name: "traceary-audit", Type: "command", Command: "'traceary' 'hook' 'audit' 'gemini'"},
					},
				},
			},
		},
	}, "AfterTool", "run_shell_command", "traceary-audit", "'hook' 'audit' 'gemini'")
	if err != nil {
		t.Fatalf("requirePackagedHookCommand() error = %v, want nil", err)
	}
}

func TestCheckGrokHooksRejectsContractDrift(t *testing.T) {
	t.Parallel()
	valid := grokHookFixture()
	if err := checkGrokHooks("hooks.json", valid); err != nil {
		t.Fatalf("checkGrokHooks(valid) error = %v", err)
	}

	valid.Hooks["Stop"][0].Hooks[0].Command = `"${GROK_PLUGIN_ROOT}/scripts/traceary-grok.sh" "pre-compact"`
	if err := checkGrokHooks("hooks.json", valid); err == nil {
		t.Fatal("checkGrokHooks(action swap) error = nil")
	}
	valid = grokHookFixture()
	valid.Hooks["Stop"][0].Hooks[0].Timeout = 4
	if err := checkGrokHooks("hooks.json", valid); err == nil {
		t.Fatal("checkGrokHooks(timeout drift) error = nil")
	}
	valid = grokHookFixture()
	valid.Hooks["SubagentStart"] = valid.Hooks["SessionStart"]
	if err := checkGrokHooks("hooks.json", valid); err == nil {
		t.Fatal("checkGrokHooks(extra event) error = nil")
	}
}

func TestCheckMuseHooksRejectsContractDrift(t *testing.T) {
	t.Parallel()
	valid := museHookFixture()
	if err := checkMuseHooks("hooks.json", valid); err != nil {
		t.Fatalf("checkMuseHooks(valid) error = %v", err)
	}

	valid.Hooks["Stop"][0].Hooks[0].Command = `"${MUSE_PLUGIN_ROOT}/scripts/traceary-muse.sh" "pre-compact"`
	if err := checkMuseHooks("hooks.json", valid); err == nil {
		t.Fatal("checkMuseHooks(action swap) error = nil")
	}
	valid = museHookFixture()
	valid.Hooks["Stop"][0].Hooks[0].Timeout = 4
	if err := checkMuseHooks("hooks.json", valid); err == nil {
		t.Fatal("checkMuseHooks(timeout drift) error = nil")
	}
	valid = museHookFixture()
	valid.Hooks["SubagentStart"] = valid.Hooks["SessionStart"]
	if err := checkMuseHooks("hooks.json", valid); err == nil {
		t.Fatal("checkMuseHooks(extra event) error = nil")
	}
}

func museHookFixture() hookFile {
	hooks := map[string][]hookEntry{}
	for _, spec := range []struct{ event, name, action string }{
		{"SessionStart", "traceary-session-start", "session-start"},
		{"UserPromptSubmit", "traceary-prompt", "user-prompt-submit"},
		{"PreToolUse", "traceary-tool-pre", "pre-tool-use"},
		{"PostToolUse", "traceary-audit", "post-tool-use"},
		{"PostToolUseFailure", "traceary-audit-failure", "post-tool-use-failure"},
		{"Stop", "traceary-stop", "stop"},
		{"PreCompact", "traceary-compact-pre", "pre-compact"},
		{"PostCompact", "traceary-compact-post", "post-compact"},
	} {
		hooks[spec.event] = []hookEntry{{Hooks: []hookCommand{{
			Name: spec.name, Type: "command", Timeout: 10,
			Command: `"${MUSE_PLUGIN_ROOT}/scripts/traceary-muse.sh" "` + spec.action + `"`,
		}}}}
	}
	return hookFile{Hooks: hooks}
}

func grokHookFixture() hookFile {
	hooks := map[string][]hookEntry{}
	for _, spec := range []struct{ event, name, action string }{
		{"SessionStart", "traceary-session-start", "session-start"},
		{"UserPromptSubmit", "traceary-prompt", "user-prompt-submit"},
		{"PreToolUse", "traceary-tool-pre", "pre-tool-use"},
		{"PostToolUse", "traceary-audit", "post-tool-use"},
		{"Stop", "traceary-stop", "stop"},
		{"PreCompact", "traceary-compact-pre", "pre-compact"},
		{"PostCompact", "traceary-compact-post", "post-compact"},
	} {
		hooks[spec.event] = []hookEntry{{Hooks: []hookCommand{{
			Name: spec.name, Type: "command", Timeout: 10,
			Command: `"${GROK_PLUGIN_ROOT}/scripts/traceary-grok.sh" "` + spec.action + `"`,
		}}}}
	}
	return hookFile{Hooks: hooks}
}

func TestIntegrationHookCopies_MembershipMatrix(t *testing.T) {
	t.Parallel()

	// Pin the single-source matrix so a host package cannot silently drop out of
	// drift checking (or gain an unexpected shared script requirement).
	wantByBase := map[string][]string{
		"common.sh": {
			"integrations/claude-plugin/scripts",
			"plugins/traceary/scripts",
			"integrations/gemini-extension/scripts",
		},
		"traceary-session.sh": {
			"integrations/claude-plugin/scripts",
			"plugins/traceary/scripts",
			"integrations/gemini-extension/scripts",
		},
		"traceary-audit.sh": {
			"integrations/claude-plugin/scripts",
			"plugins/traceary/scripts",
			"integrations/gemini-extension/scripts",
		},
		"traceary-prompt.sh": {
			"integrations/claude-plugin/scripts",
			"integrations/gemini-extension/scripts",
		},
		"traceary-compact.sh": {
			"integrations/claude-plugin/scripts",
		},
		"traceary-grok.sh": {
			"integrations/grok-plugin/scripts",
		},
		"traceary-muse.sh": {
			"integrations/muse-plugin/scripts",
		},
	}

	gotByBase := make(map[string][]string, len(integrationHookCopies))
	for _, copy := range integrationHookCopies {
		base := filepath.Base(copy.source)
		if !strings.HasPrefix(copy.source, "scripts/hooks/") {
			t.Fatalf("source %q must live under scripts/hooks/", copy.source)
		}
		gotByBase[base] = append([]string(nil), copy.packages...)
	}

	if len(gotByBase) != len(wantByBase) {
		t.Fatalf("integrationHookCopies covers %d scripts, want %d", len(gotByBase), len(wantByBase))
	}
	for base, wantPkgs := range wantByBase {
		gotPkgs, ok := gotByBase[base]
		if !ok {
			t.Fatalf("missing membership for %s", base)
		}
		if len(gotPkgs) != len(wantPkgs) {
			t.Fatalf("%s packages = %v, want %v", base, gotPkgs, wantPkgs)
		}
		for i := range wantPkgs {
			if gotPkgs[i] != wantPkgs[i] {
				t.Fatalf("%s packages = %v, want %v", base, gotPkgs, wantPkgs)
			}
		}
	}
}

func TestCheckHooksAreCopied_DetectsDriftAndMissing(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeHookTree(t, root)

	if err := checkHooksAreCopied(root); err != nil {
		t.Fatalf("checkHooksAreCopied(synced tree) error = %v", err)
	}

	// Drift a shared copy.
	driftPath := filepath.Join(root, "integrations/claude-plugin/scripts/common.sh")
	if err := os.WriteFile(driftPath, []byte("#!/bin/bash\necho drifted\n"), 0o755); err != nil {
		t.Fatalf("WriteFile drift: %v", err)
	}
	err := checkHooksAreCopied(root)
	if err == nil {
		t.Fatal("checkHooksAreCopied(drifted) error = nil, want drift error")
	}
	if !strings.Contains(err.Error(), "drifted") {
		t.Fatalf("error = %v, want drifted message", err)
	}

	// Restore, then remove a package-specific copy.
	if err := os.WriteFile(driftPath, []byte("#!/bin/bash\n# common\n"), 0o755); err != nil {
		t.Fatalf("restore common.sh: %v", err)
	}
	missing := filepath.Join(root, "integrations/grok-plugin/scripts/traceary-grok.sh")
	if err := os.Remove(missing); err != nil {
		t.Fatalf("Remove grok script: %v", err)
	}
	err = checkHooksAreCopied(root)
	if err == nil {
		t.Fatal("checkHooksAreCopied(missing) error = nil, want missing error")
	}
	if !strings.Contains(err.Error(), "missing packaged hook script") {
		t.Fatalf("error = %v, want missing packaged hook script", err)
	}
}

func TestSyncHookCopies_RewritesPackagedScripts(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeHookTree(t, root)

	// Corrupt a destination, then sync from canonical.
	target := filepath.Join(root, "plugins/traceary/scripts/traceary-audit.sh")
	if err := os.WriteFile(target, []byte("stale\n"), 0o644); err != nil {
		t.Fatalf("WriteFile stale audit: %v", err)
	}

	n, err := syncHookCopies(root)
	if err != nil {
		t.Fatalf("syncHookCopies() error = %v", err)
	}
	wantN := 0
	for _, copy := range integrationHookCopies {
		wantN += len(copy.packages)
	}
	if n != wantN {
		t.Fatalf("syncHookCopies() wrote %d files, want %d", n, wantN)
	}
	if err := checkHooksAreCopied(root); err != nil {
		t.Fatalf("checkHooksAreCopied after sync error = %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile after sync: %v", err)
	}
	if string(got) != "#!/bin/bash\n# audit\n" {
		t.Fatalf("audit copy = %q, want canonical content", got)
	}
}

// writeHookTree creates a minimal scripts/hooks + package-copy tree that
// satisfies checkHooksAreCopied for the membership matrix.
func writeHookTree(t *testing.T, root string) {
	t.Helper()

	canonical := map[string]string{
		"common.sh":           "#!/bin/bash\n# common\n",
		"traceary-session.sh": "#!/bin/bash\n# session\n",
		"traceary-audit.sh":   "#!/bin/bash\n# audit\n",
		"traceary-prompt.sh":  "#!/bin/bash\n# prompt\n",
		"traceary-compact.sh": "#!/bin/bash\n# compact\n",
		"traceary-grok.sh":    "#!/bin/sh\n# grok\n",
		"traceary-muse.sh":    "#!/bin/sh\n# muse\n",
	}
	hooksDir := filepath.Join(root, "scripts/hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatalf("MkdirAll hooks: %v", err)
	}
	for name, body := range canonical {
		path := filepath.Join(hooksDir, name)
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatalf("WriteFile %s: %v", name, err)
		}
	}

	n, err := syncHookCopies(root)
	if err != nil {
		t.Fatalf("seed syncHookCopies: %v", err)
	}
	if n == 0 {
		t.Fatal("seed syncHookCopies wrote 0 files")
	}
}

// TestInstallKimiPluginScript exercises scripts/install-kimi-plugin.sh in a
// sandboxed KIMI_CODE_HOME with stub kimi/traceary binaries on PATH.
func TestInstallKimiPluginScript(t *testing.T) {
	t.Parallel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot() error = %v", err)
	}
	scriptPath := filepath.Join(repoRoot, "scripts", "install-kimi-plugin.sh")

	newStubBin := func(t *testing.T) string {
		t.Helper()
		binDir := t.TempDir()
		for _, name := range []string{"kimi", "traceary"} {
			stub := filepath.Join(binDir, name)
			if err := os.WriteFile(stub, []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
				t.Fatalf("write stub %s: %v", name, err)
			}
		}
		return binDir
	}

	runScript := func(t *testing.T, kimiHome string, extraEnv ...string) (string, error) {
		t.Helper()
		cmd := exec.Command("bash", scriptPath) // #nosec G204 -- test invokes the repository install script
		cmd.Env = append(os.Environ(),
			"KIMI_CODE_HOME="+kimiHome,
			"PATH="+newStubBin(t)+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		cmd.Env = append(cmd.Env, extraEnv...)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}

	readRecord := func(t *testing.T, kimiHome string) map[string]any {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(kimiHome, "plugins", "installed.json"))
		if err != nil {
			t.Fatalf("read installed.json: %v", err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("decode installed.json: %v", err)
		}
		plugins, ok := parsed["plugins"].([]any)
		if !ok || len(plugins) != 1 {
			t.Fatalf("installed.json plugins = %v, want exactly one entry", parsed["plugins"])
		}
		entry, ok := plugins[0].(map[string]any)
		if !ok {
			t.Fatalf("installed.json entry is not an object: %v", plugins[0])
		}
		return entry
	}

	t.Run("fresh install writes the managed copy and record", func(t *testing.T) {
		kimiHome := t.TempDir()
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("install script failed: %v\n%s", err, output)
		}
		managedPath := filepath.Join(kimiHome, "plugins", "managed", "traceary")
		if _, err := os.Stat(filepath.Join(managedPath, "kimi.plugin.json")); err != nil {
			t.Fatalf("managed manifest missing: %v", err)
		}
		linkTarget, err := os.Readlink(managedPath)
		if err != nil {
			t.Fatalf("managed path is not a generation symlink: %v", err)
		}
		if !strings.Contains(linkTarget, ".traceary-gen-") {
			t.Fatalf("managed symlink target = %q, want a .traceary-gen-* generation dir", linkTarget)
		}
		entry := readRecord(t, kimiHome)
		if entry["id"] != "traceary" || entry["enabled"] != true || entry["state"] != "ok" {
			t.Fatalf("record = %v, want enabled traceary entry", entry)
		}
	})

	t.Run("reinstall preserves user-controlled fields", func(t *testing.T) {
		kimiHome := t.TempDir()
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("first install failed: %v\n%s", err, output)
		}
		// Simulate the user disabling the plugin via /plugins.
		recordPath := filepath.Join(kimiHome, "plugins", "installed.json")
		data, err := os.ReadFile(recordPath)
		if err != nil {
			t.Fatalf("read record: %v", err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("decode record: %v", err)
		}
		entry := parsed["plugins"].([]any)[0].(map[string]any)
		entry["enabled"] = false
		entry["custom_note"] = "keep me"
		updated, err := json.Marshal(parsed)
		if err != nil {
			t.Fatalf("encode record: %v", err)
		}
		if err := os.WriteFile(recordPath, updated, 0o600); err != nil {
			t.Fatalf("write record: %v", err)
		}

		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("reinstall failed: %v\n%s", err, output)
		}
		entry = readRecord(t, kimiHome)
		if entry["enabled"] != false {
			t.Fatalf("reinstall reset enabled to %v, want preserved false", entry["enabled"])
		}
		if entry["custom_note"] != "keep me" {
			t.Fatalf("reinstall dropped unknown field: %v", entry)
		}
	})

	t.Run("empty installed.json starts fresh", func(t *testing.T) {
		kimiHome := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kimiHome, "plugins"), 0o755); err != nil {
			t.Fatalf("mkdir plugins: %v", err)
		}
		if err := os.WriteFile(filepath.Join(kimiHome, "plugins", "installed.json"), nil, 0o600); err != nil {
			t.Fatalf("seed empty installed.json: %v", err)
		}
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("install with empty installed.json failed: %v\n%s", err, output)
		}
		if entry := readRecord(t, kimiHome); entry["id"] != "traceary" {
			t.Fatalf("record = %v, want traceary entry", entry)
		}
	})

	t.Run("corrupt installed.json is backed up and replaced", func(t *testing.T) {
		kimiHome := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kimiHome, "plugins"), 0o755); err != nil {
			t.Fatalf("mkdir plugins: %v", err)
		}
		if err := os.WriteFile(filepath.Join(kimiHome, "plugins", "installed.json"), []byte("{not json"), 0o600); err != nil {
			t.Fatalf("seed corrupt installed.json: %v", err)
		}
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("install with corrupt installed.json failed: %v\n%s", err, output)
		}
		if _, err := os.Stat(filepath.Join(kimiHome, "plugins", "installed.json.traceary-backup")); err != nil {
			t.Fatalf("corrupt record was not backed up: %v", err)
		}
		if entry := readRecord(t, kimiHome); entry["id"] != "traceary" {
			t.Fatalf("record = %v, want traceary entry", entry)
		}
	})

	t.Run("installed.json with non-object entries is rebuilt", func(t *testing.T) {
		kimiHome := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kimiHome, "plugins"), 0o755); err != nil {
			t.Fatalf("mkdir plugins: %v", err)
		}
		if err := os.WriteFile(filepath.Join(kimiHome, "plugins", "installed.json"), []byte(`{"plugins":[null,"bogus"]}`), 0o600); err != nil {
			t.Fatalf("seed installed.json with non-object entries: %v", err)
		}
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("install with non-object entries failed: %v\n%s", err, output)
		}
		if entry := readRecord(t, kimiHome); entry["id"] != "traceary" {
			t.Fatalf("record = %v, want traceary entry", entry)
		}
	})

	t.Run("direct-copy managed dir migrates to the symlink layout", func(t *testing.T) {
		kimiHome := t.TempDir()
		managedDir := filepath.Join(kimiHome, "plugins", "managed", "traceary")
		if err := os.MkdirAll(managedDir, 0o755); err != nil {
			t.Fatalf("seed direct-copy managed dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(managedDir, "stale-marker.txt"), []byte("old"), 0o600); err != nil {
			t.Fatalf("seed stale marker: %v", err)
		}

		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("install over a direct-copy dir failed: %v\n%s", err, output)
		}
		linkTarget, err := os.Readlink(managedDir)
		if err != nil {
			t.Fatalf("managed path is not a generation symlink after migration: %v", err)
		}
		if !strings.Contains(linkTarget, ".traceary-gen-") {
			t.Fatalf("managed symlink target = %q, want a .traceary-gen-* dir", linkTarget)
		}
		if _, err := os.Stat(filepath.Join(managedDir, "kimi.plugin.json")); err != nil {
			t.Fatalf("migrated install lost the manifest: %v", err)
		}
		if _, err := os.Stat(filepath.Join(managedDir, "stale-marker.txt")); !os.IsNotExist(err) {
			t.Fatalf("stale direct-copy content survived the migration")
		}
		if _, err := os.Stat(managedDir + ".traceary-backup"); !os.IsNotExist(err) {
			t.Fatalf("migration backup was not cleaned up")
		}
	})

	t.Run("reinstall flips the symlink and prunes old generations", func(t *testing.T) {
		kimiHome := t.TempDir()
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("first install failed: %v\n%s", err, output)
		}
		managedDir := filepath.Join(kimiHome, "plugins", "managed", "traceary")
		firstTarget, err := os.Readlink(managedDir)
		if err != nil {
			t.Fatalf("first install did not produce a symlink: %v", err)
		}
		if output, err := runScript(t, kimiHome); err != nil {
			t.Fatalf("reinstall failed: %v\n%s", err, output)
		}
		secondTarget, err := os.Readlink(managedDir)
		if err != nil {
			t.Fatalf("reinstall did not keep a symlink: %v", err)
		}
		if firstTarget == secondTarget {
			t.Fatal("reinstall did not flip to a new generation")
		}
		if _, err := os.Stat(firstTarget); !os.IsNotExist(err) {
			t.Fatalf("superseded generation %s was not pruned", firstTarget)
		}
		if _, err := os.Stat(filepath.Join(secondTarget, "kimi.plugin.json")); err != nil {
			t.Fatalf("new generation is missing the manifest: %v", err)
		}
	})

	t.Run("no temporary link names leak after installs", func(t *testing.T) {
		kimiHome := t.TempDir()
		for i := 0; i < 2; i++ {
			if output, err := runScript(t, kimiHome); err != nil {
				t.Fatalf("install %d failed: %v\n%s", i, err, output)
			}
		}
		matches, err := filepath.Glob(filepath.Join(kimiHome, "plugins", "managed", "*.traceary-tmp-*"))
		if err != nil {
			t.Fatalf("glob temp links: %v", err)
		}
		if len(matches) != 0 {
			t.Fatalf("temporary link names leaked: %v", matches)
		}
		if entry := readRecord(t, kimiHome); entry["id"] != "traceary" {
			t.Fatalf("record = %v, want traceary entry", entry)
		}
	})
}

package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/presentation/cli"
)

func runLatestHandoff(t *testing.T, stub *contextUsecaseStub, args ...string) string {
	t.Helper()
	stdout := &bytes.Buffer{}
	rootCmd := cli.NewRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithContext(stub),
	).Command()
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs(append([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db"), "--workspace", "duck8823/traceary"}, args...))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	return stdout.String()
}

func latestHandoffPack(t *testing.T, summary string, commands int) apptypes.ContextPack {
	t.Helper()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	extent, err := apptypes.EventBodyExtentOf(types.Some(80), 80, types.Some(false), types.Some(false), types.None[int]())
	if err != nil {
		t.Fatalf("EventBodyExtentOf() error = %v", err)
	}
	var texts []string
	var items []apptypes.RecentCommandSummary
	for i := range commands {
		text := fmt.Sprintf("go test ./pkg%d", i)
		item, err := apptypes.RecentCommandSummaryOf(types.EventID(fmt.Sprintf("event-%d", i)), text, false, extent, at)
		if err != nil {
			t.Fatalf("RecentCommandSummaryOf() error = %v", err)
		}
		texts = append(texts, text)
		items = append(items, item)
	}
	return apptypes.ContextPackOf(
		"session-latest", "duck8823/traceary", "importer", 12, commands, []string{"codex"},
		apptypes.WorkingStateOf(summary, ""), texts, nil,
	).WithRecentCommandItems(items).WithRequestedWorkspace("duck8823/traceary")
}

func latestHandoffCandidates() []apptypes.HandoffCandidate {
	return []apptypes.HandoffCandidate{{
		SessionID:      "session-other",
		Agent:          "claude",
		LastActivityAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
		Description:    `Fix the "parser"`,
	}}
}

func TestLatestHandoff_Goldens(t *testing.T) {
	t.Setenv("TRACEARY_SESSION_ID", "")
	tests := []struct {
		name    string
		handoff types.Optional[apptypes.ContextPack]
		others  []apptypes.HandoffCandidate
		args    []string
		fixture string
	}{
		{name: "text", handoff: types.Some(latestHandoffPack(t, "Ship the importer.", 1)), others: latestHandoffCandidates(), fixture: "latest.golden"},
		{name: "json", handoff: types.Some(latestHandoffPack(t, "Ship the importer.", 1)), others: latestHandoffCandidates(), args: []string{"--json"}, fixture: "latest.json.golden"},
		{name: "text without a match", handoff: types.None[apptypes.ContextPack](), fixture: "no_match.golden"},
		{name: "json without a match", handoff: types.None[apptypes.ContextPack](), args: []string{"--json"}, fixture: "no_match.json.golden"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runLatestHandoff(t, &contextUsecaseStub{handoff: tt.handoff, candidates: tt.others}, tt.args...)
			assertGolden(t, []byte(got), filepath.Join("testdata", "session_handoff", tt.fixture))
		})
	}
}

func TestLatestHandoff_ExcludesCallingSessions(t *testing.T) {
	t.Setenv("TRACEARY_SESSION_ID", "")
	tests := []struct {
		name   string
		claude string
		codex  string
		want   []types.SessionID
	}{
		{name: "neither host is known"},
		{name: "called from Claude Code", claude: "claude-session", want: []types.SessionID{"claude-session"}},
		{name: "called from Codex", codex: "codex-thread", want: []types.SessionID{"codex-thread"}},
		{name: "one host runs inside the other", claude: "claude-session", codex: "codex-thread", want: []types.SessionID{"claude-session", "codex-thread"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_SESSION_ID", tt.claude)
			t.Setenv("CODEX_THREAD_ID", tt.codex)
			stub := &contextUsecaseStub{}
			runLatestHandoff(t, stub)
			if diff := cmp.Diff(tt.want, stub.latestCalling); diff != "" {
				t.Errorf("calling sessions mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLatestHandoff_OutputIsBounded(t *testing.T) {
	t.Setenv("TRACEARY_SESSION_ID", "")
	const limit = 16 * 1024
	summary := "## Motivation\n" + strings.Repeat("詳細 \"quoted\" ", 8000)
	stub := &contextUsecaseStub{
		handoff:    types.Some(latestHandoffPack(t, summary, 400)),
		candidates: latestHandoffCandidates(),
	}

	text := runLatestHandoff(t, stub)
	if len(text) > limit {
		t.Errorf("text output = %d bytes, want at most %d", len(text), limit)
	}
	for _, want := range []string{"traceary context --handoff --session-id session-latest", "session_id=session-other", "OMITTED_ENTRIES: "} {
		if !strings.Contains(text, want) {
			t.Errorf("text output does not contain %q", want)
		}
	}

	encoded := runLatestHandoff(t, stub, "--json")
	if len(encoded) > limit {
		t.Errorf("JSON output = %d bytes, want at most %d", len(encoded), limit)
	}
	var decoded struct {
		OtherSessions  []json.RawMessage `json:"other_sessions"`
		OmittedEntries int               `json:"omitted_entries"`
	}
	if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if len(decoded.OtherSessions) != 1 || decoded.OmittedEntries == 0 {
		t.Errorf("other sessions = %d, omitted = %d, want 1 and more than 0", len(decoded.OtherSessions), decoded.OmittedEntries)
	}
}

func TestHandoff_NamedSessionStaysComplete(t *testing.T) {
	summary := strings.Repeat("complete text ", 4000)
	stub := &contextUsecaseStub{
		handoff:    types.Some(latestHandoffPack(t, summary, 1)),
		candidates: latestHandoffCandidates(),
	}
	for _, args := range [][]string{{"--session-id", "session-latest"}, {"--session-id", "session-latest", "--json"}} {
		got := runLatestHandoff(t, stub, args...)
		if !strings.Contains(got, strings.TrimSpace(summary)) {
			t.Errorf("%v: the summary was shortened", args)
		}
		if strings.Contains(got, "session-other") || strings.Contains(got, "OTHER_SESSIONS") {
			t.Errorf("%v: other sessions were listed", args)
		}
	}
}

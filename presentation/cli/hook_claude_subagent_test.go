package cli_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/presentation/cli"
)

func (h *compactHookHarness) transcriptPath() string {
	return filepath.Join(h.stateDir, "projects", "project", compactRoot+".jsonl")
}

func (h *compactHookHarness) subagentTranscriptPath(agentID string) string {
	return filepath.Join(strings.TrimSuffix(h.transcriptPath(), ".jsonl"), "subagents", "agent-"+agentID+".jsonl")
}

// linkSubagent writes the metadata Claude Code stores when a subagent starts.
// An empty tool use ID stands for an agent without metadata.
func (h *compactHookHarness) linkSubagent(agentID, toolUseID string) {
	h.t.Helper()
	if toolUseID == "" {
		return
	}
	h.writeSubagentMetadata(agentID, `{"agentType":"reviewer","spawnDepth":1,"toolUseId":"`+toolUseID+`"}`)
}

func (h *compactHookHarness) writeSubagentMetadata(agentID, metadata string) {
	h.t.Helper()
	path := strings.TrimSuffix(h.subagentTranscriptPath(agentID), ".jsonl") + ".meta.json"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(metadata), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// audit records a command sent by the root, or by agentID when it is set.
func (h *compactHookHarness) audit(command, agentID string) {
	h.t.Helper()
	sender := ""
	if agentID != "" {
		sender = `"agent_id":"` + agentID + `","agent_type":"reviewer",`
	}
	h.run(`{"session_id":"`+compactRoot+`","transcript_path":"`+h.transcriptPath()+`",`+sender+
		`"tool_name":"Bash","tool_use_id":"toolu_`+command+`","tool_input":{"command":"`+command+`"},"tool_response":{"stdout":"ok"}}`,
		"audit", "claude")
}

// stopSubagent sends the live SubagentStop shape, which has no tool_use_id.
func (h *compactHookHarness) stopSubagent(agentID string) {
	h.t.Helper()
	h.stopAgent(agentID, "reviewer")
}

// stopAgent stops an agent of the given type. Agents Claude Code runs for
// itself have an empty type.
func (h *compactHookHarness) stopAgent(agentID, agentType string) {
	h.t.Helper()
	h.run(`{"session_id":"`+compactRoot+`","transcript_path":"`+h.transcriptPath()+`","agent_id":"`+agentID+
		`","agent_type":"`+agentType+`","agent_transcript_path":"`+h.subagentTranscriptPath(agentID)+
		`","hook_event_name":"SubagentStop","stop_hook_active":false}`, "subagent-stop", "claude")
}

func (h *compactHookHarness) eventSessions() map[string]string {
	h.t.Helper()
	return h.queryPairs(`SELECT session_id, group_concat(kind, ',') FROM (SELECT session_id, kind FROM events ORDER BY created_at, id) GROUP BY session_id`)
}

func (h *compactHookHarness) queryPairs(query string) map[string]string {
	h.t.Helper()
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(query)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			h.t.Fatal(err)
		}
		got[key] = value
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return got
}

func TestRootCLI_HookClaudeSubagent_AttributesEventsToTheirSender(t *testing.T) {
	const agentChild = compactRoot + ":sub:agent-a1"
	tests := []struct {
		name string
		act  func(h *compactHookHarness)
		want map[string]string
	}{
		{
			name: "root keeps its events while a subagent runs",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_a")
				h.linkSubagent("a1", "toolu_a")
				h.audit("from-root", "")
				h.audit("from-child", "a1")
			},
			want: map[string]string{"from-root": compactRoot, "from-child": compactChildA},
		},
		{
			name: "root keeps its events when the stop never arrives",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_a")
				h.audit("from-root", "")
			},
			want: map[string]string{"from-root": compactRoot},
		},
		{
			name: "parallel subagents keep their own events",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_a", "toolu_b")
				h.linkSubagent("a1", "toolu_a")
				h.linkSubagent("b2", "toolu_b")
				h.audit("from-a", "a1")
				h.audit("from-b", "b2")
				h.stopSubagent("b2")
				h.audit("from-a-again", "a1")
				h.audit("from-root", "")
			},
			want: map[string]string{
				"from-a": compactChildA, "from-b": compactChildB, "from-a-again": compactChildA, "from-root": compactRoot,
			},
		},
		{
			name: "subagent without metadata is not mixed into another child",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.audit("from-unknown", "a1")
			},
			want: map[string]string{"from-unknown": agentChild},
		},
		{
			name: "agent without a tool use keeps its agent identity",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.writeSubagentMetadata("a1", `{"agentType":"workflow-subagent"}`)
				h.audit("from-workflow", "a1")
			},
			want: map[string]string{"from-workflow": agentChild},
		},
		{
			name: "unreadable metadata is ignored",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.writeSubagentMetadata("a1", `{"agentType"`)
				h.audit("from-broken", "a1")
			},
			want: map[string]string{"from-broken": agentChild},
		},
		{
			name: "agent identity cannot point outside the subagent directory",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.linkSubagent("a1", "toolu_b")
				h.audit("from-traversal", "x/../agent-a1")
			},
			want: map[string]string{"from-traversal": compactRoot + ":sub:agent-x/../agent-a1"},
		},
		{
			name: "one-shot wrapper owns the events of its root and subagents",
			act: func(h *compactHookHarness) {
				h.t.Setenv("TRACEARY_RUNTIME_MODE", "one_shot")
				h.t.Setenv("TRACEARY_RUNTIME_SESSION_ID", "wrapper")
				h.linkSubagent("a1", "toolu_a")
				h.audit("from-root", "")
				h.audit("from-child", "a1")
			},
			want: map[string]string{"from-root": "wrapper", "from-child": "wrapper:sub:toolu_a"},
		},
		{
			name: "subagent keeps its child after the marker was cleared",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_a")
				h.linkSubagent("a1", "toolu_a")
				h.stopSubagent("a1")
				h.audit("from-continued", "a1")
			},
			want: map[string]string{"from-continued": compactChildA},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			tt.act(h)
			got := h.queryPairs(`SELECT audit.command_name, event.session_id FROM command_audits audit JOIN events event ON event.id = audit.event_id`)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("command sessions mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRootCLI_HookClaudeSubagentStop_EndsTheRegisteredChild(t *testing.T) {
	h := newCompactHookHarness(t)
	h.startRootWith("toolu_a", "toolu_b")
	h.linkSubagent("a1", "toolu_a")
	h.linkSubagent("b2", "toolu_b")
	h.stopSubagent("a1")

	got := h.eventSessions()
	want := map[string]string{
		// The root also records the boundary of its subagent.
		compactRoot:   "session_started,session_ended",
		compactChildA: "session_started,session_ended",
		compactChildB: "session_started",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("session boundaries mismatch (-want +got):\n%s", diff)
	}
	active, err := os.ReadFile(filepath.Join(h.stateDir, "active-subagents", cli.HookSessionBoundStateFileName("claude", types.SessionID(compactRoot))))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(active), "toolu_a") || !strings.Contains(string(active), "toolu_b") {
		t.Fatalf("active subagents = %s, want only toolu_b", active)
	}
	if got := hookSpoolRecordPaths(t, h.stateDir); len(got) != 0 {
		t.Fatalf("spool records = %v, want none", got)
	}
}

func TestRootCLI_HookClaudeSubagentStop_LeavesOtherSubagentsRunning(t *testing.T) {
	h := newCompactHookHarness(t)
	h.startRootWith("toolu_b")
	// Workflow agents live in their own directory and name no tool use.
	workflowTranscript := filepath.Join(filepath.Dir(h.subagentTranscriptPath("w1")), "workflows", "wf_1", "agent-w1.jsonl")
	if err := os.MkdirAll(filepath.Dir(workflowTranscript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strings.TrimSuffix(workflowTranscript, ".jsonl")+".meta.json", []byte(`{"agentType":"workflow-subagent"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.run(`{"session_id":"`+compactRoot+`","agent_id":"w1","agent_type":"workflow-subagent","agent_transcript_path":"`+workflowTranscript+`"}`,
		"subagent-stop", "claude")

	want := map[string]string{
		compactRoot:                   "session_started",
		compactRoot + ":sub:agent-w1": "session_started,session_ended",
		compactChildB:                 "session_started",
	}
	if diff := cmp.Diff(want, h.eventSessions()); diff != "" {
		t.Fatalf("session boundaries mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookClaudeSubagentStop_EndsTheChildAfterItsMarkerWasCleared(t *testing.T) {
	h := newCompactHookHarness(t)
	h.startRootWith("toolu_a")
	h.linkSubagent("a1", "toolu_a")
	if err := os.RemoveAll(filepath.Join(h.stateDir, "active-subagents")); err != nil {
		t.Fatal(err)
	}
	h.stopSubagent("a1")

	want := map[string]string{compactRoot: "session_started", compactChildA: "session_started,session_ended"}
	if diff := cmp.Diff(want, h.eventSessions()); diff != "" {
		t.Fatalf("session boundaries mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookClaudeSubagentStop_InternalAgents(t *testing.T) {
	const agentChild = compactRoot + ":sub:agent-a1"
	tests := []struct {
		name string
		act  func(h *compactHookHarness)
		want map[string]string
	}{
		{
			name: "an agent the user never started records nothing",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.stopAgent("a1", "")
			},
			want: map[string]string{compactRoot: "session_started", compactChildB: "session_started"},
		},
		{
			name: "a typed agent with a missed start is recorded",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.stopAgent("a1", "reviewer")
			},
			want: map[string]string{compactRoot: "session_started", compactChildB: "session_started", agentChild: "session_started,session_ended"},
		},
		{
			name: "an untyped agent linked to a tool use is recorded",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_b")
				h.linkSubagent("a1", "toolu_a")
				h.stopAgent("a1", "")
			},
			want: map[string]string{compactRoot: "session_started", compactChildB: "session_started", compactChildA: "session_started,session_ended"},
		},
		{
			name: "an untyped agent with a running child ends it",
			act: func(h *compactHookHarness) {
				h.startRootWith("toolu_a")
				h.linkSubagent("a1", "toolu_a")
				h.stopAgent("a1", "")
			},
			want: map[string]string{compactRoot: "session_started,session_ended", compactChildA: "session_started,session_ended"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			tt.act(h)
			if diff := cmp.Diff(tt.want, h.eventSessions()); diff != "" {
				t.Fatalf("session boundaries mismatch (-want +got):\n%s", diff)
			}
			if got := hookSpoolRecordPaths(t, h.stateDir); len(got) != 0 {
				t.Fatalf("spool records = %v, want none", got)
			}
		})
	}
}

func TestRootCLI_HookClaudeSubagentCompact_WithoutASessionIsIgnored(t *testing.T) {
	h := newCompactHookHarness(t)
	h.linkSubagent("a1", "toolu_a")
	payload := `{"transcript_path":"` + h.transcriptPath() + `","source":"compact","agent_id":"a1","agent_type":"reviewer"}`
	h.run(payload, "session", "claude", "start")
	h.run(payload, "compact", "claude", "post-compact")

	if _, err := os.Stat(h.leasePath(":sub:toolu_a")); !os.IsNotExist(err) {
		t.Fatalf("lease for a child without a root exists: %v", err)
	}
	if diff := cmp.Diff(map[string]string{}, h.eventSessions()); diff != "" {
		t.Fatalf("session boundaries mismatch (-want +got):\n%s", diff)
	}
}

package cli_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/presentation/cli"
)

const (
	replayedSession = "22222222-6729-7bd1-bcfa-2e330f334de0"
	liveSession     = "33333333-6729-7bd1-bcfa-2e330f334de0"
)

var replayReceivedAt = time.Date(2026, 9, 1, 2, 3, 4, 0, time.UTC)

// spool stores a delivery that was received at the offset from
// replayReceivedAt but not recorded.
func (h *compactHookHarness) spool(offset time.Duration, command, client, action, payload string) {
	h.t.Helper()
	dir := filepath.Join(h.stateDir, "spool")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		h.t.Fatal(err)
	}
	receivedAt := replayReceivedAt.Add(offset)
	record, err := json.Marshal(map[string]any{
		"schema_version": 1, "command": command, "client": client, "action": action, "db_path": h.dbPath,
		"payload": payload, "created_at": receivedAt.Format(time.RFC3339Nano),
	})
	if err != nil {
		h.t.Fatal(err)
	}
	name := receivedAt.Format("20060102T150405.000000000Z") + "-" + command + ".json"
	if err := os.WriteFile(filepath.Join(dir, name), record, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// drain runs a live hook of another client, which replays the backlog.
func (h *compactHookHarness) drain() {
	h.t.Helper()
	h.run(`{"session_id":"`+liveSession+`","prompt":"drain"}`, "prompt", "gemini")
	left, err := filepath.Glob(filepath.Join(h.stateDir, "spool", "*.json"))
	if err != nil {
		h.t.Fatal(err)
	}
	for _, path := range left {
		data, _ := os.ReadFile(path)
		h.t.Errorf("record was not replayed: %s", data)
	}
	if h.t.Failed() {
		h.t.FailNow()
	}
}

func (h *compactHookHarness) queryStrings(query string, args ...any) []string {
	h.t.Helper()
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(query, args...)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			h.t.Fatal(err)
		}
		got = append(got, value)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return got
}

func TestRootCLI_HookReplay_KeepsTheTimeTheDeliveryWasReceived(t *testing.T) {
	h := newCompactHookHarness(t)
	id := `"session_id":"` + replayedSession + `"`
	h.spool(0, "session", "claude", "start", `{`+id+`,"source":"startup"}`)
	h.spool(1*time.Second, "prompt", "claude", "", `{`+id+`,"prompt":"hello"}`)
	h.spool(2*time.Second, "audit", "claude", "", `{`+id+`,"tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"ls"},"tool_response":{"stdout":"a"}}`)
	h.spool(3*time.Second, "subagent-start", "claude", "", `{`+id+`,"tool_use_id":"toolu_2","tool_name":"Agent","tool_input":{"subagent_type":"reviewer"}}`)
	h.spool(4*time.Second, "session", "claude", "end", `{`+id+`}`)
	before := time.Now().UTC()
	h.drain()

	at := func(offset time.Duration) string { return replayReceivedAt.Add(offset).Format(time.RFC3339) }
	want := []string{
		"session_started " + at(0),
		"prompt " + at(1*time.Second),
		"command_executed " + at(2*time.Second),
		"session_started " + at(3*time.Second),
		"session_ended " + at(4*time.Second),
	}
	got := h.queryStrings(`SELECT kind || ' ' || strftime('%Y-%m-%dT%H:%M:%SZ', created_at) FROM events WHERE session_id LIKE ? || '%' ORDER BY created_at`, replayedSession)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("event times mismatch (-want +got):\n%s", diff)
	}
	starts := h.queryStrings(`SELECT strftime('%Y-%m-%dT%H:%M:%SZ', started_at) FROM sessions WHERE session_id LIKE ? || '%' ORDER BY started_at`, replayedSession)
	if diff := cmp.Diff([]string{at(0), at(3 * time.Second)}, starts); diff != "" {
		t.Fatalf("session start times mismatch (-want +got):\n%s", diff)
	}

	live := h.queryStrings(`SELECT created_at FROM events WHERE session_id = ? AND kind = 'prompt'`, liveSession)
	if len(live) != 1 {
		t.Fatalf("live prompts = %v, want one", live)
	}
	liveAt, err := time.Parse(time.RFC3339Nano, live[0])
	if err != nil {
		t.Fatal(err)
	}
	if liveAt.Before(before) {
		t.Fatalf("live prompt time = %v, want at or after %v", liveAt, before)
	}
}

// Events without session_id are attributed to the per-process session, so the
// recorded session shows which session owns the process after a replay.
func TestRootCLI_HookReplay_ProcessState(t *testing.T) {
	start := func(id string) string { return `{"session_id":"` + id + `","source":"startup"}` }
	end := `{"session_id":"` + replayedSession + `"}`
	tests := []struct {
		name  string
		owner string
		spool func(h *compactHookHarness)
		want  []string
	}{
		{name: "end of another session keeps the process session", owner: liveSession, want: []string{liveSession}, spool: func(h *compactHookHarness) {
			h.spool(0, "session", "claude", "start", start(replayedSession))
			h.spool(time.Second, "session", "claude", "end", end)
		}},
		{name: "end of the process session clears it", owner: replayedSession, spool: func(h *compactHookHarness) {
			h.spool(0, "session", "claude", "end", end)
		}},
		{name: "start of another session keeps the process session", owner: liveSession, want: []string{liveSession}, spool: func(h *compactHookHarness) {
			h.spool(0, "session", "claude", "start", start(replayedSession))
		}},
		{name: "new start is used by a process without a session", want: []string{replayedSession}, spool: func(h *compactHookHarness) {
			h.spool(0, "session", "claude", "start", start(replayedSession))
		}},
		{name: "start of a registered session is not used by a process without a session", spool: func(h *compactHookHarness) {
			h.run(start(replayedSession), "session", "claude", "start")
			h.run(end, "session", "claude", "end")
			h.spool(0, "session", "claude", "start", start(replayedSession))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			if tt.owner != "" {
				h.run(start(tt.owner), "session", "claude", "start")
			}
			tt.spool(h)
			h.drain()
			h.run(`{"prompt":"without session"}`, "prompt", "claude")
			if diff := cmp.Diff(tt.want, h.promptSessions("without session")); diff != "" {
				t.Fatalf("prompt sessions mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRootCLI_HookReplay_WithoutSessionIDLeavesTheProcessSessionAlone(t *testing.T) {
	h := newCompactHookHarness(t)
	h.run(`{"session_id":"`+liveSession+`","source":"startup"}`, "session", "claude", "start")
	h.spool(0, "session", "claude", "end", `{"reason":"other"}`)
	h.spool(1*time.Second, "prompt", "claude", "", `{"prompt":"replayed without session"}`)
	h.run(`{"session_id":"`+liveSession+`","prompt":"drain"}`, "prompt", "gemini")
	if got := h.queryStrings(`SELECT session_id FROM events WHERE kind = 'session_ended'`); len(got) != 0 {
		t.Fatalf("ended sessions = %v, want none", got)
	}
	if got := h.promptSessions("replayed without session"); len(got) != 0 {
		t.Fatalf("replayed prompt sessions = %v, want none", got)
	}

	h.run(`{"prompt":"without session"}`, "prompt", "claude")
	if diff := cmp.Diff([]string{liveSession}, h.promptSessions("without session")); diff != "" {
		t.Fatalf("prompt sessions mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookReplay_OldSubagentStopFindsItsStart(t *testing.T) {
	h := newCompactHookHarness(t)
	id := `"session_id":"` + replayedSession + `"`
	h.spool(0, "session", "codex", "start", `{`+id+`,"source":"startup"}`)
	h.spool(1*time.Second, "subagent-start", "codex", "", `{`+id+`,"tool_use_id":"toolu_2","agent_type":"reviewer"}`)
	h.spool(2*time.Second, "audit", "codex", "", `{`+id+`,"tool_name":"Bash","tool_use_id":"toolu_3","tool_input":{"command":"ls"},"tool_response":{"stdout":"a"}}`)
	h.spool(3*time.Second, "subagent-stop", "codex", "", `{`+id+`}`)
	h.drain()

	child := replayedSession + ":sub:toolu_2"
	want := []string{"session_started " + child, "command_executed " + child, "session_ended " + child}
	got := h.queryStrings(`SELECT kind || ' ' || session_id FROM events WHERE session_id = ? ORDER BY created_at`, child)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("subagent events mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookReplay_OldSubagentAndLiveSubagentKeepTheirOwnWork(t *testing.T) {
	h := newCompactHookHarness(t)
	id := `"session_id":"` + replayedSession + `"`
	h.run(`{`+id+`,"source":"startup"}`, "session", "codex", "start")
	h.run(`{`+id+`,"tool_use_id":"toolu_live","agent_type":"reviewer"}`, "subagent-start", "codex")
	h.spool(0, "subagent-start", "codex", "", `{`+id+`,"tool_use_id":"toolu_old","agent_type":"reviewer"}`)
	h.spool(1*time.Second, "audit", "codex", "", `{`+id+`,"tool_name":"Bash","tool_use_id":"toolu_2","tool_input":{"command":"pwd"},"tool_response":{"stdout":"a"}}`)
	h.drain()

	h.run(`{`+id+`,"tool_name":"Bash","tool_use_id":"toolu_3","tool_input":{"command":"ls"},"tool_response":{"stdout":"a"}}`, "audit", "codex")
	got := h.queryStrings(`SELECT session_id FROM events WHERE kind = 'command_executed' ORDER BY created_at`)
	want := []string{replayedSession + ":sub:toolu_old", replayedSession + ":sub:toolu_live"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("audit sessions mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookReplay_DeferredGrokTranscriptKeepsTheTimeOfTheStop(t *testing.T) {
	h := newCompactHookHarness(t)
	jobPath := ""
	h.options = append(h.options, cli.WithHookGrokTranscriptLauncher(func(path string) error {
		jobPath = path
		return nil
	}))
	row := func(kind, text string) string {
		return `{"method":"session/update","params":{"update":{"sessionUpdate":"` + kind + `","content":{"type":"text","text":"` + text + `"}},"_meta":{"promptId":"prompt-1"}}}` + "\n"
	}
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	if err := os.WriteFile(path, []byte(row("user_message_chunk", "question")), 0o600); err != nil {
		t.Fatal(err)
	}
	h.spool(0, "grok", "", "stop", `{"sessionId":"`+replayedSession+`","promptId":"prompt-1","transcriptPath":"`+path+`"}`)
	h.drain()
	if jobPath == "" {
		t.Fatal("replayed Stop did not enqueue a transcript job")
	}
	if err := os.WriteFile(path, []byte(row("user_message_chunk", "question")+row("agent_message_chunk", "answer")), 0o600); err != nil {
		t.Fatal(err)
	}
	h.execute("", "grok", "transcript-worker", "--job", jobPath)

	got := h.queryStrings(`SELECT strftime('%Y-%m-%dT%H:%M:%SZ', created_at) FROM events WHERE kind = 'transcript'`)
	if diff := cmp.Diff([]string{replayReceivedAt.Format(time.RFC3339)}, got); diff != "" {
		t.Fatalf("transcript time mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookReplay_AntigravityKeepsTheProcessSession(t *testing.T) {
	invocation := func(id string) string {
		return `{"conversationId":"` + id + `","workspacePaths":["` + t.TempDir() + `"]}`
	}
	h := newCompactHookHarness(t)
	h.run(invocation(liveSession), "antigravity", "pre-invocation")
	h.spool(0, "antigravity", "", "pre-invocation", invocation(replayedSession))
	h.drain()
	if got := h.queryStrings(`SELECT session_id FROM sessions WHERE session_id = ?`, replayedSession); len(got) != 1 {
		t.Fatalf("replayed sessions = %v, want one", got)
	}

	h.run(`{"prompt":"without session"}`, "prompt", "antigravity")
	if diff := cmp.Diff([]string{liveSession}, h.promptSessions("without session")); diff != "" {
		t.Fatalf("prompt sessions mismatch (-want +got):\n%s", diff)
	}
}

func TestRootCLI_HookReplay_ClaudeTranscriptKeepsTheDeliveredTurn(t *testing.T) {
	turn := func(text string) string {
		return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"thought about ` + text + `"},{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	tests := []struct {
		name  string
		file  string
		reply string
		live  bool
		want  []string
	}{
		{name: "file moved on to a newer turn", file: turn("old reply") + turn("new reply"), reply: "old reply", want: []string{"old reply"}},
		{name: "newer turn contains the reply", file: turn("OK") + turn("NOT OK"), reply: "OK", want: []string{"OK"}},
		{name: "file still ends with the turn", file: turn("old reply"), reply: "old reply", want: []string{"thought about old reply", "old reply"}},
		{name: "payload carries no reply", file: turn("old reply"), want: []string{"thought about old reply", "old reply"}},
		{name: "live delivery reads the file", live: true, file: turn("file reply"), reply: "payload reply", want: []string{"thought about file reply", "file reply"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCompactHookHarness(t)
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(path, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			payload := fmt.Sprintf(`{"session_id":%q,"transcript_path":%q,"last_assistant_message":%q}`, replayedSession, path, tt.reply)
			if tt.live {
				h.run(payload, "transcript", "claude")
			} else {
				h.spool(0, "transcript", "claude", "", payload)
				h.drain()
			}

			bodies := h.queryStrings(`SELECT body FROM events WHERE kind = 'transcript'`)
			if len(bodies) != 1 {
				t.Fatalf("transcripts = %v, want one", bodies)
			}
			var envelope struct {
				Blocks []struct{ Text string }
			}
			if err := json.NewDecoder(strings.NewReader(bodies[0])).Decode(&envelope); err != nil {
				t.Fatalf("decode %s: %v", bodies[0], err)
			}
			var got []string
			for _, block := range envelope.Blocks {
				got = append(got, block.Text)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("transcript mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

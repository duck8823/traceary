package filesystem_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
)

const incrementSessionID = "increment-session"

// assertBlockedUsage checks that an unreadable record stops the read in front
// of it, is reported without its content, and does not fail the delivery.
func assertBlockedUsage(t *testing.T, progress application.UsageSourceProgress, err error, want, secret string) {
	t.Helper()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !strings.Contains(progress.BlockedReason, want) || progress.PendingBytes == 0 {
		t.Fatalf("progress = %+v, want blocked by %q", progress, want)
	}
	if secret != "" && (strings.Contains(progress.BlockedReason, secret) || strings.Contains(progress.Cursor.ParserState, secret)) {
		t.Fatalf("progress leaks transcript content: %+v", progress)
	}
}

// usageRead is the host-neutral part of one load.
type usageRead struct {
	records  []string
	boundary bool
	awaiting bool
	progress application.UsageSourceProgress
}

type usageIncrementHost struct {
	name  string
	path  func(home string) string
	lines []string
	load  func(t *testing.T, home string, maxBytes int64, maxLine int, cursor application.UsageSourceCursor) usageRead
}

func usageIncrementHosts() []usageIncrementHost {
	return []usageIncrementHost{
		{
			name: "claude",
			path: func(home string) string {
				return filepath.Join(home, ".claude", "projects", "project", incrementSessionID+".jsonl")
			},
			lines: []string{
				`{"type":"user","sessionId":"increment-session","message":{"content":"PRIVATE-PROMPT"}}`,
				`{"type":"assistant","sessionId":"increment-session","requestId":"r1","timestamp":"2026-07-23T01:00:00Z","message":{"id":"m1","usage":{"input_tokens":10,"output_tokens":1}}}`,
				`{"type":"assistant","sessionId":"increment-session","requestId":"r2","timestamp":"2026-07-23T01:00:01Z","message":{"id":"m2","usage":{"input_tokens":20,"output_tokens":2}}}`,
				`{"type":"assistant","sessionId":"increment-session","requestId":"r3","timestamp":"2026-07-23T01:00:02Z","message":{"id":"m3","usage":{"input_tokens":30,"output_tokens":3}}}`,
			},
			load: func(t *testing.T, home string, maxBytes int64, maxLine int, cursor application.UsageSourceCursor) usageRead {
				t.Helper()
				result, err := filesystem.NewClaudeUsageSourceForTest(
					func() (string, error) { return home, nil }, maxBytes, maxLine,
				).Load(context.Background(), application.ClaudeUsageLoadCriteria{SessionID: incrementSessionID, Cursor: cursor})
				if err != nil {
					t.Fatalf("Load() error = %v", err)
				}
				read := usageRead{boundary: result.BoundaryObserved, awaiting: result.AwaitingRecord, progress: result.Progress}
				for _, sample := range result.Samples {
					read.records = append(read.records, cmp.Diff(application.ClaudeUsageSample{}, sample))
				}
				return read
			},
		},
		{
			name: "codex",
			path: func(home string) string {
				return filepath.Join(home, ".codex", "sessions", "2026", "07", "23", "rollout-"+incrementSessionID+".jsonl")
			},
			lines: []string{
				`{"timestamp":"2026-07-23T01:00:00Z","type":"session_meta","payload":{"id":"increment-session","cli_version":"0.145.0"}}`,
				`{"timestamp":"2026-07-23T01:00:01Z","type":"turn_context","payload":{"turn_id":"t1","model":"gpt"}}`,
				`{"timestamp":"2026-07-23T01:00:02Z","type":"response_item","payload":{"text":"PRIVATE-PROMPT"}}`,
				`{"timestamp":"2026-07-23T01:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"total_tokens":12}}}}`,
				`{"timestamp":"2026-07-23T01:00:03Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1"}}`,
				`{"timestamp":"2026-07-23T01:00:04Z","type":"turn_context","payload":{"turn_id":"t2","model":"gpt"}}`,
				`{"timestamp":"2026-07-23T01:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":25,"total_tokens":30}}}}`,
				`{"timestamp":"2026-07-23T01:00:06Z","type":"event_msg","payload":{"type":"turn_aborted","turn_id":"t2"}}`,
			},
			load: func(t *testing.T, home string, maxBytes int64, maxLine int, cursor application.UsageSourceCursor) usageRead {
				t.Helper()
				t.Setenv("CODEX_HOME", "")
				result, err := filesystem.NewCodexUsageSourceForTest(
					func() (string, error) { return home, nil }, maxBytes, maxLine,
				).Load(context.Background(), application.CodexUsageLoadCriteria{SessionID: incrementSessionID, Cursor: cursor})
				if err != nil {
					t.Fatalf("Load() error = %v", err)
				}
				read := usageRead{boundary: result.BoundaryObserved, awaiting: result.AwaitingRecord, progress: result.Progress}
				for _, sample := range result.Samples {
					read.records = append(read.records, cmp.Diff(application.CodexUsageSample{}, sample))
				}
				return read
			},
		},
	}
}

func forEachUsageIncrementHost(t *testing.T, fn func(t *testing.T, host usageIncrementHost, home string, write func(string))) {
	t.Helper()
	for _, host := range usageIncrementHosts() {
		t.Run(host.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			home := t.TempDir()
			path := host.path(home)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			fn(t, host, home, func(body string) {
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

const (
	unlimitedUsageRead = int64(1 << 20)
	usageLineLimit     = 1 << 20
)

// Reading line by line crosses every state transition, including a Codex turn
// that is still active and the cumulative baseline of the following turn.
func TestUsageSource_ReadingInIncrementsEqualsReadingAtOnce(t *testing.T) {
	forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
		body := strings.Join(host.lines, "\n") + "\n"
		write(body)
		want := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{})

		var got usageRead
		var records []string
		reads := 0
		for ; reads == 0 || got.progress.PendingBytes > 0; reads++ {
			got = host.load(t, home, 1, usageLineLimit, got.progress.Cursor)
			records = append(records, got.records...)
		}
		if reads != len(host.lines) {
			t.Fatalf("reads = %d, want one per line (%d)", reads, len(host.lines))
		}
		if diff := cmp.Diff(want.records, records); diff != "" {
			t.Fatalf("records mismatch (-want +got):\n%s", diff)
		}
		if got.boundary != want.boundary || got.progress.Cursor.Offset != int64(len(body)) {
			t.Fatalf("last read = %+v, want boundary %t at %d", got, want.boundary, len(body))
		}
		if strings.Contains(got.progress.Cursor.ParserState, "PRIVATE") {
			t.Fatalf("saved state contains transcript content: %s", got.progress.Cursor.ParserState)
		}
	})
}

func TestUsageSource_ResumeReadsOnlyAppendedRecords(t *testing.T) {
	forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
		body := strings.Join(host.lines, "\n") + "\n"
		write(body)
		first := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{})
		second := host.load(t, home, unlimitedUsageRead, usageLineLimit, first.progress.Cursor)
		if len(second.records) != 0 || !second.boundary {
			t.Fatalf("second read = %+v, want no records and the boundary kept", second)
		}
		if diff := cmp.Diff(first.progress, second.progress); diff != "" {
			t.Fatalf("progress of an unchanged source moved (-first +second):\n%s", diff)
		}
	})
}

func TestUsageSource_RestartsWhenTheSavedPositionIsNotUsable(t *testing.T) {
	tests := []struct {
		name   string
		body   func(original string) string
		cursor func(application.UsageSourceCursor) application.UsageSourceCursor
	}{
		{name: "source was truncated below the cursor", body: func(s string) string { return s[:strings.LastIndex(strings.TrimSuffix(s, "\n"), "\n")+1] }},
		{name: "source was replaced", body: func(s string) string { return strings.Replace(s, "increment-session", "increment-session ", 1) + "\n" }},
		{name: "state has another schema", cursor: func(c application.UsageSourceCursor) application.UsageSourceCursor {
			c.ParserState = `{"schema":999}`
			return c
		}},
		{name: "state is unreadable", cursor: func(c application.UsageSourceCursor) application.UsageSourceCursor {
			c.ParserState = "{"
			return c
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
				body := strings.Join(host.lines, "\n") + "\n"
				write(body)
				cursor := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{}).progress.Cursor
				if tt.body != nil {
					write(tt.body(body))
				}
				if tt.cursor != nil {
					cursor = tt.cursor(cursor)
				}
				want := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{})
				got := host.load(t, home, unlimitedUsageRead, usageLineLimit, cursor)
				if len(got.records) == 0 {
					t.Fatal("restarted read returned no records")
				}
				if diff := cmp.Diff(want.records, got.records); diff != "" {
					t.Fatalf("records mismatch (-want +got):\n%s", diff)
				}
			})
		})
	}
}

func TestUsageSource_WaitsForARecordStillBeingWritten(t *testing.T) {
	forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
		last := host.lines[len(host.lines)-1]
		complete := strings.Join(host.lines[:len(host.lines)-1], "\n") + "\n"
		write(complete + last[:len(last)/2])
		partial := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{})
		if !partial.awaiting || partial.progress.Unfinished() || partial.progress.Cursor.Offset != int64(len(complete)) {
			t.Fatalf("partial read = %+v, want to wait at %d", partial, len(complete))
		}
		// A complete record without its newline is usable: hosts may exit there.
		write(complete + last)
		rest := host.load(t, home, unlimitedUsageRead, usageLineLimit, partial.progress.Cursor)
		if len(rest.records) != 1 || rest.awaiting {
			t.Fatalf("completed read = %+v, want the last record once", rest)
		}
		write(complete + last + "\n")
		after := host.load(t, home, unlimitedUsageRead, usageLineLimit, rest.progress.Cursor)
		if len(after.records) != 0 || after.progress.Unfinished() {
			t.Fatalf("read after the newline = %+v, want nothing new", after)
		}
	})
}

func TestUsageSource_KeepsRecordsBeforeAnUnreadableLine(t *testing.T) {
	forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
		readable := strings.Join(host.lines, "\n") + "\n"
		write(readable + strings.Repeat("x", 4096) + "\n")
		first := host.load(t, home, unlimitedUsageRead, 2048, application.UsageSourceCursor{})
		assertBlockedUsage(t, first.progress, nil, "line exceeds 2048-byte limit", "xxx")
		if len(first.records) == 0 || first.progress.Cursor.Offset != int64(len(readable)) {
			t.Fatalf("read = %+v, want the readable records and a cursor at %d", first, len(readable))
		}
		again := host.load(t, home, unlimitedUsageRead, 2048, first.progress.Cursor)
		if diff := cmp.Diff(first.progress, again.progress); diff != "" {
			t.Fatalf("blocked position moved (-first +again):\n%s", diff)
		}
	})
}

// Which records are additive depends on their order in the file only. Reading it
// at once, line by line, or again after a lost position gives the same answer.
func TestClaudeUsageSource_AccountsCallsAndRunSummaryByFileOrder(t *testing.T) {
	const (
		call       = `{"type":"assistant","sessionId":"increment-session","requestId":"r1","timestamp":"2026-07-23T01:00:00Z","message":{"id":"m1","usage":{"input_tokens":10,"output_tokens":1}}}`
		later      = `{"type":"assistant","sessionId":"increment-session","requestId":"r2","timestamp":"2026-07-23T01:00:02Z","message":{"id":"m2","usage":{"input_tokens":20,"output_tokens":2}}}`
		noCounters = `{"type":"assistant","sessionId":"increment-session","requestId":"r1","timestamp":"2026-07-23T01:00:00Z","message":{"id":"m1"}}`
		summary    = `{"type":"result","session_id":"increment-session","timestamp":"2026-07-23T01:00:01Z","usage":{"input_tokens":10,"output_tokens":1}}`
	)
	callScope, runScope := types.UsageScopeCall, types.UsageScopeRun
	for _, tt := range []struct {
		name   string
		lines  []string
		mode   application.ClaudeUsageCaptureMode
		scopes []types.UsageScope
	}{
		{"summary after a call is ignored", []string{call, summary, later}, application.ClaudeUsageModeTranscriptCalls, []types.UsageScope{callScope, callScope}},
		{"summary before a call is additive", []string{summary, call}, application.ClaudeUsageModeOneShotStream, []types.UsageScope{runScope, callScope}},
		{"summary after a call without counters is additive", []string{noCounters, summary}, application.ClaudeUsageModeOneShotStream, []types.UsageScope{runScope, callScope}},
		{"counters in a re-emitted call still rule out the summary", []string{noCounters, call, summary}, application.ClaudeUsageModeTranscriptCalls, []types.UsageScope{callScope}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			home := t.TempDir()
			source := filesystem.NewClaudeUsageSourceForTest(func() (string, error) { return home, nil }, unlimitedUsageRead, usageLineLimit)
			load := func(cursor application.UsageSourceCursor) application.ClaudeUsageLoadResult {
				t.Helper()
				result, err := source.Load(context.Background(), application.ClaudeUsageLoadCriteria{SessionID: incrementSessionID, Cursor: cursor})
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			var cursor application.UsageSourceCursor
			var split application.ClaudeUsageLoadResult
			seen := make(map[string]types.UsageScope)
			for i := range tt.lines {
				writeClaudeUsageFixture(t, home, incrementSessionID, strings.Join(tt.lines[:i+1], "\n")+"\n")
				split = load(cursor)
				cursor = split.Progress.Cursor
				for _, sample := range split.Samples {
					seen[sample.RecordID] = sample.Scope
				}
			}
			whole := load(application.UsageSourceCursor{})
			var scopes []types.UsageScope
			wholeSeen := make(map[string]types.UsageScope)
			for _, sample := range whole.Samples {
				scopes = append(scopes, sample.Scope)
				wholeSeen[sample.RecordID] = sample.Scope
			}
			if diff := cmp.Diff(tt.scopes, scopes); diff != "" {
				t.Fatalf("samples mismatch (-want +got):\n%s", diff)
			}
			if whole.Mode != tt.mode || split.Mode != tt.mode {
				t.Fatalf("mode: whole = %s, split = %s, want %s", whole.Mode, split.Mode, tt.mode)
			}
			if diff := cmp.Diff(wholeSeen, seen); diff != "" {
				t.Fatalf("split reads differ from one read (-whole +split):\n%s", diff)
			}
		})
	}
}

func TestCodexUsageSource_BlocksOnOversizedTurnIdentity(t *testing.T) {
	forEachUsageIncrementHost(t, func(t *testing.T, host usageIncrementHost, home string, write func(string)) {
		if host.name != "codex" {
			t.Skip("Codex rollouts only")
		}
		turnID := strings.Repeat("a", 129)
		for _, line := range []string{
			`{"timestamp":"2026-07-23T01:00:09Z","type":"turn_context","payload":{"turn_id":"` + turnID + `","model":"m"}}`,
			`{"timestamp":"2026-07-23T01:00:09Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"` + turnID + `"}}`,
		} {
			write(strings.Join(host.lines, "\n") + "\n" + line + "\n")
			read := host.load(t, home, unlimitedUsageRead, usageLineLimit, application.UsageSourceCursor{})
			assertBlockedUsage(t, read.progress, nil, "turn identity exceeds 128 bytes", "aaa")
		}
	})
}

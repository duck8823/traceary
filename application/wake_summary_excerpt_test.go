package application_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
)

const excerptFooter = "\nShortened. Full text: traceary context --handoff --session-id sess-1"

func TestWakeSummaryExcerpt(t *testing.T) {
	t.Parallel()

	filler := strings.Repeat("detail ", 400)
	compaction := "<summary>\n1. Primary Request and Intent:\n   Ship the importer.\n\n" +
		"2. Key Technical Concepts:\n" + filler + "\n" +
		"3. Files and Code Sections:\n" + filler + "\n" +
		"7. Pending Tasks:\n   - Write the migration note.\n\n" +
		"8. Current Work:\n   The parser is merged.\n\n" +
		"9. Optional Next Step:\n   Ask for a review.\n</summary>"

	tests := []struct {
		name      string
		summary   string
		sessionID string
		maxBytes  int64
		want      string
	}{
		{
			name:      "compaction summary gives purpose, change and remaining work",
			summary:   compaction,
			sessionID: "sess-1",
			maxBytes:  600,
			want: "Primary Request and Intent: Ship the importer.\n" +
				"Current Work: The parser is merged.\n" +
				"Pending Tasks: - Write the migration note." + excerptFooter,
		},
		{
			name: "markdown headings and subheadings stay in their section",
			summary: "## 1. Primary Request and Intent\nShip it.\n### Constraints\nNo new table.\n" +
				"## 2. Key Technical Concepts\n" + filler,
			sessionID: "sess-1",
			maxBytes:  400,
			want:      "Primary Request and Intent: Ship it.\n### Constraints\nNo new table." + excerptFooter,
		},
		{
			name:      "agent summary shares room and leaves short sections whole",
			summary:   "Motivation: Short reason.\nThe change: " + strings.Repeat("c", 900) + "\nHow it went: Tests pass.",
			sessionID: "sess-1",
			maxBytes:  300,
			want: "Motivation: Short reason.\nThe change: " +
				strings.Repeat("c", 300-len(excerptFooter)-len("Motivation: Short reason.\nThe change: \nHow it went: Tests pass.")-len("…")) +
				"…\nHow it went: Tests pass." + excerptFooter,
		},
		{
			name:      "summary without known sections uses its beginning",
			summary:   strings.Repeat("b", 900),
			sessionID: "sess-1",
			maxBytes:  300,
			want:      strings.Repeat("b", 300-len(excerptFooter)-len("…")) + "…" + excerptFooter,
		},
		{
			name:      "session id that needs quoting gets no command",
			summary:   strings.Repeat("b", 900),
			sessionID: "a; rm -rf b",
			maxBytes:  300,
			want:      strings.Repeat("b", 300-len("…")) + "…",
		},
		{
			name:      "small room keeps the summary instead of the command",
			summary:   strings.Repeat("b", 900),
			sessionID: "sess-1",
			maxBytes:  100,
			want:      strings.Repeat("b", 100-len("…")) + "…",
		},
		{
			name: "an unknown heading of the same level ends the section",
			summary: "## Motivation\nWhy.\n## Background\n" + filler +
				"\n### **Pending Tasks:**\nNone.",
			sessionID: "sess-1",
			maxBytes:  400,
			want:      "Motivation: Why.\nPending Tasks: None." + excerptFooter,
		},
		{
			name:      "a comment in a code block does not end the section",
			summary:   "## Motivation\n```sh\n# build\nmake\n```\nWhy.\n## Background\n" + filler,
			sessionID: "sess-1",
			maxBytes:  400,
			want:      "Motivation: ```sh\n# build\nmake\n```\nWhy." + excerptFooter,
		},
		{
			name:      "bold numbered titles",
			summary:   "**1. Primary Request and Intent:**\nShip it.\n**2. Key Technical Concepts:**\n" + filler,
			sessionID: "sess-1",
			maxBytes:  400,
			want:      "Primary Request and Intent: Ship it." + excerptFooter,
		},
		{
			name:      "Japanese titles",
			summary:   "目的: 取り込みを出す。\n変更点: 解析を追加。\n検証: " + filler + "\n残り: 移行メモ。",
			sessionID: "sess-1",
			maxBytes:  400,
			want:      "目的: 取り込みを出す。\n変更点: 解析を追加。\n残り: 移行メモ。" + excerptFooter,
		},
		{name: "text that fits without its wrapper is whole", summary: "<summary>\n    \n fits </summary>", sessionID: "sess-1", maxBytes: 4, want: "fits"},
		{name: "wrapper without text", summary: "<summary>   </summary>", sessionID: "sess-1", maxBytes: 10, want: ""},
		{name: "blank summary", summary: " \n", sessionID: "sess-1", maxBytes: 300, want: ""},
		{name: "no room", summary: strings.Repeat("b", 900), sessionID: "sess-1", maxBytes: 3, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := application.WakeSummaryExcerpt(tt.summary, tt.sessionID, tt.maxBytes)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("WakeSummaryExcerpt() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWakeSummaryExcerpt_NeverExceedsRoomOrCutsACharacter(t *testing.T) {
	t.Parallel()

	summaries := map[string]string{
		"sections":    "Motivation: " + strings.Repeat("目的を日本語で書く。", 60) + "\nThe change: " + strings.Repeat("変更😀", 60) + "\nHow it went: 完了",
		"no sections": strings.Repeat("見出しのない要約😀", 80),
	}
	for name, summary := range summaries {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for room := int64(-1); room <= 1200; room++ {
				got := application.WakeSummaryExcerpt(summary, "sess-1", room)
				if int64(len(got)) > max(room, 0) {
					t.Fatalf("room=%d: got %d bytes", room, len(got))
				}
				if !utf8.ValidString(got) {
					t.Fatalf("room=%d: invalid UTF-8: %q", room, got)
				}
				if room >= 200 && got == "" {
					t.Fatalf("room=%d: empty excerpt", room)
				}
			}
		})
	}
}

func TestWakeSummaryExcerpt_LeavesOutAskedFacts(t *testing.T) {
	t.Parallel()
	got := application.WakeSummaryExcerpt("<summary>\nShip it.\n</summary>\n\nAsked to remember: Use tabs", "sess-1", 600)
	if diff := cmp.Diff("Ship it.", got); diff != "" {
		t.Fatalf("WakeSummaryExcerpt() mismatch (-want +got):\n%s", diff)
	}
}

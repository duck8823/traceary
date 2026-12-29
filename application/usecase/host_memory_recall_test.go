package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application/redaction"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
)

type hostMemorySourceStub struct {
	load  apptypes.HostMemoryLoad
	err   error
	calls int
}

func (s *hostMemorySourceStub) Load(context.Context, []string) (apptypes.HostMemoryLoad, error) {
	s.calls++
	return s.load, s.err
}

func hostMemoryAt(host, title string, minute int) apptypes.HostMemoryEntry {
	return apptypes.HostMemoryEntry{
		Host: host, Title: title, Source: "~/" + title + ".md", Description: "about " + title, Text: "body of " + title,
		UpdatedAt: time.Date(2026, 12, 1, 9, minute, 0, 0, time.UTC),
	}
}

func searchHostMemory(t *testing.T, query string, patterns []string, entries ...apptypes.HostMemoryEntry) apptypes.HostMemoryPage {
	t.Helper()
	recall := usecase.NewHostMemoryRecall(&hostMemorySourceStub{load: apptypes.HostMemoryLoad{Entries: entries}}, patterns, nil)
	page, err := recall.Search(context.Background(), []string{"/repo"}, query)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	return page
}

func TestHostMemoryRecall_SearchMatches(t *testing.T) {
	entry := apptypes.HostMemoryEntry{Host: "codex", Title: "Release", Description: "How to publish", Text: "Push the tag.\nThen wait for CI."}
	tests := map[string]struct {
		query string
		want  []string
	}{
		"text, ignoring case":            {"PUSH", []string{"Push the tag. Then wait for CI."}},
		"description":                    {"publish", []string{"How to publish"}},
		"title only":                     {"release", []string{"How to publish"}},
		"no match":                       {"rollback", nil},
		"blank":                          {"  ", nil},
		"pattern characters are literal": {"t.g", nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, entry := range searchHostMemory(t, tt.query, nil, entry).Entries() {
				got = append(got, entry.Text)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("texts mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHostMemoryRecall_LimitsAndOrder(t *testing.T) {
	var entries []apptypes.HostMemoryEntry
	for i := range 5 {
		entries = append(entries, hostMemoryAt("claude", fmt.Sprintf("claude%d", i), 10+i))
	}
	entries = append(entries, hostMemoryAt("codex", "codex0", 0), hostMemoryAt("codex", "codex1", 1))
	recall := usecase.NewHostMemoryRecall(&hostMemorySourceStub{load: apptypes.HostMemoryLoad{Entries: entries, Skipped: 4}}, nil, nil)
	page, err := recall.Latest(context.Background(), []string{"/repo"})
	if err != nil {
		t.Fatalf("Latest() error = %v", err)
	}
	titles := func(page apptypes.HostMemoryPage) string {
		var titles []string
		for _, entry := range page.Entries() {
			titles = append(titles, entry.Title)
		}
		return strings.Join(titles, " ")
	}
	if got, want := titles(page), "claude4 claude3 claude2 codex1 codex0"; got != want {
		t.Errorf("titles = %q, want %q", got, want)
	}
	if page.Omitted() != 2 || page.Skipped() != 4 {
		t.Errorf("omitted = %d, skipped = %d, want 2 and 4", page.Omitted(), page.Skipped())
	}
	if got := page.Entries()[0].Text; got != "about claude4" {
		t.Errorf("text = %q, want the description", got)
	}
	two := page.Take(2)
	if got, want := titles(two), "claude4 codex1"; got != want || two.Omitted() != 5 {
		t.Errorf("Take(2) = %q omitted %d, want %q and 5", got, two.Omitted(), want)
	}
}

func TestHostMemoryRecall_CutsBetweenCharacters(t *testing.T) {
	page := searchHostMemory(t, "目印", nil, apptypes.HostMemoryEntry{
		Host: "claude", Title: strings.Repeat("題", 100), Text: strings.Repeat("前", 200) + "目印" + strings.Repeat("後", 200),
	})
	entry := page.Entries()[0]
	if len(entry.Title) > 120 || len(entry.Text) > 240 || !utf8.ValidString(entry.Title+entry.Text) {
		t.Fatalf("title %d bytes, text %d bytes, want at most 120 and 240 of valid text", len(entry.Title), len(entry.Text))
	}
	if !strings.HasPrefix(entry.Text, "...") || !strings.HasSuffix(entry.Text, "...") || !strings.Contains(entry.Text, "目印") {
		t.Fatalf("text = %q, want the match with both cuts marked", entry.Text)
	}
}

func TestHostMemoryRecall_Secrets(t *testing.T) {
	const secret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	tests := map[string]string{
		"plain":                              "set token=" + secret + " end",
		"across the cut":                     strings.Repeat("x ", 105) + "token=" + secret + " end",
		"value split by an invisible letter": "set token=" + secret[:12] + "\u200b" + secret[12:] + " end",
		"name split by an invisible letter":  "set to\u200bken=" + secret + " end",
		"name split by an escape sequence":   "set to\x1b[0mken=" + secret + " end",
		"header on its own line":             "set\nAuthorization: Bearer " + secret + "\nend",
		"in a URL":                           "see https://user:" + secret + "@example.com/x end",
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			entry := apptypes.HostMemoryEntry{Host: "codex", Title: "notes " + text, Description: text, Text: text}
			for _, query := range []string{"notes", "token", "https", "x"} {
				for _, got := range searchHostMemory(t, query, nil, entry).Entries() {
					if strings.Contains(got.Title+got.Text, secret[:10]) {
						t.Fatalf("search %q shows part of the secret: %q / %q", query, got.Title, got.Text)
					}
				}
			}
			if page := searchHostMemory(t, secret[4:16], nil, entry); page.Len() != 0 || page.Omitted() != 0 {
				t.Fatal("a search confirms part of the secret")
			}
		})
	}
	t.Run("configured pattern", func(t *testing.T) {
		entry := apptypes.HostMemoryEntry{Host: "codex", Title: "notes", Text: "the codename is bluebird"}
		if page := searchHostMemory(t, "bluebird", []string{"bluebird"}, entry); page.Len() != 0 {
			t.Fatal("a search confirms a configured secret")
		}
	})
	t.Run("structured rule", func(t *testing.T) {
		source := &hostMemorySourceStub{load: apptypes.HostMemoryLoad{Entries: []apptypes.HostMemoryEntry{{Host: "codex", Title: "notes", Text: "bluebird"}}}}
		recall := usecase.NewHostMemoryRecall(source, nil, []redaction.RuleConfig{{Name: "codename", Type: "regex", Pattern: "bluebird"}})
		page, err := recall.Search(context.Background(), []string{"/repo"}, "bluebird")
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if page.Len() != 0 {
			t.Fatal("a search confirms a configured secret")
		}
	})
}

func TestHostMemoryRecall_RemovesTerminalText(t *testing.T) {
	tests := map[string]string{
		"color":                    "a\x1b[31mb\x1b[0mc",
		"one-byte introducer":      "a\u009b31mbc",
		"window title":             "a\x1b]0;title\x07bc",
		"link":                     "a\x1b]8;;https://example.com\x1b\\b\x1b]8;;\x1b\\c",
		"charset":                  "a\x1b(Bbc",
		"control characters":       "a\x00b\x08\x7fc",
		"direction and zero width": "a\u202eb\u200b\ufeffc",
		"tags":                     "a\U000E0041bc",
		"split sequence":           "a\x1b\u200b[31mbc",
		"invalid bytes":            "a\xffb\xfec",
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			got := searchHostMemory(t, "abc", nil, apptypes.HostMemoryEntry{Host: "codex", Title: value, Text: value, Source: value}).Entries()
			if len(got) != 1 || got[0].Title != "abc" || got[0].Text != "abc" || got[0].Source != "abc" {
				t.Fatalf("entries = %q, want abc", got)
			}
		})
	}
	t.Run("line breaks become spaces", func(t *testing.T) {
		got := searchHostMemory(t, "HOST", nil, apptypes.HostMemoryEntry{Host: "codex", Title: "t", Text: "a\r\nHOST\u2028MEMORY\tb"}).Entries()
		if got[0].Text != "a HOST MEMORY b" {
			t.Fatalf("text = %q", got[0].Text)
		}
	})
}

func TestHostMemoryRecall_WithoutRepositoryOrOnFailure(t *testing.T) {
	source := &hostMemorySourceStub{err: errors.New("broken")}
	recall := usecase.NewHostMemoryRecall(source, nil, nil)
	if _, err := recall.Search(context.Background(), nil, "q"); err != nil || source.calls != 0 {
		t.Fatalf("err = %v, calls = %d, want no read without roots", err, source.calls)
	}
	if _, err := recall.Latest(context.Background(), []string{"/repo"}); err == nil {
		t.Fatal("Latest() error = nil, want the read error")
	}
}

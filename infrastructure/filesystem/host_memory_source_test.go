package filesystem

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	apptypes "github.com/duck8823/traceary/application/types"
)

type hostMemoryFixture struct {
	t    *testing.T
	home string
	root string
}

func newHostMemoryFixture(t *testing.T) hostMemoryFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	f := hostMemoryFixture{t: t, home: filepath.Join(base, "home"), root: filepath.Join(base, "work", "my.repo")}
	f.mkdir(f.home)
	f.mkdir(filepath.Join(f.root, ".git"))
	return f
}

func (f hostMemoryFixture) mkdir(path string) {
	f.t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f hostMemoryFixture) write(path, content string) string {
	f.t.Helper()
	f.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f hostMemoryFixture) claudeDir(root string) string {
	return filepath.Join(f.home, ".claude", "projects", strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(root), "memory")
}

func (f hostMemoryFixture) codexDir() string { return filepath.Join(f.home, ".codex", "memories") }

func (f hostMemoryFixture) load(roots ...string) apptypes.HostMemoryLoad {
	f.t.Helper()
	if len(roots) == 0 {
		roots = []string{f.root}
	}
	source := newHostMemorySourceWithHomeDir(func() (string, error) { return f.home, nil })
	load, err := source.Load(context.Background(), roots)
	if err != nil {
		f.t.Fatalf("Load() error = %v", err)
	}
	return load
}

func hostMemoryTitles(load apptypes.HostMemoryLoad) []string {
	titles := []string{}
	for _, entry := range load.Entries {
		titles = append(titles, entry.Title)
	}
	return titles
}

func rolloutSummary(cwd, title string) string {
	return "thread_id: 1\nupdated_at: 2026-07-25T12:36:28+00:00\ncwd: " + cwd + "\n\n# " + title + "\n\nbody\n"
}

func TestHostMemorySource_ReadsBothHosts(t *testing.T) {
	f := newHostMemoryFixture(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	claude := f.write(filepath.Join(f.claudeDir(f.root), "release.md"),
		"---\nname: release\ndescription: \"How to \\\"release\\\"\"\nmetadata:\n  type: project\n---\n\nPush the tag.\n")
	f.write(filepath.Join(f.claudeDir(f.root), "MEMORY.md"), "- index")
	f.write(filepath.Join(f.claudeDir(f.root), "plain.txt"), "not Markdown")
	index := f.write(filepath.Join(f.codexDir(), "MEMORY.md"),
		"# About this file\napplies_to: cwd="+f.root+"\n# Task Group: Release workflow\nscope: tags\napplies_to: cwd="+f.root+"; reuse_rule=x\n\n## Task 1\napplies_to: free text\ndetail\n# Notes\nnot in the group\n")
	f.write(filepath.Join(f.codexDir(), "traceary.md"), "cwd: "+f.root+"\n\n# written by Traceary\n")
	rollout := f.write(filepath.Join(f.codexDir(), "rollout_summaries", "a.md"), rolloutSummary(f.root, "Fix CI"))
	for _, path := range []string{claude, index, rollout} {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	want := apptypes.HostMemoryLoad{Entries: []apptypes.HostMemoryEntry{
		{Host: "claude", Source: displayPath(f.home, claude), UpdatedAt: at, Title: "release", Description: `How to "release"`, Text: "\nPush the tag.\n"},
		{Host: "codex", Source: "~/.codex/memories/MEMORY.md", UpdatedAt: at, Title: "Release workflow", Description: "tags", Text: "\n## Task 1\napplies_to: free text\ndetail"},
		{Host: "codex", Source: "~/.codex/memories/rollout_summaries/a.md", UpdatedAt: time.Date(2026, 7, 25, 12, 36, 28, 0, time.UTC), Title: "Fix CI", Text: "\nbody\n"},
	}}
	if diff := cmp.Diff(want, f.load()); diff != "" {
		t.Fatalf("Load() mismatch (-want +got):\n%s", diff)
	}
}

func TestHostMemorySource_CodexOwnership(t *testing.T) {
	f := newHostMemoryFixture(t)
	other := filepath.Join(filepath.Dir(f.root), "other")
	nested := filepath.Join(f.root, "vendor", "nested")
	linked := filepath.Join(filepath.Dir(f.root), "linked")
	inside := filepath.Join(f.root, "docs")
	f.mkdir(filepath.Join(other, ".git"))
	f.mkdir(filepath.Join(nested, ".git"))
	f.mkdir(inside)
	f.write(filepath.Join(linked, ".git"), "gitdir: elsewhere\n")
	alias := filepath.Join(filepath.Dir(f.root), "alias")
	escape := filepath.Join(f.root, "escape")
	for link, target := range map[string]string{alias: f.root, escape: other} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}

	tests := map[string]struct {
		appliesTo string
		want      bool
	}{
		"root":                          {"cwd=" + f.root, true},
		"root with a rule":              {"cwd=" + f.root + "; reuse_rule=same repo", true},
		"directory in the root":         {"cwd=" + inside, true},
		"link to the root":              {"cwd=" + alias, true},
		"linked worktree":               {"cwd=" + linked, true},
		"other repository":              {"cwd=" + other, false},
		"nested repository":             {"cwd=" + nested, false},
		"link out of the root":          {"cwd=" + escape, false},
		"directory outside any repo":    {"cwd=" + f.home, false},
		"deleted path":                  {"cwd=" + filepath.Join(f.root, "gone"), false},
		"several paths":                 {"cwd=" + f.root + " and " + other, false},
		"second cwd after a semicolon":  {"cwd=" + f.root + "; cwd=" + other, false},
		"words after the path":          {"cwd=" + f.root + " and nearby workspaces", false},
		"label":                         {"cwd=my.repo", false},
		"no cwd":                        {f.root, false},
		"two applies_to lines":          {"cwd=" + f.root + "\napplies_to: cwd=" + other, false},
		"applies_to only below heading": {"\n## Task\napplies_to: cwd=" + f.root, false},
	}
	groups := map[string]struct {
		content string
		want    bool
	}{
		"after an introduction and the scope": {"\nIntroduction.\nscope: tags\napplies_to: cwd=" + f.root + "\n", true},
		"quoted in the text":                  {"\nExample:\napplies_to: cwd=" + f.root + "\n", false},
		"quoted after a blank line":           {"scope: tags\n\napplies_to: cwd=" + f.root + "\n", false},
	}
	for name, tt := range groups {
		t.Run(name, func(t *testing.T) {
			f.write(filepath.Join(f.codexDir(), "MEMORY.md"), "# Task Group: found\n"+tt.content)
			if got := len(f.load().Entries) == 1; got != tt.want {
				t.Fatalf("shown = %v, want %v", got, tt.want)
			}
		})
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f.write(filepath.Join(f.codexDir(), "MEMORY.md"), "# Task Group: found\napplies_to: "+tt.appliesTo+"\n\ntext\n")
			if got := len(f.load(f.root, linked).Entries) == 1; got != tt.want {
				t.Fatalf("shown = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("rollout summaries", func(t *testing.T) {
		f.write(filepath.Join(f.codexDir(), "MEMORY.md"), "")
		dir := filepath.Join(f.codexDir(), "rollout_summaries")
		f.write(filepath.Join(dir, "own.md"), rolloutSummary(f.root, "own"))
		f.write(filepath.Join(dir, "other.md"), rolloutSummary(other, "other"))
		f.write(filepath.Join(dir, "twice.md"), "cwd: "+other+"\n"+rolloutSummary(f.root, "twice"))
		f.write(filepath.Join(dir, "body.md"), "thread_id: 1\n\ncwd: "+f.root+"\n")
		if diff := cmp.Diff([]string{"own"}, hostMemoryTitles(f.load())); diff != "" {
			t.Fatalf("titles mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestHostMemorySource_Locations(t *testing.T) {
	t.Run("no directory is an empty result", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		if diff := cmp.Diff(apptypes.HostMemoryLoad{}, f.load()); diff != "" {
			t.Fatalf("Load() mismatch (-want +got):\n%s", diff)
		}
	})
	t.Run("another workspace is not read from Claude Code", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		f.write(filepath.Join(f.claudeDir(f.root+"-other"), "a.md"), "other")
		if got := f.load(); len(got.Entries) != 0 {
			t.Fatalf("entries = %v, want none", got.Entries)
		}
	})
	t.Run("every root is read from Claude Code", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		linked := f.root + "_linked"
		f.write(filepath.Join(f.claudeDir(f.root), "a.md"), "a")
		f.write(filepath.Join(f.claudeDir(linked), "b.md"), "b")
		if got := f.load(f.root, linked); len(got.Entries) != 2 {
			t.Fatalf("entries = %v, want two", got.Entries)
		}
	})
	t.Run("configured directories replace the defaults", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		claude, codex := filepath.Join(f.home, "c"), filepath.Join(f.home, "x")
		t.Setenv("CLAUDE_CONFIG_DIR", claude)
		t.Setenv("CODEX_HOME", codex)
		f.write(filepath.Join(f.claudeDir(f.root), "default.md"), "default")
		f.write(filepath.Join(claude, "projects", filepath.Base(filepath.Dir(f.claudeDir(f.root))), "memory", "custom.md"), "custom")
		f.write(filepath.Join(codex, "memories_v2", "MEMORY.md"), "# Task Group: v2\napplies_to: cwd="+f.root+"\n")
		if diff := cmp.Diff([]string{"custom", "v2"}, hostMemoryTitles(f.load())); diff != "" {
			t.Fatalf("titles mismatch (-want +got):\n%s", diff)
		}
	})
	t.Run("memories hides memories_v2", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		f.mkdir(f.codexDir())
		f.write(filepath.Join(f.home, ".codex", "memories_v2", "MEMORY.md"), "# Task Group: v2\napplies_to: cwd="+f.root+"\n")
		if got := f.load(); len(got.Entries) != 0 {
			t.Fatalf("entries = %v, want none", got.Entries)
		}
	})
}

func TestHostMemorySource_FollowsTheSourceFile(t *testing.T) {
	f := newHostMemoryFixture(t)
	path := f.write(filepath.Join(f.claudeDir(f.root), "a.md"), "first")
	if got := f.load().Entries[0].Text; got != "first" {
		t.Fatalf("text = %q", got)
	}
	f.write(path, "second")
	if got := f.load().Entries[0].Text; got != "second" {
		t.Fatalf("text = %q, want the changed file", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := f.load(); len(got.Entries) != 0 || got.Skipped != 0 {
		t.Fatalf("Load() = %+v, want nothing after deletion", got)
	}
}

func TestHostMemorySource_IgnoresLinkedRolloutDirectory(t *testing.T) {
	f := newHostMemoryFixture(t)
	f.write(filepath.Join(f.codexDir(), "traceary.md"), rolloutSummary(f.root, "written by Traceary"))
	if err := os.Symlink(".", filepath.Join(f.codexDir(), "rollout_summaries")); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(apptypes.HostMemoryLoad{}, f.load()); diff != "" {
		t.Fatalf("Load() mismatch (-want +got):\n%s", diff)
	}
}

func TestHostMemorySource_ReadsRegularFilesOnly(t *testing.T) {
	f := newHostMemoryFixture(t)
	dir := f.claudeDir(f.root)
	target := f.write(filepath.Join(dir, "real.md"), "real")
	outside := f.write(filepath.Join(f.home, "outside.md"), "outside")
	f.mkdir(filepath.Join(dir, "directory.md"))
	for link, to := range map[string]string{"inside-link.md": target, "outside-link.md": outside} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	f.mkdir(filepath.Join(f.codexDir(), "rollout_summaries"))
	for _, pipe := range []string{
		filepath.Join(dir, "pipe.md"),
		filepath.Join(f.codexDir(), "MEMORY.md"),
		filepath.Join(f.codexDir(), "rollout_summaries", "pipe.md"),
	} {
		if err := syscall.Mkfifo(pipe, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if diff := cmp.Diff([]string{"real"}, hostMemoryTitles(f.load())); diff != "" {
		t.Fatalf("titles mismatch (-want +got):\n%s", diff)
	}
}

func TestHostMemoryFile_RejectsAFileReplacedAfterListing(t *testing.T) {
	replacements := map[string]func(path, outside string) error{
		"link": func(path, outside string) error { return os.Symlink(outside, path) },
		"pipe": func(path, _ string) error { return syscall.Mkfifo(path, 0o600) },
	}
	for name, replace := range replacements {
		t.Run(name, func(t *testing.T) {
			f := newHostMemoryFixture(t)
			path := f.write(filepath.Join(f.claudeDir(f.root), "a.md"), "a")
			outside := f.write(filepath.Join(f.home, "outside.md"), "outside")
			dir, failed := openHostMemoryDir(filepath.Dir(path))
			if failed || dir == nil {
				t.Fatal("directory not opened")
			}
			defer dir.close()
			files, err := dir.markdownFiles(".")
			if err != nil || len(files) != 1 {
				t.Fatalf("markdownFiles() = %v, %v", files, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := replace(path, outside); err != nil {
				t.Fatal(err)
			}
			if content, err := files[0].read(1024); err == nil {
				t.Fatalf("read() = %q, want an error", content)
			}
		})
	}
}

func TestHostMemorySource_ReadLimits(t *testing.T) {
	t.Run("large files", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		f.write(filepath.Join(f.claudeDir(f.root), "large.md"), strings.Repeat("x", hostMemoryMaxFileBytes+1))
		f.write(filepath.Join(f.claudeDir(f.root), "small.md"), "small")
		f.write(filepath.Join(f.codexDir(), "MEMORY.md"), strings.Repeat("x", codexMemoryMaxIndexBytes+1))
		got := f.load()
		if diff := cmp.Diff([]string{"small"}, hostMemoryTitles(got)); diff != "" || got.Skipped != 2 {
			t.Fatalf("skipped = %d, titles mismatch (-want +got):\n%s", got.Skipped, diff)
		}
	})
	t.Run("total size", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		for i := range 5 {
			f.write(filepath.Join(f.claudeDir(f.root), fmt.Sprintf("%d.md", i)), strings.Repeat("x", hostMemoryMaxFileBytes))
		}
		if got := f.load(); len(got.Entries) != 4 || got.Skipped != 1 {
			t.Fatalf("entries = %d, skipped = %d, want 4 and 1", len(got.Entries), got.Skipped)
		}
	})
	t.Run("newest files first", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		old := f.write(filepath.Join(f.claudeDir(f.root), "0-old.md"), "old")
		past := time.Now().Add(-time.Hour)
		if err := os.Chtimes(old, past, past); err != nil {
			t.Fatal(err)
		}
		for i := range hostMemoryMaxFiles {
			f.write(filepath.Join(f.claudeDir(f.root), fmt.Sprintf("n%d.md", i)), "new")
		}
		got := f.load()
		if len(got.Entries) != hostMemoryMaxFiles || got.Skipped != 1 || strings.Contains(strings.Join(hostMemoryTitles(got), " "), "0-old") {
			t.Fatalf("entries = %d, skipped = %d, want the newest %d", len(got.Entries), got.Skipped, hostMemoryMaxFiles)
		}
	})
	t.Run("files of other projects do not use up the limit", func(t *testing.T) {
		f := newHostMemoryFixture(t)
		dir := filepath.Join(f.codexDir(), "rollout_summaries")
		own := f.write(filepath.Join(dir, "own.md"), rolloutSummary(f.root, "own"))
		past := time.Now().Add(-time.Hour)
		if err := os.Chtimes(own, past, past); err != nil {
			t.Fatal(err)
		}
		for i := range hostMemoryMaxFiles + 1 {
			f.write(filepath.Join(dir, fmt.Sprintf("o%d.md", i)), rolloutSummary(f.home, "other"))
		}
		got := f.load()
		if diff := cmp.Diff([]string{"own"}, hostMemoryTitles(got)); diff != "" || got.Skipped != 0 {
			t.Fatalf("skipped = %d, titles mismatch (-want +got):\n%s", got.Skipped, diff)
		}
	})
}

func TestParseClaudeMemory(t *testing.T) {
	tests := map[string]struct{ content, name, description, text string }{
		"no frontmatter":         {"text", "", "", "text"},
		"unfinished frontmatter": {"---\nname: a\ntext", "", "", "---\nname: a\ntext"},
		"plain":                  {"---\nname: a\ndescription: b: c\n---\ntext", "a", "b: c", "text"},
		"single quotes":          {"---\ndescription: 'it''s'\n---\n", "", "it's", ""},
		"block":                  {"---\ndescription: >-\n  one\n  two\nname: a\n---\ntext", "a", "one two", "text"},
		"nested key is not used": {"---\nmetadata:\n  name: x\n---\ntext", "", "", "text"},
		"windows line ends":      {"---\r\nname: a\r\n---\r\ntext", "a", "", "text"},
		"no text":                {"---\nname: a\n---", "a", "", ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			gotName, gotDescription, gotText := parseClaudeMemory(tt.content)
			if diff := cmp.Diff([]string{tt.name, tt.description, tt.text}, []string{gotName, gotDescription, gotText}); diff != "" {
				t.Fatalf("parseClaudeMemory() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

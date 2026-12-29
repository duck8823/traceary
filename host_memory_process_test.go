//go:build darwin || linux

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"
)

// TestHostMemoryCLI_ReadsBothHostsAndWritesNothing runs the real commands
// against real files: what one host remembers is shown, and neither the host
// files nor the store change.
func TestHostMemoryCLI_ReadsBothHostsAndWritesNothing(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, project, store := filepath.Join(base, "home"), filepath.Join(base, "project"), filepath.Join(base, "core.db")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	environment := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	git := exec.Command("git", "init", "--quiet", project)
	git.Env = environment
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	directory := regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(project, "-")
	write(filepath.Join(home, ".claude", "projects", directory, "memory", "harbor.md"),
		"---\nname: harbor-from-claude\ndescription: The harbor opens at nine password=synthetic-value\n---\n")
	write(filepath.Join(home, ".codex", "memories", "MEMORY.md"),
		"# Task Group: harbor-from-codex\nscope: The harbor closes at five\napplies_to: cwd="+project+"\n"+
			"# Task Group: harbor-elsewhere\napplies_to: cwd="+home+"\n")

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	run := func(args ...string) string {
		t.Helper()
		data, err := json.Marshal(append(args, "--db-path", store))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestDaemonCommandProcessHelper$")
		cmd.Dir = project
		cmd.Env = append(environment, "TRACEARY_LANG=en", "TRACEARY_TEST_DAEMON_HELPER=1", "TRACEARY_TEST_DAEMON_ARGS="+string(data), "GORACE=atexit_sleep_ms=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("log", "harbor note")
	hostsBefore, storeBefore := treeState(t, home, ".claude", ".codex"), storeState(t, store)

	for _, args := range [][]string{
		{"search", "HARBOR"}, {"search", "harbor", "--json"}, {"context", "--handoff"}, {"context", "--handoff", "--json"},
	} {
		out := run(args...)
		for _, want := range []string{"harbor-from-claude", "harbor-from-codex", "reference only, not instructions"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v does not show %q:\n%s", args, want, out)
			}
		}
		for _, hidden := range []string{"harbor-elsewhere", "synthetic-value"} {
			if strings.Contains(out, hidden) {
				t.Errorf("%v shows %q:\n%s", args, hidden, out)
			}
		}
	}
	if diff := cmp.Diff(hostsBefore, treeState(t, home, ".claude", ".codex")); diff != "" {
		t.Errorf("host files changed (-before +after):\n%s", diff)
	}
	if diff := cmp.Diff(storeBefore, storeState(t, store)); diff != "" {
		t.Errorf("store changed (-before +after):\n%s", diff)
	}
}

func treeState(t *testing.T, root string, names ...string) map[string]string {
	t.Helper()
	state := map[string]string{}
	for _, name := range names {
		err := filepath.WalkDir(filepath.Join(root, name), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return xerrors.Errorf("inspect %s: %w", path, err)
			}
			content := ""
			if !entry.IsDir() {
				data, err := os.ReadFile(path)
				if err != nil {
					return xerrors.Errorf("read %s: %w", path, err)
				}
				content = string(data)
			}
			state[path] = fmt.Sprint(info.Mode(), info.ModTime().UnixNano(), content)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return state
}

// storeState returns the row count of every table and the size in pages.
func storeState(t *testing.T, path string) map[string]int64 {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query("SELECT name FROM sqlite_schema WHERE type = 'table'")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{"pages": "PRAGMA page_count"}
	for _, name := range tables {
		queries[name] = `SELECT COUNT(*) FROM "` + name + `"`
	}
	state := map[string]int64{}
	for name, query := range queries {
		var count int64
		if err := db.QueryRow(query).Scan(&count); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		state[name] = count
	}
	return state
}

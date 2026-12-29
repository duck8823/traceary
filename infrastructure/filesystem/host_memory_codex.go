package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	apptypes "github.com/duck8823/traceary/application/types"
)

const (
	hostMemoryCodex = "codex"

	codexMemoryMaxIndexBytes = 4 << 20
	codexRolloutMaxHeaders   = 2000
	codexRolloutHeaderBytes  = 4 << 10
	codexRolloutSummaries    = "rollout_summaries"
	codexTaskGroupPrefix     = "# Task Group:"
)

// loadCodexMemory reads the Task Groups of MEMORY.md and the rollout
// summaries. Codex keeps one store for all projects, so each entry has to name
// the repository it belongs to.
func loadCodexMemory(ctx context.Context, home string, roots []string) apptypes.HostMemoryLoad {
	var load apptypes.HostMemoryLoad
	dir := openCodexMemoryDir(hostConfigDir("CODEX_HOME", home, ".codex"), &load)
	if dir == nil {
		return load
	}
	defer dir.close()
	owner := newRepositoryOwner(roots)
	loadCodexTaskGroups(dir, home, owner, &load)
	loadCodexRolloutSummaries(ctx, dir, home, owner, &load)
	return load
}

// openCodexMemoryDir prefers memories, as Codex does when it exists.
func openCodexMemoryDir(codexHome string, load *apptypes.HostMemoryLoad) *hostMemoryDir {
	for _, name := range []string{"memories", "memories_v2"} {
		dir, failed := openHostMemoryDir(filepath.Join(codexHome, name))
		if failed {
			load.Skipped++
		}
		if dir != nil || failed {
			return dir
		}
	}
	return nil
}

func loadCodexTaskGroups(dir *hostMemoryDir, home string, owner *repositoryOwner, load *apptypes.HostMemoryLoad) {
	info, err := dir.root.Lstat(hostMemoryIndex)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	file := hostMemoryFile{dir: dir, name: hostMemoryIndex, info: info}
	if info.Size() > codexMemoryMaxIndexBytes {
		load.Skipped++
		return
	}
	content, err := file.read(codexMemoryMaxIndexBytes)
	if err != nil {
		slog.Debug("host memory not read", "error", err)
		load.Skipped++
		return
	}
	for _, group := range parseCodexTaskGroups(content) {
		if !owner.owns(group.cwd) {
			continue
		}
		entry := newHostMemoryEntry(hostMemoryCodex, home, file, info.ModTime())
		entry.Title, entry.Description, entry.Text = group.title, group.scope, group.text
		load.Entries = append(load.Entries, entry)
	}
}

type codexTaskGroup struct {
	title, scope, cwd, text string
}

// parseCodexTaskGroups splits the file at its first-level headings. Any such
// heading ends a group, so text outside a group is never taken as part of one.
//
// Codex writes applies_to directly below the heading or the scope line, at times
// after an introduction. The path is taken from that position only: a line
// quoted in the text does not say where the group belongs.
func parseCodexTaskGroups(content string) []codexTaskGroup {
	var groups []codexTaskGroup
	var current *codexTaskGroup
	var text []string
	inHeader, atOwner, applies := false, false, 0
	finish := func() {
		if current != nil && applies == 1 && current.cwd != "" {
			current.text = strings.Join(text, "\n")
			groups = append(groups, *current)
		}
		current, text, applies = nil, nil, 0
	}
	for line := range strings.Lines(content) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "# ") {
			finish()
			if title, ok := strings.CutPrefix(line, codexTaskGroupPrefix); ok {
				current, inHeader, atOwner = &codexTaskGroup{title: strings.TrimSpace(title)}, true, true
			}
			continue
		}
		if current == nil {
			continue
		}
		if strings.HasPrefix(line, "#") {
			inHeader = false
		}
		expected := atOwner
		atOwner = false
		if value, ok := strings.CutPrefix(line, "applies_to:"); ok && inHeader {
			if expected {
				current.cwd = codexAppliesTo(value)
			}
			applies++
			continue
		}
		if value, ok := strings.CutPrefix(line, "scope:"); ok && inHeader && applies == 0 {
			current.scope, atOwner = strings.TrimSpace(value), true
			continue
		}
		text = append(text, line)
	}
	finish()
	return groups
}

// codexAppliesTo returns the path of "cwd=<path>; ...", or "" when the line
// does not name exactly one.
func codexAppliesTo(value string) string {
	path, ok := strings.CutPrefix(strings.TrimSpace(value), "cwd=")
	if !ok || strings.Contains(path, "cwd=") {
		return ""
	}
	path, _, _ = strings.Cut(path, ";")
	return strings.TrimSpace(path)
}

func loadCodexRolloutSummaries(ctx context.Context, dir *hostMemoryDir, home string, owner *repositoryOwner, load *apptypes.HostMemoryLoad) {
	files, err := dir.markdownFiles(codexRolloutSummaries)
	if err != nil {
		slog.Debug("host memory not listed", "error", err)
		load.Skipped++
		return
	}
	newestFirst(files)
	if len(files) > codexRolloutMaxHeaders {
		load.Skipped += len(files) - codexRolloutMaxHeaders
		files = files[:codexRolloutMaxHeaders]
	}
	var owned []hostMemoryFile
	for i, file := range files {
		if ctx.Err() != nil {
			load.Skipped += len(files) - i
			return
		}
		header, err := file.read(codexRolloutHeaderBytes)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				load.Skipped++
			}
			continue
		}
		if owner.owns(parseCodexRolloutSummary(header).cwd) {
			owned = append(owned, file)
		}
	}
	load.Skipped += readWorkspaceFiles(ctx, owned, func(file hostMemoryFile, content string) {
		summary := parseCodexRolloutSummary(content)
		if !owner.owns(summary.cwd) {
			return // replaced since the header was read
		}
		updatedAt := file.info.ModTime()
		if !summary.updatedAt.IsZero() {
			updatedAt = summary.updatedAt
		}
		entry := newHostMemoryEntry(hostMemoryCodex, home, file, updatedAt)
		entry.Title, entry.Text = summary.title, summary.text
		if entry.Title == "" {
			entry.Title = strings.TrimSuffix(filepath.Base(file.name), filepath.Ext(file.name))
		}
		load.Entries = append(load.Entries, entry)
	})
}

type codexRolloutSummary struct {
	cwd, title, text string
	updatedAt        time.Time
}

// parseCodexRolloutSummary reads "key: value" lines up to the first blank line,
// then the text. The path is empty unless it is named exactly once.
func parseCodexRolloutSummary(content string) codexRolloutSummary {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	header, body, _ := strings.Cut(content, "\n\n")
	var summary codexRolloutSummary
	paths := 0
	for line := range strings.SplitSeq(header, "\n") {
		key, value, _ := strings.Cut(line, ": ")
		switch key {
		case "cwd":
			summary.cwd = strings.TrimSpace(value)
			paths++
		case "updated_at":
			if at, err := time.Parse(time.RFC3339, strings.TrimSpace(value)); err == nil {
				summary.updatedAt = at
			}
		}
	}
	if paths != 1 {
		summary.cwd = ""
	}
	var text []string
	for line := range strings.SplitSeq(body, "\n") {
		if title, ok := strings.CutPrefix(line, "# "); ok && summary.title == "" {
			summary.title = strings.TrimSpace(title)
			continue
		}
		text = append(text, line)
	}
	summary.text = strings.Join(text, "\n")
	return summary
}

// repositoryOwner decides whether a path belongs to a repository. It looks up
// file information only: the path comes from a memory file, and running Git
// there would run whatever that directory configures.
type repositoryOwner struct {
	roots []os.FileInfo
	known map[string]bool
}

func newRepositoryOwner(roots []string) *repositoryOwner {
	owner := &repositoryOwner{known: map[string]bool{}}
	for _, root := range roots {
		if info, err := os.Stat(root); err == nil {
			owner.roots = append(owner.roots, info)
		}
	}
	return owner
}

func (o *repositoryOwner) owns(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	owned, ok := o.known[path]
	if !ok {
		owned = o.inspect(path)
		o.known[path] = owned
	}
	return owned
}

func (o *repositoryOwner) inspect(path string) bool {
	dir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			info, err := os.Stat(dir)
			if err != nil {
				return false
			}
			for _, root := range o.roots {
				if os.SameFile(info, root) {
					return true
				}
			}
			return false
		} else if !os.IsNotExist(err) {
			return false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

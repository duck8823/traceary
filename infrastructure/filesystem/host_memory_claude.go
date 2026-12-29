package filesystem

import (
	"context"
	"log/slog"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	apptypes "github.com/duck8823/traceary/application/types"
)

const (
	hostMemoryClaude = "claude"
	hostMemoryIndex  = "MEMORY.md"
)

var claudeProjectSeparator = regexp.MustCompile(`[^a-zA-Z0-9]`)

// loadClaudeMemory reads <config dir>/projects/<project>/memory/*.md of every
// root, one entry per file.
func loadClaudeMemory(ctx context.Context, home string, roots []string) apptypes.HostMemoryLoad {
	projects := filepath.Join(hostConfigDir("CLAUDE_CONFIG_DIR", home, ".claude"), "projects")
	var load apptypes.HostMemoryLoad
	var files []hostMemoryFile
	seen := map[string]bool{}
	for _, root := range roots {
		project := claudeProjectSeparator.ReplaceAllString(root, "-")
		if seen[project] {
			continue
		}
		seen[project] = true
		dir, failed := openHostMemoryDir(filepath.Join(projects, project, "memory"))
		if failed {
			load.Skipped++
		}
		if dir == nil {
			continue
		}
		defer dir.close()
		listed, err := dir.markdownFiles(".")
		if err != nil {
			slog.Debug("host memory not listed", "error", err)
			load.Skipped++
			continue
		}
		for _, file := range listed {
			if file.name != hostMemoryIndex {
				files = append(files, file)
			}
		}
	}
	load.Skipped += readWorkspaceFiles(ctx, files, func(file hostMemoryFile, content string) {
		entry := newHostMemoryEntry(hostMemoryClaude, home, file, file.info.ModTime())
		entry.Title, entry.Description, entry.Text = parseClaudeMemory(content)
		if entry.Title == "" {
			entry.Title = strings.TrimSuffix(file.name, filepath.Ext(file.name))
		}
		load.Entries = append(load.Entries, entry)
	})
	return load
}

// parseClaudeMemory reads the name and description of the frontmatter. Without
// a complete frontmatter everything is text.
func parseClaudeMemory(content string) (name, description, text string) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	header, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return "", "", content
	}
	header, body, ok := strings.Cut(header, "\n---\n")
	if !ok {
		if header, ok = strings.CutSuffix(strings.TrimRight(header, "\n"), "\n---"); !ok {
			return "", "", content
		}
	}
	lines := strings.Split(header, "\n")
	return frontmatterValue(lines, "name"), frontmatterValue(lines, "description"), body
}

// frontmatterValue returns a top-level text value: plain, quoted, or a block
// on the indented lines below the key.
func frontmatterValue(lines []string, key string) string {
	for i, line := range lines {
		value, ok := strings.CutPrefix(line, key+":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if unquoted, err := strconv.Unquote(value); err == nil && strings.HasPrefix(value, `"`) {
			return unquoted
		}
		if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
		}
		if strings.HasPrefix(value, ">") || strings.HasPrefix(value, "|") {
			value = ""
		}
		for _, next := range lines[i+1:] {
			if !strings.HasPrefix(next, " ") {
				break
			}
			value += " " + strings.TrimSpace(next)
		}
		return strings.TrimSpace(value)
	}
	return ""
}

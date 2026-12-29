package filesystem

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/queryservice"
	apptypes "github.com/duck8823/traceary/application/types"
)

const (
	hostMemoryMaxFiles      = 300
	hostMemoryMaxFileBytes  = 1 << 20
	hostMemoryMaxTotalBytes = 4 << 20
)

// hostMemorySource reads the memory files of Claude Code and Codex. It opens
// them read-only and looks up file information, nothing else.
type hostMemorySource struct {
	userHomeDir func() (string, error)
}

// NewHostMemorySource creates the reader of host-owned memory files.
func NewHostMemorySource() queryservice.HostMemorySource {
	return newHostMemorySourceWithHomeDir(osUserHomeDir)
}

func newHostMemorySourceWithHomeDir(userHomeDir func() (string, error)) *hostMemorySource {
	return &hostMemorySource{userHomeDir: userHomeDir}
}

// Load reads both hosts. A missing directory is an empty result.
func (s *hostMemorySource) Load(ctx context.Context, roots []string) (apptypes.HostMemoryLoad, error) {
	home, err := s.userHomeDir()
	if err != nil {
		return apptypes.HostMemoryLoad{}, xerrors.Errorf("failed to find host memory: %w", err)
	}
	var load apptypes.HostMemoryLoad
	for _, read := range []func(context.Context, string, []string) apptypes.HostMemoryLoad{
		loadClaudeMemory, loadCodexMemory,
	} {
		if err := ctx.Err(); err != nil {
			return apptypes.HostMemoryLoad{}, xerrors.Errorf("reading host memory was canceled: %w", err)
		}
		host := read(ctx, home, roots)
		load.Entries = append(load.Entries, host.Entries...)
		load.Skipped += host.Skipped
	}
	return load, nil
}

// hostConfigDir returns the directory named by env, or home/name.
func hostConfigDir(env, home, name string) string {
	if dir := strings.TrimSpace(os.Getenv(env)); dir != "" {
		return dir
	}
	return filepath.Join(home, name)
}

// displayPath shortens the home directory to "~".
func displayPath(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

// hostMemoryDir is an open memory directory that reads cannot leave.
type hostMemoryDir struct {
	path string
	root *os.Root
}

// openHostMemoryDir returns nil when the directory does not exist. Failed is
// true when it exists but cannot be opened.
func openHostMemoryDir(path string) (dir *hostMemoryDir, failed bool) {
	root, err := os.OpenRoot(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return nil, false
		}
		slog.Debug("host memory directory not opened", "error", err)
		return nil, true
	}
	return &hostMemoryDir{path: path, root: root}, false
}

func (d *hostMemoryDir) close() {
	if err := d.root.Close(); err != nil {
		slog.Debug("failed to close resource", "error", err)
	}
}

type hostMemoryFile struct {
	dir  *hostMemoryDir
	name string
	info fs.FileInfo
}

func (f hostMemoryFile) path() string { return filepath.Join(f.dir.path, f.name) }

// markdownFiles lists the regular Markdown files directly in sub. Links and
// other kinds of file are not listed, nor is anything when sub itself is a link.
func (d *hostMemoryDir) markdownFiles(sub string) ([]hostMemoryFile, error) {
	if info, err := d.root.Lstat(sub); err == nil && !info.IsDir() {
		return nil, nil
	}
	entries, err := fs.ReadDir(d.root.FS(), sub)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, xerrors.Errorf("failed to list host memory: %w", err)
	}
	var files []hostMemoryFile
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".md") || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue // deleted since it was listed
		}
		files = append(files, hostMemoryFile{dir: d, name: filepath.Join(sub, entry.Name()), info: info})
	}
	return files, nil
}

// read returns at most limit bytes of the file, without waiting for a pipe and
// without following a link that replaced the file.
func (f hostMemoryFile) read(limit int64) (content string, err error) {
	file, err := f.dir.root.OpenFile(f.name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", xerrors.Errorf("failed to open host memory: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			slog.Debug("failed to close resource", "error", closeErr)
		}
	}()
	opened, err := file.Stat()
	if err != nil {
		return "", xerrors.Errorf("failed to inspect host memory: %w", err)
	}
	listed, err := f.dir.root.Lstat(f.name)
	if err != nil {
		return "", xerrors.Errorf("failed to inspect host memory: %w", err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, listed) {
		return "", xerrors.Errorf("host memory is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return "", xerrors.Errorf("failed to read host memory: %w", err)
	}
	return string(data), nil
}

func newestFirst(files []hostMemoryFile) {
	slices.SortStableFunc(files, func(a, b hostMemoryFile) int {
		return cmp.Or(b.info.ModTime().Compare(a.info.ModTime()), cmp.Compare(a.path(), b.path()))
	})
}

// readWorkspaceFiles reads the files of one host and workspace within the
// limits, newest first, and returns how many were skipped.
func readWorkspaceFiles(ctx context.Context, files []hostMemoryFile, use func(hostMemoryFile, string)) (skipped int) {
	newestFirst(files)
	var count int
	var total int64
	for i, file := range files {
		if ctx.Err() != nil {
			return skipped + len(files) - i
		}
		size := file.info.Size()
		if count >= hostMemoryMaxFiles || size > hostMemoryMaxFileBytes || total+size > hostMemoryMaxTotalBytes {
			skipped++
			continue
		}
		content, err := file.read(hostMemoryMaxFileBytes)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			slog.Debug("host memory not read", "error", err)
			skipped++
			continue
		}
		count++
		total += int64(len(content))
		use(file, content)
	}
	return skipped
}

func newHostMemoryEntry(host, home string, file hostMemoryFile, updatedAt time.Time) apptypes.HostMemoryEntry {
	return apptypes.HostMemoryEntry{Host: host, Source: displayPath(home, file.path()), UpdatedAt: updatedAt.UTC()}
}

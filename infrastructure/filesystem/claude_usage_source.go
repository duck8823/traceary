package filesystem

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
)

const (
	defaultClaudeUsageMaxLineBytes = 8 * 1024 * 1024
)

type claudeUsageSource struct {
	userHomeDir func() (string, error)
	limits      usageIncrementLimits
}

// NewClaudeUsageSource creates the bounded local Claude transcript reader.
func NewClaudeUsageSource() application.ClaudeUsageSource {
	return newClaudeUsageSourceWithHomeDir(osUserHomeDir)
}

func newClaudeUsageSourceWithHomeDir(userHomeDir func() (string, error)) *claudeUsageSource {
	return &claudeUsageSource{
		userHomeDir: userHomeDir,
		limits: usageIncrementLimits{
			bytes: defaultUsageIncrementBytes, lineBytes: defaultClaudeUsageMaxLineBytes, samples: defaultUsageIncrementSamples,
		},
	}
}

func (s *claudeUsageSource) Load(
	ctx context.Context,
	criteria application.ClaudeUsageLoadCriteria,
) (application.ClaudeUsageLoadResult, error) {
	if ctx == nil {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("context must not be nil")
	}
	sessionID := strings.TrimSpace(criteria.SessionID.String())
	if sessionID == "" || filepath.Base(sessionID) != sessionID || strings.ContainsAny(sessionID, `/\\`) {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("invalid Claude usage session ID")
	}
	root, err := s.resolveProjectsRoot()
	if err != nil {
		return application.ClaudeUsageLoadResult{}, err
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		if os.IsNotExist(err) {
			return application.ClaudeUsageLoadResult{Mode: application.ClaudeUsageModeTranscriptCalls, SourceMissing: true}, nil
		}
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("failed to open Claude projects root")
	}
	defer func() { _ = rootHandle.Close() }()
	entries, err := fs.ReadDir(rootHandle.FS(), ".")
	if err != nil {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("failed to list Claude projects root")
	}
	paths := make([]string, 0, 1)
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 {
			return application.ClaudeUsageLoadResult{}, xerrors.Errorf(
				"Claude projects root must not contain symlinked project directories",
			)
		}
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(entry.Name(), sessionID+".jsonl")
		if _, err := rootHandle.Lstat(candidate); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return application.ClaudeUsageLoadResult{}, xerrors.Errorf(
				"failed to inspect Claude usage source",
			)
		}
		paths = append(paths, candidate)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return application.ClaudeUsageLoadResult{Mode: application.ClaudeUsageModeTranscriptCalls, SourceMissing: true}, nil
	}
	if len(paths) != 1 {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("ambiguous Claude usage source")
	}
	return s.loadFile(ctx, rootHandle, paths[0], sessionID, criteria.Cursor)
}

func (s *claudeUsageSource) resolveProjectsRoot() (string, error) {
	claudeHome := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	if claudeHome == "" {
		home, err := s.userHomeDir()
		if err != nil {
			return "", xerrors.Errorf("failed to resolve Claude usage home")
		}
		claudeHome = filepath.Join(home, ".claude")
	}
	root := filepath.Join(claudeHome, "projects")
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		if os.IsNotExist(err) {
			return root, nil
		}
		return "", xerrors.Errorf("failed to resolve Claude projects root")
	}
	return resolved, nil
}

func (s *claudeUsageSource) loadFile(
	ctx context.Context,
	root *os.Root,
	relative string,
	sessionID string,
	cursor application.UsageSourceCursor,
) (application.ClaudeUsageLoadResult, error) {
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) ||
		filepath.IsAbs(relative) {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("Claude usage source escapes projects root")
	}
	info, err := validateClaudeUsagePath(root, relative)
	if err != nil {
		return application.ClaudeUsageLoadResult{}, err
	}
	file, err := root.Open(relative)
	if err != nil {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("failed to open Claude usage source")
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("Claude usage source changed during open")
	}
	offset, err := resumeUsageOffset(file, opened.Size(), cursor)
	if err != nil {
		return application.ClaudeUsageLoadResult{}, err
	}
	// Transcript rows can omit a provider timestamp on an unavailable terminal.
	// The inspected file modification time is a deterministic local source time
	// for that evidence; never place such an observation at the Unix epoch.
	parser := newClaudeTranscriptParser(sessionID, opened.ModTime().UTC())
	if offset > 0 && !parser.restore(cursor.ParserState) {
		offset = 0
	}
	increment, err := readUsageIncrement(ctx, file, opened.Size(), offset, s.limits, parser)
	if err != nil {
		return application.ClaudeUsageLoadResult{}, xerrors.Errorf("failed to read Claude usage source: %w", err)
	}
	result := parser.result()
	result.AwaitingRecord = increment.unterminated
	result.Progress, err = usageProgress(file, increment, parser.nextState())
	if err != nil {
		return application.ClaudeUsageLoadResult{}, err
	}
	return result, nil
}

func validateClaudeUsagePath(root *os.Root, relative string) (os.FileInfo, error) {
	current := ""
	parts := strings.Split(filepath.Clean(relative), string(filepath.Separator))
	for index, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, xerrors.Errorf("invalid Claude usage source path")
		}
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil {
			return nil, xerrors.Errorf("failed to inspect Claude usage source")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, xerrors.Errorf("Claude usage source path must not contain symlinks")
		}
		if index < len(parts)-1 && !info.IsDir() {
			return nil, xerrors.Errorf("Claude usage source parent must be a directory")
		}
		if index == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return nil, xerrors.Errorf("Claude usage source must be a regular file")
			}
			return info, nil
		}
	}
	return nil, xerrors.Errorf("invalid Claude usage source path")
}

package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
)

const (
	defaultCodexUsageMaxLineBytes = 8 * 1024 * 1024
)

type codexUsageSource struct {
	userHomeDir func() (string, error)
	limits      usageIncrementLimits
}

// NewCodexUsageSource creates the bounded local Codex rollout reader.
func NewCodexUsageSource() application.CodexUsageSource {
	return newCodexUsageSourceWithHomeDir(osUserHomeDir)
}

func newCodexUsageSourceWithHomeDir(userHomeDir func() (string, error)) *codexUsageSource {
	return &codexUsageSource{
		userHomeDir: userHomeDir,
		limits: usageIncrementLimits{
			bytes: defaultUsageIncrementBytes, lineBytes: defaultCodexUsageMaxLineBytes, samples: defaultUsageIncrementSamples,
		},
	}
}

func (s *codexUsageSource) Load(
	ctx context.Context,
	criteria application.CodexUsageLoadCriteria,
) (application.CodexUsageLoadResult, error) {
	if ctx == nil {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("context must not be nil")
	}
	sessionID := strings.TrimSpace(criteria.SessionID.String())
	if sessionID == "" || filepath.Base(sessionID) != sessionID || strings.ContainsAny(sessionID, `/\\`) {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("invalid Codex usage session ID")
	}
	root, err := s.resolveSessionsRoot()
	if err != nil {
		return application.CodexUsageLoadResult{}, err
	}
	matched, err := findCodexRollouts(root, sessionID)
	if err != nil {
		return application.CodexUsageLoadResult{}, err
	}
	// Multiple matching rollouts are ambiguous evidence: per-file turn ordinals
	// would collide under one suppression identity. Fail closed instead of
	// silently merging claims or masking an unterminated rollout.
	if len(matched) > 1 {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("ambiguous Codex usage source: %d rollouts match the session", len(matched))
	}
	if len(matched) == 0 {
		return application.CodexUsageLoadResult{SourceMissing: true}, nil
	}
	return s.loadFile(ctx, root, matched[0], sessionID, criteria.Cursor)
}

// findCodexRollouts lists the year/month/day rollouts of one session. A bare
// suffix match can select another session's rollout whose file name merely ends
// with the requested session ID, so a name boundary is required. A directory
// that cannot be read is reported only when nothing matched: the rollout may be
// inside it, and "missing" would silently acknowledge the delivery.
func findCodexRollouts(root, sessionID string) ([]string, error) {
	nameSuffix := sessionID + ".jsonl"
	var matched []string
	var unreadable bool
	directories := []string{root}
	for depth := 0; depth <= 3; depth++ {
		var next []string
		for _, directory := range directories {
			entries, err := os.ReadDir(directory)
			if err != nil {
				unreadable = unreadable || !os.IsNotExist(err)
				continue
			}
			for _, entry := range entries {
				path := filepath.Join(directory, entry.Name())
				if depth == 3 {
					if entry.Name() == nameSuffix || strings.HasSuffix(entry.Name(), "-"+nameSuffix) {
						matched = append(matched, path)
					}
					continue
				}
				// Follow symlinks here so that loading rejects them explicitly.
				if info, err := os.Stat(path); err == nil && info.IsDir() {
					next = append(next, path)
				}
			}
		}
		directories = next
	}
	if len(matched) == 0 && unreadable {
		return nil, xerrors.Errorf("failed to list Codex usage sources")
	}
	return matched, nil
}

func (s *codexUsageSource) resolveSessionsRoot() (string, error) {
	codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexHome == "" {
		home, err := s.userHomeDir()
		if err != nil {
			return "", xerrors.Errorf("failed to resolve Codex usage home")
		}
		codexHome = filepath.Join(home, ".codex")
	}
	root := filepath.Join(codexHome, "sessions")
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		if os.IsNotExist(err) {
			return root, nil
		}
		return "", xerrors.Errorf("failed to resolve Codex sessions root")
	}
	return resolved, nil
}

func (s *codexUsageSource) loadFile(
	ctx context.Context,
	root string,
	path string,
	sessionID string,
	cursor application.UsageSourceCursor,
) (application.CodexUsageLoadResult, error) {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("Codex usage source escapes sessions root")
	}
	info, err := validateCodexUsagePath(root, relative)
	if err != nil {
		return application.CodexUsageLoadResult{}, err
	}
	file, err := os.Open(path) // #nosec G304 -- every path component was checked below the resolved sessions root
	if err != nil {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("failed to open Codex usage source")
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("Codex usage source changed during open")
	}
	offset, err := resumeUsageOffset(file, opened.Size(), cursor)
	if err != nil {
		return application.CodexUsageLoadResult{}, err
	}
	fallbackTime := codexUsageFileTime(filepath.Base(path), opened.ModTime())
	parser := newCodexRolloutParser(sessionID, fallbackTime)
	if offset > 0 && !parser.restore(cursor.ParserState) {
		offset = 0
	}
	increment, err := readUsageIncrement(ctx, file, opened.Size(), offset, s.limits, parser)
	if err != nil {
		return application.CodexUsageLoadResult{}, xerrors.Errorf("failed to read Codex usage source: %w", err)
	}
	progress, err := usageProgress(file, increment, parser.state)
	if err != nil {
		return application.CodexUsageLoadResult{}, err
	}
	return application.CodexUsageLoadResult{
		Samples:          parser.samples,
		BoundaryObserved: parser.state.BoundaryObserved,
		Progress:         progress,
		AwaitingRecord:   increment.unterminated,
	}, nil
}

func validateCodexUsagePath(root, relative string) (os.FileInfo, error) {
	current := root
	parts := strings.Split(filepath.Clean(relative), string(filepath.Separator))
	for index, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, xerrors.Errorf("invalid Codex usage source path")
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return nil, xerrors.Errorf("failed to inspect Codex usage source")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, xerrors.Errorf("Codex usage source path must not contain symlinks")
		}
		if index < len(parts)-1 && !info.IsDir() {
			return nil, xerrors.Errorf("Codex usage source parent must be a directory")
		}
		if index == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return nil, xerrors.Errorf("Codex usage source must be a regular file")
			}
			return info, nil
		}
	}
	return nil, xerrors.Errorf("invalid Codex usage source path")
}

// validCodexUsageCounters accepts a provider cumulative snapshot when it has
// at least one reported, non-negative dimension. Codex rollout versions do not
// guarantee that every token dimension is present, so absence remains
// unavailable instead of making the whole boundary unusable.
func validCodexUsageCounters(value *codexRawUsageCounters) bool {
	if value == nil {
		return false
	}
	known := false
	for _, counter := range []*int64{
		value.InputTokens, value.CachedInputTokens, value.CacheWriteInputTokens,
		value.OutputTokens, value.ReasoningOutputTokens, value.TotalTokens,
	} {
		if counter == nil {
			continue
		}
		if *counter < 0 {
			return false
		}
		known = true
	}
	return known
}

func zeroCodexUsageCounters() codexRawUsageCounters {
	zero := int64(0)
	return codexRawUsageCounters{
		InputTokens: &zero, CachedInputTokens: &zero, CacheWriteInputTokens: &zero,
		OutputTokens: &zero, ReasoningOutputTokens: &zero, TotalTokens: &zero,
	}
}

func copyCodexUsageCounters(value *codexRawUsageCounters) codexRawUsageCounters {
	copyValue := func(input *int64) *int64 {
		if input == nil {
			return nil
		}
		value := *input
		return &value
	}
	return codexRawUsageCounters{
		InputTokens: copyValue(value.InputTokens), CachedInputTokens: copyValue(value.CachedInputTokens),
		CacheWriteInputTokens: copyValue(value.CacheWriteInputTokens), OutputTokens: copyValue(value.OutputTokens),
		ReasoningOutputTokens: copyValue(value.ReasoningOutputTokens), TotalTokens: copyValue(value.TotalTokens),
	}
}

func subtractCodexUsageCounters(terminal, baseline codexRawUsageCounters) (codexRawUsageCounters, bool) {
	difference := func(after, before *int64) *int64 {
		if after == nil || before == nil {
			return nil
		}
		// A regression is rejected before this function is called. Keep this
		// guard so a future caller cannot turn a negative delta into evidence.
		if *after < *before {
			return nil
		}
		value := *after - *before
		return &value
	}
	input := difference(terminal.InputTokens, baseline.InputTokens)
	cached := difference(terminal.CachedInputTokens, baseline.CachedInputTokens)
	cacheWrite := difference(terminal.CacheWriteInputTokens, baseline.CacheWriteInputTokens)
	output := difference(terminal.OutputTokens, baseline.OutputTokens)
	reasoning := difference(terminal.ReasoningOutputTokens, baseline.ReasoningOutputTokens)
	total := difference(terminal.TotalTokens, baseline.TotalTokens)
	return codexRawUsageCounters{
		InputTokens: input, CachedInputTokens: cached, CacheWriteInputTokens: cacheWrite,
		OutputTokens: output, ReasoningOutputTokens: reasoning, TotalTokens: total,
	}, input != nil || cached != nil || cacheWrite != nil || output != nil || reasoning != nil || total != nil
}

// codexUsageCountersRegress compares only dimensions known in both snapshots.
// A newly omitted or newly introduced dimension is unavailable evidence, not a
// regression. Any decrease in a shared known dimension invalidates the active
// turn rather than producing a negative delta.
func codexUsageCountersRegress(current, previous codexRawUsageCounters) bool {
	for _, pair := range [][2]*int64{
		{current.InputTokens, previous.InputTokens},
		{current.CachedInputTokens, previous.CachedInputTokens},
		{current.CacheWriteInputTokens, previous.CacheWriteInputTokens},
		{current.OutputTokens, previous.OutputTokens},
		{current.ReasoningOutputTokens, previous.ReasoningOutputTokens},
		{current.TotalTokens, previous.TotalTokens},
	} {
		if pair[0] != nil && pair[1] != nil && *pair[0] < *pair[1] {
			return true
		}
	}
	return false
}

func applicationCodexUsageCounters(raw codexRawUsageCounters) application.CodexUsageCounters {
	return application.CodexUsageCounters{
		InputTokens: raw.InputTokens, CachedInputTokens: raw.CachedInputTokens,
		CacheWriteInputTokens: raw.CacheWriteInputTokens, OutputTokens: raw.OutputTokens,
		ReasoningOutputTokens: raw.ReasoningOutputTokens, TotalTokens: raw.TotalTokens,
	}
}

func codexUsageTimestamp(value string, fallback time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		if fallback.IsZero() {
			return time.Time{}, xerrors.Errorf("usage source has no timestamp")
		}
		return fallback.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return time.Time{}, xerrors.Errorf("invalid usage timestamp")
	}
	return parsed.UTC(), nil
}

func codexUsageFileTime(fileName string, fallback time.Time) time.Time {
	const prefix = "rollout-"
	const encodedLength = len("2006-01-02T15-04-05")
	trimmed := strings.TrimPrefix(fileName, prefix)
	if len(trimmed) >= encodedLength {
		if parsed, err := time.Parse("2006-01-02T15-04-05", trimmed[:encodedLength]); err == nil {
			return parsed.UTC()
		}
	}
	return fallback.UTC()
}

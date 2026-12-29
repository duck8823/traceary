package usecase

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/queryservice"
	"github.com/duck8823/traceary/application/redaction"
	apptypes "github.com/duck8823/traceary/application/types"
)

const (
	hostMemoryMaxPerHost    = 3
	hostMemoryMaxTitleBytes = 120
	hostMemoryMaxTextBytes  = 240
	// hostMemoryLeadBytes is the text kept before a match.
	hostMemoryLeadBytes = 80
	// hostMemoryRedactTarget selects the rules for recorded command output:
	// the calling host records what is printed as exactly that.
	hostMemoryRedactTarget = "audit.output"
	hostMemoryEllipsis     = "..."
)

// HostMemoryRecall shows what other hosts remember about a workspace (#2580).
type HostMemoryRecall interface {
	// Search returns the entries that contain the query, ignoring case.
	Search(ctx context.Context, roots []string, query string) (apptypes.HostMemoryPage, error)
	// Latest returns the entries updated last, without their text.
	Latest(ctx context.Context, roots []string) (apptypes.HostMemoryPage, error)
}

type hostMemoryRecall struct {
	source   queryservice.HostMemorySource
	patterns []string
	rules    []redaction.RuleConfig
}

// NewHostMemoryRecall creates the recall with the configured redaction rules.
func NewHostMemoryRecall(source queryservice.HostMemorySource, patterns []string, rules []redaction.RuleConfig) HostMemoryRecall {
	return &hostMemoryRecall{source: source, patterns: patterns, rules: rules}
}

func (r *hostMemoryRecall) Search(ctx context.Context, roots []string, query string) (apptypes.HostMemoryPage, error) {
	query = strings.TrimSpace(strings.ToValidUTF8(query, ""))
	if query == "" {
		return apptypes.HostMemoryPage{}, nil
	}
	pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return apptypes.HostMemoryPage{}, xerrors.Errorf("failed to compile host memory query: %w", err)
	}
	return r.recall(ctx, roots, func(entry apptypes.HostMemoryEntry) (apptypes.HostMemoryEntry, bool) {
		for _, text := range []string{entry.Description, entry.Text} {
			if at := pattern.FindStringIndex(text); at != nil {
				entry.Text = excerptAround(text, at[0], hostMemoryMaxTextBytes)
				return entry, true
			}
		}
		if !pattern.MatchString(entry.Title) {
			return entry, false
		}
		if entry.Description != "" {
			entry.Text = entry.Description
		}
		entry.Text = excerptAround(entry.Text, 0, hostMemoryMaxTextBytes)
		return entry, true
	})
}

func (r *hostMemoryRecall) Latest(ctx context.Context, roots []string) (apptypes.HostMemoryPage, error) {
	return r.recall(ctx, roots, func(entry apptypes.HostMemoryEntry) (apptypes.HostMemoryEntry, bool) {
		entry.Text = excerptAround(entry.Description, 0, hostMemoryMaxTextBytes)
		return entry, true
	})
}

func (r *hostMemoryRecall) recall(
	ctx context.Context,
	roots []string,
	pick func(apptypes.HostMemoryEntry) (apptypes.HostMemoryEntry, bool),
) (apptypes.HostMemoryPage, error) {
	if len(roots) == 0 {
		return apptypes.HostMemoryPage{}, nil
	}
	rules, err := redaction.CompileRules(r.patterns, r.rules)
	if err != nil {
		return apptypes.HostMemoryPage{}, xerrors.Errorf("failed to compile redaction rules: %w", err)
	}
	load, err := r.source.Load(ctx, roots)
	if err != nil {
		return apptypes.HostMemoryPage{}, xerrors.Errorf("failed to read host memory: %w", err)
	}

	// The order of these steps matters: a hidden character must be gone before
	// redaction, and redaction must see the whole text before it is matched and
	// cut. Otherwise a secret could be confirmed by a search or printed in part.
	clean := func(value string) string {
		redacted, _ := redaction.ApplyWithRules(stripTerminalText(value), rules, hostMemoryRedactTarget)
		return strings.TrimSpace(redacted)
	}
	var picked []apptypes.HostMemoryEntry
	for _, entry := range load.Entries {
		entry.Title, entry.Description, entry.Text = clean(entry.Title), clean(entry.Description), clean(entry.Text)
		entry, ok := pick(entry)
		if !ok {
			continue
		}
		entry.Source = oneLine(stripTerminalText(entry.Source))
		entry.Title = oneLine(excerptAround(entry.Title, 0, hostMemoryMaxTitleBytes))
		entry.Description = ""
		entry.Text = oneLine(entry.Text)
		picked = append(picked, entry)
	}
	return apptypes.HostMemoryPageOf(inTurns(picked, hostMemoryMaxPerHost), len(picked), load.Skipped), nil
}

// inTurns takes the newest entry of each host, then the second newest, and so
// on, so that one host cannot use up the space.
func inTurns(entries []apptypes.HostMemoryEntry, perHost int) []apptypes.HostMemoryEntry {
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b apptypes.HostMemoryEntry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	turns := make([][]apptypes.HostMemoryEntry, perHost)
	taken := map[string]int{}
	for _, entry := range sorted {
		if turn := taken[entry.Host]; turn < perHost {
			turns[turn] = append(turns[turn], entry)
			taken[entry.Host]++
		}
	}
	return slices.Concat(turns...)
}

// excerptAround returns at most limit bytes of value around the byte offset at,
// cut between characters and marked where text is missing.
func excerptAround(value string, at, limit int) string {
	if len(value) <= limit {
		return value
	}
	start := at - hostMemoryLeadBytes
	head := hostMemoryEllipsis
	if start <= 0 {
		start, head = 0, ""
	}
	for start > 0 && start < len(value) && !utf8.RuneStart(value[start]) {
		start++
	}
	end, tail := start+limit-len(head), ""
	if end < len(value) {
		end, tail = end-len(hostMemoryEllipsis), hostMemoryEllipsis
		for end > start && !utf8.RuneStart(value[end]) {
			end--
		}
	} else {
		end = len(value)
	}
	return head + value[start:end] + tail
}

func oneLine(value string) string { return strings.Join(strings.Fields(value), " ") }

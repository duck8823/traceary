package types

import (
	"slices"
	"time"

	domtypes "github.com/duck8823/traceary/domain/types"
)

// RecentWorkSession is a top-level session with useful content: a stored
// summary, or a prompt together with some recorded result.
type RecentWorkSession struct {
	SessionID      domtypes.SessionID
	Workspace      domtypes.Workspace
	Agent          domtypes.Agent
	LastActivityAt time.Time
	Label          string
	Summary        string
	// Prompts holds the first few prompts, loaded only when the session has
	// neither a summary nor a label.
	Prompts []string
}

// RecentWorkCriteria selects recent work sessions, latest activity first.
type RecentWorkCriteria struct {
	// Workspace is the canonical session workspace. Empty means any.
	Workspace domtypes.Workspace
	// EvidenceWorkspace, when set, also requires an event recorded under it.
	EvidenceWorkspace domtypes.Workspace
	// Exclude lists sessions that must not be returned.
	Exclude []domtypes.SessionID
	Limit   int
}

// HandoffCandidate is another recent session the reader may have meant.
type HandoffCandidate struct {
	SessionID      domtypes.SessionID
	Agent          domtypes.Agent
	LastActivityAt time.Time
	Description    string
}

// LatestHandoff is the latest work session of a workspace in detail, plus a
// few other recent ones.
type LatestHandoff struct {
	Pack       domtypes.Optional[ContextPack]
	Candidates []HandoffCandidate
}

// WithSessionSummary returns a copy of the pack with another session summary.
func (c ContextPack) WithSessionSummary(summary string) ContextPack {
	c.workingState = WorkingStateOf(summary, c.workingState.CompactSummary())
	return c
}

// WithLabel returns a copy of the pack with another label.
func (c ContextPack) WithLabel(label string) ContextPack {
	c.label = label
	return c
}

// DropLastEntry returns a copy without its least important list entry: memory
// candidates go first, then memories, then the oldest recent command. It
// reports false when no entry is left.
func (c ContextPack) DropLastEntry() (ContextPack, bool) {
	switch {
	case len(c.memoryNeedsReview) > 0:
		c.memoryNeedsReview = slices.Clone(c.memoryNeedsReview[:len(c.memoryNeedsReview)-1])
	case len(c.memories) > 0:
		c.memories = slices.Clone(c.memories[:len(c.memories)-1])
	case len(c.recentCommands) > 0 || len(c.recentCommandItems) > 0:
		keep := max(len(c.recentCommands), len(c.recentCommandItems)) - 1
		c.recentCommands = slices.Clone(c.recentCommands[:min(keep, len(c.recentCommands))])
		c.recentCommandItems = slices.Clone(c.recentCommandItems[:min(keep, len(c.recentCommandItems))])
	default:
		return c, false
	}
	return c, true
}

package types

import (
	"slices"
	"time"
)

// HostMemoryEntry is one entry of a memory file that a host such as Claude
// Code or Codex owns. Its text was written by another agent and is untrusted.
type HostMemoryEntry struct {
	Host        string
	Source      string
	UpdatedAt   time.Time
	Title       string
	Description string
	Text        string
}

// HostMemoryLoad is what the host files hold for one workspace. Skipped counts
// files left out because of a read limit or a read error.
type HostMemoryLoad struct {
	Entries []HostMemoryEntry
	Skipped int
}

// HostMemoryPage holds entries that are safe to print, in the order in which
// they take up limited space: hosts in turns, the newest entry of each first.
type HostMemoryPage struct {
	entries []HostMemoryEntry
	matched int
	skipped int
}

// HostMemoryPageOf creates a page out of matched entries found.
func HostMemoryPageOf(entries []HostMemoryEntry, matched, skipped int) HostMemoryPage {
	return HostMemoryPage{entries: slices.Clone(entries), matched: matched, skipped: skipped}
}

// Entries returns the entries, newest first.
func (p HostMemoryPage) Entries() []HostMemoryEntry {
	sorted := slices.Clone(p.entries)
	slices.SortStableFunc(sorted, func(a, b HostMemoryEntry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return sorted
}

// Len returns the number of entries.
func (p HostMemoryPage) Len() int { return len(p.entries) }

// Omitted returns how many matching entries are not in the page.
func (p HostMemoryPage) Omitted() int { return p.matched - len(p.entries) }

// Skipped returns how many files were not read.
func (p HostMemoryPage) Skipped() int { return p.skipped }

// Take keeps the first n entries and counts the others as omitted.
func (p HostMemoryPage) Take(n int) HostMemoryPage {
	p.entries = p.entries[:min(max(n, 0), len(p.entries))]
	return p
}

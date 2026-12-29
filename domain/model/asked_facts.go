package model

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/xerrors"
)

const (
	// AskedFactPrefix starts each refinement line that records a fact the user
	// was asked to remember. The line is what stops the same question later.
	AskedFactPrefix = "Asked to remember: "

	// MaxAskFacts bounds one question to the user.
	MaxAskFacts = 3
	// MaxAskFactRunes bounds one fact in that question.
	MaxAskFactRunes = 200
	// maxAskedFacts bounds the lines one refinement keeps.
	maxAskedFacts = 20
)

// ErrInvalidAskFacts indicates facts that cannot be put to the user.
var ErrInvalidAskFacts = xerrors.New("invalid facts to ask")

// NormalizeAskFacts validates the facts for one question and returns them as
// single-spaced text without repeats.
func NormalizeAskFacts(facts []string) ([]string, error) {
	if len(facts) > MaxAskFacts {
		return nil, xerrors.Errorf("at most %d facts can be asked at once, got %d: %w", MaxAskFacts, len(facts), ErrInvalidAskFacts)
	}
	normalized := make([]string, 0, len(facts))
	for _, fact := range facts {
		text := strings.Join(strings.Fields(fact), " ")
		if AskedFactKey(text) == "" {
			return nil, xerrors.Errorf("a fact to ask must not be empty: %w", ErrInvalidAskFacts)
		}
		if utf8.RuneCountInString(text) > MaxAskFactRunes {
			return nil, xerrors.Errorf("a fact to ask must be at most %d characters: %w", MaxAskFactRunes, ErrInvalidAskFacts)
		}
		normalized = append(normalized, text)
	}
	return uniqueAskedFacts(normalized), nil
}

// AskedFactKey is the comparison form of a fact: case, spacing and surrounding
// punctuation do not make it a different fact.
func AskedFactKey(fact string) string {
	text := strings.ToLower(strings.Join(strings.Fields(fact), " "))
	return strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(".!?。．！？", r)
	})
}

// SplitAskedFacts separates the asked lines from the text a person reads.
func SplitAskedFacts(summary string) (string, []string) {
	if !strings.Contains(summary, AskedFactPrefix) {
		return summary, nil
	}
	var body []string
	var facts []string
	for _, line := range strings.Split(summary, "\n") {
		fact, found := strings.CutPrefix(strings.TrimLeft(line, " \t-*"), AskedFactPrefix)
		if !found {
			body = append(body, line)
			continue
		}
		if fact = strings.TrimSpace(fact); fact != "" {
			facts = append(facts, fact)
		}
	}
	return strings.TrimSpace(strings.Join(body, "\n")), facts
}

// withAskedFacts appends the asked lines to body. An empty body stays empty so
// that asked lines alone never count as a summary.
func withAskedFacts(body string, facts []string) string {
	body = strings.TrimSpace(body)
	facts = uniqueAskedFacts(facts)
	if body == "" || len(facts) == 0 {
		return body
	}
	if len(facts) > maxAskedFacts {
		facts = facts[len(facts)-maxAskedFacts:]
	}
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\n")
	for _, fact := range facts {
		b.WriteString("\n" + AskedFactPrefix + fact)
	}
	return b.String()
}

// CarryAskedFacts returns summary with the asked lines of the refinement it
// replaces and the newly asked facts. A replacement text that dropped earlier
// lines would otherwise make Traceary ask again.
func CarryAskedFacts(summary, previous string, asked []string) string {
	body, own := SplitAskedFacts(summary)
	_, carried := SplitAskedFacts(previous)
	facts := append(append(carried, own...), asked...)
	return withAskedFacts(body, facts)
}

func uniqueAskedFacts(facts []string) []string {
	seen := make(map[string]struct{}, len(facts))
	unique := make([]string, 0, len(facts))
	for _, fact := range facts {
		key := AskedFactKey(fact)
		if _, ok := seen[key]; ok || key == "" {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, fact)
	}
	return unique
}

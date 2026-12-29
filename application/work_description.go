package application

import (
	"regexp"
	"strings"
)

// WorkDescriptionMaxRunes bounds the one-line description of a session.
const WorkDescriptionMaxRunes = 120

var workListMark = regexp.MustCompile(`^(?:[-*+]|\d{1,2}[.)])\s+`)

// WorkDescription says in one line what a session was about: the purpose in its
// summary, else its label, else the first prompt written by a person. It
// returns "" when none of them has text.
func WorkDescription(summary, label string, prompts []string) string {
	if line := firstDescriptionLine(summaryPurpose(summary)); line != "" {
		return line
	}
	if line := firstDescriptionLine(label); line != "" {
		return line
	}
	for _, prompt := range prompts {
		// Antigravity wraps what the person typed in this tag. Any other leading
		// tag is a notice the host recorded as a prompt.
		prompt = strings.TrimPrefix(strings.TrimSpace(prompt), "<USER_REQUEST>")
		if strings.HasPrefix(strings.TrimSpace(prompt), "<") {
			continue
		}
		if line := firstDescriptionLine(prompt); line != "" {
			return line
		}
	}
	return ""
}

func summaryPurpose(summary string) string {
	summary = trimSummaryWrapper(summary)
	if sections := wakeEssentialSections(summary); len(sections) > 0 {
		return sections[0].body
	}
	return summary
}

func firstDescriptionLine(text string) string {
	for line := range strings.Lines(strings.ToValidUTF8(text, "")) {
		line = strings.TrimSpace(line)
		if line == "" || wakeHeadingLevel(line) > 0 || wakeCodeFence.MatchString(line) {
			continue
		}
		line = workListMark.ReplaceAllString(line, "")
		line = strings.Join(strings.Fields(strings.ReplaceAll(line, "**", "")), " ")
		if line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > WorkDescriptionMaxRunes {
			return string(runes[:WorkDescriptionMaxRunes-1]) + wakeExcerptMark
		}
		return line
	}
	return ""
}

package application

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/duck8823/traceary/domain/model"
)

const (
	wakeExcerptMark = "…"
	// wakeExcerptMinBodyBytes is the room below which the command that shows
	// the full text gives way to the summary itself.
	wakeExcerptMinBodyBytes = 160
)

// wakeSectionRole says what a known summary section tells the next session.
type wakeSectionRole int

const (
	wakeSectionOther wakeSectionRole = iota
	wakeSectionPurpose
	wakeSectionChange
	wakeSectionRemaining
)

// wakeSectionRoles maps the section titles Traceary knows to their role. The
// first group is the Claude Code compaction format, the second the format of
// `traceary session refine`. Titles with the "other" role only end a section.
var wakeSectionRoles = map[string]wakeSectionRole{
	"primary request and intent": wakeSectionPurpose,
	"key technical concepts":     wakeSectionOther,
	"files and code sections":    wakeSectionOther,
	"errors and fixes":           wakeSectionOther,
	"problem solving":            wakeSectionOther,
	"all user messages":          wakeSectionOther,
	"pending tasks":              wakeSectionRemaining,
	"current work":               wakeSectionChange,
	"optional next step":         wakeSectionRemaining,

	"motivation":  wakeSectionPurpose,
	"目的":          wakeSectionPurpose,
	"今回の目的":       wakeSectionPurpose,
	"変更":          wakeSectionChange,
	"変更点":         wakeSectionChange,
	"変更内容":        wakeSectionChange,
	"残り":          wakeSectionRemaining,
	"残作業":         wakeSectionRemaining,
	"残タスク":        wakeSectionRemaining,
	"検証":          wakeSectionOther,
	"the change":  wakeSectionChange,
	"how it went": wakeSectionRemaining,
}

var (
	// wakeSectionTitle matches "## 1. Title:", "**1. Title:**", "**Title**:"
	// and "Title: text". Group 1 is the heading mark, group 2 the title, group
	// 3 the text after the colon.
	wakeSectionTitle = regexp.MustCompile(`^ {0,3}(?:(#{1,6})\s+)?(?:\*\*)?(?:\d{1,2}\.\s+)?(?:\*\*)?([^:：*]+?)(?:\*\*)?\s*(?:[:：](?:\*\*)?\s*(.*))?$`)
	wakeCodeFence    = regexp.MustCompile("^ {0,3}(?:```|~~~)")
	wakeHeadingMark  = regexp.MustCompile(`^ {0,3}(#{1,6})\s`)
	// wakeShellSafeID limits the printed command to IDs that need no quoting.
	wakeShellSafeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)
)

type wakeSection struct {
	title string
	role  wakeSectionRole
	level int // Markdown heading level, 0 when the title is not a heading
	body  string
}

// WakeSummaryExcerpt shortens one session summary to at most maxBytes for a
// session that is starting. It takes the purpose, the change and the remaining
// work when the summary has those sections, otherwise the beginning, and adds
// the command that shows the full text. It never cuts a character in half and
// returns "" when nothing useful fits.
func WakeSummaryExcerpt(summary, sessionID string, maxBytes int64) string {
	summary, _ = model.SplitAskedFacts(summary)
	summary = trimSummaryWrapper(summary)
	if summary == "" || maxBytes <= 0 {
		return ""
	}
	if int64(len(summary)) <= maxBytes {
		return summary
	}
	footer := wakeExcerptFooter(sessionID)
	room := int(min(maxBytes, int64(len(summary)+len(footer))))
	if footer != "" && room-len(footer) < wakeExcerptMinBodyBytes {
		footer = ""
	}
	room -= len(footer)

	body := joinWakeSections(wakeEssentialSections(summary), room)
	if body == "" {
		body = clipWakeText(summary, room)
	}
	if body == "" {
		return ""
	}
	return body + footer
}

func trimSummaryWrapper(summary string) string {
	summary = strings.TrimSpace(strings.ToValidUTF8(summary, ""))
	summary = strings.TrimSuffix(strings.TrimPrefix(summary, "<summary>"), "</summary>")
	return strings.TrimSpace(summary)
}

func wakeExcerptFooter(sessionID string) string {
	if !wakeShellSafeID.MatchString(sessionID) {
		return ""
	}
	return "\nShortened. Full text: traceary context --handoff --session-id " + sessionID
}

// wakeEssentialSections returns the first non-empty section of each role, in
// the order purpose, change, remaining.
func wakeEssentialSections(summary string) []wakeSection {
	var sections []wakeSection
	var lines []string
	inFence := false
	flush := func() {
		if len(sections) > 0 {
			last := &sections[len(sections)-1]
			last.body = strings.TrimSpace(strings.Join(append([]string{last.body}, lines...), "\n"))
		}
		lines = nil
		inFence = false
	}
	for line := range strings.Lines(summary) {
		line = strings.TrimRight(line, "\r\n")
		section, ok := parseWakeSectionTitle(line)
		if !ok {
			if wakeCodeFence.MatchString(line) {
				inFence = !inFence
			}
			// An unknown heading ends the section unless it is a subheading. In
			// a code block "# ..." is a comment, not a heading.
			level := wakeHeadingLevel(line)
			if inFence || level == 0 || len(sections) == 0 || sections[len(sections)-1].level < level {
				lines = append(lines, line)
				continue
			}
			section = wakeSection{level: level}
		}
		flush()
		sections = append(sections, section)
	}
	flush()

	var essentials []wakeSection
	for _, role := range []wakeSectionRole{wakeSectionPurpose, wakeSectionChange, wakeSectionRemaining} {
		for _, section := range sections {
			if section.role == role && section.body != "" {
				essentials = append(essentials, section)
				break
			}
		}
	}
	return essentials
}

func parseWakeSectionTitle(line string) (wakeSection, bool) {
	match := wakeSectionTitle.FindStringSubmatch(line)
	if match == nil {
		return wakeSection{}, false
	}
	title := strings.TrimSpace(match[2])
	role, ok := wakeSectionRoles[strings.ToLower(title)]
	return wakeSection{title: title, role: role, level: len(match[1]), body: strings.TrimSpace(match[3])}, ok
}

func wakeHeadingLevel(line string) int {
	match := wakeHeadingMark.FindStringSubmatch(line)
	if match == nil {
		return 0
	}
	return len(match[1])
}

// joinWakeSections shares room between the sections. A section that needs less
// than its share leaves the rest to the others.
func joinWakeSections(sections []wakeSection, room int) string {
	if len(sections) == 0 {
		return ""
	}
	for _, section := range sections {
		room -= len(section.title) + len(": ")
	}
	room -= len(sections) - 1 // newlines between sections

	shares := make([]int, len(sections))
	for open := len(sections); open > 0 && room > 0; {
		share := room / open
		settled := false
		for i, section := range sections {
			if shares[i] == 0 && len(section.body) <= share {
				shares[i] = len(section.body)
				room -= shares[i]
				open--
				settled = true
			}
		}
		if settled {
			continue
		}
		for i := range sections {
			if shares[i] == 0 {
				shares[i] = share
			}
		}
		break
	}

	parts := make([]string, 0, len(sections))
	for i, section := range sections {
		if text := clipWakeText(section.body, shares[i]); text != "" {
			parts = append(parts, section.title+": "+text)
		}
	}
	return strings.Join(parts, "\n")
}

// clipWakeText cuts text to at most room bytes on a character boundary, and at
// a line end when one is close.
func clipWakeText(text string, room int) string {
	if len(text) <= room {
		return text
	}
	cut := room - len(wakeExcerptMark)
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	if cut <= 0 {
		return ""
	}
	clipped := text[:cut]
	if end := strings.LastIndexByte(clipped, '\n'); end > cut*3/4 {
		clipped = clipped[:end]
	}
	clipped = strings.TrimRight(clipped, " \t\r\n")
	if clipped == "" {
		return ""
	}
	return clipped + wakeExcerptMark
}

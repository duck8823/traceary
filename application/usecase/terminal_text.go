package usecase

import (
	"regexp"
	"strings"
	"unicode"
)

// terminalSequence matches whole escape sequences: CSI, then OSC, DCS, SOS, PM
// and APC up to their terminator or the end of the line, then short ones.
var terminalSequence = regexp.MustCompile(
	"(?:\x1b\\[|\u009b)[0-?]*[ -/]*[@-~]" +
		"|(?:\x1b[\\]PX^_]|[\u0090\u0098\u009d\u009e\u009f])[^\x07\x1b\u009c\r\n]*(?:\x07|\x1b\\\\|\u009c)?" +
		"|\x1b[ -/]*[0-~]",
)

// stripTerminalText removes escape sequences, control characters other than
// line breaks and tabs, and characters that are invisible or change the
// direction of text.
func stripTerminalText(value string) string {
	value = strings.ToValidUTF8(value, "")
	// Invisible characters go first: one inside a sequence would hide it.
	value = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, value)
	value = terminalSequence.ReplaceAllString(value, "")
	value = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(value)
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
}

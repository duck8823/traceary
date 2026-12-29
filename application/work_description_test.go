package application_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
)

func TestWorkDescription(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		summary string
		label   string
		prompts []string
		want    string
	}{
		{
			name:    "the purpose in the summary comes first",
			summary: "## The change\nMerged the parser.\n\n## Motivation\n- Ship **the importer**\n- Second point",
			label:   "label",
			prompts: []string{"prompt"},
			want:    "Ship the importer",
		},
		{
			name:    "a summary without known sections gives its first line",
			summary: "# Title\n\nPlain summary\nsecond line",
			want:    "Plain summary",
		},
		{
			name:    "the label is used without a summary",
			label:   "importer work",
			prompts: []string{"prompt"},
			want:    "importer work",
		},
		{
			name:    "host notices are not taken for a prompt",
			prompts: []string{"<task-notification>done</task-notification>", "\n  Fix   the importer\nplease"},
			want:    "Fix the importer",
		},
		{
			name:    "the Antigravity request wrapper is removed",
			prompts: []string{"<USER_REQUEST>\nFix the importer\n</USER_REQUEST>\n<ADDITIONAL_METADATA>"},
			want:    "Fix the importer",
		},
		{
			name:    "long text is cut at the limit",
			prompts: []string{strings.Repeat("あ", 200)},
			want:    strings.Repeat("あ", application.WorkDescriptionMaxRunes-1) + "…",
		},
		{
			name:    "nothing to describe",
			prompts: []string{"<notice>", "  "},
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, application.WorkDescription(tt.summary, tt.label, tt.prompts)); diff != "" {
				t.Errorf("WorkDescription() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

package filesystem

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestClaimField(t *testing.T) {
	t.Parallel()
	fields := []string{"session_id", "hook_event_name", "conversationId"}
	type match struct{ Selected, Exact bool }
	tests := []struct {
		name string
		key  string
		want match
	}{
		{name: "exact field is selected", key: "session_id", want: match{Selected: true, Exact: true}},
		{name: "camel-case field is selected", key: "conversationId", want: match{Selected: true, Exact: true}},
		{name: "case alias is selected but not exact", key: "Session_ID", want: match{Selected: true}},
		{name: "unicode fold alias is selected but not exact", key: "ſession_id", want: match{Selected: true}},
		{name: "lower-cased camel field is an alias", key: "conversationid", want: match{Selected: true}},
		{name: "unrelated key is not selected", key: "prompt_id", want: match{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			selected, exact := claimField(tt.key, fields)
			if diff := cmp.Diff(tt.want, match{Selected: selected, Exact: exact}); diff != "" {
				t.Fatalf("claimField mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestClaimPayloadAdmissible(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		limit   int
		want    bool
	}{
		{name: "payload at the limit is admitted", payload: "abcd", limit: 4, want: true},
		{name: "payload over the limit is refused", payload: "abcde", limit: 4},
		{name: "invalid UTF-8 is refused", payload: "\xff", limit: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, claimPayloadAdmissible(tt.payload, tt.limit)); diff != "" {
				t.Fatalf("admissible mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestClaimObjectClosed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rest string
		want bool
	}{
		{name: "closing brace at end of input", rest: `}`, want: true},
		{name: "closing brace with trailing whitespace", rest: "} \n", want: true},
		{name: "trailing document is refused", rest: `} {}`},
		{name: "missing closing brace is refused", rest: ``},
		{name: "array close is refused", rest: `]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			decoder := json.NewDecoder(strings.NewReader(`{` + tt.rest))
			if _, err := decoder.Token(); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, claimObjectClosed(decoder)); diff != "" {
				t.Fatalf("closed mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

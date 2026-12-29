package model_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/model"
)

func TestNormalizeAskFacts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		facts   []string
		want    []string
		wantErr bool
	}{
		{name: "none", want: []string{}},
		{name: "single-spaces and removes repeats", facts: []string{" Use  tabs\nhere ", "use tabs here."}, want: []string{"Use tabs here"}},
		{name: "more than three", facts: []string{"a", "b", "c", "d"}, wantErr: true},
		{name: "only punctuation", facts: []string{" 。 "}, wantErr: true},
		{name: "two hundred characters fit", facts: []string{strings.Repeat("あ", 200)}, want: []string{strings.Repeat("あ", 200)}},
		{name: "longer than two hundred characters", facts: []string{strings.Repeat("あ", 201)}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.NormalizeAskFacts(tt.facts)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NormalizeAskFacts() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !errors.Is(err, model.ErrInvalidAskFacts) {
					t.Fatalf("error = %v, want ErrInvalidAskFacts", err)
				}
				return
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("NormalizeAskFacts() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCarryAskedFacts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		summary  string
		previous string
		asked    []string
		want     string
	}{
		{name: "no facts leaves the text", summary: "body", previous: "old", want: "body"},
		{name: "keeps earlier lines the new text dropped", summary: "new", previous: "old\n\nAsked to remember: A", asked: []string{"B"}, want: "new\n\nAsked to remember: A\nAsked to remember: B"},
		{name: "does not repeat a line the agent kept", summary: "new\n- Asked to remember: a.", previous: "old\n\nAsked to remember: A", want: "new\n\nAsked to remember: A"},
		{name: "asked lines alone are not a summary", summary: "Asked to remember: A", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, model.CarryAskedFacts(tt.summary, tt.previous, tt.asked)); diff != "" {
				t.Fatalf("CarryAskedFacts() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCarryAskedFacts_KeepsTheLatestTwenty(t *testing.T) {
	t.Parallel()
	text := "body"
	for i := range 25 {
		text = model.CarryAskedFacts("body", text, []string{fmt.Sprintf("fact %d", i)})
	}
	_, facts := model.SplitAskedFacts(text)
	if len(facts) != 20 || facts[0] != "fact 5" || facts[19] != "fact 24" {
		t.Fatalf("facts = %v", facts)
	}
}

package cli

import (
	"testing"
	"time"
)

func TestQuotaTextUnknownValuesAreNeverPercentages(t *testing.T) {
	zero, full := 0.0, 100.0
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "unknown remaining prints a dash", got: quotaPercentText(nil), want: "-"},
		{name: "known zero stays zero", got: quotaPercentText(&zero), want: "0.00%"},
		{name: "known full stays full", got: quotaPercentText(&full), want: "100.00%"},
		{name: "unknown reset prints a dash", got: quotaStringText(nil), want: "-"},
		{name: "unknown reset countdown prints a dash", got: quotaResetsInText(nil, now), want: "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

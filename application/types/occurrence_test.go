package types_test

import (
	"context"
	"testing"
	"time"

	apptypes "github.com/duck8823/traceary/application/types"
)

func TestOccurrenceClock(t *testing.T) {
	t.Parallel()
	past := time.Date(2026, 9, 1, 2, 3, 4, 0, time.UTC)
	tests := []struct {
		name       string
		occurredAt time.Time
		want       time.Time
	}{
		{name: "uses the recorded time", occurredAt: past, want: past},
		{name: "falls back to the system time without a recorded time"},
		{name: "ignores a time in the future", occurredAt: time.Now().Add(time.Hour)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			before := time.Now()
			got := apptypes.OccurrenceClock(apptypes.WithOccurredAt(context.Background(), tt.occurredAt)).Now()
			if !tt.want.IsZero() {
				if !got.Equal(tt.want) {
					t.Fatalf("Now() = %v, want %v", got, tt.want)
				}
				return
			}
			if got.Before(before) || got.After(time.Now()) {
				t.Fatalf("Now() = %v, want the current time", got)
			}
		})
	}
}

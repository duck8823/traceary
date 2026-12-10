package model_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

func validQuotaInput(at time.Time) model.QuotaSnapshotInput {
	return model.QuotaSnapshotInput{
		Host:             types.QuotaHostClaude,
		Bucket:           "seven_day",
		Window:           types.QuotaWindowWeekly,
		RemainingPercent: types.Some(58.8),
		ResetsAt:         types.Some(at.Add(48 * time.Hour)),
		CapturedAt:       at,
		Source:           types.QuotaSourceClaudeStatusline,
	}
}

func TestQuotaSnapshotOf_RejectsInvalidFields(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	tests := map[string]func(*model.QuotaSnapshotInput){
		"unknown host":           func(in *model.QuotaSnapshotInput) { in.Host = "gemini" },
		"empty bucket":           func(in *model.QuotaSnapshotInput) { in.Bucket = "" },
		"bucket with slash":      func(in *model.QuotaSnapshotInput) { in.Bucket = "a/b" },
		"unknown window":         func(in *model.QuotaSnapshotInput) { in.Window = "five_hour" },
		"source of another host": func(in *model.QuotaSnapshotInput) { in.Source = types.QuotaSourceCodexAppServer },
		"remaining above 100":    func(in *model.QuotaSnapshotInput) { in.RemainingPercent = types.Some(100.1) },
		"remaining below 0":      func(in *model.QuotaSnapshotInput) { in.RemainingPercent = types.Some(-0.1) },
		"remaining NaN":          func(in *model.QuotaSnapshotInput) { in.RemainingPercent = types.Some(math.NaN()) },
		"zero captured-at":       func(in *model.QuotaSnapshotInput) { in.CapturedAt = time.Time{} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			input := validQuotaInput(at)
			mutate(&input)
			if _, err := model.QuotaSnapshotOf(input); !errors.Is(err, types.ErrInvalidQuota) {
				t.Fatalf("QuotaSnapshotOf() error = %v, want ErrInvalidQuota", err)
			}
		})
	}
}

func TestQuotaSnapshot_StatusAt(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	maxAge := 6 * time.Hour
	tests := []struct {
		name   string
		mutate func(*model.QuotaSnapshotInput)
		now    time.Time
		want   types.QuotaStatus
	}{
		{name: "fresh complete value is current", mutate: func(*model.QuotaSnapshotInput) {}, now: at.Add(time.Minute), want: types.QuotaStatusCurrent},
		{name: "old capture is stale", mutate: func(*model.QuotaSnapshotInput) {}, now: at.Add(7 * time.Hour), want: types.QuotaStatusStale},
		{name: "passed reset is stale even when fresh", mutate: func(in *model.QuotaSnapshotInput) {
			in.ResetsAt = types.Some(at.Add(time.Second))
		}, now: at.Add(time.Minute), want: types.QuotaStatusStale},
		{name: "missing remaining is partial", mutate: func(in *model.QuotaSnapshotInput) {
			in.RemainingPercent = types.None[float64]()
		}, now: at, want: types.QuotaStatusPartial},
		{name: "missing reset is partial", mutate: func(in *model.QuotaSnapshotInput) {
			in.ResetsAt = types.None[time.Time]()
		}, now: at, want: types.QuotaStatusPartial},
		{name: "missing reset and old capture is stale", mutate: func(in *model.QuotaSnapshotInput) {
			in.ResetsAt = types.None[time.Time]()
		}, now: at.Add(7 * time.Hour), want: types.QuotaStatusStale},
		{name: "disabled wins", mutate: func(in *model.QuotaSnapshotInput) {
			in.Disabled = true
		}, now: at.Add(7 * time.Hour), want: types.QuotaStatusDisabled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := validQuotaInput(at)
			tt.mutate(&input)
			snapshot, err := model.QuotaSnapshotOf(input)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, snapshot.StatusAt(tt.now, maxAge)); diff != "" {
				t.Fatalf("StatusAt() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

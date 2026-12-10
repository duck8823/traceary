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
		"unknown window":         func(in *model.QuotaSnapshotInput) { in.Window = "daily" },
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

func TestBindingQuotaSnapshot(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	maxAge := 6 * time.Hour
	window := func(bucket types.QuotaBucket, kind types.QuotaWindow, remaining types.Optional[float64], reset time.Duration, capturedAgo time.Duration) model.QuotaSnapshot {
		t.Helper()
		input := validQuotaInput(at.Add(-capturedAgo))
		input.Bucket = bucket
		input.Window = kind
		input.RemainingPercent = remaining
		input.ResetsAt = types.Some(at.Add(reset))
		snapshot, err := model.QuotaSnapshotOf(input)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	tests := []struct {
		name      string
		snapshots []model.QuotaSnapshot
		want      string
		wantFound bool
	}{
		{
			name: "lowest remaining binds even when the window is shorter",
			snapshots: []model.QuotaSnapshot{
				window("seven_day", types.QuotaWindowWeekly, types.Some(62.0), 72*time.Hour, 0),
				window("five_hour", types.QuotaWindowFiveHour, types.Some(18.0), 2*time.Hour, 0),
			},
			want: "five_hour", wantFound: true,
		},
		{
			name: "stale window is excluded even with the lowest remaining",
			snapshots: []model.QuotaSnapshot{
				window("five_hour", types.QuotaWindowFiveHour, types.Some(3.0), 2*time.Hour, 7*time.Hour),
				window("seven_day", types.QuotaWindowWeekly, types.Some(62.0), 72*time.Hour, 0),
			},
			want: "seven_day", wantFound: true,
		},
		{
			name: "partial window without remaining value is excluded",
			snapshots: []model.QuotaSnapshot{
				window("five_hour", types.QuotaWindowFiveHour, types.None[float64](), 2*time.Hour, 0),
				window("seven_day", types.QuotaWindowWeekly, types.Some(62.0), 72*time.Hour, 0),
			},
			want: "seven_day", wantFound: true,
		},
		{
			name: "tie on remaining goes to the earliest reset",
			snapshots: []model.QuotaSnapshot{
				window("seven_day", types.QuotaWindowWeekly, types.Some(40.0), 72*time.Hour, 0),
				window("five_hour", types.QuotaWindowFiveHour, types.Some(40.0), 2*time.Hour, 0),
			},
			want: "five_hour", wantFound: true,
		},
		{
			name: "unclassified window can bind",
			snapshots: []model.QuotaSnapshot{
				window("pool-a", types.QuotaWindowUnclassified, types.Some(70.0), 10*time.Hour, 0),
				window("pool-b", types.QuotaWindowUnclassified, types.Some(20.0), 10*time.Hour, 0),
			},
			want: "pool-b", wantFound: true,
		},
		{
			name: "all stale yields no binding",
			snapshots: []model.QuotaSnapshot{
				window("five_hour", types.QuotaWindowFiveHour, types.Some(10.0), 2*time.Hour, 7*time.Hour),
				window("seven_day", types.QuotaWindowWeekly, types.Some(50.0), -time.Hour, 0),
			},
		},
		{name: "no windows yields no binding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, found := model.BindingQuotaSnapshot(tt.snapshots, at, maxAge)
			if found != tt.wantFound {
				t.Fatalf("BindingQuotaSnapshot() found = %v, want %v", found, tt.wantFound)
			}
			if found && got.Bucket().String() != tt.want {
				t.Fatalf("BindingQuotaSnapshot() bucket = %q, want %q", got.Bucket(), tt.want)
			}
		})
	}
}

package model_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

func TestQuotaSnapshot_SupersessionOf(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reset := at.Add(48 * time.Hour)
	stored := func(mutate func(*model.QuotaSnapshotInput)) model.QuotaSnapshotInput {
		input := validQuotaInput(at)
		input.RemainingPercent = types.Some(40.0)
		input.ResetsAt = types.Some(reset)
		if mutate != nil {
			mutate(&input)
		}
		return input
	}
	incoming := func(after time.Duration, remaining types.Optional[float64], resetsAt types.Optional[time.Time]) func(*model.QuotaSnapshotInput) {
		return func(in *model.QuotaSnapshotInput) {
			in.CapturedAt = at.Add(after)
			in.RemainingPercent = remaining
			in.ResetsAt = resetsAt
		}
	}
	tests := []struct {
		name     string
		stored   model.QuotaSnapshotInput
		incoming func(*model.QuotaSnapshotInput)
		want     model.QuotaSupersession
	}{
		{
			name:     "lower remaining in the same window replaces",
			stored:   stored(nil),
			incoming: incoming(time.Minute, types.Some(35.0), types.Some(reset)),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "idle session with higher remaining in the same window is kept out",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(60.0), types.Some(reset)),
			want:     model.QuotaSupersessionKeepStoredUsage,
		},
		{
			name:     "higher remaining with a drifting relative reset is still the same window",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(60.0), types.Some(reset.Add(-30*time.Second))),
			want:     model.QuotaSupersessionKeepStoredUsage,
		},
		{
			name:     "unknown remaining never replaces a known value of the same window",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.None[float64](), types.Some(reset)),
			want:     model.QuotaSupersessionKeepStoredUsage,
		},
		{
			name:     "known remaining replaces an unknown value of the same window",
			stored:   stored(func(in *model.QuotaSnapshotInput) { in.RemainingPercent = types.None[float64]() }),
			incoming: incoming(time.Hour, types.Some(60.0), types.Some(reset)),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "idle session from an ended window is kept out while the stored window is open",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(90.0), types.Some(at.Add(-time.Hour))),
			want:     model.QuotaSupersessionKeepStaleWindow,
		},
		{
			name:     "unknown reset is kept out while the stored window is open",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(10.0), types.None[time.Time]()),
			want:     model.QuotaSupersessionKeepStaleWindow,
		},
		{
			name:     "a later reset is a new window and replaces with more remaining",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(100.0), types.Some(reset.Add(7*24*time.Hour))),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "an earlier reset still in the future means the host moved the reset",
			stored:   stored(nil),
			incoming: incoming(time.Hour, types.Some(100.0), types.Some(at.Add(5*time.Hour))),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "after the stored window ended any newer capture replaces",
			stored:   stored(func(in *model.QuotaSnapshotInput) { in.ResetsAt = types.Some(at.Add(time.Minute)) }),
			incoming: incoming(time.Hour, types.Some(95.0), types.Some(at.Add(-time.Hour))),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "stored value without a reset is replaced by a newer capture",
			stored:   stored(func(in *model.QuotaSnapshotInput) { in.ResetsAt = types.None[time.Time]() }),
			incoming: incoming(time.Hour, types.Some(95.0), types.None[time.Time]()),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:     "an older capture never replaces",
			stored:   stored(nil),
			incoming: incoming(-time.Second, types.Some(10.0), types.Some(reset)),
			want:     model.QuotaSupersessionKeepNewerCapture,
		},
		{
			name:     "an identical value within the refresh interval is not rewritten",
			stored:   stored(nil),
			incoming: incoming(model.QuotaUnchangedRefreshInterval-time.Nanosecond, types.Some(40.0), types.Some(reset)),
			want:     model.QuotaSupersessionKeepUnchanged,
		},
		{
			name:     "an identical value with a drifting relative reset is unchanged",
			stored:   stored(nil),
			incoming: incoming(time.Second, types.Some(40.0), types.Some(reset.Add(2*time.Second))),
			want:     model.QuotaSupersessionKeepUnchanged,
		},
		{
			name:     "an identical value after the refresh interval refreshes the capture time",
			stored:   stored(nil),
			incoming: incoming(model.QuotaUnchangedRefreshInterval, types.Some(40.0), types.Some(reset)),
			want:     model.QuotaSupersessionReplace,
		},
		{
			name:   "a disabled flag change is written at once",
			stored: stored(nil),
			incoming: func(in *model.QuotaSnapshotInput) {
				incoming(time.Second, types.Some(40.0), types.Some(reset))(in)
				in.Disabled = true
			},
			want: model.QuotaSupersessionReplace,
		},
		{
			name:   "a disabled bucket with no usage or reset replaces an open window",
			stored: stored(nil),
			incoming: func(in *model.QuotaSnapshotInput) {
				incoming(time.Second, types.None[float64](), types.None[time.Time]())(in)
				in.Disabled = true
			},
			want: model.QuotaSupersessionReplace,
		},
		{
			name:   "a disabled bucket with a reset but no usage replaces an open window",
			stored: stored(nil),
			incoming: func(in *model.QuotaSnapshotInput) {
				incoming(time.Second, types.None[float64](), types.Some(reset))(in)
				in.Disabled = true
			},
			want: model.QuotaSupersessionReplace,
		},
		{
			name:   "an older disabled capture still never replaces a newer one",
			stored: stored(nil),
			incoming: func(in *model.QuotaSnapshotInput) {
				incoming(-time.Second, types.None[float64](), types.None[time.Time]())(in)
				in.Disabled = true
			},
			want: model.QuotaSupersessionKeepNewerCapture,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			storedSnapshot, err := model.QuotaSnapshotOf(tt.stored)
			if err != nil {
				t.Fatal(err)
			}
			input := tt.stored
			tt.incoming(&input)
			incomingSnapshot, err := model.QuotaSnapshotOf(input)
			if err != nil {
				t.Fatal(err)
			}
			got := incomingSnapshot.SupersessionOf(storedSnapshot)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("SupersessionOf() mismatch (-want +got):\n%s", diff)
			}
			if got.Replaces() != (tt.want == model.QuotaSupersessionReplace) {
				t.Fatalf("Replaces() = %v for %s", got.Replaces(), got)
			}
		})
	}
}

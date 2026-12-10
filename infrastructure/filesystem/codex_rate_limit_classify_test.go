package filesystem

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

func TestCodexWindowReadings_ClassifiesByDuration(t *testing.T) {
	t.Parallel()
	reset := time.Unix(1765900000, 0).UTC()
	tests := []struct {
		name   string
		result string
		want   []application.QuotaReading
	}{
		{
			name:   "weekly in primary and five hour in secondary are classified by duration, not position",
			result: `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":30,"windowDurationMins":10080,"resetsAt":1765900000},"secondary":{"usedPercent":70,"windowDurationMins":300,"resetsAt":1765900000}}}`,
			want: []application.QuotaReading{
				{Bucket: "codex:weekly", Window: types.QuotaWindowWeekly, RemainingPercent: types.Some(70.0), ResetsAt: types.Some(reset)},
				{Bucket: "codex:five_hour", Window: types.QuotaWindowFiveHour, RemainingPercent: types.Some(30.0), ResetsAt: types.Some(reset)},
			},
		},
		{
			name:   "unknown duration is kept as an unclassified row labeled by minutes",
			result: `{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":1440,"resetsAt":1765900000}}}`,
			want: []application.QuotaReading{
				{Bucket: "codex:1440m", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(90.0), ResetsAt: types.Some(reset)},
			},
		},
		{
			name:   "missing or non-positive duration is skipped",
			result: `{"rateLimits":{"primary":{"usedPercent":10,"resetsAt":1765900000},"secondary":{"usedPercent":10,"windowDurationMins":0}}}`,
			want:   []application.QuotaReading{},
		},
		{
			name:   "missing used percent and reset are partial",
			result: `{"rateLimits":{"primary":{"windowDurationMins":300}}}`,
			want: []application.QuotaReading{
				{Bucket: "codex:five_hour", Window: types.QuotaWindowFiveHour, RemainingPercent: types.None[float64](), ResetsAt: types.None[time.Time]()},
			},
		},
		{
			name:   "duplicate duration keeps the first window only",
			result: `{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":300},"secondary":{"usedPercent":90,"windowDurationMins":300}}}`,
			want: []application.QuotaReading{
				{Bucket: "codex:five_hour", Window: types.QuotaWindowFiveHour, RemainingPercent: types.Some(90.0), ResetsAt: types.None[time.Time]()},
			},
		},
		{
			name:   "no rate limits yields nothing",
			result: `{}`,
			want:   []application.QuotaReading{},
		},
		{
			name:   "invalid limit id is skipped",
			result: `{"rateLimitsByLimitId":{"bad id":{"primary":{"usedPercent":10,"windowDurationMins":300}}}}`,
			want:   []application.QuotaReading{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := codexWindowReadings(json.RawMessage(tt.result))
			if err != nil {
				t.Fatalf("codexWindowReadings() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got, cmp.AllowUnexported(types.Optional[float64]{}, types.Optional[time.Time]{})); diff != "" {
				t.Fatalf("codexWindowReadings() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCodexWindowReadings_RejectsMalformedResult(t *testing.T) {
	t.Parallel()
	_, err := codexWindowReadings(json.RawMessage(`{"rateLimits":"x"}`))
	if application.QuotaReadErrorCode(err) != application.QuotaReadErrorProtocol {
		t.Fatalf("codexWindowReadings() error = %v", err)
	}
}

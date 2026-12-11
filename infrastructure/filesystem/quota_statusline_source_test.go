package filesystem_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
)

var quotaNow = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

func quotaCmpOptions() cmp.Option {
	return cmp.AllowUnexported(types.Optional[float64]{}, types.Optional[time.Time]{})
}

func TestClaudeQuotaSource_Decode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		want    []application.QuotaReading
	}{
		{
			name: "five hour and seven day windows are separate rows",
			payload: `{"session_id":"s","model":{"id":"m"},"email":"private@example.com",
			  "rate_limits":{"five_hour":{"used_percentage":23.5,"resets_at":1738425600},
			  "seven_day":{"used_percentage":41.2,"resets_at":1738857600}}}`,
			want: []application.QuotaReading{
				{
					Bucket: "five_hour", Window: types.QuotaWindowFiveHour,
					RemainingPercent: types.Some(100 - 23.5),
					ResetsAt:         types.Some(time.Unix(1738425600, 0).UTC()),
				},
				{
					Bucket: "seven_day", Window: types.QuotaWindowWeekly,
					RemainingPercent: types.Some(100 - 41.2),
					ResetsAt:         types.Some(time.Unix(1738857600, 0).UTC()),
				},
			},
		},
		{name: "rate limits absent", payload: `{"session_id":"s"}`},
		{name: "rate limits empty", payload: `{"rate_limits":{}}`},
		{
			name:    "only five hour window present is not reported as weekly",
			payload: `{"rate_limits":{"five_hour":{"used_percentage":10,"resets_at":1738425600}}}`,
			want: []application.QuotaReading{{
				Bucket: "five_hour", Window: types.QuotaWindowFiveHour,
				RemainingPercent: types.Some(90.0),
				ResetsAt:         types.Some(time.Unix(1738425600, 0).UTC()),
			}},
		},
		{
			name:    "unknown window names are ignored",
			payload: `{"rate_limits":{"one_day":{"used_percentage":10,"resets_at":1738425600}}}`,
		},
		{
			name:    "null percentage is partial",
			payload: `{"rate_limits":{"seven_day":{"used_percentage":null,"resets_at":1738857600}}}`,
			want: []application.QuotaReading{{
				Bucket: "seven_day", Window: types.QuotaWindowWeekly,
				RemainingPercent: types.None[float64](),
				ResetsAt:         types.Some(time.Unix(1738857600, 0).UTC()),
			}},
		},
		{
			name:    "missing reset time is partial",
			payload: `{"rate_limits":{"five_hour":{"used_percentage":50}}}`,
			want: []application.QuotaReading{{
				Bucket: "five_hour", Window: types.QuotaWindowFiveHour,
				RemainingPercent: types.Some(50.0),
				ResetsAt:         types.None[time.Time](),
			}},
		},
		{
			name:    "exceeded limit clamps to zero remaining",
			payload: `{"rate_limits":{"seven_day":{"used_percentage":104}}}`,
			want: []application.QuotaReading{{
				Bucket: "seven_day", Window: types.QuotaWindowWeekly,
				RemainingPercent: types.Some(0.0),
				ResetsAt:         types.None[time.Time](),
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := filesystem.NewClaudeQuotaSource().Decode(context.Background(), strings.NewReader(tt.payload), quotaNow)
			if err != nil {
				t.Fatalf("Decode() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got, quotaCmpOptions()); diff != "" {
				t.Fatalf("Decode() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// Antigravity buckets carry no window length, so every bucket (even one
// whose ID mentions "weekly") stays unclassified.
func TestAntigravityQuotaSource_Decode(t *testing.T) {
	t.Parallel()
	payload := `{"version":"1.5.0","product":"antigravity","email":"private@example.com",
	  "quota":{
	    "gemini-weekly":{"remaining_fraction":0.9378,"reset_time":"2026-12-17T07:50:32Z","reset_in_seconds":560580},
	    "unknown-shared":{"remaining_amount":12,"reset_in_seconds":3600},
	    "off-bucket":{"remaining_fraction":1,"disabled":true},
	    "bad bucket id":{"remaining_fraction":0.5},
	    "gemini/pro":{"remaining_fraction":0.25,"reset_time":"0001-01-01T00:00:00Z","reset_in_seconds":60},
	    "zero-reset":{"remaining_fraction":0.75,"reset_time":"0001-01-01T00:00:00Z"}
	  }}`
	got, err := filesystem.NewAntigravityQuotaSource().Decode(context.Background(), strings.NewReader(payload), quotaNow)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	// Bucket IDs are passed through for the use case to validate (and
	// report), and a zero reset_time is a placeholder, not a reset.
	want := []application.QuotaReading{
		{Bucket: "bad bucket id", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(50.0), ResetsAt: types.None[time.Time]()},
		{Bucket: "gemini-weekly", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(93.78), ResetsAt: types.Some(time.Date(2026, 12, 17, 7, 50, 32, 0, time.UTC))},
		{Bucket: "gemini/pro", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(25.0), ResetsAt: types.Some(quotaNow.Add(time.Minute))},
		{Bucket: "off-bucket", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(100.0), ResetsAt: types.None[time.Time](), Disabled: true},
		{Bucket: "unknown-shared", Window: types.QuotaWindowUnclassified, RemainingPercent: types.None[float64](), ResetsAt: types.Some(quotaNow.Add(time.Hour))},
		{Bucket: "zero-reset", Window: types.QuotaWindowUnclassified, RemainingPercent: types.Some(75.0), ResetsAt: types.None[time.Time]()},
	}
	if diff := cmp.Diff(want, got, quotaCmpOptions(), cmp.Comparer(func(a, b float64) bool {
		d := a - b
		return d < 1e-9 && d > -1e-9
	})); diff != "" {
		t.Fatalf("Decode() mismatch (-want +got):\n%s", diff)
	}
}

func TestAntigravityQuotaSource_IgnoresOtherProductsAndMissingQuota(t *testing.T) {
	t.Parallel()
	for name, payload := range map[string]string{
		"other product": `{"product":"other","quota":{"gemini-weekly":{"remaining_fraction":0.5}}}`,
		"no quota":      `{"product":"antigravity"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := filesystem.NewAntigravityQuotaSource().Decode(context.Background(), strings.NewReader(payload), quotaNow)
			if err != nil || len(got) != 0 {
				t.Fatalf("Decode() = %v, %v", got, err)
			}
		})
	}
}

func TestQuotaStatuslineSources_RejectWithoutEchoingPayload(t *testing.T) {
	t.Parallel()
	private := "PRIVATE-TOKEN-VALUE"
	sources := map[string]application.QuotaStatuslineSource{
		"claude":      filesystem.NewClaudeQuotaSource(),
		"antigravity": filesystem.NewAntigravityQuotaSource(),
	}
	payloads := map[string]string{
		"malformed":  `{"email":"` + private + `"`,
		"oversized":  strings.Repeat(private, 70000),
		"wrong type": `{"rate_limits":"` + private + `","quota":"` + private + `"}`,
	}
	for sourceName, source := range sources {
		for payloadName, payload := range payloads {
			t.Run(sourceName+" "+payloadName, func(t *testing.T) {
				t.Parallel()
				_, err := source.Decode(context.Background(), strings.NewReader(payload), quotaNow)
				if err == nil || strings.Contains(err.Error(), private) {
					t.Fatalf("Decode() error = %v", err)
				}
			})
		}
	}
}

// The payload limit applies to valid JSON too: a payload of exactly 1 MiB is
// decoded, one byte more is refused.
func TestClaudeQuotaSource_EnforcesThePayloadLimitOnValidJSON(t *testing.T) {
	t.Parallel()
	const limit = 1 << 20
	prefix := `{"rate_limits":{"seven_day":{"used_percentage":40,"resets_at":1738857600}},"pad":"`
	payload := func(size int) string { return prefix + strings.Repeat("x", size-len(prefix)-2) + `"}` }
	tests := []struct {
		name  string
		size  int
		fails bool
	}{
		{name: "exactly the limit", size: limit},
		{name: "one byte over the limit", size: limit + 1, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := payload(tt.size)
			if len(body) != tt.size {
				t.Fatalf("payload size = %d, want %d", len(body), tt.size)
			}
			got, err := filesystem.NewClaudeQuotaSource().Decode(context.Background(), strings.NewReader(body), quotaNow)
			if tt.fails {
				if err == nil {
					t.Fatalf("Decode() = %v, want an oversized-payload error", got)
				}
				return
			}
			if err != nil || len(got) != 1 {
				t.Fatalf("Decode() = %v, %v", got, err)
			}
		})
	}
}

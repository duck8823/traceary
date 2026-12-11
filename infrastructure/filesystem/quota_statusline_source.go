package filesystem

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"sort"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

// maxQuotaStatuslineBytes bounds one statusline payload. Larger input is
// rejected without echoing any of it.
const maxQuotaStatuslineBytes = 1 << 20

// maxAntigravityQuotaBuckets bounds the number of buckets kept per payload.
const maxAntigravityQuotaBuckets = 32

var errQuotaStatuslinePayload = xerrors.New("statusline quota payload is malformed or oversized")

func readQuotaStatusline(input io.Reader, target any) error {
	data, err := io.ReadAll(io.LimitReader(input, maxQuotaStatuslineBytes+1))
	if err != nil {
		return xerrors.Errorf("failed to read statusline payload: %w", err)
	}
	if len(data) > maxQuotaStatuslineBytes {
		return errQuotaStatuslinePayload
	}
	if err := json.Unmarshal(data, target); err != nil {
		// Never wrap the decoder error: it can quote payload bytes.
		return errQuotaStatuslinePayload
	}
	return nil
}

// ClaudeQuotaSource decodes only rate_limits.five_hour and
// rate_limits.seven_day from Claude Code statusline stdin. Each window is its
// own row (buckets "five_hour" and "seven_day"); a missing window is never
// substituted by the other one, and every other field is ignored.
type ClaudeQuotaSource struct{}

// NewClaudeQuotaSource creates the Claude Code statusline quota decoder.
func NewClaudeQuotaSource() ClaudeQuotaSource { return ClaudeQuotaSource{} }

type claudeQuotaWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

type claudeQuotaPayload struct {
	RateLimits *struct {
		FiveHour *claudeQuotaWindow `json:"five_hour"`
		SevenDay *claudeQuotaWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

// Decode returns one reading per reported window, or nothing when Claude Code
// has not reported rate limits (non-subscriber, before the first API
// response, or after the window reset).
func (ClaudeQuotaSource) Decode(_ context.Context, input io.Reader, _ time.Time) ([]application.QuotaReading, error) {
	var payload claudeQuotaPayload
	if err := readQuotaStatusline(input, &payload); err != nil {
		return nil, err
	}
	if payload.RateLimits == nil {
		return nil, nil
	}
	windows := []struct {
		bucket types.QuotaBucket
		kind   types.QuotaWindow
		value  *claudeQuotaWindow
	}{
		{bucket: "five_hour", kind: types.QuotaWindowFiveHour, value: payload.RateLimits.FiveHour},
		{bucket: "seven_day", kind: types.QuotaWindowWeekly, value: payload.RateLimits.SevenDay},
	}
	var readings []application.QuotaReading
	for _, window := range windows {
		if window.value == nil {
			continue
		}
		readings = append(readings, application.QuotaReading{
			Bucket:           window.bucket,
			Window:           window.kind,
			RemainingPercent: remainingFromUsed(window.value.UsedPercentage),
			ResetsAt:         unixSecondsTime(window.value.ResetsAt),
		})
	}
	return readings, nil
}

// AntigravityQuotaSource decodes the agy CLI statusline quota map. Each map
// key becomes its own row. The payload carries no window length and the
// buckets do not follow a weekly cadence, so every bucket is unclassified;
// its own reset time is what the read surface shows.
type AntigravityQuotaSource struct{}

// NewAntigravityQuotaSource creates the Antigravity statusline quota decoder.
func NewAntigravityQuotaSource() AntigravityQuotaSource { return AntigravityQuotaSource{} }

type antigravityQuotaBucket struct {
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         *string  `json:"reset_time"`
	ResetInSeconds    *float64 `json:"reset_in_seconds"`
	Disabled          *bool    `json:"disabled"`
}

type antigravityQuotaPayload struct {
	Product *string                            `json:"product"`
	Quota   map[string]*antigravityQuotaBucket `json:"quota"`
}

// Decode returns one reading per bucket. The bucket ID is passed through
// unvalidated: the use case validates each reading on its own, records the
// valid ones and reports a rejected bucket instead of silently dropping it.
func (AntigravityQuotaSource) Decode(_ context.Context, input io.Reader, now time.Time) ([]application.QuotaReading, error) {
	var payload antigravityQuotaPayload
	if err := readQuotaStatusline(input, &payload); err != nil {
		return nil, err
	}
	if payload.Product != nil && *payload.Product != "antigravity" {
		return nil, nil
	}
	keys := make([]string, 0, len(payload.Quota))
	for key := range payload.Quota {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	readings := make([]application.QuotaReading, 0, len(keys))
	for _, key := range keys {
		if len(readings) == maxAntigravityQuotaBuckets {
			break
		}
		value := payload.Quota[key]
		if value == nil {
			continue
		}
		reading := application.QuotaReading{
			Bucket:           types.QuotaBucket(key),
			Window:           types.QuotaWindowUnclassified,
			RemainingPercent: remainingFromFraction(value.RemainingFraction),
			ResetsAt:         antigravityResetTime(value, now),
			Disabled:         value.Disabled != nil && *value.Disabled,
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

func antigravityResetTime(value *antigravityQuotaBucket, now time.Time) types.Optional[time.Time] {
	if value.ResetTime != nil {
		// A zero or pre-epoch reset_time (for example 0001-01-01T00:00:00Z)
		// is a placeholder, not a reset: fall back to reset_in_seconds.
		if parsed, err := time.Parse(time.RFC3339, *value.ResetTime); err == nil && parsed.Unix() > 0 {
			return types.Some(parsed.UTC())
		}
	}
	if value.ResetInSeconds != nil {
		seconds := *value.ResetInSeconds
		if !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds >= 0 && seconds <= maxQuotaResetHorizonSeconds {
			return types.Some(now.Add(time.Duration(seconds) * time.Second).UTC())
		}
	}
	return types.None[time.Time]()
}

// maxQuotaResetHorizonSeconds rejects reset offsets beyond one year.
const maxQuotaResetHorizonSeconds = 366 * 24 * 60 * 60

func remainingFromFraction(fraction *float64) types.Optional[float64] {
	if fraction == nil || math.IsNaN(*fraction) || *fraction < 0 || *fraction > 1 {
		return types.None[float64]()
	}
	return types.Some(*fraction * 100)
}

// remainingFromUsed converts a host used percentage into remaining percent.
// Values above 100 (an exceeded limit) clamp to 0 remaining.
func remainingFromUsed(used *float64) types.Optional[float64] {
	if used == nil || math.IsNaN(*used) || math.IsInf(*used, 0) || *used < 0 {
		return types.None[float64]()
	}
	return types.Some(math.Max(0, 100-*used))
}

func unixSecondsTime(seconds *float64) types.Optional[time.Time] {
	if seconds == nil || math.IsNaN(*seconds) || math.IsInf(*seconds, 0) || *seconds <= 0 || *seconds > 1<<40 {
		return types.None[time.Time]()
	}
	return types.Some(time.Unix(int64(*seconds), 0).UTC())
}

package filesystem

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"sort"
	"strings"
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

// ClaudeQuotaSource decodes only rate_limits.seven_day from Claude Code
// statusline stdin. Every other field, including the five-hour window, is
// ignored, so a missing weekly window is never substituted.
type ClaudeQuotaSource struct{}

// NewClaudeQuotaSource creates the Claude Code statusline quota decoder.
func NewClaudeQuotaSource() ClaudeQuotaSource { return ClaudeQuotaSource{} }

type claudeQuotaWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

type claudeQuotaPayload struct {
	RateLimits *struct {
		SevenDay *claudeQuotaWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

// Decode returns the weekly reading, or nothing when Claude Code has not
// reported rate limits (non-subscriber, before the first API response, or
// after the window reset).
func (ClaudeQuotaSource) Decode(_ context.Context, input io.Reader, _ time.Time) ([]application.QuotaReading, error) {
	var payload claudeQuotaPayload
	if err := readQuotaStatusline(input, &payload); err != nil {
		return nil, err
	}
	if payload.RateLimits == nil || payload.RateLimits.SevenDay == nil {
		return nil, nil
	}
	window := payload.RateLimits.SevenDay
	reading := application.QuotaReading{
		Bucket:           "seven_day",
		Window:           types.QuotaWindowWeekly,
		RemainingPercent: remainingFromUsed(window.UsedPercentage),
		ResetsAt:         unixSecondsTime(window.ResetsAt),
	}
	return []application.QuotaReading{reading}, nil
}

// AntigravityQuotaSource decodes the agy CLI statusline quota map. Each map
// key becomes its own row. Only buckets whose ID names a weekly window are
// classified weekly; every other bucket (including the undocumented
// Claude/GPT shared bucket) is kept as a separately labeled unclassified row.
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

// Decode returns one reading per valid bucket. Buckets with an invalid ID are
// skipped instead of failing the whole payload.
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
		bucket, err := types.QuotaBucketOf(key)
		value := payload.Quota[key]
		if err != nil || value == nil {
			continue
		}
		reading := application.QuotaReading{
			Bucket:           bucket,
			Window:           antigravityQuotaWindow(key),
			RemainingPercent: remainingFromFraction(value.RemainingFraction),
			ResetsAt:         antigravityResetTime(value, now),
			Disabled:         value.Disabled != nil && *value.Disabled,
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

// antigravityQuotaWindow classifies a bucket as weekly only when its ID
// contains a "weekly" token. The documented example is "gemini-weekly"; the
// payload has no window-duration field, so nothing else is inferred.
func antigravityQuotaWindow(key string) types.QuotaWindow {
	tokens := strings.FieldsFunc(strings.ToLower(key), func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == ':'
	})
	for _, token := range tokens {
		if token == "weekly" {
			return types.QuotaWindowWeekly
		}
	}
	return types.QuotaWindowUnclassified
}

func antigravityResetTime(value *antigravityQuotaBucket, now time.Time) types.Optional[time.Time] {
	if value.ResetTime != nil {
		if parsed, err := time.Parse(time.RFC3339, *value.ResetTime); err == nil {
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

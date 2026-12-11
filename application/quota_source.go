package application

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/duck8823/traceary/domain/types"
)

// QuotaReading is one allowlisted bucket value decoded from a host-owned
// surface. It never carries raw payload text, account identifiers or email.
// Bucket may be an unvalidated host ID; the use case validates every reading
// on its own when it builds the snapshot, so one bad bucket never drops the
// others.
type QuotaReading struct {
	Bucket           types.QuotaBucket
	Window           types.QuotaWindow
	RemainingPercent types.Optional[float64]
	ResetsAt         types.Optional[time.Time]
	Disabled         bool
}

// QuotaStatuslineSource decodes one host statusline stdin payload. An empty
// result is the supported outcome when the host has not reported quota yet.
type QuotaStatuslineSource interface {
	Decode(ctx context.Context, input io.Reader, now time.Time) ([]QuotaReading, error)
}

// DefaultCodexRateLimitTimeout bounds one Codex app-server exchange when the
// caller supplies no deadline.
const DefaultCodexRateLimitTimeout = 10 * time.Second

// CodexRateLimitReader asks the host-owned Codex app-server for every
// rate-limit window it reports. Authentication stays inside the Codex process.
type CodexRateLimitReader interface {
	ReadWindows(ctx context.Context) ([]QuotaReading, error)
}

// QuotaReadError is a body-free failure classification for a host read.
type QuotaReadError struct {
	Code string
}

// Error returns the classification code only.
func (e *QuotaReadError) Error() string { return "quota read failed: " + e.Code }

// Quota read failure codes.
const (
	QuotaReadErrorTimeout          = "timeout"
	QuotaReadErrorSpawnFailed      = "spawn_failed"
	QuotaReadErrorProtocol         = "protocol_error"
	QuotaReadErrorUsageUnavailable = "usage_unavailable"
	QuotaReadErrorRequestFailed    = "request_failed"
)

// QuotaReadErrorCode extracts the classification, or "request_failed".
func QuotaReadErrorCode(err error) string {
	var readErr *QuotaReadError
	if errors.As(err, &readErr) {
		return readErr.Code
	}
	return QuotaReadErrorRequestFailed
}

// QuotaRejectedReading names one reading that failed validation. Bucket is
// the host ID only when that ID is itself valid; otherwise it is the
// reading's position ("#3"), so an invalid ID is never echoed.
type QuotaRejectedReading struct {
	Bucket string
	Reason string
}

// Rejected reading reasons.
const (
	QuotaRejectedInvalidBucket = "invalid bucket id"
	QuotaRejectedInvalidValue  = "invalid value"
)

// QuotaRejectedReadingsError reports readings that were not recorded while
// the valid readings of the same capture were. It carries no payload text.
type QuotaRejectedReadingsError struct {
	Host     types.QuotaHost
	Saved    int
	Rejected []QuotaRejectedReading
}

// Error lists the rejected buckets and their reasons.
func (e *QuotaRejectedReadingsError) Error() string {
	parts := make([]string, 0, len(e.Rejected))
	for _, rejected := range e.Rejected {
		parts = append(parts, rejected.Bucket+" ("+rejected.Reason+")")
	}
	return strconv.Itoa(len(e.Rejected)) + " " + e.Host.String() + " quota reading(s) rejected, " +
		strconv.Itoa(e.Saved) + " recorded: " + strings.Join(parts, ", ")
}

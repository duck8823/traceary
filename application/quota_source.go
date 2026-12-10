package application

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/duck8823/traceary/domain/types"
)

// QuotaReading is one allowlisted bucket value decoded from a host-owned
// surface. It never carries raw payload text, account identifiers or email.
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

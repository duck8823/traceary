package types

import (
	"errors"
	"strings"

	"golang.org/x/xerrors"
)

// ErrInvalidQuota marks a quota value that cannot be persisted.
var ErrInvalidQuota = errors.New("invalid quota value")

// QuotaHost is an AI host whose own first-party surface reports a quota.
type QuotaHost string

const (
	// QuotaHostClaude is Claude Code (statusline rate_limits).
	QuotaHostClaude QuotaHost = "claude"
	// QuotaHostCodex is Codex (app-server account/rateLimits/read).
	QuotaHostCodex QuotaHost = "codex"
	// QuotaHostAntigravity is the Antigravity agy CLI (statusline quota map).
	QuotaHostAntigravity QuotaHost = "antigravity"
)

// QuotaHosts lists every supported host in display order.
func QuotaHosts() []QuotaHost {
	return []QuotaHost{QuotaHostClaude, QuotaHostCodex, QuotaHostAntigravity}
}

// QuotaHostOf validates a host name.
func QuotaHostOf(value string) (QuotaHost, error) {
	for _, host := range QuotaHosts() {
		if string(host) == value {
			return host, nil
		}
	}
	return "", xerrors.Errorf("unsupported quota host %q: %w", value, ErrInvalidQuota)
}

// String returns the stored host name.
func (h QuotaHost) String() string { return string(h) }

// QuotaWindow classifies a bucket's reset window. Hosts report different
// windows (Claude and Codex have both a five-hour and a weekly window;
// Antigravity buckets do not document a window length), so the kind is kept
// per row and never assumed.
type QuotaWindow string

const (
	// QuotaWindowWeekly is a window the host identifies as seven days.
	QuotaWindowWeekly QuotaWindow = "weekly"
	// QuotaWindowFiveHour is a window the host identifies as five hours.
	QuotaWindowFiveHour QuotaWindow = "five_hour"
	// QuotaWindowUnclassified is a bucket whose window length the host does
	// not document. It is kept as its own labeled row and never relabeled.
	QuotaWindowUnclassified QuotaWindow = "unclassified"
)

// QuotaWindowOf validates a window kind.
func QuotaWindowOf(value string) (QuotaWindow, error) {
	switch QuotaWindow(value) {
	case QuotaWindowWeekly, QuotaWindowFiveHour, QuotaWindowUnclassified:
		return QuotaWindow(value), nil
	default:
		return "", xerrors.Errorf("unsupported quota window %q: %w", value, ErrInvalidQuota)
	}
}

// String returns the stored window kind.
func (w QuotaWindow) String() string { return string(w) }

// QuotaSource names the host-owned surface a snapshot came from.
type QuotaSource string

const (
	// QuotaSourceClaudeStatusline is Claude Code statusline stdin.
	QuotaSourceClaudeStatusline QuotaSource = "claude_statusline"
	// QuotaSourceCodexAppServer is `codex app-server` account/rateLimits/read.
	QuotaSourceCodexAppServer QuotaSource = "codex_app_server"
	// QuotaSourceAntigravityStatusline is agy CLI statusline stdin.
	QuotaSourceAntigravityStatusline QuotaSource = "antigravity_statusline"
)

// QuotaSourceFor returns the only accepted source for host.
func QuotaSourceFor(host QuotaHost) (QuotaSource, error) {
	switch host {
	case QuotaHostClaude:
		return QuotaSourceClaudeStatusline, nil
	case QuotaHostCodex:
		return QuotaSourceCodexAppServer, nil
	case QuotaHostAntigravity:
		return QuotaSourceAntigravityStatusline, nil
	default:
		return "", xerrors.Errorf("unsupported quota host %q: %w", host, ErrInvalidQuota)
	}
}

// QuotaSourceOf validates a stored source name.
func QuotaSourceOf(value string) (QuotaSource, error) {
	switch QuotaSource(value) {
	case QuotaSourceClaudeStatusline, QuotaSourceCodexAppServer, QuotaSourceAntigravityStatusline:
		return QuotaSource(value), nil
	default:
		return "", xerrors.Errorf("unsupported quota source %q: %w", value, ErrInvalidQuota)
	}
}

// String returns the stored source name.
func (s QuotaSource) String() string { return string(s) }

// QuotaBucket is a host-provided bucket identifier. Unknown identifiers are
// accepted as long as they are short, printable labels; they are never
// interpreted beyond the explicit window classification rules. "/" is
// accepted because hosts namespace bucket IDs with it (for example a
// model family and a pool); the ID is stored and shown verbatim and is never
// used as a path.
type QuotaBucket string

const maxQuotaBucketLength = 64

// QuotaBucketOf validates a bucket identifier.
func QuotaBucketOf(value string) (QuotaBucket, error) {
	if value == "" || len(value) > maxQuotaBucketLength {
		return "", xerrors.Errorf("quota bucket must be 1..%d bytes: %w", maxQuotaBucketLength, ErrInvalidQuota)
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("._:/-", r):
		default:
			return "", xerrors.Errorf("quota bucket contains an unsupported character: %w", ErrInvalidQuota)
		}
	}
	return QuotaBucket(value), nil
}

// String returns the bucket identifier.
func (b QuotaBucket) String() string { return string(b) }

// QuotaStatus is the read-time freshness/completeness of a snapshot.
type QuotaStatus string

const (
	// QuotaStatusCurrent has a known remaining value and a future reset.
	QuotaStatusCurrent QuotaStatus = "current"
	// QuotaStatusStale was captured too long ago or its window already reset.
	QuotaStatusStale QuotaStatus = "stale"
	// QuotaStatusPartial lacks the remaining value or the reset time.
	QuotaStatusPartial QuotaStatus = "partial"
	// QuotaStatusDisabled is reported disabled by the host.
	QuotaStatusDisabled QuotaStatus = "disabled"
	// QuotaStatusMissing means no snapshot exists for the host.
	QuotaStatusMissing QuotaStatus = "missing"
)

// String returns the status name.
func (s QuotaStatus) String() string { return string(s) }

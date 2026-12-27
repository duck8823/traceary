package application

import (
	"context"
	"time"

	"github.com/duck8823/traceary/domain/types"
)

// UsageSourceCursor is the resumable position inside one append-only host
// transcript. ParserState is owned by the source that produced it and never
// contains transcript bodies.
type UsageSourceCursor struct {
	Offset int64
	// Fingerprint identifies the bytes before Offset. A source restarts from the
	// beginning when it no longer matches.
	Fingerprint string
	ParserState string
}

// UsageSourceProgress reports how far a bounded read got.
type UsageSourceProgress struct {
	Cursor UsageSourceCursor
	// PendingBytes is what remains because one read reached its limit.
	PendingBytes int64
	// BlockedReason is a body-free description of the record that cannot be
	// read. The cursor stays in front of it; nothing after it is captured.
	BlockedReason string
}

// Unfinished reports whether usage in the source is known to be uncaptured.
func (p UsageSourceProgress) Unfinished() bool {
	return p.PendingBytes > 0 || p.BlockedReason != ""
}

// UnfinishedUsageSource is one session whose transcript was not read to its end.
type UnfinishedUsageSource struct {
	Client        types.Client
	SessionID     types.SessionID
	PendingBytes  int64
	BlockedReason string
	UpdatedAt     time.Time
}

// UsageSourceCursorRepository persists read positions per host session.
type UsageSourceCursorRepository interface {
	// FindProgress returns None when the session's source was never read.
	FindProgress(ctx context.Context, client types.Client, sessionID types.SessionID) (types.Optional[UsageSourceProgress], error)
	// SaveProgress stores reached for a read that started from previous. When
	// another read of the same session saved in the meantime, the position that
	// is further ahead is kept.
	SaveProgress(ctx context.Context, client types.Client, sessionID types.SessionID, previous UsageSourceCursor, reached UsageSourceProgress, updatedAt time.Time) error
}

// UnfinishedUsageSourceQuery is the bounded diagnostic read over cursors.
type UnfinishedUsageSourceQuery interface {
	// ListUnfinishedSince returns unfinished sources touched since the given
	// time, most recent first, at most limit rows.
	ListUnfinishedSince(ctx context.Context, since time.Time, limit int) ([]UnfinishedUsageSource, error)
}

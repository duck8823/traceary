package usecase

import (
	"context"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

// usageSourceReader resumes one host's transcripts from their saved position.
type usageSourceReader struct {
	client  types.Client
	cursors application.UsageSourceCursorRepository
}

func (r usageSourceReader) find(ctx context.Context, sessionID types.SessionID) (application.UsageSourceProgress, error) {
	if r.cursors == nil {
		return application.UsageSourceProgress{}, xerrors.Errorf("%s usage cursor repository must be configured", r.client)
	}
	saved, err := r.cursors.FindProgress(ctx, r.client, sessionID)
	if err != nil {
		return application.UsageSourceProgress{}, xerrors.Errorf("failed to find %s usage cursor: %w", r.client, err)
	}
	progress, _ := saved.Value()
	return progress, nil
}

// advance saves the position reached by a read. Call it only after every sample
// of that read was recorded: a failure in between is then repaired by reading
// the same records again, because recording them is idempotent.
func (r usageSourceReader) advance(
	ctx context.Context,
	sessionID types.SessionID,
	previous, reached application.UsageSourceProgress,
) error {
	if reached == previous {
		return nil
	}
	if err := r.cursors.SaveProgress(ctx, r.client, sessionID, previous.Cursor, reached, time.Now().UTC()); err != nil {
		return xerrors.Errorf("failed to save %s usage cursor: %w", r.client, err)
	}
	return nil
}

package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

//go:embed sql/upsert_usage_source_cursor.sql
var upsertUsageSourceCursorQuery string

//go:embed sql/find_usage_source_cursor.sql
var findUsageSourceCursorQuery string

//go:embed sql/list_unfinished_usage_sources.sql
var listUnfinishedUsageSourcesQuery string

// UsageSourceCursorDatasource persists how far host transcripts were read.
type UsageSourceCursorDatasource struct {
	db *Database
}

// NewUsageSourceCursorDatasource binds the cursor table to db.
func NewUsageSourceCursorDatasource(db *Database) *UsageSourceCursorDatasource {
	return &UsageSourceCursorDatasource{db: db}
}

var (
	_ application.UsageSourceCursorRepository = (*UsageSourceCursorDatasource)(nil)
	_ application.UnfinishedUsageSourceQuery  = (*UsageSourceCursorDatasource)(nil)
)

// FindProgress restores the last read position of one session's source.
func (d *UsageSourceCursorDatasource) FindProgress(
	ctx context.Context,
	client types.Client,
	sessionID types.SessionID,
) (types.Optional[application.UsageSourceProgress], error) {
	none := types.None[application.UsageSourceProgress]()
	db, err := d.db.open(ctx)
	if err != nil {
		return none, xerrors.Errorf("failed to open DB for usage cursor lookup: %w", err)
	}
	defer d.db.release(db)
	var progress application.UsageSourceProgress
	err = db.QueryRowContext(ctx, findUsageSourceCursorQuery, client.String(), sessionID.String()).Scan(
		&progress.Cursor.Offset, &progress.Cursor.Fingerprint, &progress.Cursor.ParserState,
		&progress.PendingBytes, &progress.BlockedReason,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return none, xerrors.Errorf("failed to find usage cursor: %w", err)
	}
	return types.Some(progress), nil
}

// SaveProgress moves the read position of one session's source.
func (d *UsageSourceCursorDatasource) SaveProgress(
	ctx context.Context,
	client types.Client,
	sessionID types.SessionID,
	previous application.UsageSourceCursor,
	reached application.UsageSourceProgress,
	updatedAt time.Time,
) error {
	db, err := d.db.open(ctx)
	if err != nil {
		return xerrors.Errorf("failed to open DB for usage cursor save: %w", err)
	}
	defer d.db.release(db)
	if _, err := db.ExecContext(ctx, upsertUsageSourceCursorQuery,
		client.String(), sessionID.String(),
		reached.Cursor.Offset, reached.Cursor.Fingerprint, reached.Cursor.ParserState,
		reached.PendingBytes, reached.BlockedReason, formatMemoryValidityTimestamp(updatedAt),
		previous.Offset, previous.Fingerprint,
	); err != nil {
		return xerrors.Errorf("failed to save usage cursor: %w", err)
	}
	return nil
}

// ListUnfinishedSince reads the partial index over unfinished sources.
func (d *UsageSourceCursorDatasource) ListUnfinishedSince(
	ctx context.Context,
	since time.Time,
	limit int,
) ([]application.UnfinishedUsageSource, error) {
	db, err := d.db.open(ctx)
	if err != nil {
		return nil, xerrors.Errorf("failed to open DB for unfinished usage sources: %w", err)
	}
	defer d.db.release(db)
	rows, err := db.QueryContext(ctx, listUnfinishedUsageSourcesQuery, formatMemoryValidityTimestamp(since), limit)
	if err != nil {
		return nil, xerrors.Errorf("failed to list unfinished usage sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	sources := []application.UnfinishedUsageSource{}
	for rows.Next() {
		var client, sessionID, updatedAt string
		var source application.UnfinishedUsageSource
		if err := rows.Scan(&client, &sessionID, &source.PendingBytes, &source.BlockedReason, &updatedAt); err != nil {
			return nil, xerrors.Errorf("failed to scan unfinished usage source: %w", err)
		}
		source.Client, source.SessionID = types.Client(client), types.SessionID(sessionID)
		source.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
		if err != nil {
			return nil, xerrors.Errorf("invalid usage cursor updated_at: %w", err)
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return nil, xerrors.Errorf("failed to iterate unfinished usage sources: %w", err)
	}
	return sources, nil
}

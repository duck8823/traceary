package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

//go:embed sql/upsert_quota_snapshot.sql
var upsertQuotaSnapshotQuery string

//go:embed sql/select_quota_snapshots.sql
var selectQuotaSnapshotsQuery string

// QuotaSnapshotDatasource persists the latest quota snapshot per host bucket.
type QuotaSnapshotDatasource struct {
	db *Database
}

// NewQuotaSnapshotDatasource binds the quota table to db.
func NewQuotaSnapshotDatasource(db *Database) *QuotaSnapshotDatasource {
	return &QuotaSnapshotDatasource{db: db}
}

var _ model.QuotaSnapshotRepository = (*QuotaSnapshotDatasource)(nil)

// SaveLatest upserts all snapshots in one transaction. An older capture never
// replaces a newer stored one.
func (d *QuotaSnapshotDatasource) SaveLatest(ctx context.Context, snapshots []model.QuotaSnapshot) error {
	if len(snapshots) == 0 {
		return nil
	}
	db, err := d.db.open(ctx)
	if err != nil {
		return xerrors.Errorf("failed to open DB for quota save: %w", err)
	}
	defer d.db.release(db)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return xerrors.Errorf("failed to begin quota save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, snapshot := range snapshots {
		var remaining any
		if value, ok := snapshot.RemainingPercent().Value(); ok {
			remaining = value
		}
		var resetsAt any
		if value, ok := snapshot.ResetsAt().Value(); ok {
			resetsAt = formatMemoryValidityTimestamp(value)
		}
		if _, err := tx.ExecContext(ctx, upsertQuotaSnapshotQuery,
			snapshot.Host().String(),
			snapshot.Bucket().String(),
			snapshot.Window().String(),
			remaining,
			resetsAt,
			boolToInt(snapshot.Disabled()),
			formatMemoryValidityTimestamp(snapshot.CapturedAt()),
			snapshot.Source().String(),
		); err != nil {
			return xerrors.Errorf("failed to upsert quota snapshot: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return xerrors.Errorf("failed to commit quota save: %w", err)
	}
	return nil
}

// ListLatest returns every stored snapshot ordered by host and bucket.
func (d *QuotaSnapshotDatasource) ListLatest(ctx context.Context) ([]model.QuotaSnapshot, error) {
	db, err := d.db.open(ctx)
	if err != nil {
		return nil, xerrors.Errorf("failed to open DB for quota list: %w", err)
	}
	defer d.db.release(db)
	rows, err := db.QueryContext(ctx, selectQuotaSnapshotsQuery)
	if err != nil {
		return nil, xerrors.Errorf("failed to list quota snapshots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	snapshots := []model.QuotaSnapshot{}
	for rows.Next() {
		snapshot, err := scanQuotaSnapshot(rows)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot)
	}
	if err := rows.Err(); err != nil {
		return nil, xerrors.Errorf("failed to iterate quota snapshots: %w", err)
	}
	return snapshots, nil
}

func scanQuotaSnapshot(rows *sql.Rows) (model.QuotaSnapshot, error) {
	var (
		host, bucket, window, capturedAt, source string
		remaining                                sql.NullFloat64
		resetsAt                                 sql.NullString
		disabled                                 int
	)
	if err := rows.Scan(&host, &bucket, &window, &remaining, &resetsAt, &disabled, &capturedAt, &source); err != nil {
		return model.QuotaSnapshot{}, xerrors.Errorf("failed to scan quota snapshot: %w", err)
	}
	captured, err := time.Parse(time.RFC3339Nano, capturedAt)
	if err != nil {
		return model.QuotaSnapshot{}, xerrors.Errorf("invalid quota captured_at: %w", err)
	}
	input := model.QuotaSnapshotInput{
		Host:             types.QuotaHost(host),
		Bucket:           types.QuotaBucket(bucket),
		Window:           types.QuotaWindow(window),
		RemainingPercent: types.None[float64](),
		ResetsAt:         types.None[time.Time](),
		Disabled:         disabled == 1,
		CapturedAt:       captured,
		Source:           types.QuotaSource(source),
	}
	if remaining.Valid {
		input.RemainingPercent = types.Some(remaining.Float64)
	}
	if resetsAt.Valid {
		parsed, err := time.Parse(time.RFC3339Nano, resetsAt.String)
		if err != nil {
			return model.QuotaSnapshot{}, xerrors.Errorf("invalid quota resets_at: %w", err)
		}
		input.ResetsAt = types.Some(parsed)
	}
	snapshot, err := model.QuotaSnapshotOf(input)
	if err != nil {
		return model.QuotaSnapshot{}, xerrors.Errorf("invalid stored quota snapshot: %w", err)
	}
	return snapshot, nil
}

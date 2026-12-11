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

// SaveLatest writes the snapshots that replace the stored ones (see
// model.QuotaSnapshot.SupersessionOf) and returns how many it wrote. A first
// read without a write lock lets an unchanged statusline redraw finish
// without writing. When something changes, the stored rows are read again
// and written inside one BEGIN IMMEDIATE transaction, so a concurrent capture
// cannot slip a stale value past the comparison.
func (d *QuotaSnapshotDatasource) SaveLatest(ctx context.Context, snapshots []model.QuotaSnapshot) (int, error) {
	if len(snapshots) == 0 {
		return 0, nil
	}
	db, err := d.db.open(ctx)
	if err != nil {
		return 0, xerrors.Errorf("failed to open DB for quota save: %w", err)
	}
	defer d.db.release(db)
	stored, err := listQuotaSnapshots(ctx, db)
	if err != nil {
		return 0, err
	}
	if len(replacingQuotaSnapshots(snapshots, stored)) == 0 {
		return 0, nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, xerrors.Errorf("failed to acquire quota save connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, xerrors.Errorf("failed to begin quota save: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()
	stored, err = listQuotaSnapshots(ctx, conn)
	if err != nil {
		return 0, err
	}
	replacing := replacingQuotaSnapshots(snapshots, stored)
	for _, snapshot := range replacing {
		if err := upsertQuotaSnapshot(ctx, conn, snapshot); err != nil {
			return 0, err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return 0, xerrors.Errorf("failed to commit quota save: %w", err)
	}
	committed = true
	return len(replacing), nil
}

type quotaQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type quotaExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type quotaSnapshotKey struct {
	host   types.QuotaHost
	bucket types.QuotaBucket
}

// replacingQuotaSnapshots keeps, per host bucket, the snapshots that replace
// the stored one. A later snapshot in the same batch is compared with an
// earlier accepted one.
func replacingQuotaSnapshots(snapshots, stored []model.QuotaSnapshot) []model.QuotaSnapshot {
	current := make(map[quotaSnapshotKey]model.QuotaSnapshot, len(stored))
	for _, snapshot := range stored {
		current[quotaSnapshotKey{host: snapshot.Host(), bucket: snapshot.Bucket()}] = snapshot
	}
	var replacing []model.QuotaSnapshot
	for _, snapshot := range snapshots {
		key := quotaSnapshotKey{host: snapshot.Host(), bucket: snapshot.Bucket()}
		if existing, ok := current[key]; ok && !snapshot.SupersessionOf(existing).Replaces() {
			continue
		}
		current[key] = snapshot
		replacing = append(replacing, snapshot)
	}
	return replacing
}

func upsertQuotaSnapshot(ctx context.Context, exec quotaExecer, snapshot model.QuotaSnapshot) error {
	var remaining any
	if value, ok := snapshot.RemainingPercent().Value(); ok {
		remaining = value
	}
	var resetsAt any
	if value, ok := snapshot.ResetsAt().Value(); ok {
		resetsAt = formatMemoryValidityTimestamp(value)
	}
	if _, err := exec.ExecContext(ctx, upsertQuotaSnapshotQuery,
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
	return nil
}

// ListLatest returns every stored snapshot ordered by host and bucket.
func (d *QuotaSnapshotDatasource) ListLatest(ctx context.Context) ([]model.QuotaSnapshot, error) {
	db, err := d.db.open(ctx)
	if err != nil {
		return nil, xerrors.Errorf("failed to open DB for quota list: %w", err)
	}
	defer d.db.release(db)
	return listQuotaSnapshots(ctx, db)
}

func listQuotaSnapshots(ctx context.Context, q quotaQueryer) ([]model.QuotaSnapshot, error) {
	rows, err := q.QueryContext(ctx, selectQuotaSnapshotsQuery)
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

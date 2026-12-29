package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

//go:embed sql/select_outstanding_consolidation_request.sql
var selectOutstandingConsolidationRequestQuery string

const (
	outstandingRequestReadAttempts = 5
	outstandingRequestReadBackoff  = 50 * time.Millisecond
)

// OutstandingRefinementRequestInspector reads one ledger row without the store
// lease and without writing to the store, so it also works where only reading
// the store directory is allowed. The one file SQLite may create is the
// shared-memory index, when a crash left a WAL file without it.
type OutstandingRefinementRequestInspector struct {
	// afterRead runs between the query and the WAL recheck. Tests only.
	afterRead func()
}

// NewOutstandingRefinementRequestInspector creates the path-based reader.
func NewOutstandingRefinementRequestInspector() *OutstandingRefinementRequestInspector {
	return &OutstandingRefinementRequestInspector{}
}

var _ application.OutstandingRefinementRequestInspector = (*OutstandingRefinementRequestInspector)(nil)

// FindOutstanding returns the session's newest request when it is still open.
func (i *OutstandingRefinementRequestInspector) FindOutstanding(ctx context.Context, dbPath string, sessionID types.SessionID) (types.Optional[*model.ConsolidationRequest], error) {
	none := types.None[*model.ConsolidationRequest]()
	var lastErr error
	for attempt := range outstandingRequestReadAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return none, xerrors.Errorf("outstanding refinement request lookup stopped: %w", ctx.Err())
			case <-time.After(outstandingRequestReadBackoff):
			}
		}
		found, settled, err := i.readOnce(ctx, dbPath, sessionID)
		if err == nil && settled {
			return found, nil
		}
		if err == nil {
			err = xerrors.New("the store was opened by a writer during the read")
		}
		lastErr = err
	}
	return none, xerrors.Errorf("failed to read the outstanding refinement request: %w", lastErr)
}

// readOnce reads the row once. A store nobody has open has no WAL file, and
// SQLite cannot open a WAL-mode store read-only without creating one. The main
// file is complete in that state, so it is read as immutable. An immutable read
// ignores writers, so settled is false when one touched the store meanwhile.
func (i *OutstandingRefinementRequestInspector) readOnce(ctx context.Context, dbPath string, sessionID types.SessionID) (_ types.Optional[*model.ConsolidationRequest], settled bool, err error) {
	none := types.None[*model.ConsolidationRequest]()
	// SQLite names the WAL after the real file, not after a symlink to it.
	dbPath, err = filepath.EvalSymlinks(dbPath)
	if err != nil {
		return none, false, xerrors.Errorf("failed to resolve the store path: %w", err)
	}
	before, err := os.Stat(dbPath)
	if err != nil {
		return none, false, xerrors.Errorf("failed to find the store: %w", err)
	}
	walOpen, err := walFileExists(dbPath)
	if err != nil {
		return none, false, err
	}
	dsn := sqliteO1ReadOnlyDSN(dbPath)
	if !walOpen {
		dsn = sqliteImmutableDSN(dbPath)
	}
	found, err := queryOutstandingRequest(ctx, dsn, sessionID)
	if err != nil {
		return none, false, err
	}
	if i.afterRead != nil {
		i.afterRead()
	}
	if walOpen {
		return found, true, nil
	}
	appeared, err := walFileExists(dbPath)
	if err != nil {
		return none, false, err
	}
	after, err := os.Stat(dbPath)
	if err != nil {
		return none, false, xerrors.Errorf("failed to recheck the store: %w", err)
	}
	unchanged := after.Size() == before.Size() && after.ModTime().Equal(before.ModTime())
	return found, !appeared && unchanged, nil
}

func walFileExists(dbPath string) (bool, error) {
	_, err := os.Stat(dbPath + "-wal")
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, xerrors.Errorf("failed to check the WAL file: %w", err)
	}
	return true, nil
}

func queryOutstandingRequest(ctx context.Context, dsn string, sessionID types.SessionID) (types.Optional[*model.ConsolidationRequest], error) {
	none := types.None[*model.ConsolidationRequest]()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return none, xerrors.Errorf("failed to open the store read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if err := db.Close(); err != nil {
			slog.Debug("failed to close resource", "error", err)
		}
	}()

	var (
		storedSessionID, client, requestedAt, atEventID, signal, delivery string
		pressure, threshold                                               int64
		reRequest                                                         int
	)
	err = db.QueryRowContext(ctx, selectOutstandingConsolidationRequestQuery, sessionID.String()).Scan(
		&storedSessionID, &client, &requestedAt, &atEventID, &signal, &pressure, &threshold, &reRequest, &delivery,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return none, xerrors.Errorf("failed to query the refinement request: %w", err)
	}
	request, err := consolidationRequestFromStored(storedSessionID, client, requestedAt, atEventID, signal, pressure, threshold, reRequest, delivery)
	if err != nil {
		return none, err
	}
	return types.Some(request), nil
}

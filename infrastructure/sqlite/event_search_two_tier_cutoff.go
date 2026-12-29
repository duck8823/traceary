package sqlite

import (
	"context"
	"math"
	"slices"
	"time"

	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
)

// twoTierPageCutoff keeps the result times of the newest hits, up to the last
// hit of the requested page.
type twoTierPageCutoff struct {
	size  int
	times []time.Time // newest first
}

func newTwoTierPageCutoff(offset, limit int) *twoTierPageCutoff {
	size := math.MaxInt
	if offset <= math.MaxInt-limit {
		size = offset + limit
	}
	return &twoTierPageCutoff{size: size}
}

func (c *twoTierPageCutoff) add(at time.Time) {
	index, _ := slices.BinarySearchFunc(c.times, at, func(kept, target time.Time) int {
		return target.Compare(kept)
	})
	if index >= c.size {
		return
	}
	c.times = slices.Insert(c.times, index, at)
	if len(c.times) > c.size {
		c.times = c.times[:c.size]
	}
}

// cutoff returns the time of the last hit on the page in the created_at_norm
// format, and false while the page is not full. Only a strictly older row is
// certain to stay off the page: rows with the same time are ordered by id.
func (c *twoTierPageCutoff) cutoff() (string, bool) {
	if c.size <= 0 || len(c.times) < c.size {
		return "", false
	}
	return normalizeRFC3339NanoForCompare(formatTimestamp(c.times[c.size-1])), true
}

// The second branch covers sessions whose started_at_norm is still empty: it is
// filled in batches when the store is opened for writing.
const twoTierLateSessionsQuery = `
SELECT s.session_id
  FROM sessions s
 WHERE s.started_at_norm >= ?1
   AND EXISTS (
       SELECT 1 FROM events e
        WHERE e.session_id = s.session_id AND e.created_at_norm < ?1
   )
UNION ALL
SELECT s.session_id
  FROM sessions s
 WHERE s.started_at_norm = '' AND ts_norm(s.started_at) >= ?1
   AND EXISTS (
       SELECT 1 FROM events e
        WHERE e.session_id = s.session_id AND e.created_at_norm < ?1
   )`

// scanTwoTierLateSessions finds the session rows that an early stop would miss.
// A session row is ordered by the session's start time, and some sessions have
// events older than their start time. Such a session can belong on the page
// although its only matching event was not read.
func scanTwoTierLateSessions(
	ctx context.Context,
	queryer eventSearchQueryer,
	criteria apptypes.EventSearchCriteria,
	phrase apptypes.SearchPhrase,
	stoppedAt string,
	reported map[string]struct{},
) ([]twoTierHit, error) {
	candidates, err := queryTwoTierLateSessionIDs(ctx, queryer, stoppedAt)
	if err != nil {
		return nil, err
	}
	hits := make([]twoTierHit, 0)
	for _, sessionID := range candidates {
		if _, done := reported[sessionID]; done {
			continue
		}
		sqlText, args := buildTwoTierLateSessionScanQuery(criteria, sessionID, stoppedAt)
		err := forEachTwoTierFallbackRow(ctx, queryer, sqlText, args, func(row twoTierFallbackRow) (bool, error) {
			matched, err := row.matches(phrase)
			if err != nil || !matched {
				return err == nil, err
			}
			hit, ok, err := row.sessionHit()
			if ok {
				hits = append(hits, hit)
			}
			return false, err
		})
		if err != nil {
			return nil, err
		}
	}
	return hits, nil
}

func queryTwoTierLateSessionIDs(ctx context.Context, queryer eventSearchQueryer, stoppedAt string) ([]string, error) {
	rows, err := queryer.QueryContext(ctx, twoTierLateSessionsQuery, stoppedAt)
	if err != nil {
		return nil, xerrors.Errorf("query two-tier late sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, xerrors.Errorf("scan two-tier late session: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, xerrors.Errorf("iterate two-tier late sessions: %w", err)
	}
	return ids, nil
}

func buildTwoTierLateSessionScanQuery(
	criteria apptypes.EventSearchCriteria,
	sessionID, stoppedAt string,
) (string, []any) {
	builder, args := buildTwoTierFallbackSelection(criteria)
	builder.WriteString(" AND e.session_id = ? AND e.created_at_norm < ?")
	return builder.String(), append(args, sessionID, stoppedAt)
}

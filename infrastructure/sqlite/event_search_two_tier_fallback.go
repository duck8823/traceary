package sqlite

import (
	"context"
	"database/sql"
	"strings"

	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

const twoTierFallbackScanSelect = `
SELECT e.id, e.kind, e.client, e.agent, e.session_id, e.workspace,
       e.source_hook, e.created_at, e.created_at_norm,
       CASE WHEN length(CAST(e.body AS BLOB)) <= ? THEN e.body END,
       a.event_id,
       CASE WHEN length(CAST(a.command_text AS BLOB)) <= ? THEN a.command_text END,
       CASE WHEN length(CAST(a.input_text AS BLOB)) <= ? THEN a.input_text END,
       CASE WHEN length(CAST(a.output_text AS BLOB)) <= ? THEN a.output_text END,
       s.started_at
  FROM events e
  LEFT JOIN command_audits a ON a.event_id = e.id
  LEFT JOIN sessions s ON s.session_id = e.session_id
 WHERE 1 = 1`

type scannedPayload struct {
	stored []byte
}

func (p *scannedPayload) destinations() []any {
	return []any{&p.stored}
}

func (p scannedPayload) decode(rowID, field string) ([]byte, error) {
	_ = rowID
	_ = field
	return p.stored, nil
}

func buildTwoTierFallbackScanQuery(criteria apptypes.EventSearchCriteria) (string, []any) {
	builder, args := buildTwoTierFallbackSelection(criteria)
	builder.WriteString(" ORDER BY e.created_at_norm DESC, e.id DESC")
	return builder.String(), args
}

func buildTwoTierFallbackSelection(criteria apptypes.EventSearchCriteria) (*strings.Builder, []any) {
	var builder strings.Builder
	builder.WriteString(twoTierFallbackScanSelect)
	args := []any{maxStoredPayloadBytes, maxStoredPayloadBytes, maxStoredPayloadBytes, maxStoredPayloadBytes}
	args = appendEventSearchFilters(&builder, args, twoTierFilterCriteria(criteria))
	return &builder, args
}

// scanTwoTierFallback reads events newest first and stops as soon as no unread
// event can change the requested page. refinementHits compete for the same page
// and suppress the session row of their own session.
func scanTwoTierFallback(
	ctx context.Context,
	queryer eventSearchQueryer,
	criteria apptypes.EventSearchCriteria,
	phrase apptypes.SearchPhrase,
	refinementHits []twoTierHit,
	includeSessionRows bool,
) ([]twoTierHit, []twoTierHit, error) {
	page := newTwoTierPageCutoff(criteria.Offset(), criteria.Limit())
	for _, hit := range refinementHits {
		page.add(hit.resultTime)
	}
	reported := twoTierSessionIDSet(refinementHits)

	events := make([]twoTierHit, 0)
	sessions := make([]twoTierHit, 0)
	stoppedAt := ""
	sqlText, args := buildTwoTierFallbackScanQuery(criteria)
	err := forEachTwoTierFallbackRow(ctx, queryer, sqlText, args, func(row twoTierFallbackRow) (bool, error) {
		if cutoff, full := page.cutoff(); full && row.createdAtNorm.String < cutoff {
			stoppedAt = cutoff
			return false, nil
		}
		matched, err := row.matches(phrase)
		if err != nil || !matched {
			return err == nil, err
		}
		eventHit, err := row.eventHit()
		if err != nil {
			return false, err
		}
		events = append(events, eventHit)
		page.add(eventHit.resultTime)
		if !includeSessionRows {
			return true, nil
		}
		if _, done := reported[row.sessionID]; done {
			return true, nil
		}
		sessionHit, ok, err := row.sessionHit()
		if err != nil {
			return false, err
		}
		if ok {
			reported[row.sessionID] = struct{}{}
			sessions = append(sessions, sessionHit)
			page.add(sessionHit.resultTime)
		}
		return true, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if includeSessionRows && stoppedAt != "" {
		late, err := scanTwoTierLateSessions(ctx, queryer, criteria, phrase, stoppedAt, reported)
		if err != nil {
			return nil, nil, err
		}
		sessions = append(sessions, late...)
	}
	return events, sessions, nil
}

// forEachTwoTierFallbackRow visits rows until visit returns false.
func forEachTwoTierFallbackRow(
	ctx context.Context,
	queryer eventSearchQueryer,
	sqlText string,
	args []any,
	visit func(twoTierFallbackRow) (bool, error),
) error {
	if err := ctx.Err(); err != nil {
		return xerrors.Errorf("two-tier fallback scan cancelled: %w", err)
	}
	rows, err := queryer.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return xerrors.Errorf("query two-tier fallback scan: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return xerrors.Errorf("two-tier fallback scan cancelled: %w", err)
		}
		row, err := scanTwoTierFallbackRow(rows)
		if err != nil {
			return err
		}
		more, err := visit(row)
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return xerrors.Errorf("iterate two-tier fallback scan: %w", err)
	}
	return nil
}

type twoTierFallbackRow struct {
	eventID, sessionID     string
	createdAtRaw           string
	createdAtNorm          sql.NullString
	startedAtRaw           sql.NullString
	hasAudit               bool
	body                   scannedPayload
	command, input, output scannedPayload
}

func scanTwoTierFallbackRow(rows *sql.Rows) (twoTierFallbackRow, error) {
	var (
		row                            twoTierFallbackRow
		kind, client, agent, workspace string
		sourceHook, auditEventID       sql.NullString
	)
	dest := []any{
		&row.eventID, &kind, &client, &agent, &row.sessionID, &workspace,
		&sourceHook, &row.createdAtRaw, &row.createdAtNorm,
	}
	dest = append(dest, row.body.destinations()...)
	dest = append(dest, &auditEventID)
	dest = append(dest, row.command.destinations()...)
	dest = append(dest, row.input.destinations()...)
	dest = append(dest, row.output.destinations()...)
	dest = append(dest, &row.startedAtRaw)
	if err := rows.Scan(dest...); err != nil {
		return twoTierFallbackRow{}, xerrors.Errorf("scan two-tier fallback row: %w", err)
	}
	row.hasAudit = auditEventID.Valid
	return row, nil
}

func (r twoTierFallbackRow) matches(phrase apptypes.SearchPhrase) (bool, error) {
	return twoTierFallbackRowMatches(r.eventID, r.body, r.hasAudit, r.command, r.input, r.output, phrase)
}

func (r twoTierFallbackRow) eventHit() (twoTierHit, error) {
	createdAt, err := parseTwoTierTime(r.createdAtRaw, "events.created_at")
	if err != nil {
		return twoTierHit{}, err
	}
	return twoTierHit{
		resultTime: createdAt,
		tier:       apptypes.SearchHitTierFallback,
		kind:       twoTierResultKindEvent,
		sessionID:  r.sessionID,
		eventID:    r.eventID,
	}, nil
}

// sessionHit reports false when the event has no session with a start time.
func (r twoTierFallbackRow) sessionHit() (twoTierHit, bool, error) {
	if r.sessionID == "" || !r.startedAtRaw.Valid || strings.TrimSpace(r.startedAtRaw.String) == "" {
		return twoTierHit{}, false, nil
	}
	startedAt, err := parseTwoTierTime(r.startedAtRaw.String, "sessions.started_at")
	if err != nil {
		return twoTierHit{}, false, err
	}
	return twoTierHit{
		resultTime: startedAt,
		tier:       apptypes.SearchHitTierFallback,
		kind:       twoTierResultKindSession,
		sessionID:  r.sessionID,
		session: apptypes.SearchSessionHitOf(
			types.SessionID(r.sessionID),
			"",
			0,
			startedAt,
		).WithTier(apptypes.SearchHitTierFallback),
	}, true, nil
}

func twoTierFallbackRowMatches(
	eventID string,
	body scannedPayload,
	hasAudit bool,
	command, input, output scannedPayload,
	phrase apptypes.SearchPhrase,
) (bool, error) {
	plain, err := body.decode(eventID, "body")
	if err != nil {
		return false, xerrors.Errorf("decode two-tier event %s body: %w", eventID, err)
	}
	visible, _ := visibleEventBody(string(plain))
	if phrase.Matches(visible) {
		return true, nil
	}
	if !hasAudit {
		return false, nil
	}
	for _, part := range []struct {
		payload scannedPayload
		field   string
	}{
		{command, "command"},
		{input, "input"},
		{output, "output"},
	} {
		plain, err := part.payload.decode(eventID, part.field)
		if err != nil {
			return false, xerrors.Errorf("decode two-tier audit %s %s: %w", eventID, part.field, err)
		}
		if phrase.Matches(string(plain)) {
			return true, nil
		}
	}
	return false, nil
}

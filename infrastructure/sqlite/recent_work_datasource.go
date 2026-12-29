package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/queryservice"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

//go:embed sql/list_recent_work_candidates.sql
var listRecentWorkCandidatesQuery string

//go:embed sql/select_recent_work_session.sql
var selectRecentWorkSessionQuery string

//go:embed sql/select_first_prompt_ids.sql
var selectFirstPromptIDsQuery string

// recentWorkPromptLimit is how many prompts are read to describe a session. The
// first ones can be host notices rather than something a person wrote.
const recentWorkPromptLimit = 5

var _ queryservice.RecentWorkQueryService = (*SessionDatasource)(nil)

type recentWorkRank struct {
	sessionID    string
	lastActivity string
}

// ListRecentWork returns top-level sessions with useful content, latest activity
// first. Content is checked one session at a time, so the search stops as soon
// as enough sessions are found.
func (d *SessionDatasource) ListRecentWork(ctx context.Context, criteria apptypes.RecentWorkCriteria) ([]apptypes.RecentWorkSession, error) {
	if criteria.Limit <= 0 {
		return nil, xerrors.Errorf("limit must be greater than or equal to 1")
	}
	db, err := d.db.open(ctx)
	if err != nil {
		return nil, xerrors.Errorf("failed to open DB for recent work: %w", err)
	}
	defer d.db.release(db)

	ranks, err := listRecentWorkRanks(ctx, db, criteria)
	if err != nil {
		return nil, err
	}
	works := make([]apptypes.RecentWorkSession, 0, criteria.Limit)
	for _, rank := range ranks {
		if slices.Contains(criteria.Exclude, types.SessionID(rank.sessionID)) {
			continue
		}
		work, found, err := loadRecentWork(ctx, db, rank)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		works = append(works, work)
		if len(works) == criteria.Limit {
			break
		}
	}
	return works, nil
}

func listRecentWorkRanks(ctx context.Context, db *sql.DB, criteria apptypes.RecentWorkCriteria) ([]recentWorkRank, error) {
	rows, err := db.QueryContext(ctx, listRecentWorkCandidatesQuery, criteria.Workspace.String(), criteria.EvidenceWorkspace.String())
	if err != nil {
		return nil, xerrors.Errorf("failed to query recent work: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			slog.Debug("failed to close recent work rows", "error", err)
		}
	}()
	var ranks []recentWorkRank
	for rows.Next() {
		var rank recentWorkRank
		if err := rows.Scan(&rank.sessionID, &rank.lastActivity); err != nil {
			return nil, xerrors.Errorf("failed to scan recent work row: %w", err)
		}
		ranks = append(ranks, rank)
	}
	if err := rows.Err(); err != nil {
		return nil, xerrors.Errorf("failed to iterate recent work rows: %w", err)
	}
	return ranks, nil
}

func loadRecentWork(ctx context.Context, db *sql.DB, rank recentWorkRank) (apptypes.RecentWorkSession, bool, error) {
	var workspace, agent, label, summary string
	err := db.QueryRowContext(ctx, selectRecentWorkSessionQuery, rank.sessionID).Scan(&workspace, &agent, &label, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return apptypes.RecentWorkSession{}, false, nil
	}
	if err != nil {
		return apptypes.RecentWorkSession{}, false, xerrors.Errorf("failed to read recent work session: %w", err)
	}
	lastActivity, err := time.Parse(time.RFC3339Nano, rank.lastActivity)
	if err != nil {
		return apptypes.RecentWorkSession{}, false, xerrors.Errorf("failed to parse recent work activity time: %w", err)
	}
	work := apptypes.RecentWorkSession{
		SessionID:      types.SessionID(rank.sessionID),
		Workspace:      types.Workspace(workspace),
		Agent:          types.Agent(agent),
		LastActivityAt: lastActivity,
		Label:          label,
		Summary:        summary,
	}
	if strings.TrimSpace(summary) == "" && strings.TrimSpace(label) == "" {
		if work.Prompts, err = loadFirstPrompts(ctx, db, rank.sessionID); err != nil {
			return apptypes.RecentWorkSession{}, false, err
		}
	}
	return work, true, nil
}

func loadFirstPrompts(ctx context.Context, db *sql.DB, sessionID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, selectFirstPromptIDsQuery, sessionID, recentWorkPromptLimit)
	if err != nil {
		return nil, xerrors.Errorf("failed to query first prompts: %w", err)
	}
	ids := make([]string, 0, recentWorkPromptLimit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, xerrors.Errorf("failed to scan first prompt: %w", err)
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, xerrors.Errorf("failed to iterate first prompts: %w", err)
	}
	prompts := make([]string, 0, len(ids))
	for _, id := range ids {
		body, err := loadEventPlaintext(ctx, db, id)
		if err != nil {
			return nil, err
		}
		prompts = append(prompts, apptypes.ExtractPlainBody(string(body)))
	}
	return prompts, nil
}

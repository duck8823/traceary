package usecase

import (
	"context"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/queryservice"
	apptypes "github.com/duck8823/traceary/application/types"
	domtypes "github.com/duck8823/traceary/domain/types"
)

// latestHandoffCandidateLimit is how many other recent sessions are offered.
const latestHandoffCandidateLimit = 3

// BuildLatest assembles the pack of the latest work session and lists the other
// recent ones.
func (b *contextPackBuilder) BuildLatest(ctx context.Context, criteria apptypes.ContextPackCriteria, calling []domtypes.SessionID) (apptypes.LatestHandoff, error) {
	works, err := b.findRecentWork(ctx, criteria.Workspace(), calling)
	if err != nil {
		return apptypes.LatestHandoff{}, err
	}
	if len(works) == 0 {
		return apptypes.LatestHandoff{}, nil
	}
	pack, err := b.Build(ctx, criteria.WithSessionID(works[0].SessionID))
	if err != nil {
		return apptypes.LatestHandoff{}, err
	}
	candidates := make([]apptypes.HandoffCandidate, 0, len(works)-1)
	for _, work := range works[1:] {
		candidates = append(candidates, apptypes.HandoffCandidate{
			SessionID:      work.SessionID,
			Agent:          work.Agent,
			LastActivityAt: work.LastActivityAt,
			Description:    application.WorkDescription(work.Summary, work.Label, work.Prompts),
		})
	}
	return apptypes.LatestHandoff{Pack: pack, Candidates: candidates}, nil
}

// findRecentWork looks in the requested workspace first. A local path without
// any falls back to the closest ancestor that has a session with events under
// the requested path, like ResolveSessionWorkspace.
func (b *contextPackBuilder) findRecentWork(ctx context.Context, requested domtypes.Workspace, calling []domtypes.SessionID) ([]apptypes.RecentWorkSession, error) {
	query, ok := b.sessionQuery.(queryservice.RecentWorkQueryService)
	if !ok {
		return nil, xerrors.Errorf("recent work query service is not configured")
	}
	criteria := apptypes.RecentWorkCriteria{
		Workspace: requested,
		Exclude:   calling,
		Limit:     1 + latestHandoffCandidateLimit,
	}
	works, err := query.ListRecentWork(ctx, criteria)
	if err != nil {
		return nil, xerrors.Errorf("failed to list recent work: %w", err)
	}
	if len(works) > 0 || !requested.IsLocalPath() {
		return works, nil
	}
	criteria.EvidenceWorkspace = requested
	for _, ancestor := range requested.AncestorWorkspaces() {
		criteria.Workspace = ancestor
		works, err := query.ListRecentWork(ctx, criteria)
		if err != nil {
			return nil, xerrors.Errorf("failed to list recent work in a parent workspace: %w", err)
		}
		if len(works) > 0 {
			return works, nil
		}
	}
	return nil, nil
}

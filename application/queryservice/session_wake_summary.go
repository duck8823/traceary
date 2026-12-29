package queryservice

import (
	"context"

	"github.com/duck8823/traceary/domain/types"
)

// SessionWakeSummary is one finished session summary eligible for wake injection.
// Order from ListEligible is latest activity first (then session_id DESC).
type SessionWakeSummary struct {
	SessionID types.SessionID
	Summary   string
}

// SessionWakeSummaryQueryService loads finished top-level session summaries
// that still carry agent reasoning, so the wake path can inject them.
// Budget arithmetic is not the query's job — callers trim in Go.
type SessionWakeSummaryQueryService interface {
	// ListEligible returns top-level refinements with has_agent_reasoning=1
	// for workspace, excluding excludeSessionID, latest activity first, up
	// to limit rows. A store without the session_refinements table returns empty.
	ListEligible(
		ctx context.Context,
		workspace types.Workspace,
		excludeSessionID types.SessionID,
		limit int,
	) ([]SessionWakeSummary, error)
}

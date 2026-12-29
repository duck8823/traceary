package application

import (
	"context"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// OutstandingRefinementRequestInspector answers which refinement request a hook
// left open for a session in the store at dbPath. An agent runs it inside a host
// sandbox that cannot write next to the store, so implementations must not take
// the store lease, migrate, or need write access next to a healthy store (#2616).
type OutstandingRefinementRequestInspector interface {
	// FindOutstanding returns the newest request of the session when it has no
	// outcome yet. A newer request that already has one hides older open rows.
	FindOutstanding(ctx context.Context, dbPath string, sessionID types.SessionID) (types.Optional[*model.ConsolidationRequest], error)
}

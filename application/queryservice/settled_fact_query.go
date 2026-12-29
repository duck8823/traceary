package queryservice

import (
	"context"

	"github.com/duck8823/traceary/domain/types"
)

// SettledFactQueryService lists the facts the user must not be asked about
// again: those already asked in the workspace, and those already accepted or
// rejected as a memory that applies there.
type SettledFactQueryService interface {
	ListSettledFacts(ctx context.Context, workspace types.Workspace) ([]string, error)
}

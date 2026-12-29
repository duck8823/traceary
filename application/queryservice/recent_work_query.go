package queryservice

import (
	"context"

	apptypes "github.com/duck8823/traceary/application/types"
)

// RecentWorkQueryService finds the sessions that hold recent work.
type RecentWorkQueryService interface {
	// ListRecentWork returns top-level sessions with useful content, latest
	// activity first.
	ListRecentWork(ctx context.Context, criteria apptypes.RecentWorkCriteria) ([]apptypes.RecentWorkSession, error)
}

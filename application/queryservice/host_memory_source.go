package queryservice

import (
	"context"

	apptypes "github.com/duck8823/traceary/application/types"
)

// HostMemorySource reads the memory files that hosts keep for themselves. It
// never writes to them and keeps nothing.
type HostMemorySource interface {
	// Load returns the entries that belong to the repository with these
	// worktree roots. An entry whose repository cannot be established is left
	// out. Entries of one file keep their order.
	Load(ctx context.Context, roots []string) (apptypes.HostMemoryLoad, error)
}

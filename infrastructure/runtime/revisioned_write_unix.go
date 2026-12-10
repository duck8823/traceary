//go:build unix

package runtime

import (
	"context"
	"encoding/json"
	"math"

	domain "github.com/duck8823/traceary/domain/runtime"
	"golang.org/x/sys/unix"
)

// marshalBounded encodes one metadata document and enforces its byte limit.
// A marshal failure is invalid; an oversized document is a limit failure.
func marshalBounded(doc any, limit int64) ([]byte, error) {
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	if int64(len(data)) > limit {
		return nil, domain.ErrLimit
	}
	return data, nil
}

// writeRevisioned bumps a document revision, encodes the document with that
// revision and atomically replaces target relative to the stamp the caller
// read under the same root lock. A saturated revision is refused before any
// encode or write.
func (s *RegistryStore) writeRevisioned(ctx context.Context, fd int, target string, stamp *unix.Stat_t, revision *uint64, encode func() ([]byte, error)) error {
	if *revision == math.MaxUint64 {
		return domain.ErrLimit
	}
	*revision++
	data, err := encode()
	if err != nil {
		return err
	}
	return s.writeMetadata(ctx, fd, target, data, stamp)
}

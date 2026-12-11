//go:build darwin || linux

package runtime

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

func TestOperationCodeForRecoveryJournalFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "a recovery record write timeout is rejected, not a context deadline",
			err:  xerrors.Errorf("resume: %w", app.ErrRecoveryJournalTimeout),
			want: "rejected",
		},
		{
			name: "a raw context deadline is also rejected",
			err:  xerrors.Errorf("resume: %w", context.DeadlineExceeded),
			want: "rejected",
		},
		{
			name: "a recovery journal limit keeps its own code",
			err:  xerrors.Errorf("resume: %w", domain.ErrLimit),
			want: "limit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, operationCode(tt.err)); diff != "" {
				t.Fatalf("operationCode() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

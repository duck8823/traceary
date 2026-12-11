package cli_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
	"github.com/duck8823/traceary/presentation/cli"
)

// eofTrackingReader records whether the statusline stdin was read to EOF.
type eofTrackingReader struct {
	reader io.Reader
	eof    bool
}

func (r *eofTrackingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if err == io.EOF {
		r.eof = true
	}
	return n, err //nolint:wrapcheck // io.Reader contract: io.EOF must be returned unwrapped
}

// stdinOrderStoreStub records whether stdin had been drained when the store
// was initialized.
type stdinOrderStoreStub struct {
	*storeManagementUsecaseStub
	stdin           *eofTrackingReader
	drainedAtInit   bool
	initializeCalls int
}

func (s *stdinOrderStoreStub) Initialize(ctx context.Context) error {
	s.initializeCalls++
	s.drainedAtInit = s.stdin.eof
	return s.storeManagementUsecaseStub.Initialize(ctx)
}

// The hook reads statusline stdin to EOF before it touches the store, so a
// slow store never stalls an upstream `tee`; a payload without quota (or an
// oversized one) never initializes the store.
func TestRootCLI_HookQuota_ReadsStdinBeforeStoreAndSkipsEmptyPayloads(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	quotaPayload := `{"rate_limits":{"seven_day":{"used_percentage":41.2,"resets_at":1797206400}}}`
	oversized := `{"rate_limits":{"seven_day":{"used_percentage":41.2,"resets_at":1797206400}},"pad":"` + strings.Repeat("x", 2<<20) + `"}`
	type outcome struct {
		InitializeCalls int
		DrainedAtInit   bool
		DrainedAtExit   bool
		SavedRows       int
	}
	tests := []struct {
		name    string
		payload string
		want    outcome
	}{
		{name: "quota payload is read fully before the store", payload: quotaPayload, want: outcome{InitializeCalls: 1, DrainedAtInit: true, DrainedAtExit: true, SavedRows: 1}},
		{name: "payload without quota never initializes the store", payload: `{"session_id":"s"}`, want: outcome{DrainedAtExit: true}},
		{name: "oversized payload is drained without initializing the store", payload: oversized, want: outcome{DrainedAtExit: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &quotaRepositoryStub{}
			stdin := &eofTrackingReader{reader: strings.NewReader(tt.payload)}
			store := &stdinOrderStoreStub{storeManagementUsecaseStub: &storeManagementUsecaseStub{}, stdin: stdin}
			uc := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{
				Statusline: map[types.QuotaHost]application.QuotaStatuslineSource{
					types.QuotaHostClaude: filesystem.NewClaudeQuotaSource(),
				},
				Repository: repo,
				Clock:      quotaFixedClock{now: now},
			})
			cmd := cli.NewRootCLI(
				cli.WithStoreManagement(store),
				cli.WithQuota(uc),
				cli.WithDatabasePathSetter(func(string) {}),
			).Command()
			stdout := &bytes.Buffer{}
			cmd.SetIn(stdin)
			cmd.SetOut(stdout)
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{"hook", "quota", "claude", "--db-path", t.TempDir() + "/traceary.db"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			got := outcome{
				InitializeCalls: store.initializeCalls,
				DrainedAtInit:   store.drainedAtInit,
				DrainedAtExit:   stdin.eof,
				SavedRows:       len(repo.rows),
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("hook quota outcome mismatch (-want +got):\n%s", diff)
			}
			if stdout.Len() != 0 {
				t.Fatalf("hook quota wrote stdout %q", stdout.String())
			}
		})
	}
}

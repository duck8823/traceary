package cli_test

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/presentation/cli"
)

type outstandingRequestInspectorStub struct {
	request types.Optional[*model.ConsolidationRequest]
	dbPath  string
	session types.SessionID
}

func (s *outstandingRequestInspectorStub) FindOutstanding(_ context.Context, dbPath string, sessionID types.SessionID) (types.Optional[*model.ConsolidationRequest], error) {
	s.dbPath, s.session = dbPath, sessionID
	return s.request, nil
}

func TestRootCLI_SessionRefineShowRequest(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")

	request, err := model.NewConsolidationRequest("sess-1", "codex", time.Date(2026, 12, 29, 1, 2, 3, 0, time.UTC),
		"evt-9", "work", 105, 100, false, types.ConsolidationDeliveryNone)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		request types.Optional[*model.ConsolidationRequest]
		args    []string
		want    string
		wantErr string
	}{
		{
			name:    "open request",
			request: types.Some(request),
			want: "The Traceary consolidation hook recorded this refinement request in the store. It is still open.\n" +
				"session: sess-1\n" +
				"covers-to: evt-9\n" +
				"requested at: 2026-12-29T01:02:03Z by the codex hook, after 105 audited commands\n" +
				"The summary covers the session up to the covers-to event. Later work belongs to the next refinement.\n" +
				"Run: traceary session refine sess-1 --covers-to evt-9 --summary \"<why + what changed>\" --produced-by agent --db-path '{db}'\n",
		},
		{
			name:    "open request as JSON",
			request: types.Some(request),
			args:    []string{"--json"},
			want:    `{"session_id":"sess-1","request":{"client":"codex","requested_at":"2026-12-29T01:02:03Z","covers_to_event_id":"evt-9","commands":105}}` + "\n",
		},
		{name: "no request names no event", want: "No outstanding refinement request for session sess-1.\n"},
		{name: "no request as JSON", args: []string{"--json"}, want: `{"session_id":"sess-1","request":null}` + "\n"},
		{name: "a flag that describes a refinement is rejected", args: []string{"--summary", "text"}, wantErr: "cannot be combined with --summary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "my store", "traceary.db")
			inspector := &outstandingRequestInspectorStub{request: tt.request}
			stdout := &bytes.Buffer{}
			// No store management is configured: showing a request must not need it.
			rootCmd := cli.NewRootCLI(cli.WithOutstandingRefinementRequestInspector(inspector)).Command()
			rootCmd.SetOut(stdout)
			rootCmd.SetErr(&bytes.Buffer{})
			rootCmd.SetArgs(append([]string{"session", "refine", "sess-1", "--show-request", "--db-path", dbPath}, tt.args...))

			err := rootCmd.Execute()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Execute() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if diff := cmp.Diff(strings.ReplaceAll(tt.want, "{db}", dbPath), stdout.String()); diff != "" {
				t.Errorf("output mismatch (-want +got):\n%s", diff)
			}
			if inspector.dbPath != dbPath || inspector.session != "sess-1" {
				t.Errorf("looked up %q in %q", inspector.session, inspector.dbPath)
			}
		})
	}
}

func TestRootCLI_SessionRefineShowRequestOmitsDefaultStorePath(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")
	t.Setenv("TRACEARY_DB_PATH", filepath.Join(t.TempDir(), "traceary.db"))
	request, err := model.NewConsolidationRequest("sess-1", "codex", time.Date(2026, 12, 29, 1, 2, 3, 0, time.UTC),
		"evt-9", "work", 105, 100, false, types.ConsolidationDeliveryNone)
	if err != nil {
		t.Fatal(err)
	}
	stdout := &bytes.Buffer{}
	rootCmd := cli.NewRootCLI(cli.WithOutstandingRefinementRequestInspector(&outstandingRequestInspectorStub{request: types.Some(request)})).Command()
	rootCmd.SetOut(stdout)
	rootCmd.SetArgs([]string{"session", "refine", "sess-1", "--show-request"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(stdout.String(), " --produced-by agent\n") {
		t.Errorf("command names a store path without --db-path: %q", stdout.String())
	}
}

func TestRootCLI_SessionRefineStillRequiresSummaryAndCoversTo(t *testing.T) {
	rootCmd := cli.NewRootCLI().Command()
	rootCmd.SetOut(&bytes.Buffer{})
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"session", "refine", "sess-1"})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "covers-to") || !strings.Contains(err.Error(), "summary") {
		t.Fatalf("Execute() error = %v, want both required flags", err)
	}
}

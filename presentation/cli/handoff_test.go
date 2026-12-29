package cli_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/presentation/cli"
)

func TestRootCLI_HandoffCommand(t *testing.T) {
	t.Parallel()

	t.Run("prints structured handoff output", func(t *testing.T) {
		t.Parallel()

		memorySummary, err := apptypes.MemorySummaryOf(
			types.MemoryID("memory-1"),
			types.MemoryTypeDecision,
			types.WorkspaceScopeOf(types.Workspace("duck8823/traceary")),
			"Keep context assembly centralized",
			types.MemoryStatusAccepted,
			types.ConfidenceVerified,
			types.MemorySourceManual,
			types.None[types.MemoryID](),
			types.None[time.Time](),
			time.Now(),
			types.None[time.Time](),
			time.Now(),
			time.Now(),
		)
		if err != nil {
			t.Fatalf("MemorySummaryOf() error = %v", err)
		}

		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithContext(&contextUsecaseStub{
				handoff: types.Some(apptypes.ContextPackOf(
					types.SessionID("session-1"),
					types.Workspace("duck8823/traceary"),
					"v0.5.0",
					20,
					4,
					[]string{"claude", "codex"},
					apptypes.WorkingStateOf("Finalize context semantics", "Wire CLI handoff to ContextUsecase"),
					[]string{"go test ./...", "go tool golangci-lint run"},
					[]apptypes.MemorySummary{memorySummary},
				)),
			}),
		).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}

		output := stdout.String()
		for _, needle := range []string{
			"TRACEARY HANDOFF",
			"SESSION_ID: session-1",
			"WORKSPACE: duck8823/traceary",
			"WORKING_STATE:",
			"Finalize context semantics",
			"Wire CLI handoff to ContextUsecase",
			"RECENT_COMMANDS:",
			"go test ./...",
			"MEMORIES:",
			"Keep context assembly centralized",
		} {
			if !strings.Contains(output, needle) {
				t.Fatalf("output missing %q:\n%s", needle, output)
			}
		}
	})

	t.Run("memory candidates surface in needs-review section when included", func(t *testing.T) {
		t.Parallel()

		acceptedSummary, err := apptypes.MemorySummaryOf(
			types.MemoryID("memory-accepted"),
			types.MemoryTypeDecision,
			types.WorkspaceScopeOf(types.Workspace("duck8823/traceary")),
			"Keep accepted entries unchanged",
			types.MemoryStatusAccepted,
			types.ConfidenceVerified,
			types.MemorySourceManual,
			types.None[types.MemoryID](),
			types.None[time.Time](),
			time.Now(),
			types.None[time.Time](),
			time.Now(),
			time.Now(),
		)
		if err != nil {
			t.Fatalf("MemorySummaryOf(accepted) error = %v", err)
		}
		candidateSummary, err := apptypes.MemorySummaryOf(
			types.MemoryID("memory-candidate"),
			types.MemoryTypeLesson,
			types.WorkspaceScopeOf(types.Workspace("duck8823/traceary")),
			"Pending review item from extraction",
			types.MemoryStatusCandidate,
			types.ConfidenceLow,
			types.MemorySourceExtracted,
			types.None[types.MemoryID](),
			types.None[time.Time](),
			time.Now(),
			types.None[time.Time](),
			time.Now(),
			time.Now(),
		)
		if err != nil {
			t.Fatalf("MemorySummaryOf(candidate) error = %v", err)
		}

		pack := apptypes.ContextPackOf(
			types.SessionID("session-marker"),
			types.Workspace("duck8823/traceary"),
			"",
			0,
			0,
			nil,
			apptypes.WorkingStateOf("", ""),
			nil,
			[]apptypes.MemorySummary{acceptedSummary},
		).
			WithMemoryNeedsReview([]apptypes.MemorySummary{candidateSummary}, 1).
			WithMemoryCounts(1, 1)

		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithContext(&contextUsecaseStub{
				handoff: types.Some(pack),
			}),
		).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		out := stdout.String()
		if !strings.Contains(out, "MEMORY_NEEDS_REVIEW:") {
			t.Fatalf("memory candidate should render in needs-review section:\n%s", out)
		}
		if !strings.Contains(out, "[lesson][workspace:duck8823/traceary] Pending review item from extraction") {
			t.Fatalf("memory candidate should render without being mixed into trusted memories:\n%s", out)
		}
		if strings.Contains(out, "[accepted][decision]") {
			t.Fatalf("accepted memory must not get a status prefix (existing layout); output:\n%s", out)
		}
	})

	t.Run("--include-candidates opts into review candidate section", func(t *testing.T) {
		t.Parallel()

		ctxStub := &contextUsecaseStub{
			handoff: types.Some(apptypes.ContextPackOf(
				types.SessionID("session-candidates-flag"),
				types.Workspace("duck8823/traceary"),
				"",
				1,
				0,
				nil,
				apptypes.WorkingStateOf("", ""),
				nil,
				nil,
			)),
		}

		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithContext(ctxStub),
		).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--include-candidates", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if len(ctxStub.handoffCalls) != 1 {
			t.Fatalf("handoff calls = %d, want 1", len(ctxStub.handoffCalls))
		}
		if !ctxStub.handoffCalls[0].IncludeMemoryCandidates() {
			t.Fatalf("IncludeMemoryCandidates() = false, want true")
		}
	})

	t.Run("empty lookup does not requery lifecycle eligibility", func(t *testing.T) {
		ctxStub := &contextUsecaseStub{}
		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(cli.WithStoreManagement(&storeManagementUsecaseStub{}), cli.WithContext(ctxStub)).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if len(ctxStub.handoffCalls) != 1 {
			t.Fatalf("calls = %d, want 1", len(ctxStub.handoffCalls))
		}
		if !strings.Contains(stdout.String(), "No matching session handoff.") {
			t.Fatal(stdout.String())
		}
	})

	t.Run("ended session passes through without rechecking", func(t *testing.T) {
		t.Parallel()

		ctxStub := &contextUsecaseStub{
			handoff: types.Some(apptypes.ContextPackOf(
				types.SessionID("session-ended"),
				types.Workspace("duck8823/traceary"),
				"",
				5,
				0,
				nil,
				apptypes.WorkingStateOf("done", ""),
				nil,
				nil,
			)),
		}
		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithContext(ctxStub),
		).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if len(ctxStub.handoffCalls) != 1 {
			t.Fatalf("expected 1 Handoff call when session is returned, got %d", len(ctxStub.handoffCalls))
		}
	})

	t.Run("workspace fallback note surfaces when matched through parent workspace", func(t *testing.T) {
		t.Parallel()

		parent := types.Workspace("/Users/duck/repos/project")
		child := types.Workspace("/Users/duck/repos/project/sub")

		stdout := &bytes.Buffer{}
		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithContext(&contextUsecaseStub{
				handoff: types.Some(apptypes.ContextPackOf(
					types.SessionID("session-parent"),
					parent,
					"",
					3,
					1,
					nil,
					apptypes.WorkingStateOf("", ""),
					nil,
					nil,
				).WithRequestedWorkspace(child)),
			}),
		).Command()
		rootCmd.SetOut(stdout)
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--handoff", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		out := stdout.String()
		wantNote := "NOTE: matched through parent workspace " + parent.String() + " (requested " + child.String() + ")"
		if !strings.Contains(out, wantNote) {
			t.Fatalf("output missing parent-workspace fallback note %q:\n%s", wantNote, out)
		}
	})

	t.Run("handoff-only flags require --handoff or --compact-only", func(t *testing.T) {
		t.Parallel()

		rootCmd := cli.NewRootCLI(
			cli.WithStoreManagement(&storeManagementUsecaseStub{}),
			cli.WithEvent(&eventUsecaseStub{}),
			cli.WithContext(&contextUsecaseStub{}),
		).Command()
		rootCmd.SetOut(&bytes.Buffer{})
		rootCmd.SetErr(&bytes.Buffer{})
		rootCmd.SetArgs([]string{"context", "--recent", "5", "--db-path", filepath.Join(t.TempDir(), "traceary.db")})

		err := rootCmd.Execute()
		if err == nil {
			t.Fatal("Execute() error = nil, want handoff-only flag error")
		}
		if !strings.Contains(err.Error(), "--handoff") || !strings.Contains(err.Error(), "--compact-only") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("raw-context filters cannot combine with --handoff", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			flag string
		}{
			{name: "limit", flag: "--limit"},
			{name: "client", flag: "--client"},
			{name: "agent", flag: "--agent"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				rootCmd := cli.NewRootCLI(
					cli.WithStoreManagement(&storeManagementUsecaseStub{}),
					cli.WithContext(&contextUsecaseStub{}),
				).Command()
				rootCmd.SetOut(&bytes.Buffer{})
				rootCmd.SetErr(&bytes.Buffer{})
				value := "3"
				if tt.flag != "--limit" {
					value = "codex"
				}
				rootCmd.SetArgs([]string{
					"context", "--handoff",
					tt.flag, value,
					"--db-path", filepath.Join(t.TempDir(), "traceary.db"),
				})

				err := rootCmd.Execute()
				if err == nil {
					t.Fatalf("Execute(%s) error = nil, want combination error", tt.flag)
				}
				if !strings.Contains(err.Error(), tt.flag) {
					t.Fatalf("error = %v, want %s mentioned", err, tt.flag)
				}
			})
		}
	})
}

func TestContextRemovedStaleFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--handoff", "--allow-stale"},
		{"--handoff", "--stale-after", "1h"},
		{"--compact-only", "--allow-stale=false"},
		{"--compact-only", "--stale-after=0s"},
		{"--allow-stale"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			ctxStub := &contextUsecaseStub{}
			cmd := cli.NewRootCLI(cli.WithStoreManagement(&storeManagementUsecaseStub{}), cli.WithContext(ctxStub)).Command()
			out, errs := &bytes.Buffer{}, &bytes.Buffer{}
			cmd.SetOut(out)
			cmd.SetErr(errs)
			cmd.SetArgs(append([]string{"context"}, args...))
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "unknown flag") {
				t.Fatalf("Execute() error = %v, want unknown flag", err)
			}
			if len(ctxStub.handoffCalls) != 0 {
				t.Fatal("removed flags reached handoff")
			}
			if strings.Contains(out.String()+errs.String(), "DEPRECATED:") {
				t.Fatalf("unexpected deprecation notice: %s", errs.String())
			}
		})
	}
}

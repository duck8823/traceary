package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
	"github.com/duck8823/traceary/presentation/cli"
)

type quotaRepositoryStub struct{ rows []model.QuotaSnapshot }

func (r *quotaRepositoryStub) SaveLatest(_ context.Context, snapshots []model.QuotaSnapshot) (int, error) {
	r.rows = append(r.rows, snapshots...)
	return len(snapshots), nil
}

func (r *quotaRepositoryStub) ListLatest(context.Context) ([]model.QuotaSnapshot, error) {
	return r.rows, nil
}

type quotaCodexReaderStub struct {
	err      error
	deadline bool
}

func (s *quotaCodexReaderStub) ReadWindows(ctx context.Context) ([]application.QuotaReading, error) {
	_, s.deadline = ctx.Deadline()
	return nil, s.err
}

type quotaFixedClock struct{ now time.Time }

func (c quotaFixedClock) Now() time.Time { return c.now }

func newQuotaTestCLI(repo *quotaRepositoryStub, codex *quotaCodexReaderStub, now time.Time) *cobraRoot {
	uc := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{
		Statusline: map[types.QuotaHost]application.QuotaStatuslineSource{
			types.QuotaHostClaude:      filesystem.NewClaudeQuotaSource(),
			types.QuotaHostAntigravity: filesystem.NewAntigravityQuotaSource(),
		},
		Codex:      codex,
		Repository: repo,
		Clock:      quotaFixedClock{now: now},
	})
	return &cobraRoot{root: cli.NewRootCLI(
		cli.WithStoreManagement(&storeManagementUsecaseStub{}),
		cli.WithQuota(uc),
		cli.WithDatabasePathSetter(func(string) {}),
	)}
}

type cobraRoot struct{ root *cli.RootCLI }

func (r *cobraRoot) run(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	cmd := r.root.Command()
	stdout := &bytes.Buffer{}
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(stdout)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(%v) error = %v", args, err)
	}
	return stdout.String()
}

func TestRootCLI_HookQuota_CapturesSilentlyAndReportShowsEachHost(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	repo := &quotaRepositoryStub{}
	codex := &quotaCodexReaderStub{err: &application.QuotaReadError{Code: application.QuotaReadErrorTimeout}}
	root := newQuotaTestCLI(repo, codex, now)
	dbPath := t.TempDir() + "/traceary.db"

	claudePayload := `{"session_id":"s","email":"PRIVATE","rate_limits":{"five_hour":{"used_percentage":90,"resets_at":1796954400},"seven_day":{"used_percentage":41.2,"resets_at":1797206400}}}`
	if out := root.run(t, claudePayload, "hook", "quota", "claude", "--db-path", dbPath); out != "" {
		t.Fatalf("hook quota wrote stdout %q; it must compose with the user's statusline", out)
	}
	agyPayload := `{"product":"antigravity","email":"PRIVATE","quota":{"gemini-weekly":{"remaining_fraction":0.5,"reset_time":"2026-12-17T00:00:00Z"},"model-pool-x":{"remaining_fraction":0.25}}}`
	if out := root.run(t, agyPayload, "hook", "quota", "antigravity", "--db-path", dbPath); out != "" {
		t.Fatalf("hook quota wrote stdout %q", out)
	}
	// Malformed input and an unsupported host are swallowed (best effort).
	root.run(t, `{"rate_limits":`, "hook", "quota", "claude", "--db-path", dbPath)
	root.run(t, `{}`, "hook", "quota", "codex", "--db-path", dbPath)

	out := root.run(t, "", "report", "quota", "--json", "--refresh-codex", "--codex-timeout", "2s", "--db-path", dbPath)
	if strings.Contains(out, "PRIVATE") {
		t.Fatalf("report leaked payload text: %s", out)
	}
	if !codex.deadline {
		t.Fatal("codex refresh ran without a deadline")
	}
	var got apptypes.QuotaReport
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, out)
	}
	type hostSummary struct {
		Host, Status, RefreshError, Binding string
		Windows                             []string
	}
	summaries := make([]hostSummary, 0, len(got.Hosts))
	for _, host := range got.Hosts {
		summary := hostSummary{Host: host.Host, Status: host.Status, RefreshError: host.RefreshError, Windows: []string{}}
		if host.Binding != nil {
			summary.Binding = host.Binding.Bucket
		}
		for _, window := range host.Windows {
			summary.Windows = append(summary.Windows, window.WindowKind+"/"+window.Bucket+":"+window.Status)
		}
		summaries = append(summaries, summary)
	}
	want := []hostSummary{
		{Host: "claude", Status: "current", Binding: "five_hour", Windows: []string{"five_hour/five_hour:current", "weekly/seven_day:current"}},
		{Host: "codex", Status: "missing", RefreshError: "timeout", Windows: []string{}},
		{Host: "antigravity", Status: "mixed", Binding: "gemini-weekly", Windows: []string{"unclassified/gemini-weekly:current", "unclassified/model-pool-x:partial"}},
	}
	if diff := cmp.Diff(want, summaries); diff != "" {
		t.Fatalf("hosts mismatch (-want +got):\n%s", diff)
	}
	if remaining := got.Hosts[0].Binding.RemainingPercent; remaining == nil || *remaining != 10 {
		t.Fatalf("claude binding remaining = %v", remaining)
	}
	if remaining := got.Hosts[0].Windows[1].RemainingPercent; remaining == nil || *remaining != 58.8 {
		t.Fatalf("claude weekly remaining = %v", remaining)
	}
	if strings.Contains(out, `"unclassified":`) || !strings.Contains(out, `"window_kind": "five_hour"`) {
		t.Fatalf("unexpected JSON shape:\n%s", out)
	}

	text := root.run(t, "", "report", "quota", "--db-path", dbPath)
	for _, wantText := range []string{"five_hour", "seven_day", "10.00%", "58.80%", "2h0m", "binding", "missing", "model-pool-x"} {
		if !strings.Contains(text, wantText) {
			t.Fatalf("text output missing %q:\n%s", wantText, text)
		}
	}
	lines := strings.Split(text, "\n")
	claudeLines := []string{}
	for _, line := range lines {
		if strings.HasPrefix(line, "claude") {
			claudeLines = append(claudeLines, line)
		}
	}
	if len(claudeLines) != 2 || !strings.Contains(claudeLines[0], "five_hour") || !strings.Contains(claudeLines[0], "binding") {
		t.Fatalf("binding window must be listed first:\n%s", text)
	}
	if strings.Contains(strings.ToLower(text), "weekly quota") {
		t.Fatalf("text output must not call the quota weekly:\n%s", text)
	}
}

func TestRootCLI_ReportQuota_TextListsBindingWindowFirst(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	snapshot := func(bucket types.QuotaBucket, kind types.QuotaWindow, remaining float64, reset time.Duration) model.QuotaSnapshot {
		t.Helper()
		value, err := model.QuotaSnapshotOf(model.QuotaSnapshotInput{
			Host: types.QuotaHostCodex, Bucket: bucket, Window: kind,
			RemainingPercent: types.Some(remaining), ResetsAt: types.Some(now.Add(reset)),
			CapturedAt: now.Add(-time.Minute), Source: types.QuotaSourceCodexAppServer,
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	repo := &quotaRepositoryStub{rows: []model.QuotaSnapshot{
		snapshot("codex:five_hour", types.QuotaWindowFiveHour, 80, 3*time.Hour),
		snapshot("codex:weekly", types.QuotaWindowWeekly, 5, 50*time.Hour),
	}}
	root := newQuotaTestCLI(repo, &quotaCodexReaderStub{}, now)
	text := root.run(t, "", "report", "quota", "--db-path", t.TempDir()+"/traceary.db")
	var codexLines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "codex") {
			codexLines = append(codexLines, strings.Join(strings.Fields(line), " "))
		}
	}
	want := []string{
		"codex weekly codex:weekly current 5.00% 2d2h 2026-12-13T02:00:00Z 2026-12-10T23:59:00Z binding",
		"codex five_hour codex:five_hour current 80.00% 3h0m 2026-12-11T03:00:00Z 2026-12-10T23:59:00Z",
	}
	if diff := cmp.Diff(want, codexLines); diff != "" {
		t.Fatalf("codex lines mismatch (-want +got):\n%s\n%s", diff, text)
	}
}

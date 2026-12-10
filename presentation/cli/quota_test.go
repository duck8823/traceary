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

func (r *quotaRepositoryStub) SaveLatest(_ context.Context, snapshots []model.QuotaSnapshot) error {
	r.rows = append(r.rows, snapshots...)
	return nil
}

func (r *quotaRepositoryStub) ListLatest(context.Context) ([]model.QuotaSnapshot, error) {
	return r.rows, nil
}

type quotaCodexReaderStub struct {
	err      error
	deadline bool
}

func (s *quotaCodexReaderStub) ReadWeekly(ctx context.Context) ([]application.QuotaReading, error) {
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

	claudePayload := `{"session_id":"s","email":"PRIVATE","rate_limits":{"five_hour":{"used_percentage":90,"resets_at":1765400000},"seven_day":{"used_percentage":41.2,"resets_at":1797206400}}}`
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
		Host, Status, RefreshError string
		Buckets                    []string
	}
	summaries := make([]hostSummary, 0, len(got.Hosts))
	for _, host := range got.Hosts {
		summary := hostSummary{Host: host.Host, Status: host.Status, RefreshError: host.RefreshError, Buckets: []string{}}
		for _, bucket := range host.Buckets {
			summary.Buckets = append(summary.Buckets, bucket.Bucket+":"+bucket.Status)
		}
		summaries = append(summaries, summary)
	}
	want := []hostSummary{
		{Host: "claude", Status: "current", Buckets: []string{"seven_day:current"}},
		{Host: "codex", Status: "missing", RefreshError: "timeout", Buckets: []string{}},
		{Host: "antigravity", Status: "current", Buckets: []string{"gemini-weekly:current"}},
	}
	if diff := cmp.Diff(want, summaries); diff != "" {
		t.Fatalf("hosts mismatch (-want +got):\n%s", diff)
	}
	if len(got.Unclassified) != 1 || got.Unclassified[0].Bucket != "model-pool-x" || got.Unclassified[0].Window != "unclassified" {
		t.Fatalf("unclassified = %+v", got.Unclassified)
	}
	if remaining := got.Hosts[0].Buckets[0].RemainingPercent; remaining == nil || *remaining != 58.8 {
		t.Fatalf("claude remaining = %v", remaining)
	}

	text := root.run(t, "", "report", "quota", "--db-path", dbPath)
	for _, wantText := range []string{"seven_day", "58.80%", "missing", "model-pool-x"} {
		if !strings.Contains(text, wantText) {
			t.Fatalf("text output missing %q:\n%s", wantText, text)
		}
	}
}

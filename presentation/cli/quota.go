package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

// quotaHookTimeout bounds one statusline capture so a slow store never
// delays the host's status line beyond its own refresh cadence.
const quotaHookTimeout = 5 * time.Second

// newHookQuotaCommand is the opt-in statusline capture entrypoint. It writes
// nothing to stdout, so it must be composed with the user's own statusline
// command (for example through tee) instead of replacing it.
func (c *RootCLI) newHookQuotaCommand() *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:    "quota <claude|antigravity>",
		Short:  "Record weekly quota from host statusline stdin",
		Hidden: true,
		Args:   exactArgsLocalized(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHookBestEffort("quota", func() error {
				return c.runHookQuota(cmd.Context(), cmd.InOrStdin(), args[0], dbPath)
			})
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	return cmd
}

func (c *RootCLI) runHookQuota(ctx context.Context, input io.Reader, hostName, dbPath string) error {
	host, err := types.QuotaHostOf(strings.TrimSpace(hostName))
	if err != nil || host == types.QuotaHostCodex {
		return xerrors.Errorf("statusline quota capture supports claude and antigravity only")
	}
	if c.storeManagement == nil || c.quota == nil {
		return xerrors.Errorf("quota capture dependencies are not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, quotaHookTimeout)
	defer cancel()
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}
	if _, err := c.quota.CaptureStatusline(ctx, host, input); err != nil {
		return xerrors.Errorf("failed to capture %s quota: %w", host, err)
	}
	return nil
}

// newReportQuotaCommand extends `traceary report` with the latest weekly
// quota snapshot instead of adding a top-level command.
func (c *RootCLI) newReportQuotaCommand() *cobra.Command {
	var (
		dbPath       string
		asJSON       bool
		refreshCodex bool
		codexTimeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "quota",
		Short: Localize("Latest weekly quota and reset time per host", "ホストごとの最新の週次クォータとリセット時刻"),
		Long: Localize(
			"Show the latest weekly quota (remaining %, next reset) captured from host-owned sources: "+
				"Claude Code and Antigravity statusline stdin (opt-in), and Codex app-server.\n\n"+
				"Values are never estimated. Each row reports current, stale, partial or disabled; a host without a weekly value is missing. "+
				"--refresh-codex runs the host's own `codex app-server` (Codex keeps its own login) with a timeout before reading.",
			"ホスト自身の情報源から取得した最新の週次クォータ（残量 %・次回リセット）を表示します。"+
				"Claude Code と Antigravity は statusline stdin（opt-in）、Codex は app-server から取得します。\n\n"+
				"値を推測しません。各行は current / stale / partial / disabled のいずれかで、週次の値が無いホストは missing です。"+
				"--refresh-codex はタイムアウト付きでホスト自身の `codex app-server` を起動してから読み取ります（ログインは Codex が管理します）。"),
		Args: noArgsLocalized(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runReportQuota(cmd.Context(), cmd.OutOrStdout(), dbPath, asJSON, refreshCodex, codexTimeout)
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	cmd.Flags().BoolVar(&asJSON, "json", false, Localize("emit JSON", "JSON で出力する"))
	cmd.Flags().BoolVar(&refreshCodex, "refresh-codex", false, Localize("query `codex app-server` for its weekly window before reading", "読み取り前に `codex app-server` へ週次ウィンドウを問い合わせる"))
	cmd.Flags().DurationVar(&codexTimeout, "codex-timeout", application.DefaultCodexRateLimitTimeout, Localize("timeout for --refresh-codex", "--refresh-codex のタイムアウト"))
	return cmd
}

func (c *RootCLI) runReportQuota(ctx context.Context, output io.Writer, dbPath string, asJSON, refreshCodex bool, codexTimeout time.Duration) error {
	if c.storeManagement == nil || c.quota == nil {
		return xerrors.New(Localize("quota usecase is not configured", "quota usecase が設定されていません"))
	}
	if codexTimeout <= 0 {
		return xerrors.New(Localize("--codex-timeout must be positive", "--codex-timeout は正の値で指定してください"))
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to resolve DB path", "DB パスの解決に失敗しました"), err)
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := initializeOperatorStore(ctx, c.storeManagement); err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to initialize store", "ストアの初期化に失敗しました"), err)
	}
	refreshErrors := map[types.QuotaHost]string{}
	if refreshCodex {
		refreshCtx, cancel := context.WithTimeout(ctx, codexTimeout)
		if _, err := c.quota.RefreshCodex(refreshCtx); err != nil {
			// A Codex failure is attached to its own host entry; the other
			// hosts are still reported.
			refreshErrors[types.QuotaHostCodex] = application.QuotaReadErrorCode(err)
		}
		cancel()
	}
	report, err := c.quota.Report(ctx, refreshErrors)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to read quota", "クォータの読み取りに失敗しました"), err)
	}
	if asJSON {
		enc := json.NewEncoder(output)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return xerrors.Errorf("%s: %w", Localize("failed to encode quota JSON", "quota JSON の encode に失敗しました"), err)
		}
		return nil
	}
	return writeQuotaText(output, report)
}

func writeQuotaText(output io.Writer, report apptypes.QuotaReport) error {
	w := tabwriter.NewWriter(output, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "HOST\tBUCKET\tSTATUS\tREMAINING\tRESETS_AT\tCAPTURED_AT\tNOTE")
	for _, host := range report.Hosts {
		note := ""
		if host.RefreshError != "" {
			note = "refresh: " + host.RefreshError
		}
		if len(host.Buckets) == 0 {
			_, _ = fmt.Fprintf(w, "%s\t-\t%s\t-\t-\t-\t%s\n", host.Host, host.Status, note)
			continue
		}
		for _, bucket := range host.Buckets {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", host.Host, bucket.Bucket, bucket.Status,
				quotaPercentText(bucket.RemainingPercent), quotaStringText(bucket.ResetsAt), bucket.CapturedAt, note)
		}
	}
	if err := w.Flush(); err != nil {
		return xerrors.Errorf("failed to write quota table: %w", err)
	}
	for _, row := range report.Unclassified {
		_, _ = fmt.Fprintf(output, "%s\n", Localizef(
			"unclassified: %s/%s %s remaining=%s (window not documented by the host; not shown as weekly)",
			"未分類: %s/%s %s 残量=%s（ホストが期間を文書化していないため週次としては表示しません）",
			row.Host, row.Bucket, row.Status, quotaPercentText(row.RemainingPercent)))
	}
	return nil
}

func quotaPercentText(value *float64) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f%%", *value)
}

func quotaStringText(value *string) string {
	if value == nil {
		return "-"
	}
	return *value
}

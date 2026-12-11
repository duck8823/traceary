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

// quotaStatuslineDrainLimit bounds how much of an oversized statusline
// payload the hook discards after decoding, so a writer that keeps writing
// cannot keep the hook running. A writer that stays open without writing
// still blocks the read, as it does for the decoder.
const quotaStatuslineDrainLimit = 16 << 20

// newHookQuotaCommand is the opt-in statusline capture entrypoint. It writes
// nothing to stdout, so it must be composed with the user's own statusline
// command (for example through tee) instead of replacing it.
func (c *RootCLI) newHookQuotaCommand() *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:    "quota <claude|antigravity>",
		Short:  "Record host quota windows from statusline stdin",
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
	// Read and decode stdin before touching the store, so a slow or failing
	// store never stalls the statusline command this hook is composed with
	// (for example through tee). The decoder keeps at most its payload
	// limit; whatever it leaves (an oversized payload) is discarded so the
	// writer never blocks on a full pipe.
	capture, decodeErr := c.quota.DecodeStatusline(ctx, host, input)
	_, _ = io.CopyN(io.Discard, input, quotaStatuslineDrainLimit)
	if decodeErr != nil {
		return xerrors.Errorf("failed to capture %s quota: %w", host, decodeErr)
	}
	if capture.Empty() {
		// Nothing to record (no rate limits yet): leave the store closed.
		return nil
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return err
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(ctx); err != nil {
		return xerrors.Errorf("failed to initialize store: %w", err)
	}
	if _, err := c.quota.SaveCapture(ctx, capture); err != nil {
		return xerrors.Errorf("failed to capture %s quota: %w", host, err)
	}
	return nil
}

// newReportQuotaCommand extends `traceary report` with the latest host quota
// windows instead of adding a top-level command.
func (c *RootCLI) newReportQuotaCommand() *cobra.Command {
	var (
		dbPath       string
		asJSON       bool
		refreshCodex bool
		codexTimeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "quota",
		Short: Localize("Latest quota windows and reset times per host", "ホストごとの最新の利用枠とリセット時刻"),
		Long: Localize(
			"Show the latest quota windows (remaining %, next reset) captured from host-owned sources: "+
				"Claude Code and Antigravity statusline stdin (opt-in), and Codex app-server. "+
				"Each host reports its own windows (for example five_hour and weekly); a window whose length the host does not document is unclassified.\n\n"+
				"Per host, the binding window is the current window with the lowest remaining percent; it is listed first. "+
				"Values are never estimated. Each window reports current, stale, partial or disabled; a host without any window is missing. "+
				"--refresh-codex runs the host's own `codex app-server` (Codex keeps its own login) with a timeout before reading.",
			"ホスト自身の情報源から取得した最新の利用枠（残量 %・次回リセット）を表示します。"+
				"Claude Code と Antigravity は statusline stdin（opt-in）、Codex は app-server から取得します。"+
				"利用枠の期間はホストごとに異なり（例: five_hour と weekly）、ホストが期間を文書化していない枠は unclassified です。\n\n"+
				"ホストごとに、current な枠のうち残量 % が最も少ない枠を binding として先頭に表示します。"+
				"値を推測しません。各枠は current / stale / partial / disabled のいずれかで、枠が 1 つも無いホストは missing です。"+
				"--refresh-codex はタイムアウト付きでホスト自身の `codex app-server` を起動してから読み取ります（ログインは Codex が管理します）。"),
		Args: noArgsLocalized(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runReportQuota(cmd.Context(), cmd.OutOrStdout(), dbPath, asJSON, refreshCodex, codexTimeout)
		},
	}
	cmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	cmd.Flags().BoolVar(&asJSON, "json", false, Localize("emit JSON", "JSON で出力する"))
	cmd.Flags().BoolVar(&refreshCodex, "refresh-codex", false, Localize("query `codex app-server` for its quota windows before reading", "読み取り前に `codex app-server` へ利用枠を問い合わせる"))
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
		return xerrors.Errorf("%s: %w", Localize("failed to read quota", "利用枠の読み取りに失敗しました"), err)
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

// writeQuotaText lists each host's binding window first, then its other
// windows. Unknown values print as "-", never as 0% or 100%.
func writeQuotaText(output io.Writer, report apptypes.QuotaReport) error {
	generatedAt, _ := time.Parse(time.RFC3339, report.GeneratedAt)
	w := tabwriter.NewWriter(output, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "HOST\tWINDOW\tBUCKET\tSTATUS\tREMAINING\tRESETS_IN\tRESETS_AT\tCAPTURED_AT\tNOTE")
	for _, host := range report.Hosts {
		refreshNote := ""
		if host.RefreshError != "" {
			refreshNote = "refresh: " + host.RefreshError
		}
		if len(host.Windows) == 0 {
			_, _ = fmt.Fprintf(w, "%s\t-\t-\t%s\t-\t-\t-\t-\t%s\n", host.Host, host.Status, refreshNote)
			continue
		}
		for _, window := range quotaTextOrder(host) {
			notes := []string{}
			if host.Binding != nil && window.Bucket == host.Binding.Bucket {
				notes = append(notes, "binding")
			}
			if refreshNote != "" {
				notes = append(notes, refreshNote)
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", host.Host, window.WindowKind, window.Bucket, window.Status,
				quotaPercentText(window.RemainingPercent), quotaResetsInText(window.ResetsAt, generatedAt),
				quotaStringText(window.ResetsAt), window.CapturedAt, strings.Join(notes, "; "))
		}
	}
	if err := w.Flush(); err != nil {
		return xerrors.Errorf("failed to write quota table: %w", err)
	}
	return nil
}

// quotaTextOrder puts the binding window first and keeps the rest in report
// order.
func quotaTextOrder(host apptypes.QuotaHostView) []apptypes.QuotaWindowRow {
	if host.Binding == nil {
		return host.Windows
	}
	ordered := make([]apptypes.QuotaWindowRow, 0, len(host.Windows))
	rest := make([]apptypes.QuotaWindowRow, 0, len(host.Windows))
	for _, window := range host.Windows {
		if window.Bucket == host.Binding.Bucket {
			ordered = append(ordered, window)
			continue
		}
		rest = append(rest, window)
	}
	return append(ordered, rest...)
}

// quotaResetsInText renders the time until reset, or "-" when the reset time
// is unknown or already passed.
func quotaResetsInText(resetsAt *string, now time.Time) string {
	if resetsAt == nil || now.IsZero() {
		return "-"
	}
	reset, err := time.Parse(time.RFC3339, *resetsAt)
	if err != nil || !reset.After(now) {
		return "-"
	}
	remaining := reset.Sub(now).Truncate(time.Minute)
	days := remaining / (24 * time.Hour)
	hours := (remaining % (24 * time.Hour)) / time.Hour
	minutes := (remaining % time.Hour) / time.Minute
	switch {
	case days > 0:
		return fmt.Sprintf("%dd%dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh%dm", hours, minutes)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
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

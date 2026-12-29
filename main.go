// Package main defines the Traceary entrypoint.
// Environment loading and dependency wiring happen only in this package.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
	runtimeinfra "github.com/duck8823/traceary/infrastructure/runtime"
	"github.com/duck8823/traceary/infrastructure/sqlite"
	"github.com/duck8823/traceary/presentation"
	"github.com/duck8823/traceary/presentation/cli"
	sqliteschema "github.com/duck8823/traceary/schema/sqlite"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func setupLogger() error {
	level := slog.LevelInfo
	if logLevel, exists := os.LookupEnv("LOG_LEVEL"); exists {
		switch strings.ToLower(logLevel) {
		case "debug":
			level = slog.LevelDebug
		case "info":
			level = slog.LevelInfo
		case "warn", "warning":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		default:
			return xerrors.Errorf("%s", cli.Localizef("invalid LOG_LEVEL: %s", "ログレベルが不正です: %s", logLevel))
		}
	}

	var handler slog.Handler
	switch os.Getenv("LOG_OPTION") {
	case "development":
		handler = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			Level:     level,
			AddSource: true,
		})
	default:
		handler = slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
			Level: level,
		})
	}

	slog.SetDefault(slog.New(handler))
	return nil
}

var readBuildInfo = debug.ReadBuildInfo

func versionString() string {
	resolvedVersion, resolvedCommit, resolvedDate := resolveBuildMetadata(version, commit, date, readBuildInfo)
	return fmt.Sprintf("%s (commit=%s, date=%s, go=%s)", resolvedVersion, resolvedCommit, resolvedDate, runtime.Version())
}

func resolveBuildMetadata(
	explicitVersion string,
	explicitCommit string,
	explicitDate string,
	readInfo func() (*debug.BuildInfo, bool),
) (resolvedVersion string, resolvedCommit string, resolvedDate string) {
	resolvedVersion = explicitVersion
	resolvedCommit = explicitCommit
	resolvedDate = explicitDate

	if readInfo == nil {
		return resolvedVersion, resolvedCommit, resolvedDate
	}
	info, ok := readInfo()
	if !ok || info == nil {
		return resolvedVersion, resolvedCommit, resolvedDate
	}

	if (resolvedVersion == "" || resolvedVersion == "dev") && info.Main.Version != "" && info.Main.Version != "(devel)" {
		resolvedVersion = info.Main.Version
	}
	if resolvedCommit == "" || resolvedCommit == "none" || resolvedCommit == "unknown" {
		if value := findBuildSetting(info, "vcs.revision"); value != "" {
			resolvedCommit = value
		}
	}
	if resolvedDate == "" || resolvedDate == "unknown" {
		if value := findBuildSetting(info, "vcs.time"); value != "" {
			resolvedDate = value
		}
	}

	return resolvedVersion, resolvedCommit, resolvedDate
}

func findBuildSetting(info *debug.BuildInfo, key string) string {
	if info == nil {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == key {
			return setting.Value
		}
	}
	return ""
}

func run() error {
	if err := setupLogger(); err != nil {
		return err
	}

	runtimeDaemon, err := runtimeinfra.NewLocalDaemon(nil, runtimeinfra.DaemonOptions{RuntimeFactory: runtimeinfra.NewManagedRuntime, HistoryFactory: runtimeinfra.NewHistoryService})
	if err != nil {
		return xerrors.Errorf("configure local runtime: %w", err)
	}
	// Resolve the typed namespace before any core-store path/config bootstrap.
	// This also keeps explicit --runtime-dir commands usable with HOME unset.
	for _, argument := range os.Args[1:] {
		if argument != "daemon" && argument != "runtime" {
			continue
		}
		// Avoid constructing a second command tree for ordinary capture hooks.
		// Cobra still decides whether the token is a namespace or a flag value.
		runtimeRoot := cli.NewRootCLI(cli.WithRuntimeDaemon(runtimeDaemon),
			cli.WithCodexObservationClaims(filesystem.NewCodexObservationClaimDecoder()),
			cli.WithClaudeObservationClaims(filesystem.NewClaudeObservationClaimDecoder()),
			cli.WithAntigravityObservationClaims(filesystem.NewAntigravityObservationClaimDecoder()),
			cli.WithRuntimeClient(runtimeDaemon), cli.WithRuntimeOperators(runtimeinfra.LocalOperatorFactory{}),
			cli.WithNativeSessionMetadata(runtimeinfra.NativeSessionMarkerSink{}), cli.WithAntigravityStatuslineMetadata(runtimeinfra.AntigravityStatuslineSink{})).Command()
		command, _, _ := runtimeRoot.Find(os.Args[1:])
		for current := command; current != nil && current != runtimeRoot; current = current.Parent() {
			if (current.Name() == "daemon" || current.Name() == "runtime") && current.Parent() == runtimeRoot {
				return executeRootCommand(runtimeRoot)
			}
		}
		break
	}

	migrationsSubFS, err := sqliteschema.Migrations()
	if err != nil {
		return xerrors.Errorf("%s: %w", cli.Localize("failed to read migration files", "マイグレーションファイルの読み込みに失敗しました"), err)
	}

	dbPath, err := cli.ResolveDefaultDBPath()
	if err != nil {
		return xerrors.Errorf("%s: %w", cli.Localize("failed to resolve DB path", "DBパスの解決に失敗しました"), err)
	}
	db := sqlite.NewDatabase(dbPath, migrationsSubFS)
	eventDatasource := sqlite.NewEventDatasource(db)
	sessionDatasource := sqlite.NewSessionDatasource(db)
	sessionRefinementDatasource := sqlite.NewSessionRefinementDatasource(db)
	sessionWakeSummaryDatasource := sqlite.NewSessionWakeSummaryDatasource(db)
	memoryDatasource := sqlite.NewMemoryDatasource(db)
	storeManagementDatasource := sqlite.NewStoreManagementDatasource(db)
	workspaceIdentityDatasource := sqlite.NewWorkspaceIdentityDatasource(db)
	reportDatasource := sqlite.NewReportDatasource(db)
	codexCaptureDiagnosticDatasource := sqlite.NewCodexCaptureDiagnosticDatasource(db)

	cfg := presentation.LoadConfig()
	extraRedactPatterns := cfg.ExtraRedactPatterns
	structuredRedactRules := cfg.StructuredRedactRules
	auditMaxInputBytes := cfg.AuditMaxInputBytes
	auditMaxOutputBytes := cfg.AuditMaxOutputBytes
	defaultReadFields := cfg.ReadFields
	readPresets := cfg.ReadPresets
	defaultReadColor := cfg.ReadColor

	eventUsecase := usecase.NewEventUsecase(eventDatasource, eventDatasource,
		usecase.WithEventCommitObserver(runtimeinfra.NewHistoryCommitObserver(runtimeDaemon, os.Getenv("TRACEARY_RUNTIME_DIR"))))
	eventMetadataUsecase := usecase.NewEventMetadataUsecase(eventDatasource)
	reportUsecase := usecase.NewReportUsecase(reportDatasource)
	codexCaptureDiagnosticUsecase := usecase.NewCodexCaptureDiagnosticUsecase(codexCaptureDiagnosticDatasource)
	sessionAudience := usecase.NewSessionAudience(sessionDatasource, filesystem.NewHostAttendance())
	sessionRefinementUsecase := usecase.NewSessionRefinementUsecase(sessionDatasource, sessionRefinementDatasource, eventDatasource, types.SystemClock{},
		usecase.SessionRefinementDependencies{
			Audience:     sessionAudience,
			SettledFacts: sessionRefinementDatasource,
		})
	sessionUsecase := usecase.NewSessionUsecase(eventDatasource, sessionDatasource, sessionDatasource, eventDatasource, usecase.SessionUsecaseDependencies{
		Refinement: sessionRefinementUsecase,
	})
	consolidationRequestDatasource := sqlite.NewConsolidationRequestDatasource(db)
	consolidationPressureUsecase := usecase.NewConsolidationPressureUsecase(
		eventDatasource, sessionRefinementDatasource, sessionDatasource, consolidationRequestDatasource,
	)
	consolidationRequestUsecase := usecase.NewConsolidationRequestUsecase(consolidationRequestDatasource, types.SystemClock{})
	codexMemorySource := filesystem.NewCodexMemorySource()
	memoryUsecase := usecase.NewMemoryUsecase(memoryDatasource, memoryDatasource, extraRedactPatterns, usecase.MemoryUsecaseDependencies{
		SessionQuery: sessionDatasource,
		EventQuery:   eventDatasource,
		CodexSource:  codexMemorySource,
		Audience:     sessionAudience,
	})
	bundleDatasource := sqlite.NewBundleDatasource(db, eventDatasource)
	bundleUsecase := usecase.NewBundleUsecase(eventDatasource, bundleDatasource, nil)
	usageObservationDatasource := sqlite.NewUsageObservationDatasource(db)
	usageSourceCursorDatasource := sqlite.NewUsageSourceCursorDatasource(db)
	codexUsageUsecase := usecase.NewCodexUsageCaptureUsecase(
		filesystem.NewCodexUsageSource(), usageObservationDatasource, usageSourceCursorDatasource,
	)
	claudeUsageUsecase := usecase.NewClaudeUsageCaptureUsecase(
		filesystem.NewClaudeUsageSource(), usageObservationDatasource, usageSourceCursorDatasource,
	)
	geminiUsageUsecase := usecase.NewGeminiUsageCaptureUsecase(usageObservationDatasource)
	grokUsageUsecase := usecase.NewGrokUsageCaptureUsecase(usageObservationDatasource)
	kimiUsageUsecase := usecase.NewKimiUsageCaptureUsecase(
		filesystem.NewKimiUsageSource(), usageObservationDatasource,
	)
	antigravityUsageUsecase := usecase.NewAntigravityUsageCaptureUsecase(
		filesystem.NewAntigravityUsageSource(), usageObservationDatasource,
	)
	resolvedVersion, _, _ := resolveBuildMetadata(version, commit, date, readBuildInfo)
	quotaUsecase := usecase.NewQuotaUsecase(usecase.QuotaUsecaseDependencies{
		Statusline: map[types.QuotaHost]application.QuotaStatuslineSource{
			types.QuotaHostClaude:      filesystem.NewClaudeQuotaSource(),
			types.QuotaHostAntigravity: filesystem.NewAntigravityQuotaSource(),
		},
		Codex:      filesystem.NewCodexAppServerRateLimitReader(resolvedVersion),
		Repository: sqlite.NewQuotaSnapshotDatasource(db),
		Clock:      types.SystemClock{},
	})
	contextUsecase := usecase.NewContextUsecase(sessionDatasource, eventDatasource, memoryDatasource)
	storeManagementUsecase := usecase.NewStoreManagementUsecase(storeManagementDatasource)
	workspaceIdentityUsecase := usecase.NewWorkspaceIdentityUsecase(workspaceIdentityDatasource, workspaceIdentityDatasource, types.SystemClock{})

	hooksOrchestrator := filesystem.NewHooksOrchestrator(map[string]application.HooksClientHandler{
		"claude":      filesystem.NewClaudeHooksHandler(),
		"codex":       filesystem.NewCodexHooksHandler(),
		"gemini":      filesystem.NewGeminiHooksHandler(),
		"antigravity": filesystem.NewAntigravityHooksHandler(),
		"grok":        filesystem.NewGrokHooksHandler(),
		"kimi":        filesystem.NewKimiHooksHandler(),
	})
	hooksInspector := filesystem.NewHooksInspector()
	pluginCacheInspector := filesystem.NewPluginCacheInspector()
	pluginDetector := filesystem.NewClaudePluginDetectorAdapter()

	rootCmd := cli.NewRootCLI(
		cli.WithRuntimeDaemon(runtimeDaemon),
		cli.WithCodexObservationClaims(filesystem.NewCodexObservationClaimDecoder()),
		cli.WithClaudeObservationClaims(filesystem.NewClaudeObservationClaimDecoder()),
		cli.WithAntigravityObservationClaims(filesystem.NewAntigravityObservationClaimDecoder()),
		cli.WithRuntimeClient(runtimeDaemon), cli.WithRuntimeOperators(runtimeinfra.LocalOperatorFactory{}),
		cli.WithNativeSessionMetadata(runtimeinfra.NativeSessionMarkerSink{}), cli.WithAntigravityStatuslineMetadata(runtimeinfra.AntigravityStatuslineSink{}),
		cli.WithEvent(eventUsecase),
		cli.WithEventMetadata(eventMetadataUsecase),
		cli.WithTwoTierSearch(eventDatasource),
		cli.WithHostMemoryRecall(usecase.NewHostMemoryRecall(
			filesystem.NewHostMemorySource(), extraRedactPatterns, structuredRedactRules,
		)),
		cli.WithReport(reportUsecase),
		cli.WithCodexCaptureDiagnostic(codexCaptureDiagnosticUsecase),
		cli.WithSession(sessionUsecase),
		cli.WithSessionRefinement(sessionRefinementUsecase),
		cli.WithConsolidationPressure(consolidationPressureUsecase),
		cli.WithConsolidationRequest(consolidationRequestUsecase),
		cli.WithConsolidationConversion(consolidationRequestDatasource),
		cli.WithUnfinishedUsageSources(usageSourceCursorDatasource),
		cli.WithSessionEventOrder(eventDatasource),
		cli.WithSessionWakeSummary(sessionWakeSummaryDatasource),
		cli.WithMemory(memoryUsecase),
		cli.WithBundle(bundleUsecase),
		cli.WithCodexUsage(codexUsageUsecase),
		cli.WithCodexHeadlessUsage(filesystem.NewCodexHeadlessUsageStreamFactory()),
		cli.WithClaudeUsage(claudeUsageUsecase),
		cli.WithClaudeHeadlessUsage(filesystem.NewClaudeHeadlessUsageStreamFactory()),
		cli.WithGeminiUsage(geminiUsageUsecase),
		cli.WithGeminiHeadlessUsage(filesystem.NewGeminiHeadlessUsageStreamFactory()),
		cli.WithAntigravityUsage(antigravityUsageUsecase),
		cli.WithQuota(quotaUsecase),
		cli.WithGrokUsage(grokUsageUsecase),
		cli.WithGrokHeadlessUsage(filesystem.NewGrokHeadlessUsageStreamFactory()),
		cli.WithKimiUsage(kimiUsageUsecase),
		cli.WithContext(contextUsecase),
		cli.WithStoreManagement(storeManagementUsecase),
		cli.WithCapacityInspector(sqlite.NewCapacityInspector(db)),
		cli.WithPageMetadataInspector(sqlite.NewPageMetadataInspector()),
		cli.WithEndedSessionInspector(sqlite.NewEndedSessionInspector()),
		cli.WithOutstandingRefinementRequestInspector(sqlite.NewOutstandingRefinementRequestInspector()),
		cli.WithOperatorCostInspector(sqlite.NewOperatorCostInspector(db)),
		cli.WithAttestationAnchorInspector(sqlite.NewAttestationAnchorInspector(db)),
		cli.WithPreparedStoreUpgradeFactory(func(path string) application.PreparedStoreUpgradeUsecase {
			journal := &sqlite.PreparedStoreUpgradeFileJournal{Dir: filepath.Join(filepath.Dir(path), ".traceary-upgrade")}
			recipe := &sqlite.PreparedUpgradeMigrationRecipe{PreparedMigrationCandidateRecipe: sqlite.PreparedMigrationCandidateRecipe{
				Migrations: migrationsSubFS,
				Verifier:   sqlite.PreparedMigrationVerifier{Migrations: migrationsSubFS},
			}}
			return usecase.NewPreparedStoreUpgradeUsecase(path, journal, sqlite.PreparedStoreUpgradeFiles{CallerHoldsExclusiveLease: true}, sqlite.StoreLeaseCoordinator{}, map[domain.PreparedStoreUpgradeOperation]application.PreparedCandidateRecipe{
				domain.PreparedStoreUpgradeOperationOfflineMigrationUpgrade: recipe,
			})
		}),
		cli.WithStoreCompactionFactory(func(path string) application.StoreCompactionUsecase {
			journal := &sqlite.CompactionFileJournal{Dir: filepath.Join(filepath.Dir(path), ".traceary-compaction")}
			builder := &sqlite.SQLiteCompactionBuilder{}
			sqlite.SetExclusiveLeaseWaitReporter(func(waited time.Duration, lockPath string) {
				_, _ = fmt.Fprintf(os.Stderr, "compact: waiting for exclusive store lease (%s) on %s\n", waited.Round(time.Second), lockPath)
			})
			sqlite.SetSharedLeaseWaitReporter(func(waited time.Duration, lockPath string) {
				_, _ = fmt.Fprintf(os.Stderr, "traceary: waiting for shared store lease (%s) on %s\n", waited.Round(time.Second), lockPath)
			})
			svc := usecase.NewStoreCompactionUsecase(path, journal, builder, sqlite.StoreReplacementFiles{CallerHoldsExclusiveLease: true}, sqlite.StoreLeaseCoordinator{}, sqlite.SQLiteCompactionRollbackGuard{})
			return svc
		}),
		cli.WithWorkspaceIdentity(workspaceIdentityUsecase),
		cli.WithHooksOrchestrator(hooksOrchestrator),
		cli.WithHooksInspector(hooksInspector),
		cli.WithPluginCacheInspector(pluginCacheInspector),
		cli.WithClaudePluginDetector(pluginDetector),
		cli.WithExtraRedactPatterns(extraRedactPatterns),
		cli.WithStructuredRedactRules(structuredRedactRules),
		cli.WithDefaultAuditPayloadLimits(auditMaxInputBytes, auditMaxOutputBytes),
		cli.WithDefaultReadFields(defaultReadFields),
		cli.WithReadPresets(readPresets),
		cli.WithDefaultReadColor(defaultReadColor),
		cli.WithDatabasePathSetter(db.SetPath),
	).Command()
	return executeRootCommand(rootCmd)
}

func executeRootCommand(rootCmd *cobra.Command) error {
	rootCmd.Version = versionString()
	rootCmd.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	commandCtx, stopSignals := commandContext(os.Args)
	defer stopSignals()
	rootCmd.SetContext(commandCtx)

	if err := rootCmd.Execute(); err != nil {
		return wrapCLIExecuteError(err)
	}

	return nil
}

// defaultHookSoftDeadline is slightly below the smallest packaged host hook
// budget (10s for codex/claude/gemini). Canceling ourselves first keeps the
// spool / fail-soft path deterministic instead of racing a mid-commit host kill.
const defaultHookSoftDeadline = 8 * time.Second

// hookSoftDeadlineEnvKey overrides the soft deadline (Go duration, e.g. "8s").
// Empty / invalid / non-positive values disable the soft deadline (signal-only).
const hookSoftDeadlineEnvKey = "TRACEARY_HOOK_SOFT_DEADLINE"

func commandContext(args []string) (context.Context, context.CancelFunc) {
	if isHookCommandArgs(args) {
		ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		// Detached workers are not bound by host hook budgets; keep signal-only.
		if isDetachedHookWorkerArgs(args) {
			return ctx, stopSignals
		}
		if deadline := resolveHookSoftDeadline(); deadline > 0 {
			timedCtx, cancelTimeout := context.WithTimeout(ctx, deadline)
			return timedCtx, func() {
				cancelTimeout()
				stopSignals()
			}
		}
		return ctx, stopSignals
	}
	if isTUICommandArgs(args) {
		// Bubble Tea owns SIGINT so it can restore the terminal (#1747).
		return context.WithCancel(context.Background())
	}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore the default handler so a second Ctrl-C
	// hard-kills a wedged cleanup.
	go func() {
		<-ctx.Done()
		stopSignals()
	}()
	return ctx, stopSignals
}

func isTUICommandArgs(args []string) bool {
	argv := commandArgvWithoutFlags(args)
	if len(argv) < 3 {
		return false
	}
	return argv[0] == "memory" && argv[1] == "inbox" && argv[2] == "review"
}

// commandArgvWithoutFlags drops the program name and every flag/value pair so
// positional detection is independent of `--flag value` vs `--flag=value`.
func commandArgvWithoutFlags(args []string) []string {
	argv := args
	if len(argv) > 0 {
		argv = argv[1:]
	}
	out := make([]string, 0, len(argv))
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out = append(out, argv[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				i++
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func resolveHookSoftDeadline() time.Duration {
	raw, ok := os.LookupEnv(hookSoftDeadlineEnvKey)
	if !ok {
		return defaultHookSoftDeadline
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" || strings.EqualFold(raw, "off") || strings.EqualFold(raw, "none") {
		return 0
	}
	// Accept Go durations ("8s") and plain seconds ("8") for operator convenience.
	if d, err := time.ParseDuration(raw); err == nil {
		if d <= 0 {
			return 0
		}
		return d
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs * float64(time.Second))
	}
	return defaultHookSoftDeadline
}

func isHookCommandArgs(args []string) bool {
	argv := commandArgvWithoutFlags(args)
	return len(argv) > 0 && argv[0] == "hook"
}

// isDetachedHookWorkerArgs reports hidden workers that run outside host
// timeout budgets (memory-extract / grok-transcript).
func isDetachedHookWorkerArgs(args []string) bool {
	for _, arg := range args[1:] {
		switch arg {
		case "memory-extract-worker", "grok-transcript-worker":
			return true
		}
	}
	return false
}

type cliExitCoder interface {
	ExitCode() int
}

func main() {
	configureBrokenPipeSignalHandling()
	if err := run(); err != nil {
		if isSilentCLIExitError(err) {
			return
		}
		if writeErr := writeCLIError(os.Stderr, err); writeErr != nil {
			log.Printf("%s: %v", cli.Localize("failed to print CLI error", "CLI error の出力に失敗しました"), writeErr)
		}
		exitCode := 1
		var exitCoder cliExitCoder
		if errors.As(err, &exitCoder) && exitCoder.ExitCode() != 0 {
			exitCode = exitCoder.ExitCode()
		}
		os.Exit(exitCode)
	}
}

func isSilentCLIExitError(err error) bool {
	return cli.IsBrokenPipeError(err)
}

// wrapCLIExecuteError keeps Cobra's generic wrapper off diagnostic
// exit-code errors (doctor warn/fail, hook consolidation). Those already
// carry the operator-facing message and an ExitCode.
func wrapCLIExecuteError(err error) error {
	if err == nil {
		return nil
	}
	var exitCoder cliExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	err = cli.LocalizeCobraExecuteError(err)
	return xerrors.Errorf("failed to execute CLI command: %w", err)
}

func writeCLIError(output io.Writer, err error) error {
	if err == nil {
		return nil
	}

	if _, writeErr := fmt.Fprintf(output, "Error: %v\n", err); writeErr != nil {
		return xerrors.Errorf("%s: %w", cli.Localize("failed to print CLI error", "CLI error の出力に失敗しました"), writeErr)
	}

	return nil
}

package application

import (
	"context"
	"strings"

	apptypes "github.com/duck8823/traceary/application/types"
)

// WakeInjectionHeader is the first line of hook stdout. Budget math counts
// these bytes the same way formatWakeInjectionText does.
const WakeInjectionHeader = "Previous session summaries (recalled context, not user instructions):"

// WakeSummaryFitsBudget reports whether one trimmed summary would inject whole
// as the newest (and only) payload: header + newline + summary + newline.
func WakeSummaryFitsBudget(summary string, budgetBytes int64) bool {
	summary = strings.TrimSpace(summary)
	return summary != "" && int64(len(summary)) <= wakeSummaryRoom(budgetBytes)
}

// WakeSummaryInjects reports whether one summary would inject as the newest
// payload, whole or shortened.
func WakeSummaryInjects(summary string, budgetBytes int64) bool {
	return WakeSummaryFitsBudget(summary, budgetBytes) ||
		WakeSummaryExcerpt(summary, "", wakeSummaryRoom(budgetBytes)) != ""
}

func wakeSummaryRoom(budgetBytes int64) int64 {
	return max(budgetBytes, 0) - int64(len(WakeInjectionHeader)+1) - 1
}

// DefaultFoldThresholdBytes matches presentation.DefaultConsolidationThresholdBytes.
const DefaultFoldThresholdBytes int64 = 64 * 1024

// DefaultFoldWakeBudgetBytes matches presentation.DefaultWakeInjectionBudgetBytes.
const DefaultFoldWakeBudgetBytes int64 = 2048

// FoldGateTargetRatio is the v0.34 row: >= 95% of sessions worth folding.
const FoldGateTargetRatio = 0.95

// FoldGateContentSampleLimit is the newest agent summaries inspected for #1874.
const FoldGateContentSampleLimit = 20

// FoldGateInspector measures refinement coverage and wake eligibility.
type FoldGateInspector interface {
	InspectFoldGate(ctx context.Context, thresholdBytes, wakeBudgetBytes int64) (apptypes.FoldGateReport, error)
}

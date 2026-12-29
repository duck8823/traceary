package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/duck8823/traceary/application/queryservice"
)

const (
	consolidationConversionWindow      = 7 * 24 * time.Hour
	consolidationConversionMinRequests = 5
	consolidationConversionWarnNumer   = 1
	consolidationConversionWarnDenom   = 4

	// A host that drops every request can stay under the 7-day minimum, so the
	// "delivered but never accepted" state is judged over a longer window.
	consolidationNeverAcceptedWindow       = 30 * 24 * time.Hour
	consolidationNeverAcceptedMinDelivered = 5
)

func (c *RootCLI) inspectConsolidationConversion(ctx context.Context) doctorCheck {
	const name = "consolidation-conversion"
	if c.consolidationConversion == nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusSkip,
			Message: Localize("consolidation conversion query service is not configured", "consolidation conversion query service が設定されていません"),
		}
	}

	now := time.Now().UTC()
	since := now.Add(-consolidationConversionWindow)
	rows, err := c.consolidationConversion.ConversionSince(ctx, since)
	if err != nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Message: localizef("failed to read consolidation conversion: %v", "consolidation conversion の読み取りに失敗しました: %v", err),
		}
	}
	authorship, err := c.consolidationConversion.RefinementAuthorshipSince(ctx, since)
	if err != nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Message: localizef("failed to read consolidation conversion: %v", "consolidation conversion の読み取りに失敗しました: %v", err),
		}
	}
	longRows, err := c.consolidationConversion.ConversionSince(ctx, now.Add(-consolidationNeverAcceptedWindow))
	if err != nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Message: localizef("failed to read consolidation conversion: %v", "consolidation conversion の読み取りに失敗しました: %v", err),
		}
	}
	if neverAccepted := formatConsolidationNeverAccepted(longRows); neverAccepted != "" {
		message := neverAccepted
		if len(rows) > 0 {
			message += "; " + formatConsolidationConversionMessage(rows, authorship)
		}
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Message: message,
			Hint: Localize(
				"The host may be dropping the request before the agent sees it, or declining the approval that storing the summary needs. Update the Traceary CLI and the host plugin; if it continues, check the host's hook errors and declined approvals (see #2578, #2616).",
				"依頼がエージェントに届く前にホスト側で捨てられているか、要約の保存に必要な承認が却下されている可能性があります。Traceary CLI とホストのプラグインを更新し、続く場合はホストの hook エラーと却下された承認を確認してください（#2578、#2616）。",
			),
		}
	}
	if len(rows) == 0 {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusPass,
			Message: Localize("no consolidation requests in the last 7 days", "過去 7 日の consolidation request はありません"),
		}
	}

	status := doctorStatusPass
	for _, row := range rows {
		if consolidationConversionWarns(row) {
			status = doctorStatusWarn
			break
		}
	}

	check := doctorCheck{
		Name:    name,
		Status:  status,
		Message: formatConsolidationConversionMessage(rows, authorship),
	}
	if status == doctorStatusWarn {
		check.Hint = Localize(
			"A low ratio means that agents do not follow the request or the refine skill, or that the host declines the approval that storing the summary needs (see #2275, #2616).",
			"比率が低い場合は、エージェントが依頼や refine skill に従っていないか、要約の保存に必要な承認をホストが却下しています（#2275、#2616）。",
		)
	}
	return check
}

func consolidationConversionWarns(row queryservice.ConsolidationConversionRow) bool {
	if row.Requests < consolidationConversionMinRequests {
		return false
	}
	return row.SessionsRefined*consolidationConversionWarnDenom < row.SessionsRequested*consolidationConversionWarnNumer
}

func formatConsolidationNeverAccepted(rows []queryservice.ConsolidationConversionRow) string {
	var clauses []string
	for _, row := range rows {
		if row.RequestsDelivered < consolidationNeverAcceptedMinDelivered || row.RequestsAccepted > 0 {
			continue
		}
		clauses = append(clauses, localizef(
			"%s: %d requests delivered in the last 30 days, none produced a refinement",
			"%s: 過去 30 日に届けた依頼 %d 件から refinement が 1 件も作られていません",
			row.Client, row.RequestsDelivered,
		))
	}
	return strings.Join(clauses, "; ")
}

func formatConsolidationConversionMessage(
	rows []queryservice.ConsolidationConversionRow,
	authorship []queryservice.RefinementAuthorshipRow,
) string {
	clauses := make([]string, 0, len(rows))
	for _, row := range rows {
		percent := 0
		if row.SessionsRequested > 0 {
			percent = row.SessionsRefined * 100 / row.SessionsRequested
		}
		clauses = append(clauses, localizef(
			"%s: %d requests / %d sessions asked / %d sessions refined (%d%%)",
			"%s: %d requests / %d sessions asked / %d sessions refined (%d%%)",
			row.Client, row.Requests, row.SessionsRequested, row.SessionsRefined, percent,
		))
	}
	authParts := make([]string, 0, len(authorship))
	for _, row := range authorship {
		producedBy := row.ProducedBy
		if producedBy == "" {
			producedBy = "none"
		}
		authParts = append(authParts, fmt.Sprintf("%s/%s=%d", row.Client, producedBy, row.Sessions))
	}
	authClause := localizef(
		"refinements by produced_by (7d, asked sessions): %s",
		"refinements by produced_by (7d, asked sessions): %s",
		strings.Join(authParts, ", "),
	)
	if len(authParts) == 0 {
		authClause = Localize(
			"refinements by produced_by (7d, asked sessions): none",
			"refinements by produced_by (7d, asked sessions): none",
		)
	}
	return strings.Join(append(clauses, authClause), "; ")
}

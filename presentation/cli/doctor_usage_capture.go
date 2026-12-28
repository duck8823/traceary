package cli

import (
	"context"
	"strings"
	"time"

	"github.com/duck8823/traceary/application"
)

const (
	usageCaptureDoctorWindow = 7 * 24 * time.Hour
	usageCaptureDoctorLimit  = 100
	usageCaptureDoctorShown  = 3
)

// inspectUsageCapture reports host transcripts whose usage was not read to the
// end. The hook succeeds in that case, so nothing else shows the gap.
func (c *RootCLI) inspectUsageCapture(ctx context.Context) doctorCheck {
	const name = "usage-capture"
	if c.unfinishedUsageSources == nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusSkip,
			Message: Localize("usage cursor query is not configured", "usage cursor query が設定されていません"),
		}
	}
	since := time.Now().UTC().Add(-usageCaptureDoctorWindow)
	sources, err := c.unfinishedUsageSources.ListUnfinishedSince(ctx, since, usageCaptureDoctorLimit+1)
	if err != nil {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Message: localizef("failed to read usage capture progress: %v", "usage の取得状況の読み取りに失敗しました: %v", err),
		}
	}
	if len(sources) == 0 {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusPass,
			Message: Localize("no partially read host transcripts in the last 7 days", "過去 7 日に途中までしか読めていないホスト transcript はありません"),
		}
	}
	return doctorCheck{
		Name:    name,
		Status:  doctorStatusWarn,
		Message: formatUnfinishedUsageSources(sources),
		Hint: Localize(
			"Pending bytes are read at the session's next Stop. A blocked transcript has a record this version cannot read; usage after it is not recorded.",
			"未読分はそのセッションの次の Stop で読みます。blocked の transcript にはこの版で読めない行があり、それ以降の usage は記録されません。",
		),
	}
}

func formatUnfinishedUsageSources(sources []application.UnfinishedUsageSource) string {
	count := localizef("%d session(s)", "%d セッション", len(sources))
	if len(sources) > usageCaptureDoctorLimit {
		count = localizef("more than %d sessions", "%d を超えるセッション", usageCaptureDoctorLimit)
	}
	clauses := make([]string, 0, usageCaptureDoctorShown+1)
	for _, source := range sources[:min(len(sources), usageCaptureDoctorShown)] {
		if source.BlockedReason != "" {
			clauses = append(clauses, localizef("%s %s blocked: %s", "%s %s blocked: %s", source.Client, source.SessionID, source.BlockedReason))
			continue
		}
		clauses = append(clauses, localizef("%s %s: %d bytes pending", "%s %s: 未読 %d bytes", source.Client, source.SessionID, source.PendingBytes))
	}
	if len(sources) > usageCaptureDoctorShown {
		clauses = append(clauses, "...")
	}
	return localizef(
		"usage is not fully captured for %s in the last 7 days: %s",
		"過去 7 日の %s で usage を最後まで取得できていません: %s",
		count, strings.Join(clauses, "; "),
	)
}

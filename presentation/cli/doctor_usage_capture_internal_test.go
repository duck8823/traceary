package cli

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duck8823/traceary/application"
)

type unfinishedUsageStub struct {
	sources []application.UnfinishedUsageSource
	err     error
}

func (s unfinishedUsageStub) ListUnfinishedSince(context.Context, time.Time, int) ([]application.UnfinishedUsageSource, error) {
	return s.sources, s.err
}

func TestInspectUsageCapture(t *testing.T) {
	t.Setenv("TRACEARY_LANG", "en")
	pending := application.UnfinishedUsageSource{Client: "claude", SessionID: "session-1", PendingBytes: 42}
	blocked := application.UnfinishedUsageSource{Client: "codex", SessionID: "session-2", PendingBytes: 7, BlockedReason: "line exceeds limit at byte 9"}
	tests := []struct {
		name       string
		query      application.UnfinishedUsageSourceQuery
		wantStatus string
		want       []string
	}{
		{name: "not configured", wantStatus: doctorStatusSkip, want: []string{"not configured"}},
		{name: "everything was read", query: unfinishedUsageStub{}, wantStatus: doctorStatusPass, want: []string{"no partially read"}},
		{name: "query failed", query: unfinishedUsageStub{err: errors.New("no such table")}, wantStatus: doctorStatusWarn, want: []string{"no such table"}},
		{name: "pending and blocked", query: unfinishedUsageStub{sources: []application.UnfinishedUsageSource{pending, blocked}}, wantStatus: doctorStatusWarn,
			want: []string{"2 session(s)", "claude session-1: 42 bytes pending", "codex session-2 blocked: line exceeds limit at byte 9"}},
		{name: "more than the listed limit", query: unfinishedUsageStub{sources: slices.Repeat([]application.UnfinishedUsageSource{pending}, usageCaptureDoctorLimit+1)}, wantStatus: doctorStatusWarn,
			want: []string{"more than 100 sessions", "..."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := NewRootCLI(WithUnfinishedUsageSources(tt.query)).inspectUsageCapture(context.Background())
			if check.Name != "usage-capture" || check.Status != tt.wantStatus {
				t.Fatalf("check = %+v, want status %q", check, tt.wantStatus)
			}
			for _, want := range tt.want {
				if !strings.Contains(check.Message, want) {
					t.Fatalf("message = %q, want %q", check.Message, want)
				}
			}
		})
	}
}

package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/xerrors"
)

func stubHostContractVersionProbe(t *testing.T, probe hostContractVersionProbeFn) {
	t.Helper()
	original := *hostContractVersionProbeSlot.Load()
	storeHostContractVersionProbeFunc(probe)
	t.Cleanup(func() { storeHostContractVersionProbeFunc(original) })
}

func TestInspectHostContractReportsContractAndObservedVersion(t *testing.T) {
	t.Setenv(cliLanguageEnvKey, "en")
	errProbe := errors.New("synthetic probe failure")
	tests := []struct {
		name        string
		client      string
		line        string
		found       bool
		err         error
		wantStatus  string
		wantMessage string
		wantDetails *doctorCheckDetails
	}{
		{
			name: "claude installed version matches contract", client: "claude", line: "2.1.341 (Claude Code)", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `claude host version "2.1.341 (Claude Code)" matches contract claude-code-hooks.v1 (verified evidence: 2.1.318 (Claude Code))`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "claude", ObservedVersion: "2.1.341 (Claude Code)", Contract: "claude-code-hooks.v1", VerifiedVersions: []string{"2.1.318 (Claude Code)"}, MinorsPastEvidence: 0}},
		},
		{
			name: "codex within advisory ceiling passes", client: "codex", line: "codex-cli 0.175.0", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `codex host version "codex-cli 0.175.0" matches contract codex-cli-hooks.v1 (verified evidence: codex-cli 0.166.0)`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "codex", ObservedVersion: "codex-cli 0.175.0", Contract: "codex-cli-hooks.v1", VerifiedVersions: []string{"codex-cli 0.166.0"}, MinorsPastEvidence: 9, MinorDriftCeiling: 10}},
		},
		{
			name: "codex past advisory ceiling warns but still matches", client: "codex", line: "codex-cli 0.176.0", found: true,
			wantStatus:  doctorStatusWarn,
			wantMessage: `codex host version "codex-cli 0.176.0" matches contract codex-cli-hooks.v1 but is 10 minor releases past the newest verified evidence (codex-cli 0.166.0; advisory ceiling 10 minors); binding is unchanged`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "codex", ObservedVersion: "codex-cli 0.176.0", Contract: "codex-cli-hooks.v1", VerifiedVersions: []string{"codex-cli 0.166.0"}, MinorsPastEvidence: 10, MinorDriftCeiling: 10}},
		},
		{
			name: "antigravity installed version matches contract", client: "antigravity", line: "1.5.28", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `antigravity host version "1.5.28" matches contract antigravity-hooks.v1 (verified evidence: 1.5.0)`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "antigravity", ObservedVersion: "1.5.28", Contract: "antigravity-hooks.v1", VerifiedVersions: []string{"1.5.0"}}},
		},
		{
			name: "unknown version warns as fail closed", client: "claude", line: "3.0.0 (Claude Code)", found: true,
			wantStatus:  doctorStatusWarn,
			wantMessage: `claude host version "3.0.0 (Claude Code)" matches no observed contract (contract=unknown); native hook claims and runtime capabilities for this host fail closed`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "claude", ObservedVersion: "3.0.0 (Claude Code)", Contract: "unknown", VerifiedVersions: []string{}}},
		},
		{
			name: "unprintable output is not echoed", client: "claude", line: "2.1.341\x1b[31m", found: true,
			wantStatus:  doctorStatusWarn,
			wantMessage: `claude host version (unprintable) matches no observed contract (contract=unknown); native hook claims and runtime capabilities for this host fail closed`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "claude", Contract: "unknown", VerifiedVersions: []string{}}},
		},
		{
			name: "missing host CLI is skipped", client: "codex",
			wantStatus:  doctorStatusSkip,
			wantMessage: "codex host CLI is not on PATH; contract not observed",
		},
		{
			name: "probe failure is skipped", client: "claude", found: true, err: xerrors.Errorf("run claude --version: %w", errProbe),
			wantStatus:  doctorStatusSkip,
			wantMessage: "claude host version could not be read: run claude --version: synthetic probe failure",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubHostContractVersionProbe(t, func(context.Context, []string) (string, bool, error) {
				return tt.line, tt.found, tt.err
			})
			check, handled := inspectHostContract(context.Background(), tt.client)
			if !handled {
				t.Fatal("contract client not handled")
			}
			if diff := cmp.Diff(tt.client+"-host-contract", check.Name); diff != "" {
				t.Fatalf("name (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantStatus, check.Status); diff != "" {
				t.Fatalf("status (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantMessage, check.Message); diff != "" {
				t.Fatalf("message (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantDetails, check.Details); diff != "" {
				t.Fatalf("details (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInspectHostContractIgnoresClientsWithoutContract(t *testing.T) {
	stubHostContractVersionProbe(t, func(context.Context, []string) (string, bool, error) {
		t.Fatal("host without contract was probed")
		return "", false, nil
	})
	for _, client := range []string{"gemini", "grok", "kimi", "muse"} {
		t.Run(client, func(t *testing.T) {
			if _, handled := inspectHostContract(context.Background(), client); handled {
				t.Fatalf("%s gained a host contract check", client)
			}
		})
	}
}

func TestInspectHostContractProbesHostBinariesInOrder(t *testing.T) {
	tests := []struct {
		client string
		want   []string
	}{
		{"claude", []string{"claude"}},
		{"codex", []string{"codex"}},
		{"antigravity", []string{"agy", "antigravity"}},
	}
	for _, tt := range tests {
		t.Run(tt.client, func(t *testing.T) {
			var got []string
			stubHostContractVersionProbe(t, func(_ context.Context, binaries []string) (string, bool, error) {
				got = append([]string{}, binaries...)
				return "", false, nil
			})
			inspectHostContract(context.Background(), tt.client)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("binaries (-want +got):\n%s", diff)
			}
		})
	}
}

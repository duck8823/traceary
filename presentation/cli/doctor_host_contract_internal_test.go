package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
			name: "claude installed version matches contract", client: "claude", line: "2.1.345 (Claude Code)", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `claude host version "2.1.345 (Claude Code)" matches contract claude-code-hooks.v1 (verified evidence: 2.1.318 (Claude Code), 2.1.345 (Claude Code))`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "claude", ObservedVersion: "2.1.345 (Claude Code)", Contract: "claude-code-hooks.v1", VerifiedVersions: []string{"2.1.318 (Claude Code)", "2.1.345 (Claude Code)"}, MinorsPastEvidence: 0}},
		},
		{
			name: "codex within advisory ceiling passes", client: "codex", line: "codex-cli 0.175.0", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `codex host version "codex-cli 0.175.0" matches contract codex-cli-hooks.v1 (verified evidence: codex-cli 0.166.0, codex-cli 0.175.0)`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "codex", ObservedVersion: "codex-cli 0.175.0", Contract: "codex-cli-hooks.v1", VerifiedVersions: []string{"codex-cli 0.166.0", "codex-cli 0.175.0"}, MinorsPastEvidence: 0, MinorDriftCeiling: 10}},
		},
		{
			name: "codex past advisory ceiling warns but still matches", client: "codex", line: "codex-cli 0.185.0", found: true,
			wantStatus:  doctorStatusWarn,
			wantMessage: `codex host version "codex-cli 0.185.0" matches contract codex-cli-hooks.v1 but is 10 minor releases past the newest verified evidence (codex-cli 0.166.0, codex-cli 0.175.0; advisory ceiling 10 minors); binding is unchanged`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "codex", ObservedVersion: "codex-cli 0.185.0", Contract: "codex-cli-hooks.v1", VerifiedVersions: []string{"codex-cli 0.166.0", "codex-cli 0.175.0"}, MinorsPastEvidence: 10, MinorDriftCeiling: 10}},
		},
		{
			name: "antigravity installed version matches contract", client: "antigravity", line: "1.5.28", found: true,
			wantStatus:  doctorStatusPass,
			wantMessage: `antigravity host version "1.5.28" matches contract antigravity-hooks.v1 (verified evidence: 1.5.0, 1.5.28)`,
			wantDetails: &doctorCheckDetails{HostContract: &doctorHostContractDetails{Host: "antigravity", ObservedVersion: "1.5.28", Contract: "antigravity-hooks.v1", VerifiedVersions: []string{"1.5.0", "1.5.28"}}},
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

// writeHostVersionScript writes an executable synthetic host CLI into dir.
func writeHostVersionScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestProbeHostVersionLineUsesSyntheticPathOnly(t *testing.T) {
	overLimit := strings.Repeat("x", hostContractVersionOutputLimit+1)
	tests := []struct {
		name      string
		scripts   map[string]string
		binaries  []string
		wantLine  string
		wantFound bool
		wantErr   string
	}{
		{
			name:     "first binary on path wins",
			scripts:  map[string]string{"agy": `printf '%s\n' "1.5.28"`, "antigravity": `printf '%s\n' "9.9.9"`},
			binaries: []string{"agy", "antigravity"}, wantLine: "1.5.28", wantFound: true,
		},
		{
			name:     "later binary is used when earlier is absent",
			scripts:  map[string]string{"antigravity": `printf '%s\n' "1.5.28"`},
			binaries: []string{"agy", "antigravity"}, wantLine: "1.5.28", wantFound: true,
		},
		{
			name:     "stderr is combined like profile registration",
			scripts:  map[string]string{"claude": `printf '%s\n' "2.1.341 (Claude Code)" >&2`},
			binaries: []string{"claude"}, wantLine: "2.1.341 (Claude Code)", wantFound: true,
		},
		{
			name:     "no binary on path is not found",
			binaries: []string{"agy", "antigravity"},
		},
		{
			name:     "non-zero exit is an error",
			scripts:  map[string]string{"codex": `printf '%s\n' "codex-cli 0.175.0"; exit 3`},
			binaries: []string{"codex"}, wantFound: true, wantErr: "run codex --version",
		},
		{
			name:     "output over the limit is an error",
			scripts:  map[string]string{"codex": `printf '%s' "` + overLimit + `"`},
			binaries: []string{"codex"}, wantFound: true, wantErr: "codex --version output exceeds 4096 bytes",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range tt.scripts {
				writeHostVersionScript(t, dir, name, body)
			}
			t.Setenv("PATH", dir)
			line, found, err := probeHostVersionLine(context.Background(), tt.binaries)
			if diff := cmp.Diff(tt.wantFound, found); diff != "" {
				t.Fatalf("found (-want +got):\n%s", diff)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
				}
				if line != "" {
					t.Fatalf("line returned with error: %q", line)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.wantLine, line); diff != "" {
				t.Fatalf("line (-want +got):\n%s", diff)
			}
		})
	}
}

func TestProbeHostVersionLineTimesOut(t *testing.T) {
	original := hostContractVersionProbeTimeout
	hostContractVersionProbeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { hostContractVersionProbeTimeout = original })
	dir := t.TempDir()
	writeHostVersionScript(t, dir, "claude", "exec sleep 5")
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	started := time.Now()
	_, found, err := probeHostVersionLine(context.Background(), []string{"claude"})
	if !found || err == nil {
		t.Fatalf("hung probe accepted: found=%v err=%v", found, err)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("timeout not enforced: %s", elapsed)
	}
}

func TestBoundedHostVersionOutputNeverRetainsBeyondLimit(t *testing.T) {
	var output boundedHostVersionOutput
	chunk := []byte(strings.Repeat("y", 3000))
	for range 3 {
		n, err := output.Write(chunk)
		if err != nil || n != len(chunk) {
			t.Fatalf("write = %d, %v", n, err)
		}
	}
	if diff := cmp.Diff(hostContractVersionOutputLimit, len(output.data)); diff != "" {
		t.Fatalf("retained bytes (-want +got):\n%s", diff)
	}
	if _, overflow := output.result(); !overflow {
		t.Fatal("overflow not recorded")
	}
}

func TestDisplayHostVersionLineRefusesUnsafeOutput(t *testing.T) {
	tests := []struct {
		name, line, want string
	}{
		{"printable line is quoted", "codex-cli 0.175.0", `"codex-cli 0.175.0"`},
		{"line at 256 bytes is shown", strings.Repeat("a", 256), `"` + strings.Repeat("a", 256) + `"`},
		{"line over 256 bytes is refused", strings.Repeat("a", 257), hostVersionUnprintable},
		{"empty line is refused", "", hostVersionUnprintable},
		{"control character is refused", "2.1.341\x1b[31m", hostVersionUnprintable},
		{"newline is refused", "2.1.341\nsecond", hostVersionUnprintable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, displayHostVersionLine(tt.line)); diff != "" {
				t.Fatalf("display (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInspectHostContractDriftHintIsActionableForUsers(t *testing.T) {
	t.Setenv(cliLanguageEnvKey, "en")
	stubHostContractVersionProbe(t, func(context.Context, []string) (string, bool, error) {
		return "codex-cli 0.185.0", true, nil
	})
	check, _ := inspectHostContract(context.Background(), "codex")
	want := "no action is required: Traceary still binds this release to the contract, and this warning clears when a Traceary release records newer evidence. Use `traceary doctor --warnings-ok` to keep automation green meanwhile. (For maintainers: capture redacted live evidence for this release under docs/runtime/evidence.)"
	if diff := cmp.Diff(want, check.Hint); diff != "" {
		t.Fatalf("hint (-want +got):\n%s", diff)
	}
}

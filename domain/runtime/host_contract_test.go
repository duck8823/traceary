package runtime_test

import (
	"strings"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
)

func TestHostContractForSelectsByVersionLineFamilyNotEquality(t *testing.T) {
	tests := []struct {
		name, host, version, want string
	}{
		{"claude evidenced version", "claude", "2.1.318 (Claude Code)", "claude-code-hooks.v1"},
		{"claude installed version", "claude", "2.1.345 (Claude Code)", "claude-code-hooks.v1"},
		{"claude next minor stays in family", "claude", "2.2.0 (Claude Code)", "claude-code-hooks.v1"},
		{"claude older than evidence is unknown", "claude", "2.1.317 (Claude Code)", domain.HostContractUnknown},
		{"claude next major is unknown", "claude", "3.0.0 (Claude Code)", domain.HostContractUnknown},
		{"claude missing product suffix is unknown", "claude", "2.1.341", domain.HostContractUnknown},
		{"claude same-length wrong suffix is unknown", "claude", "2.1.341 (Claude Xode)", domain.HostContractUnknown},
		{"claude suffix without separator is unknown", "claude", "2.1.341(Claude Code)", domain.HostContractUnknown},
		{"claude trailing text after suffix is unknown", "claude", "2.1.341 (Claude Code) ", domain.HostContractUnknown},
		{"codex same-length wrong prefix is unknown", "codex", "codex-cla 0.175.0", domain.HostContractUnknown},
		{"claude prerelease is unknown", "claude", "2.1.341-beta (Claude Code)", domain.HostContractUnknown},
		{"claude leading zero is unknown", "claude", "2.01.341 (Claude Code)", domain.HostContractUnknown},
		{"codex evidenced version", "codex", "codex-cli 0.166.0", "codex-cli-hooks.v1"},
		{"codex installed version", "codex", "codex-cli 0.175.0", "codex-cli-hooks.v1"},
		{"codex older than evidence is unknown", "codex", "codex-cli 0.165.9", domain.HostContractUnknown},
		{"codex major change is unknown", "codex", "codex-cli 1.0.0", domain.HostContractUnknown},
		{"codex renamed product prefix is unknown", "codex", "codex 0.175.0", domain.HostContractUnknown},
		{"antigravity evidenced version", "antigravity", "1.5.0", "antigravity-hooks.v1"},
		{"antigravity installed version", "antigravity", "1.5.28", "antigravity-hooks.v1"},
		{"antigravity older than evidence is unknown", "antigravity", "1.4.9", domain.HostContractUnknown},
		{"antigravity next major is unknown", "antigravity", "2.0.0", domain.HostContractUnknown},
		{"antigravity decorated line is unknown", "antigravity", "agy 1.5.28", domain.HostContractUnknown},
		{"cross host version line is unknown", "claude", "codex-cli 0.175.0", domain.HostContractUnknown},
		{"grok stays unknown", "grok", "1.0.62", domain.HostContractUnknown},
		{"muse stays unknown", "muse", "1.0.0", domain.HostContractUnknown},
		{"unknown host is unknown", "other", "2.1.341 (Claude Code)", domain.HostContractUnknown},
		{"empty version is unknown", "claude", "", domain.HostContractUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := domain.HostContractStatus(tt.host, tt.version)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("contract mismatch (-want +got):\n%s", diff)
			}
			_, ok := domain.HostContractFor(tt.host, tt.version)
			if ok != (tt.want != domain.HostContractUnknown) {
				t.Fatalf("HostContractFor ok=%v for %q", ok, tt.want)
			}
		})
	}
}

func TestHostContractBoundarySemantics(t *testing.T) {
	claude, ok := domain.HostContractFor("claude", "2.1.341 (Claude Code)")
	if !ok {
		t.Fatal("claude contract missing")
	}
	codex, ok := domain.HostContractFor("codex", "codex-cli 0.175.0")
	if !ok {
		t.Fatal("codex contract missing")
	}
	agy, ok := domain.HostContractFor("antigravity", "1.5.28")
	if !ok {
		t.Fatal("antigravity contract missing")
	}
	tests := []struct {
		name     string
		contract domain.HostContract
		kind     domain.ObservationKind
		event    string
		want     bool
	}{
		{"claude stop is a turn boundary", claude, domain.ObservationTurnBoundary, "Stop", true},
		{"claude interrupt is not a turn boundary", claude, domain.ObservationTurnBoundary, "Interrupt", false},
		{"claude prompt boundary", claude, domain.ObservationPromptBoundary, "UserPromptSubmit", true},
		{"claude renamed event is rejected", claude, domain.ObservationPromptBoundary, "userPromptSubmit", false},
		{"claude session boundary", claude, domain.ObservationSessionBoundary, "SessionEnd", true},
		{"codex interrupt is a turn boundary", codex, domain.ObservationTurnBoundary, "Interrupt", true},
		{"codex tool boundary", codex, domain.ObservationToolBoundary, "PostToolUse", true},
		{"codex tool event under prompt kind rejected", codex, domain.ObservationPromptBoundary, "PreToolUse", false},
		{"unknown kind rejected", codex, domain.ObservationKind("other"), "Stop", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.contract.BoundaryEvent(tt.kind, tt.event); got != tt.want {
				t.Fatalf("BoundaryEvent=%v want %v", got, tt.want)
			}
		})
	}
	if !agy.ClaimBoundary(domain.ObservationPromptBoundary) || !agy.ClaimBoundary(domain.ObservationTurnBoundary) || agy.ClaimBoundary(domain.ObservationToolBoundary) || agy.ClaimBoundary(domain.ObservationSessionBoundary) {
		t.Fatal("antigravity claim boundaries changed")
	}
	if diff := cmp.Diff([]string{"session_id", "hook_event_name"}, claude.ClaimFields()); diff != "" {
		t.Fatalf("claude claim fields (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"session_id", "thread_id", "turn_id", "hook_event_name"}, codex.ClaimFields()); diff != "" {
		t.Fatalf("codex claim fields (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"conversationId"}, agy.ClaimFields()); diff != "" {
		t.Fatalf("antigravity claim fields (-want +got):\n%s", diff)
	}
}

func TestHostContractCapabilitiesAndProvenance(t *testing.T) {
	claude, _ := domain.HostContractFor("claude", "2.1.341 (Claude Code)")
	codex, _ := domain.HostContractFor("codex", "codex-cli 0.175.0")
	agy, _ := domain.HostContractFor("antigravity", "1.5.28")
	tests := []struct {
		name     string
		contract domain.HostContract
		cap      domain.HostCapability
		want     bool
	}{
		{"claude managed recovery", claude, domain.HostCapabilityManagedRecovery, true},
		{"claude statusline metadata absent", claude, domain.HostCapabilityStatuslineMetadata, false},
		{"codex hook claims", codex, domain.HostCapabilityHookClaims, true},
		{"codex managed recovery absent", codex, domain.HostCapabilityManagedRecovery, false},
		{"antigravity statusline metadata", agy, domain.HostCapabilityStatuslineMetadata, true},
		{"zero contract grants nothing", domain.HostContract{}, domain.HostCapabilityHookClaims, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.contract.Supports(tt.cap); got != tt.want {
				t.Fatalf("Supports=%v want %v", got, tt.want)
			}
		})
	}
	verified := claude.VerifiedVersions()
	if diff := cmp.Diff([]string{"2.1.318 (Claude Code)", "2.1.345 (Claude Code)"}, verified); diff != "" {
		t.Fatalf("provenance (-want +got):\n%s", diff)
	}
	verified[0] = "mutated"
	if claude.VerifiedVersions()[0] != "2.1.318 (Claude Code)" {
		t.Fatal("provenance is shared mutable state")
	}
}

func TestHostContractHistoryAndProductVersionDetection(t *testing.T) {
	claude, _ := domain.HostContractFor("claude", "2.1.341 (Claude Code)")
	agy, _ := domain.HostContractFor("antigravity", "1.5.28")
	tests := []struct {
		name     string
		contract domain.HostContract
		version  string
		want     bool
	}{
		{"claude history row from evidenced version", claude, "2.1.318", true},
		{"claude history row from installed version", claude, "2.1.341", true},
		{"claude history row from older version", claude, "2.0.99", false},
		{"claude history row with decorated version", claude, "2.1.341 (Claude Code)", false},
		{"claude history row from next major", claude, "3.0.0", false},
		{"antigravity statusline evidenced version", agy, "1.5.0", true},
		{"antigravity statusline installed version", agy, "1.5.28", true},
		{"antigravity statusline next major", agy, "2.0.0", false},
		{"zero contract accepts nothing", domain.HostContract{}, "2.1.341", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.contract.AcceptsBareVersion(tt.version); got != tt.want {
				t.Fatalf("AcceptsBareVersion=%v want %v", got, tt.want)
			}
		})
	}
	for _, tt := range []struct {
		host, version string
		want          bool
	}{{"claude", "2.1.341", true}, {"claude", "2.1.341 (Claude Code)", false}, {"antigravity", "1.5.28", true}, {"codex", "0.175.0", true}, {"grok", "1.0.62", false}} {
		if _, ok := domain.HostContractForBareVersion(tt.host, tt.version); ok != tt.want {
			t.Fatalf("HostContractForBareVersion(%q, %q)=%v", tt.host, tt.version, ok)
		}
	}
	if agy.Product() != "antigravity" || claude.Product() != "" {
		t.Fatal("product marker changed")
	}
}

// Claim decoding matches field names case-insensitively, so two claim fields of
// one contract that differ only by case would make the decoded claim ambiguous.
func TestHostContractClaimFieldsAreUniqueUnderCaseFolding(t *testing.T) {
	lines := map[string]string{
		"claude":      "2.1.341 (Claude Code)",
		"codex":       "codex-cli 0.175.0",
		"antigravity": "1.5.28",
	}
	for host, line := range lines {
		t.Run(host, func(t *testing.T) {
			contract, ok := domain.HostContractFor(host, line)
			if !ok {
				t.Fatalf("HostContractFor(%q, %q) found no contract", host, line)
			}
			fields := contract.ClaimFields()
			if len(fields) == 0 {
				t.Fatal("contract declares no claim fields")
			}
			seen := map[string]string{}
			for _, field := range fields {
				key := strings.ToLower(field)
				if previous, dup := seen[key]; dup {
					t.Fatalf("claim fields %q and %q collide under case folding", previous, field)
				}
				seen[key] = field
			}
		})
	}
}

func TestHostContractEvidenceDriftIsAdvisoryNotAcceptance(t *testing.T) {
	tests := []struct {
		name, host, version string
		want                domain.HostContractDrift
		wantOK              bool
	}{
		{"codex earlier verified version has no drift", "codex", "codex-cli 0.166.0", domain.HostContractDrift{Ceiling: domain.CodexEvidenceMinorDriftWarn}, true},
		{"codex patch past evidence has no minor drift", "codex", "codex-cli 0.166.9", domain.HostContractDrift{Ceiling: domain.CodexEvidenceMinorDriftWarn}, true},
		{"codex newest verified version has no drift", "codex", "codex-cli 0.175.0", domain.HostContractDrift{Ceiling: domain.CodexEvidenceMinorDriftWarn}, true},
		{"codex next minor stays under ceiling", "codex", "codex-cli 0.176.0", domain.HostContractDrift{MinorsPast: 1, Ceiling: domain.CodexEvidenceMinorDriftWarn}, true},
		{"codex at ceiling is exceeded", "codex", "codex-cli 0.185.0", domain.HostContractDrift{MinorsPast: 10, Ceiling: domain.CodexEvidenceMinorDriftWarn, Exceeded: true}, true},
		{"codex far past ceiling is exceeded", "codex", "codex-cli 0.200.3", domain.HostContractDrift{MinorsPast: 25, Ceiling: domain.CodexEvidenceMinorDriftWarn, Exceeded: true}, true},
		{"claude has no ceiling", "claude", "2.9.0 (Claude Code)", domain.HostContractDrift{MinorsPast: 8}, true},
		{"antigravity has no ceiling", "antigravity", "1.5.28", domain.HostContractDrift{}, true},
		{"codex unknown line has no drift", "codex", "codex-cli 0.165.0", domain.HostContractDrift{}, false},
		{"codex foreign line has no drift", "codex", "2.1.341 (Claude Code)", domain.HostContractDrift{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contract, _ := domain.HostContractFor(tt.host, "")
			for _, line := range []string{"2.1.318 (Claude Code)", "codex-cli 0.166.0", "1.5.0"} {
				if c, ok := domain.HostContractFor(tt.host, line); ok {
					contract = c
				}
			}
			got, ok := contract.EvidenceDrift(tt.version)
			if ok != tt.wantOK {
				t.Fatalf("EvidenceDrift ok=%v want %v", ok, tt.wantOK)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("drift (-want +got):\n%s", diff)
			}
			if tt.wantOK {
				if _, matched := domain.HostContractFor(tt.host, tt.version); !matched {
					t.Fatal("advisory drift changed contract matching")
				}
			}
		})
	}
	if _, ok := (domain.HostContract{}).EvidenceDrift("codex-cli 0.200.0"); ok {
		t.Fatal("zero contract reported drift")
	}
}

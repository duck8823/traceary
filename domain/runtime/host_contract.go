package runtime

import (
	"slices"
	"strconv"
	"strings"
)

// HostContractUnknown is the status of every host/version line that matches no
// observed contract. Unknown is fail-closed: it grants no claim, recovery or
// metadata capability.
const HostContractUnknown = "unknown"

// HostCapability names a native surface a contract was observed to provide.
type HostCapability string

const (
	// HostCapabilityHookClaims permits untrusted hook-payload correlation claims.
	HostCapabilityHookClaims HostCapability = "hook_claims"
	// HostCapabilityManagedRecovery permits format-detected private-history recovery.
	HostCapabilityManagedRecovery HostCapability = "managed_recovery"
	// HostCapabilityStatuslineMetadata permits statusline metadata instrumentation.
	HostCapabilityStatuslineMetadata HostCapability = "statusline_metadata"
)

// hostVersionFamily detects a --version line format. It is a family window
// (same major, at or after the first evidenced release), never an equality pin.
// minorDriftWarn is an advisory ceiling, never an acceptance bound: when it is
// set, an observed release that many minors (or more) past the newest verified
// release still matches, but diagnostics should ask for fresh evidence.
type hostVersionFamily struct {
	prefix, suffix string
	major          int
	minimum        [3]int
	minorDriftWarn int
}

// CodexEvidenceMinorDriftWarn is the advisory minor-release distance for the
// 0.x Codex family. 0.x minors may change semantics while keeping field names.
// #2516 accepted codex-cli 0.175.0, nine minors past the evidenced 0.166.0,
// on schema documentation alone; ten minors is the first distance beyond that
// accepted gap. Appending newer live evidence to verified moves the window:
// #2543 verified 0.175.0 from live hook payloads, so the ceiling now counts
// from 0.175.0.
const CodexEvidenceMinorDriftWarn = 10

// HostContract is the observed payload/boundary/history contract for one host
// family. Verified versions are provenance evidence only, not the acceptance key.
type HostContract struct {
	id           string
	host         string
	product      string
	family       hostVersionFamily
	verified     []string
	claimFields  []string
	boundaries   map[ObservationKind][]string
	capabilities []HostCapability
}

// hostContracts is data: every first-class contract is declared here and tested
// with fixtures from the evidenced version and the currently installed version.
// Grok and Muse are intentionally absent and therefore always unknown.
var hostContracts = []HostContract{
	{
		id:          "claude-code-hooks.v1",
		host:        "claude",
		family:      hostVersionFamily{suffix: " (Claude Code)", major: 2, minimum: [3]int{2, 1, 318}},
		verified:    []string{"2.1.318 (Claude Code)", "2.1.345 (Claude Code)"},
		claimFields: []string{"session_id", "hook_event_name"},
		boundaries: map[ObservationKind][]string{
			ObservationSessionBoundary: {"SessionStart", "SessionEnd"},
			ObservationPromptBoundary:  {"UserPromptSubmit"},
			ObservationToolBoundary:    {"PreToolUse", "PostToolUse"},
			ObservationTurnBoundary:    {"Stop"},
		},
		capabilities: []HostCapability{HostCapabilityHookClaims, HostCapabilityManagedRecovery},
	},
	{
		id:          "codex-cli-hooks.v1",
		host:        "codex",
		family:      hostVersionFamily{prefix: "codex-cli ", major: 0, minimum: [3]int{0, 166, 0}, minorDriftWarn: CodexEvidenceMinorDriftWarn},
		verified:    []string{"codex-cli 0.166.0", "codex-cli 0.175.0"},
		claimFields: []string{"session_id", "thread_id", "turn_id", "hook_event_name"},
		boundaries: map[ObservationKind][]string{
			ObservationSessionBoundary: {"SessionStart", "SessionEnd"},
			ObservationPromptBoundary:  {"UserPromptSubmit"},
			ObservationToolBoundary:    {"PreToolUse", "PostToolUse"},
			ObservationTurnBoundary:    {"Stop", "Interrupt"},
		},
		capabilities: []HostCapability{HostCapabilityHookClaims},
	},
	{
		id:          "antigravity-hooks.v1",
		host:        "antigravity",
		product:     "antigravity",
		family:      hostVersionFamily{major: 1, minimum: [3]int{1, 5, 0}},
		verified:    []string{"1.5.0", "1.5.28"},
		claimFields: []string{"conversationId"},
		// The Antigravity payload carries no event-name proof; only the measured
		// caller boundaries may yield a claim, so no event names are listed.
		boundaries: map[ObservationKind][]string{
			ObservationPromptBoundary: nil,
			ObservationTurnBoundary:   nil,
		},
		capabilities: []HostCapability{HostCapabilityHookClaims, HostCapabilityStatuslineMetadata},
	},
}

// HostContractFor detects the contract for a host and its full --version line.
// A false result is unknown and must fail closed.
func HostContractFor(host, versionLine string) (HostContract, bool) {
	for _, contract := range hostContracts {
		if contract.host != host {
			continue
		}
		if contract.family.acceptsLine(versionLine) {
			return contract, true
		}
	}
	return HostContract{}, false
}

// HostContractForBareVersion detects the contract from a bare MAJOR.MINOR.PATCH
// recorded inside host payloads or private history rows. It is format
// detection, not an equality pin; a false result is unknown and fails closed.
func HostContractForBareVersion(host, version string) (HostContract, bool) {
	for _, contract := range hostContracts {
		if contract.host == host && contract.family.acceptsSemver(version) {
			return contract, true
		}
	}
	return HostContract{}, false
}

// HostContractStatus returns the matched contract ID or HostContractUnknown.
func HostContractStatus(host, versionLine string) string {
	contract, ok := HostContractFor(host, versionLine)
	if !ok {
		return HostContractUnknown
	}
	return contract.id
}

// ID returns the stable contract identifier, empty for the zero contract.
func (c HostContract) ID() string { return c.id }

// Host returns the host this contract describes.
func (c HostContract) Host() string { return c.host }

// Product returns the product marker a host payload must carry, if any.
func (c HostContract) Product() string { return c.product }

// VerifiedVersions returns provenance evidence only; it is never an acceptance key.
func (c HostContract) VerifiedVersions() []string { return slices.Clone(c.verified) }

// ClaimFields returns the exact hook-payload field names this contract reads.
func (c HostContract) ClaimFields() []string { return slices.Clone(c.claimFields) }

// Supports reports whether the contract was observed to provide a capability.
func (c HostContract) Supports(capability HostCapability) bool {
	return slices.Contains(c.capabilities, capability)
}

// ClaimBoundary reports whether a caller boundary may yield a claim at all.
func (c HostContract) ClaimBoundary(kind ObservationKind) bool {
	_, ok := c.boundaries[kind]
	return ok
}

// BoundaryEvent reports whether a native event name has the expected boundary
// semantics under this contract. Renamed or reassigned events are rejected.
func (c HostContract) BoundaryEvent(kind ObservationKind, event string) bool {
	events, ok := c.boundaries[kind]
	return ok && slices.Contains(events, event)
}

// AcceptsBareVersion detects a bare semantic version recorded inside host
// payloads or private history rows (for example "2.1.341") in this family.
func (c HostContract) AcceptsBareVersion(version string) bool {
	if c.id == "" {
		return false
	}
	return c.family.acceptsSemver(version)
}

// HostContractDrift describes how far an observed release is past the newest
// verified release of its contract. It is advisory and never changes matching.
type HostContractDrift struct {
	// MinorsPast is the minor distance from the newest verified release; zero
	// when the observed release is at or before it.
	MinorsPast int
	// Ceiling is the contract's advisory minor distance; zero means none.
	Ceiling int
	// Exceeded reports MinorsPast >= Ceiling for a contract with a ceiling.
	Exceeded bool
}

// EvidenceDrift reports the advisory drift of a matched --version line from
// the newest verified release. ok is false when the line is not in this
// contract's family or no verified release parses.
func (c HostContract) EvidenceDrift(versionLine string) (HostContractDrift, bool) {
	if c.id == "" {
		return HostContractDrift{}, false
	}
	observed, ok := c.family.semverOfLine(versionLine)
	if !ok || !c.family.acceptsParsed(observed) {
		return HostContractDrift{}, false
	}
	newest, found := [3]int{}, false
	for _, verified := range c.verified {
		parsed, ok := c.family.semverOfLine(verified)
		if !ok || parsed[0] != observed[0] {
			continue
		}
		if !found || compareHostSemver(parsed, newest) > 0 {
			newest, found = parsed, true
		}
	}
	if !found {
		return HostContractDrift{}, false
	}
	drift := HostContractDrift{Ceiling: c.family.minorDriftWarn}
	if observed[1] > newest[1] {
		drift.MinorsPast = observed[1] - newest[1]
	}
	drift.Exceeded = drift.Ceiling > 0 && drift.MinorsPast >= drift.Ceiling
	return drift, true
}

func compareHostSemver(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func (f hostVersionFamily) semverOfLine(line string) ([3]int, bool) {
	if len(line) > 256 || !strings.HasPrefix(line, f.prefix) || !strings.HasSuffix(line, f.suffix) || len(line) < len(f.prefix)+len(f.suffix) {
		return [3]int{}, false
	}
	return parseHostSemver(line[len(f.prefix) : len(line)-len(f.suffix)])
}

func (f hostVersionFamily) acceptsLine(line string) bool {
	parsed, ok := f.semverOfLine(line)
	return ok && f.acceptsParsed(parsed)
}

func (f hostVersionFamily) acceptsSemver(version string) bool {
	parsed, ok := parseHostSemver(version)
	return ok && f.acceptsParsed(parsed)
}

func (f hostVersionFamily) acceptsParsed(parsed [3]int) bool {
	return parsed[0] == f.major && compareHostSemver(parsed, f.minimum) >= 0
}

// parseHostSemver accepts only MAJOR.MINOR.PATCH without leading zeros,
// prerelease or build metadata.
func parseHostSemver(version string) ([3]int, bool) {
	var result [3]int
	parts := strings.Split(version, ".")
	if len(version) > 64 || len(parts) != 3 {
		return result, false
	}
	for i, part := range parts {
		if part == "" || len(part) > 9 || len(part) > 1 && part[0] == '0' {
			return result, false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return result, false
			}
		}
		value, err := strconv.Atoi(part)
		if err != nil {
			return result, false
		}
		result[i] = value
	}
	return result, true
}

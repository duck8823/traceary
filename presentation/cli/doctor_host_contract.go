package cli

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
	"unicode"

	domain "github.com/duck8823/traceary/domain/runtime"
	"golang.org/x/xerrors"
)

const (
	hostContractVersionProbeTimeout = 2 * time.Second
	// hostContractVersionOutputLimit bounds the --version output kept in
	// memory. Contract version lines are at most 256 bytes.
	hostContractVersionOutputLimit = 4096
	hostVersionUnprintable         = "(unprintable)"
)

// hostContractDoctorTargets maps a doctor client to the contract host name and
// the CLI binaries probed, in order. Clients without an observed contract
// (gemini, grok, kimi, muse) are absent: they have no contract to report.
var hostContractDoctorTargets = map[string]struct {
	host     string
	binaries []string
}{
	"claude":      {host: "claude", binaries: []string{"claude"}},
	"codex":       {host: "codex", binaries: []string{"codex"}},
	"antigravity": {host: "antigravity", binaries: []string{"agy", "antigravity"}},
}

// probeHostVersionLine runs `<binary> --version` for the first binary on PATH
// and returns the trimmed combined output, exactly as runtime profile
// registration observes it. found is false when no binary is on PATH.
func probeHostVersionLine(ctx context.Context, binaries []string) (string, bool, error) {
	for _, binary := range binaries {
		path, err := exec.LookPath(binary)
		if err != nil {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, hostContractVersionProbeTimeout)
		command := exec.CommandContext(probeCtx, path, "--version") // #nosec G204 -- fixed host CLI resolved from PATH and fixed argument
		command.WaitDelay = 200 * time.Millisecond
		var output bytes.Buffer
		command.Stdout = &output
		command.Stderr = &output
		runErr := command.Run()
		cancel()
		if runErr != nil {
			return "", true, xerrors.Errorf("run %s --version: %w", binary, runErr)
		}
		if output.Len() > hostContractVersionOutputLimit {
			return "", true, xerrors.Errorf("%s --version output exceeds %d bytes", binary, hostContractVersionOutputLimit)
		}
		return strings.TrimSpace(output.String()), true, nil
	}
	return "", false, nil
}

// inspectHostContract reports the observed host contract and version line for
// one client. Matching is the same contract-family selection the runtime uses
// (domain/runtime HostContractFor); this check never changes binding. handled
// is false for clients that have no contract target.
func inspectHostContract(ctx context.Context, client string) (doctorCheck, bool) {
	target, ok := hostContractDoctorTargets[client]
	if !ok {
		return doctorCheck{}, false
	}
	name := client + "-host-contract"
	line, found, err := hostContractVersionProbeFunc(ctx, target.binaries)
	switch {
	case !found:
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusSkip,
			Message: localizef("%s host CLI is not on PATH; contract not observed", "%s ホスト CLI が PATH にないため contract を観測できません", client),
		}, true
	case err != nil:
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusSkip,
			Message: localizef("%s host version could not be read: %v", "%s ホストのバージョンを読み取れません: %v", client, err),
		}, true
	}
	shown := displayHostVersionLine(line)
	details := &doctorHostContractDetails{Host: target.host, Contract: domain.HostContractUnknown, VerifiedVersions: []string{}}
	if shown != hostVersionUnprintable {
		details.ObservedVersion = line
	}
	contract, matched := domain.HostContractFor(target.host, line)
	if !matched {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Details: &doctorCheckDetails{HostContract: details},
			Message: localizef(
				"%s host version %s matches no observed contract (contract=%s); native hook claims and runtime capabilities for this host fail closed",
				"%s ホストのバージョン %s はどの観測済み contract にも一致しません (contract=%s)。このホストの native hook claim と runtime 機能は fail closed します",
				client, shown, domain.HostContractUnknown,
			),
			Hint: Localize(
				"use a host release inside a supported contract family, or record live evidence for a new contract (docs/runtime/evidence)",
				"サポート対象 contract family 内の host release を使うか、新しい contract の live evidence を記録してください (docs/runtime/evidence)",
			),
		}, true
	}
	verified := strings.Join(contract.VerifiedVersions(), ", ")
	drift, _ := contract.EvidenceDrift(line)
	details.Contract = contract.ID()
	details.VerifiedVersions = contract.VerifiedVersions()
	details.MinorsPastEvidence = drift.MinorsPast
	details.MinorDriftCeiling = drift.Ceiling
	if drift.Exceeded {
		return doctorCheck{
			Name:    name,
			Status:  doctorStatusWarn,
			Details: &doctorCheckDetails{HostContract: details},
			Message: localizef(
				"%s host version %s matches contract %s but is %d minor releases past the newest verified evidence (%s; advisory ceiling %d minors); binding is unchanged",
				"%s ホストのバージョン %s は contract %s に一致しますが、最新の検証済み evidence (%s) から %d minor 進んでいます (advisory ceiling %d minor)。binding は変わりません",
				client, shown, contract.ID(), drift.MinorsPast, verified, drift.Ceiling,
			),
			Hint: Localize(
				"capture a redacted live hook payload from this release and append it to the contract's verified evidence (docs/runtime/evidence)",
				"この release の redacted な live hook payload を取得し、contract の verified evidence に追加してください (docs/runtime/evidence)",
			),
		}, true
	}
	return doctorCheck{
		Name:    name,
		Status:  doctorStatusPass,
		Details: &doctorCheckDetails{HostContract: details},
		Message: localizef(
			"%s host version %s matches contract %s (verified evidence: %s)",
			"%s ホストのバージョン %s は contract %s に一致します (検証済み evidence: %s)",
			client, shown, contract.ID(), verified,
		),
	}, true
}

// displayHostVersionLine quotes a printable version line and refuses to echo
// oversized or control-character output from the host CLI.
func displayHostVersionLine(line string) string {
	if line == "" || len(line) > 256 || strings.IndexFunc(line, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return hostVersionUnprintable
	}
	return `"` + line + `"`
}

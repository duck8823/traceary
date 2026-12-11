package cli

import (
	"encoding/json"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
)

func TestRuntimeProfileViewShowsMatchedContractAndObservedVersion(t *testing.T) {
	tests := []struct {
		name, host, version string
		want                runtimeProfileView
	}{
		{"claude installed version matches contract", "claude", "2.1.345 (Claude Code)", runtimeProfileView{Contract: "claude-code-hooks.v1", ContractVerifiedVersions: []string{"2.1.318 (Claude Code)", "2.1.345 (Claude Code)"}}},
		{"codex installed version matches contract", "codex", "codex-cli 0.175.0", runtimeProfileView{Contract: "codex-cli-hooks.v1", ContractVerifiedVersions: []string{"codex-cli 0.166.0", "codex-cli 0.175.0"}}},
		{"antigravity installed version matches contract", "antigravity", "1.5.28", runtimeProfileView{Contract: "antigravity-hooks.v1", ContractVerifiedVersions: []string{"1.5.0", "1.5.28"}}},
		{"claude next major is unknown", "claude", "3.0.0 (Claude Code)", runtimeProfileView{Contract: domain.HostContractUnknown, ContractVerifiedVersions: []string{}}},
		{"grok stays unknown", "grok", "1.0.62", runtimeProfileView{Contract: domain.HostContractUnknown, ContractVerifiedVersions: []string{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile, err := domain.HostProfileFrom(domain.HostProfileState{ID: "p", Host: tt.host, Executable: "/opt/host", ExecutableWitness: "witness", Version: tt.version})
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			want.ID, want.Host, want.Executable, want.Version = "p", tt.host, "/opt/host", tt.version
			got := profileView(profile)
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("view mismatch (-want +got):\n%s", diff)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"version", "contract", "contract_verified_versions"} {
				if _, ok := fields[key]; !ok {
					t.Fatalf("missing %s in %s", key, encoded)
				}
			}
		})
	}
}

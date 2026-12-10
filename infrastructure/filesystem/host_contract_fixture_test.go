package filesystem_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duck8823/traceary/application"
	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/duck8823/traceary/infrastructure/filesystem"
	"github.com/google/go-cmp/cmp"
)

type hostContractFixture struct {
	Host       string `json:"host"`
	Version    string `json:"version"`
	Provenance string `json:"provenance"`
	Cases      []struct {
		Boundary  domain.ObservationKind `json:"boundary"`
		Payload   json.RawMessage        `json:"payload"`
		SessionID string                 `json:"session_id"`
		TurnID    string                 `json:"turn_id"`
	} `json:"cases"`
}

type decodedClaim struct {
	Session, Turn string
	Available     bool
}

// decodeHostClaim reports decode success as a bool so no port error escapes.
func decodeHostClaim(t *testing.T, host, version string, kind domain.ObservationKind, payload string) (decodedClaim, bool) {
	t.Helper()
	ctx := context.Background()
	switch host {
	case "claude":
		got, err := filesystem.NewClaudeObservationClaimDecoder().Decode(ctx, application.ClaudeObservationClaimInput{SourceVersion: version, ExpectedBoundary: kind, Payload: payload})
		return decodedClaim{Session: got.SessionID, Available: got.Available}, err == nil
	case "codex":
		got, err := filesystem.NewCodexObservationClaimDecoder().Decode(ctx, application.CodexObservationClaimInput{SourceVersion: version, ExpectedBoundary: kind, Payload: payload})
		return decodedClaim{Session: got.SessionID, Turn: got.TurnID, Available: got.Available}, err == nil
	case "antigravity":
		got, err := filesystem.NewAntigravityObservationClaimDecoder().Decode(ctx, application.AntigravityObservationClaimInput{SourceVersion: version, ExpectedBoundary: kind, Payload: payload})
		return decodedClaim{Session: got.SessionID, Available: got.Available}, err == nil
	}
	t.Fatalf("no decoder for %s", host)
	return decodedClaim{}, false
}

func loadHostContractFixtures(t *testing.T) []hostContractFixture {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "host_contracts", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	fixtures := make([]hostContractFixture, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var fixture hostContractFixture
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		fixtures = append(fixtures, fixture)
	}
	return fixtures
}

// Every first-class host must keep fixtures from at least two versions: the
// evidenced release and the currently installed one.
func TestHostContractFixturesCoverTwoVersionsPerHost(t *testing.T) {
	versions := map[string]map[string]bool{}
	for _, fixture := range loadHostContractFixtures(t) {
		if fixture.Provenance == "" || len(fixture.Cases) == 0 {
			t.Fatalf("fixture %s %s lacks provenance or cases", fixture.Host, fixture.Version)
		}
		if versions[fixture.Host] == nil {
			versions[fixture.Host] = map[string]bool{}
		}
		versions[fixture.Host][fixture.Version] = true
	}
	for _, host := range []string{"claude", "codex", "antigravity"} {
		if len(versions[host]) < 2 {
			t.Fatalf("%s has fixtures for %d versions, want at least 2", host, len(versions[host]))
		}
	}
}

func TestHostContractFixturesDecodeByContractAcrossVersions(t *testing.T) {
	for _, fixture := range loadHostContractFixtures(t) {
		if domain.HostContractStatus(fixture.Host, fixture.Version) == domain.HostContractUnknown {
			t.Fatalf("fixture version %q matches no contract", fixture.Version)
		}
		for _, c := range fixture.Cases {
			t.Run(fixture.Host+"/"+fixture.Version+"/"+string(c.Boundary), func(t *testing.T) {
				got, ok := decodeHostClaim(t, fixture.Host, fixture.Version, c.Boundary, string(c.Payload))
				if !ok {
					t.Fatal("fixture decode failed")
				}
				if diff := cmp.Diff(decodedClaim{Session: c.SessionID, Turn: c.TurnID, Available: true}, got); diff != "" {
					t.Fatalf("claim mismatch (-want +got):\n%s", diff)
				}
			})
		}
	}
}

func mutateFixturePayload(t *testing.T, raw json.RawMessage, mutate func(map[string]any)) string {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	mutate(payload)
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Contract drift is never a false success: it is unavailable or invalid.
func TestHostContractFixtureDriftFailsClosed(t *testing.T) {
	sessionField := map[string]string{"claude": "session_id", "codex": "session_id", "antigravity": "conversationId"}
	for _, fixture := range loadHostContractFixtures(t) {
		c := fixture.Cases[0]
		field := sessionField[fixture.Host]
		tests := []struct {
			name    string
			version string
			kind    domain.ObservationKind
			payload string
		}{
			{"missing session field", fixture.Version, c.Boundary, mutateFixturePayload(t, c.Payload, func(p map[string]any) { delete(p, field) })},
			{"renamed session field", fixture.Version, c.Boundary, mutateFixturePayload(t, c.Payload, func(p map[string]any) {
				p[strings.ToUpper(field[:1])+field[1:]] = p[field]
				delete(p, field)
			})},
			{"session field type changed", fixture.Version, c.Boundary, mutateFixturePayload(t, c.Payload, func(p map[string]any) { p[field] = 42 })},
			{"changed boundary semantics", fixture.Version, domain.ObservationToolBoundary, string(c.Payload)},
			{"unknown version family", "9.9.9", c.Boundary, string(c.Payload)},
		}
		if fixture.Host != "antigravity" {
			tests = append(tests,
				struct {
					name    string
					version string
					kind    domain.ObservationKind
					payload string
				}{"missing event field", fixture.Version, c.Boundary, mutateFixturePayload(t, c.Payload, func(p map[string]any) { delete(p, "hook_event_name") })},
				struct {
					name    string
					version string
					kind    domain.ObservationKind
					payload string
				}{"renamed event value", fixture.Version, c.Boundary, mutateFixturePayload(t, c.Payload, func(p map[string]any) { p["hook_event_name"] = "PermissionRequest" })},
			)
		}
		for _, tt := range tests {
			t.Run(fixture.Host+"/"+fixture.Version+"/"+tt.name, func(t *testing.T) {
				got, _ := decodeHostClaim(t, fixture.Host, tt.version, tt.kind, tt.payload)
				if got.Available || got.Session != "" || got.Turn != "" {
					t.Fatalf("contract drift produced a claim: %+v", got)
				}
			})
		}
	}
	for _, host := range []string{"grok", "muse"} {
		if status := domain.HostContractStatus(host, "1.0.62"); status != domain.HostContractUnknown {
			t.Fatalf("%s contract = %s", host, status)
		}
	}
}

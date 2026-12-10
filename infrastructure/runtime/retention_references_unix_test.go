//go:build darwin || linux

package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

// TestReferencedLaunchesKeepsEveryReferencingSource proves each durable
// document that names a run, on its own, keeps that run from retirement.
func TestReferencedLaunchesKeepsEveryReferencingSource(t *testing.T) {
	recoveryDoc, _ := recoveryCodecFixture(t)
	record, err := recoveryDoc.Records[0].domainRecord()
	if err != nil {
		t.Fatal(err)
	}
	bound := record.Snapshot().Binding.Snapshot().Identity
	next := domain.LaunchIdentity{Run: strings.Repeat("4", 32), Generation: strings.Repeat("5", 32), Epoch: strings.Repeat("6", 32)}
	attempt, err := domain.NewResumeAttempt("referencing-request", record, next)
	if err != nil {
		t.Fatal(err)
	}
	other := domain.LaunchIdentity{Run: strings.Repeat("7", 32), Generation: strings.Repeat("8", 32), Epoch: bound.Epoch}
	binding := record.Snapshot().Binding.Snapshot()
	selection := recordSelection(app.OutputSelection{Identity: other, Worktree: binding.Target.Worktree().ID(), Profile: binding.Profile.ID()})
	revision := uint64(1)
	emptyRecovery := recoveryEnvelope{Version: 1, Revision: &revision, Records: []recoveryRecord{}, Attempts: []resumeAttemptRecord{}}
	tests := []struct {
		name      string
		recovery  recoveryEnvelope
		controls  controlEnvelope
		lifecycle lifecycleEnvelope
		want      map[string]bool
	}{
		{
			name:     "a recovery record references its bound run",
			recovery: recoveryEnvelope{Version: 1, Revision: &revision, Records: recoveryDoc.Records, Attempts: []resumeAttemptRecord{}},
			want:     map[string]bool{bound.Run: true},
		},
		{
			name:     "a resume attempt alone references both its bound and its next run",
			recovery: recoveryEnvelope{Version: 1, Revision: &revision, Records: []recoveryRecord{}, Attempts: []resumeAttemptRecord{recordResume(attempt.Snapshot())}},
			want:     map[string]bool{bound.Run: true, next.Run: true},
		},
		{
			name:     "a control receipt group references its run",
			recovery: emptyRecovery,
			controls: controlEnvelope{Runs: []controlRunRecord{{Selection: selection}}},
			want:     map[string]bool{other.Run: true},
		},
		{
			name:      "an interruption references its run",
			recovery:  emptyRecovery,
			lifecycle: lifecycleEnvelope{Interrupted: []interruptionRecord{{Selection: selection}}},
			want:      map[string]bool{other.Run: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := referencedLaunches(tt.recovery, tt.controls, tt.lifecycle)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("references mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestExecutionRetentionKeepsALaunchReferencedByARecoveryRecord drives the real
// admission path: the oldest settled launch is the one a recovery record names.
func TestExecutionRetentionKeepsALaunchReferencedByARecoveryRecord(t *testing.T) {
	audit, root := recoveryMetadataFixture(t)
	store := audit.execution
	_, execution := recoveryCodecFixture(t)
	referenced := execution.Launches[0].Identity
	template, err := execution.Launches[0].domainSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	filler := func(i int) domain.LaunchDescriptor {
		descriptor, err := domain.LaunchDescriptorOf(domain.LaunchIdentity{Run: fmt.Sprintf("%032x", i), Generation: fmt.Sprintf("f%031x", i), Epoch: referenced.Epoch}, template.Target, template.Profile)
		if err != nil {
			t.Fatal(err)
		}
		return descriptor
	}
	launches := make([]launchRecord, 0, domain.MaxRetainedLaunchRecords)
	launches = append(launches, execution.Launches[0])
	for i := 1; i < domain.MaxRetainedLaunchRecords; i++ {
		descriptor := filler(i)
		if err := descriptor.Started(1000 + i); err != nil {
			t.Fatal(err)
		}
		if err := descriptor.Exit(0); err != nil {
			t.Fatal(err)
		}
		launches = append(launches, recordLaunch(descriptor.Snapshot()))
	}
	execution.Launches = launches
	revision := uint64(len(launches) + 1)
	execution.Revision = &revision
	data, err := json.Marshal(execution)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "execution.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveLaunch(t.Context(), filler(domain.MaxRetainedLaunchRecords).Snapshot()); err != nil {
		t.Fatal(err)
	}
	got, err := store.ListLaunches(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{got[0].Identity.Run, got[1].Identity.Run}
	if diff := cmp.Diff([]string{referenced.Run, filler(2).Identity().Run}, ids); diff != "" {
		t.Fatalf("a launch referenced by a recovery record was retired (-want +got):\n%s", diff)
	}
}

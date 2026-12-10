//go:build darwin || linux

package runtime_test

import (
	"context"
	"errors"
	app "github.com/duck8823/traceary/application/runtime"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/duck8823/traceary/domain/runtime"
	infra "github.com/duck8823/traceary/infrastructure/runtime"
)

func TestExecutionJournalPrivateReservationTransitionsAndProfileImmutability(t *testing.T) {
	_, descriptor, _ := ptyFixture(t)
	root := daemonRoot(t)
	store, err := infra.NewExecutionStore(root, infra.MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	profile := descriptor.Snapshot().Profile
	if err = store.RegisterProfile(ctx, profile); err != nil {
		t.Fatal(err)
	}
	if err = store.RegisterProfile(ctx, profile); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate profile: %v", err)
	}
	if err = store.ReserveLaunch(ctx, descriptor.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveLaunch(ctx, descriptor.Snapshot()); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("reservation replay: %v", err)
	}
	if err = descriptor.Started(123); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err = descriptor.Exit(7); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.ListLaunches(ctx)
	if err != nil || len(snapshot) != 1 || snapshot[0] != descriptor.Snapshot() {
		t.Fatalf("journal roundtrip: %v", err)
	}
	snapshot[0].PID = 999
	again, err := store.ListLaunches(ctx)
	if err != nil || again[0].PID != 123 {
		t.Fatal("journal snapshot mutated")
	}
	file := filepath.Join(root, "execution.json")
	info, err := os.Lstat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("journal not private")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"FIXTURE_RESULT", "GORACE", "GIT_DIR", "TRACEARY_PTY_FIXTURE", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatal("journal contains environment or raw terminal data")
		}
	}
}
func TestExecutionJournalRejectsCorruptionAndAggregateBudgetBeforeMutation(t *testing.T) {
	_, descriptor, _ := ptyFixture(t)
	ctx := context.Background()
	t.Run("aggregate", func(t *testing.T) {
		root := daemonRoot(t)
		store, err := infra.NewExecutionStore(root, 3000)
		if err != nil {
			t.Fatal(err)
		}
		// A safe sparse registry file consumes the shared envelope budget, even
		// though this adapter never interprets or modifies registry contents.
		f, err := os.OpenFile(filepath.Join(root, "registry.json"), os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.Truncate(2990); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		if err = store.RegisterProfile(ctx, descriptor.Snapshot().Profile); !errors.Is(err, domain.ErrLimit) {
			t.Fatalf("aggregate overflow: %v", err)
		}
		if _, err = os.Stat(filepath.Join(root, "execution.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("overflow created metadata")
		}
	})
	for _, tc := range []struct {
		name string
		body string
		want error
	}{
		{name: "unknown version", body: `{"version":99}`, want: domain.ErrUnsupported},
		{name: "null profiles", body: `{"version":1,"revision":0,"profiles":null,"launches":[]}`, want: domain.ErrInvalid},
		{name: "case variant field", body: `{"version":1,"revision":0,"profiles":[],"launches":[],"Profiles":[]}`, want: domain.ErrInvalid},
		{name: "null revision", body: `{"version":1,"revision":null,"profiles":[],"launches":[]}`, want: domain.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := daemonRoot(t)
			store, err := infra.NewExecutionStore(root, infra.MaxRegistryBytes)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "execution.json")
			if err = os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = store.ListLaunches(ctx)
			if diff := cmp.Diff(tc.want, err, cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("corrupt execution metadata classification mismatch (-want +got):\n%s", diff)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != tc.body {
				t.Fatal("corruption was repaired or overwritten")
			}
		})
	}
}

func TestRegistryWritesShareExecutionMetadataBudget(t *testing.T) {
	root := daemonRoot(t)
	store, err := infra.NewRegistryStore(root, 3000)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(root, "execution.json"), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(2990); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	p, err := domain.ProjectOf("/project", "/project/.git", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	err = store.Update(context.Background(), func(r *domain.Registry) error { return r.AddProject(p) })
	if !errors.Is(err, domain.ErrLimit) {
		t.Fatalf("registry ignored other metadata: %v", err)
	}
	if _, err = os.Stat(filepath.Join(root, "registry.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("overflow mutated registry")
	}
}
func TestPTYRuntimeDurableReservationLaunchAndOwnedExit(t *testing.T) {
	launcher, descriptor, _ := ptyFixture(t)
	root := filepath.Dir(descriptor.Target().Worktree().Path())
	registry, _ := service(t, root)
	journal, err := infra.NewExecutionStore(filepath.Join(root, "metadata"), infra.MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = journal.RegisterProfile(ctx, descriptor.Snapshot().Profile); err != nil {
		t.Fatal(err)
	}
	owner, err := app.NewRuntime(registry, journal, launcher, journal, descriptor.Identity().Epoch)
	if err != nil {
		t.Fatal(err)
	}
	req := app.LaunchRequest{Epoch: descriptor.Identity().Epoch, Worktree: descriptor.Target().Worktree().ID(), Profile: descriptor.Target().Profile(), RequestID: "owned-pty-launch"}
	launched, err := owner.Launch(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	exited, err := owner.AwaitExit(deadline, launched.Identity)
	if err != nil || exited.State != domain.RunExited || exited.ExitCode != 7 {
		t.Fatalf("owned native Wait: %v", err)
	}
	records, err := journal.ListLaunches(ctx)
	if err != nil || len(records) != 1 || records[0] != exited {
		t.Fatalf("durable owned exit: %v", err)
	}
	if owner.HasActive() {
		t.Fatal("exited child retained active capacity")
	}
}

type rejectedLaunchTarget struct{ target domain.Target }

func (r rejectedLaunchTarget) Resolve(context.Context, domain.WorktreeID, string) (domain.Target, error) {
	return r.target, nil
}
func (r rejectedLaunchTarget) Revalidate(context.Context, domain.Target, string) error {
	return domain.ErrChanged
}
func TestRejectedPreSpawnTargetDoesNotConsumeDurableReservation(t *testing.T) {
	launcher, descriptor, _ := ptyFixture(t)
	root := daemonRoot(t)
	journal, err := infra.NewExecutionStore(root, infra.MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = journal.RegisterProfile(ctx, descriptor.Snapshot().Profile); err != nil {
		t.Fatal(err)
	}
	owner, err := app.NewRuntime(rejectedLaunchTarget{descriptor.Target()}, journal, launcher, journal, descriptor.Identity().Epoch)
	if err != nil {
		t.Fatal(err)
	}
	_, err = owner.Launch(ctx, app.LaunchRequest{Epoch: descriptor.Identity().Epoch, Worktree: descriptor.Target().Worktree().ID(), Profile: descriptor.Target().Profile(), RequestID: "rejected-before-spawn"})
	if !errors.Is(err, domain.ErrChanged) {
		t.Fatalf("changed target: %v", err)
	}
	records, err := journal.ListLaunches(ctx)
	if err != nil || len(records) != 0 {
		t.Fatal("rejected pre-spawn target consumed journal capacity")
	}
}
func TestExecutionJournalRejectsDuplicateGeneration(t *testing.T) {
	_, descriptor, _ := ptyFixture(t)
	store, err := infra.NewExecutionStore(daemonRoot(t), infra.MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = store.RegisterProfile(ctx, descriptor.Snapshot().Profile); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveLaunch(ctx, descriptor.Snapshot()); err != nil {
		t.Fatal(err)
	}
	id := descriptor.Identity()
	id.Run = strings.Repeat("9", 32)
	other, err := domain.LaunchDescriptorOf(id, descriptor.Target(), descriptor.Snapshot().Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveLaunch(ctx, other.Snapshot()); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate generation admitted: %v", err)
	}
}

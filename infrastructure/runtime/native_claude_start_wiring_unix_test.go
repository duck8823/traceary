//go:build darwin || linux

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
)

// acceptingTargetRegistry revalidates every target; this test exercises the
// launcher's native recovery wiring, not registry policy.
type acceptingTargetRegistry struct{}

func (acceptingTargetRegistry) Resolve(context.Context, domain.WorktreeID, string) (domain.Target, error) {
	return domain.Target{}, domain.ErrUnsupported
}

func (acceptingTargetRegistry) Revalidate(context.Context, domain.Target, string) error { return nil }

// The test binary itself is a native Mach-O/ELF artifact, so it can be the
// registered direct-native entry: its fixture TestMain answers --version with
// a synthetic contract line and otherwise exits without reading any history.
func TestPTYStartBindsNativeArtifactWitnessToOwnedRecovery(t *testing.T) {
	ctx := context.Background()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"TRACEARY_PTY_FIXTURE=1", "FIXTURE_VERSION_MODE=claude", "FIXTURE_RESULT=" + filepath.Join(home, "child-result"), "HOME=" + home, "PATH=/usr/bin:/bin", "GORACE=atexit_sleep_ms=0"}
	launcher, err := NewPTYLauncher(acceptingTargetRegistry{}, env)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := launcher.InspectProfile(ctx, "claude-fixture", "claude", executable, "2.1.341 (Claude Code)")
	if err != nil {
		t.Fatalf("register synthetic native entry: %v", err)
	}
	project, err := domain.ProjectOf(work, work+"/.git", "project-witness")
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := domain.WorktreeOf(project.ID(), work, work+"/.git", filepath.Join(home, "store.db"), "worktree-witness")
	if err != nil {
		t.Fatal(err)
	}
	target, err := domain.TargetOf(worktree, string(profile.ID()))
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := domain.LaunchDescriptorOf(domain.LaunchIdentity{Run: strings.Repeat("1", 32), Generation: strings.Repeat("2", 32), Epoch: strings.Repeat("3", 32)}, target, profile)
	if err != nil {
		t.Fatal(err)
	}
	owned, err := launcher.Start(ctx, descriptor)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	child, ok := owned.(*ptyChild)
	if !ok {
		t.Fatalf("unexpected child type %T", owned)
	}
	t.Cleanup(func() {
		select {
		case <-child.done:
		case <-time.After(15 * time.Second):
			t.Error("synthetic child did not exit")
		}
	})
	if child.nativeRecovery == nil {
		t.Fatal("qualified native entry launched without owned recovery metadata")
	}
	want, err := executableWitness(ctx, executable)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, child.nativeRecovery.artifact); diff != "" {
		t.Fatalf("launch artifact witness (-want +got):\n%s", diff)
	}
}

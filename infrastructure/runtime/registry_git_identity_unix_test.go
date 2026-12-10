//go:build unix

package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
	infra "github.com/duck8823/traceary/infrastructure/runtime"
)

type gitIdentityFixture struct {
	root, repo, worktree string
	registry             *app.Registry
	target               domain.Target
}

func newGitIdentityFixture(t *testing.T, linked bool) gitIdentityFixture {
	t.Helper()
	infra.ResetGitIdentityCacheForTest()
	t.Cleanup(infra.ResetGitIdentityCacheForTest)
	ctx := context.Background()
	root, repo, db := fixture(t)
	worktree := repo
	if linked {
		worktree = filepath.Join(root, "linked")
		git(t, repo, "worktree", "add", "--quiet", "-b", "linked", worktree)
	}
	s, _ := service(t, root)
	p, err := s.RegisterProject(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.RegisterWorktree(ctx, p.ID(), worktree, db)
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.Resolve(ctx, w.ID(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	return gitIdentityFixture{root: root, repo: repo, worktree: worktree, registry: s, target: target}
}

func TestGitIdentityMemoizesUnchangedWorktree(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := map[bool]string{false: "main worktree", true: "linked worktree"}[linked]
		t.Run(name, func(t *testing.T) {
			f := newGitIdentityFixture(t, linked)
			before := infra.GitIdentitySpawnsForTest()
			for i := 0; i < 5; i++ {
				if err := f.registry.Revalidate(context.Background(), f.target, "codex"); err != nil {
					t.Fatal(err)
				}
			}
			if got := infra.GitIdentitySpawnsForTest() - before; got != 0 {
				t.Fatalf("unchanged worktree probed Git %d times after warm-up", got)
			}
		})
	}
}

func TestGitIdentityMemoizationExpires(t *testing.T) {
	f := newGitIdentityFixture(t, false)
	restore := infra.SetGitIdentityTTLForTest(time.Nanosecond)
	defer restore()
	time.Sleep(time.Millisecond)
	before := infra.GitIdentitySpawnsForTest()
	if err := f.registry.Revalidate(context.Background(), f.target, "codex"); err != nil {
		t.Fatal(err)
	}
	if infra.GitIdentitySpawnsForTest() == before {
		t.Fatal("expired identity was reused without probing Git")
	}
}

func TestGitIdentityMemoizationStillDetectsWorktreeChanges(t *testing.T) {
	tests := []struct {
		name   string
		linked bool
		mutate func(*testing.T, gitIdentityFixture)
	}{
		{name: "moved worktree", mutate: func(t *testing.T, f gitIdentityFixture) {
			if err := os.Rename(f.worktree, f.worktree+".moved"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "removed worktree", mutate: func(t *testing.T, f gitIdentityFixture) {
			if err := os.RemoveAll(f.worktree); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "same path replaced by a different repository", mutate: func(t *testing.T, f gitIdentityFixture) {
			if err := os.Rename(f.worktree, f.worktree+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(f.worktree, 0700); err != nil {
				t.Fatal(err)
			}
			git(t, f.worktree, "init", "--quiet")
			git(t, f.worktree, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "--quiet", "-m", "replacement")
		}},
		{name: "git directory replaced in place", mutate: func(t *testing.T, f gitIdentityFixture) {
			// Keep the old .git alive under another name so the replacement
			// cannot reuse its inode (ext4 recycles freed inodes; dev/inode
			// identity cannot tell a recycled inode apart with or without the memo).
			if err := os.Rename(filepath.Join(f.worktree, ".git"), filepath.Join(f.root, "replaced.git")); err != nil {
				t.Fatal(err)
			}
			git(t, f.worktree, "init", "--quiet")
		}},
		{name: "core.worktree reconfigured", mutate: func(t *testing.T, f gitIdentityFixture) {
			elsewhere := filepath.Join(f.root, "elsewhere")
			if err := os.Mkdir(elsewhere, 0700); err != nil {
				t.Fatal(err)
			}
			git(t, f.worktree, "config", "core.worktree", elsewhere)
		}},
		{name: "core.worktree edited in place without replacing the config inode", mutate: func(t *testing.T, f gitIdentityFixture) {
			elsewhere := filepath.Join(f.root, "elsewhere")
			if err := os.Mkdir(elsewhere, 0700); err != nil {
				t.Fatal(err)
			}
			config, err := os.OpenFile(filepath.Join(f.worktree, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = config.Close() }()
			if _, err = config.WriteString("[core]\n\tworktree = " + elsewhere + "\n"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "moved linked worktree", linked: true, mutate: func(t *testing.T, f gitIdentityFixture) {
			if err := os.Rename(f.worktree, f.worktree+".moved"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "linked worktree retargeted to another repository", linked: true, mutate: func(t *testing.T, f gitIdentityFixture) {
			other := filepath.Join(f.root, "other")
			if err := os.Mkdir(other, 0700); err != nil {
				t.Fatal(err)
			}
			git(t, other, "init", "--quiet")
			git(t, other, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "--quiet", "-m", "other")
			otherLinked := filepath.Join(f.root, "other-linked")
			git(t, other, "worktree", "add", "--quiet", "-b", "other", otherLinked)
			pointer, err := os.ReadFile(filepath.Join(otherLinked, ".git"))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(f.worktree, ".git"), pointer, 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "linked worktree removed through git", linked: true, mutate: func(t *testing.T, f gitIdentityFixture) {
			git(t, f.repo, "worktree", "remove", "--force", f.worktree)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newGitIdentityFixture(t, tt.linked)
			ctx := context.Background()
			before := infra.GitIdentitySpawnsForTest()
			if err := f.registry.Revalidate(ctx, f.target, "codex"); err != nil {
				t.Fatal("warm-up revalidation failed", err)
			}
			if infra.GitIdentitySpawnsForTest() != before {
				t.Fatal("fixture did not exercise the memoized identity")
			}
			tt.mutate(t, f)
			if err := f.registry.Revalidate(ctx, f.target, "codex"); err == nil {
				t.Fatal("memoized identity accepted a changed worktree")
			}
		})
	}
}

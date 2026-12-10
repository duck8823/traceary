//go:build darwin || linux

package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	domain "github.com/duck8823/traceary/domain/runtime"
)

const (
	interruptedWriteRootEnv   = "TRACEARY_TEST_INTERRUPTED_WRITE_ROOT"
	interruptedWriteTargetEnv = "TRACEARY_TEST_INTERRUPTED_WRITE_TARGET"
)

// TestInterruptedMetadataWriteProcessHelper is the crashing writer. It runs the
// real atomic writer under the real store lock and is SIGKILLed between the
// durable temporary copy and rename, so no deferred cleanup runs.
func TestInterruptedMetadataWriteProcessHelper(t *testing.T) {
	root := os.Getenv(interruptedWriteRootEnv)
	if root == "" {
		t.Skip("subprocess-only fixture")
	}
	m, err := OpenRegistryStore(root, MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	interruptMetadataWrite = func() {
		_ = unix.Kill(os.Getpid(), unix.SIGKILL)
		select {}
	}
	ctx := context.Background()
	err = m.locked(ctx, func(fd int) error {
		return m.writeMetadata(ctx, fd, os.Getenv(interruptedWriteTargetEnv), []byte(`{"interrupted":true}`), nil)
	})
	t.Fatal("writer survived the injected crash", err)
}

// crashMetadataWrite kills a separate writer mid-write and returns the
// temporary copy it left behind.
func crashMetadataWrite(t *testing.T, root, target string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedMetadataWriteProcessHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), interruptedWriteRootEnv+"="+root, interruptedWriteTargetEnv+"="+target)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("writer was not interrupted: %v\n%s", err, output.String())
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("writer did not crash by SIGKILL: %v\n%s", err, output.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var temps []string
	for _, entry := range entries {
		if metadataTempName(entry.Name()) {
			temps = append(temps, entry.Name())
		}
	}
	if len(temps) != 1 {
		t.Fatalf("crash left %d temporaries, want 1: %v", len(temps), temps)
	}
	return temps[0]
}

func TestMetadataTempNameMatchesOnlyTheWriterShape(t *testing.T) {
	hex := strings.Repeat("0123456789abcdef", 2)
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"exact writer shape", ".registry-" + hex, true},
		{"uppercase hex", ".registry-" + strings.ToUpper(hex), false},
		{"short suffix", ".registry-" + hex[:31], false},
		{"long suffix", ".registry-" + hex + "0", false},
		{"non hex suffix", ".registry-" + hex[:31] + "g", false},
		{"missing dot", "registry-" + hex, false},
		{"other prefix", ".execution-" + hex, false},
		{"committed name", "registry.json", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := metadataTempName(tc.in); got != tc.want {
				t.Fatalf("metadataTempName(%q) = %t, want %t", tc.in, got, tc.want)
			}
		})
	}
}

func TestLockedRecoversOnlyProvablyOrphanedTemporaries(t *testing.T) {
	orphan := ".registry-" + strings.Repeat("a", 32)
	tests := []struct {
		name    string
		prepare func(t *testing.T, root string)
		wantErr error
		kept    []string
	}{
		{"private regular orphan is removed", func(t *testing.T, root string) {
			writeFixtureFile(t, filepath.Join(root, orphan), 0600)
		}, nil, nil},
		{"group readable copy is rejected", func(t *testing.T, root string) {
			writeFixtureFile(t, filepath.Join(root, orphan), 0640)
		}, domain.ErrUnsafe, []string{orphan}},
		{"symlink copy is rejected", func(t *testing.T, root string) {
			writeFixtureFile(t, filepath.Join(root, "target"), 0600)
			if err := os.Symlink(filepath.Join(root, "target"), filepath.Join(root, orphan)); err != nil {
				t.Fatal(err)
			}
		}, domain.ErrUnsafe, []string{orphan, "target"}},
		{"hard linked copy is rejected", func(t *testing.T, root string) {
			writeFixtureFile(t, filepath.Join(root, "target"), 0600)
			if err := os.Link(filepath.Join(root, "target"), filepath.Join(root, orphan)); err != nil {
				t.Fatal(err)
			}
		}, domain.ErrUnsafe, []string{orphan, "target"}},
		{"directory copy is rejected", func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, orphan), 0700); err != nil {
				t.Fatal(err)
			}
		}, domain.ErrUnsafe, []string{orphan}},
		{"near miss name is left alone", func(t *testing.T, root string) {
			writeFixtureFile(t, filepath.Join(root, ".registry-"+strings.Repeat("A", 32)), 0600)
		}, nil, []string{".registry-" + strings.Repeat("A", 32)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := privateTestRoot(t)
			m, err := NewRegistryStore(root, MaxRegistryBytes)
			if err != nil {
				t.Fatal(err)
			}
			tc.prepare(t, root)
			err = m.locked(context.Background(), func(int) error { return nil })
			if tc.wantErr == nil && err != nil || tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("locked error = %v, want %v", err, tc.wantErr)
			}
			for _, name := range tc.kept {
				if _, err := os.Lstat(filepath.Join(root, name)); err != nil {
					t.Fatalf("%s was deleted: %v", name, err)
				}
			}
			if tc.kept == nil {
				if _, err := os.Lstat(filepath.Join(root, orphan)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("orphan was not recovered: %v", err)
				}
			}
		})
	}
}

func TestMetadataBudgetChargesTemporariesStillPresent(t *testing.T) {
	root := privateTestRoot(t)
	m, err := NewRegistryStore(root, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ".registry-"+strings.Repeat("b", 32)), bytes.Repeat([]byte("x"), 1000), 0600); err != nil {
		t.Fatal(err)
	}
	fd, err := privateRuntimeDir(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err = m.metadataBudget(fd, "registry.json", 100); !errors.Is(err, domain.ErrLimit) {
		t.Fatalf("temporary outside budget: %v", err)
	}
	if err = m.metadataBudget(fd, "registry.json", 24); err != nil {
		t.Fatalf("budget within limit rejected: %v", err)
	}
}

func TestRegistryRecoversWriteInterruptedByCrash(t *testing.T) {
	root := privateTestRoot(t)
	m, err := NewRegistryStore(root, MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	temp := crashMetadataWrite(t, root, "registry.json")
	if _, err = os.Lstat(filepath.Join(root, "registry.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted write committed: %v", err)
	}
	ctx := context.Background()
	if _, err = m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(root, temp)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphaned temporary survived recovery: %v", err)
	}
}

func TestNativeStartSlotFinishesAfterWriteInterruptedByCrash(t *testing.T) {
	plan, env, data := nativeStartFixture()
	ctx := context.Background()
	slot, err := newNativeStartSlot(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slot.close(context.Background()) }()
	root := slot.metadata.root
	temp := crashMetadataWrite(t, root, "source.json")
	if err = (NativeSessionMarkerSink{hints: env}).Observe(ctx, root, bytes.NewReader(data)); err != nil {
		t.Fatalf("observation after crash failed: %v", err)
	}
	if _, err = os.Lstat(filepath.Join(root, temp)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphaned temporary survived recovery: %v", err)
	}
	// A second crash leaves a copy for the owner's cleanup inventory itself.
	crashMetadataWrite(t, root, "source.json")
	event, err := slot.finish(ctx)
	if err != nil || event.Plan != plan {
		t.Fatalf("finish after crash failed: %+v %v", event, err)
	}
	if _, err = os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("slot root was not removed: %v", err)
	}
}

func privateTestRoot(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "runtime")
}

func writeFixtureFile(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

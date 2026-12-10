//go:build darwin || linux

package runtime_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
	infra "github.com/duck8823/traceary/infrastructure/runtime"
)

func TestMetadataAuditAndForgetSucceedAfterWriteInterruptedByCrash(t *testing.T) {
	for _, target := range []string{"registry.json", "execution.json", "receipts.json"} {
		t.Run(target, func(t *testing.T) {
			m, execution, root := metadataAuditFixture(t)
			ctx := context.Background()
			before, err := m.Export(ctx)
			if err != nil {
				t.Fatal(err)
			}
			committed, err := os.ReadFile(filepath.Join(root, target))
			if err != nil {
				t.Fatal(err)
			}
			temp := infra.CrashMetadataWriteForTest(t, root, target)
			after, err := m.Export(ctx)
			if err != nil {
				t.Fatalf("export after crash failed: %v", err)
			}
			if after.Digest != before.Digest {
				t.Fatal("interrupted write changed committed metadata")
			}
			if current, _ := os.ReadFile(filepath.Join(root, target)); string(current) != string(committed) {
				t.Fatal("interrupted write replaced its target")
			}
			if _, err = os.Lstat(filepath.Join(root, temp)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("orphaned temporary survived recovery: %v", err)
			}
			infra.CrashMetadataWriteForTest(t, root, target)
			preview, err := m.PreviewForget(ctx)
			if err != nil || preview.Snapshot.Digest != before.Digest {
				t.Fatalf("preview after crash failed: %v", err)
			}
			infra.CrashMetadataWriteForTest(t, root, target)
			confirmation, err := domain.MetadataForgetConfirmationOf(preview.Snapshot.Digest, true, true)
			if err != nil {
				t.Fatal(err)
			}
			result, err := m.Forget(ctx, confirmation)
			if err != nil || result.Outcome != "forgotten" {
				t.Fatalf("forget after crash failed: %+v %v", result, err)
			}
			if runs, err := execution.ListLaunches(ctx); err != nil || len(runs) != 0 {
				t.Fatal("launch history remained", err)
			}
		})
	}
}

func TestMetadataAuditStillRejectsCopiesItCannotProveAreOrphaned(t *testing.T) {
	orphan := ".registry-" + strings.Repeat("c", 32)
	tests := []struct {
		name    string
		file    string
		mode    os.FileMode
		wantErr error
	}{
		{"foreign permissions", orphan, 0644, domain.ErrUnsafe},
		{"near miss name", ".registry-" + strings.Repeat("C", 32), 0600, domain.ErrUnsupported},
		{"unknown format", ".execution-" + strings.Repeat("c", 32), 0600, domain.ErrUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, _, root := metadataAuditFixture(t)
			path := filepath.Join(root, tc.file)
			if err := os.WriteFile(path, []byte(`{"version":1}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Export(context.Background()); !errors.Is(err, tc.wantErr) {
				t.Fatalf("export error = %v, want %v", err, tc.wantErr)
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatalf("unprovable entry was deleted: %v", err)
			}
		})
	}
}

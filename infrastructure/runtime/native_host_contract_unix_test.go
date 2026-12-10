//go:build darwin || linux

package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// nativeExecutableFixture writes a non-runnable file that carries only the
// native executable header. Inspection must classify it without executing it.
func nativeExecutableFixture(t *testing.T, dir string, header []byte) string {
	t.Helper()
	path := filepath.Join(dir, "native")
	if err := os.WriteFile(path, append(append([]byte{}, header...), bytes.Repeat([]byte{0}, 64)...), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func contractProfile(t *testing.T, host, path, version string) domain.HostProfile {
	t.Helper()
	witness, err := executableWitness(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := domain.HostProfileFrom(domain.HostProfileState{ID: host, Host: host, Executable: path, ExecutableWitness: witness, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

var (
	machO64Header = []byte{0xcf, 0xfa, 0xed, 0xfe}
	elfHeader     = []byte{0x7f, 'E', 'L', 'F'}
	scriptHeader  = []byte("#!/bin/sh\n")
)

func TestNativeSourceFingerprintDetectsNativeExecutableFormat(t *testing.T) {
	tests := []struct {
		name   string
		header []byte
		want   bool
	}{
		{"mach-o 64", machO64Header, true},
		{"mach-o universal", []byte{0xca, 0xfe, 0xba, 0xbe}, true},
		{"elf", elfHeader, true},
		{"shell script", scriptHeader, false},
		{"python script", []byte("#!/usr/bin/env python3\n"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			got, err := inspectNativeSourceFile(context.Background(), nativeExecutableFixture(t, dir, tt.header), true)
			if err != nil {
				t.Fatal(err)
			}
			if got.Native != tt.want {
				t.Fatalf("Native=%v want %v", got.Native, tt.want)
			}
		})
	}
}

func TestClaudeRecoverySourceSelectsByContractNotVersionOrDigest(t *testing.T) {
	tests := []struct {
		name    string
		header  []byte
		version string
		want    error
	}{
		{"evidenced version native artifact", machO64Header, "2.1.318 (Claude Code)", nil},
		{"installed version native artifact", machO64Header, "2.1.341 (Claude Code)", nil},
		{"installed version elf artifact", elfHeader, "2.1.341 (Claude Code)", nil},
		{"next major is unknown", machO64Header, "3.0.0 (Claude Code)", domain.ErrUnsupported},
		{"older than evidence is unknown", machO64Header, "2.1.317 (Claude Code)", domain.ErrUnsupported},
		{"undecorated version line is unknown", machO64Header, "2.1.341", domain.ErrUnsupported},
		{"unqualified script entry is unknown", scriptHeader, "2.1.341 (Claude Code)", domain.ErrUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dir, ".claude", "projects"), 0700); err != nil {
				t.Fatal(err)
			}
			profile := contractProfile(t, "claude", nativeExecutableFixture(t, dir, tt.header), tt.version)
			source, err := inspectClaudeRecoverySource(context.Background(), profile, []string{"HOME=" + dir})
			if !errors.Is(err, tt.want) {
				t.Fatalf("err=%v want %v", err, tt.want)
			}
			if tt.want == nil && source.Namespace != filepath.Join(dir, ".claude", "projects") {
				t.Fatalf("namespace=%q", source.Namespace)
			}
		})
	}
}

func TestAntigravityMetadataSourceSelectsByContractNotVersionOrDigest(t *testing.T) {
	tests := []struct {
		name    string
		header  []byte
		version string
		want    error
	}{
		{"evidenced version native artifact", machO64Header, "1.5.0", nil},
		{"installed version native artifact", machO64Header, "1.5.28", nil},
		{"next major is unknown", machO64Header, "2.0.0", domain.ErrUnsupported},
		{"decorated version line is unknown", machO64Header, "agy 1.5.28", domain.ErrUnsupported},
		{"script entry is unknown", scriptHeader, "1.5.28", domain.ErrUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			profile := contractProfile(t, "antigravity", nativeExecutableFixture(t, dir, tt.header), tt.version)
			err = inspectAntigravityMetadataSource(context.Background(), profile, []string{"TMPDIR=" + os.TempDir()})
			if !errors.Is(err, tt.want) {
				t.Fatalf("err=%v want %v", err, tt.want)
			}
		})
	}
}

func TestAntigravityMetadataPlanSelectsByContract(t *testing.T) {
	for _, tt := range []struct {
		version string
		want    bool
	}{{"1.5.0", true}, {"1.5.28", true}, {"2.0.0", false}, {"1.4.0", false}} {
		t.Run(tt.version, func(t *testing.T) {
			if got := antigravityMetadataContract("antigravity", tt.version); got != tt.want {
				t.Fatalf("contract=%v want %v", got, tt.want)
			}
		})
	}
	if antigravityMetadataContract("claude", "1.5.28") {
		t.Fatal("foreign host admitted")
	}
}

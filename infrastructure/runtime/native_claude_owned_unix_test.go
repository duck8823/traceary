//go:build darwin || linux

package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

func TestOwnedNativeMetadataFinishUsesLatestInvalidationNotEarlierCache(t *testing.T) {
	plan, env, data := nativeStartFixture()
	ctx := context.Background()
	slot, err := newNativeStartSlot(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slot.close(ctx) }()
	sink := NativeSessionMarkerSink{hints: env}
	if err := sink.Observe(ctx, slot.metadata.root, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	owned := &ownedClaudeRecovery{slot: slot}
	if _, err := owned.event(ctx); err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(data, []byte("\"source\":\"resume\""), []byte("\"source\":\"clear\""), 1)
	if err := sink.Observe(ctx, slot.metadata.root, bytes.NewReader(changed)); !errors.Is(err, domain.ErrChanged) {
		t.Fatal("latest invalidation absent")
	}
	// This method is called by the actual Wait owner in production. This test
	// checks metadata lifetime only and does not attest an OS process exit.
	owned.finish()
	if _, err := owned.event(ctx); !errors.Is(err, domain.ErrChanged) {
		t.Fatalf("earlier cached binding survived: %v", err)
	}
	if _, err := os.Stat(slot.metadata.root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("own consumed slot not cleaned")
	}
	owned.finish()
	if _, err := owned.event(ctx); !errors.Is(err, domain.ErrChanged) {
		t.Fatal("repeated finish rearmed invalidated source")
	}
}

func TestOwnedNativeMetadataFinishRetainsOnlyFinalReducedEventAndNoLateWriter(t *testing.T) {
	plan, env, data := nativeStartFixture()
	ctx := context.Background()
	slot, err := newNativeStartSlot(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	sink := NativeSessionMarkerSink{hints: env}
	if err := sink.Observe(ctx, slot.metadata.root, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	owned := &ownedClaudeRecovery{slot: slot}
	owned.finish()
	event, err := owned.event(ctx)
	if err != nil || event.Plan != plan {
		t.Fatalf("final reduced event lost: %+v %v", event, err)
	}
	if err := sink.Observe(ctx, slot.metadata.root, bytes.NewReader(data)); err == nil {
		t.Fatal("late callback recreated a consumed intent")
	}
	if _, err := os.Stat(slot.metadata.root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("late callback recreated root")
	}
	again, err := owned.event(ctx)
	if err != nil || again != event {
		t.Fatal("late callback changed final event")
	}
}

func TestOwnedNativeMetadataMissingOrUnknownFilesNeverBecomeBindingEvidence(t *testing.T) {
	for _, kind := range []string{"missing marker", "unknown file"} {
		t.Run(kind, func(t *testing.T) {
			plan, env, data := nativeStartFixture()
			ctx := context.Background()
			slot, err := newNativeStartSlot(ctx, plan)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.RemoveAll(slot.metadata.root) }() // own generated test root only
			if kind == "unknown file" {
				if err := (NativeSessionMarkerSink{hints: env}).Observe(ctx, slot.metadata.root, bytes.NewReader(data)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(slot.metadata.root, "foreign"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			owned := &ownedClaudeRecovery{slot: slot}
			owned.finish()
			if _, err := owned.event(ctx); err == nil {
				t.Fatal("missing/uncertain final evidence accepted")
			}
			if kind == "unknown file" {
				if _, err := os.Stat(filepath.Join(slot.metadata.root, "foreign")); err != nil {
					t.Fatal("unrecognized file removed")
				}
			}
		})
	}
	if _, err := (&ptyChild{}).RecoveryBinding(context.Background()); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatal("ordinary unqualified child gained native authority")
	}
}

func TestOwnedNativeRecoveryBindingReverifiesRegisteredVersionAtExit(t *testing.T) {
	tests := []struct {
		name, printed string
		want          error
	}{
		// A matching line proceeds to the static source check, which refuses
		// this unpinned script entry; it never reaches history or auth.
		{"registered version proceeds to source check", "2.1.341 (Claude Code)", domain.ErrUnsupported},
		{"changed version is refused at exit", "2.1.342 (Claude Code)", domain.ErrChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "claude")
			if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' "+nativeShellLiteral(tt.printed)+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			witness, err := executableWitness(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			profile, err := domain.HostProfileFrom(domain.HostProfileState{ID: "claude", Host: "claude", Executable: path, ExecutableWitness: witness, Version: "2.1.341 (Claude Code)"})
			if err != nil {
				t.Fatal(err)
			}
			plan, _, _ := nativeStartFixture()
			project, err := domain.ProjectOf(plan.CWD, plan.CWD+"/.git", "project-witness")
			if err != nil {
				t.Fatal(err)
			}
			worktree, err := domain.WorktreeOf(project.ID(), plan.CWD, plan.CWD+"/.git", plan.Store, "worktree-witness")
			if err != nil {
				t.Fatal(err)
			}
			target, err := domain.TargetOf(worktree, "claude")
			if err != nil {
				t.Fatal(err)
			}
			env := []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
			child := &ptyChild{
				launcher: &PTYLauncher{environment: env}, target: target, profile: profile, pid: 1,
				selection:      app.OutputSelection{Identity: plan.Identity},
				nativeRecovery: &ownedClaudeRecovery{environment: env, artifact: witness, finished: true, final: nativeStartEvent{Plan: plan}},
			}
			if _, err := child.RecoveryBinding(context.Background()); !errors.Is(err, tt.want) {
				t.Fatalf("RecoveryBinding error = %v, want %v", err, tt.want)
			}
		})
	}
}

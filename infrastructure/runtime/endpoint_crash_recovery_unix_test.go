//go:build darwin || linux

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	"golang.org/x/sys/unix"
)

const crashWindowRootEnv = "TRACEARY_TEST_ENDPOINT_CRASH_ROOT"

// TestEndpointCrashWindowHelperProcess is the fault-injection child. It binds both
// endpoints, signals readiness from inside the crash window and blocks until the
// parent delivers SIGKILL, so endpoints.json is never published by this lifetime.
func TestEndpointCrashWindowHelperProcess(t *testing.T) {
	root := os.Getenv(crashWindowRootEnv)
	if root == "" {
		t.Skip("fault-injection child only")
	}
	beforeEndpointPublication = func() {
		_ = os.WriteFile(filepath.Join(filepath.Dir(root), filepath.Base(root)+".ready"), []byte("ready"), 0600)
		time.Sleep(time.Hour)
	}
	d, err := NewLocalDaemon(nil, DaemonOptions{})
	if err != nil {
		os.Exit(3)
	}
	_, _ = prepareDaemon(context.Background(), d, root)
	os.Exit(4) // Reaching here means the crash window was never entered.
}

func killInsideEndpointCrashWindow(t *testing.T, root string) {
	t.Helper()
	ready := filepath.Join(filepath.Dir(root), filepath.Base(root)+".ready")
	t.Cleanup(func() { _ = os.Remove(ready) })
	cmd := exec.Command(os.Args[0], "-test.run=^TestEndpointCrashWindowHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), crashWindowRootEnv+"="+root)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(20 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-exited:
			t.Fatal("fault-injection child exited before the crash window", err)
		case <-deadline:
			_ = cmd.Process.Kill()
			<-exited
			t.Fatal("fault-injection child never reached the crash window")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := cmd.Process.Signal(unix.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-exited
}

func readReceiptForTest(t *testing.T, root string) *endpointReceipt {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "endpoints.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc endpointReceipt
	if err = json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return &doc
}

func TestEndpointCrashBeforePublicationRecoversOnNextStart(t *testing.T) {
	tests := []struct {
		name         string
		priorClean   bool
		wantRevision uint64
	}{
		{name: "first start crashed with no receipt", priorClean: false, wantRevision: 1},
		{name: "restart crashed leaving a mismatched receipt", priorClean: true, wantRevision: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := receiptRoot(t)
			if tt.priorClean {
				d, err := NewLocalDaemon(nil, DaemonOptions{})
				if err != nil {
					t.Fatal(err)
				}
				prior, err := prepareDaemon(context.Background(), d, root)
				if err != nil {
					t.Fatal(err)
				}
				prior.shutdown()
			}
			before := readReceiptForTest(t, root)
			killInsideEndpointCrashWindow(t, root)
			for _, name := range endpointNames {
				var st unix.Stat_t
				if err := unix.Lstat(filepath.Join(root, name), &st); err != nil || !runtimeSocketStat(st) {
					t.Fatal("crash window did not leave an owned stale socket", name, err)
				}
			}
			after := readReceiptForTest(t, root)
			if (before == nil) != (after == nil) || (before != nil && *before.Revision != *after.Revision) {
				t.Fatal("crashed lifetime published a receipt")
			}
			d, err := NewLocalDaemon(nil, DaemonOptions{})
			if err != nil {
				t.Fatal(err)
			}
			next, err := prepareDaemon(context.Background(), d, root)
			if err != nil {
				t.Fatal("startup after crash window did not recover", err)
			}
			defer next.shutdown()
			published := readReceiptForTest(t, root)
			if published == nil || *published.Revision != tt.wantRevision || published.Epoch != next.epoch {
				t.Fatalf("recovered daemon did not publish its own receipt: %+v", published)
			}
			for i, endpoint := range next.endpoints {
				if !published.Endpoints[i].matches(endpoint.stamp) {
					t.Fatal("published receipt does not describe the recovered sockets", endpoint.name)
				}
			}
		})
	}
}

func TestEndpointRecoveryNeverDisplacesLiveDaemon(t *testing.T) {
	tests := []struct {
		name          string
		removeReceipt bool
	}{
		{name: "receipt present", removeReceipt: false},
		{name: "receipt missing", removeReceipt: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := receiptRoot(t)
			live := prepareReceiptFixture(t, root)
			// Drop only the in-process claim so the contender behaves like a second
			// process; the live daemon keeps daemon.lock and both listeners.
			live.releaseClaim()
			live.releaseClaim = nil
			if tt.removeReceipt {
				if err := os.Remove(filepath.Join(root, "endpoints.json")); err != nil {
					t.Fatal(err)
				}
			}
			before := make(map[string]unix.Stat_t, 2)
			for _, name := range endpointNames {
				var st unix.Stat_t
				if err := unix.Lstat(filepath.Join(root, name), &st); err != nil {
					t.Fatal(err)
				}
				before[name] = st
			}
			d, err := NewLocalDaemon(nil, DaemonOptions{})
			if err != nil {
				t.Fatal(err)
			}
			contender, err := prepareDaemon(context.Background(), d, root)
			if err == nil {
				contender.shutdown()
				t.Fatal("contender displaced a live daemon")
			}
			if !errors.Is(err, app.ErrRuntimeBusy) {
				t.Fatal("live daemon reported as wrong failure", err)
			}
			for _, name := range endpointNames {
				var st unix.Stat_t
				if err = unix.Lstat(filepath.Join(root, name), &st); err != nil || !sameSocketIdentity(st, before[name]) {
					t.Fatal("contender touched a live endpoint", name, err)
				}
				conn, e := net.Dial("unix", filepath.Join(root, name))
				if e != nil {
					t.Fatal("live endpoint stopped answering", name, e)
				}
				_ = conn.Close()
			}
		})
	}
}

func TestEndpointRecoveryRefusesLiveListenerWithoutReceipt(t *testing.T) {
	root := receiptRoot(t)
	old := prepareReceiptFixture(t, root)
	// The lease is released but the listeners still answer: a live peer must win
	// even when no receipt vouches for the sockets.
	crashReceiptFixture(old, true)
	t.Cleanup(func() {
		for _, e := range old.endpoints {
			_ = e.listener.Close()
		}
	})
	if err := os.Remove(filepath.Join(root, "endpoints.json")); err != nil {
		t.Fatal(err)
	}
	d, err := NewLocalDaemon(nil, DaemonOptions{})
	if err != nil {
		t.Fatal(err)
	}
	next, err := prepareDaemon(context.Background(), d, root)
	if err == nil {
		next.shutdown()
		t.Fatal("answering listener displaced")
	}
	if !errors.Is(err, app.ErrRuntimeBusy) {
		t.Fatal("answering listener reported as wrong failure", err)
	}
	for _, name := range endpointNames {
		conn, e := net.Dial("unix", filepath.Join(root, name))
		if e != nil {
			t.Fatal("answering listener was removed", name, e)
		}
		_ = conn.Close()
	}
}

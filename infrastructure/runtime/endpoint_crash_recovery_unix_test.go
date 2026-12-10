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

const (
	crashWindowRootEnv  = "TRACEARY_TEST_ENDPOINT_CRASH_ROOT"
	crashWindowPointEnv = "TRACEARY_TEST_ENDPOINT_CRASH_POINT"
	// crashBeforePublication stops after both sockets are bound and narrowed.
	crashBeforePublication = ""
)

// TestEndpointCrashWindowHelperProcess is the fault-injection child. It signals
// readiness from inside the selected crash window and blocks until the parent
// delivers SIGKILL, so endpoints.json is never published by this lifetime. The
// point is either crashBeforePublication or the socket name whose bind has
// happened but whose chmod has not.
func TestEndpointCrashWindowHelperProcess(t *testing.T) {
	root := os.Getenv(crashWindowRootEnv)
	if root == "" {
		t.Skip("fault-injection child only")
	}
	park := func() {
		_ = os.WriteFile(filepath.Join(filepath.Dir(root), filepath.Base(root)+".ready"), []byte("ready"), 0600)
		time.Sleep(time.Hour)
	}
	if point := os.Getenv(crashWindowPointEnv); point == crashBeforePublication {
		beforeEndpointPublication = park
	} else {
		// A typical login umask, so the bound socket is visibly not yet 0600.
		unix.Umask(0o022)
		betweenSocketBindAndChmod = func(name string) {
			if name == point {
				park()
			}
		}
	}
	d, err := NewLocalDaemon(nil, DaemonOptions{})
	if err != nil {
		os.Exit(3)
	}
	_, _ = prepareDaemon(context.Background(), d, root)
	os.Exit(4) // Reaching here means the crash window was never entered.
}

func killInsideEndpointCrashWindow(t *testing.T, root, point string) {
	t.Helper()
	ready := filepath.Join(filepath.Dir(root), filepath.Base(root)+".ready")
	t.Cleanup(func() { _ = os.Remove(ready) })
	cmd := exec.Command(os.Args[0], "-test.run=^TestEndpointCrashWindowHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), crashWindowRootEnv+"="+root, crashWindowPointEnv+"="+point)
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
			killInsideEndpointCrashWindow(t, root, crashBeforePublication)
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

func TestEndpointCrashBetweenBindAndChmodRecoversOnNextStart(t *testing.T) {
	tests := []struct {
		name       string
		point      string
		priorClean bool
		// wantNarrowed lists sockets already narrowed to 0600 when the crash hit.
		wantNarrowed map[string]bool
		wantRevision uint64
	}{
		{name: "first socket on first start", point: "daemon.sock", wantNarrowed: map[string]bool{}, wantRevision: 1},
		{name: "second socket on first start", point: "observations.sock", wantNarrowed: map[string]bool{"daemon.sock": true}, wantRevision: 1},
		{name: "first socket on restart", point: "daemon.sock", priorClean: true, wantNarrowed: map[string]bool{}, wantRevision: 2},
		{name: "second socket on restart", point: "observations.sock", priorClean: true, wantNarrowed: map[string]bool{"daemon.sock": true}, wantRevision: 2},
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
			killInsideEndpointCrashWindow(t, root, tt.point)
			for _, name := range endpointNames {
				var st unix.Stat_t
				err := unix.Lstat(filepath.Join(root, name), &st)
				if errors.Is(err, unix.ENOENT) && name != tt.point && !tt.wantNarrowed[name] {
					continue // never bound by the crashed lifetime
				}
				if err != nil {
					t.Fatal("crash window left no socket", name, err)
				}
				if got := runtimeSocketStat(st); got != tt.wantNarrowed[name] {
					t.Fatalf("%s mode %#o: narrowed=%v, want %v", name, st.Mode&0o777, got, tt.wantNarrowed[name])
				}
				if !staleSocketStat(st) {
					t.Fatal("crash window left a socket that is not owned", name)
				}
			}
			d, err := NewLocalDaemon(nil, DaemonOptions{})
			if err != nil {
				t.Fatal(err)
			}
			next, err := prepareDaemon(context.Background(), d, root)
			if err != nil {
				t.Fatal("startup after bind/chmod crash did not recover", err)
			}
			defer next.shutdown()
			published := readReceiptForTest(t, root)
			if published == nil || *published.Revision != tt.wantRevision || published.Epoch != next.epoch {
				t.Fatalf("recovered daemon did not publish its own receipt: %+v", published)
			}
			for i, endpoint := range next.endpoints {
				if !runtimeSocketStat(endpoint.stamp) || !published.Endpoints[i].matches(endpoint.stamp) {
					t.Fatal("recovered socket is not the published private socket", endpoint.name)
				}
			}
		})
	}
}

func TestEndpointRecoveryRefusesAnsweringUnnarrowedSocket(t *testing.T) {
	root := receiptRoot(t)
	path := filepath.Join(root, "daemon.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err = os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	var before unix.Stat_t
	if err = unix.Lstat(path, &before); err != nil {
		t.Fatal(err)
	}
	d, err := NewLocalDaemon(nil, DaemonOptions{})
	if err != nil {
		t.Fatal(err)
	}
	next, err := prepareDaemon(context.Background(), d, root)
	if err == nil {
		next.shutdown()
		t.Fatal("answering unnarrowed socket displaced")
	}
	if !errors.Is(err, app.ErrRuntimeBusy) {
		t.Fatal("answering unnarrowed socket reported as wrong failure", err)
	}
	var after unix.Stat_t
	if err = unix.Lstat(path, &after); err != nil || !sameSocketIdentity(before, after) {
		t.Fatal("answering unnarrowed socket was touched", err)
	}
}

func TestStaleSocketStatRequiresOwnedSingleLinkSocket(t *testing.T) {
	uid := uint32(os.Geteuid())
	tests := []struct {
		name string
		stat unix.Stat_t
		want bool
	}{
		{name: "published private socket", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | 0o600, Nlink: 1}, want: true},
		{name: "umask 022 leftover", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | 0o755, Nlink: 1}, want: true},
		{name: "umask 077 leftover", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | 0o700, Nlink: 1}, want: true},
		{name: "foreign owner", stat: unix.Stat_t{Uid: uid + 1, Mode: unix.S_IFSOCK | 0o755, Nlink: 1}, want: false},
		{name: "regular file", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o600, Nlink: 1}, want: false},
		{name: "hard linked socket", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | 0o755, Nlink: 2}, want: false},
		{name: "setgid bit", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | unix.S_ISGID | 0o755, Nlink: 1}, want: false},
		{name: "setuid bit", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | unix.S_ISUID | 0o755, Nlink: 1}, want: false},
		{name: "sticky bit", stat: unix.Stat_t{Uid: uid, Mode: unix.S_IFSOCK | unix.S_ISVTX | 0o755, Nlink: 1}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := staleSocketStat(tt.stat); got != tt.want {
				t.Fatalf("staleSocketStat = %v, want %v", got, tt.want)
			}
		})
	}
}

// listenUnnarrowedForTest binds an answering socket and widens it the way a crash
// between bind and chmod would leave it.
func listenUnnarrowedForTest(t *testing.T, root, name string) {
	t.Helper()
	path := filepath.Join(root, name)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err = os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestClientRefusesUnnarrowedSocket(t *testing.T) {
	root := receiptRoot(t)
	listenUnnarrowedForTest(t, root, "daemon.sock")
	d, err := NewLocalDaemon(nil, DaemonOptions{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := d.openRuntime(context.Background(), root, "status")
	if err == nil {
		_ = conn.Close()
		t.Fatal("client connected to a socket that is not 0600")
	}
	if !errors.Is(err, app.ErrUnsafeRuntime) {
		t.Fatal("unnarrowed socket reported as wrong failure", err)
	}
}

func TestReceiptNeverMatchesUnnarrowedSocket(t *testing.T) {
	root := receiptRoot(t)
	listenUnnarrowedForTest(t, root, "daemon.sock")
	var st unix.Stat_t
	if err := unix.Lstat(filepath.Join(root, "daemon.sock"), &st); err != nil {
		t.Fatal(err)
	}
	if endpointRecord("daemon.sock", "management", st).matches(st) {
		t.Fatal("receipt matched a socket that is not 0600")
	}
}

func TestMetadataInventoryAdmitsLeftoverUnnarrowedSocket(t *testing.T) {
	root := receiptRoot(t)
	listenUnnarrowedForTest(t, root, "daemon.sock")
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err = auditMetadataInventory(fd); err != nil {
		t.Fatal("leftover unnarrowed socket made the metadata inventory unreadable", err)
	}
}

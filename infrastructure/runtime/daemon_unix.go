//go:build darwin || linux

package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/xerrors"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

// Roots are lifetime claims, bounded to 32 even if an injected consumer ignores
// cancellation. The OS lock separately excludes other processes.
var daemonRoots = struct {
	sync.Mutex
	owned map[string]bool
}{owned: make(map[string]bool)}
var runtimeClientSlots = make(chan struct{}, MaxRuntimeConnections)

func claimDaemonRoot(witness string) (func(), error) {
	daemonRoots.Lock()
	defer daemonRoots.Unlock()
	if daemonRoots.owned[witness] || len(daemonRoots.owned) >= MaxRuntimeConnections {
		return nil, app.ErrRuntimeBusy
	}
	daemonRoots.owned[witness] = true
	return func() { daemonRoots.Lock(); delete(daemonRoots.owned, witness); daemonRoots.Unlock() }, nil
}
func validRuntimeRoot(root string) bool {
	return filepath.IsAbs(root) && filepath.Clean(root) == root && !strings.ContainsAny(root, "\x00\r\n") && len(filepath.Join(root, "observations.sock")) <= runtimeSocketPathLimit
}
func runtimeSocketStat(s unix.Stat_t) bool {
	return s.Uid == uint32(os.Geteuid()) && s.Mode&unix.S_IFMT == unix.S_IFSOCK && s.Mode&0777 == 0600 && s.Nlink == 1
}

// staleSocketStat admits a leftover socket for read-only inventory and reclaim.
// Besides the published 0600 mode it accepts the umask-derived permissions that
// bind leaves before chmod, so a crash between the two does not make the runtime
// permanently unstartable (a mode that denies the owner write access still fails
// the probe and stays refused). Ownership rests on the current UID, a single link and
// the verified private root, not on the permission bits; reclaim additionally
// needs the daemon lease and a refused probe. Clients still require 0600.
func staleSocketStat(s unix.Stat_t) bool {
	return s.Uid == uint32(os.Geteuid()) && s.Mode&unix.S_IFMT == unix.S_IFSOCK && s.Mode&^(unix.S_IFMT|0777) == 0 && s.Nlink == 1
}
func sameStaleSocket(a, b unix.Stat_t) bool {
	return staleSocketStat(a) && staleSocketStat(b) && sameSocketIdentity(a, b)
}
func sameSocket(a, b unix.Stat_t) bool {
	return runtimeSocketStat(a) && runtimeSocketStat(b) && sameSocketIdentity(a, b)
}

type daemonSocket struct {
	name, role string
	listener   *net.UnixListener
	stamp      unix.Stat_t
	slots      chan struct{}
}
type pendingObservation struct {
	selected *app.ObservationReceipt
	metadata app.ObservationMetadata
	bytes    int
	stamp    app.ObservationStamp
}
type daemonServer struct {
	history               *app.History
	historyHints          atomic.Uint64
	endpointMetadata      *RegistryStore
	previousEndpoints     *endpointReceipt
	staleEndpoints        map[string]unix.Stat_t
	daemon                *LocalDaemon
	ctx                   context.Context
	cancel                context.CancelFunc
	root, witness, epoch  string
	rootFD, leaseFD       int
	releaseClaim          func()
	leaseStamp            unix.Stat_t
	endpoints             []*daemonSocket
	connections           map[*net.UnixConn]struct{}
	connectionMu          sync.Mutex
	replyMu               sync.Mutex
	effectReplies         map[*net.UnixConn]chan struct{}
	effectAdmissionClosed bool
	network               sync.WaitGroup
	failure               chan error
	queueMu               sync.Mutex
	queue                 []pendingObservation
	queueBytes            int
	notify                chan struct{}
	workerDone            chan struct{}
	workerStarted         bool
	gate                  *app.ObservationGate
	powerDone             chan struct{}
	powerStarted          bool
	updateDone            chan struct{}
	updateStarted         bool
	degraded              atomic.Bool
	releaseOnce           sync.Once
	runtime               *app.Runtime
}

// Serve owns the two local endpoints. It starts no agent and performs no core-store I/O.
func (d *LocalDaemon) Serve(ctx context.Context, root string) error {
	if err := ctx.Err(); err != nil {
		return xerrors.Errorf("start local daemon: %w", err)
	}
	if !d.serving.CompareAndSwap(false, true) {
		return app.ErrRuntimeBusy
	}
	s, err := prepareDaemon(ctx, d, root)
	if err != nil {
		return err
	}
	defer s.shutdown()
	s.workerStarted = true
	go s.consume()
	s.powerStarted = true
	go s.watchContinuity()
	if s.runtime != nil {
		s.updateStarted = true
		go s.watchUpdateNotices()
	}
	for _, endpoint := range s.endpoints {
		s.network.Add(1)
		go s.accept(endpoint)
	}
	var confirmed <-chan struct{}
	if s.runtime != nil {
		accepted := make(chan struct{})
		confirmed = accepted
		go func() {
			if s.runtime.AwaitShutdownConfirmation(s.ctx) == nil {
				close(accepted)
			}
		}()
	}
	normalConfirmation := false
	select {
	case <-ctx.Done():
	case <-s.ctx.Done():
	case <-confirmed:
		normalConfirmation = true
	}
	if s.runtime != nil {
		s.runtime.DisableLaunches()
		// A caller/transport interruption is not permission to close active PTYs.
		// Keep owner/lease and surviving management endpoints until owned reconciliation.
		_ = s.runtime.AwaitIdle(context.Background())
		// OS logout/shutdown can interrupt this bounded best-effort publication.
		// Endpoints/lease remain until actual ownership has already joined.
		publishCtx, publishCancel := context.WithTimeout(context.Background(), 2*time.Second)
		publishErr := s.runtime.PublishCleanShutdown(publishCtx)
		publishCancel()
		if publishErr != nil && !errors.Is(publishErr, domain.ErrUnsupported) {
			return xerrors.Errorf("finish daemon lifecycle publication: %w", publishErr)
		}
	}
	if normalConfirmation {
		replyCtx, replyCancel := context.WithTimeout(context.Background(), s.daemon.options.IOTimeout)
		_ = s.awaitEffectReplies(replyCtx) // Best effort only; EOF/timeout remains unknown.
		replyCancel()
	}
	select {
	case err := <-s.failure:
		return err
	default:
		return nil
	}
}

// beforeEndpointPublication is a fault-injection seam for the window between binding
// both endpoints and publishing endpoints.json. It is always nil outside tests.
var beforeEndpointPublication func()

// betweenSocketBindAndChmod is a fault-injection seam for the window in which a
// freshly bound socket still has its umask-derived mode. Nil in production.
var betweenSocketBindAndChmod func(name string)

func prepareDaemon(parent context.Context, d *LocalDaemon, root string) (*daemonServer, error) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	s := &daemonServer{daemon: d, ctx: ctx, cancel: cancel, root: root, rootFD: -1, leaseFD: -1, connections: make(map[*net.UnixConn]struct{}), failure: make(chan error, 1), notify: make(chan struct{}, 1), workerDone: make(chan struct{})}
	complete := false
	defer func() {
		if !complete {
			s.shutdown()
		}
	}()
	if !validRuntimeRoot(root) {
		return nil, app.ErrUnsafeRuntime
	}
	fd, err := privateRuntimeDir(root, true)
	if err != nil {
		return nil, app.ErrUnsafeRuntime
	}
	s.rootFD = fd
	s.witness, err = directoryWitness(fd)
	if err != nil {
		return nil, app.ErrUnsafeRuntime
	}
	s.releaseClaim, err = claimDaemonRoot(s.witness)
	if err != nil {
		return nil, err
	}
	lock, err := openPrivateLock(fd, "daemon.lock")
	if err != nil {
		return nil, app.ErrUnsafeRuntime
	}
	s.leaseFD = lock
	var stat unix.Stat_t
	if unix.Fstat(lock, &stat) != nil || !privateRegular(stat) {
		return nil, app.ErrUnsafeRuntime
	}
	s.leaseStamp = stat
	if err = unix.Flock(lock, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, app.ErrRuntimeBusy
		}
		return nil, app.ErrUnsafeRuntime
	}
	if !s.leaseCurrent() {
		return nil, app.ErrUnsafeRuntime
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return nil, app.ErrDaemonUnavailable
	}
	s.epoch = hex.EncodeToString(random)
	if err = s.preflightEndpoints(parent); err != nil {
		return nil, err
	}
	if d.options.HistoryFactory != nil {
		s.history, err = d.options.HistoryFactory(parent, root)
		if err != nil {
			return nil, err
		}
		if s.history == nil {
			return nil, app.ErrRuntimeUnsupported
		}
	}
	for _, endpoint := range []struct {
		name, role string
		limit      int
	}{{"daemon.sock", "management", d.options.ManagementConnections}, {"observations.sock", "observations", d.options.ObservationConnections}} {
		if err = parent.Err(); err != nil {
			return nil, xerrors.Errorf("start local endpoints: %w", err)
		}
		owned, err := s.listen(parent, endpoint.name, endpoint.role, endpoint.limit)
		if err != nil {
			return nil, err
		}
		s.endpoints = append(s.endpoints, owned)
	}
	if beforeEndpointPublication != nil {
		beforeEndpointPublication()
	}
	if err = s.publishEndpointReceipt(parent); err != nil {
		return nil, err
	}
	if d.options.RuntimeFactory != nil {
		s.runtime, err = d.options.RuntimeFactory(parent, root, s.epoch)
		if err != nil {
			return nil, err
		}
		if s.runtime == nil {
			return nil, app.ErrRuntimeUnsupported
		}
	}
	s.gate, err = app.NewObservationGate(s.ctx, d.sampler, s.epoch)
	if err != nil {
		return nil, xerrors.Errorf("create daemon observation gate: %w", err)
	}
	s.powerDone = make(chan struct{})
	s.updateDone = make(chan struct{})
	complete = true
	return s, nil
}
func (s *daemonServer) listen(ctx context.Context, name, role string, limit int) (*daemonSocket, error) {
	if err := verifyRuntimeRoot(s.root, s.witness, s.rootFD); err != nil {
		return nil, app.ErrUnsafeRuntime
	}
	var existing unix.Stat_t
	err := unix.Fstatat(s.rootFD, name, &existing, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		if !staleSocketStat(existing) {
			return nil, app.ErrUnsafeRuntime
		}
		if err = s.reclaimEndpoint(ctx, name, existing); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return nil, app.ErrUnsafeRuntime
	} else if _, wasPresent := s.staleEndpoints[name]; wasPresent {
		return nil, app.ErrUnsafeRuntime
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(s.root, name), Net: "unix"})
	if err != nil {
		if errors.Is(err, unix.EADDRINUSE) || errors.Is(err, unix.EEXIST) {
			return nil, app.ErrRuntimeBusy
		}
		return nil, app.ErrDaemonUnavailable
	}
	listener.SetUnlinkOnClose(false)
	if betweenSocketBindAndChmod != nil {
		betweenSocketBindAndChmod(name)
	}
	endpoint := &daemonSocket{name: name, role: role, listener: listener, slots: make(chan struct{}, limit)}
	// Only a successfully observed socket in the pinned directory becomes owned.
	if unix.Fstatat(s.rootFD, name, &endpoint.stamp, unix.AT_SYMLINK_NOFOLLOW) != nil || endpoint.stamp.Mode&unix.S_IFMT != unix.S_IFSOCK || endpoint.stamp.Uid != uint32(os.Geteuid()) {
		_ = listener.Close()
		return nil, app.ErrUnsafeRuntime
	}
	if err = unix.Fchmodat(s.rootFD, name, 0600, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		_ = listener.Close()
		s.cleanupSocket(endpoint)
		return nil, app.ErrUnsafeRuntime
	}
	var current unix.Stat_t
	if unix.Fstatat(s.rootFD, name, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || current.Dev != endpoint.stamp.Dev || current.Ino != endpoint.stamp.Ino || !runtimeSocketStat(current) || verifyRuntimeRoot(s.root, s.witness, s.rootFD) != nil {
		_ = listener.Close()
		s.cleanupSocket(endpoint)
		return nil, app.ErrUnsafeRuntime
	}
	endpoint.stamp = current
	return endpoint, nil
}
func (s *daemonServer) cleanupSocket(endpoint *daemonSocket) {
	if s.rootFD < 0 || verifyRuntimeRoot(s.root, s.witness, s.rootFD) != nil {
		return
	}
	var current unix.Stat_t
	if unix.Fstatat(s.rootFD, endpoint.name, &current, unix.AT_SYMLINK_NOFOLLOW) == nil && current.Uid == uint32(os.Geteuid()) && current.Mode&unix.S_IFMT == unix.S_IFSOCK && sameSocketIdentity(current, endpoint.stamp) {
		_ = unix.Unlinkat(s.rootFD, endpoint.name, 0)
	}
}
func (s *daemonServer) release() {
	s.releaseOnce.Do(func() {
		if s.leaseFD >= 0 {
			_ = unix.Flock(s.leaseFD, unix.LOCK_UN)
			_ = unix.Close(s.leaseFD)
		}
		if s.rootFD >= 0 {
			_ = unix.Close(s.rootFD)
		}
		if s.releaseClaim != nil {
			s.releaseClaim()
		}
		s.daemon.serving.Store(false)
	})
}
func (s *daemonServer) shutdown() {
	s.cancel()
	if s.gate != nil {
		s.gate.Close() // Never joins an uninterruptible native read.
	}
	for _, endpoint := range s.endpoints {
		_ = endpoint.listener.Close()
	}
	s.connectionMu.Lock()
	for conn := range s.connections {
		_ = conn.Close()
	}
	s.connectionMu.Unlock()
	s.network.Wait()
	if s.powerStarted {
		<-s.powerDone // Watcher's gate wait is bounded/cancellable, not the OS call.
	}
	if s.updateStarted {
		<-s.updateDone // Actual lifecycle coordinators were already joined by AwaitIdle.
	}
	for _, endpoint := range s.endpoints {
		s.cleanupSocket(endpoint)
	}
	if !s.workerStarted {
		close(s.workerDone)
	}
	select {
	case <-s.workerDone:
		s.release()
	case <-time.After(OptionalRuntimeBudget):
		go func() { <-s.workerDone; s.release() }()
	}
}
func (s *daemonServer) accept(endpoint *daemonSocket) {
	defer s.network.Done()
	for {
		conn, err := endpoint.listener.AcceptUnix()
		if err != nil {
			if s.ctx.Err() == nil {
				select {
				case s.failure <- app.ErrDaemonUnavailable:
				default:
				}
				s.cancel()
			}
			return
		}
		// Authenticate before even an admission-error reply; a busy endpoint
		// must not become an unchecked peer path.
		if verifyRuntimePeer(conn) != nil {
			_ = conn.Close()
			continue
		}
		select {
		case endpoint.slots <- struct{}{}:
		default:
			_ = conn.SetWriteDeadline(time.Now().Add(s.daemon.options.IOTimeout))
			_ = writeRuntimeFrame(conn, runtimeResponse{Version: RuntimeProtocolVersion, Code: "busy", Role: endpoint.role})
			_ = conn.Close()
			continue
		}
		s.connectionMu.Lock()
		s.connections[conn] = struct{}{}
		s.connectionMu.Unlock()
		s.network.Add(1)
		go func() {
			defer s.network.Done()
			defer func() {
				<-endpoint.slots
				s.connectionMu.Lock()
				delete(s.connections, conn)
				s.connectionMu.Unlock()
				_ = conn.Close()
			}()
			s.handle(conn, endpoint)
		}()
	}
}
func (s *daemonServer) leaseCurrent() bool {
	var current unix.Stat_t
	return s.leaseFD >= 0 && unix.Fstatat(s.rootFD, "daemon.lock", &current, unix.AT_SYMLINK_NOFOLLOW) == nil && privateRegular(current) && current.Dev == s.leaseStamp.Dev && current.Ino == s.leaseStamp.Ino
}

func (s *daemonServer) endpointCurrent(endpoint *daemonSocket) bool {
	if !s.leaseCurrent() {
		return false
	}
	if verifyRuntimeRoot(s.root, s.witness, s.rootFD) != nil {
		return false
	}
	var current unix.Stat_t
	return unix.Fstatat(s.rootFD, endpoint.name, &current, unix.AT_SYMLINK_NOFOLLOW) == nil && sameSocket(current, endpoint.stamp)
}

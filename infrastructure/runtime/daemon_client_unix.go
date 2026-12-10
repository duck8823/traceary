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
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/xerrors"

	app "github.com/duck8823/traceary/application/runtime"
)

type runtimeCallResult struct {
	reply runtimeResponse
	err   error
}

// Status queries readiness only. It never creates a directory or starts a daemon.
func (d *LocalDaemon) Status(ctx context.Context, root string) (app.DaemonStatus, error) {
	reply, _, err := d.exchange(ctx, root, runtimeRequest{Operation: "status"}, OptionalRuntimeBudget)
	if err != nil {
		return app.DaemonStatus{}, err
	}
	if reply.Lifecycle != nil || reply.Resume != nil || reply.History != nil || reply.HistoryHint != nil || reply.Control != nil || reply.Output != nil || reply.Code != "ok" || reply.Status == nil || reply.Role != "" || reply.Run != nil || reply.Page != nil {
		return app.DaemonStatus{}, app.ErrRuntimeProtocol
	}
	return decodeRuntimeStatus(reply)
}

// Observe acknowledges transport queue admission only, never native-state acceptance.
func (d *LocalDaemon) Observe(ctx context.Context, root string, metadata app.ObservationMetadata) error {
	bounded, cancel := context.WithTimeout(ctx, OptionalRuntimeBudget)
	defer cancel()
	if !validObservation(metadata) {
		return app.ErrRuntimeProtocol
	}
	reply, _, err := d.exchange(bounded, root, runtimeRequest{Operation: "observe", Observation: recordObservation(metadata)}, OptionalRuntimeBudget)
	if err != nil {
		return err
	}
	if reply.Code != "queued" || !reply.acknowledgmentOnly() {
		return app.ErrRuntimeProtocol
	}
	return nil
}
func (d *LocalDaemon) exchange(parent context.Context, root string, request runtimeRequest, budget time.Duration) (runtimeResponse, bool, error) {
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return runtimeResponse{}, false, xerrors.Errorf("local runtime call: %w", err)
	}
	select {
	case runtimeClientSlots <- struct{}{}:
	default:
		return runtimeResponse{}, false, app.ErrRuntimeBusy
	}
	result := make(chan runtimeCallResult, 1)
	var phase atomic.Int32
	go func() {
		defer func() { <-runtimeClientSlots }()
		reply, err := d.performExchange(ctx, root, request, &phase)
		result <- runtimeCallResult{reply, err}
	}()
	select {
	case <-ctx.Done():
		phase.CompareAndSwap(0, 2)
		return runtimeResponse{}, phase.Load() == 1, xerrors.Errorf("local runtime call: %w", ctx.Err())
	case value := <-result:
		return value.reply, phase.Load() == 1, value.err
	}
}
func (d *LocalDaemon) openRuntime(ctx context.Context, root, operation string) (*net.UnixConn, string, error) {
	if !validRuntimeRoot(root) {
		return nil, "", app.ErrUnsafeRuntime
	}
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return nil, "", app.ErrDaemonUnavailable
	}
	rootFD, err := privateRuntimeDir(root, false)
	if err != nil {
		return nil, "", app.ErrUnsafeRuntime
	}
	defer func() { _ = unix.Close(rootFD) }()
	witness, err := directoryWitness(rootFD)
	if err != nil {
		return nil, "", app.ErrUnsafeRuntime
	}
	name, role := "daemon.sock", "management"
	if operation == "observe" || operation == "history_hint" || operation == selectedObservationOperation {
		name, role = "observations.sock", "observations"
	}
	var before unix.Stat_t
	err = unix.Fstatat(rootFD, name, &before, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil, "", app.ErrDaemonUnavailable
	}
	if err != nil || !runtimeSocketStat(before) {
		return nil, "", app.ErrUnsafeRuntime
	}
	if err = ctx.Err(); err != nil {
		return nil, "", xerrors.Errorf("inspect local endpoint: %w", err)
	}
	connection, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(root, name))
	if err != nil {
		return nil, "", app.ErrDaemonUnavailable
	}
	conn, ok := connection.(*net.UnixConn)
	if !ok {
		_ = connection.Close()
		return nil, "", app.ErrUnsafeRuntime
	}
	success := false
	defer func() {
		if !success {
			_ = conn.Close()
		}
	}()
	deadline, ok := ctx.Deadline()
	if !ok || conn.SetDeadline(deadline) != nil {
		return nil, "", app.ErrDaemonUnavailable
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var after unix.Stat_t
	if verifyRuntimePeer(conn) != nil || verifyRuntimeRoot(root, witness, rootFD) != nil || unix.Fstatat(rootFD, name, &after, unix.AT_SYMLINK_NOFOLLOW) != nil || !sameSocket(before, after) {
		return nil, "", app.ErrUnsafeRuntime
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return nil, "", app.ErrDaemonUnavailable
	}
	id := hex.EncodeToString(random)
	if err = writeRuntimeFrame(conn, runtimeRequest{Version: RuntimeProtocolVersion, ID: id, Operation: "hello", Role: role}); err != nil {
		return nil, "", app.ErrDaemonUnavailable
	}
	hello, err := readRuntimeResponse(conn, id)
	if err != nil {
		return nil, "", err
	}
	if hello.Lifecycle != nil || hello.Resume != nil || hello.History != nil || hello.HistoryHint != nil || hello.Control != nil || hello.Output != nil || hello.Code != "ok" || hello.Role != role || hello.Status != nil || hello.Run != nil || hello.Page != nil {
		return nil, "", app.ErrRuntimeProtocol
	}
	success = true
	return conn, id, nil
}
func (d *LocalDaemon) performExchange(ctx context.Context, root string, request runtimeRequest, phase *atomic.Int32) (runtimeResponse, error) {
	conn, id, err := d.openRuntime(ctx, root, request.Operation)
	if err != nil {
		return runtimeResponse{}, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	id += "-request"
	request.Version = RuntimeProtocolVersion
	request.ID = id
	if err = ctx.Err(); err != nil {
		return runtimeResponse{}, xerrors.Errorf("check management send budget: %w", err)
	}
	if !phase.CompareAndSwap(0, 1) {
		return runtimeResponse{}, context.Canceled
	}
	if err = writeRuntimeFrame(conn, request); err != nil {
		return runtimeResponse{}, app.ErrDaemonUnavailable
	}
	return readRuntimeResponse(conn, id)
}
func decodeRuntimeStatus(reply runtimeResponse) (app.DaemonStatus, error) {
	v := reply.Status
	if v.Version != RuntimeProtocolVersion || len(v.Epoch) != 32 || (v.State != "listening" && v.State != "draining") || len(v.Capabilities) < 1 || len(v.Capabilities) > 16 {
		return app.DaemonStatus{}, app.ErrRuntimeProtocol
	}
	if _, err := hex.DecodeString(v.Epoch); err != nil {
		return app.DaemonStatus{}, app.ErrRuntimeProtocol
	}
	for _, capability := range v.Capabilities {
		if !boundedRuntimeID(capability, false) {
			return app.DaemonStatus{}, app.ErrRuntimeProtocol
		}
	}
	switch v.ObservationDelivery {
	case "unavailable", "configured", "degraded":
	default:
		return app.DaemonStatus{}, app.ErrRuntimeProtocol
	}
	return app.DaemonStatus{ProtocolVersion: v.Version, Epoch: v.Epoch, State: v.State, Capabilities: append([]string(nil), v.Capabilities...), ObservationDelivery: v.ObservationDelivery}, nil
}
func readRuntimeResponse(conn *net.UnixConn, id string) (runtimeResponse, error) {
	data, err := readRuntimeFrame(conn)
	if err != nil {
		return runtimeResponse{}, app.ErrDaemonUnavailable
	}
	var reply runtimeResponse
	if err = decodeRuntimeJSON(data, &reply); err != nil {
		return runtimeResponse{}, err
	}
	if reply.Code == "busy" && reply.ID == "" {
		return runtimeResponse{}, app.ErrRuntimeBusy
	}
	if reply.ID != id {
		return runtimeResponse{}, app.ErrRuntimeProtocol
	}
	if reply.Code != "ok" && reply.Code != "queued" {
		return reply, responseError(reply.Code)
	}
	return reply, nil
}

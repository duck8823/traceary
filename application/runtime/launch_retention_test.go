package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

func awaitIdle(t *testing.T, service *app.Runtime) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.AwaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeSettledLaunchesReleaseTheirRequestSlot(t *testing.T) {
	t.Run("more sequential settled launches than the request ledger bound succeed", func(t *testing.T) {
		service, req, factory, _ := runtimeFixture(t, false)
		factory.child.finish()
		total := domain.MaxLaunchRequests + 8
		for i := range total {
			req.RequestID = fmt.Sprintf("sequential-%d", i)
			if _, err := service.Launch(context.Background(), req); err != nil {
				t.Fatalf("launch %d: %v", i, err)
			}
			awaitIdle(t, service)
		}
		if got := factory.calls.Load(); got != int32(total) {
			t.Fatalf("calls = %d, want %d", got, total)
		}
	})
	t.Run("a duplicate of a released request id is answered without a second spawn", func(t *testing.T) {
		service, req, factory, _ := runtimeFixture(t, false)
		first, err := service.Launch(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		again, err := service.Launch(context.Background(), req)
		if err != nil || again.Identity != first.Identity || factory.calls.Load() != 1 {
			t.Fatalf("live duplicate was not deduplicated: %v", err)
		}
		factory.child.finish()
		awaitIdle(t, service)
		// A client that lost the transport retries with the echoed request ID.
		retried, err := service.Launch(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if retried.Identity != first.Identity || factory.calls.Load() != 1 {
			t.Fatalf("released request id spawned again: calls=%d", factory.calls.Load())
		}
		if retried.State != domain.RunExited || retried.ExitCode != 7 {
			t.Fatalf("duplicate answer is not the settled outcome: %+v", retried)
		}
		changed := req
		changed.Profile = "other-fixture"
		if _, err := service.Launch(context.Background(), changed); !errors.Is(err, domain.ErrChanged) {
			t.Fatalf("reused released request id with another binding: %v", err)
		}
		if factory.calls.Load() != 1 {
			t.Fatal("changed duplicate spawned")
		}
	})
	t.Run("an uncertain launch keeps its ticket and is never replayed", func(t *testing.T) {
		service, req, factory, _ := runtimeFixture(t, true)
		if _, err := service.Launch(context.Background(), req); !errors.Is(err, app.ErrLaunchUnknown) {
			t.Fatalf("uncertain launch: %v", err)
		}
		factory.child.finish()
		awaitIdle(t, service)
		if _, err := service.Launch(context.Background(), req); !errors.Is(err, app.ErrLaunchUnknown) {
			t.Fatalf("uncertain replay: %v", err)
		}
		if factory.calls.Load() != 1 {
			t.Fatal("uncertain request was replayed")
		}
	})
}

// perLaunchFactory gives every Start its own child so one run can stay live
// while others settle.
type perLaunchFactory struct {
	mu       sync.Mutex
	calls    int
	children []*fakeChild
}

func (f *perLaunchFactory) Start(context.Context, domain.LaunchDescriptor) (app.OwnedChild, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	child := &fakeChild{exited: make(chan struct{})}
	f.children = append(f.children, child)
	return child, nil
}

func (f *perLaunchFactory) last() *fakeChild {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.children[len(f.children)-1]
}

func TestRuntimeSettledOwnedRunsStayBoundedInMemory(t *testing.T) {
	_, req, _, registry := runtimeFixture(t, false)
	profile, err := domain.HostProfileFrom(domain.HostProfileState{ID: "codex-fixture", Host: "codex", Executable: "/owned/agent", ExecutableWitness: "fixture", Version: "fixture 1"})
	if err != nil {
		t.Fatal(err)
	}
	factory := &perLaunchFactory{}
	service, err := app.NewRuntime(registry, launchProfiles{profile}, factory, &launchJournal{}, req.Epoch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		factory.mu.Lock()
		defer factory.mu.Unlock()
		for _, child := range factory.children {
			child.finish()
		}
	})

	req.RequestID = "live"
	live, err := service.Launch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	total := domain.MaxRetainedSettledRuns + 16
	settled := make([]domain.RunSnapshot, 0, total)
	for i := range total {
		req.RequestID = fmt.Sprintf("settled-%d", i)
		run, err := service.Launch(context.Background(), req)
		if err != nil {
			t.Fatalf("launch %d: %v", i, err)
		}
		settled = append(settled, run)
		factory.last().finish()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		exited, err := service.AwaitExit(ctx, run.Identity)
		cancel()
		if err != nil || exited.State != domain.RunExited {
			t.Fatalf("launch %d did not settle: %v", i, err)
		}
	}
	runs := service.List()
	if len(runs) > domain.MaxRetainedSettledRuns+1 {
		t.Fatalf("retained runs = %d, want <= %d", len(runs), domain.MaxRetainedSettledRuns+1)
	}
	if i := indexOfRun(runs, live.Identity); i < 0 || runs[i].State != domain.RunLive {
		t.Fatal("a live run was evicted")
	}
	if indexOfRun(runs, settled[total-1].Identity) < 0 {
		t.Fatal("the newest settled run was evicted")
	}
	oldest := settled[0]
	if indexOfRun(runs, oldest.Identity) >= 0 {
		t.Fatal("the oldest settled run was not evicted")
	}
	selection := func(s domain.RunSnapshot) app.OutputSelection {
		return app.OutputSelection{Identity: s.Identity, Worktree: s.Target.Worktree().ID(), Profile: s.Profile.ID()}
	}
	if _, err := service.Attach(selection(oldest), 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("attach to an evicted run: %v", err)
	}
	if _, err := service.Attach(selection(settled[total-1]), 0); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("attach to a retained settled run: %v", err)
	}
	// The released request ID still deduplicates from its small tombstone.
	req.RequestID = "settled-0"
	again, err := service.Launch(context.Background(), req)
	if err != nil || again.Identity != oldest.Identity {
		t.Fatalf("duplicate of an evicted run: %v", err)
	}
	factory.mu.Lock()
	calls := factory.calls
	factory.mu.Unlock()
	if calls != total+1 {
		t.Fatalf("calls = %d, want %d", calls, total+1)
	}
}

func indexOfRun(runs []domain.RunSnapshot, id domain.LaunchIdentity) int {
	for i, run := range runs {
		if run.Identity == id {
			return i
		}
	}
	return -1
}

// busyFirstFactory gives the first launch a control child whose effect blocks
// until released, and every later launch an independent plain child.
type busyFirstFactory struct {
	perLaunchFactory
	first *controlChild
}

func (f *busyFirstFactory) Start(ctx context.Context, d domain.LaunchDescriptor) (app.OwnedChild, error) {
	f.mu.Lock()
	first := f.calls == 0
	f.mu.Unlock()
	if !first {
		return f.perLaunchFactory.Start(ctx, d)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.children = append(f.children, f.first.fakeChild)
	return f.first, nil
}

func TestRuntimeSettledEvictionSkipsARunWithAnInFlightControl(t *testing.T) {
	_, req, _, registry := runtimeFixture(t, false)
	profile, err := domain.HostProfileFrom(domain.HostProfileState{ID: "codex-fixture", Host: "codex", Executable: "/owned/agent", ExecutableWitness: "fixture", Version: "fixture 1"})
	if err != nil {
		t.Fatal(err)
	}
	busy := &controlChild{fakeChild: &fakeChild{exited: make(chan struct{})}, entered: make(chan struct{}), release: make(chan struct{}), result: app.ControlEffect{Outcome: domain.ControlDelivered, WrittenBytes: 1}}
	factory := &busyFirstFactory{first: busy}
	service, err := app.NewRuntime(registry, launchProfiles{profile}, factory, &controlJournal{launchJournal: &launchJournal{}}, req.Epoch)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released {
			close(busy.release)
		}
		factory.mu.Lock()
		defer factory.mu.Unlock()
		for _, child := range factory.children {
			child.finish()
		}
	})

	req.RequestID = "busy"
	run, err := service.Launch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	selection := app.OutputSelection{Identity: run.Identity, Worktree: run.Target.Worktree().ID(), Profile: run.Profile.ID()}
	intent, err := domain.ControlIntentFrom(domain.ControlIntentState{RequestID: "in-flight", Kind: domain.ControlInput, ManualTerminal: true, InputBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	controlDone := make(chan error, 1)
	go func() {
		_, err := service.Control(context.Background(), app.ControlRequest{Selection: selection, Intent: intent, Data: []byte("x")})
		controlDone <- err
	}()
	select {
	case <-busy.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("control effect never started")
	}
	// The run settles while its control coordinator is still in flight.
	busy.finish()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	exited, err := service.AwaitExit(ctx, run.Identity)
	cancel()
	if err != nil || exited.State != domain.RunExited {
		t.Fatalf("busy run did not settle: %v", err)
	}
	// Push the busy run, the oldest settled one, well past the retention bound.
	for i := range domain.MaxRetainedSettledRuns + 8 {
		req.RequestID = fmt.Sprintf("settled-%d", i)
		next, err := service.Launch(context.Background(), req)
		if err != nil {
			t.Fatalf("launch %d: %v", i, err)
		}
		factory.last().finish()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err = service.AwaitExit(ctx, next.Identity)
		cancel()
		if err != nil {
			t.Fatalf("launch %d did not settle: %v", i, err)
		}
	}
	if indexOfRun(service.List(), run.Identity) < 0 {
		t.Fatal("a run with an in-flight control was evicted")
	}
	if _, err := service.Receipt(selection, "in-flight"); err != nil {
		t.Fatalf("receipt of the in-flight control: %v", err)
	}
	close(busy.release)
	released = true
	select {
	case <-controlDone:
	case <-time.After(5 * time.Second):
		t.Fatal("released control never completed")
	}
}

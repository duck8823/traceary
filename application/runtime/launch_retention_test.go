package runtime_test

import (
	"context"
	"errors"
	"fmt"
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
	t.Run("a live run keeps deduplicating and a settled request id is released", func(t *testing.T) {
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
		fresh, err := service.Launch(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if fresh.Identity == first.Identity || factory.calls.Load() != 2 {
			t.Fatal("settled request slot was not released")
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

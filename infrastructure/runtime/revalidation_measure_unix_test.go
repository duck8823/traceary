//go:build darwin || linux

package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

func revalidationTarget(t testing.TB) (*app.Registry, domain.Target) {
	t.Helper()
	ctx := context.Background()
	root, repo, db := fixture(t)
	s, _ := service(t, root)
	p, err := s.RegisterProject(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.RegisterWorktree(ctx, p.ID(), repo, db)
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.Resolve(ctx, w.ID(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	return s, target
}

// BenchmarkRegistryRevalidate measures one physical revalidation of a real Git
// worktree target through the production registry store and resolver.
func BenchmarkRegistryRevalidate(b *testing.B) {
	s, target := revalidationTarget(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.Revalidate(ctx, target, "codex"); err != nil {
			b.Fatal(err)
		}
	}
}

// TestRevalidationBurstMeasurement reports per-item revalidation latency and
// daemon queue drops for a burst of selected observations. It is opt-in
// (TRACEARY_RUNTIME_MEASURE=1) because it measures wall-clock behavior.
func TestRevalidationBurstMeasurement(t *testing.T) {
	if os.Getenv("TRACEARY_RUNTIME_MEASURE") != "1" {
		t.Skip("set TRACEARY_RUNTIME_MEASURE=1 to measure revalidation burst cost")
	}
	burst := 2000
	if v, err := strconv.Atoi(os.Getenv("TRACEARY_RUNTIME_MEASURE_N")); err == nil && v > 0 {
		burst = v
	}
	ctx := context.Background()

	s, target := revalidationTarget(t)
	const direct = 200
	latencies := make([]time.Duration, 0, direct)
	for i := 0; i < direct; i++ {
		started := time.Now()
		if err := s.Revalidate(ctx, target, "codex"); err != nil {
			t.Fatal(err)
		}
		latencies = append(latencies, time.Since(started))
	}
	slices.Sort(latencies)
	t.Logf("direct Revalidate n=%d p50=%s p99=%s max=%s", direct, latencies[direct/2], latencies[direct*99/100], latencies[direct-1])

	d, root, owner, run := selectedDaemonFixture(t)
	sample := selectedSample(t, run)
	observation := func(id string) app.SelectedObservation {
		state := sample.Metadata.Snapshot()
		state.EventID = id
		metadata, err := domain.DerivedObservationOf(state)
		if err != nil {
			t.Fatal(err)
		}
		o := sample
		o.Metadata = metadata
		return o
	}
	var accepted, busy atomic.Int64
	started := time.Now()
	var wg sync.WaitGroup
	const senders = 8
	for sender := 0; sender < senders; sender++ {
		wg.Add(1)
		go func(sender int) {
			defer wg.Done()
			for i := sender; i < burst; i += senders {
				err := d.ObserveSelected(ctx, root, observation(fmt.Sprintf("spool:burst-%d", i)))
				switch {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, app.ErrRuntimeBusy):
					busy.Add(1)
				default:
					t.Error(err)
					return
				}
			}
		}(sender)
	}
	wg.Wait()
	sent := time.Since(started)
	// The queue is FIFO with a single consumer: once a sentinel enqueued after
	// the burst is retained, every accepted burst item has been consumed.
	sentinel := observation("spool:burst-sentinel")
	for {
		err := d.ObserveSelected(ctx, root, sentinel)
		if err == nil {
			break
		}
		if !errors.Is(err, app.ErrRuntimeBusy) {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	deadline := time.Now().Add(5 * time.Minute)
	for {
		value, present, err := owner.LastObservation(sample.Selection)
		if err != nil {
			t.Fatal(err)
		}
		if present && value.Snapshot().EventID == "spool:burst-sentinel" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("burst did not drain")
		}
		time.Sleep(time.Millisecond)
	}
	drained := time.Since(started)
	n := accepted.Load() + 1
	t.Logf("daemon burst n=%d senders=%d accepted=%d busy(dropped)=%d send=%s drain=%s per-consumed=%s", burst, senders, accepted.Load(), busy.Load(), sent, drained, drained/time.Duration(n))
}

// BenchmarkRegistryLoad isolates the registry read/parse share of revalidation.
func BenchmarkRegistryLoad(b *testing.B) {
	ctx := context.Background()
	root, repo, db := fixture(b)
	s, store := service(b, root)
	p, err := s.RegisterProject(ctx, repo)
	if err != nil {
		b.Fatal(err)
	}
	if _, err = s.RegisterWorktree(ctx, p.ID(), repo, db); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err = store.Load(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

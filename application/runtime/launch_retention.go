package runtime

import domain "github.com/duck8823/traceary/domain/runtime"

// releasedLaunch is the small answer kept for a released launch request ID:
// the exact request and the final settled snapshot. It never holds the child,
// output ring or ticket of the run it names.
type releasedLaunch struct {
	request LaunchRequest
	result  domain.RunSnapshot
}

// releasedLaunches is a FIFO-bounded idempotency window over released launch
// request IDs. A duplicate inside the window is answered without spawning;
// beyond domain.MaxReleasedLaunchRequests the oldest ID is forgotten, which is
// the documented per-epoch idempotency window.
type releasedLaunches struct {
	byRequest map[string]releasedLaunch
	order     []string
}

func (r *releasedLaunches) lookup(requestID string) (releasedLaunch, bool) {
	tombstone, found := r.byRequest[requestID]
	return tombstone, found
}

func (r *releasedLaunches) add(request LaunchRequest, result domain.RunSnapshot) {
	if r.byRequest == nil {
		r.byRequest = make(map[string]releasedLaunch)
	}
	if _, found := r.byRequest[request.RequestID]; found {
		return
	}
	for len(r.order) >= domain.MaxReleasedLaunchRequests {
		delete(r.byRequest, r.order[0])
		r.order[0] = ""
		r.order = r.order[1:]
	}
	r.byRequest[request.RequestID] = releasedLaunch{request: request, result: result}
	r.order = append(r.order, request.RequestID)
}

// retainSettledRunLocked records a settled run whose exit was durably
// reconciled (it is called only from reconcile, after the journal save) and
// whose admitting tickets are already released, then evicts the oldest such runs beyond
// domain.MaxRetainedSettledRuns. Only runs in this queue are ever evicted, so
// live, unreconciled, publication-uncertain or still-ticketed runs never are.
// A run with an in-flight control coordinator is skipped until it finishes.
func (s *Runtime) retainSettledRunLocked(run *ownedRun) {
	s.settled = append(s.settled, run)
	excess := len(s.settled) - domain.MaxRetainedSettledRuns
	if excess <= 0 {
		return
	}
	kept := s.settled[:0]
	for _, candidate := range s.settled {
		if excess > 0 && s.evictSettledRunLocked(candidate) {
			excess--
			continue
		}
		kept = append(kept, candidate)
	}
	clear(s.settled[len(kept):])
	s.settled = kept
}

// evictSettledRunLocked drops the runtime's references to a settled run's child
// handle and output ring. Later Attach/Control/Receipt answer ErrNotFound and a
// projection reader observes a gap; durable records are unaffected.
func (s *Runtime) evictSettledRunLocked(run *ownedRun) bool {
	id := run.descriptor.Identity().Run
	if s.runs[id] != run {
		return true
	}
	if !run.descriptor.Snapshot().Settled() || run.waitErr != nil || run.controls != nil && run.controls.busy {
		return false
	}
	run.clearObservation()
	delete(s.runs, id)
	return true
}

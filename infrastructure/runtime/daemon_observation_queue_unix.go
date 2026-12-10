//go:build darwin || linux

package runtime

import (
	"context"
	"errors"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
)

func (s *daemonServer) enqueue(metadata app.ObservationMetadata, size int) bool {
	var stamp app.ObservationStamp
	if s.daemon.options.CausalReceiver != nil {
		var err error
		stamp, err = s.gate.Stamp(s.ctx) // Intake, before queue lock; NEVER dequeue.
		if err != nil {
			s.degraded.Store(true)
			return false
		}
	}
	return s.enqueueItem(pendingObservation{metadata: metadata, bytes: size, stamp: stamp})
}
func (s *daemonServer) enqueueItem(item pendingObservation) bool {
	size := item.bytes
	s.queueMu.Lock()
	if s.ctx.Err() != nil || len(s.queue) >= s.daemon.options.ObservationFrames || size > s.daemon.options.ObservationBytes-s.queueBytes {
		s.queueMu.Unlock()
		s.degraded.Store(true)
		if s.gate != nil {
			s.gate.InvalidateGap() // No queue/gate lock nesting.
		}
		return false
	}
	s.queue = append(s.queue, item)
	s.queueBytes += size
	s.queueMu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
	return true
}
func (s *daemonServer) consume() {
	defer close(s.workerDone)
	defer func() { s.queueMu.Lock(); clear(s.queue); s.queue = nil; s.queueBytes = 0; s.queueMu.Unlock() }()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.notify:
		}
		for {
			s.queueMu.Lock()
			if len(s.queue) == 0 {
				s.queueMu.Unlock()
				break
			}
			item := s.queue[0]
			copy(s.queue, s.queue[1:])
			s.queue[len(s.queue)-1] = pendingObservation{}
			s.queue = s.queue[:len(s.queue)-1]
			s.queueBytes -= item.bytes
			s.queueMu.Unlock()
			if s.ctx.Err() != nil {
				return
			}
			if item.selected != nil {
				if s.runtime == nil {
					s.degraded.Store(true)
					continue
				}
				ctx, cancel := context.WithTimeout(s.ctx, ManagementRuntimeBudget)
				err := s.runtime.ConsumeObservation(ctx, *item.selected)
				cancel()
				if err != nil {
					s.degraded.Store(true)
				}
			} else if s.daemon.options.CausalReceiver != nil {
				if item.stamp.Context().Err() != nil {
					s.degraded.Store(true)
					continue // Old queued evidence cannot acquire a new intake stamp.
				}
				if s.daemon.options.CausalReceiver.ConsumeCausalObservation(item.stamp.Context(), item.metadata, item.stamp) != nil {
					s.degraded.Store(true)
					s.gate.InvalidateGap()
				}
			} else if s.daemon.receiver != nil {
				if s.daemon.receiver.ConsumeObservation(s.ctx, item.metadata) != nil {
					s.degraded.Store(true)
				}
			}
		}
	}
}

func (s *daemonServer) watchContinuity() {
	defer close(s.powerDone)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if _, err := s.gate.Stamp(s.ctx); err != nil && s.ctx.Err() == nil && s.daemon.options.CausalReceiver != nil {
			s.degraded.Store(true)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Metadata publication has its OWN loop: even a slow journal cannot stall the
// native power watcher. This publishes a private notice, not OS/human delivery.
func (s *daemonServer) watchUpdateNotices() {
	defer close(s.updateDone)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := s.runtime.PublishDueUpdateNotice(s.ctx); errors.Is(err, domain.ErrUnsupported) {
			return // Legacy/custom factories are not silently lifecycle-enrolled.
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

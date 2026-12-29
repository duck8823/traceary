package types

import (
	"context"
	"time"

	domtypes "github.com/duck8823/traceary/domain/types"
)

type occurredAtContextKey struct{}

// WithOccurredAt records when a delivery that is being processed later actually
// happened. Usecases stamp the facts they write with this time instead of the
// processing time. A zero time leaves ctx unchanged.
func WithOccurredAt(ctx context.Context, occurredAt time.Time) context.Context {
	if occurredAt.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, occurredAtContextKey{}, occurredAt)
}

// OccurrenceClock returns the clock for facts written under ctx: the time set by
// WithOccurredAt, or the system time when there is none. A time in the future
// comes from a skewed host clock and is replaced by the system time.
func OccurrenceClock(ctx context.Context) domtypes.Clock {
	occurredAt, _ := ctx.Value(occurredAtContextKey{}).(time.Time)
	return occurrenceClock{occurredAt: occurredAt}
}

type occurrenceClock struct{ occurredAt time.Time }

func (c occurrenceClock) Now() time.Time {
	now := time.Now()
	if c.occurredAt.IsZero() || c.occurredAt.After(now) {
		return now
	}
	return c.occurredAt
}

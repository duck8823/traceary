package application

import domain "github.com/duck8823/traceary/domain/runtime"

// MaxObservationClaimPayloadBytes bounds optional hook-claim parsing for every
// host; it never bounds primary capture.
const MaxObservationClaimPayloadBytes = 1 << 20

// ObservationClaimInput borrows an already acquired primary hook payload.
// SourceVersion and ExpectedBoundary select a host contract format; neither
// proves the installed source, the binding, nor current interaction.
type ObservationClaimInput struct {
	SourceVersion    string
	ExpectedBoundary domain.ObservationKind
	Payload          string
}

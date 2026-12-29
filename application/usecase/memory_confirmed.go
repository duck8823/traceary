package usecase

import (
	"context"

	"golang.org/x/xerrors"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/model"
	domtypes "github.com/duck8823/traceary/domain/types"
)

// confirmedMemoryLookupLimit bounds the text matches compared for reuse.
const confirmedMemoryLookupLimit = 100

func (u *memoryUsecase) RememberConfirmed(
	ctx context.Context,
	memoryType domtypes.MemoryType,
	scope domtypes.MemoryScope,
	fact string,
	evidenceRefs []domtypes.EvidenceRef,
	artifactRefs []domtypes.ArtifactRef,
) (apptypes.MemoryDetails, error) {
	if u.memoryQuery == nil {
		return apptypes.MemoryDetails{}, xerrors.Errorf("memory query service is not configured")
	}
	if err := u.requireConfirmingUser(ctx, evidenceRefs); err != nil {
		return apptypes.MemoryDetails{}, err
	}
	resolvedScope, err := resolveRequiredMemoryScope(scope)
	if err != nil {
		return apptypes.MemoryDetails{}, err
	}
	// Stored facts are sanitized, so compare the sanitized text.
	sanitizedFact, _, _, err := u.sanitizeMemoryPayload(fact, evidenceRefs, artifactRefs)
	if err != nil {
		return apptypes.MemoryDetails{}, err
	}

	verified := domtypes.Some(domtypes.ConfidenceVerified)
	accepted, err := u.findSameFact(ctx, resolvedScope, sanitizedFact, domtypes.MemoryStatusAccepted)
	if err != nil {
		return apptypes.MemoryDetails{}, err
	}
	if memoryID, ok := accepted.Value(); ok {
		return u.Show(ctx, memoryID)
	}
	candidate, err := u.findSameFact(ctx, resolvedScope, sanitizedFact, domtypes.MemoryStatusCandidate)
	if err != nil {
		return apptypes.MemoryDetails{}, err
	}
	if memoryID, ok := candidate.Value(); ok {
		if _, err := u.AttachCandidateRefs(ctx, memoryID, evidenceRefs, artifactRefs); err != nil {
			return apptypes.MemoryDetails{}, err
		}
		return u.Accept(ctx, memoryID, verified)
	}
	return u.Remember(ctx, memoryType, resolvedScope, fact, verified,
		domtypes.MemorySourceRememberIntent, evidenceRefs, artifactRefs)
}

// requireConfirmingUser rejects a confirmation no user can have given.
func (u *memoryUsecase) requireConfirmingUser(ctx context.Context, evidenceRefs []domtypes.EvidenceRef) error {
	sessions := 0
	for _, ref := range evidenceRefs {
		if ref.Kind() != domtypes.EvidenceRefKindSession {
			continue
		}
		sessions++
		hasUser, err := u.audience.HasUser(ctx, domtypes.SessionID(ref.Value()))
		if err != nil {
			return xerrors.Errorf("failed to check the confirming session: %w", err)
		}
		if !hasUser {
			return xerrors.Errorf("session %s is not a recorded session with a user who can confirm; propose a candidate instead", ref.Value())
		}
	}
	if sessions == 0 {
		return xerrors.Errorf("a user-confirmed memory requires a session evidence ref")
	}
	return nil
}

func (u *memoryUsecase) findSameFact(
	ctx context.Context,
	scope domtypes.MemoryScope,
	fact string,
	status domtypes.MemoryStatus,
) (domtypes.Optional[domtypes.MemoryID], error) {
	key := model.AskedFactKey(fact)
	summaries, err := u.memoryQuery.Search(ctx, apptypes.NewMemorySearchCriteriaBuilder(confirmedMemoryLookupLimit).
		Query(key).Scope(scope).Status(status).Build())
	if err != nil {
		return domtypes.None[domtypes.MemoryID](), xerrors.Errorf("failed to look for the same memory: %w", err)
	}
	for _, summary := range summaries {
		// Lists leave out hidden rows, so accepting one would lose the fact.
		if summary.Source() == domtypes.MemorySourceExtractedHidden {
			continue
		}
		if model.AskedFactKey(summary.Fact()) == key {
			return domtypes.Some(summary.MemoryID()), nil
		}
	}
	return domtypes.None[domtypes.MemoryID](), nil
}

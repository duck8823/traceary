package usecase

import (
	"context"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// HostAttendance reports whether a user can answer in a session.
type HostAttendance interface {
	// IsUnattended is true only on a clear host signal; unknown is false.
	IsUnattended(ctx context.Context, sessionID types.SessionID) bool
}

// SessionAudience decides whether a user is there to answer a question or to
// have confirmed a fact (#2583).
type SessionAudience struct {
	sessionKind model.SessionKindRepository
	attendance  HostAttendance
}

// NewSessionAudience creates the check from the recorded session kind and the
// host signals.
func NewSessionAudience(sessionKind model.SessionKindRepository, attendance HostAttendance) SessionAudience {
	return SessionAudience{sessionKind: sessionKind, attendance: attendance}
}

// HasUser is false for an unrecorded session, a subagent and an unattended run.
func (a SessionAudience) HasUser(ctx context.Context, sessionID types.SessionID) (bool, error) {
	if a.sessionKind == nil || a.attendance == nil {
		return false, xerrors.Errorf("session audience is not configured")
	}
	isMain, err := a.sessionKind.IsMainSession(ctx, sessionID)
	if err != nil {
		return false, xerrors.Errorf("failed to classify session: %w", err)
	}
	if main, ok := isMain.Value(); !ok || !main {
		return false, nil
	}
	return !a.attendance.IsUnattended(ctx, sessionID), nil
}

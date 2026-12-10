// Package endedtogether is the window's service for the agent sessions that ended together,
// as a terminal quitting ends every session in it: which they are, setting them aside, and
// resuming the ones the user ticks in one click. It holds no logic of its own: the sessions'
// Together finds and dismisses them, and the launcher's ResumeMany resumes them, each as
// its own Resume would. It is a bound service of its own, so its calls load with the
// window's code for them alone, never with the window's first paint.
package endedtogether

import (
	"context"

	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// Sessions finds the sessions that ended together and sets them aside. *sessions.Together
// implements it.
type Sessions interface {
	// EndedTogether returns those of the newest burst that can still be resumed, the last
	// to end first, never nil.
	EndedTogether(ctx context.Context) ([]sessions.Session, error)

	// Dismiss sets them aside until a newer burst, by the newest end the window showed.
	Dismiss(ctx context.Context, endedAt string) error
}

// Resumer resumes sessions one at a time, each as its own Resume would. Core adapts the
// launcher's ResumeMany.
type Resumer interface {
	ResumeMany(ctx context.Context, ids []string) ([]launcher.ResumeOutcome, error)
}

// Service is the sessions that ended together as the window binds them.
type Service struct {
	sessions Sessions
	resumer  Resumer
}

// NewService returns the Service over its sessions and its resumer.
func NewService(s Sessions, r Resumer) *Service {
	return &Service{sessions: s, resumer: r}
}

// EndedTogether returns the sessions that ended together that can still be resumed, the last
// to end first: none, [] and never null, when none did.
func (s *Service) EndedTogether(ctx context.Context) ([]sessions.Session, error) {
	return s.sessions.EndedTogether(ctx)
}

// Dismiss sets the sessions that ended together aside, on the user's click, by the newest
// end the window showed (Session.EndedAt): only a newer burst shows again.
func (s *Service) Dismiss(ctx context.Context, endedAt string) error {
	return s.sessions.Dismiss(ctx, endedAt)
}

// ResumeMany resumes the sessions ids the user ticked, one at a time and in order, each as its
// own Resume would, and returns how each came out, one outcome per ID, never null. One that
// would need a confirmation is left for the user, never confirmed; canceling the call stops
// it before the next.
func (s *Service) ResumeMany(ctx context.Context, ids []string) ([]launcher.ResumeOutcome, error) {
	return s.resumer.ResumeMany(ctx, ids)
}

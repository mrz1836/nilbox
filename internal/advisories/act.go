package advisories

import (
	"context"
	"fmt"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Act runs the action the user asked for on an advisory. It reads the advisory first, as of
// now, and decides again: an action no longer offered, and an acceptance of a report that
// changed since the user saw it, send nothing. It returns what it came to, with the advisory
// as it stands after.
func (s *Service) Act(ctx context.Context, req ActRequest) (Result, error) {
	t, err := targetOf(req.Fork)
	if err != nil {
		return Result{}, err
	}

	if err = checkRequest(req); err != nil {
		return Result{}, err
	}

	ctx = github.WithPurpose(ctx, github.PurposeAdvisories)

	s.changing.Lock()
	defer s.changing.Unlock()

	k, err := s.store.load(ctx, t.fork)
	if err != nil {
		return Result{}, err
	}

	err = s.account.As(ctx, func(ctx context.Context, tok github.Token) error {
		if fetchErr := s.fetch(ctx, tok, t, &k); fetchErr != nil {
			return fetchErr
		}

		if checkErr := check(t, req, k); checkErr != nil {
			return checkErr
		}

		return s.send(ctx, tok, t, req, &k)
	})
	if err != nil {
		return Result{}, err
	}

	// GitHub made the change: a store that fails is no failure of it, and the next read
	// catches up.
	if keepErr := s.keep(ctx, &k); keepErr != nil {
		s.logger.WarnContext(ctx, "could not keep the advisory after a change", "error", keepErr)
	}

	s.events.Emit(event.AdvisoriesUpdated{})

	after, err := s.build(ctx, t, k)

	return Result{Message: message(t, req.Action), Advisory: after}, err
}

// checkRequest checks what the user had to say or tick for req, before GitHub is asked
// anything.
func checkRequest(req ActRequest) error {
	switch {
	case req.Action == ActionComment && !textutil.HasText(req.Body):
		return uierr.New("Write something first.", fmt.Errorf("%w: a comment needs text", ErrNotOffered))
	case req.Action == ActionPublish && !req.Understood:
		return uierr.New("Tick that you understand it can't be undone first.",
			fmt.Errorf("%w: publishing wasn't confirmed", ErrNotOffered))
	default:
		return nil
	}
}

// check decides req again on k, read just now.
func check(t target, req ActRequest, k kept) error {
	if !k.view.Known {
		return uierr.New(k.view.Problem, fmt.Errorf("%w: %s", ErrNotOffered, k.view.Problem))
	}

	offer, ok := Decide(factsOf(t, k, false)).offer(req.Action)
	if !ok {
		return uierr.New("That isn't something the app can do with this advisory.", fmt.Errorf("%w: %q", ErrNotOffered, req.Action))
	}

	if !offer.Enabled {
		return uierr.New(offer.Reason, fmt.Errorf("%w: %q: %s", ErrNotOffered, req.Action, offer.Reason))
	}

	// A comment stands on its own. Anything else goes by what the user read: they accept what
	// the report says, change the versions they saw, and publish the text they were shown.
	if req.Action == ActionComment {
		return nil
	}

	return changedSince(t, req.UpdatedAt, k.view.UpdatedAt)
}

// send sends the one write req asks for, and takes GitHub's answer into k.
func (s *Service) send(ctx context.Context, tok github.Token, t target, req ActRequest, k *kept) error {
	var (
		got *github.RepoAdvisory
		err error
	)

	switch req.Action {
	case ActionAccept:
		got, err = s.github.AcceptAdvisory(ctx, tok, t.ref)
	case ActionVersions:
		got, err = s.setVersions(ctx, tok, t, req)
	case ActionPublish:
		got, err = s.github.PublishAdvisory(ctx, tok, t.ref)
	case ActionComment, ActionNone:
		return s.comment(ctx, tok, t, req.Body, k)
	}

	if err != nil {
		return err
	}

	k.view.take(t, got)

	return nil
}

// comment posts body on the advisory t.
func (s *Service) comment(ctx context.Context, tok github.Token, t target, body string, k *kept) error {
	got, err := s.github.AddAdvisoryComment(ctx, tok, t.ref, body)
	if err != nil {
		return err
	}

	// The next read asks for the whole list, whose ETag the comment changed.
	k.view.Comments, k.view.CommentsTag = append(k.view.Comments, commentOf(*got)), ""

	return nil
}

// setVersions sets the versions req names. GitHub replaces an advisory's packages whole, so
// they are read again as they stand, with all GitHub keeps of each, and sent back with
// nothing but the versions changed, only while the advisory is still the one the user saw.
func (s *Service) setVersions(ctx context.Context, tok github.Token, t target, req ActRequest) (*github.RepoAdvisory, error) {
	now, err := s.github.FetchAdvisory(ctx, tok, t.ref, "")
	if err != nil {
		return nil, err
	}

	if err = changedSince(t, req.UpdatedAt, stamp(now.UpdatedAt)); err != nil {
		return nil, err
	}

	packages, err := withVersions(now.Packages, req.Packages)
	if err != nil {
		return nil, err
	}

	return s.github.SetAdvisoryPackages(ctx, tok, t.ref, packages)
}

// message says what an action did.
func message(t target, a Action) string {
	switch a {
	case ActionAccept:
		return "Accepted " + t.ref.String() + " as a draft"
	case ActionVersions:
		return "Set the versions of " + t.ref.String()
	case ActionPublish:
		return "Published " + t.ref.String()
	case ActionComment, ActionNone:
	}

	return "Commented on " + t.ref.String()
}

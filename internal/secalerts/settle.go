package secalerts

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/mrz1836/nilbox/internal/repo"
)

// What follows a fix's session, and the related pull requests a sweep finds, once a read
// has said what it says: a fix whose agent stopped working with no pull request known has
// its repository read once at once (settledFixes), and a related pull request the inbox
// doesn't hold is handed to the inbox to read once (unheldPulls), so one the user reviews or
// is assigned lands there with its card and chip without waiting for the inbox's next
// refresh.

// PullRef names one pull request: its repository and its number.
type PullRef struct {
	Repo   repo.Name
	Number int
}

// Inbox reads now the related pull requests a sweep found that the inbox doesn't hold, so
// one the user reviews or is assigned lands in the inbox at once; one that isn't the user's
// stays out, and its row carries its checks from the sweep's own read. Core adapts the
// inbox's read of GitHub.
type Inbox interface {
	ReadPulls(ctx context.Context, pulls []PullRef) error
}

// settledFixes returns the repositories to read once now, each for a Dependabot read, which
// asks the fixes' branches: those of the fixes whose agent session was at work
// (AgentSession.Active) when the sessions were last looked at and no longer is, gone idle,
// failed, or ended, while neither the inbox nor the last read holds the fix's pull request.
// A subset re-read of about a point finds the pull request the session just opened, rather
// than the next sweep. Each such change reads once: a fix whose read found none is read
// again only once a session of it is at work and settles again. The first look after a
// start reads nothing, since it can't tell a change.
func (s *Service) settledFixes(ctx context.Context) ([]rereadRepo, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if !s.switchedOn(ctx) {
		return nil, nil
	}

	rows, err := s.q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	f := noFacts(s.now())
	f.home, f.sessions = s.home, s.readSessions(ctx)
	f.addPulls(s.readPulls(ctx))

	s.mu.Lock()
	defer s.mu.Unlock()

	atWork := make(map[int64]bool, len(rows))
	byRepo := map[string]*rereadRepo{}

	for _, row := range rows {
		fix := decodeFix(row)
		atWork[fix.id] = slices.ContainsFunc(f.sessionsIn(fix), func(a AgentSession) bool { return a.Active })

		if atWork[fix.id] || !s.atWork[fix.id] || fix.worktree == "" {
			continue
		}

		if _, held := f.fixPull(fix); held {
			continue // the inbox or the last read holds its pull request already
		}

		byRepo[fix.repo.Key()] = &rereadRepo{repo: fix.repo, kinds: []Kind{KindDependabot}}
	}

	s.atWork = atWork

	return rereadsOf(byRepo), nil
}

// unheldPulls returns, among found, the related pull requests a sweep's reads just stored
// open newly or open again (tally.pulls: Dependabot's own for an alert, and a fix's), those
// the inbox doesn't hold and that weren't handed before in this run (asked), each once. One
// stored open before, by this run or an earlier one, is never among found, so a start hands
// the inbox nothing it had a chance to read already, and a pull request the inbox still
// doesn't hold after its read, as one that isn't the user's to review or be assigned, is
// never handed again while nothing changed. None while sample alerts stand in, nor without
// the inbox.
func (s *Service) unheldPulls(ctx context.Context, found []PullRef) []PullRef {
	if s.inbox == nil || s.sample || len(found) == 0 {
		return nil
	}

	open := make(map[pullKey]PullRef, len(found))
	for _, p := range found {
		open[keyOfPull(p.Repo, p.Number)] = p
	}

	held := map[pullKey]bool{}

	for _, p := range s.readPulls(ctx) {
		held[keyOfPull(p.Repo, p.Number)] = true
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var out []PullRef

	for _, k := range slices.SortedFunc(maps.Keys(open), comparePullKeys) {
		if held[k] || s.asked[k] {
			continue
		}

		s.asked[k] = true
		out = append(out, open[k])
	}

	return out
}

// readInbox hands pulls to the inbox to read now, logging a failure.
func (s *Service) readInbox(ctx context.Context, pulls []PullRef) {
	if s.inbox == nil || len(pulls) == 0 {
		return
	}

	if err := s.inbox.ReadPulls(ctx, pulls); err != nil && ctx.Err() == nil {
		s.logger.WarnContext(ctx, "the inbox couldn't read the pull requests the Security tab found", "pulls", len(pulls),
			"error", err)
	}
}

// comparePullKeys orders pull requests by repository, then by number.
func comparePullKeys(a, b pullKey) int {
	if a.repo != b.repo {
		if a.repo < b.repo {
			return -1
		}

		return 1
	}

	return a.number - b.number
}

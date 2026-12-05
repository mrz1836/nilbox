package fixes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Sessions reads the sessions a pass is followed through. The app adapts the sessions'
// ledger and service to it.
type Sessions interface {
	// Session returns the session with id as the app last saw it, and false once the ledger
	// no longer holds it.
	Session(ctx context.Context, id string) (Session, bool, error)

	// ResumedBy returns the ID of the newest session that resumed the one with id, and false
	// when none did.
	ResumedBy(ctx context.Context, id string) (string, bool, error)

	// LastWords returns what the session with id last said, in full, read from the agent's
	// own files on this Mac, and whether that is only part of it.
	LastWords(ctx context.Context, id string) (text string, partial bool, err error)
}

// Session is a session a pass is followed through, as the app last saw it.
type Session struct {
	// Working reports an agent working on a turn, and Ended one that quit.
	Working bool
	Ended   bool

	// LastMessage is the start of what it last said, as the sessions' watcher keeps it.
	LastMessage string
}

// Pulls reads what the inbox last stored of a pass's pull request. The app adapts the
// inbox's store to it.
type Pulls interface {
	// Head returns the pull request's head commit as the inbox last read it, or "" when it
	// doesn't hold it or hasn't read it.
	Head(ctx context.Context, itemID int64) (string, error)
}

// Git reads the commits in the folder a pass's session runs in. The app adapts gitread's
// allowlisted reads to it, so nothing here changes a clone.
type Git interface {
	// Head returns the commit checked out in dir.
	Head(ctx context.Context, dir string) (string, error)

	// IsAncestor reports whether oid is of, or an ancestor of it, in dir.
	IsAncestor(ctx context.Context, dir, oid, of string) (bool, error)
}

// GitHub tells a pass's pull request's author on GitHub: the only writes a pass makes. The
// app adapts the inbox's Actor, which gives every write the inbox's footing, the GitHub
// client, and the user's fix-started reply to it.
type GitHub interface {
	// Tell makes telling on the pull request with itemID, and reports what GitHub made of
	// it, even with an error: a step GitHub made stands. An error that trying again won't
	// change wraps ErrRefused.
	Tell(ctx context.Context, itemID int64, telling Telling) (Told, error)
}

// Config holds a Service's dependencies. Store, Sessions, Pulls, and Git are required;
// without GitHub, a pass tells no one.
type Config struct {
	Store    *Store
	Sessions Sessions
	Pulls    Pulls
	Git      Git
	GitHub   GitHub

	// Events hears an event.FixesUpdated whenever a pass starts or changes.
	Events event.Sink

	Clock  clock.Clock
	Logger *slog.Logger
}

// Service is the fix passes as the window binds them: Recent, and TellAuthor. A launch
// records each pass through Record, and the Follower follows them.
type Service struct {
	store    *Store
	sessions Sessions
	pulls    Pulls
	git      Git
	github   GitHub
	events   event.Sink
	clock    clock.Clock
	logger   *slog.Logger

	// mu guards wake, which wakes the Follower once there is one.
	mu   sync.Mutex
	wake func()

	// tellMu lets one telling run at a time, the Follower's or a click's, each deciding
	// from the pass as it stands once the one before is recorded, so no comment is posted
	// twice. It guards failures too.
	tellMu sync.Mutex

	// failures counts each pass's writes that failed in a row, by its session, for how long
	// the next try waits (retryWait); a write that succeeds, or that GitHub refused, which
	// waits for a click, clears it. It is kept in memory, so after a restart a pass's first
	// try waits RetryAfter again.
	failures map[string]int
}

// NewService returns the Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		store: cfg.Store, sessions: cfg.Sessions, pulls: cfg.Pulls, git: cfg.Git, github: cfg.GitHub,
		events: event.Or(cfg.Events), clock: clock.Or(cfg.Clock), logger: logging.Or(cfg.Logger),
		failures: map[string]int{},
	}
}

// Recent returns the passes the app still follows, and the others launched in the last
// week, newest first, never nil.
func (s *Service) Recent(ctx context.Context) ([]Pass, error) {
	records, err := s.store.recent(ctx, s.clock.Now().Add(-RecentWindow))
	if err != nil {
		return nil, err
	}

	out := make([]Pass, 0, len(records))
	for _, r := range records {
		out = append(out, r.pass())
	}

	return out, nil
}

// TellAuthor tells the author of the pull request of the pass whose launch started the
// session with sessionID on GitHub now, at the user's click: the comment, unless it settled,
// then, once the agent listed something to fix, the section in the description, each fixed
// issue ticked once the fixes are pushed. It is the window's Tell the author, and its Retry
// of a write that failed. It returns the pass as it stands after, with an error worded for
// the window when GitHub refused. From then on the follower keeps the section as a pass the
// launch told.
func (s *Service) TellAuthor(ctx context.Context, sessionID string) (Pass, error) {
	s.tellMu.Lock()
	defer s.tellMu.Unlock()

	p, err := s.store.get(ctx, sessionID)
	if err != nil {
		return Pass{}, err
	}

	if s.github == nil || !p.canTell() {
		return p.pass(), uierr.New("This fix pass can't tell the author now.", fmt.Errorf("%w: %s", ErrNotTellable, sessionID))
	}

	// An empty telling, nothing left to write, only clears the problem.
	err = s.tell(ctx, &p, p.clicked(), s.clock.Now())
	s.events.Emit(event.FixesUpdated{})
	s.woken() // the Follower takes it from here: a rewrite, or a retry, is its

	return p.pass(), err
}

// followTell makes the telling of the pass id's author due on its own (record.dueTell),
// once a telling before it, a click's, is recorded, with the session working or not. It
// returns how long until a telling is next due on its own, zero for none, and whether the
// pass changed.
func (s *Service) followTell(ctx context.Context, id string, working bool) (time.Duration, bool) {
	if s.github == nil {
		return 0, false
	}

	s.tellMu.Lock()
	defer s.tellMu.Unlock()

	p, err := s.store.get(ctx, id)
	if err != nil {
		s.logger.WarnContext(ctx, "could not read a fix pass to tell its author", "pass", id, "error", err)

		return 0, false
	}

	now := s.clock.Now()

	telling, wait, due := p.dueTell(working, now)
	if !due || wait > 0 {
		return wait, false
	}

	switch err = s.tell(ctx, &p, telling, now); {
	case errors.Is(err, ErrClosed):
		s.logger.DebugContext(ctx, "a fix pass's pull request is no longer open, so the pass closed", "pass", id)
	case err != nil:
		s.logger.InfoContext(ctx, "could not tell a fix pass's author", "pass", id, "error", err)
	}

	_, wait, due = p.dueTell(working, now)
	if !due {
		wait = 0
	}

	return wait, true
}

// tell makes telling of p's author through GitHub at now, and records what it left on p
// and in the store, even with an error (see record.applied): a failure is p's problem,
// tried again RetryAfter later, and longer after each failure in a row (retryWait), unless
// trying again won't change it (ErrRefused). A telling that found the pull request merged,
// closed, or gone (ErrClosed) leaves no problem: the pass is over, and closes. An empty
// telling writes nothing, and clears the problem. s.tellMu is held.
func (s *Service) tell(ctx context.Context, p *record, telling Telling, now time.Time) error {
	var (
		told Told
		err  error
	)

	if telling.Comment || telling.Section != "" {
		told, err = s.github.Tell(ctx, p.ItemID, telling)
	}

	o := outcome{told: told, at: now}
	if told.Section == SectionWritten {
		o.written = telling.Section
	}

	closed := errors.Is(err, ErrClosed)

	switch {
	case err == nil, errors.Is(err, ErrRefused):
		delete(s.failures, p.SessionID)
	default:
		o.retryAt = now.Add(s.retryWait(p.SessionID))
	}

	if err != nil && !closed {
		o.problem = uierr.Message(err)
	}

	if storeErr := s.store.told(ctx, p.SessionID, *p, o); storeErr != nil {
		err = errors.Join(err, storeErr)
	}

	*p = p.applied(o)

	if closed {
		if closeErr := s.store.close(ctx, p.SessionID, now); closeErr != nil {
			return errors.Join(err, closeErr)
		}

		p.ClosedAt = now
	}

	return err
}

// retryWait counts one more failure in a row of the writes of the pass with id, and returns
// how long until it is tried again: RetryAfter after the first, twice as long after each
// one after it, at most RetryAtMost. s.tellMu is held.
func (s *Service) retryWait(id string) time.Duration {
	n := s.failures[id]
	s.failures[id] = n + 1

	return min(RetryAfter<<min(n, 16), RetryAtMost)
}

// Record records on s a pass its launch just started, stops following the older passes on
// its pull request, tells the window, and wakes the Follower, so it follows the pass at once.
// It is a function rather than a method, so the window, which binds s's methods, can't call
// it: only a launch records a pass.
func Record(ctx context.Context, s *Service, started Started) error {
	if started.At.IsZero() {
		started.At = s.clock.Now()
	}

	if err := s.store.insert(ctx, started); err != nil {
		return err
	}

	s.events.Emit(event.FixesUpdated{})
	s.woken()

	return nil
}

// woken wakes the Follower, once there is one.
func (s *Service) woken() {
	s.mu.Lock()
	wake := s.wake
	s.mu.Unlock()

	if wake != nil {
		wake()
	}
}

// round is one look at the passes the app follows: changed holds the items the inbox read
// again since the last, and working each session's Working as the last round saw it, which
// round updates. It returns how long until the next round is due, zero to wait to be woken.
func (s *Service) round(ctx context.Context, changed map[int64]bool, working map[string]bool) time.Duration {
	passes, err := s.store.open(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not read the fix passes", "error", err)

		return 0
	}

	var (
		next time.Duration
		told bool
	)

	seen := make(map[string]bool, len(passes))

	for _, p := range passes {
		due, updated := s.followPass(ctx, p, changed[p.ItemID], working)
		next, told = sooner(next, due), told || updated
		seen[p.SessionID] = true
	}

	for id := range working {
		if !seen[id] {
			delete(working, id)
		}
	}

	if told {
		s.events.Emit(event.FixesUpdated{})
	}

	return next
}

// sooner returns the sooner of two waits, zero being none.
func sooner(a, b time.Duration) time.Duration {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	default:
		return min(a, b)
	}
}

// followPass follows one pass: through the session that resumed its session, once that one
// ended; then its list, read when due; then whether its fixes are pushed, when its pull
// request was read again (itemChanged), its list changed, or its session stopped working.
// It reports when it is next due, zero for when woken, and whether the pass changed.
func (s *Service) followPass(ctx context.Context, p record, itemChanged bool, working map[string]bool) (time.Duration, bool) {
	sess, p, ok := s.session(ctx, p)
	if !ok {
		return 0, false
	}

	now := s.clock.Now()
	stopped, first := noteWorking(p.SessionID, sess, working)

	updated := s.readList(ctx, &p, sess, stopped || first, now)
	if itemChanged || updated || stopped || first {
		updated = s.followPush(ctx, &p) || updated
	}

	next := s.due(ctx, p, sess, now)

	if _, _, due := p.dueTell(sess.Working, now); !due {
		return next, updated
	}

	tellNext, told := s.followTell(ctx, p.SessionID, sess.Working)

	return sooner(next, tellNext), updated || told
}

// noteWorking records in working whether the session of the pass id works, and reports
// whether it stopped working since the last round, and whether this round is the first to
// see the pass, as after a restart.
func noteWorking(id string, sess Session, working map[string]bool) (stopped, first bool) {
	was, known := working[id]
	working[id] = sess.Working

	return known && was && !sess.Working, !known
}

// due returns when p is next due on its own: when it closes, once its session ended; a
// minute on while its session works and shows a list; else only when woken (zero).
func (s *Service) due(ctx context.Context, p record, sess Session, now time.Time) time.Duration {
	switch {
	case sess.Ended:
		return s.ended(ctx, p, now)
	case sess.Working && fixlist.StartsList(sess.LastMessage):
		return ReadEvery
	default:
		return 0
	}
}

// session returns the session p is followed through: once that one ended, the newest that
// resumed it, which p is followed through from then on. It reports false when the ledger no
// longer holds it, and closes p then: nothing is left to follow.
func (s *Service) session(ctx context.Context, p record) (Session, record, bool) {
	for range maxResumes {
		sess, found, err := s.sessions.Session(ctx, p.FollowID)

		switch {
		case err != nil:
			s.logger.WarnContext(ctx, "could not read a fix pass's session", "session", p.FollowID, "error", err)

			return Session{}, p, false
		case !found:
			s.logClose(ctx, p, s.store.close(ctx, p.SessionID, s.clock.Now()))

			return Session{}, p, false
		case !sess.Ended:
			return sess, p, true
		}

		next, resumed, err := s.sessions.ResumedBy(ctx, p.FollowID)
		if err != nil || !resumed {
			return sess, p, err == nil
		}

		if err = s.store.follow(ctx, p.SessionID, next); err != nil {
			s.logger.WarnContext(ctx, "could not follow a fix pass's resumed session", "error", err)

			return sess, p, true
		}

		p.FollowID, p.EndedAt = next, time.Time{}
	}

	return Session{}, p, false
}

// maxResumes bounds how many resumes one look follows a pass through, so a loop the ledger
// can't hold, a session resuming itself, still ends.
const maxResumes = 16

// readList reads the list p's agent last showed, when due (see readDue), and stores it
// when it changed, reporting whether it did. again asks for the read whatever the start of
// the message shows, as for a last message with words above its list. A message read in
// part, when the agent's files couldn't be read, is left for the next look; a long one is
// read whole (Sessions.LastWords).
func (s *Service) readList(ctx context.Context, p *record, sess Session, again bool, now time.Time) bool {
	if !readDue(*p, sess, again, now) {
		return false
	}

	text, partial, err := s.sessions.LastWords(ctx, p.FollowID)
	if err != nil || partial {
		if err != nil {
			s.logger.DebugContext(ctx, "could not read a fix pass's list", "session", p.FollowID, "error", err)
		}

		return false
	}

	list := fixlist.Parse(text)
	if !list.Found || sameList(p.list(), list) {
		s.logClose(ctx, *p, s.store.setRead(ctx, p.SessionID, sess.LastMessage, now))
		p.SeenMessage, p.ReadAt = sess.LastMessage, now

		return false
	}

	if err = s.store.setList(ctx, p.SessionID, list, sess.LastMessage, now); err != nil {
		s.logger.WarnContext(ctx, "could not store a fix pass's list", "error", err)

		return false
	}

	p.Items, p.Amendments, p.Listed, p.ListedAt = list.Items, textutil.NonNil(list.Amendments), listedItems, now
	p.SeenMessage, p.ReadAt = sess.LastMessage, now

	if list.Nothing() {
		p.Listed = listedNothing
	}

	return true
}

// readDue reports whether p's session's last message is worth reading in full: when again
// holds and the session doesn't work, whatever the message shows, since an agent may end
// with words above its list; else when its start shows a list, and that start changed since
// the last read, again holds, or a minute passed while it works, since an issue ticked past
// the start changes nothing the watcher keeps. again holds once the session stopped
// working, and on the first look at p since the app started: the agent may have gone on
// while the app was closed, and a newer build may read the same list differently. Each is
// one read of the agent's own files, never of GitHub.
func readDue(p record, sess Session, again bool, now time.Time) bool {
	switch {
	case again && !sess.Working:
		return true
	case !fixlist.StartsList(sess.LastMessage):
		return false
	case sess.LastMessage != p.SeenMessage, again, p.ReadAt.IsZero():
		return true
	default:
		return sess.Working && !now.Before(p.ReadAt.Add(ReadEvery))
	}
}

// sameList reports whether two lists show the same.
func sameList(a, b fixlist.List) bool {
	return a.Found == b.Found && slices.Equal(a.Items, b.Items) && slices.Equal(a.Amendments, b.Amendments)
}

// followPush works out whether every commit p's agent made is on the pull request's branch
// on GitHub (pushed), and stores it when it changed, reporting whether it did. What can't be
// worked out, as once the worktree is gone, leaves it as it was.
func (s *Service) followPush(ctx context.Context, p *record) bool {
	if p.list().Found && !p.list().Nothing() {
		pushed, known := s.pushed(ctx, *p)
		if known && pushed != p.Pushed {
			if err := s.store.setPushed(ctx, p.SessionID, pushed); err != nil {
				s.logger.WarnContext(ctx, "could not store whether the fixes are pushed", "error", err)

				return false
			}

			p.Pushed = pushed

			return true
		}
	}

	return false
}

// pushed reports whether every commit p's agent made is on the pull request's branch on
// GitHub: the folder its session runs in is at another commit than the launch started at,
// and the pull request's head, as the inbox last read it, is that commit or has it as an
// ancestor. It reports known false when the folder can't be read, or git can't tell, as
// when someone pushed to the branch after the agent and the clone hasn't fetched that
// head: the fixes stay as pushed, or not, as the last look found them.
func (s *Service) pushed(ctx context.Context, p record) (pushed, known bool) {
	if p.Worktree == "" {
		return false, false
	}

	head, err := s.git.Head(ctx, p.Worktree)
	if err != nil || head == "" {
		return false, false
	}

	if p.LaunchHead != "" && strings.EqualFold(head, p.LaunchHead) {
		return false, true // nothing committed
	}

	pr, err := s.pulls.Head(ctx, p.ItemID)
	if err != nil || pr == "" {
		return false, false
	}

	if strings.EqualFold(pr, head) {
		return true, true
	}

	ok, err := s.git.IsAncestor(ctx, p.Worktree, head, pr)
	if err != nil {
		return false, false
	}

	return ok, true
}

// ended records that p's session ended, once, and stops following p CloseAfter later, when
// no session resumed it by then. It returns how long until then, zero once p is closed.
func (s *Service) ended(ctx context.Context, p record, now time.Time) time.Duration {
	if p.EndedAt.IsZero() {
		if err := s.store.end(ctx, p.SessionID, now); err != nil {
			s.logger.WarnContext(ctx, "could not end a fix pass", "error", err)
		}

		return CloseAfter
	}

	if left := p.EndedAt.Add(CloseAfter).Sub(now); left > 0 {
		return left
	}

	s.logClose(ctx, p, s.store.close(ctx, p.SessionID, now))

	return 0
}

// logClose logs err, a failed write to p.
func (s *Service) logClose(ctx context.Context, p record, err error) {
	if err != nil {
		s.logger.WarnContext(ctx, "could not update a fix pass", "pass", p.SessionID, "error", err)
	}
}

// prune forgets the passes long closed. A failure is logged: the next start prunes them.
func (s *Service) prune(ctx context.Context) {
	if _, err := s.store.prune(ctx, s.clock.Now()); err != nil {
		s.logger.WarnContext(ctx, "could not forget old fix passes", "error", err)
	}
}

package core

import (
	"context"
	"errors"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/fixes"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// fixSessions adapts the sessions' ledger and service to fixes.Sessions: a pass is
// followed through the sessions the app follows, and reads its list from the agent's own
// files through the service's LastWords.
type fixSessions struct {
	ledger  *sessions.Ledger
	service *sessions.Service
}

// Session returns the session with id as the ledger holds it, and false once it doesn't.
func (s fixSessions) Session(ctx context.Context, id string) (fixes.Session, bool, error) {
	r, err := s.ledger.Get(ctx, id)

	switch {
	case errors.Is(err, sessions.ErrNotFound):
		return fixes.Session{}, false, nil
	case err != nil:
		return fixes.Session{}, false, err
	}

	return fixes.Session{
		Working: r.State == sessions.StateWorking, Ended: !r.State.Live(), LastMessage: r.LastMessage,
	}, true, nil
}

// ResumedBy returns the newest session that resumed the one with id.
func (s fixSessions) ResumedBy(ctx context.Context, id string) (string, bool, error) {
	return s.ledger.ResumedBy(ctx, id)
}

// LastWords returns what the session with id last said, in full.
func (s fixSessions) LastWords(ctx context.Context, id string) (string, bool, error) {
	words, err := s.service.LastWords(ctx, id)

	return words.Text, words.Partial, err
}

// fixPulls adapts the inbox's store to fixes.Pulls: a pull request's head as the inbox last
// read it.
type fixPulls struct {
	store *inbox.Store
}

// Head returns the item's head commit as the inbox last read it, or "".
func (p fixPulls) Head(ctx context.Context, itemID int64) (string, error) {
	items, err := p.store.LaunchItems(ctx, []int64{itemID})
	if err != nil || len(items) == 0 {
		return "", err
	}

	return items[0].HeadOID, nil
}

// fixGit adapts gitread's allowlisted reads to fixes.Git.
type fixGit struct {
	git *gitread.Git
}

// Head returns the commit checked out in dir.
func (g fixGit) Head(ctx context.Context, dir string) (string, error) {
	return g.git.Head(ctx, dir)
}

// IsAncestor reports whether oid is of, or an ancestor of it, in dir.
func (g fixGit) IsAncestor(ctx context.Context, dir, oid, of string) (bool, error) {
	return g.git.IsAncestor(ctx, dir, oid, of)
}

// launchPasses adapts the fix passes' service to the launcher's PassRecorder. The service
// is built after the launcher, and set once, before any launch.
type launchPasses struct {
	fixes *fixes.Service
}

// RecordPass records the fix pass a launch started, once there is a service to.
func (p *launchPasses) RecordPass(ctx context.Context, pass launcher.StartedPass) error {
	if p.fixes == nil {
		return nil
	}

	return fixes.Record(ctx, p.fixes, fixes.Started{
		SessionID: pass.SessionID, ItemID: pass.ItemID, Repo: pass.Repo, Number: pass.Number, Head: pass.Head,
		Dir: pass.Dir, Writes: pass.Writes, Tell: pass.Tell, Bot: pass.Bot, Own: pass.Own, At: pass.At,
	})
}

// fixWaker wakes the fix passes' follower once it is built: the inbox and the sessions are
// built before it, and tell it what changed through it. It is set once, before any work
// starts.
type fixWaker struct {
	follower *fixes.Follower
}

// Wake has the follower look at the passes again, once there is one.
func (w *fixWaker) Wake() {
	if w.follower != nil {
		w.follower.Wake()
	}
}

// ItemsChanged has the follower look again at the passes on the items with ids, which the
// inbox read again, once there is one.
func (w *fixWaker) ItemsChanged(ids []int64) {
	if w.follower != nil {
		w.follower.ItemsChanged(ids)
	}
}

// sessionsHeard passes the sessions' events on, and for an event.SessionsUpdated, which the
// watcher, the ledger, and the service emit as a session starts or changes, wakes the fix
// passes' follower and tells the Security tab's sweeper, which follows its fixes' sessions.
// Both are built after the sessions; the sweeper is the one followed holds, set once before
// any work starts. (The settings' own SessionsUpdated, the switch flipped, reaches both
// through followSwitch.)
type sessionsHeard struct {
	sink     event.Sink
	fixes    *fixWaker
	followed *followSwitch
}

// Emit passes e on, waking what follows the sessions for an event.SessionsUpdated.
func (h sessionsHeard) Emit(e event.Event) {
	event.Or(h.sink).Emit(e)

	if _, ok := e.(event.SessionsUpdated); !ok {
		return
	}

	h.fixes.Wake()

	if h.followed != nil && h.followed.security != nil {
		h.followed.security.SessionsChanged()
	}
}

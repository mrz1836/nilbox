package desktop

import (
	"context"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/menubar"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// setMenuBar shows or hides the menu bar icon, as the user turned it on or off. A shown
// icon is drawn at once; a hidden one is no longer redrawn when a snooze ends.
func (s *Shell) setMenuBar(on bool) {
	s.mu.Lock()

	if s.stopping.Load() {
		s.mu.Unlock()

		return
	}

	s.trayOn = on

	if !on {
		stopTimer(&s.snooze)
	}

	s.mu.Unlock()

	if !on {
		s.tray.Hide()

		return
	}

	s.tray.Show()
	s.askRedraw()
}

// askRedraw asks for the menu bar to be redrawn in full. It never waits: an ask that
// comes while another is pending folds into it.
func (s *Shell) askRedraw() {
	s.full.Store(true)
	s.signalRedraw()
}

// askChangedRedraw asks for the menu bar to be redrawn when the sessions waiting for the
// user, or the update's rows, read otherwise than when it was last drawn. A session runs
// through many changes the menu doesn't show, such as each thing its agent says, and an
// update's download tells how far it has got a few times a second; each would otherwise
// read the inbox and rebuild the menu. It never waits, and folds into a pending ask.
func (s *Shell) askChangedRedraw() {
	s.signalRedraw()
}

// signalRedraw wakes the redraw loop, unless an ask is already pending.
func (s *Shell) signalRedraw() {
	select {
	case s.redraw <- struct{}{}:
	default:
	}
}

// redrawTray redraws the menu bar each time it is asked to, one redraw at a time, until
// ctx ends: in full when any ask since the last redraw was for that, else only when the
// sessions waiting for the user, Autopilot's group, the Security group, or the update's
// rows changed. An ask to read Autopilot again reads it first, whether or not the icon
// shows, since the window's close asks what it last said, and so does one to read the
// Security tab again.
func (s *Shell) redrawTray(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.redraw:
			s.readAsked(ctx)

			if s.full.Swap(false) {
				s.drawTray(ctx)
			} else {
				s.redrawChanged(ctx)
			}
		}
	}
}

// readAsked reads again what an ask since the last redraw asked for: Autopilot's state, and
// the Security tab's cards.
func (s *Shell) readAsked(ctx context.Context) {
	if s.autopilotAsked.Swap(false) {
		s.readAutopilot(ctx)
	}

	if s.securityAsked.Swap(false) {
		s.readSecurity(ctx)
	}
}

// redrawChanged draws the menu bar as drawTray does, but only when the rows of the
// sessions waiting for the user, the line of those that ended together, or the rows of
// Autopilot's group, of the Security group, or of the update differ from the ones it was
// last drawn with, or it has not been drawn.
func (s *Shell) redrawChanged(ctx context.Context) {
	if !s.showsTray() {
		return
	}

	now := s.clock.Now()
	waiting, ended, updates := s.waiting(ctx), menubar.EndedTogetherLine(s.endedTogether(ctx), now), s.updateRows(ctx, now)

	if s.drawn && slices.Equal(menubar.WaitingEntries(waiting), s.drawnWaiting) &&
		menubar.SameEndedTogether(ended, s.drawnEnded) && sameUpdates(updates, s.drawnUpdates) &&
		menubar.SameAutopilot(menubar.AutopilotGroup(s.autopilotMenu, now), s.drawnAutopilot) &&
		menubar.SameSecurity(menubar.SecurityGroup(s.securityMenu), s.drawnSecurity) {
		return
	}

	s.drawTrayWith(ctx, now, waiting, ended, updates)
}

// drawTray draws the icon's count and menu from the stored inbox, the sessions waiting
// for the user and those that ended together, and the update, while the icon shows, and
// sets the timer for the soonest snooze to end, which changes the count with nothing
// stored, the update's status line to end, or the line of the sessions that ended together
// to change.
func (s *Shell) drawTray(ctx context.Context) {
	if !s.showsTray() {
		return
	}

	now := s.clock.Now()
	s.drawTrayWith(ctx, now, s.waiting(ctx), menubar.EndedTogetherLine(s.endedTogether(ctx), now), s.updateRows(ctx, now))
}

// drawTrayWith draws the icon's count and menu at now from the stored inbox, waiting,
// ended, and updates, and keeps waiting's rows, ended, and updates, for the next change to
// compare with. A menu it could not draw is drawn in full on that change.
func (s *Shell) drawTrayWith(
	ctx context.Context, now time.Time, waiting []sessions.Session, ended menubar.EndedTogether, updates menubar.Updates,
) {
	snap, err := s.inbox.Snapshot(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the inbox for the menu bar", "error", err)
		}

		s.drawn = false

		return
	}

	sum := menubar.Summarize(snap, waiting, s.autopilotMenu, now)
	sum.EndedTogether = ended
	sum.Updates = updates
	sum.Security = menubar.SecurityGroup(s.securityMenu)

	s.tray.Draw(sum)
	s.drawn, s.drawnWaiting, s.drawnEnded, s.drawnUpdates = true, menubar.WaitingEntries(waiting), ended, updates
	s.drawnAutopilot, s.drawnSecurity = sum.Autopilot, sum.Security
	s.wakeAt(soonest(soonest(soonest(sum.NextChange, updates.Until), sum.Autopilot.NextChange), ended.Until), now)
}

// waiting returns the sessions waiting for the user, or none when they cannot be read,
// which is logged: the inbox's part of the menu still shows.
func (s *Shell) waiting(ctx context.Context) []sessions.Session {
	if s.sessions == nil {
		return nil
	}

	got, err := s.sessions.Waiting(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the sessions for the menu bar", "error", err)
		}

		return nil
	}

	return got
}

// endedTogether returns the sessions that ended together, or none when they cannot be
// read, which is logged: the rest of the menu still shows.
func (s *Shell) endedTogether(ctx context.Context) []sessions.Session {
	if s.sessions == nil {
		return nil
	}

	got, err := s.sessions.EndedTogether(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the sessions that ended together for the menu bar", "error", err)
		}

		return nil
	}

	return got
}

// showsTray reports whether the icon is on and the shell is not stopping.
func (s *Shell) showsTray() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.trayOn && !s.stopping.Load()
}

// wakeAt sets the one timer to redraw the menu bar just after next (the soonest snooze's
// end, or the update's status line's), replacing any timer set before. A zero next sets
// none, and so does a hidden icon or a stopping shell.
func (s *Shell) wakeAt(next, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stopTimer(&s.snooze)

	if next.IsZero() || !s.trayOn || s.stopping.Load() {
		return
	}

	s.snooze = time.AfterFunc(next.Sub(now)+snoozeSlack, s.askRedraw)
}

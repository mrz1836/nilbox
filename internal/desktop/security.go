package desktop

import (
	"context"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/menubar"
)

// Security is what the shell reads of the Security tab (Labs): its cards that still ask
// something of the user, worst first, for the menu bar's Security group; none while its
// switch is off. Core adapts the tab's service.
type Security interface {
	// State reads the cards as the menu bar shows them, from the database alone.
	State(ctx context.Context) (menubar.SecurityState, error)
}

// askSecurity asks for the Security tab's cards to be read again, and the menu bar
// redrawn if its group reads otherwise: the tab changed. It never waits, and folds into a
// pending ask.
func (s *Shell) askSecurity() {
	s.securityAsked.Store(true)
	s.signalRedraw()
}

// readSecurity reads the Security tab's cards for the menu bar's group. Cards that can't
// be read keep the last read, logged.
func (s *Shell) readSecurity(ctx context.Context) {
	if s.security == nil {
		return
	}

	st, err := s.security.State(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the Security tab for the menu bar", "error", err)
		}

		return
	}

	s.securityMenu = st
	s.securityOn.Store(st.On)
}

// askSecurityIfOn has the next redraw read the Security tab's cards again too, while its
// switch is on: what the inbox, the sessions, and Autopilot hold is what its rows say, so
// a change of one may change which cards ask. It asks for no redraw itself.
func (s *Shell) askSecurityIfOn() {
	if s.security != nil && s.securityOn.Load() {
		s.securityAsked.Store(true)
	}
}

// SecurityOpen does what a click on a row of the menu bar's Security group asks: it brings
// the window forward, with the Security tab open at the row's card.
func (s *Shell) SecurityOpen(row menubar.SecurityRow) {
	if row.Key == "" {
		s.ShowWindow()

		return
	}

	s.reveal(event.RevealItem{Security: row.Key})
}

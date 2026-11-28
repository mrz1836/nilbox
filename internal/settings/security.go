package settings

import (
	"context"
	"fmt"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Each setter of the Security tab's settings writes its change and reads the settings back
// in one transaction, and emits an event.SecurityChanged with the switch as stored once it
// is stored, so the sweep follows at once; a change that is refused stores nothing and
// emits nothing.

// SetSecurityEnabled turns Security alerts (beta) on or off, and returns the settings with
// it. On, the first sweep runs at once and reads every list; off, no sweep runs, so no alert
// is read, and the sweep running stops. What the sweeps stored stays, and shows again once
// it is on.
func (s *Service) SetSecurityEnabled(ctx context.Context, on bool) (Settings, error) {
	return s.saveSecurity(ctx, securityprefs.EncodeEnabled(on))
}

// SetSecuritySweepInterval stores how often, in seconds, the sweep reads the alerts again
// on its own, one of securityprefs.SweepIntervals, and returns the settings with it. The
// next sweep's wait is worked out from it at once.
func (s *Service) SetSecuritySweepInterval(ctx context.Context, seconds int) (Settings, error) {
	values, err := securityprefs.EncodeInterval(seconds)
	if err != nil {
		return Settings{}, uierr.New("Choose how often to check for security alerts: every 10 or 15 minutes, every half "+
			"hour, every hour, or every two hours.", fmt.Errorf("%w: %d seconds", err, seconds))
	}

	return s.saveSecurity(ctx, values)
}

// SetSecurityGenericSecrets turns Generic secrets on or off, and returns the settings with
// it. On, the sweep also reads, once a day, the secret types GitHub's default list leaves
// out, where secret scanning is on; off, it reads none, and the Security tab shows none.
func (s *Service) SetSecurityGenericSecrets(ctx context.Context, on bool) (Settings, error) {
	return s.saveSecurity(ctx, securityprefs.EncodeGenericSecrets(on))
}

// saveSecurity stores values, inside the transaction that reads the settings back, and
// emits an event.SecurityChanged once they are stored.
func (s *Service) saveSecurity(ctx context.Context, values map[string]string) (Settings, error) {
	saved, err := s.save(ctx, setMany(values, "save the Security tab's settings"))
	if err != nil {
		return saved, err
	}

	s.events.Emit(event.SecurityChanged{Enabled: saved.Security.Enabled})

	return saved, nil
}

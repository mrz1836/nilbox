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
	values, err := checkSweepInterval(seconds)
	if err != nil {
		return Settings{}, err
	}

	return s.saveSecurity(ctx, values)
}

// checkSweepInterval refuses an interval that is not one of securityprefs.SweepIntervals,
// worded for the window, and returns its write.
func checkSweepInterval(seconds int) (map[string]string, error) {
	values, err := securityprefs.EncodeInterval(seconds)
	if err != nil {
		return nil, uierr.New("Choose how often to check for security alerts: every 10 or 15 minutes, every half "+
			"hour, every hour, or every two hours.", fmt.Errorf("%w: %d seconds", err, seconds))
	}

	return values, nil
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

// PortableSecurity is the Security tab's settings in portable form, each left as it is when
// a backup lacks it.
type PortableSecurity struct {
	Enabled        *bool `json:"enabled,omitempty"`
	SweepInterval  *int  `json:"sweepInterval,omitempty"`
	GenericSecrets *bool `json:"genericSecrets,omitempty"`
}

// portableSecurity returns the Security tab's settings in portable form, every field set.
func portableSecurity(c securityprefs.Config) *PortableSecurity {
	return &PortableSecurity{Enabled: &c.Enabled, SweepInterval: &c.SweepInterval, GenericSecrets: &c.GenericSecrets}
}

// securityFields are the Security tab's settings a backup can hold, each checked as its
// setter checks it, and announced as its setter does (event.SecurityChanged).
func securityFields() []portableField {
	security := func(p Portable) PortableSecurity {
		if p.Security == nil {
			return PortableSecurity{}
		}

		return *p.Security
	}

	return []portableField{
		boolField("Security alerts (beta)", tellsSecurity, securityprefs.KeyEnabled,
			func(p Portable) *bool { return security(p).Enabled }),
		pointerField("Check for security alerts every", tellsSecurity,
			func(p Portable) *int { return security(p).SweepInterval },
			func(_ context.Context, seconds int) (map[string]string, error) { return checkSweepInterval(seconds) },
			func(seconds int) string { return fmt.Sprintf("%d seconds", seconds) }),
		boolField("Generic secrets", tellsSecurity, securityprefs.KeyGenericSecrets,
			func(p Portable) *bool { return security(p).GenericSecrets }),
	}
}

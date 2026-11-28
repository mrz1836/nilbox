package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

func TestTheSecurityTabStartsOffSweepingEveryHalfHourWithGenericSecrets(t *testing.T) {
	t.Parallel()

	svc, _, _ := newTestService(t)

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, securityprefs.Config{SweepInterval: 1800, GenericSecrets: true}, got.Security)
	assert.Equal(t, securityprefs.SweepIntervals(), got.SecuritySweepChoices)
}

func TestTheSecuritySettersStoreAndTellTheSweep(t *testing.T) {
	t.Parallel()

	events := &testutil.Events{}
	svc := serviceOver(t, testutil.DB(t), t.TempDir(), WithEvents(events))

	got, err := svc.SetSecurityEnabled(t.Context(), true)
	require.NoError(t, err)
	assert.True(t, got.Security.Enabled)

	got, err = svc.SetSecuritySweepInterval(t.Context(), 3600)
	require.NoError(t, err)
	assert.Equal(t, 3600, got.Security.SweepInterval)

	got, err = svc.SetSecurityGenericSecrets(t.Context(), false)
	require.NoError(t, err)
	assert.False(t, got.Security.GenericSecrets)

	got, err = svc.SetSecurityEnabled(t.Context(), false)
	require.NoError(t, err)

	again, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, securityprefs.Config{SweepInterval: 3600}, again.Security, "each is stored")
	assert.Equal(t, got.Security, again.Security, "and read back with it")

	assert.Equal(t, []event.Event{
		event.SecurityChanged{Enabled: true},
		event.SecurityChanged{Enabled: true},
		event.SecurityChanged{Enabled: true},
		event.SecurityChanged{Enabled: false},
	}, events.All(), "each tells the sweep the switch as stored")
}

func TestSetSecuritySweepIntervalRefusesAnIntervalThatIsNoChoice(t *testing.T) {
	t.Parallel()

	events := &testutil.Events{}
	svc := serviceOver(t, testutil.DB(t), t.TempDir(), WithEvents(events))

	for _, seconds := range []int{0, 60, 1801} {
		_, err := svc.SetSecuritySweepInterval(t.Context(), seconds)
		require.ErrorIs(t, err, securityprefs.ErrUnknownInterval, seconds)
		assert.Contains(t, uierr.Message(err), "Choose how often to check for security alerts")
	}

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, securityprefs.DefaultSweepInterval, got.Security.SweepInterval, "nothing is stored")
	assert.Zero(t, events.Count(), "and nothing told")
}

func TestABackupCarriesTheSecuritySettingsAndLeavesOutAnIntervalThatIsNoChoice(t *testing.T) {
	t.Parallel()

	svc := serviceOver(t, testutil.DB(t), t.TempDir())
	part := NewBackupPart(svc)

	on, odd := true, 61
	plan, err := part.PlanPortable(t.Context(), Portable{Security: &PortableSecurity{Enabled: &on, SweepInterval: &odd}})
	require.NoError(t, err)

	require.Len(t, plan.Notes, 1)
	assert.Contains(t, plan.Notes[0], "Check for security alerts every was left as it is.")
	assert.Equal(t, 1, plan.Count.Update, "the switch is imported, the interval left out")
}

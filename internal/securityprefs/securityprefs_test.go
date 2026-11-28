package securityprefs_test

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/securityprefs"
)

func TestAFreshDatabaseHasTheTabOffAndSweepsEveryHalfHour(t *testing.T) {
	t.Parallel()

	got := securityprefs.Decode(map[string]string{})
	assert.Equal(t, securityprefs.Defaults(), got)
	assert.False(t, got.Enabled, "Labs starts off")
	assert.True(t, got.GenericSecrets, "generic secrets are read once it is on")
	assert.Equal(t, 30*time.Minute, got.Every())
	assert.ElementsMatch(t,
		[]string{securityprefs.KeyEnabled, securityprefs.KeySweepInterval, securityprefs.KeyGenericSecrets},
		securityprefs.Keys())
}

func TestStoredSettingsReadBackAsThemselves(t *testing.T) {
	t.Parallel()

	for _, seconds := range securityprefs.SweepIntervals() {
		stored, err := securityprefs.EncodeInterval(seconds)
		require.NoError(t, err)

		maps.Copy(stored, securityprefs.EncodeEnabled(true))
		maps.Copy(stored, securityprefs.EncodeGenericSecrets(false))

		assert.Equal(t, securityprefs.Config{Enabled: true, SweepInterval: seconds}, securityprefs.Decode(stored))
	}
}

func TestAValueItsSetterWouldRefuseReadsAsTheDefault(t *testing.T) {
	t.Parallel()

	for _, stored := range []string{"", "0", "60", "-1800", "1800s", "half an hour"} {
		got := securityprefs.Decode(map[string]string{
			securityprefs.KeySweepInterval: stored, securityprefs.KeyEnabled: "maybe", securityprefs.KeyGenericSecrets: "maybe",
		})
		assert.Equal(t, securityprefs.Defaults(), got, "%q", stored)
	}

	for _, seconds := range []int{0, -1, 60, 1801, 86400} {
		_, err := securityprefs.EncodeInterval(seconds)
		require.ErrorIs(t, err, securityprefs.ErrUnknownInterval, seconds)
	}
}

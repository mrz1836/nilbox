package secalerts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The lens kept (lens.go): by repository until the user chooses, written and read back in
// one transaction, kept across launches, and refused when this build doesn't know it.

// keptLens is the lens r's database keeps, and whether one is kept.
func keptLens(t *testing.T, r *rig) (string, bool) {
	t.Helper()

	stored, ok, err := prefs.New(r.svc.prefsDB, nil).Get(t.Context(), KeyLens)
	require.NoError(t, err)

	return stored, ok
}

func TestTheLensIsByRepositoryUntilTheUserChooses(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	testutil.Exec(t, r.svc.prefsDB, `DELETE FROM prefs WHERE key = ?`, KeyLens)

	assert.Equal(t, LensRepo, r.cards(t).Lens)

	_, ok := keptLens(t, r)
	assert.False(t, ok, "reading the view keeps nothing")
}

func TestTheLensIsKeptAcrossLaunches(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	view, err := r.svc.SetLens(t.Context(), LensRepo)
	require.NoError(t, err)
	assert.Equal(t, LensRepo, view.Lens, "the view answered is in the lens written")

	stored, ok := keptLens(t, r)
	assert.True(t, ok)
	assert.Equal(t, "repo", stored)

	view, err = r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)
	assert.Equal(t, LensFix, view.Lens)

	r.restart()
	assert.Equal(t, LensFix, r.cards(t).Lens)
}

func TestAnUnknownLensIsRefused(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	_, err := r.svc.SetLens(t.Context(), "by-team")
	require.ErrorIs(t, err, ErrUnknownLens)
	assert.Equal(t, "Show the Security tab by repository or by fix.", uierr.Message(err))

	stored, _ := keptLens(t, r)
	assert.Equal(t, string(LensFix), stored, "nothing stored: the rig's lens stays")

	require.NoError(t, prefs.New(r.svc.prefsDB, nil).Set(t.Context(), KeyLens, "by-color"))
	assert.Equal(t, LensRepo, r.cards(t).Lens, "a value this build doesn't know reads as the default")
}

func TestALensIsReadWithoutKeepingIt(t *testing.T) {
	t.Parallel()

	r := triageRig(t) // keeps the fix lens

	read, err := r.svc.CardsIn(t.Context(), LensRepo, "")
	require.NoError(t, err)
	require.NotNil(t, read.View, "a window holding no view is sent it")
	assert.Equal(t, LensRepo, read.View.Lens)
	assert.NotEmpty(t, read.View.Shown.Open, "its repositories' cards")
	assert.Empty(t, read.View.Open, "and no card by fix")

	stored, _ := keptLens(t, r)
	assert.Equal(t, string(LensFix), stored, "the lens kept stays")
	assert.Equal(t, LensFix, r.cards(t).Lens, "and every other read reads in it")

	again, err := r.svc.CardsIn(t.Context(), LensRepo, read.Version)
	require.NoError(t, err)
	assert.Equal(t, read.Version, again.Version)
	assert.Nil(t, again.View, "unchanged since the version held: nothing sent")

	_, err = r.svc.CardsIn(t.Context(), "by-team", "")
	require.ErrorIs(t, err, ErrUnknownLens)
	assert.Equal(t, "Show the Security tab by repository or by fix.", uierr.Message(err))
}

func TestEachLensKeepsItsOwnView(t *testing.T) {
	t.Parallel()

	r := triageRig(t) // keeps the fix lens

	r.cards(t)

	_, err := r.svc.CardsIn(t.Context(), LensRepo, "")
	require.NoError(t, err)

	n := builds(r.svc)

	// Reads in either lens, in turn, as while the window shows a card asked for elsewhere
	// in the lens not kept beside the menu bar's and the status's reads: each takes its own
	// lens's view as built, and neither drops the other's.
	for range 3 {
		assert.Equal(t, LensFix, r.cards(t).Lens)

		read, err := r.svc.CardsIn(t.Context(), LensRepo, "")
		require.NoError(t, err)
		require.NotNil(t, read.View)
		assert.Equal(t, LensRepo, read.View.Lens)

		fix, err := r.svc.CardsIn(t.Context(), LensFix, "")
		require.NoError(t, err)
		require.NotNil(t, fix.View)
		assert.Equal(t, r.cards(t).Version, fix.View.Version, "the lens kept, asked for, is the view every read takes")
	}

	assert.Equal(t, n, builds(r.svc), "nothing it was built from changed")
}

func TestAFailedWriteKeepsTheLens(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	testutil.Exec(t, r.svc.prefsDB, `CREATE TRIGGER refuse_lens BEFORE UPDATE ON prefs
		WHEN NEW.key = 'security.view.lens' BEGIN SELECT RAISE(ABORT, 'refused'); END`)

	_, err := r.svc.SetLens(t.Context(), LensRepo)
	require.Error(t, err)
	assert.Equal(t, LensFix, r.cards(t).Lens)
}

func TestTheLensIsKeptWhileTheTabIsOff(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	view, err := r.svc.SetLens(t.Context(), LensRepo)
	require.NoError(t, err)
	assert.False(t, view.Enabled)
	assert.Equal(t, emptyShown(), view.Shown)
	assert.Equal(t, LensRepo, view.Lens, "the empty view says the lens kept")

	view, err = r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)
	assert.Equal(t, LensFix, view.Lens)

	view, err = r.svc.SetSortOrder(t.Context(), SortOrg)
	require.NoError(t, err)
	assert.Equal(t, SortOrg, view.Order, "and the order kept")
	assert.Equal(t, LensFix, r.cards(t).Lens)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	assert.Equal(t, LensFix, r.cards(t).Lens)
}

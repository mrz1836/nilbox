package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAFixPassTellsTheAuthorUntilTheUserSaysNot(t *testing.T) {
	t.Parallel()

	svc, _, _ := newTestService(t)

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.True(t, got.FixTellAuthor, "on for a fresh database")

	got, err = svc.SetFixTellAuthor(t.Context(), false)
	require.NoError(t, err)
	assert.False(t, got.FixTellAuthor)

	again, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.False(t, again.FixTellAuthor, "kept")
}

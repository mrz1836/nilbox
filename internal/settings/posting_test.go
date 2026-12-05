package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheWindowAsksBeforePostingUntilTheUserSaysNot(t *testing.T) {
	t.Parallel()

	svc, _, _ := newTestService(t)

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.True(t, got.ConfirmPosts, "on for a fresh database")

	got, err = svc.SetConfirmPosts(t.Context(), false)
	require.NoError(t, err)
	assert.False(t, got.ConfirmPosts)

	again, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.False(t, again.ConfirmPosts, "kept")
}

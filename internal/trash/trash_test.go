package trash_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/trash"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var errScript = errors.New("exit status 1")

// finder answers the script with stderr and err, recording what it ran.
func finder(stderr string, err error) *testutil.Runner {
	return &testutil.Runner{Script: func(context.Context, []string) ([]byte, []byte, error) {
		return nil, []byte(stderr), err
	}}
}

func TestMovePassesThePathAsAnArgument(t *testing.T) {
	t.Parallel()

	const path = `/projects/a "quoted" clone`

	run := finder("", nil)
	require.NoError(t, trash.Move(t.Context(), run, path, "~/clone"))

	calls := run.Calls()
	require.Len(t, calls, 1)
	assert.Equal(t, trash.Program, calls[0][0])
	assert.Equal(t, path, calls[0][len(calls[0])-1])

	for _, word := range calls[0][:len(calls[0])-1] {
		assert.NotContains(t, word, "quoted", "the script never holds it")
	}
}

func TestMoveSaysWhyItCouldnt(t *testing.T) {
	t.Parallel()

	err := trash.Move(t.Context(), finder("execution error: Not authorized (-1743)", errScript), "/clone", "~/clone")
	require.ErrorIs(t, err, trash.ErrAutomationDenied)
	assert.Contains(t, uierr.Message(err), "isn't allowed to control Finder")

	err = trash.Move(t.Context(), finder("Finder got an error: it is locked\nmore", errScript), "/clone", "~/clone")
	require.ErrorIs(t, err, errScript)
	assert.Equal(t, "Finder couldn't move ~/clone to the Trash: Finder got an error: it is locked", uierr.Message(err))

	err = trash.Move(t.Context(), finder("", errScript), "/clone", "~/clone")
	assert.Equal(t, "Finder couldn't move ~/clone to the Trash: exit status 1", uierr.Message(err))

	require.ErrorIs(t, trash.Move(t.Context(), nil, "/clone", "~/clone"), trash.ErrNoFinder)

	run := finder("", nil)
	require.ErrorIs(t, trash.Move(t.Context(), run, "clone", "~/clone"), trash.ErrRelative)
	assert.Empty(t, run.Calls())
}

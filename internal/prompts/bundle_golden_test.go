package prompts

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// mineNick is the nickname of the golden library's prompt of the user's own.
const mineNick = "Security"

// bundleUUID matches a UUID a prompt file holds, which a library gives each prompt anew.
var bundleUUID = regexp.MustCompile(`"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"`)

// TestALibraryWithNoAlertPromptWritesTheFileAsBefore pins the whole library a fresh
// database seeds, with a prompt of the user's own and a default moved to it, exported at a
// fixed time, byte for byte: a library holding no prompt for security alerts writes the
// version 4 file the build before them wrote, so that build still imports it whole. The
// golden file was written by the build before prompts for security alerts, and is left
// as it was. Rewrite it with go test ./internal/prompts -run
// TestALibraryWithNoAlertPromptWritesTheFileAsBefore -update only for a change an older
// build reads alike.
func TestALibraryWithNoAlertPromptWritesTheFileAsBefore(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 14, 17, 0, 0, 0, time.UTC)
	db := testutil.DB(t)
	st := NewStore(db, testutil.NewClock(at))
	require.NoError(t, Seed(t.Context(), st))

	s := NewService(Config{Store: st, App: "v1.2.3", Clock: testutil.NewClock(at)})
	mine, err := s.Create(t.Context(), Input{
		Name: "Look for security problems", Nickname: mineNick, AppliesTo: AppliesToAny, Body: lookAtURL + "\n",
	})
	require.NoError(t, err)
	require.NoError(t, s.SetDefault(t.Context(), item.KindIssue, mine.ID))

	path := filepath.Join(t.TempDir(), "prompts.json")
	_, err = s.Export(t.Context(), path, nil)
	require.NoError(t, err)

	data, err := os.ReadFile(path) //nolint:gosec // a file the test wrote
	require.NoError(t, err)

	got := bundleUUID.ReplaceAllString(string(data), `"<uuid>"`)
	golden := filepath.Join("testdata", "library-without-alert-prompts.golden")

	if *update {
		writeGolden(t, golden, got)
	}

	want, err := os.ReadFile(golden) //nolint:gosec // the test's own golden file
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
	assert.Contains(t, got, `"version": 4,`)
	assert.NotContains(t, got, `"alertKinds"`)
	assert.NotContains(t, got, `"alerts"`)
}

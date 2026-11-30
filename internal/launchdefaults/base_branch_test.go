package launchdefaults_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/backup"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/repo"
)

// develop is the base branch the tests set: where an integration branch's work lands
// before it is merged into the default branch; highEffort and otherRepo a row's other
// setting and another repository.
const (
	develop    = "develop"
	highEffort = "high"
	otherRepo  = "other-repo"
)

// TestSaveABaseBranchAlone stores a repository's row that sets only a base branch, the
// common case, rather than removing it as one that sets nothing, and removes it once the
// base branch is cleared.
func TestSaveABaseBranchAlone(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	saved, err := h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: " develop "})
	require.NoError(t, err)
	assert.Equal(t, develop, saved.BaseBranch, "the name is trimmed")

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []launchdefaults.Defaults{saved}, all)

	_, err = h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "  "})
	require.NoError(t, err)

	all, err = h.svc.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, all, "with no base branch the row sets nothing, so it goes")
}

// TestSaveKeepsTheBaseBranchBesideTheOtherSettings replaces every setting of a row,
// the base branch among them.
func TestSaveKeepsTheBaseBranchBesideTheOtherSettings(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	_, err := h.svc.Save(t.Context(), launchdefaults.Input{
		Owner: acme, Name: exampleRepo, Models: claude(opusModel), BaseBranch: "release/next",
	})
	require.NoError(t, err)

	got, err := h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, Models: claude(opusModel)})
	require.NoError(t, err)
	assert.Empty(t, got.BaseBranch, "a save that leaves it out clears it")

	got, err = h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "release/next"})
	require.NoError(t, err)
	assert.Equal(t, "release/next", got.BaseBranch, "a branch name may hold a slash")
	assert.Empty(t, got.Models)
}

// TestBaseBranchValidation refuses a name git wouldn't take, and any base branch on an
// org's row, since it is a repository's alone.
func TestBaseBranchValidation(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	for _, tt := range []struct {
		name string
		in   launchdefaults.Input
		want string
	}{
		{"a space", launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "my branch"}, "That isn't a branch name git would take, such as develop."},
		{"an option", launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "-x"}, "That isn't a branch name"},
		{"a range", launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "main..develop"}, "That isn't a branch name"},
		{"a refspec", launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "main:develop"}, "That isn't a branch name"},
		{"a lock file", launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: "develop.lock"}, "That isn't a branch name"},
		{"an org", launchdefaults.Input{Owner: acme, BaseBranch: develop}, "Set a base branch on a repository, not an org."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := h.svc.Check(t.Context(), tt.in)
			require.NoError(t, err)

			byField := fields(got)
			assert.Len(t, byField, 1, "%v", byField)
			assert.Contains(t, byField[launchdefaults.FieldBaseBranch], tt.want)

			_, err = h.svc.Save(t.Context(), tt.in)
			require.ErrorIs(t, err, launchdefaults.ErrInvalidDefaults)
		})
	}

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, all, "nothing refused is stored")
}

// TestIndexBaseBranch reads the repository's own row alone, matched ignoring case, never
// its org's.
func TestIndexBaseBranch(t *testing.T) {
	t.Parallel()

	idx := launchdefaults.NewIndex([]launchdefaults.Defaults{
		{Owner: acme, Models: claude(opusModel), BaseBranch: "org-wide"},
		{Owner: acme, Name: exampleRepo, BaseBranch: develop},
		{Owner: acme, Name: apiRepo, Effort: highEffort},
	})

	assert.Equal(t, develop, idx.BaseBranch(repo.Name{Owner: "ACME-ORG", Repo: "Example-Repo"}))
	assert.Empty(t, idx.BaseBranch(repo.Name{Owner: acme, Repo: apiRepo}), "a row that sets none")
	assert.Empty(t, idx.BaseBranch(repo.Name{Owner: acme, Repo: otherRepo}), "an org's row is never read")
	assert.Empty(t, idx.BaseBranch(repo.Name{Owner: acme}))
	assert.Empty(t, idx.BaseBranch(repo.Name{Owner: "other-org", Repo: exampleRepo}))
}

// TestTheCopyKeepsTheBaseBranch writes a repository's base branch into the copy, leaves it
// out of a row without one, and restores it from the copy.
func TestTheCopyKeepsTheBaseBranch(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	path := keptPath(t)
	svc := h.keeping(path, nil)

	_, err := svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Models: claude(opusModel)})
	require.NoError(t, err)

	_, err = svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: develop})
	require.NoError(t, err)

	kept := load(t, path)
	require.Len(t, kept, 2)
	assert.Empty(t, kept[0].BaseBranch)
	assert.Equal(t, develop, kept[1].BaseBranch)

	data, err := launchdefaults.EncodeKept(kept, "v1.2.3", time.Date(2026, time.November, 14, 17, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"baseBranch": "develop"`)
	assert.Equal(t, 1, strings.Count(string(data), `"baseBranch"`), "a row without one leaves it out")

	fresh := newHarness(t)

	n, err := launchdefaults.Restore(t.Context(), fresh.store, kept, fresh.restoredID)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	all, err := fresh.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, develop, all[1].BaseBranch, "restored from the copy")
}

// TestRestoreDropsABaseBranchItWouldRefuse leaves out a base branch that isn't a branch's
// name, and one on an org's row, keeping the row's other settings.
func TestRestoreDropsABaseBranchItWouldRefuse(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	n, err := launchdefaults.Restore(t.Context(), h.store, []launchdefaults.Kept{
		{Owner: acme, BaseBranch: develop, Models: claude(opusModel)},
		{Owner: acme, Name: exampleRepo, BaseBranch: "my branch", Effort: highEffort},
		{Owner: acme, Name: apiRepo, BaseBranch: "-x"},
	}, h.restoredID)
	require.NoError(t, err)
	assert.Equal(t, 2, n, "a row whose only setting is refused sets nothing")

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Empty(t, all[0].BaseBranch, "an org's is left out")
	assert.Equal(t, opusModel, all[0].Models[agent.Claude])
	assert.Empty(t, all[1].BaseBranch, "one git wouldn't take is left out")
	assert.Equal(t, highEffort, all[1].Effort)
}

// TestReadSnapshotReadsTheBaseBranch reads a backup database's base branch, as a database
// set aside is read; an older schema's, which has no such column, is read with none (see
// TestReadSnapshotReadsAnOlderSchema).
func TestReadSnapshotReadsTheBaseBranch(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	_, err := h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, BaseBranch: develop})
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "backup.db")
	_, err = h.db.ExecContext(t.Context(), "VACUUM INTO ?", path)
	require.NoError(t, err)

	got, err := launchdefaults.ReadSnapshot(t.Context(), path, func(int64) (string, string) { return "", "" })
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, develop, got[0].BaseBranch)
}

// TestImportCarriesTheBaseBranch imports a repository's base branch, notes one it would
// refuse, and finds an unchanged row the same.
func TestImportCarriesTheBaseBranch(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	plan := h.importKept(t, []launchdefaults.Kept{
		{Owner: acme, Name: exampleRepo, BaseBranch: " develop "},
		{Owner: acme, BaseBranch: develop},
		{Owner: acme, Name: apiRepo, BaseBranch: "a..b", Effort: highEffort},
	}, backup.ModeMerge)

	assert.Equal(t, []string{
		`acme-org: its base branch, "develop", was left out.`,
		"The launch defaults for acme-org were left out: they set nothing.",
		`acme-org/api: its base branch, "a..b", was left out.`,
	}, plan.Notes)
	assert.Equal(t, []string{"add acme-org/example-repo", "add acme-org/api"}, labels(plan.Plan))

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Empty(t, all[0].BaseBranch)
	assert.Equal(t, develop, all[1].BaseBranch)

	kept, err := launchdefaults.NewBackupPart(h.svc).Kept(t.Context())
	require.NoError(t, err)

	again := h.importKept(t, kept, backup.ModeMerge)
	assert.Equal(t, []string{"same acme-org/api", "same acme-org/example-repo"}, labels(again.Plan))

	kept[1].BaseBranch = "main"
	changed := h.importKept(t, kept, backup.ModeMerge)
	assert.Equal(t, []string{"same acme-org/api", "update acme-org/example-repo"}, labels(changed.Plan),
		"a changed base branch is an update")
}

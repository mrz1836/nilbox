package integrationprefs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/integrationprefs"
	"github.com/mrz1836/nilbox/internal/prefs/prefval"
)

func TestDecodeDefaultsToAutomatic(t *testing.T) {
	t.Parallel()

	got := integrationprefs.Decode(nil)

	assert.Equal(t, integrationprefs.Config{
		Switches: map[integrationprefs.ID]integrationprefs.Switch{
			integrationprefs.MageX:       integrationprefs.SwitchAuto,
			integrationprefs.GoPreCommit: integrationprefs.SwitchAuto,
			integrationprefs.Scripts:     integrationprefs.SwitchAuto,
		},
		Paths: map[integrationprefs.ID]string{integrationprefs.MageX: "", integrationprefs.GoPreCommit: ""},
		UpdateHidden: map[integrationprefs.ID]integrationprefs.UpdateHidden{
			integrationprefs.MageX: {}, integrationprefs.GoPreCommit: {},
		},
		RunsIn:          integrationprefs.RunsInApp,
		OfferAfterMerge: true,
		ScriptSources:   integrationprefs.ScriptSources{MagexTargets: true, RepoFiles: true},
		Sections:        map[integrationprefs.ScriptsSection]bool{},
		ReleaseSort:     integrationprefs.ReleaseSortNewest,
		DepsSort:        integrationprefs.DepsSortOldest,
	}, got, "a fresh database: every switch automatic, no copy chosen, runs in the app, a merge offers a release, "+
		"Repo scripts lists every source and shows no run at once, every section as its page starts it, Release "+
		"lists the newest first, Deps the oldest, and no nil map")
}

func TestDecodeReadsTheStoredValues(t *testing.T) {
	t.Parallel()

	got := integrationprefs.Decode(map[string]string{
		"integrations.mage-x.enabled":        "on",
		"integrations.go-pre-commit.enabled": "off",
		"integrations.scripts.enabled":       "sometimes",
		"integrations.mage-x.path":           "/opt/tools/bin/../bin/magex",
		"integrations.go-pre-commit.path":    "bin/go-pre-commit",
		"integrations.runsIn":                "terminal",
		"integrations.offerAfterMerge":       "false",
		"scripts.magexTargets":               "false",
		"scripts.repoFiles":                  "yes",
	})

	assert.Equal(t, integrationprefs.SwitchOn, got.Switches[integrationprefs.MageX])
	assert.Equal(t, integrationprefs.SwitchOff, got.Switches[integrationprefs.GoPreCommit])
	assert.Equal(t, integrationprefs.SwitchAuto, got.Switches[integrationprefs.Scripts], "an unknown value is automatic")
	assert.Equal(t, "/opt/tools/bin/magex", got.Paths[integrationprefs.MageX], "cleaned")
	assert.Empty(t, got.Paths[integrationprefs.GoPreCommit], "a relative path is none")
	assert.Equal(t, integrationprefs.RunsInTerminal, got.RunsIn)
	assert.False(t, got.OfferAfterMerge)
	assert.Equal(t, integrationprefs.ScriptSources{MagexTargets: false, RepoFiles: true}, got.ScriptSources,
		"a value that doesn't read as a boolean is the default, on")
}

func TestOfferAfterMerge(t *testing.T) {
	t.Parallel()

	offers := func(stored string) bool {
		return integrationprefs.Decode(map[string]string{integrationprefs.KeyOfferAfterMerge: stored}).OfferAfterMerge
	}

	for _, on := range []bool{true, false} {
		assert.Equal(t, on, offers(prefval.EncodeBool(on)), "a stored choice reads back as itself")
	}

	for _, stored := range []string{"", "maybe", "on"} {
		assert.True(t, offers(stored), "%q is the default: on", stored)
	}

	assert.False(t, offers("0"), "anything that reads as false is off")
}

func TestEncodeRunsIn(t *testing.T) {
	t.Parallel()

	for _, place := range []integrationprefs.RunsIn{integrationprefs.RunsInApp, integrationprefs.RunsInTerminal} {
		got, err := integrationprefs.EncodeRunsIn(place)
		require.NoError(t, err)
		assert.Equal(t, place, integrationprefs.DecodeRunsIn(got), "a stored place reads back as itself")
	}

	for _, refused := range []integrationprefs.RunsIn{"", "cloud"} {
		_, err := integrationprefs.EncodeRunsIn(refused)
		require.ErrorIs(t, err, integrationprefs.ErrInvalidRunsIn, refused)
	}

	assert.Equal(t, integrationprefs.RunsInApp, integrationprefs.DecodeRunsIn("Terminal"), "anything else is the app")
}

func TestEncodeSwitch(t *testing.T) {
	t.Parallel()

	for sw, want := range map[integrationprefs.Switch]string{
		integrationprefs.SwitchAuto: "", integrationprefs.SwitchOn: "on", integrationprefs.SwitchOff: "off",
	} {
		got, err := integrationprefs.EncodeSwitch(sw)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Equal(t, sw, integrationprefs.DecodeSwitch(got), "a stored switch reads back as itself")
		assert.True(t, sw.Valid())
	}

	_, err := integrationprefs.EncodeSwitch("maybe")
	require.ErrorIs(t, err, integrationprefs.ErrInvalidSwitch)
	assert.False(t, integrationprefs.Switch("").Valid(), "the stored form of automatic isn't a state")
}

func TestEncodePath(t *testing.T) {
	t.Parallel()

	got, err := integrationprefs.EncodePath("/opt/tools//bin/magex")
	require.NoError(t, err)
	assert.Equal(t, "/opt/tools/bin/magex", got)

	got, err = integrationprefs.EncodePath("")
	require.NoError(t, err)
	assert.Empty(t, got, "none: the copy the shell finds")

	_, err = integrationprefs.EncodePath("bin/magex")
	require.ErrorIs(t, err, integrationprefs.ErrRelativePath)
}

func TestIDs(t *testing.T) {
	t.Parallel()

	assert.True(t, integrationprefs.MageX.Valid())
	assert.True(t, integrationprefs.Scripts.Valid())
	assert.False(t, integrationprefs.ID("go-broadcast").Valid())
	assert.True(t, integrationprefs.GoPreCommit.Tool())
	assert.False(t, integrationprefs.Scripts.Tool(), "the scripts have no copy to choose")
	assert.Equal(t, []string{
		"integrations.mage-x.enabled", "integrations.go-pre-commit.enabled", "integrations.scripts.enabled",
		"integrations.mage-x.path", "integrations.go-pre-commit.path",
		"integrations.mage-x.updateHidden", "integrations.go-pre-commit.updateHidden", "integrations.runsIn",
		"integrations.offerAfterMerge", "scripts.magexTargets", "scripts.repoFiles", "integrations.announced",
		"scripts.lastPage", "scripts.lastRepo", "scripts.sections", "scripts.showRuns", "scripts.releaseSort",
		"scripts.depsSort",
	}, integrationprefs.Keys())
}

func FuzzDecode(f *testing.F) {
	f.Add("on", "/usr/local/bin/magex")
	f.Add("", "")
	f.Add("off", "relative/magex")
	f.Add("\x00", "/\x00")

	f.Fuzz(func(t *testing.T, sw, path string) {
		got := integrationprefs.Decode(map[string]string{
			integrationprefs.KeyEnabled(integrationprefs.MageX): sw,
			integrationprefs.KeyPath(integrationprefs.MageX):    path,
		})

		if !got.Switches[integrationprefs.MageX].Valid() {
			require.Failf(t, "decoded an invalid switch", "from %q", sw)
		}

		if p := got.Paths[integrationprefs.MageX]; p != "" {
			if _, err := integrationprefs.EncodePath(p); err != nil {
				require.Failf(t, "decoded a path EncodePath refuses", "%q", p)
			}
		}
	})
}

func TestTheScriptsTabsMemory(t *testing.T) {
	t.Parallel()

	fresh := integrationprefs.Decode(nil)
	assert.False(t, fresh.Announced, "a fresh database hasn't announced the tab")
	assert.Equal(t, integrationprefs.PageNone, fresh.LastPage)
	assert.Empty(t, fresh.LastRepo)
	assert.Equal(t, integrationprefs.ReleaseSortNewest, fresh.ReleaseSort, "Release lists the newest first")
	assert.Equal(t, integrationprefs.DepsSortOldest, fresh.DepsSort, "Deps lists the stalest first")

	got := integrationprefs.Decode(map[string]string{
		"integrations.announced": "true", "scripts.lastPage": "hooks", "scripts.lastRepo": "~/projects/example-repo",
		"scripts.releaseSort": "name", "scripts.depsSort": "modules",
	})
	assert.True(t, got.Announced)
	assert.Equal(t, integrationprefs.PageHooks, got.LastPage)
	assert.Equal(t, "~/projects/example-repo", got.LastRepo)
	assert.Equal(t, integrationprefs.ReleaseSortName, got.ReleaseSort)
	assert.Equal(t, integrationprefs.DepsSortModules, got.DepsSort)
	assert.Equal(t, integrationprefs.PageDeps, integrationprefs.DecodeLastPage("deps"), "Deps is one of the tab's pages")

	odd := integrationprefs.Decode(map[string]string{
		"integrations.announced": "yes", "scripts.lastPage": "settings", "scripts.lastRepo": "projects/example-repo",
		"scripts.releaseSort": "Name", "scripts.depsSort": "Name",
	})
	assert.False(t, odd.Announced, "only true announces")
	assert.Equal(t, integrationprefs.PageNone, odd.LastPage, "a page the tab doesn't have is none")
	assert.Empty(t, odd.LastRepo, "a folder that isn't an absolute or ~ path is none")
	assert.Equal(t, integrationprefs.ReleaseSortNewest, odd.ReleaseSort, "an order isn't matched ignoring case")
	assert.Equal(t, integrationprefs.ReleaseSortNewest, integrationprefs.DecodeReleaseSort("oldest"),
		"an order the page doesn't have is newest")
	assert.Equal(t, integrationprefs.DepsSortOldest, odd.DepsSort, "an order isn't matched ignoring case")
	assert.Equal(t, integrationprefs.DepsSortOldest, integrationprefs.DecodeDepsSort("newest"),
		"an order the page doesn't have is oldest")
}

func TestEncodeReleaseSort(t *testing.T) {
	t.Parallel()

	for _, sort := range []integrationprefs.ReleaseSort{
		integrationprefs.ReleaseSortNewest, integrationprefs.ReleaseSortName, integrationprefs.ReleaseSortCommits,
	} {
		stored, err := integrationprefs.EncodeReleaseSort(sort)
		require.NoError(t, err)
		assert.Equal(t, sort, integrationprefs.DecodeReleaseSort(stored), "%s round-trips", sort)
	}

	for _, sort := range []integrationprefs.ReleaseSort{"", "oldest", "Name"} {
		_, err := integrationprefs.EncodeReleaseSort(sort)
		require.ErrorIs(t, err, integrationprefs.ErrInvalidReleaseSort, "%q", sort)
	}
}

func TestEncodeDepsSort(t *testing.T) {
	t.Parallel()

	for _, sort := range []integrationprefs.DepsSort{
		integrationprefs.DepsSortOldest, integrationprefs.DepsSortName, integrationprefs.DepsSortModules,
	} {
		stored, err := integrationprefs.EncodeDepsSort(sort)
		require.NoError(t, err)
		assert.Equal(t, sort, integrationprefs.DecodeDepsSort(stored), "%s round-trips", sort)
	}

	for _, sort := range []integrationprefs.DepsSort{"", "newest", "commits", "Modules"} {
		_, err := integrationprefs.EncodeDepsSort(sort)
		require.ErrorIs(t, err, integrationprefs.ErrInvalidDepsSort, "%q", sort)
	}
}

func TestEncodeLastPage(t *testing.T) {
	t.Parallel()

	for _, page := range []integrationprefs.ScriptsPage{
		integrationprefs.PageRelease, integrationprefs.PageHooks, integrationprefs.PageScripts, integrationprefs.PageDeps,
		integrationprefs.PageRuns,
	} {
		stored, err := integrationprefs.EncodeLastPage(page)
		require.NoError(t, err)
		assert.Equal(t, page, integrationprefs.DecodeLastPage(stored), "%s round-trips", page)
	}

	for _, page := range []integrationprefs.ScriptsPage{integrationprefs.PageNone, "settings", "Release"} {
		_, err := integrationprefs.EncodeLastPage(page)
		require.ErrorIs(t, err, integrationprefs.ErrInvalidPage, "%q", page)
	}
}

func TestEncodeLastRepo(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"", "~/projects/example-repo", "/Volumes/work/example-repo", "~/projects/naïve repo"} {
		stored, err := integrationprefs.EncodeLastRepo(dir)
		require.NoError(t, err, "%q", dir)
		assert.Equal(t, dir, integrationprefs.DecodeLastRepo(stored), "%q round-trips", dir)
	}

	for name, dir := range map[string]string{
		"relative":     "projects/example-repo",
		"another home": "~other/example-repo",
		"two lines":    "~/projects/a\n~/projects/b",
		"a control":    "~/projects/a\x1b[2J",
		"not UTF-8":    "~/projects/\xff",
		"too long":     "/" + strings.Repeat("a", 4096),
	} {
		_, err := integrationprefs.EncodeLastRepo(dir)
		require.ErrorIs(t, err, integrationprefs.ErrInvalidRepo, name)
		assert.Empty(t, integrationprefs.DecodeLastRepo(dir), "%s reads as none", name)
	}
}

func TestTheSectionsTheUserOpenedOrFolded(t *testing.T) {
	t.Parallel()

	got := integrationprefs.Decode(map[string]string{
		integrationprefs.KeySections: `{"hooks.ready":false,"scripts.magex":true,"release.upToDate":true,` +
			`"deps.fresh":false,"hooks.someday":true,"scripts.t3":"x"}`,
	})
	assert.Equal(t, map[integrationprefs.ScriptsSection]bool{
		integrationprefs.SectionHooksReady: false, integrationprefs.SectionScriptsMagex: true,
		integrationprefs.SectionReleaseUpToDate: true, integrationprefs.SectionDepsFresh: false,
	}, got.Sections, "a section the tab doesn't have is dropped")

	for _, odd := range []string{"", "[]", "not json", `{"hooks.ready":"no"}`} {
		assert.Empty(t, integrationprefs.DecodeSections(odd), odd)
	}

	stored, err := integrationprefs.EncodeSections(map[integrationprefs.ScriptsSection]bool{
		integrationprefs.SectionScriptsYours: false, integrationprefs.SectionHooksOff: true,
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"scripts.yours":false,"hooks.off":true}`, stored)

	stored, err = integrationprefs.EncodeSections(nil)
	require.NoError(t, err)
	assert.Empty(t, stored, "none is stored as nothing")

	_, err = integrationprefs.EncodeSections(map[integrationprefs.ScriptsSection]bool{"hooks.someday": true})
	require.ErrorIs(t, err, integrationprefs.ErrInvalidSection)

	for _, section := range integrationprefs.Sections() {
		assert.True(t, section.Valid(), section)
	}
}

func TestShowRunsStartsOff(t *testing.T) {
	t.Parallel()

	assert.False(t, integrationprefs.Decode(nil).ShowRuns, "a run shows beside the scripts only when asked")
	assert.True(t, integrationprefs.Decode(map[string]string{integrationprefs.KeyShowRuns: "true"}).ShowRuns)
	assert.False(t, integrationprefs.Decode(map[string]string{integrationprefs.KeyShowRuns: "yes"}).ShowRuns)
}

func TestAHiddenUpdateNoticeRoundTrips(t *testing.T) {
	t.Parallel()

	until := time.Date(2026, 6, 16, 12, 0, 0, 0, time.FixedZone("CEST", 2*60*60))

	stored, err := integrationprefs.EncodeUpdateHidden(integrationprefs.UpdateHidden{Version: "1.33.0", Until: until})
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":"1.33.0","until":"2026-06-16T10:00:00Z"}`, stored, "stored in UTC")

	got := integrationprefs.Decode(map[string]string{integrationprefs.KeyUpdateHidden(integrationprefs.MageX): stored})
	assert.Equal(t, "1.33.0", got.UpdateHidden[integrationprefs.MageX].Version)
	assert.True(t, until.Equal(got.UpdateHidden[integrationprefs.MageX].Until), "the same moment comes back")
	assert.Zero(t, got.UpdateHidden[integrationprefs.GoPreCommit], "the other tool hides nothing")

	for _, version := range []string{"v1.33.0", "1.33.0-rc.1"} {
		_, err = integrationprefs.EncodeUpdateHidden(integrationprefs.UpdateHidden{Version: version, Until: until})
		require.NoError(t, err, "%q is a version", version)
	}
}

func TestAHiddenUpdateNoticeNeedsAVersion(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"", "latest", "1.33", "1.33.0 ", "1.33.0\n"} {
		_, err := integrationprefs.EncodeUpdateHidden(integrationprefs.UpdateHidden{Version: version, Until: time.Now()})
		require.ErrorIs(t, err, integrationprefs.ErrInvalidVersion, "%q", version)
	}
}

func TestAnUnreadableHiddenUpdateNoticeHidesNothing(t *testing.T) {
	t.Parallel()

	for _, stored := range []string{
		"", "yes", "[]", `{"version":1}`, `{"version":"soon","until":"2026-06-16T10:00:00Z"}`,
		`{"version":"1.33.0","until":"tomorrow"}`,
	} {
		assert.Zero(t, integrationprefs.DecodeUpdateHidden(stored), "%q", stored)
	}

	got := integrationprefs.Decode(map[string]string{
		integrationprefs.KeyUpdateHidden(integrationprefs.GoPreCommit): "{",
		integrationprefs.KeyUpdateHidden(integrationprefs.Scripts):     `{"version":"1.0.0"}`,
	})
	assert.Len(t, got.UpdateHidden, len(integrationprefs.Tools()), "every tool has an entry, and nothing else")
	assert.Zero(t, got.UpdateHidden[integrationprefs.GoPreCommit])
	assert.NotContains(t, got.UpdateHidden, integrationprefs.Scripts, "the scripts are no tool")
}

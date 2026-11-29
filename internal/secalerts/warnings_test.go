package secalerts

import (
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/prefs/prefval"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// unkeyed is us without the keys their warnings are hidden by, as a test writes them.
func unkeyed(us []Unreadable) []Unreadable {
	out := make([]Unreadable, 0, len(us))

	for _, u := range us {
		u.Key = ""
		out = append(out, u)
	}

	return out
}

// unkeyedScope is p without the key its warning is hidden by.
func unkeyedScope(p ScopeProblem) ScopeProblem {
	p.Key = ""

	return p
}

// withPermission is a Dependabot answer listed with no alert open, the viewer's access as
// GitHub words it (null for "").
func withPermission(word string) gqlRepo {
	answer := listedRepo(true)
	value := "null"

	if word != "" {
		value = `"` + word + `"`
	}

	answer.data = []byte(`{"isArchived": false, "viewerPermission": ` + value + `, "defaultBranchRef": null, ` +
		`"vulnerabilityAlerts": {"totalCount": 0, "pageInfo": {"hasNextPage": false}, "nodes": []}}`)

	return answer
}

// notFound is GitHub's answer to a secret scanning read it shows only to admins.
func notFound() restAnswer {
	return restAnswer{status: http.StatusNotFound, body: `{"message": "Not Found"}`}
}

func TestTheViewersAccessIsKeptOnTheRepositorysDependabotRow(t *testing.T) {
	t.Parallel()

	for word, want := range map[string]Permission{
		"ADMIN": PermissionAdmin, "MAINTAIN": PermissionMaintain, "WRITE": PermissionWrite, "TRIAGE": PermissionTriage,
		"READ": PermissionRead, "": PermissionUnknown, "OWNER": PermissionUnknown,
	} {
		assert.Equal(t, want, permissionOf(word), word)
	}

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), withPermission("WRITE"))
	r.sweep(t)

	assert.Equal(t, PermissionWrite, r.capOf(t, exampleRepo(), ListDependabot).permission)
	assert.Equal(t, PermissionUnknown, r.capOf(t, exampleRepo(), ListSecretScanning).permission, "on the Dependabot row alone")

	r.gh.setGQL(exampleRepo(), gqlRepo{data: []byte("null"), errs: []map[string]any{{
		"type": "NOT_FOUND", "path": []any{"r0"}, "message": "Could not resolve to a Repository",
	}}})
	r.sweep(t)
	assert.Equal(t, PermissionWrite, r.capOf(t, exampleRepo(), ListDependabot).permission,
		"a repository GitHub couldn't resolve keeps the last access read")
}

func TestASecretScanningRefusalWhereTheViewerIsntAnAdminIsExpected(t *testing.T) {
	t.Parallel()

	admin, writer, reader, unknown := name(acmeOrg, "admin-repo"), name(acmeOrg, "write-repo"), name(acmeOrg, "read-repo"),
		name(acmeOrg, "unknown-repo")
	r := newRig(t, admin, writer, reader, unknown)

	for repoName, word := range map[repo.Name]string{admin: "ADMIN", writer: "WRITE", reader: "READ", unknown: ""} {
		r.gh.setGQL(repoName, withPermission(word))
		r.gh.setREST(callSecret, repoName, notFound())
	}

	r.gh.setREST(callCode, reader, notFound())
	r.checkNow(t)

	st := r.status(t)

	warned, quiet := make([]string, 0, len(st.Unreadable)), make([]string, 0, len(st.AdminOnly))
	for _, u := range st.Unreadable {
		warned = append(warned, u.Name+" "+string(u.List))
	}

	for _, u := range st.AdminOnly {
		quiet = append(quiet, u.Name+" "+string(u.List))
	}

	assert.ElementsMatch(t, []string{
		"admin-repo secret-scanning", "unknown-repo secret-scanning", "read-repo code-scanning",
	}, warned, "an admin's refusal, one whose access no read said, and code scanning's stay warnings")
	assert.ElementsMatch(t, []string{"write-repo secret-scanning", "read-repo secret-scanning"}, quiet,
		"where only admins see them, a refusal is expected")
	assert.Equal(t, ReadRefused, r.capOf(t, writer, ListSecretScanning).read, "never read as clean")

	for _, l := range st.Lists {
		if l.List == ListSecretScanning {
			assert.Equal(t, 4, l.Unreadable, "every list that couldn't be read still counts, its warning or not")
		}
	}
}

func TestARowSaysItsSecretScanningIsForAdminsAlone(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	answer := withPermission("WRITE")
	answer.data = []byte(`{"isArchived": false, "viewerPermission": "WRITE", "defaultBranchRef": null, ` +
		`"vulnerabilityAlerts": {"totalCount": 1, "pageInfo": {"hasNextPage": false}, "nodes": [` +
		depAlert(1, netGHSA, "HIGH", "golang.org/x/net") + `]}}`)
	r.gh.setGQL(exampleRepo(), answer)
	r.gh.setREST(callSecret, exampleRepo(), notFound())
	r.checkNow(t)

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, []List{ListSecretScanning}, row.AdminOnly,
		"the generic secrets aren't read where secret scanning can't be")

	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })
	row = rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, []List{ListSecretScanning}, row.AdminOnly)
}

func TestAWarningHiddenStaysHiddenUntilWhatItSaysChanges(t *testing.T) {
	t.Parallel()

	locked, other := name(acmeOrg, "locked-repo"), name(acmeOrg, "other-repo")
	r := newRig(t, locked, other)
	r.gh.setREST(callCode, locked, restAnswer{status: http.StatusForbidden, body: githubtest.AlertsNotAccessible})
	r.gh.setREST(callCode, other, restAnswer{status: http.StatusForbidden, body: githubtest.AlertsNotAccessible})
	r.checkNow(t)

	st := r.status(t)
	require.Len(t, st.Unreadable, 2)
	assert.Zero(t, st.Hidden)

	key := st.Unreadable[0].Key
	assert.True(t, validWarningKey(key), key)

	st, err := r.svc.SetWarningsHidden(t.Context(), []string{key}, true)
	require.NoError(t, err)
	assert.Equal(t, 1, st.Hidden)
	assert.True(t, st.Unreadable[0].Hidden)
	assert.False(t, st.Unreadable[1].Hidden)

	r.restart()
	assert.True(t, r.status(t).Unreadable[0].Hidden, "remembered on this Mac")

	// It reads, then is refused again the same way: it shows again.
	r.gh.setREST(callCode, locked, list(`W/"ok"`))
	r.checkNow(t)
	assert.Len(t, r.status(t).Unreadable, 1)

	r.gh.setREST(callCode, locked, restAnswer{status: http.StatusForbidden, body: githubtest.AlertsNotAccessible})
	r.checkNow(t)

	st = r.status(t)
	require.Len(t, st.Unreadable, 2)
	assert.Zero(t, st.Hidden, "a warning whose list's state changed shows again")

	// Hidden again, then GitHub's words change: it shows again.
	key = st.Unreadable[1].Key
	_, err = r.svc.SetWarningsHidden(t.Context(), []string{key}, true)
	require.NoError(t, err)

	r.gh.setREST(callCode, other, restAnswer{status: http.StatusForbidden, body: `{"message": "Something else"}`})
	r.checkNow(t)
	assert.Zero(t, r.status(t).Hidden, "and so does one GitHub words otherwise")

	stored, _, err := r.svc.prefs.Get(t.Context(), KeyHiddenWarnings)
	require.NoError(t, err)

	kept, _ := prefval.List[string](stored)
	assert.Empty(t, kept, "the keys of warnings no longer raised are forgotten")
}

func TestAWarningShowsAgainOnShow(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callSecret, exampleRepo(), restAnswer{
		status: http.StatusForbidden, body: githubtest.AlertsNotAccessible,
		headers: map[string]string{"X-OAuth-Scopes": "read:org", "X-Accepted-OAuth-Scopes": "repo, security_events"},
	})
	r.sweep(t)

	st := r.status(t)
	require.Len(t, st.Scopes, 1)

	keys := make([]string, 0, 1+len(st.Unreadable))
	keys = append(keys, st.Scopes[0].Key)

	for _, u := range st.Unreadable {
		keys = append(keys, u.Key)
	}

	st, err := r.svc.SetWarningsHidden(t.Context(), keys, true)
	require.NoError(t, err)
	assert.True(t, st.Scopes[0].Hidden, "the scope warning hides the same way")
	assert.Equal(t, len(keys), st.Hidden)

	st, err = r.svc.SetWarningsHidden(t.Context(), keys, false)
	require.NoError(t, err)
	assert.Zero(t, st.Hidden)
	assert.False(t, slices.ContainsFunc(st.Unreadable, func(u Unreadable) bool { return u.Hidden }))
}

func TestHidingRefusesWhatIsntAWarningsKey(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())

	for _, bad := range []string{"", "x", "unreadable:zz", "other:" + "00112233445566778899aabbccddeeff"} {
		_, err := r.svc.SetWarningsHidden(t.Context(), []string{bad}, true)
		require.ErrorIs(t, err, ErrBadWarning, bad)
	}

	st, err := r.svc.SetWarningsHidden(t.Context(), []string{warningKey("unreadable", "gone")}, true)
	require.NoError(t, err, "a key no warning has now is left out")
	assert.Zero(t, st.Hidden)
}

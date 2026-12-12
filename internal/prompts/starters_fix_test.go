package prompts

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// sampleFork is the fork the fix tests' outside contributor opened its pull request from.
const sampleFork = "octo-contributor/example-repo"

// teammateData is prompt data for a teammate's pull request 7, from a branch in the
// repository itself, in a clone whose remote is origin.
func teammateData() Data {
	d := prData()
	d.Author, d.Owner, d.RepoName = "octo-teammate", "acme-org", "example-repo"
	d.Branch, d.HeadRepo, d.Remote = "fix-widget", d.Repo, "origin"
	d.HeadCommit = sampleHeadCommit

	return d
}

// forkPRData is prompt data for an outside contributor's pull request 7 from the main of
// their fork, which lets maintainers push to it, launched with the restriction lifted.
func forkPRData() Data {
	d := teammateData()
	d.Author, d.Branch, d.HeadRepo = "octo-contributor", "main", sampleFork
	d.IsFork, d.MaintainerCanModify, d.OutsideContributor, d.FullAccessOverride = true, true, true, true

	return d
}

// TestFixPRGoldens pins the Fix starter's text for a teammate's pull request in a worktree
// at its head and in the clone, and for an outside contributor's from a fork, with the
// restriction lifted and its author letting maintainers push, and without the override.
// Rewrite them with go test ./internal/prompts -run TestFixPRGoldens -update.
func TestFixPRGoldens(t *testing.T) {
	t.Parallel()

	noOverride := forkPRData()
	noOverride.FullAccessOverride = false

	tests := []struct {
		name string
		data Data
	}{
		{name: "fix PR in a worktree at the head", data: teammateData().WithSession(true, true)},
		{name: "fix PR in the clone", data: teammateData()},
		{name: "fix PR from a fork with maintainer edits", data: forkPRData().WithSession(true, false)},
		{name: "fix PR from a fork without the override", data: noOverride.WithSession(true, true)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := starterTemplate(t, StarterFixPR).Render(tt.data)
			require.NoError(t, err)

			path := goldenPath(tt.name)
			if *update {
				writeGolden(t, path, got)
			}

			want, err := os.ReadFile(path) //nolint:gosec // a fixed case name under testdata
			require.NoError(t, err)
			assert.Equal(t, string(want), got)
		})
	}
}

// TestFixPRAsksForItsListUnderTheMarker checks that the Fix starter, filled in for every
// sample it launches on, holds the marker alone on a line, so a launch with it is a fix
// pass, and that the prompt is one (Prompt.FixPass), where no other starter is: a batch's, for a
// repository's alerts, shows its checklist under the marker too, never on a pull request.
func TestFixPRAsksForItsListUnderTheMarker(t *testing.T) {
	t.Parallel()

	tmpl := starterTemplate(t, StarterFixPR)

	for _, data := range sampleVariants(item.KindPR) {
		out, err := tmpl.Render(data)
		require.NoError(t, err)
		assert.True(t, fixlist.InPrompt(out), "the marker is a line of its own:\n%s", out)
		assert.Contains(t, out, "\n"+fixlist.Marker+"\n")
		assert.NotContains(t, out, "`"+fixlist.Marker, "the marker is never a command")
	}

	for _, st := range Starters() {
		assert.Equal(t, st.Key == StarterFixPR || st.Key == StarterFixRepositoryAlerts, fixlist.InPrompt(st.Body), st.Key)
	}

	review, err := starterTemplate(t, StarterReviewPR).Render(teammateData().WithSession(true, true))
	require.NoError(t, err)
	assert.False(t, fixlist.InPrompt(review), "Review asks for no fix list")
	assert.NotContains(t, review, fixlist.Marker)
}

// TestFixPRAsksForTheRatingsTheAppReads checks the lines the Fix starter shows its agent for
// an issue left for the author read back rated, one blocking and one minor, and that it asks
// for the recommendation each verdict of the app's names.
func TestFixPRAsksForTheRatingsTheAppReads(t *testing.T) {
	t.Parallel()

	var shown []string

	for line := range strings.Lines(fixPRBody) {
		if strings.HasPrefix(line, "- [ ] The issue — for the author") {
			shown = append(shown, strings.TrimSpace(line))
		}
	}

	list := fixlist.Parse(fixlist.Marker + "\n" + strings.Join(shown, "\n"))
	require.Len(t, list.Items, 2, "a line for each rating")
	assert.Equal(t, []fixlist.Severity{fixlist.SeverityBlocking, fixlist.SeverityMinor},
		[]fixlist.Severity{list.Items[0].Severity, list.Items[1].Severity})
	assert.Equal(t, fixlist.VerdictRequestChanges, list.Verdict())

	for _, verdict := range []string{"request changes", "approve with notes", "approve"} {
		assert.Contains(t, fixPRBody, `"Recommendation: `+verdict+`"`)
	}
}

// TestFixPRPushesOnlyWhereItMay renders the Fix starter for each kind of pull request it
// can launch on and checks the one push it allows: to the clone's remote for a branch in
// the repository itself, to the fork for an outside contributor's pull request the user
// lifted the restriction on and whose author lets maintainers push, and nowhere otherwise.
func TestFixPRPushesOnlyWhereItMay(t *testing.T) {
	t.Parallel()

	tmpl := starterTemplate(t, StarterFixPR)

	with := func(edit func(*Data)) Data {
		d := teammateData()
		edit(&d)

		return d
	}
	fork := func(edit func(*Data)) Data {
		d := forkPRData()
		edit(&d)

		return d
	}

	const (
		remotePush = "git push origin HEAD:refs/heads/fix-widget"
		forkPush   = "git push https://github.com/" + sampleFork + ".git HEAD:refs/heads/main"
		sshPush    = "git push git@github.com:" + sampleFork + ".git HEAD:refs/heads/main"
	)

	tests := []struct {
		name string
		data Data

		// push is the one push the prompt gives, "" for none, and says what it says instead.
		push string
		says string
	}{
		{name: "a teammate's branch", data: teammateData(), push: remotePush},
		{
			name: "a trusted bot's branch", data: with(func(d *Data) { d.IsBot, d.Author = true, "dependabot" }),
			push: remotePush, says: "the bot stops rebasing it",
		},
		{
			name: "an outside contributor's branch, as it stands",
			data: with(func(d *Data) { d.OutsideContributor = true }),
			says: "push nothing: this pull request comes from a fork or from outside the repository's members",
		},
		{
			name: "an outside contributor's branch in the repository, the restriction lifted",
			data: with(func(d *Data) { d.OutsideContributor, d.FullAccessOverride = true, true }), push: remotePush,
		},
		{name: "a fork whose author lets maintainers push, the restriction lifted", data: forkPRData(), push: forkPush},
		{
			name: "a member's own fork that lets maintainers push",
			data: fork(func(d *Data) { d.OutsideContributor, d.FullAccessOverride = false, false }), push: forkPush,
		},
		{
			name: "a member's own fork that doesn't let maintainers push",
			data: fork(func(d *Data) { d.OutsideContributor, d.FullAccessOverride, d.MaintainerCanModify = false, false, false }),
			says: "push nothing: the branch is in the author's fork, " + sampleFork + ", which doesn't let maintainers push to it",
		},
		{
			name: "a fork, as it stands", data: fork(func(d *Data) { d.FullAccessOverride = false }),
			says: "push nothing: this pull request comes from a fork or from outside the repository's members",
		},
		{
			name: "a fork whose author doesn't let maintainers push",
			data: fork(func(d *Data) { d.MaintainerCanModify = false }),
			says: "push nothing: the branch is in the author's fork, " + sampleFork + ", which doesn't let maintainers push to it",
		},
		{
			name: "a fork this launch couldn't find", data: fork(func(d *Data) { d.HeadRepo = "" }),
			says: "push nothing: the branch is in the author's fork, which this launch couldn't find",
		},
		{
			name: "a fork whose name isn't a repository's", data: fork(func(d *Data) { d.HeadRepo = "octo/x;$(id)" }),
			says: "push nothing: the branch is in the author's fork, which this launch couldn't find",
		},
		{
			name: "a branch not known yet", data: with(func(d *Data) { d.Branch = "" }),
			says: "push nothing: the pull request's head branch isn't known yet",
		},
		{
			name: "a branch that isn't plain", data: with(func(d *Data) { d.Branch = hostileBranch }),
			says: "push nothing: the pull request's head branch, as GitHub reports it, isn't a plain name",
		},
		{
			name: "a fork's branch that isn't plain", data: fork(func(d *Data) { d.Branch = "ma\u200ein" }),
			says: "push nothing: the pull request's head branch, as GitHub reports it, isn't a plain name",
		},
		{
			name: "a remote that isn't plain", data: with(func(d *Data) { d.Remote = "up stream" }),
			says: "push nothing: the clone's remote for the repository has a name that isn't plain",
		},
		{
			name: "a fork, whatever the clone's remote", data: fork(func(d *Data) { d.Remote = "up stream" }),
			push: forkPush,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, session := range []Data{tt.data.WithSession(true, true), tt.data.WithSession(true, false), tt.data} {
				out, err := tmpl.Render(session)
				require.NoError(t, err)
				assertFixPush(t, out, tt.push, tt.says)

				if tt.push == forkPush {
					assert.Contains(t, out, "`"+sshPush+"`", "or over SSH")
				}
			}
		})
	}
}

// assertFixPush checks the Fix starter, as filled in, gives push as its one push, as one
// command of plain shell words, or no push at all for "", says what says says, and never
// forces a push.
func assertFixPush(t *testing.T, out, push, says string) {
	t.Helper()

	assert.NotContains(t, out, "--force")
	assert.Contains(t, out, "Never force-push")

	if says != "" {
		assert.Contains(t, out, says)
	}

	if push == "" {
		assert.NotContains(t, out, "git push", "it pushes nothing")

		return
	}

	got := command(t, out, "git push ", "`")
	assert.Equal(t, push, got)
	assert.Equal(t, strings.Fields(push), shellWords(t, got))
}

// TestFixPRAsksForWhatTheDescriptionNeedsUnderItsMarker checks the Review & fix starter asks
// its agent to amend the description, never to list it as an issue, under a marker of its
// own, as plain text, and that the line it shows reads back as one to add.
func TestFixPRAsksForWhatTheDescriptionNeedsUnderItsMarker(t *testing.T) {
	t.Parallel()

	out, err := starterTemplate(t, StarterFixPR).Render(teammateData().WithSession(true, true))
	require.NoError(t, err)
	assert.Contains(t, out, "\n"+fixlist.AmendMarker+"\n")
	assert.NotContains(t, out, "`"+fixlist.AmendMarker, "the marker is never a command")
	assert.Contains(t, out, "The pull request's description is no issue for the list")

	var shown string

	for line := range strings.Lines(fixPRBody) {
		if strings.HasPrefix(line, "- What it gets wrong") {
			shown = strings.TrimSpace(line)
		}
	}

	list := fixlist.Parse(fixlist.Marker + "\nNothing to fix.\n\n" + fixlist.AmendMarker + "\n" + shown + "\n")
	assert.Equal(t, []fixlist.Amendment{{Text: strings.TrimPrefix(shown, "- ")}}, list.Amendments)
}

// TestFixPRResolvesConflictsByMergingTheBase checks the Review & fix starter, filled in for
// every sample it launches on, has its agent look for conflicts with the base branch while
// it reviews, list them first, and resolve them before any other fix by merging the base
// in, never by a rebase, which would rewrite the branch's commits and need a force-push; and
// that conflicts only the author can decide are left to them, blocking, the merge undone.
func TestFixPRResolvesConflictsByMergingTheBase(t *testing.T) {
	t.Parallel()

	tmpl := starterTemplate(t, StarterFixPR)

	for _, data := range sampleVariants(item.KindPR) {
		out, err := tmpl.Render(data)
		require.NoError(t, err)

		check := strings.Index(out, " --json mergeable,baseRefName`")
		merge := strings.Index(out, "merge it into the head, never rebasing")

		require.NotEqual(t, -1, check, "it looks for conflicts:\n%s", out)
		assert.Less(t, check, strings.Index(out, "\n"+fixlist.Marker+"\n"), "while it reviews, before its list")
		assert.Contains(t, out, "Conflicts with the base branch are an issue for the list, the first.")
		require.NotEqual(t, -1, merge, "it merges the base in:\n%s", out)
		assert.Less(t, merge, strings.Index(out, "Fix the issues one at a time"), "before any other fix")
		assert.Contains(t, out, "`git merge --abort` and leave the conflicts unticked for the author, rated blocking.")
		assert.Contains(t, out, "Never force-push, and never rewrite a commit already on the branch.")
	}
}

// TestFixPRWaitsForTheChecksOnGitHub checks the Review & fix starter, filled in for every
// sample it launches on, has its agent read the pull request's checks on GitHub while it
// reviews, waiting for those still running before its list, which lists each that fails;
// wait after its push for the checks the push started, on its own commit; and never
// recommend an approval while a required check fails or still runs.
func TestFixPRWaitsForTheChecksOnGitHub(t *testing.T) {
	t.Parallel()

	tmpl := starterTemplate(t, StarterFixPR)

	for _, data := range sampleVariants(item.KindPR) {
		out, err := tmpl.Render(data)
		require.NoError(t, err)

		checks := "`gh pr checks " + strconv.Itoa(data.Number) + " --repo " + data.Repo
		list := strings.Index(out, "\n"+fixlist.Marker+"\n")
		read := strings.Index(out, checks+"`")
		wait := strings.Index(out, checks+" --watch`")
		head := strings.Index(out, " --json headRefOid` shows your last commit")

		require.NotEqual(t, -1, read, "it reads the checks:\n%s", out)
		assert.Less(t, read, list, "while it reviews, before its list")
		require.NotEqual(t, -1, wait, "it waits for them:\n%s", out)
		assert.Less(t, wait, list, "before its list")
		assert.Contains(t, out, "`gh run view <run-id> --repo "+data.Repo+" --log-failed`")
		assert.Contains(t, out, "Each check that fails is an issue for the list")

		require.NotEqual(t, -1, head, "after its push, it waits for its own commit:\n%s", out)
		assert.Less(t, strings.Index(out, "\n4. "), head, "in step 4")
		assert.Less(t, head, strings.LastIndex(out, checks+" --watch`"), "then for its checks")
		assert.Less(t, head, strings.Index(out, "\n5. "), "before its last message")
		assert.Contains(t, out, "Never recommend approving while a required check fails or is still running.")
		assert.Contains(t, out, "Never force-push, and never rewrite a commit already on the branch.")
	}
}

// TestReviewAndFixsFirstNamesAreBroughtUpToDate checks a library whose copy of the Review &
// fix starter still has the names it first shipped with, Fix, takes the names that lead
// with the review, while names the user changed stay theirs, and so do the first names
// while another prompt has the new nickname.
func TestReviewAndFixsFirstNamesAreBroughtUpToDate(t *testing.T) {
	t.Parallel()

	s, db := seeded(t, nil)
	fix := byNickname(t, s, "Review & fix")
	require.Equal(t, "Review a pull request and fix what it needs", fix.Name)

	rename := func(name, nickname string) {
		t.Helper()

		testutil.Exec(t, db, "UPDATE prompts SET name = ?, nickname = ? WHERE id = ?", name, nickname, fix.ID)
		require.NoError(t, Seed(t.Context(), s.store))
	}

	rename("Review and fix a pull request", "Fix")

	got := byNickname(t, s, "Review & fix")
	assert.Equal(t, fix.ID, got.ID, "the first names, untouched, take the new ones")
	assert.Equal(t, "Review a pull request and fix what it needs", got.Name)

	rename("My own fixer", "Fix")
	assert.Equal(t, "My own fixer", byNickname(t, s, "Fix").Name, "a title the user changed keeps both names")

	review := byNickname(t, s, "Review")
	testutil.Exec(t, db, "UPDATE prompts SET nickname = 'Review & fix' WHERE id = ?", review.ID)
	testutil.Exec(t, db, "UPDATE prompts SET nickname = 'Fix', name = 'Review and fix a pull request' WHERE id = ?", fix.ID)
	require.NoError(t, Seed(t.Context(), s.store), "a nickname another prompt has never fails the seed")
	assert.Equal(t, fix.ID, byNickname(t, s, "Fix").ID, "the first names stay while the new nickname is taken")
}

// TestTheFixStartedReplysFirstTextIsBroughtUpToDate checks a library whose Fix started reply
// still holds its first text, which said the fixes were listed in the description, takes
// the text a comment posted as the review starts needs, its nickname kept, while a copy the
// user changed stays theirs.
func TestTheFixStartedReplysFirstTextIsBroughtUpToDate(t *testing.T) {
	t.Parallel()

	s, db := seeded(t, nil)
	reply := byNickname(t, s, "Fix started")
	require.Equal(t, replyFixStartedBody, reply.Body)

	testutil.Exec(t, db, "UPDATE prompts SET body = ?, nickname = 'Claim' WHERE id = ?", replyFixStartedBodyV1, reply.ID)
	require.NoError(t, Seed(t.Context(), s.store))

	got := byNickname(t, s, "Claim")
	assert.Equal(t, replyFixStartedBody, got.Body, "the earlier text, untouched, takes the new one")
	assert.Contains(t, got.Body, "I'm reviewing this now", "worded to hold whatever the review finds")

	const own = "On it, @{{.Author}}.\n"

	testutil.Exec(t, db, "UPDATE prompts SET body = ? WHERE id = ?", own, reply.ID)
	require.NoError(t, Seed(t.Context(), s.store))
	assert.Equal(t, own, byNickname(t, s, "Claim").Body, "the user's own text stays")
}

package advisories

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The test's advisory: its private fork, the repository it is for, and its ID.
const (
	testFork = "acme-org/example-repo-ghsa-2c3f-4g5h-6j7m"
	testRepo = "acme-org/example-repo"
	testGHSA = "GHSA-2c3f-4g5h-6j7m"
)

// fixTag is the release with the tests' fix.
const fixTag = "v1.2.1"

// The fake's names for GitHub's requests.
const (
	callAdvisory = "advisory"
	callComments = "comments"
	callPulls    = "pulls"
	callReleases = "releases"
	callAccept   = "accept"
	callComment  = "comment"
	callVersions = "versions"
	callPublish  = "publish"
)

// The times of the tests: now, and when the advisory last changed.
var (
	testNow   = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test value
	changedAt = testNow.Add(-24 * time.Hour)                  //nolint:gochecknoglobals // a fixed test value
)

// fakeGitHub holds one advisory, its comments, its fork's pull requests, and the newest
// release, answers 304 to the ETag it gave last, and counts what it is asked.
type fakeGitHub struct {
	mu    sync.Mutex
	calls githubtest.Calls

	advisory *github.RepoAdvisory
	comments []github.AdvisoryComment
	pulls    []github.ForkPull
	release  *github.LatestRelease

	// advisoryErr, pullsErr, and writeErr fail the read of the advisory, that of the fork's
	// pull requests, and any write.
	advisoryErr error
	pullsErr    error
	writeErr    error

	// purposes are what each request was sent for.
	purposes []github.Purpose
	posted   []string

	// set are the packages the last change of the versions sent.
	set []github.AdvisoryPackage

	// changes counts the changes of the advisory.
	changes int
}

func (g *fakeGitHub) FetchAdvisory(
	ctx context.Context, _ github.Token, ref github.AdvisoryRef, etag string,
) (*github.RepoAdvisory, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callAdvisory+" "+ref.String())

	switch {
	case g.advisoryErr != nil:
		return nil, g.advisoryErr
	case etag != "" && etag == g.advisory.ETag:
		return nil, github.ErrNotModified
	}

	out := *g.advisory

	return &out, nil
}

func (g *fakeGitHub) FetchAdvisoryComments(
	ctx context.Context, _ github.Token, _ github.AdvisoryRef, etag string,
) (*github.AdvisoryComments, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callComments)

	tag := `"c` + strconv.Itoa(len(g.comments)) + `"`
	if etag == tag {
		return nil, github.ErrNotModified
	}

	return &github.AdvisoryComments{Comments: slices.Clone(g.comments), ETag: tag}, nil
}

func (g *fakeGitHub) FetchForkPulls(ctx context.Context, _ github.Token, _ repo.Name, _ string) (*github.ForkPulls, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callPulls)

	if g.pullsErr != nil {
		return nil, g.pullsErr
	}

	return &github.ForkPulls{Pulls: slices.Clone(g.pulls)}, nil
}

func (g *fakeGitHub) FetchLatestReleases(
	ctx context.Context, _ github.Token, repos []repo.Name,
) (map[string]github.LatestRelease, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callReleases)

	if g.release == nil {
		return map[string]github.LatestRelease{}, nil
	}

	return map[string]github.LatestRelease{repos[0].Key(): *g.release}, nil
}

func (g *fakeGitHub) AcceptAdvisory(ctx context.Context, _ github.Token, _ github.AdvisoryRef) (*github.RepoAdvisory, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callAccept)

	if g.writeErr != nil {
		return nil, g.writeErr
	}

	g.advisory.State, g.advisory.ETag, g.advisory.UpdatedAt = github.AdvisoryDraft, `"a2"`, testNow
	out := *g.advisory
	out.ETag = ""

	return &out, nil
}

func (g *fakeGitHub) AddAdvisoryComment(
	ctx context.Context, _ github.Token, _ github.AdvisoryRef, body string,
) (*github.AdvisoryComment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callComment)

	if g.writeErr != nil {
		return nil, g.writeErr
	}

	g.posted = append(g.posted, body)
	c := github.AdvisoryComment{ID: int64(len(g.comments) + 1), Author: "octo-user", Body: body, CreatedAt: testNow}
	g.comments = append(g.comments, c)

	return &c, nil
}

func (g *fakeGitHub) SetAdvisoryPackages(
	ctx context.Context, _ github.Token, _ github.AdvisoryRef, packages []github.AdvisoryPackage,
) (*github.RepoAdvisory, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callVersions)

	if g.writeErr != nil {
		return nil, g.writeErr
	}

	g.set, g.advisory.Packages = packages, packages

	return g.changed(), nil
}

func (g *fakeGitHub) PublishAdvisory(ctx context.Context, _ github.Token, _ github.AdvisoryRef) (*github.RepoAdvisory, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked(ctx, callPublish)

	if g.writeErr != nil {
		return nil, g.writeErr
	}

	// GitHub deletes the private fork with it.
	g.advisory.State, g.advisory.Fork, g.pullsErr = github.AdvisoryPublished, repo.Name{}, github.ErrAdvisoryHidden

	return g.changed(), nil
}

// changed is the advisory after a change just made, as the change's answer has it, with no
// ETag.
func (g *fakeGitHub) changed() *github.RepoAdvisory {
	g.changes++
	g.advisory.ETag, g.advisory.UpdatedAt = `"n`+strconv.Itoa(g.changes)+`"`, testNow.Add(time.Duration(g.changes)*time.Second)
	out := *g.advisory
	out.ETag = ""

	return &out
}

// asked counts a request by name.
func (g *fakeGitHub) asked(ctx context.Context, name string) {
	g.calls.Add(name)
	g.purposes = append(g.purposes, github.PurposeOf(ctx))
}

// fakeAccount lends a token of the account shown, unless err refuses it.
type fakeAccount struct{ err error }

func (a *fakeAccount) As(ctx context.Context, call func(context.Context, github.Token) error) error {
	if a.err != nil {
		return a.err
	}

	return call(ctx, github.NewToken("fake-token-1"))
}

// fakeReviews says whether the fix is approved.
type fakeReviews struct{ approved bool }

func (r *fakeReviews) Approved(context.Context, repo.Name) (bool, error) { return r.approved, nil }

// harness is a Service over fakes and a fresh database.
type harness struct {
	db      *sql.DB
	svc     *Service
	github  *fakeGitHub
	account *fakeAccount
	reviews *fakeReviews
	clock   *testutil.Clock
	events  *testutil.Events
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	fork, err := repo.Parse(testFork)
	require.NoError(t, err)

	h := &harness{
		db: testutil.DB(t), account: &fakeAccount{}, reviews: &fakeReviews{}, clock: testutil.NewClock(testNow),
		events: &testutil.Events{},
		github: &fakeGitHub{
			advisory: &github.RepoAdvisory{
				GHSA: testGHSA, Summary: "A short read panics", Severity: "high", State: github.AdvisoryTriage, Fork: fork,
				Packages:  []github.AdvisoryPackage{{Ecosystem: "go", Name: "example.com/acme/widget", Range: "<= 1.2.0"}},
				UpdatedAt: changedAt, ETag: `"a1"`,
			},
			pulls: []github.ForkPull{{Number: 1, Title: "Bound the read", URL: "u1", Open: true}},
		},
	}

	h.svc = NewService(Config{
		Pool: h.db, Account: h.account, Reviews: h.reviews, GitHub: h.github, Events: h.events, Clock: h.clock,
	})

	return h
}

// read reads the advisory from GitHub, however recently it was.
func (h *harness) read(t *testing.T) Advisory {
	t.Helper()

	a, err := h.svc.ReadAgain(t.Context(), testFork)
	require.NoError(t, err)

	return a
}

// fork is the tests' private fork.
func (h *harness) fork(t *testing.T) repo.Name {
	t.Helper()

	fork, err := repo.Parse(testFork)
	require.NoError(t, err)

	return fork
}

// left is what is left of the advisory, which has something.
func (h *harness) left(t *testing.T) Unfinished {
	t.Helper()

	got, ok, err := Finishing(t.Context(), h.svc, h.fork(t), time.Time{})
	require.NoError(t, err)
	require.True(t, ok)

	return got
}

// nothingLeft checks that nothing is left of the advisory, even for who saw its fix merge.
func (h *harness) nothingLeft(t *testing.T) {
	t.Helper()

	_, ok, err := Finishing(t.Context(), h.svc, h.fork(t), testNow)
	require.NoError(t, err)
	assert.False(t, ok)
}

// merge has GitHub say the fix merged an hour ago.
func (h *harness) merge() {
	h.github.pulls = []github.ForkPull{{Number: 1, Title: "Bound the read", URL: "u1", MergedAt: testNow.Add(-time.Hour)}}
}

// ready brings the advisory to the end: a draft whose fix merged, released as tag, its one
// package fixed in patched ("" for not set).
func (h *harness) ready(tag, patched string) {
	h.github.advisory.State = github.AdvisoryDraft
	h.github.advisory.Packages[0].Functions = []string{"Read"}
	h.github.advisory.Packages[0].Patched = patched

	if patched != "" {
		h.github.advisory.Packages[0].Range = "< " + patched
	}

	h.merge()

	if tag != "" {
		h.github.release = &github.LatestRelease{Tag: tag, URL: "r1", PublishedAt: testNow}
	}
}

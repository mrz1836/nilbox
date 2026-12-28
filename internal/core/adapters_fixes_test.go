package core

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixes"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// fixCommentURL is the address the fake GitHub gives the comment a telling posts.
const fixCommentURL = "https://github.com/acme-org/example-repo/pull/7#issuecomment-9"

// fixStartedComment is the comment request the starter Fix started reply makes for the
// rig's pull request.
const fixStartedComment = "comment acme-org/example-repo#7 Hi @octo-other, I'm reviewing this now. If I find " +
	"something I can fix, I may fix it here on the branch myself, so please hold off on pushing to it until I'm done."

// fixHub is GitHub as a fix pass's telling reaches it: the pull request's description, which
// an edit rewrites, and the requests asked, with the purpose each carried.
type fixHub struct {
	ghCalls

	mu     sync.Mutex
	body   string
	closed bool
	locked bool

	// readErrs fail the description's reads in turn, nil one that succeeds, and editErr its
	// edits.
	readErrs []error
	editErr  error
}

func (h *fixHub) AddComment(ctx context.Context, _ github.Token, ref item.Ref, body string) (*github.Comment, error) {
	h.heard(ctx, "comment "+ref.String()+" "+body)

	return &github.Comment{ID: 9, URL: fixCommentURL, CreatedAt: ghNow()}, nil
}

func (h *fixHub) FetchPullBody(ctx context.Context, _ github.Token, id string) (*github.PullBody, error) {
	h.heard(ctx, "read "+id)

	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.readErrs) > 0 {
		err := h.readErrs[0]
		h.readErrs = h.readErrs[1:]

		if err != nil {
			return nil, err
		}
	}

	return &github.PullBody{Body: h.body, Open: !h.closed, CanUpdate: !h.locked, UpdatedAt: ghNow()}, nil
}

func (h *fixHub) EditPullBody(ctx context.Context, _ github.Token, ref item.Ref, body string) (time.Time, error) {
	h.heard(ctx, "edit "+ref.String())

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.editErr != nil {
		return time.Time{}, h.editErr
	}

	h.body = body

	return ghNow().Add(time.Second), nil
}

// description returns the description as GitHub holds it now.
func (h *fixHub) description() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.body
}

// fixRig is the fix passes' GitHub over the inbox's real Actor, on a fresh database holding
// a teammate's open pull request, and the prompt library with its starters.
type fixRig struct {
	gh      fixGitHub
	hub     *fixHub
	db      *sql.DB
	library *prompts.Store
	pull    int64
}

// newFixRig stores the pull request, whose description GitHub holds as body.
func newFixRig(t *testing.T, body string) *fixRig {
	t.Helper()

	return newFixRigOn(t, ghRepo, body)
}

// newFixRigOn is newFixRig with the pull request in the repository named name.
func newFixRigOn(t *testing.T, name, body string) *fixRig {
	t.Helper()

	ctx := t.Context()
	db := testutil.DB(t)
	clk := testutil.NewClock(ghNow())

	ids, err := inbox.StoreFixture(ctx, db, inbox.Fixture{Viewer: ghViewer, At: ghNow(), Items: []inbox.FixtureItem{{
		Item:            ghItem(ghPullNumber, name, ghAuthor, "User", github.Repository{ViewerPermission: "WRITE"}),
		ReviewRequested: true, Details: &github.ItemDetails{HeadOID: ghHeadA},
	}}})
	require.NoError(t, err)
	require.NoError(t, prefsstore.New(db, clk).Set(ctx, "inbox.viewer", ghViewer))

	svc := inbox.NewService(inbox.Config{
		Pool: db, Tokens: ghTokens{}, Client: ghInboxClient{}, Clock: clk, Store: inbox.NewStore(db, clk),
	})

	library := prompts.NewStore(db, clk)
	require.NoError(t, prompts.Seed(ctx, library))

	hub := &fixHub{body: body}

	return &fixRig{
		gh: fixGitHub{
			actor: inbox.NewActor(svc), client: hub,
			replies: replyFiller{store: library, source: ghPreviews{kinds: map[int64]item.Kind{ids[0]: item.KindPR}}},
		},
		hub: hub, db: db, library: library, pull: ids[0],
	}
}

// fixSection is the section the rig's tellings write.
func fixSection(ticks bool) string {
	return fixlist.RenderSection(fixlist.List{Found: true, Items: []fixlist.Item{{Text: "Nil map write", Done: true, Commit: "1a2b3c4"}}}, ticks)
}

func TestAFixPassTellsTheAuthorWithACommentThenTheSection(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.\r\n")
	first := fixes.Telling{Comment: true, Section: fixSection(false), Append: true}

	told, err := r.gh.Tell(t.Context(), r.pull, first)
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{
		CommentID: 9, CommentURL: fixCommentURL, CommentedAt: ghNow(), Section: fixes.SectionWritten,
	}, told)

	assert.Equal(t, []string{
		"read " + ghNode(ghPullNumber),
		fixStartedComment,
		"read " + ghNode(ghPullNumber),
		"edit acme-org/example-repo#7",
	}, r.hub.asked(), "a read, the user's fix-started reply, filled in, then one read right before the one edit")
	assert.Equal(t, "Adds a cache.\r\n\n"+fixSection(false), r.hub.description(), "the author's text kept as it was")

	for _, p := range r.hub.purposes {
		assert.Equal(t, github.PurposeFixes, p, "counted as the fix passes' share")
	}

	// The ticks, once pushed: the section alone is replaced.
	told, err = r.gh.Tell(t.Context(), r.pull, fixes.Telling{Section: fixSection(true)})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{Section: fixes.SectionWritten}, told)
	assert.Equal(t, "Adds a cache.\r\n\n"+fixSection(true), r.hub.description())

	// The same again changes nothing, so nothing is sent but the read.
	asked := len(r.hub.asked())
	_, err = r.gh.Tell(t.Context(), r.pull, fixes.Telling{Section: fixSection(true)})
	require.NoError(t, err)
	assert.Equal(t, []string{"read " + ghNode(ghPullNumber)}, r.hub.asked()[asked:])
}

func TestAFixPassOnAnAdvisorysForkCountsNoCommentOnThePullRequest(t *testing.T) {
	t.Parallel()

	comments := func(r *fixRig) (n int) {
		require.NoError(t, r.db.QueryRowContext(t.Context(), "SELECT comments FROM item_details WHERE item_id = ?", r.pull).Scan(&n))

		return n
	}

	for name, counted := range map[string]int{ghRepo: 1, ghRepo + "-ghsa-2c3f-4g5h-6j7m": 0} {
		r := newFixRigOn(t, name, "Bounds the read.")
		before := comments(r)

		told, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true})
		require.NoError(t, err)
		assert.Equal(t, int64(9), told.CommentID, "the author was told either way")
		assert.Equal(t, counted, comments(r)-before, name)
	}
}

func TestAFixPassSaysItsReviewIsUnderWayWithoutTouchingTheDescription(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.")

	told, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{CommentID: 9, CommentURL: fixCommentURL, CommentedAt: ghNow()}, told)
	assert.Equal(t, []string{"read " + ghNode(ghPullNumber), fixStartedComment}, r.hub.asked(),
		"one read, of what GitHub holds before the comment, then the comment, and no edit")
	assert.Equal(t, "Adds a cache.", r.hub.description())
}

func TestAFixPassCommentsNothingOnAPullRequestClosedSince(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.")
	r.hub.closed = true

	_, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true})
	require.ErrorIs(t, err, fixes.ErrRefused, "trying again won't change it")
	require.ErrorIs(t, err, fixes.ErrClosed, "and the pass is over")
	assert.Equal(t, "acme-org/example-repo#7 is no longer open.", uierr.Message(err))
	assert.Empty(t, r.hub.writes(), "the read before the comment found it closed since the inbox's last read")
}

func TestAFixPassLeavesADescriptionItNoLongerOwnsAlone(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.")

	told, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Section: fixSection(true)})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{Section: fixes.SectionRemoved}, told, "a later write finds the author removed it")

	r.hub.body = "Adds a cache.\n\n" + fixlist.SectionStart + " the author's edit"
	told, err = r.gh.Tell(t.Context(), r.pull, fixes.Telling{Section: fixSection(true), Append: true})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{Section: fixes.SectionDamaged}, told)

	assert.Empty(t, r.hub.writes(), "the description is the author's again")
}

func TestAFixPassWithNoFixStartedReplyPostsNoComment(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "")
	require.NoError(t, prompts.NewService(prompts.Config{Store: r.library}).SetReplyDefault(t.Context(), prompts.SlotFixStarted, 0))

	told, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{NoReply: true}, told, "the comment settles with none")
	assert.Empty(t, r.hub.asked(), "nothing to write, so GitHub isn't asked")

	told, err = r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true, Section: fixSection(false), Append: true})
	require.NoError(t, err)
	assert.Equal(t, fixes.Told{NoReply: true, Section: fixes.SectionWritten}, told)
	assert.Equal(t, []string{"edit acme-org/example-repo#7"}, r.hub.writes(), "the section alone")
	assert.Equal(t, fixSection(false), r.hub.description(), "an empty description takes the section as it is")
}

func TestAFixPassNeverPostsItsCommentTwice(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.")
	r.hub.readErrs = []error{nil, githubtest.BadCredentials()} // the read before the edit, after the comment

	told, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true, Section: fixSection(false), Append: true})
	require.NoError(t, err, "the refused token is borrowed again")
	assert.Equal(t, fixes.SectionWritten, told.Section)
	assert.Equal(t, int64(9), told.CommentID)
	assert.Equal(t, []string{
		fixStartedComment,
		"edit acme-org/example-repo#7",
	}, r.hub.writes(), "the second try repeats no step the first made")
}

func TestAFixPassSaysWhenTryingAgainWontHelp(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		hub     func(*fixHub)
		words   string
		refused bool
	}{
		{
			name: "a description the account can't edit", hub: func(h *fixHub) { h.locked = true }, refused: true,
			words: "Your account can't edit the description of acme-org/example-repo#7.",
		},
		{
			name: "a pull request GitHub closed since", hub: func(h *fixHub) { h.closed = true }, refused: true,
			words: "acme-org/example-repo#7 is no longer open.",
		},
		{
			name: "an edit GitHub refused", refused: true,
			hub: func(h *fixHub) {
				h.editErr = &github.StatusError{StatusCode: http.StatusForbidden, Message: "Must have admin rights to Repository."}
			},
		},
		{
			name: "a description that would be too long", refused: true,
			hub:   func(h *fixHub) { h.body = string(make([]byte, fixlist.MaxBodyRunes)) },
			words: "The description of acme-org/example-repo#7 would be longer than GitHub takes with the list in it.",
		},
		{
			name: "GitHub failing",
			hub:  func(h *fixHub) { h.readErrs = []error{&github.StatusError{StatusCode: http.StatusBadGateway}} },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newFixRig(t, "Adds a cache.")
			tt.hub(r.hub)

			_, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Section: fixSection(false), Append: true})
			require.Error(t, err)
			assert.Equal(t, tt.refused, errors.Is(err, fixes.ErrRefused))
			assert.Equal(t, tt.name == "a pull request GitHub closed since", errors.Is(err, fixes.ErrClosed),
				"only a pull request no longer open ends the pass")

			if tt.words != "" {
				assert.Equal(t, tt.words, uierr.Message(err))
			}
		})
	}
}

func TestAFixPassOfAClosedPullRequestIsRefusedBeforeAnyRequest(t *testing.T) {
	t.Parallel()

	r := newFixRig(t, "Adds a cache.")
	testutil.Exec(t, r.db, "UPDATE items SET state = 'MERGED'")

	_, err := r.gh.Tell(t.Context(), r.pull, fixes.Telling{Comment: true, Section: fixSection(false), Append: true})
	require.ErrorIs(t, err, fixes.ErrRefused)
	require.ErrorIs(t, err, inbox.ErrNotOpen)
	require.ErrorIs(t, err, fixes.ErrClosed, "the pass is over")
	assert.Empty(t, r.hub.asked())
}

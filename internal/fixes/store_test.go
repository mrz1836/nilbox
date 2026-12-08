package fixes

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// at is when the store tests' passes start.
func at() time.Time {
	return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
}

func TestRecordStartsAPassAndClosesTheOlderOnItsPullRequest(t *testing.T) {
	t.Parallel()

	r := newRigAt(t, at().Add(3*time.Hour))
	ctx := t.Context()

	require.NoError(t, Record(ctx, r.svc, started(at())))
	assert.Equal(t, []event.Event{event.FixesUpdated{}}, r.events.All(), "the window hears it")

	p := r.pass(t, testSession)
	assert.Equal(t, Pass{
		SessionID: testSession, FollowID: testSession, ItemID: testItem, Repo: "acme-org/example-repo", Number: 7,
		Items: p.Items, Amendments: []fixlist.Amendment{}, Tell: TellAsk, CanTell: true, Click: Click{Comment: true}, Open: true,
		LaunchedAt: "2026-12-01T09:00:00Z",
	}, p, "a click may say the review is under way at once")

	later := started(at().Add(time.Hour))
	later.SessionID = "s2"
	require.NoError(t, Record(ctx, r.svc, later))

	assert.False(t, r.pass(t, testSession).Open, "the newer pass on the pull request replaces it")
	assert.True(t, r.pass(t, "s2").Open)

	other := started(at().Add(2 * time.Hour))
	other.SessionID, other.ItemID = "s3", 8
	require.NoError(t, Record(ctx, r.svc, other))
	assert.True(t, r.pass(t, "s2").Open, "a pass on another pull request leaves it")

	passes, err := r.svc.Recent(ctx)
	require.NoError(t, err)
	require.Len(t, passes, 3)
	assert.Equal(t, []string{"s3", "s2", testSession}, []string{
		passes[0].SessionID, passes[1].SessionID,
		passes[2].SessionID,
	}, "newest first")
}

func TestStartedTellsAsItMay(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		edit func(*Started)
		want Tell
	}{
		{name: "a teammate's pass, asked to tell", edit: func(s *Started) { s.Tell = true }, want: TellAuto},
		{name: "a teammate's pass", edit: func(*Started) {}, want: TellAsk},
		{name: "a pass that only plans", edit: func(s *Started) { s.Tell, s.Writes = true, false }, want: TellNever},
		{name: "a bot's pull request", edit: func(s *Started) { s.Tell, s.Bot = true, true }, want: TellNever},
		{name: "the user's own pull request", edit: func(s *Started) { s.Tell, s.Own = true, true }, want: TellNever},
	} {
		s := started(at())
		tt.edit(&s)
		assert.Equal(t, tt.want, s.tell(), tt.name)
	}
}

func TestCanTellOnceTheCommentAndAChecklistAreDue(t *testing.T) {
	t.Parallel()

	r := newRigAt(t, at().Add(3*time.Hour))
	ctx := t.Context()

	never := started(at())
	never.Writes = false
	require.NoError(t, Record(ctx, r.svc, never))
	require.NoError(t, r.store.setList(ctx, testSession, parseList("- [ ] One"), "", at()))
	assert.False(t, r.pass(t, testSession).CanTell, "a pass that only plans never tells")

	ask := started(at().Add(time.Minute))
	ask.SessionID = "s2"
	require.NoError(t, Record(ctx, r.svc, ask))
	assert.True(t, r.pass(t, "s2").CanTell, "the comment may say the review is under way before anything is listed")

	was, err := r.store.get(ctx, "s2")
	require.NoError(t, err)
	require.NoError(t, r.store.told(ctx, "s2", was, outcome{told: Told{NoReply: true}, at: at()}))
	assert.False(t, r.pass(t, "s2").CanTell, "the comment settled, with nothing listed yet")

	require.NoError(t, r.store.setList(ctx, "s2", parseList("- [ ] Decide — for the author: why"), "", at()))
	assert.False(t, r.pass(t, "s2").CanTell, "only the author's to decide")

	require.NoError(t, r.store.setList(ctx, "s2", parseList(), "", at()))
	p := r.pass(t, "s2")
	assert.False(t, p.CanTell, "nothing to fix")
	assert.True(t, p.Nothing)
	assert.Equal(t, "Nothing to fix.\n", p.Text)

	require.NoError(t, r.store.setList(ctx, "s2", parseList("- [ ] One"), "", at()))
	assert.True(t, r.pass(t, "s2").CanTell, "a checklist the description doesn't show yet")
}

// TestAClickSaysWhatItWrites checks that a pass tells the window what a click telling its
// author writes now, as TellAuthor's telling (record.clicked) would, so the question asked
// first says exactly that.
func TestAClickSaysWhatItWrites(t *testing.T) {
	t.Parallel()

	toFix := []fixlist.Item{{Text: "One"}}
	written := fixlist.RenderSection(fixlist.List{Found: true, Items: toFix}, false)
	fixed := []fixlist.Item{{Text: "One", Done: true, Commit: "1a2b3c4"}}

	tests := []struct {
		name string
		r    record
		want Click
	}{
		{name: "the comment, before anything is listed", want: Click{Comment: true}},
		{
			name: "the comment, and the checklist after the author's text",
			r:    record{Listed: listedItems, Items: toFix},
			want: Click{Comment: true, Section: SectionWriteAdd},
		},
		{
			name: "no checklist when all it lists is the author's to decide",
			r:    record{Listed: listedItems, Items: []fixlist.Item{{Text: "Decide", ForAuthor: true}}},
			want: Click{Comment: true},
		},
		{
			name: "what the description should add, with nothing to fix",
			r:    record{Listed: listedNothing, Items: []fixlist.Item{}, Amendments: []fixlist.Amendment{{Text: "It adds a flag"}}, CommentID: 9},
			want: Click{Section: SectionWriteAdd},
		},
		{
			name: "no comment once the user chose no reply for it",
			r:    record{CommentedAt: at()},
			want: Click{},
		},
		{
			name: "nothing once the description shows the checklist as it is",
			r:    record{Listed: listedItems, Items: toFix, CommentID: 9, Section: SectionWritten, Written: written},
			want: Click{},
		},
		{
			name: "the checklist written over once it changed",
			r:    record{Listed: listedItems, Items: fixed, Pushed: true, CommentID: 9, Section: SectionWritten, Written: written},
			want: Click{Section: SectionWriteUpdate},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.r.click())
		})
	}
}

// TestAmendmentsStoredAsPlainLinesReadAsLinesOfTheirOwn checks a pass's lines to add to the
// description read back both as this build stores them, each with whether it is nested, and
// as plain strings, as a build from before a line could be nested stored them.
func TestAmendmentsStoredAsPlainLinesReadAsLinesOfTheirOwn(t *testing.T) {
	t.Parallel()

	got, err := decodeAmendments(`["One","Two"]`)
	require.NoError(t, err)
	assert.Equal(t, []fixlist.Amendment{{Text: "One"}, {Text: "Two"}}, got)

	got, err = decodeAmendments(`[{"text":"One","nested":false},{"text":"Under it","nested":true}]`)
	require.NoError(t, err)
	assert.Equal(t, []fixlist.Amendment{{Text: "One"}, {Text: "Under it", Nested: true}}, got)

	_, err = decodeAmendments(`{"neither":"a list"}`)
	require.Error(t, err)
}

func TestPruneForgetsPassesLongClosed(t *testing.T) {
	t.Parallel()

	db := testutil.DB(t)
	st := NewStore(db)
	ctx := t.Context()

	for i := range KeepPerItem + 2 {
		s := started(at().Add(time.Duration(i) * time.Minute))
		s.SessionID = "s" + string(rune('a'+i))
		require.NoError(t, st.insert(ctx, s))
	}

	open, err := st.open(ctx)
	require.NoError(t, err)
	require.Len(t, open, 1, "each newer pass closed the one before")

	forgot, err := st.prune(ctx, at().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), forgot, "past the newest twenty of the item")

	forgot, err = st.prune(ctx, at().Add(KeepClosed+time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(KeepPerItem-1), forgot, "the closed ones, a month on; the open one stays")

	recent, err := st.recent(ctx, at().Add(-time.Hour))
	require.NoError(t, err)
	assert.Len(t, recent, 1)
}

// parseList is the list a message of lines under the marker shows.
func parseList(lines ...string) fixlist.List {
	return fixlist.Parse(listMessage(lines...))
}

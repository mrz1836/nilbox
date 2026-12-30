package prompts

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
)

// Nicknames of the starters the default tests name.
const (
	reviewNick = "Review"
	lgtmNick   = "LGTM"
)

// replyOf is a reply for action, applying to appliesTo, in portable form.
func replyOf(nickname string, action ReplyAction, appliesTo AppliesTo) BundlePrompt {
	return BundlePrompt{
		Name: nickname + " reply", Nickname: nickname, AppliesTo: appliesTo, Body: "Thanks for " + nickname + ".",
		Purpose: PurposeReply, Action: action, Models: map[agent.ID]string{}, ExtraArgs: map[agent.ID][]string{},
	}
}

// chosen returns the defaults the import dialog sends for offers, each named by the
// nickname of its entry's prompt as the preview gave it.
func chosen(p ImportPreview, offers ...DefaultOffer) BundleDefaults {
	var out BundleDefaults
	for _, o := range offers {
		out.Set(o.Slot, p.Entries[o.Entry].Prompt.Nickname)
	}

	return out
}

// prompts returns the preview's prompts, as the import dialog sends the ticked ones.
func (p ImportPreview) prompts(entries ...int) []BundlePrompt {
	out := make([]BundlePrompt, 0, len(entries))
	for _, i := range entries {
		out = append(out, p.Entries[i].Prompt)
	}

	return out
}

func TestExportHoldsEveryKindOfPromptAndEveryDefault(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	issues := replyInput("Looking", ReplyComment, "Looking into it, @{{.Author}}.")
	issues.AppliesTo = AppliesToIssue

	_, err := s.Create(ctx, issues)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "all.json")
	n, err := s.Export(ctx, path, nil)
	require.NoError(t, err)
	assert.Equal(t, ExportResult{Prompts: 15, Replies: 9}, n)

	b, err := readBundleFile(path)
	require.NoError(t, err)

	kinds := map[string]string{}
	for _, p := range b.Prompts {
		kinds[p.Nickname] = string(p.Purpose) + " " + string(p.Action) + " " + string(p.AppliesTo)
	}

	const agentPR = "agent  pr"

	assert.Equal(t, map[string]string{
		reviewNick: agentPR, "Work on it": "agent  issue", "Quick look": agentPR, "Fix checks": agentPR, "Review & fix": agentPR,
		lgtmNick: "reply approve pr", "Update OK": "reply approve pr", "Needs changes": "reply request_changes pr",
		"Question": "reply comment pr", "Looking": "reply comment issue", "Fix dep security": agentPR,
		"Heal Dependabot PR": agentPR, "Address review": agentPR, "Resolve conflicts": agentPR,
		"Re-run failed jobs": agentPR, "Needs repro": "reply comment issue", "Re-review": agentPR,
		"Nudge": "reply comment pr", "Fix started": "reply comment pr", "Fixed, LGTM": "reply approve pr",
		"Upgrade deps": "agent  repo", "Upgrade majors too": "agent  repo", "Fix failed run": "agent  repo",
		"Audit major update": agentPR,
	}, kinds, "every purpose, review, and kind of item is written, a comment reply for issues and a prompt for "+
		"repositories too")

	for _, slot := range DefaultSlots() {
		if _, alert := slot.alertKind(); alert {
			assert.Empty(t, b.Defaults.For(slot), "the Security tab is off, so the library has no %s", slot)

			continue
		}

		assert.NotEmpty(t, b.Defaults.For(slot), "the default for %s is written", slot)
	}

	assert.Equal(t, BundleVersionNoAlerts, b.Version)
}

func TestPreviewOffersTheFilesDefaultsThatFit(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	_, err := s.Create(ctx, replyInput("Thanks", ReplyApprove, "Thanks for Thx."))
	require.NoError(t, err)

	b := bundleOf(
		mine(reviewNick), // renamed: the starter has the nickname
		replyOf("Thx", ReplyApprove, AppliesToPR),           // skipped: "Thanks" holds it
		replyOf("Ship it", ReplyApprove, AppliesToPR),       // added
		replyOf("For issues", ReplyComment, AppliesToIssue), // added, but no default reply applies to issues
	)
	b.Prompts[0].AppliesTo = AppliesToPR
	b.Prompts[1].Name = "Thanks reply"
	b.Defaults = BundleDefaults{PR: reviewNick, Issue: reviewNick, Replies: map[ReplySlot]string{
		SlotApprove: "Thx", SlotApproveBots: "Ship it", SlotRequestChanges: "Ship it", SlotComment: "For issues",
	}}

	got := previewAll(t, s, b)
	require.Equal(t, []string{"rename Review 2", "skip Thanks", "add Ship it", "add For issues"}, outcomes(got.Entries))
	assert.Equal(t, []DefaultOffer{
		{Slot: DefaultSlotPR, Nickname: "Review 2", Current: reviewNick, Entry: 0},
		{Slot: DefaultSlotApprove, Nickname: "Thanks", Current: lgtmNick, Entry: 1},
		{Slot: DefaultSlotApproveBots, Nickname: "Ship it", Current: "Update OK", Entry: 2},
	}, got.Defaults, "a default is offered through a rename and a skip, never where its prompt doesn't fit the slot")

	res, err := s.Import(ctx, got.prompts(0, 1, 2, 3), chosen(got, got.Defaults...))
	require.NoError(t, err)
	assert.Equal(t, ImportResult{Added: 3, Skipped: 1, Defaults: 3, First: res.First}, res)

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, byNickname(t, s, "Review 2").ID, defaults.PR)
	assert.Equal(t, byNickname(t, s, "Thanks").ID, defaults.Replies.Approve)
	assert.Equal(t, byNickname(t, s, "Ship it").ID, defaults.Replies.ApproveBots)
	assert.Equal(t, byNickname(t, s, "Needs changes").ID, defaults.Replies.RequestChanges, "an agent prompt is never a reply")
	assert.Equal(t, byNickname(t, s, "Question").ID, defaults.Replies.Comment, "a reply for issues is never the default")
	assert.Equal(t, byNickname(t, s, "Work on it").ID, defaults.Issue, "a prompt for pull requests is never the issues' default")
}

// TestImportOffersTheNudgesDefault checks a file that names a nudge's default: a comment
// reply for pull requests is offered, and becomes the default, where one written for
// another review is not.
func TestImportOffersTheNudgesDefault(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	b := bundleOf(
		replyOf("Ping", ReplyComment, AppliesToPR),
		replyOf("Ship it", ReplyApprove, AppliesToPR),
		replyOf("Poke", ReplyComment, AppliesToIssue),
	)
	b.Defaults = BundleDefaults{Replies: map[ReplySlot]string{SlotNudge: "Ping", SlotComment: "Ship it"}}

	got := previewAll(t, s, b)
	assert.Equal(t, []DefaultOffer{{Slot: DefaultSlotNudge, Nickname: "Ping", Current: "Nudge", Entry: 0}}, got.Defaults,
		"an approval is never a comment's default")

	res, err := s.Import(ctx, got.prompts(0, 1, 2), chosen(got, got.Defaults...))
	require.NoError(t, err)
	assert.Equal(t, 1, res.Defaults)

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, byNickname(t, s, "Ping").ID, defaults.Replies.Nudge)
	assert.Equal(t, byNickname(t, s, "Question").ID, defaults.Replies.Comment)

	// A reply for issues never fits the nudge, which comments on a pull request.
	b.Prompts = []BundlePrompt{replyOf("Prod", ReplyComment, AppliesToIssue)}
	b.Defaults = BundleDefaults{Replies: map[ReplySlot]string{SlotNudge: "Prod"}}
	assert.Empty(t, previewAll(t, s, b).Defaults)
}

func TestPreviewOffersNoDefaultTheLibraryAlreadyHas(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	b := bundleOf(starterAsBundled(t, StarterReviewPR, nil), starterAsBundled(t, StarterReplyLGTM, func(p *BundlePrompt) {
		p.Purpose, p.Action = PurposeReply, ReplyApprove
	}))
	b.Defaults = BundleDefaults{PR: reviewNick, Replies: map[ReplySlot]string{SlotApprove: lgtmNick}}

	got := previewAll(t, s, b)
	assert.Equal(t, []string{"skip Review", "skip LGTM"}, outcomes(got.Entries))
	assert.Empty(t, got.Defaults, "importing would change neither default")
}

func TestImportLeavesOutADefaultWhosePromptIsNotImported(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	b := bundleOf(mine(reviewNick), replyOf("Ship it", ReplyApprove, AppliesToPR))
	b.Defaults = BundleDefaults{PR: reviewNick, Replies: map[ReplySlot]string{SlotApprove: "Ship it"}}

	got := previewAll(t, s, b)
	require.Len(t, got.Defaults, 2)

	// The user unticked "Ship it", and the dialog sent its offer anyway.
	res, err := s.Import(ctx, got.prompts(0), chosen(got, got.Defaults...))
	require.NoError(t, err)
	assert.Equal(t, 1, res.Added)
	assert.Equal(t, 1, res.Defaults)

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, byNickname(t, s, "Review 2").ID, defaults.PR, "a nickname names the prompt imported, not the library's")
	assert.Equal(t, byNickname(t, s, lgtmNick).ID, defaults.Replies.Approve, "a reply not imported is never a default")

	for _, p := range mustList(t, s) {
		assert.NotEqual(t, "Ship it", p.Nickname)
	}
}

func TestImportWithNoDefaultsChangesNone(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	before, err := s.Defaults(ctx)
	require.NoError(t, err)

	b := bundleOf(mine(reviewNick))
	got := previewAll(t, s, b)

	res, err := s.Import(ctx, got.prompts(0), BundleDefaults{})
	require.NoError(t, err)
	assert.Zero(t, res.Defaults)

	after, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestDefaultSlotsCoverTheKindsTheSituationsAndTheReplies(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []DefaultSlot{
		DefaultSlotPR, DefaultSlotIssue, DefaultSlotChecksFailing, DefaultSlotConflicts, DefaultSlotChangesRequested,
		DefaultSlotReviewRequested, DefaultSlotRereview, DefaultSlotApprove, DefaultSlotApproveBots,
		DefaultSlotRequestChanges, DefaultSlotComment, DefaultSlotNudge, DefaultSlotFixStarted, DefaultSlotApproveFixed,
		DefaultSlotAlertDependabot, DefaultSlotAlertCodeScanning, DefaultSlotAlertSecretScanning,
	}, DefaultSlots())

	for _, slot := range ReplySlots() {
		_, isKind := DefaultSlot(slot).kind()
		assert.False(t, isKind, slot)
		assert.False(t, DefaultSlot(slot).situation(), slot)
		assert.True(t, DefaultSlot(slot).reply(), slot)
	}

	for _, slot := range situationSlots() {
		_, isKind := slot.kind()
		assert.False(t, isKind, "%s is a pull request's prompt only in its situation", slot)
		assert.True(t, slot.situation(), slot)
		assert.False(t, slot.reply(), slot)
		assert.True(t, slot.fits(Prompt{Purpose: PurposeAgent, AppliesTo: AppliesToPR}), slot)
		assert.True(t, slot.fits(Prompt{AppliesTo: AppliesToAny}), slot)
		assert.False(t, slot.fits(Prompt{Purpose: PurposeAgent, AppliesTo: AppliesToIssue}),
			"%s takes a prompt for pull requests", slot)
		assert.False(t, slot.fits(Prompt{Purpose: PurposeReply, ReplyAction: ReplyApprove, AppliesTo: AppliesToPR}),
			"%s takes no reply", slot)
		assert.NotEmpty(t, slot.starter(), slot)
		assert.NotEqual(t, "Default", slot.Label(), slot)
	}

	for _, kind := range AlertKinds() {
		slot := kind.slot()
		got, ok := slot.alertKind()
		assert.True(t, ok, slot)
		assert.Equal(t, kind, got)
		assert.False(t, slot.situation(), slot)
		assert.False(t, slot.reply(), slot)
		assert.False(t, slot.noFallback(), "%s falls back to a prompt that covers it", slot)
		assert.Equal(t, "Default prompt for "+kind.Plural(), slot.Label())
		assert.True(t, slot.fits(Prompt{Purpose: PurposeAgent, AppliesTo: AppliesToAlert, AlertKinds: []AlertKind{kind}}))
		assert.False(t, slot.fits(Prompt{Purpose: PurposeAgent, AppliesTo: AppliesToAlert}),
			"%s takes a prompt that covers its kind", slot)
		assert.False(t, slot.fits(Prompt{Purpose: PurposeAgent, AppliesTo: AppliesToAny, AlertKinds: []AlertKind{kind}}),
			"%s takes a prompt for security alerts alone", slot)
		assert.Equal(t, alertPrefKey(kind), slotPrefKey(slot))
	}

	kind, ok := DefaultSlotIssue.kind()
	assert.True(t, ok)
	assert.Equal(t, item.KindIssue, kind)

	var d BundleDefaults
	for _, slot := range DefaultSlots() {
		d.Set(slot, string(slot))
		assert.Equal(t, string(slot), d.For(slot))
	}

	assert.Empty(t, d.For("later"))
}

// mustList lists s's prompts.
func mustList(t *testing.T, s *Service) []Prompt {
	t.Helper()

	all, err := s.List(t.Context())
	require.NoError(t, err)

	return all
}

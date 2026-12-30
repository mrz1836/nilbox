package prompts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prompts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// Preference keys the library keeps in the prefs table. The library writes them, and no
// other package.
const (
	// prefSeeded lists, as a JSON array, the starter keys already added once.
	prefSeeded = "prompts.seeded"

	// prefSeededSlots lists, as a JSON array, the situations' slots already filled once
	// (see seedSlots).
	prefSeededSlots = "prompts.seededSlots"

	// prefDefaultPR and prefDefaultIssue hold the app's default prompt ID per kind.
	prefDefaultPR    = "prompts.default.pr"
	prefDefaultIssue = "prompts.default.issue"

	// The app's default prompt IDs, one per situation a pull request can be in.
	prefDefaultChecksFailing    = "prompts.default.checks_failing"
	prefDefaultConflicts        = "prompts.default.conflicts"
	prefDefaultChangesRequested = "prompts.default.changes_requested"
	prefDefaultReviewRequested  = "prompts.default.review_requested"
	prefDefaultRereview         = "prompts.default.rereview"

	// The default replies' IDs, one per ReplySlot.
	prefReplyApprove        = "prompts.default.reply.approve"
	prefReplyApproveBots    = "prompts.default.reply.approve.bots"
	prefReplyRequestChanges = "prompts.default.reply.request_changes"
	prefReplyComment        = "prompts.default.reply.comment"
	prefReplyNudge          = "prompts.default.reply.nudge"
	prefReplyFixStarted     = "prompts.default.reply.fix_started"
	prefReplyApproveFixed   = "prompts.default.reply.approve.fixed"

	// The default prompt IDs for security alerts, one per AlertKind.
	prefAlertDependabot     = "prompts.default.alert.dependabot"
	prefAlertCodeScanning   = "prompts.default.alert.code-scanning"
	prefAlertSecretScanning = "prompts.default.alert.secret-scanning"
)

// alertPrefKey returns the preference holding the default prompt for kind's alerts.
func alertPrefKey(kind AlertKind) string {
	switch kind {
	case AlertDependabot:
		return prefAlertDependabot
	case AlertCodeScanning:
		return prefAlertCodeScanning
	case AlertSecretScanning:
		return prefAlertSecretScanning
	default:
		return prefAlertDependabot
	}
}

// replyPrefKey returns the preference holding slot's default reply.
func replyPrefKey(slot ReplySlot) string {
	switch slot {
	case SlotApprove:
		return prefReplyApprove
	case SlotApproveBots:
		return prefReplyApproveBots
	case SlotRequestChanges:
		return prefReplyRequestChanges
	case SlotComment:
		return prefReplyComment
	case SlotNudge:
		return prefReplyNudge
	case SlotFixStarted:
		return prefReplyFixStarted
	case SlotApproveFixed:
		return prefReplyApproveFixed
	default:
		return prefReplyApprove
	}
}

// situationPrefKey returns the preference holding the default prompt of slot, a
// situation's.
func situationPrefKey(slot DefaultSlot) string {
	switch slot {
	case DefaultSlotChecksFailing:
		return prefDefaultChecksFailing
	case DefaultSlotConflicts:
		return prefDefaultConflicts
	case DefaultSlotChangesRequested:
		return prefDefaultChangesRequested
	case DefaultSlotReviewRequested:
		return prefDefaultReviewRequested
	case DefaultSlotRereview:
		return prefDefaultRereview
	case DefaultSlotPR, DefaultSlotIssue, DefaultSlotApprove, DefaultSlotApproveBots, DefaultSlotRequestChanges,
		DefaultSlotComment, DefaultSlotNudge, DefaultSlotFixStarted, DefaultSlotApproveFixed,
		DefaultSlotAlertDependabot, DefaultSlotAlertCodeScanning,
		DefaultSlotAlertSecretScanning:
		return prefDefaultChecksFailing
	default:
		return prefDefaultChecksFailing
	}
}

// Store reads and writes the prompt library: the prompts table, which no other package
// touches, and the library's preferences, the app's default prompts among them.
//
// A Store from NewStore runs each call on the pool. One joined to a transaction with
// WithTx runs every call inside it, so a check and the write it allows commit together.
type Store struct {
	// db is the pool a Store from NewStore runs on. It is nil for a Store joined to a
	// transaction, whose queries run on that transaction.
	db    *sql.DB
	q     *queries.Queries
	prefs *prefs.Store
	clock clock.Clock
}

// NewStore returns a Store over the pool db. Writes stamp the rows from c; a nil c is
// the system clock.
func NewStore(db *sql.DB, c clock.Clock) *Store {
	c = clock.Or(c)

	return &Store{db: db, q: queries.New(db), prefs: prefs.New(db, c), clock: c}
}

// WithTx returns a Store that runs every call inside tx, a transaction on the same
// database, so its reads see what tx wrote and its writes commit or roll back with tx.
func (s *Store) WithTx(tx *sql.Tx) *Store {
	return &Store{q: s.q.WithTx(tx), prefs: s.prefs.WithTx(tx), clock: s.clock}
}

// All returns every stored prompt, without usage, sorted by nickname ignoring case and
// then by ID.
func (s *Store) All(ctx context.Context) ([]Prompt, error) {
	rows, err := s.q.ListPrompts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the prompts: %w", err)
	}

	out, err := store.ConvertRows(rows, fromRow)
	if err != nil {
		return nil, fmt.Errorf("read the prompts: %w", err)
	}

	return out, nil
}

// Lookup returns the stored prompt with id, without its usage, or ErrPromptNotFound.
func (s *Store) Lookup(ctx context.Context, id int64) (Prompt, error) {
	row, err := s.q.GetPrompt(ctx, id)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Prompt{}, fmt.Errorf("%w (id %d)", ErrPromptNotFound, id)
	case err != nil:
		return Prompt{}, fmt.Errorf("read the prompt: %w", err)
	}

	p, err := fromRow(row)
	if err != nil {
		return Prompt{}, fmt.Errorf("read the prompt: %w", err)
	}

	return p, nil
}

// Library returns every stored prompt, as All does, with the app's default prompt for
// each kind, as Defaults does, reading the prompts once.
func (s *Store) Library(ctx context.Context) (Library, error) {
	stored, err := s.storedDefaults(ctx)
	if err != nil {
		return Library{}, err
	}

	all, err := s.All(ctx)
	if err != nil {
		return Library{}, err
	}

	return Library{
		Prompts: all,
		Defaults: DefaultPrompts{
			PR:               pickDefault(all, item.KindPR, stored.PR),
			Issue:            pickDefault(all, item.KindIssue, stored.Issue),
			ChecksFailing:    pickSituation(all, stored.ChecksFailing),
			Conflicts:        pickSituation(all, stored.Conflicts),
			ChangesRequested: pickSituation(all, stored.ChangesRequested),
			ReviewRequested:  pickSituation(all, stored.ReviewRequested),
			Rereview:         pickSituation(all, stored.Rereview),
			Replies:          pickReplies(all, stored.Replies),
			Alerts:           pickAlerts(all, stored.Alerts),
		},
	}, nil
}

// Defaults returns the app's default prompt for each kind, for each situation, and for each
// kind of security alert, and its default replies. A stored default prompt that is gone or
// no longer applies falls back to the first agent prompt, by nickname, that applies, a kind
// of alert's to the first prompt for alerts that covers it; a situation's that is gone or no
// longer an agent prompt for pull requests leaves the situation with none, as does a default
// reply that is gone or no longer a reply for its review.
func (s *Store) Defaults(ctx context.Context) (DefaultPrompts, error) {
	lib, err := s.Library(ctx)
	if err != nil {
		return DefaultPrompts{}, err
	}

	return lib.Defaults, nil
}

// inTx runs fn with a Store on the transaction s joined, or else on a transaction of its
// own that commits when fn returns nil.
func (s *Store) inTx(ctx context.Context, fn func(*Store) error) error {
	if s.db == nil {
		return fn(s)
	}

	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return fn(s.WithTx(tx))
	})
}

// insert stores p as a new prompt, with its starter key, stamped now, and returns its
// ID. It keeps p's UUID when that is canonical and no prompt has it, as a prompt brought
// back or imported does, and otherwise gives the prompt a new one.
func (s *Store) insert(ctx context.Context, p Prompt) (int64, error) {
	models, args, err := encodeSettings(p)
	if err != nil {
		return 0, err
	}

	kinds, err := encodeAlertKinds(p)
	if err != nil {
		return 0, err
	}

	id, err := s.uuidFor(ctx, p.UUID)
	if err != nil {
		return 0, err
	}

	now := s.now()

	return s.q.InsertPrompt(ctx, queries.InsertPromptParams{
		Name: p.Name, Nickname: p.Nickname, AppliesTo: string(p.AppliesTo), Body: p.Body, Models: models,
		Effort: p.Effort, PlanMode: p.PlanMode, Worktree: p.Worktree, AgentArgs: args, StarterKey: p.StarterKey,
		CreatedAt: now, UpdatedAt: now, Purpose: string(purposeOf(p.Purpose)), ReplyAction: string(actionOf(p)),
		UUID: id, AlertKinds: kinds,
	})
}

// uuidFor returns the UUID a new prompt is stored under: want, in its canonical form, when
// it is a UUID no prompt has, and otherwise a new one.
func (s *Store) uuidFor(ctx context.Context, want string) (string, error) {
	u, ok := textutil.CanonicalUUID(want)
	if !ok {
		return textutil.NewUUID(), nil
	}

	taken, err := s.q.CountPromptUUID(ctx, u)

	switch {
	case err != nil:
		return "", fmt.Errorf("check the prompt's UUID: %w", err)
	case taken > 0:
		return textutil.NewUUID(), nil
	default:
		return u, nil
	}
}

// giveUUIDs gives a UUID to every prompt without one, as a build from before UUIDs inserts
// them, and returns how many it gave.
func (s *Store) giveUUIDs(ctx context.Context) (int, error) {
	ids, err := s.q.PromptsWithoutUUID(ctx)
	if err != nil {
		return 0, fmt.Errorf("read the prompts without a UUID: %w", err)
	}

	for _, id := range ids {
		if err = s.q.SetPromptUUID(ctx, queries.SetPromptUUIDParams{UUID: textutil.NewUUID(), ID: id}); err != nil {
			return 0, fmt.Errorf("give the prompt %d a UUID: %w", id, err)
		}
	}

	return len(ids), nil
}

// encodeSettings returns a prompt's models and extra arguments as stored, as JSON objects
// keyed by agent.
func encodeSettings(p Prompt) (models, args string, err error) {
	if models, err = store.EncodeJSON(agent.CloneModels(p.Models)); err != nil {
		return "", "", err
	}

	if args, err = store.EncodeJSON(agent.CloneArgs(p.ExtraArgs)); err != nil {
		return "", "", err
	}

	return models, args, nil
}

// encodeAlertKinds returns the kinds of alert a prompt covers as stored, a JSON array: the
// kinds this build knows of a prompt for security alerts, each once, in order, and none
// for every other prompt, as the table's check needs.
func encodeAlertKinds(p Prompt) (string, error) {
	return store.EncodeJSON(alertKindsOf(p.Purpose, p.AppliesTo, p.AlertKinds))
}

// alertKindsOf returns the kinds of alert a prompt with purpose, applying to appliesTo,
// covers of kinds: the ones this build knows, each once, in order, for an agent prompt for
// security alerts, and none for every other prompt.
func alertKindsOf(purpose Purpose, appliesTo AppliesTo, kinds []AlertKind) []AlertKind {
	if purposeOf(purpose) != PurposeAgent || appliesTo != AppliesToAlert {
		return []AlertKind{}
	}

	return cleanAlertKinds(kinds)
}

// purposeOf returns purpose, or PurposeAgent for "".
func purposeOf(purpose Purpose) Purpose {
	if purpose == PurposeReply {
		return PurposeReply
	}

	return PurposeAgent
}

// actionOf returns a reply's action, and "" for an agent prompt.
func actionOf(p Prompt) ReplyAction {
	if purposeOf(p.Purpose) != PurposeReply {
		return ""
	}

	return p.ReplyAction
}

// update replaces the title, nickname, what it applies to and the kinds of alert it covers,
// text, settings, and reply action of the prompt with id with p's, stamped now. Its purpose, starter key, and UUID stay. It returns ErrPromptNotFound when no prompt
// has id.
func (s *Store) update(ctx context.Context, id int64, p Prompt) error {
	models, args, err := encodeSettings(p)
	if err != nil {
		return err
	}

	kinds, err := encodeAlertKinds(p)
	if err != nil {
		return err
	}

	n, err := s.q.UpdatePrompt(ctx, queries.UpdatePromptParams{
		Name: p.Name, Nickname: p.Nickname, AppliesTo: string(p.AppliesTo), AlertKinds: kinds, Body: p.Body, Models: models,
		Effort: p.Effort, PlanMode: p.PlanMode, Worktree: p.Worktree, AgentArgs: args, ReplyAction: string(actionOf(p)),
		UpdatedAt: s.now(), ID: id,
	})

	switch {
	case err != nil:
		return err
	case n == 0:
		return fmt.Errorf("%w (id %d)", ErrPromptNotFound, id)
	default:
		return nil
	}
}

// remove deletes the prompt with id. It returns ErrPromptNotFound when no prompt has
// id, and an InUseError naming the prompt, with its Usage left for the caller to fill
// in, when the prompt is one of the app's default prompts, a kind's or a situation's, or
// when launch defaults name it and their foreign keys refuse the delete. A reply that is a
// default reply is deleted, and the reviews it was the default for are left with none, as
// a prompt that is a kind of security alert's default is, whose kinds fall back to another
// prompt that covers them.
func (s *Store) remove(ctx context.Context, id int64) error {
	return s.inTx(ctx, func(st *Store) error {
		defaults, err := st.storedDefaults(ctx)
		if err != nil {
			return err
		}

		if err = st.clearLooseDefaults(ctx, defaults, id); err != nil {
			return err
		}

		if defaults.PR == id || defaults.Issue == id || len(defaults.situations(id)) > 0 {
			return st.inUse(ctx, id)
		}

		if err = st.deleteRow(ctx, id); !store.IsForeignKeyViolation(err) {
			return err
		}

		return st.inUse(ctx, id)
	})
}

// inUse is the InUseError for the prompt with id, which a default keeps.
func (s *Store) inUse(ctx context.Context, id int64) error {
	p, err := s.Lookup(ctx, id)
	if err != nil {
		return err
	}

	return &InUseError{Nickname: p.Nickname}
}

// deleteRow deletes the prompt row with id, or returns ErrPromptNotFound when there is
// none. A foreign key refusing it stays in the error's chain.
func (s *Store) deleteRow(ctx context.Context, id int64) error {
	n, err := s.q.DeletePrompt(ctx, id)

	switch {
	case err != nil:
		return fmt.Errorf("delete the prompt: %w", err)
	case n == 0:
		return fmt.Errorf("%w (id %d)", ErrPromptNotFound, id)
	default:
		return nil
	}
}

// nicknameTaken reports whether a prompt other than id has nickname, ignoring case.
func (s *Store) nicknameTaken(ctx context.Context, id int64, nickname string) (bool, error) {
	count, err := s.q.CountNickname(ctx, queries.CountNicknameParams{Nickname: nickname, ID: id})
	if err != nil {
		return false, fmt.Errorf("check the nickname: %w", err)
	}

	return count > 0, nil
}

// freeNickname returns base when no prompt has it, or else base followed by the lowest
// free number, as in "Review copy 2", cut so it stays within the nickname limit.
func (s *Store) freeNickname(ctx context.Context, base string) (string, error) {
	base = textutil.Clip(base, maxNicknameRunes)

	for n := 1; ; n++ {
		candidate := base

		if n > 1 {
			suffix := " " + strconv.Itoa(n)
			candidate = textutil.Clip(base, maxNicknameRunes-utf8.RuneCountInString(suffix)) + suffix
		}

		taken, err := s.nicknameTaken(ctx, 0, candidate)
		if err != nil || !taken {
			return candidate, err
		}
	}
}

// storedDefaults reads the stored default prompt IDs; 0 where none is stored, or where
// the stored value is not a number.
func (s *Store) storedDefaults(ctx context.Context) (DefaultPrompts, error) {
	pr, _, err := s.prefs.Get(ctx, prefDefaultPR)
	if err != nil {
		return DefaultPrompts{}, err
	}

	issue, _, err := s.prefs.Get(ctx, prefDefaultIssue)
	if err != nil {
		return DefaultPrompts{}, err
	}

	prID, _ := strconv.ParseInt(pr, 10, 64)       // a missing or bad value means no default
	issueID, _ := strconv.ParseInt(issue, 10, 64) // a missing or bad value means no default

	situations := make(map[DefaultSlot]int64, len(situationSlots()))

	for _, slot := range situationSlots() {
		raw, _, getErr := s.prefs.Get(ctx, situationPrefKey(slot))
		if getErr != nil {
			return DefaultPrompts{}, getErr
		}

		situations[slot], _ = strconv.ParseInt(raw, 10, 64) // a missing or bad value means no default
	}

	replies, err := s.storedReplies(ctx)
	if err != nil {
		return DefaultPrompts{}, err
	}

	alerts, err := s.storedAlerts(ctx)
	if err != nil {
		return DefaultPrompts{}, err
	}

	return DefaultPrompts{
		PR: prID, Issue: issueID, ChecksFailing: situations[DefaultSlotChecksFailing],
		Conflicts: situations[DefaultSlotConflicts], ChangesRequested: situations[DefaultSlotChangesRequested],
		ReviewRequested: situations[DefaultSlotReviewRequested], Rereview: situations[DefaultSlotRereview],
		Replies: replies, Alerts: alerts,
	}, nil
}

// storedAlerts reads the stored default prompt IDs for security alerts; 0 where none is
// stored, or where the stored value is not a number.
func (s *Store) storedAlerts(ctx context.Context) (AlertDefaults, error) {
	ids := make(map[AlertKind]int64, len(AlertKinds()))

	for _, kind := range AlertKinds() {
		raw, _, err := s.prefs.Get(ctx, alertPrefKey(kind))
		if err != nil {
			return AlertDefaults{}, err
		}

		ids[kind], _ = strconv.ParseInt(raw, 10, 64) // a missing or bad value means no default
	}

	return AlertDefaults{
		Dependabot: ids[AlertDependabot], CodeScanning: ids[AlertCodeScanning], SecretScanning: ids[AlertSecretScanning],
	}, nil
}

// clearLooseDefaults leaves every default that never keeps its prompt from being deleted
// with none where id is it: each review's default reply, and each kind of security alert's
// default prompt, which falls back to another prompt that covers it.
func (s *Store) clearLooseDefaults(ctx context.Context, defaults DefaultPrompts, id int64) error {
	if err := s.clearReplyDefaults(ctx, defaults.Replies, id); err != nil {
		return err
	}

	return s.clearAlertDefaults(ctx, defaults.Alerts, id)
}

// clearAlertDefaults leaves every kind of alert whose stored default prompt is id with
// none, so it falls back to another prompt that covers it.
func (s *Store) clearAlertDefaults(ctx context.Context, alerts AlertDefaults, id int64) error {
	for _, kind := range alerts.Kinds(id) {
		if err := s.setAlertDefault(ctx, kind, 0); err != nil {
			return err
		}
	}

	return nil
}

// setAlertDefault stores id as the default prompt for kind's alerts; 0 leaves the kind with
// none stored, so it falls back to the first prompt that covers it.
func (s *Store) setAlertDefault(ctx context.Context, kind AlertKind, id int64) error {
	if id == 0 {
		return s.prefs.Delete(ctx, alertPrefKey(kind))
	}

	return s.prefs.Set(ctx, alertPrefKey(kind), strconv.FormatInt(id, 10))
}

// storedReplies reads the stored default reply IDs; 0 where none is stored, or where the
// stored value is not a number.
func (s *Store) storedReplies(ctx context.Context) (ReplyDefaults, error) {
	ids := make(map[ReplySlot]int64, len(ReplySlots()))

	for _, slot := range ReplySlots() {
		raw, _, err := s.prefs.Get(ctx, replyPrefKey(slot))
		if err != nil {
			return ReplyDefaults{}, err
		}

		ids[slot], _ = strconv.ParseInt(raw, 10, 64) // a missing or bad value means no default
	}

	return ReplyDefaults{
		Approve: ids[SlotApprove], ApproveBots: ids[SlotApproveBots], RequestChanges: ids[SlotRequestChanges],
		Comment: ids[SlotComment], Nudge: ids[SlotNudge], FixStarted: ids[SlotFixStarted],
		ApproveFixed: ids[SlotApproveFixed],
	}, nil
}

// clearReplyDefaults leaves every slot whose default reply is id with none.
func (s *Store) clearReplyDefaults(ctx context.Context, replies ReplyDefaults, id int64) error {
	for _, slot := range replies.Slots(id) {
		if err := s.setReplyDefault(ctx, slot, 0); err != nil {
			return err
		}
	}

	return nil
}

// setReplyDefault stores id as slot's default reply; 0 leaves the slot with none.
func (s *Store) setReplyDefault(ctx context.Context, slot ReplySlot, id int64) error {
	value := ""
	if id != 0 {
		value = strconv.FormatInt(id, 10)
	}

	return s.prefs.Set(ctx, replyPrefKey(slot), value)
}

// setSituationDefault stores id as the default prompt of slot, a situation's; 0 leaves the
// situation with none.
func (s *Store) setSituationDefault(ctx context.Context, slot DefaultSlot, id int64) error {
	value := ""
	if id != 0 {
		value = strconv.FormatInt(id, 10)
	}

	return s.prefs.Set(ctx, situationPrefKey(slot), value)
}

// setDefault stores id as the app's default prompt for kind.
func (s *Store) setDefault(ctx context.Context, kind item.Kind, id int64) error {
	return s.prefs.Set(ctx, defaultPrefKey(kind), strconv.FormatInt(id, 10))
}

// seeded reads the starter keys already added.
func (s *Store) seeded(ctx context.Context) ([]string, error) {
	keys, _, err := s.prefs.GetList(ctx, prefSeeded)
	if err != nil {
		return nil, fmt.Errorf("read the starter prompts added: %w", err)
	}

	return keys, nil
}

// seededSlots reads the situations' slots already filled once.
func (s *Store) seededSlots(ctx context.Context) ([]string, error) {
	slots, _, err := s.prefs.GetList(ctx, prefSeededSlots)
	if err != nil {
		return nil, fmt.Errorf("read the situations' prompts filled: %w", err)
	}

	return slots, nil
}

// setSeededSlots records slots as the situations' slots already filled once.
func (s *Store) setSeededSlots(ctx context.Context, slots []string) error {
	return s.prefs.SetList(ctx, prefSeededSlots, slots)
}

// records are what a whole library keeps of its own history, which travels with it in a
// prompt file: the starters it was given, and the situations' slots it filled once.
type records struct {
	startersAdded []string
	slotsSeeded   []string
}

// records reads the starters the library was given and the situations' slots it filled.
func (s *Store) records(ctx context.Context) (records, error) {
	added, err := s.seeded(ctx)
	if err != nil {
		return records{}, err
	}

	slots, err := s.seededSlots(ctx)
	if err != nil {
		return records{}, err
	}

	return records{startersAdded: added, slotsSeeded: slots}, nil
}

// libraryExists reports whether the library was ever started: a starter was added to it
// once, or it holds a prompt. A database created moments ago holds a library that does
// not exist yet, as does one whose library was lost.
func (s *Store) libraryExists(ctx context.Context) (bool, error) {
	_, seeded, err := s.prefs.Get(ctx, prefSeeded)
	if err != nil || seeded {
		return seeded, err
	}

	all, err := s.All(ctx)
	if err != nil {
		return false, err
	}

	return len(all) > 0, nil
}

// setSeeded records keys as the starter keys already added.
func (s *Store) setSeeded(ctx context.Context, keys []string) error {
	return s.prefs.SetList(ctx, prefSeeded, keys)
}

// now is the time a write stamps, in UTC so stored timestamps sort as text.
func (s *Store) now() time.Time {
	return s.clock.Now().UTC()
}

// pickDefault returns the stored default for kind when it exists and applies, else the
// first agent prompt that applies, else 0. A reply is never a default prompt.
func pickDefault(all []Prompt, kind item.Kind, stored int64) int64 {
	var first int64

	for _, p := range all {
		if p.IsReply() || !p.AppliesTo.Covers(kind) {
			continue
		}

		if p.ID == stored {
			return stored
		}

		if first == 0 {
			first = p.ID
		}
	}

	return first
}

// pickSituation returns a situation's stored default when it exists and is an agent prompt
// that applies to pull requests, else 0: unlike a kind's, a situation's default never falls
// back to another prompt, since with none a pull request in the situation launches with
// the prompt it would have anyway.
func pickSituation(all []Prompt, stored int64) int64 {
	for _, p := range all {
		if p.ID == stored && !p.IsReply() && p.AppliesTo.Covers(item.KindPR) {
			return stored
		}
	}

	return 0
}

// pickReplies returns each stored default reply that still exists and fits its slot, and 0
// for the others.
func pickReplies(all []Prompt, stored ReplyDefaults) ReplyDefaults {
	byID := make(map[int64]Prompt, len(all))
	for _, p := range all {
		byID[p.ID] = p
	}

	keep := func(slot ReplySlot) int64 {
		p, ok := byID[stored.For(slot)]
		if !ok || !slot.fits(p) {
			return 0
		}

		return p.ID
	}

	return ReplyDefaults{
		Approve: keep(SlotApprove), ApproveBots: keep(SlotApproveBots), RequestChanges: keep(SlotRequestChanges),
		Comment: keep(SlotComment), Nudge: keep(SlotNudge), FixStarted: keep(SlotFixStarted),
		ApproveFixed: keep(SlotApproveFixed),
	}
}

// pickAlerts returns, for each kind of security alert, its stored default when it exists
// and is a prompt for alerts that covers the kind, else the first such prompt that fixes
// one alert (a batch prompt is a kind's default only when the user makes it one), else 0.
func pickAlerts(all []Prompt, stored AlertDefaults) AlertDefaults {
	pick := func(kind AlertKind) int64 {
		var first int64

		for _, p := range all {
			switch {
			case !p.CoversAlert(kind):
			case p.ID == stored.For(kind):
				return p.ID
			case first == 0 && !p.Batch:
				first = p.ID
			}
		}

		return first
	}

	return AlertDefaults{
		Dependabot: pick(AlertDependabot), CodeScanning: pick(AlertCodeScanning), SecretScanning: pick(AlertSecretScanning),
	}
}

// defaultPrefKey returns the preference holding the default prompt for kind.
func defaultPrefKey(kind item.Kind) string {
	if kind == item.KindPR {
		return prefDefaultPR
	}

	return prefDefaultIssue
}

// fromRow converts a stored row to a Prompt with no usage. Its maps are never nil: the
// schema only accepts a JSON object in models and agent_args, and an empty one decodes to
// an empty map.
func fromRow(row queries.Prompt) (Prompt, error) {
	models, err := store.DecodeJSON[map[agent.ID]string](row.Models)
	if err != nil {
		return Prompt{}, fmt.Errorf("prompt %q: models: %w", row.Nickname, err)
	}

	args, err := store.DecodeJSON[map[agent.ID][]string](row.AgentArgs)
	if err != nil {
		return Prompt{}, fmt.Errorf("prompt %q: extra arguments: %w", row.Nickname, err)
	}

	kinds, err := store.DecodeJSON[[]AlertKind](row.AlertKinds)
	if err != nil {
		return Prompt{}, fmt.Errorf("prompt %q: kinds of alert: %w", row.Nickname, err)
	}

	p := Prompt{
		ID: row.ID, UUID: row.UUID, Name: row.Name, Nickname: row.Nickname, AppliesTo: AppliesTo(row.AppliesTo),
		AlertKinds: cleanAlertKinds(kinds), Body: row.Body,
		Purpose: purposeOf(Purpose(row.Purpose)), ReplyAction: ReplyAction(row.ReplyAction),
		Models: agent.CloneModels(models), Effort: row.Effort, PlanMode: row.PlanMode, Worktree: row.Worktree,
		ExtraArgs: agent.CloneArgs(args), ExtraFlags: agent.JoinArgs(args), StarterKey: row.StarterKey,
		Usage:     normalizeUsage(Usage{}),
		CreatedAt: clock.Format(row.CreatedAt),
		UpdatedAt: clock.Format(row.UpdatedAt),
	}

	p.FixPass = p.Purpose == PurposeAgent && p.AppliesTo.Covers(item.KindPR) && fixlist.InPrompt(p.Body)
	p.Batch = p.IsAlert() && UsesFixUnits(p.Body)
	p.FailedRun = p.IsRepo() && UsesRun(p.Body)

	if st, ok := starterFor(row.StarterKey); ok {
		p.Modified = !matchesStarter(p, st)
	}

	return p, nil
}

// matchesStarter reports whether a prompt still has its starter's title, text, and
// settings. The nickname may differ: Reset keeps it when another prompt took it.
func matchesStarter(p Prompt, st Starter) bool {
	return p.Name == st.Name && p.AppliesTo == st.AppliesTo && slices.Equal(p.AlertKinds, st.AlertKinds) &&
		p.Body == st.Body && p.ReplyAction == st.ReplyAction &&
		agent.EqualModels(p.Models, st.Models) && p.Effort == st.Effort && sameBool(p.PlanMode, st.PlanMode) &&
		sameBool(p.Worktree, st.Worktree) && agent.EqualArgs(p.ExtraArgs, st.ExtraArgs)
}

// sameBool reports whether two optional settings are equal.
func sameBool(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}

	return *a == *b
}

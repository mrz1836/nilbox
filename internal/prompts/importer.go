package prompts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// promptsTable is the table a backup's prompts are read from.
const promptsTable = "prompts"

// Names an import gives a prompt that came without any.
const (
	untitledName     = "Imported prompt"
	untitledNickname = "Imported"
)

// starterKeyPattern matches a starter key a prompt file may carry; any other is dropped.
var starterKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ImportOutcome says what importing a prompt does.
type ImportOutcome string

// What importing a prompt does.
const (
	// ImportAdd adds the prompt under its own nickname.
	ImportAdd ImportOutcome = "add"

	// ImportRename adds the prompt under a free nickname, because another prompt has its
	// own.
	ImportRename ImportOutcome = "rename"

	// ImportReplace saves the prompt over the library's copy of the same starter, which was
	// never changed, so nothing of the user's is lost: the starter's text stays one Reset
	// away.
	ImportReplace ImportOutcome = "replace"

	// ImportSkip leaves the prompt out, because the library already holds it.
	ImportSkip ImportOutcome = "skip"
)

// ImportEntry is one prompt a source holds, and what importing it would do.
type ImportEntry struct {
	// Prompt is the prompt as it would be imported: its names trimmed to fit, and any
	// setting this build would refuse left out.
	Prompt BundlePrompt `json:"prompt"`

	// Outcome is what importing it would do.
	Outcome ImportOutcome `json:"outcome"`

	// Nickname is the nickname it would be saved under, or the nickname of the prompt that
	// already holds it, for ImportSkip.
	Nickname string `json:"nickname"`

	// Replaces is the nickname of the starter it would be saved over, for ImportReplace.
	Replaces string `json:"replaces"`

	// Notes says what was changed to import it, and what to fix before it can launch.
	Notes []string `json:"notes"`
}

// ImportResult says what Import did.
type ImportResult struct {
	// Added counts the prompts added, Replaced the starters saved over, and Skipped the
	// prompts the library already held.
	Added    int `json:"added"`
	Replaced int `json:"replaced"`
	Skipped  int `json:"skipped"`

	// Defaults counts the library's defaults the import changed: its default prompts and
	// its default replies.
	Defaults int `json:"defaults"`

	// First is the ID of the first prompt added or saved over, for the window to open, or 0
	// when there was none.
	First int64 `json:"first"`
}

// planned is an ImportEntry with what storing it needs.
type planned struct {
	ImportEntry

	// target is the ID of the prompt it is saved over, for ImportReplace.
	target int64

	// held is the ID of the prompt that already holds it, for ImportSkip.
	held int64

	// keepStarter says whether it is stored with its starter key: a library holds one
	// prompt per starter, so a second one is stored as the user's own.
	keepStarter bool
}

// stored returns the prompt as Import stores it.
func (p planned) stored() Prompt {
	out := Prompt{
		UUID: p.Prompt.UUID, Name: p.Prompt.Name, Nickname: p.Nickname, AppliesTo: p.Prompt.AppliesTo,
		AlertKinds: alertKindsOf(p.Prompt.Purpose, p.Prompt.AppliesTo, p.Prompt.AlertKinds),
		Body:       p.Prompt.Body, Purpose: purposeOf(p.Prompt.Purpose), ReplyAction: p.Prompt.Action,
		Models: agent.CloneModels(p.Prompt.Models), Effort: p.Prompt.Effort, PlanMode: p.Prompt.PlanMode,
		Worktree: p.Prompt.Worktree, ExtraArgs: agent.CloneArgs(p.Prompt.ExtraArgs),
	}

	if p.keepStarter {
		out.StarterKey = p.Prompt.StarterKey
	}

	return out
}

// planner works out what importing prompts into a library does, one prompt at a time,
// each as though the ones before it were imported already. It decides only from the
// library it was given, so a preview and the import that follows it agree.
type planner struct {
	// lib is the library, with each prompt planned so far added or saved over. A prompt
	// planned to be added has ID 0.
	lib []Prompt

	// usage says where each stored prompt is a default.
	usage map[int64]Usage

	// replaced marks the stored prompts already planned to be saved over.
	replaced map[int64]bool

	// faithful plans every prompt as an addition, as a restore does: it skips nothing and
	// saves over nothing, so the library comes back exactly as it was.
	faithful bool
}

// newPlanner returns a planner for importing into lib, whose prompts are defaults where
// usage says.
func newPlanner(lib []Prompt, usage map[int64]Usage) *planner {
	return &planner{lib: slices.Clone(lib), usage: usage, replaced: map[int64]bool{}}
}

// plan says what importing in does, and records it.
func (pl *planner) plan(in BundlePrompt) planned {
	p, notes := cleanImport(in)
	e := planned{Prompt: p, Notes: textutil.NonNil(notes)}

	if !pl.faithful {
		if held, ok := pl.holding(p); ok {
			e.Outcome, e.Nickname, e.held = ImportSkip, held.Nickname, held.ID

			return e
		}

		if at, ok := pl.replaceable(p); ok {
			// The prompt saved over keeps its own UUID, so what names it still does.
			target := pl.lib[at]
			e.Outcome, e.Replaces, e.target, e.keepStarter = ImportReplace, target.Nickname, target.ID, true
			e.Nickname = pl.freeNickname(p.Nickname, at)
			e.Prompt.UUID = target.UUID
			pl.replaced[target.ID] = true
			pl.lib[at] = e.stored()
			pl.lib[at].ID, pl.lib[at].StarterKey = target.ID, target.StarterKey

			return e
		}
	}

	e.Outcome, e.Nickname = ImportAdd, pl.freeNickname(p.Nickname, -1)
	if e.Nickname != p.Nickname {
		e.Outcome = ImportRename
	}

	e.keepStarter = p.StarterKey != "" && !pl.hasStarter(p.StarterKey)
	e.Prompt.UUID = pl.freeUUID(p.UUID)
	pl.lib = append(pl.lib, e.stored())

	return e
}

// freeUUID returns u when no prompt in the library has it, so a prompt added keeps the UUID
// its file gave it, and otherwise "", for the store to give it a new one.
func (pl *planner) freeUUID(u string) string {
	if u == "" || slices.ContainsFunc(pl.lib, func(q Prompt) bool { return q.UUID == u }) {
		return ""
	}

	return u
}

// holding returns the library's prompt that already holds p: one with the same title,
// text, and settings, whatever its nickname, or, when p is a starter the user never
// changed, the library's copy of that starter.
func (pl *planner) holding(p BundlePrompt) (Prompt, bool) {
	untouched := untouchedImport(p)

	for _, q := range pl.lib {
		if (untouched && q.StarterKey == p.StarterKey) || sameContent(q, p) {
			return q, true
		}
	}

	return Prompt{}, false
}

// replaceable returns the index of the stored starter p would be saved over: the
// library's copy of p's starter, still as it was added, not yet saved over by this
// import, and only when p can take that copy's place (takesPlace).
func (pl *planner) replaceable(p BundlePrompt) (int, bool) {
	if p.StarterKey == "" {
		return 0, false
	}

	for i, q := range pl.lib {
		if q.ID == 0 || q.StarterKey != p.StarterKey || pl.replaced[q.ID] || !untouchedStored(q) {
			continue
		}

		if takesPlace(p, q, pl.usage[q.ID]) {
			return i, true
		}
	}

	return 0, false
}

// takesPlace reports whether p can be saved over the stored prompt q, used as usage says:
// p applies to every kind of item q is a default for, can be every default reply q is, and
// covers every kind of security alert q is the default for, and it makes q no prompt for
// repositories or for alerts while a routine runs q, as the editor refuses that switch.
func takesPlace(p BundlePrompt, q Prompt, usage Usage) bool {
	covers := !slices.ContainsFunc(usage.Kinds, func(k item.Kind) bool { return !p.AppliesTo.Covers(k) })
	fits := !slices.ContainsFunc(usage.Replies, func(s ReplySlot) bool { return !s.takes(p.Purpose, p.Action, p.AppliesTo) })
	alerts := !slices.ContainsFunc(usage.Alerts, func(k AlertKind) bool { return !bundledAsPrompt(p).CoversAlert(k) })
	switches := !p.AppliesTo.coversItems() && q.AppliesTo.coversItems() && len(usage.Routines) > 0

	return covers && fits && alerts && !switches
}

// hasStarter reports whether the library holds a prompt from the starter key.
func (pl *planner) hasStarter(key string) bool {
	return slices.ContainsFunc(pl.lib, func(q Prompt) bool { return q.StarterKey == key })
}

// freeNickname returns base when no prompt but the one at index except (-1 for none) has
// it, ignoring case, or else base followed by the lowest free number, as in "Review 2",
// cut so it stays within the nickname limit.
func (pl *planner) freeNickname(base string, except int) string {
	base = textutil.Clip(base, maxNicknameRunes)

	for n := 1; ; n++ {
		candidate := base

		if n > 1 {
			suffix := " " + strconv.Itoa(n)
			candidate = textutil.Clip(base, maxNicknameRunes-utf8.RuneCountInString(suffix)) + suffix
		}

		if !pl.taken(candidate, except) {
			return candidate
		}
	}
}

// taken reports whether a prompt but the one at index except has nickname, ignoring
// case.
func (pl *planner) taken(nickname string, except int) bool {
	for i, q := range pl.lib {
		if i != except && strings.EqualFold(q.Nickname, nickname) {
			return true
		}
	}

	return false
}

// cleanImport returns a prompt read from a file or a backup as this build would store
// it, with notes on what it changed and what to fix. It drops nothing the user wrote:
// names are trimmed to fit, a missing one is filled in, and a text with problems is kept
// for the user to fix in the editor. Only settings this build would refuse are left out,
// each with a note, so a file can never pass the agent a flag the editor would refuse.
func cleanImport(in BundlePrompt) (BundlePrompt, []string) {
	var notes []string

	p := in
	p.Name, p.Nickname = oneLine(p.Name), oneLine(p.Nickname)
	p.Body = strings.ReplaceAll(p.Body, "\r\n", "\n")
	p.Effort = strings.TrimSpace(p.Effort)

	if p.StarterKey = strings.TrimSpace(p.StarterKey); !starterKeyPattern.MatchString(p.StarterKey) {
		p.StarterKey = ""
	}

	// A UUID that isn't one is dropped, and the prompt is given a new one.
	p.UUID, _ = textutil.CanonicalUUID(strings.TrimSpace(p.UUID))

	p.Name, p.Nickname = cmpOr(p.Name, p.Nickname, untitledName), cmpOr(p.Nickname, p.Name, untitledNickname)
	p.Name, p.Nickname = textutil.Clip(p.Name, maxNameRunes), textutil.Clip(p.Nickname, maxNicknameRunes)

	// A starter whose text is still one an earlier build shipped comes in with this
	// build's text, and one whose title and nickname are still a pair an earlier build
	// shipped with this build's names, its settings as the file has them, as Seed brings a
	// stored copy up to date, so a file never brings back a text or a name a later build
	// changed.
	if current, ok := upToDate(bundledAsPrompt(p)); ok {
		p.Body, p.Name, p.Nickname = current.Body, current.Name, current.Nickname
	}

	if p.Purpose == PurposeReply {
		return cleanReply(p)
	}

	p.Purpose, p.Action = PurposeAgent, ""

	switch p.AppliesTo {
	case AppliesToPR, AppliesToIssue, AppliesToAny, AppliesToRepo, AppliesToAlert:
	default:
		p.AppliesTo = AppliesToAny

		notes = append(notes, "It didn’t say what it’s for, so it applies to both pull requests and issues.")
	}

	var settingNotes []string

	p.AlertKinds, settingNotes = cleanImportKinds(p.AppliesTo, p.AlertKinds)
	notes = append(notes, settingNotes...)

	p.Models, p.ExtraArgs, settingNotes = cleanAgentSettings(p.Models, p.ExtraArgs)
	notes = append(notes, settingNotes...)

	if agent.ValidateEffortAny(p.Effort) != nil {
		notes = append(notes, fmt.Sprintf("Its effort, %q, was left out: it isn’t one of the levels.", p.Effort))
		p.Effort = ""
	}

	if t, _ := Parse(p.Body, p.AppliesTo, p.AlertKinds...); t == nil {
		notes = append(notes, "Its text has problems to fix before it can launch.")
	}

	return p, notes
}

// cleanImportKinds returns the kinds of security alert an imported agent prompt that applies
// to appliesTo covers of kinds, as this build stores them, with a note for what it changed:
// for a prompt for alerts, the kinds this build knows, each once, in order, and none when it
// named none of them, which no launch then takes until the editor gives it some; and none
// for every other prompt. A file can never give a prompt a kind it didn't name.
func cleanImportKinds(appliesTo AppliesTo, kinds []AlertKind) ([]AlertKind, []string) {
	clean := alertKindsOf(PurposeAgent, appliesTo, kinds)

	switch {
	case appliesTo != AppliesToAlert:
		return clean, nil
	case len(clean) == 0:
		return clean, []string{"It didn’t say which kinds of security alert it’s for, so it fixes none until you choose them."}
	case slices.ContainsFunc(kinds, func(k AlertKind) bool { return !k.Valid() }):
		return clean, []string{"The kinds of alert this version doesn’t know were left out."}
	default:
		return clean, nil
	}
}

// cleanReply returns a reply read from a file or a backup as this build would store it:
// with no launch settings, for one of the reviews, a comment when the file names none this
// build knows, and for pull requests unless it is a comment reply that says it is for
// issues or both. A reply is never for repositories: one a file says is applies to pull
// requests, as one that names nothing this build knows does.
func cleanReply(p BundlePrompt) (BundlePrompt, []string) {
	var notes []string

	p.Effort, p.PlanMode, p.Worktree = "", nil, nil
	p.Models, p.ExtraArgs = map[agent.ID]string{}, map[agent.ID][]string{}

	if !p.Action.valid() {
		notes = append(notes, "It didn’t say which review it’s for, so it’s a reply for comments.")
		p.Action = ReplyComment
	}

	// A reply that names nothing this build knows applies to pull requests, as every reply
	// did before comment replies could be for issues, and so does one that says it is for
	// repositories or for security alerts, which no reply is.
	p.AlertKinds = nil

	switch p.AppliesTo {
	case AppliesToPR, AppliesToIssue, AppliesToAny:
	case AppliesToRepo, AppliesToAlert:
		p.AppliesTo = AppliesToPR
	default:
		p.AppliesTo = AppliesToPR
	}

	p.AppliesTo = replyAppliesTo(p.Action, p.AppliesTo)

	if t, _ := ParseReply(p.Body, p.AppliesTo); t == nil {
		notes = append(notes, "Its text has problems to fix before it can be used.")
	}

	return p, notes
}

// cleanAgentSettings returns each agent's model and extra arguments as this build would
// store them, with a note for each one it left out: an agent this build does not know, a
// model the agent would misread, and flags the editor would refuse.
func cleanAgentSettings(models map[agent.ID]string, args map[agent.ID][]string) (map[agent.ID]string, map[agent.ID][]string, []string) {
	outModels, notes := cleanModels(models)
	outArgs, argNotes := cleanArgs(args)

	return outModels, outArgs, append(notes, argNotes...)
}

// cleanModels keeps each model an agent this build knows would take.
func cleanModels(models map[agent.ID]string) (map[agent.ID]string, []string) {
	var notes []string

	out := map[agent.ID]string{}

	for _, id := range slices.Sorted(maps.Keys(models)) {
		model := strings.TrimSpace(models[id])

		switch a, err := agent.Lookup(id); {
		case model == "":
		case err != nil || id == agent.Inherit:
			notes = append(notes, fmt.Sprintf("Its model for %q was left out: this version doesn’t know that agent.", id))
		case agent.ValidateModel(model) != nil:
			notes = append(notes, fmt.Sprintf("Its %s model, %q, was left out: a model is one word.", a.Name, model))
		default:
			out[id] = model
		}
	}

	return out, notes
}

// cleanArgs keeps each agent's extra arguments the editor would accept.
func cleanArgs(args map[agent.ID][]string) (map[agent.ID][]string, []string) {
	var notes []string

	out := map[agent.ID][]string{}

	for _, id := range slices.Sorted(maps.Keys(args)) {
		list := textutil.NonNil(args[id])
		if len(list) == 0 {
			continue
		}

		a, err := agent.Lookup(id)
		if err != nil || id == agent.Inherit {
			notes = append(notes, fmt.Sprintf("Its extra flags for %q were left out: this version doesn’t know that agent.", id))

			continue
		}

		if _, fields := agent.CheckOverrides(id, "", "", agent.Join(list)); len(fields) > 0 {
			notes = append(notes, fmt.Sprintf("Its %s flags were left out. %s", a.Name, fields[0].Message))

			continue
		}

		out[id] = slices.Clone(list)
	}

	return out, notes
}

// oneLine trims s and turns every run of spaces and control characters in it into one
// space.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// cmpOr returns the first of values that is not empty.
func cmpOr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}

// untouchedImport reports whether p is a starter exactly as this build adds it. Only
// the text decides, never the times a file records: a library brought back from a
// backup stamps its prompts anew, so their times say nothing of what was edited.
func untouchedImport(p BundlePrompt) bool {
	st, ok := starterFor(p.StarterKey)

	return ok && matchesStarter(bundledAsPrompt(p), st)
}

// untouchedStored reports whether a stored prompt is a starter exactly as this build adds
// it, so saving another version of it over it loses nothing.
func untouchedStored(p Prompt) bool {
	_, ok := starterFor(p.StarterKey)

	return ok && !p.Modified
}

// sameContent reports whether a stored prompt and an imported one have the same title,
// text, and settings, whatever their nicknames.
func sameContent(q Prompt, p BundlePrompt) bool {
	return q.Name == p.Name && q.AppliesTo == p.AppliesTo && slices.Equal(q.AlertKinds, p.AlertKinds) &&
		q.Body == p.Body && purposeOf(q.Purpose) == purposeOf(p.Purpose) && q.ReplyAction == p.Action &&
		sameSettings(q, p)
}

// sameSettings reports whether a stored prompt and an imported one have the same launch
// settings.
func sameSettings(q Prompt, p BundlePrompt) bool {
	return agent.EqualModels(q.Models, p.Models) && q.Effort == p.Effort && sameBool(q.PlanMode, p.PlanMode) &&
		sameBool(q.Worktree, p.Worktree) && agent.EqualArgs(q.ExtraArgs, p.ExtraArgs)
}

// bundledAsPrompt returns a portable prompt as a Prompt, for comparing with a starter.
func bundledAsPrompt(p BundlePrompt) Prompt {
	return Prompt{
		UUID: p.UUID, Name: p.Name, Nickname: p.Nickname, AppliesTo: p.AppliesTo,
		AlertKinds: alertKindsOf(p.Purpose, p.AppliesTo, p.AlertKinds), Body: p.Body,
		Purpose: purposeOf(p.Purpose), ReplyAction: p.Action, Models: agent.CloneModels(p.Models), Effort: p.Effort,
		PlanMode: p.PlanMode, Worktree: p.Worktree, ExtraArgs: agent.CloneArgs(p.ExtraArgs), StarterKey: p.StarterKey,
	}
}

// importInto plans prompts against the library st holds and stores them, inside the
// transaction st is joined to. Starters it stores are recorded as added, so Seed never
// adds them again. It returns, beside what it did, the ID each nickname among prompts
// ended up under: the prompt added or saved over, or the one that already held it, the
// first where two share a nickname, for what names the prompts by nickname, such as
// their defaults.
func importInto(ctx context.Context, st *Store, prompts []BundlePrompt, usage map[int64]Usage,
) (ImportResult, map[string]int64, error) {
	lib, err := st.All(ctx)
	if err != nil {
		return ImportResult{}, nil, err
	}

	pl := newPlanner(lib, usage)

	var (
		res   ImportResult
		keys  []string
		links = map[string]int64{}
	)

	for _, in := range prompts {
		e := pl.plan(in)

		id, storeErr := storePlanned(ctx, st, e)
		if storeErr != nil {
			return ImportResult{}, nil, storeErr
		}

		if _, seen := links[in.Nickname]; !seen {
			links[in.Nickname] = cmp.Or(id, e.held)
		}

		if res.tally(e, id) && e.keepStarter {
			keys = append(keys, e.Prompt.StarterKey)
		}
	}

	return res, links, recordStarters(ctx, st, keys)
}

// tally counts e, stored under id, and reports whether it was stored rather than skipped.
func (r *ImportResult) tally(e planned, id int64) bool {
	switch e.Outcome {
	case ImportSkip:
		r.Skipped++

		return false
	case ImportReplace:
		r.Replaced++
	case ImportAdd, ImportRename:
		r.Added++
	}

	if r.First == 0 {
		r.First = id
	}

	return true
}

// storePlanned stores one planned prompt and returns its ID, or 0 for one skipped.
func storePlanned(ctx context.Context, st *Store, e planned) (int64, error) {
	switch e.Outcome {
	case ImportSkip:
		return 0, nil
	case ImportReplace:
		if err := st.update(ctx, e.target, e.stored()); err != nil {
			return 0, fmt.Errorf("import %q: %w", e.Nickname, err)
		}

		return e.target, nil
	case ImportAdd, ImportRename:
		id, err := st.insert(ctx, e.stored())
		if err != nil {
			return 0, fmt.Errorf("import %q: %w", e.Nickname, err)
		}

		return id, nil
	default:
		return 0, fmt.Errorf("import %q: %w: %q", e.Nickname, ErrUnknownSource, e.Outcome)
	}
}

// recordStarters adds keys to the starters the library has been given.
func recordStarters(ctx context.Context, st *Store, keys []string) error {
	if len(keys) == 0 {
		return nil
	}

	seeded, err := st.seeded(ctx)
	if err != nil {
		return err
	}

	for _, key := range keys {
		seeded = appendUnique(seeded, key)
	}

	return st.setSeeded(ctx, seeded)
}

// promptColumns are the columns a backup's prompts are read from. A backup an older build
// wrote may lack some, and each one missing takes its default.
func promptColumns() []string {
	return []string{
		"id", "name", "nickname", "applies_to", "body", "model", "models", "effort", "plan_mode", "worktree",
		"extra_args", "agent_args", "starter_key", "created_at", "updated_at", "purpose", "reply_action", "uuid",
		"alert_kinds",
	}
}

// readSnapshotBundle reads the prompt library in the database file at path, whichever
// build wrote it, as a Bundle: the prompts, and, where the backup still has them, the
// app's default prompts and the starters it had added. The file is never changed.
func readSnapshotBundle(ctx context.Context, path string) (Bundle, error) {
	b, _, err := readSnapshot(ctx, path)

	return b, err
}

// snapshotIDs are what a backup's prompt IDs stood for there: each prompt's nickname and
// its UUID, by its ID, for what in the backup names prompts by ID.
type snapshotIDs struct {
	nicknames map[int64]string
	uuids     map[int64]string
}

// readSnapshot is readSnapshotBundle that also returns each prompt's nickname and UUID by
// its ID in the backup.
func readSnapshot(ctx context.Context, path string) (Bundle, snapshotIDs, error) {
	snap, err := store.OpenSnapshot(ctx, path)
	if err != nil {
		return Bundle{}, snapshotIDs{}, err
	}

	defer func() { _ = snap.Close() }()

	rows, err := snap.Rows(ctx, promptsTable, promptColumns()...)
	if err != nil {
		return Bundle{}, snapshotIDs{}, err
	}

	b := Bundle{
		Format: BundleFormat, Version: BundleVersion, StartersAdded: []string{}, SlotsSeeded: []string{},
		Prompts: []BundlePrompt{},
	}
	ids := snapshotIDs{nicknames: map[int64]string{}, uuids: map[int64]string{}}

	for _, row := range rows {
		models, args := snapshotSettings(row)
		p := BundlePrompt{
			UUID: row.Text("uuid"), Name: row.Text("name"), Nickname: row.Text("nickname"),
			AppliesTo: AppliesTo(row.Text("applies_to")), Body: row.Text("body"), Models: models, Effort: row.Text("effort"),
			PlanMode: row.Bool("plan_mode"), Worktree: row.Bool("worktree"), ExtraArgs: args,
			StarterKey: row.Text("starter_key"), CreatedAt: row.Time("created_at"), UpdatedAt: row.Time("updated_at"),
			Purpose: purposeOf(Purpose(row.Text("purpose"))), Action: ReplyAction(row.Text("reply_action")),
			AlertKinds: snapshotKinds(row),
		}

		if id, ok := row.Int("id"); ok {
			ids.nicknames[id], ids.uuids[id] = p.Nickname, p.UUID
		}

		b.Prompts = append(b.Prompts, p)
	}

	// The library's own records come back too where the backup has them; the prompts come
	// back without them.
	b.Defaults, b.StartersAdded, b.SlotsSeeded = snapshotRecords(ctx, snap.DB(), ids)

	return b, ids, nil
}

// snapshotRecords reads a backup's default prompts, its situations' prompts, and its
// default replies, by the nicknames and the UUIDs of the prompts with those IDs, the
// starters it had added, and the situations' slots it had filled. A backup without them, as
// an older build's, or whose prefs can't be read, has none.
func snapshotRecords(ctx context.Context, db *sql.DB, ids snapshotIDs) (BundleDefaults, []string, []string) {
	keys := make([]string, 0, 2+len(DefaultSlots()))
	keys = append(keys, prefSeeded, prefSeededSlots)

	for _, slot := range DefaultSlots() {
		keys = append(keys, slotPrefKey(slot))
	}

	values, err := prefs.New(db, nil).GetMany(ctx, keys...)
	if err != nil {
		return BundleDefaults{}, []string{}, []string{}
	}

	var defaults BundleDefaults

	for _, slot := range DefaultSlots() {
		id := idText(values[slotPrefKey(slot)])
		if nickname := ids.nicknames[id]; nickname != "" {
			defaults.Set(slot, nickname)
			defaults.setUUID(slot, ids.uuids[id])
		}
	}

	return defaults, snapshotList(values[prefSeeded]), snapshotList(values[prefSeededSlots])
}

// snapshotKinds reads the kinds of security alert a backed-up prompt covers; a backup from
// before them, and a prompt that covers none, has none, nil as a file's.
func snapshotKinds(row store.Row) []AlertKind {
	stored := row.Strings("alert_kinds")
	if len(stored) == 0 {
		return nil
	}

	out := make([]AlertKind, 0, len(stored))

	for _, kind := range stored {
		out = append(out, AlertKind(kind))
	}

	return out
}

// snapshotList reads a list a backup's prefs keep as JSON; a missing or unreadable one is
// empty.
func snapshotList(stored string) []string {
	list, err := store.DecodeJSON[[]string](stored)
	if err != nil || list == nil {
		return []string{}
	}

	return list
}

// snapshotSettings reads a backed-up prompt's models and extra arguments: the per-agent
// columns where the backup has them, and otherwise the single model and list an older build
// kept, which were Claude's.
func snapshotSettings(row store.Row) (map[agent.ID]string, map[agent.ID][]string) {
	return SnapshotModels(row, "models", "model"), SnapshotArgs(row, "agent_args", "extra_args")
}

// SnapshotModels reads each agent's model from a backup's row: from the per-agent column
// where the backup has it, else the older single column, which was Claude's.
func SnapshotModels(row store.Row, perAgent, single string) map[agent.ID]string {
	if row.Has(perAgent) {
		out := map[agent.ID]string{}
		for id, model := range row.StringMap(perAgent) {
			out[agent.ID(id)] = model
		}

		return agent.CloneModels(out)
	}

	return agent.CloneModels(map[agent.ID]string{agent.Claude: row.Text(single)})
}

// SnapshotArgs reads each agent's extra arguments from a backup's row, as SnapshotModels
// reads its models.
func SnapshotArgs(row store.Row, perAgent, single string) map[agent.ID][]string {
	if row.Has(perAgent) {
		out := map[agent.ID][]string{}
		for id, args := range row.StringLists(perAgent) {
			out[agent.ID(id)] = args
		}

		return agent.CloneArgs(out)
	}

	return agent.CloneArgs(map[agent.ID][]string{agent.Claude: row.Strings(single)})
}

// slotPrefKey returns the preference holding slot's default: a kind's, a situation's, a
// reply's, or a kind of security alert's.
func slotPrefKey(slot DefaultSlot) string {
	kind, alert := slot.alertKind()

	switch {
	case slot == DefaultSlotPR:
		return prefDefaultPR
	case slot == DefaultSlotIssue:
		return prefDefaultIssue
	case slot.situation():
		return situationPrefKey(slot)
	case alert:
		return alertPrefKey(kind)
	default:
		return replyPrefKey(ReplySlot(slot))
	}
}

// idText reads a stored prompt ID, or 0.
func idText(s string) int64 {
	id, _ := strconv.ParseInt(s, 10, 64) // a missing or bad value names no prompt

	return id
}

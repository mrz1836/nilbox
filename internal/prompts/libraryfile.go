package prompts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// LibraryFile is the copy of the prompt library the app keeps in a plain file beside its
// database, in the prompt file format (see Bundle). The database stays the library's
// home; the file is written whole after every change to the library, so the prompts
// outlive a database that is lost, damaged, or set aside: Restore brings them back from
// it, and Import lists it among the backups. A person can read it, copy it, or keep it
// in their own backups, since it is plain JSON.
type LibraryFile struct {
	path  string
	app   string
	clock clock.Clock

	// mu makes each Save read the library and write the file before the next one starts,
	// so the file always ends up holding the latest library.
	mu sync.Mutex
}

// NewLibraryFile returns the library file at path, which records app as the version that
// wrote it and stamps it from c (nil for the system clock).
func NewLibraryFile(path, app string, c clock.Clock) *LibraryFile {
	return &LibraryFile{path: path, app: app, clock: clock.Or(c)}
}

// Path returns where the file is.
func (f *LibraryFile) Path() string {
	return f.path
}

// Save writes the whole library st holds to the file, replacing it in one step.
func (f *LibraryFile) Save(ctx context.Context, st *Store) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	lib, err := st.Library(ctx)
	if err != nil {
		return err
	}

	kept, err := st.records(ctx)
	if err != nil {
		return err
	}

	data, err := EncodeBundle(newBundle(lib, kept, nil, f.clock.Now(), f.app))
	if err != nil {
		return err
	}

	return appdata.WriteFile(f.path, data)
}

// Load reads the file. A file that is not there is an error matching fs.ErrNotExist.
func (f *LibraryFile) Load() (Bundle, error) {
	return readBundleFile(f.path)
}

// Restored says what Restore brought back.
type Restored struct {
	// Count is how many prompts came back.
	Count int

	// From is the file they came from: the database set aside, or the library file. It is
	// "" when nothing was restored.
	From string

	// IDs maps each nickname the source gave a prompt to the ID it was restored under, so
	// what names prompts by nickname, such as the launch defaults' copy, can find them.
	IDs map[string]int64

	// UUIDs maps each restored prompt's UUID to its ID, so what names prompts by UUID finds
	// them first, whatever the restore made of their nicknames.
	UUIDs map[string]int64

	// Nicknames and PromptUUIDs map each prompt's ID in the database set aside to its
	// nickname and its UUID there, so what that database names by ID can be matched to IDs;
	// they are nil when the prompts came from the library file.
	Nicknames   map[int64]string
	PromptUUIDs map[int64]string
}

// Restore brings back a library the app lost. It runs only on a library that is new,
// one no starter was ever added to and that holds no prompt, as after a database was set
// aside, damaged, or deleted, and before Seed adds the starters. It reads the database
// set aside at startup when there is one (setAside is "" when there is not), and
// otherwise the library file (nil for none), and adds every prompt in it, with the
// app's default prompts and the records of the starters already added and the
// situations' slots already filled, so a starter the user deleted stays deleted and a
// slot they cleared stays cleared. A source it cannot read is skipped for the next, and
// named in the error; nothing is restored when neither can be read.
func Restore(ctx context.Context, st *Store, setAside string, file *LibraryFile) (Restored, error) {
	exists, err := st.libraryExists(ctx)
	if err != nil || exists {
		return Restored{}, err
	}

	var errs []error

	if setAside != "" {
		b, ids, readErr := readSnapshot(ctx, setAside)
		if readErr == nil {
			restored, restoreErr := restoreBundle(ctx, st, b, setAside)
			restored.Nicknames, restored.PromptUUIDs = ids.nicknames, ids.uuids

			return restored, restoreErr
		}

		errs = append(errs, fmt.Errorf("read the prompts in the database set aside: %w", readErr))
	}

	if file == nil {
		return Restored{}, errors.Join(errs...)
	}

	b, err := file.Load()

	switch {
	case err == nil:
		restored, restoreErr := restoreBundle(ctx, st, b, file.Path())

		return restored, errors.Join(append(errs, restoreErr)...)
	case !errors.Is(err, fs.ErrNotExist):
		errs = append(errs, fmt.Errorf("read the copy of the prompt library: %w", err))
	}

	return Restored{}, errors.Join(errs...)
}

// restoreBundle adds every prompt in b to the new library st holds, with b's default
// prompts and its records of the starters added and the situations' slots filled, all of
// it or, when a write fails, none. A file without the slots filled, as an older build's,
// leaves Seed to fill each slot once. from is the file b was read from.
func restoreBundle(ctx context.Context, st *Store, b Bundle, from string) (Restored, error) {
	var (
		ids   map[string]int64
		uuids map[string]int64
	)

	err := st.inTx(ctx, func(tx *Store) error {
		var (
			added []string
			err   error
		)

		if ids, added, err = restorePrompts(ctx, tx, b); err != nil {
			return err
		}

		if err = tx.setSeeded(ctx, added); err != nil {
			return err
		}

		if err = tx.setSeededSlots(ctx, appendUniqueAll(nil, b.SlotsSeeded)); err != nil {
			return err
		}

		if uuids, err = uuidsOf(ctx, tx); err != nil {
			return err
		}

		_, err = restoreDefaults(ctx, tx, b.Defaults, ids)

		return err
	})
	if err != nil {
		return Restored{}, fmt.Errorf("restore the prompts: %w", err)
	}

	return Restored{Count: len(b.Prompts), From: from, IDs: ids, UUIDs: uuids}, nil
}

// uuidsOf maps the UUID of every prompt st holds to its ID.
func uuidsOf(ctx context.Context, st *Store) (map[string]int64, error) {
	all, err := st.All(ctx)
	if err != nil {
		return nil, err
	}

	out := make(map[string]int64, len(all))
	for _, p := range all {
		if p.UUID != "" {
			out[p.UUID] = p.ID
		}
	}

	return out, nil
}

// restorePrompts adds every prompt in b, as it was, under a free nickname where two
// share one. It returns the ID each nickname in b was stored under, the first where two
// share one, and the starters the library has been given: b's record of them and every
// starter it stored.
func restorePrompts(ctx context.Context, st *Store, b Bundle) (map[string]int64, []string, error) {
	pl := newPlanner(nil, nil)
	pl.faithful = true

	ids := map[string]int64{}
	added := appendUniqueAll(nil, b.StartersAdded)

	for _, in := range b.Prompts {
		e := pl.plan(in)

		id, err := storePlanned(ctx, st, e)
		if err != nil {
			return nil, nil, err
		}

		if _, seen := ids[in.Nickname]; !seen {
			ids[in.Nickname] = id
		}

		if e.keepStarter {
			added = appendUnique(added, e.Prompt.StarterKey)
		}
	}

	return ids, added, nil
}

// restoreDefaults makes the prompts defaults names, by their nicknames in the file, the
// app's default prompts again, each where it is an agent prompt for the kind, and the
// replies it names the default replies again, each where it fits the slot (see
// DefaultSlot.takes). ids maps each nickname to the prompt it stands for here. It returns
// how many of the library's defaults that changed.
func restoreDefaults(ctx context.Context, st *Store, defaults BundleDefaults, ids map[string]int64) (int, error) {
	before, err := st.Defaults(ctx)
	if err != nil {
		return 0, err
	}

	changed := 0

	for _, slot := range DefaultSlots() {
		p, ok, findErr := fittingPrompt(ctx, st, ids, defaults, slot)

		switch {
		case findErr != nil:
			return 0, findErr
		case !ok:
			continue
		}

		if err = setSlot(ctx, st, slot, p.ID); err != nil {
			return 0, err
		}

		if before.Slot(slot) != p.ID {
			changed++
		}
	}

	return changed, nil
}

// fittingPrompt returns the prompt that is slot's default in defaults here (defaultPrompt),
// when there is one and it fits slot (see DefaultSlot.takes), and whether it does.
func fittingPrompt(ctx context.Context, st *Store, ids map[string]int64, defaults BundleDefaults, slot DefaultSlot,
) (Prompt, bool, error) {
	p, ok, err := defaultPrompt(ctx, st, ids, defaults, slot)
	if err != nil || !ok || !slot.fits(p) {
		return Prompt{}, false, err
	}

	return p, true, nil
}

// defaultPrompt returns the prompt that is slot's default in defaults here, and whether
// there is one: the one the source's nickname for it was restored or imported under (ids,
// the source's own prompts first), else the prompt with its UUID in the library st holds,
// as for a prompt left out of an import that the library holds already.
func defaultPrompt(ctx context.Context, st *Store, ids map[string]int64, defaults BundleDefaults, slot DefaultSlot,
) (Prompt, bool, error) {
	if p, ok, err := restoredPrompt(ctx, st, ids, defaults.For(slot)); err != nil || ok {
		return p, ok, err
	}

	u, ok := textutil.CanonicalUUID(defaults.UUIDs[slot])
	if !ok {
		return Prompt{}, false, nil
	}

	all, err := st.All(ctx)
	if err != nil {
		return Prompt{}, false, err
	}

	for _, p := range all {
		if p.UUID == u {
			return p, true, nil
		}
	}

	return Prompt{}, false, nil
}

// setSlot stores id as slot's default; 0 leaves a reply slot or a situation's with none,
// and a kind's default, or a kind of security alert's, to fall back to the first prompt
// that applies.
func setSlot(ctx context.Context, st *Store, slot DefaultSlot, id int64) error {
	if kind, ok := slot.alertKind(); ok {
		return st.setAlertDefault(ctx, kind, id)
	}

	if kind, ok := slot.kind(); ok {
		if id == 0 {
			return st.prefs.Delete(ctx, defaultPrefKey(kind))
		}

		return st.setDefault(ctx, kind, id)
	}

	if slot.situation() {
		return st.setSituationDefault(ctx, slot, id)
	}

	return st.setReplyDefault(ctx, ReplySlot(slot), id)
}

// restoredPrompt returns the prompt restored under nickname, and whether there is one.
func restoredPrompt(ctx context.Context, st *Store, ids map[string]int64, nickname string) (Prompt, bool, error) {
	id, ok := ids[nickname]
	if nickname == "" || !ok {
		return Prompt{}, false, nil
	}

	p, err := st.Lookup(ctx, id)
	if err != nil {
		return Prompt{}, false, err
	}

	return p, true, nil
}

// appendUniqueAll appends each of items that list does not hold yet.
func appendUniqueAll[S comparable](list, items []S) []S {
	for _, s := range items {
		list = appendUnique(list, s)
	}

	return list
}

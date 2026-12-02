package people

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/people/internal/queries"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The longest of each field of a contact, in characters: a name, a Slack name or handle,
// and an email address (RFC 5321's limit on a path).
const (
	maxContactName  = 100
	maxContactSlack = 80
	maxContactEmail = 254
)

// ErrInvalidContact is returned for a contact with a login GitHub could not have issued, or
// a field that is too long, holds a control character, or, for an email, is no address.
var ErrInvalidContact = errors.New("invalid contact")

// Contact is how the user reaches a person outside GitHub, which they enter themselves
// (Settings → Contacts, or the Nudge dialog) and the Nudge dialog reads to greet the person
// and address a message on Slack or by email.
type Contact struct {
	// Login is the person's GitHub login, as the user last saved it, or as asked of Lookup.
	Login string `json:"login"`

	// Name is what the user calls them, "" when unset.
	Name string `json:"name"`

	// Slack is their name or handle on Slack, and Email their email address, each "" when
	// unknown.
	Slack string `json:"slack"`
	Email string `json:"email"`

	// GitHubName is the directory's name for them, from what the app read on GitHub, ""
	// when it has none.
	GitHubName string `json:"githubName"`

	// Saved reports a contact the user kept. Lookup of anyone else returns one unsaved,
	// with only Login and GitHubName.
	Saved bool `json:"saved"`

	// UpdatedAt is when the user last saved it, as RFC 3339, "" while unsaved.
	UpdatedAt string `json:"updatedAt"`
}

// ContactsConfig configures Contacts.
type ContactsConfig struct {
	Pool  *sql.DB
	Clock clock.Clock
}

// Contacts keeps how the user reaches people outside GitHub, in the people_contacts table:
// the user's own data, unlike the rest of the directory, so nothing prunes it and Forget
// keeps it. It makes no request. It is safe for concurrent use.
type Contacts struct {
	db    *sql.DB
	q     *queries.Queries
	clock clock.Clock
}

// NewContacts returns Contacts over cfg.
func NewContacts(cfg ContactsConfig) *Contacts {
	return &Contacts{db: cfg.Pool, q: queries.New(cfg.Pool), clock: clock.Or(cfg.Clock)}
}

// List returns every contact the user kept, by login, each with the directory's name for
// the person.
func (c *Contacts) List(ctx context.Context) ([]Contact, error) {
	return listContacts(ctx, c.q)
}

// Lookup returns the contact kept for login, or, when the user kept none, an unsaved one
// with the directory's name for the person, so the Nudge dialog can greet them either way.
func (c *Contacts) Lookup(ctx context.Context, login string) (Contact, error) {
	login, key, err := contactKey(login)
	if err != nil {
		return Contact{}, err
	}

	row, err := c.q.GetContact(ctx, key)

	switch {
	case err == nil:
		return Contact{
			Login: row.Login, Name: row.Name, Slack: row.Slack, Email: row.Email, Saved: true,
			GitHubName: c.personName(ctx, key), UpdatedAt: row.UpdatedAt.UTC().Format(time.RFC3339),
		}, nil
	case errors.Is(err, sql.ErrNoRows):
		return Contact{Login: login, GitHubName: c.personName(ctx, key)}, nil
	default:
		return Contact{}, fmt.Errorf("look up the contact for %s: %w", login, err)
	}
}

// Save keeps what the user entered for in.Login (its Name, Slack, and Email, each trimmed),
// replacing what was kept, and returns every contact, read back in the same transaction. A
// contact with every field empty has nothing to keep, so Save deletes it. A login GitHub
// could not have issued, or a field Save refuses, stores nothing.
func (c *Contacts) Save(ctx context.Context, in Contact) ([]Contact, error) {
	login, key, err := contactKey(in.Login)
	if err != nil {
		return nil, err
	}

	fields, err := contactFields(in)
	if err != nil {
		return nil, err
	}

	var out []Contact

	err = store.InTx(ctx, c.db, func(tx *sql.Tx) error {
		q := c.q.WithTx(tx)

		if keepErr := keepContact(ctx, q, login, key, fields, c.clock.Now().UTC()); keepErr != nil {
			return keepErr
		}

		var listErr error

		out, listErr = listContacts(ctx, q)

		return listErr
	})
	if err != nil {
		return nil, err
	}

	return out, nil
}

// Delete forgets the contact kept for login, if any, and returns every contact left.
func (c *Contacts) Delete(ctx context.Context, login string) ([]Contact, error) {
	login, key, err := contactKey(login)
	if err != nil {
		return nil, err
	}

	var out []Contact

	err = store.InTx(ctx, c.db, func(tx *sql.Tx) error {
		q := c.q.WithTx(tx)

		if _, delErr := q.DeleteContact(ctx, key); delErr != nil {
			return fmt.Errorf("delete the contact for %s: %w", login, delErr)
		}

		var listErr error

		out, listErr = listContacts(ctx, q)

		return listErr
	})
	if err != nil {
		return nil, err
	}

	return out, nil
}

// personName is the directory's name for the person keyed key, or "" when it has none or
// can't say: a greeting falls back to none, so a failed read costs nothing but the name.
func (c *Contacts) personName(ctx context.Context, key string) string {
	name, err := c.q.GetPersonName(ctx, key)
	if err != nil {
		return ""
	}

	return name
}

// keepContact stores fields as the contact for login, keyed key, through q, stamped now, or
// deletes the contact when fields keep nothing.
func keepContact(ctx context.Context, q *queries.Queries, login, key string, fields contactValues, now time.Time) error {
	if fields.empty() {
		if _, err := q.DeleteContact(ctx, key); err != nil {
			return fmt.Errorf("delete the contact for %s: %w", login, err)
		}

		return nil
	}

	err := q.UpsertContact(ctx, queries.UpsertContactParams{
		LoginKey: key, Login: login, Name: fields.name, Slack: fields.slack, Email: fields.email,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return fmt.Errorf("save the contact for %s: %w", login, err)
	}

	return nil
}

// listContacts reads every contact through q.
func listContacts(ctx context.Context, q *queries.Queries) ([]Contact, error) {
	rows, err := q.ListContacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the contacts: %w", err)
	}

	return store.ConvertRows(rows, func(r queries.ListContactsRow) (Contact, error) {
		return Contact{
			Login: r.Login, Name: r.Name, Slack: r.Slack, Email: r.Email, GitHubName: store.Deref(r.GithubName),
			Saved: true, UpdatedAt: r.UpdatedAt.UTC().Format(time.RFC3339),
		}, nil
	})
}

// contactKey returns login trimmed, without a leading @, and the key it is kept by, or
// ErrInvalidContact for one GitHub could not have issued.
func contactKey(login string) (trimmed, key string, err error) {
	trimmed = strings.TrimPrefix(strings.TrimSpace(login), "@")
	if !repo.ValidOwner(trimmed) {
		return "", "", uierr.New(
			fmt.Sprintf("“%s” isn't a GitHub username.", strings.TrimSpace(login)),
			fmt.Errorf("%w: login %q", ErrInvalidContact, login),
		)
	}

	return trimmed, strings.ToLower(trimmed), nil
}

// contactValues are a contact's fields, trimmed and checked.
type contactValues struct {
	name, slack, email string
}

// empty reports a contact with nothing to keep.
func (v contactValues) empty() bool {
	return v.name == "" && v.slack == "" && v.email == ""
}

// contactFields trims and checks in's fields: each within its length and free of control
// characters, and an email a bare address, as a mail app's To field takes it.
func contactFields(in Contact) (contactValues, error) {
	v := contactValues{
		name:  strings.TrimSpace(in.Name),
		slack: strings.TrimSpace(in.Slack),
		email: strings.TrimSpace(in.Email),
	}

	if err := checkText("name", v.name, maxContactName); err != nil {
		return contactValues{}, err
	}

	if err := checkText("Slack name", v.slack, maxContactSlack); err != nil {
		return contactValues{}, err
	}

	if v.email != "" && !validEmail(v.email) {
		return contactValues{}, uierr.New(
			fmt.Sprintf("“%s” isn't an email address.", v.email),
			fmt.Errorf("%w: email %q", ErrInvalidContact, v.email),
		)
	}

	return v, nil
}

// checkText refuses a field longer than limit characters, or with a control character.
func checkText(field, s string, limit int) error {
	if utf8.RuneCountInString(s) > limit {
		return uierr.New(
			fmt.Sprintf("The %s is too long: keep it to %d characters.", field, limit),
			fmt.Errorf("%w: %s too long", ErrInvalidContact, field),
		)
	}

	if strings.ContainsFunc(s, unicode.IsControl) {
		return uierr.New(
			fmt.Sprintf("The %s can't hold a line break or a control character.", field),
			fmt.Errorf("%w: %s has a control character", ErrInvalidContact, field),
		)
	}

	return nil
}

// validEmail reports a bare email address: one net/mail reads as an address alone, with no
// display name or angle brackets, no space, and within RFC 5321's length.
func validEmail(s string) bool {
	if len(s) > maxContactEmail || strings.ContainsFunc(s, unicode.IsSpace) {
		return false
	}

	addr, err := mail.ParseAddress(s)

	return err == nil && addr.Name == "" && addr.Address == s
}

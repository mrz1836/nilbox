package people

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// octoSlack is the Slack name the tests keep for most people.
const octoSlack = "octo"

// newContacts returns Contacts over a fresh database, with a clock at testNow, and the
// directory over the same database.
func newContacts(t *testing.T) (*Contacts, *Service, *testutil.Clock) {
	t.Helper()

	db := testutil.DB(t)
	clk := testutil.NewClock(testNow)

	return NewContacts(ContactsConfig{Pool: db, Clock: clk}), NewService(Config{Pool: db, Clock: clk}), clk
}

func TestContactsListIsEmptyNotNil(t *testing.T) {
	t.Parallel()

	contacts, _, _ := newContacts(t)

	list, err := contacts.List(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
}

func TestContactsSaveKeepsTrimmedFieldsAndReturnsTheList(t *testing.T) {
	t.Parallel()

	contacts, _, _ := newContacts(t)

	list, err := contacts.Save(t.Context(), Contact{
		Login: " @Octo-Author ", Name: "  Octo Author ", Slack: " @octo ", Email: " octo@example.com ",
	})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, Contact{
		Login: "Octo-Author", Name: "Octo Author", Slack: "@octo", Email: "octo@example.com",
		Saved: true, UpdatedAt: testNow.Format(time.RFC3339),
	}, list[0])
}

func TestContactsSaveReplacesByLoginWhateverItsCase(t *testing.T) {
	t.Parallel()

	contacts, _, clk := newContacts(t)

	_, err := contacts.Save(t.Context(), Contact{Login: "octo-author", Slack: octoSlack, Email: "octo@example.com"})
	require.NoError(t, err)

	later := clk.Advance(time.Hour)

	list, err := contacts.Save(t.Context(), Contact{Login: "Octo-Author", Name: "Octo"})
	require.NoError(t, err)
	require.Len(t, list, 1, "one person is one contact")
	assert.Equal(t, Contact{
		Login: "Octo-Author", Name: "Octo", Saved: true, UpdatedAt: later.Format(time.RFC3339),
	}, list[0], "a save replaces every field")
}

func TestContactsSaveWithNothingDeletesTheContact(t *testing.T) {
	t.Parallel()

	contacts, _, _ := newContacts(t)

	_, err := contacts.Save(t.Context(), Contact{Login: "octo-author", Email: "octo@example.com"})
	require.NoError(t, err)

	list, err := contacts.Save(t.Context(), Contact{Login: "octo-author", Name: "  "})
	require.NoError(t, err)
	assert.Empty(t, list)

	got, err := contacts.Lookup(t.Context(), "octo-author")
	require.NoError(t, err)
	assert.False(t, got.Saved)
}

func TestContactsSaveRefusesWhatItCannotKeep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   Contact
		says string
	}{
		{"no login", Contact{Email: "octo@example.com"}, "isn't a GitHub username"},
		{"a login GitHub could not issue", Contact{Login: "octo author", Name: "Octo"}, "isn't a GitHub username"},
		{"a display name with the address", Contact{Login: "octo", Email: "Octo <octo@example.com>"}, "isn't an email address"},
		{"no domain", Contact{Login: "octo", Email: "octo"}, "isn't an email address"},
		{"a space", Contact{Login: "octo", Email: "octo @example.com"}, "isn't an email address"},
		{"a long name", Contact{Login: "octo", Name: strings.Repeat("a", maxContactName+1)}, "too long"},
		{"a long Slack name", Contact{Login: "octo", Slack: strings.Repeat("a", maxContactSlack+1)}, "too long"},
		{"a line break", Contact{Login: "octo", Slack: "octo\nother"}, "line break"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			contacts, _, _ := newContacts(t)

			_, err := contacts.Save(t.Context(), tt.in)
			require.ErrorIs(t, err, ErrInvalidContact)
			assert.Contains(t, uierr.Message(err), tt.says)

			list, err := contacts.List(t.Context())
			require.NoError(t, err)
			assert.Empty(t, list, "a refused save stores nothing")
		})
	}
}

func TestContactsLookupGivesTheDirectorysNameEitherWay(t *testing.T) {
	t.Parallel()

	contacts, directory, _ := newContacts(t)

	require.NoError(t, directory.Learn(t.Context(), exampleRepo, []Seen{
		{Login: "Octo-Author", Name: "Octo Author", Number: 7, Role: RoleAuthor, Access: true},
	}))

	unsaved, err := contacts.Lookup(t.Context(), "octo-author")
	require.NoError(t, err)
	assert.Equal(t, Contact{Login: "octo-author", GitHubName: "Octo Author"}, unsaved)

	_, err = contacts.Save(t.Context(), Contact{Login: "Octo-Author", Slack: octoSlack})
	require.NoError(t, err)

	saved, err := contacts.Lookup(t.Context(), "@octo-author")
	require.NoError(t, err)
	assert.Equal(t, Contact{
		Login: "Octo-Author", Slack: octoSlack, GitHubName: "Octo Author", Saved: true,
		UpdatedAt: testNow.Format(time.RFC3339),
	}, saved)

	list, err := contacts.List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Contact{saved}, list)

	_, err = contacts.Lookup(t.Context(), "")
	require.ErrorIs(t, err, ErrInvalidContact)
}

func TestContactsOutliveTheDirectory(t *testing.T) {
	t.Parallel()

	contacts, directory, _ := newContacts(t)

	require.NoError(t, directory.Learn(t.Context(), exampleRepo, []Seen{
		{Login: "octo-author", Name: "Octo Author", Number: 7, Role: RoleAuthor, Access: true},
	}))

	_, err := contacts.Save(t.Context(), Contact{Login: "octo-author", Email: "octo@example.com"})
	require.NoError(t, err)

	require.NoError(t, directory.Forget(t.Context()))

	list, err := contacts.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1, "forgetting the directory keeps the user's contacts")
	assert.Equal(t, "octo@example.com", list[0].Email)
	assert.Empty(t, list[0].GitHubName, "the directory's name went with it")
}

func TestContactsDeleteForgetsOne(t *testing.T) {
	t.Parallel()

	contacts, _, _ := newContacts(t)

	_, err := contacts.Save(t.Context(), Contact{Login: "octo-a", Slack: "a"})
	require.NoError(t, err)
	_, err = contacts.Save(t.Context(), Contact{Login: "octo-b", Slack: "b"})
	require.NoError(t, err)

	list, err := contacts.Delete(t.Context(), "Octo-A")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "octo-b", list[0].Login)

	list, err = contacts.Delete(t.Context(), "octo-a")
	require.NoError(t, err, "deleting one already gone is no error")
	assert.Len(t, list, 1)
}

func TestContactsReportAFailedWrite(t *testing.T) {
	t.Parallel()

	db := testutil.DB(t)
	contacts := NewContacts(ContactsConfig{Pool: db, Clock: testutil.NewClock(testNow)})

	_, err := db.ExecContext(t.Context(), `CREATE TRIGGER refuse BEFORE INSERT ON people_contacts
		BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	require.NoError(t, err)

	_, err = contacts.Save(t.Context(), Contact{Login: "octo", Slack: octoSlack})
	require.ErrorContains(t, err, "refused")

	closed := NewContacts(ContactsConfig{Pool: testutil.ClosedDB(t)})

	_, err = closed.List(t.Context())
	require.Error(t, err)
	_, err = closed.Lookup(t.Context(), "octo")
	require.Error(t, err)
	_, err = closed.Delete(t.Context(), "octo")
	require.Error(t, err)
}

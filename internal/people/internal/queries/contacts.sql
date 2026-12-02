-- name: ListContacts :many
-- ListContacts returns every contact the user kept, with GitHub's name for each person from
-- the directory, NULL when it has none.
SELECT c.login_key, c.login, c.name, c.slack, c.email, c.updated_at, p.name AS github_name
FROM people_contacts c
LEFT JOIN people p ON p.login_key = c.login_key
ORDER BY c.login_key;

-- name: GetContact :one
-- GetContact returns the contact kept for the login keyed login_key.
SELECT login_key, login, name, slack, email, updated_at
FROM people_contacts
WHERE login_key = ?;

-- name: GetPersonName :one
-- GetPersonName returns the directory's name for the person keyed login_key.
SELECT name FROM people WHERE login_key = ?;

-- name: UpsertContact :exec
-- UpsertContact keeps how the user reaches the person keyed login_key, replacing what was
-- kept, and keeping when it was first kept.
INSERT INTO people_contacts (login_key, login, name, slack, email, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (login_key) DO UPDATE SET
    login = excluded.login,
    name = excluded.name,
    slack = excluded.slack,
    email = excluded.email,
    updated_at = excluded.updated_at;

-- name: DeleteContact :execrows
-- DeleteContact drops the contact kept for the login keyed login_key.
DELETE FROM people_contacts WHERE login_key = ?;

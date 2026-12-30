# The data layer

[Docs](../README.md) › [Development](../README.md#development) · See also: [`internal/store`](../architecture/store.md), [Testing](testing.md)

The rules for the app's database: who owns a table, how a query is added, and what a transaction may
call. Read it before touching a table, a query, a migration, or a preference.

The app keeps its data in one local SQLite database. `internal/store` opens it with
`database/sql` over the pure-Go `modernc.org/sqlite` driver, so it builds without CGO. No other
package imports the driver, and nothing imports an ORM (`internal/repoguard` enforces both).

- **Migrations.** The schema lives in `internal/store/migrate/migrations/`: forward-only,
  checksummed SQL files, starting from the base the last squash wrote (`0100_settings.sql` to
  `0103_autopilot.sql`). Never edit an applied migration; change the schema with a new
  `NNNN_<name>.sql`. Nothing else creates, alters, or drops a table. Never edit, renumber, or
  delete a migration a build has shipped: every database that ran it then reads as a history
  this build disagrees with and is set aside, and only the prompt library, the launch defaults,
  the routines, and the user's own scripts come back on their own. Combine shipped migrations
  only by a squash, which carries every database over untouched: freeze each history
  (`-freeze`), write the base at the next hundred, and prove it builds the frozen schema; the
  steps are in [`internal/store`](../architecture/store.md).
- **Ownership.** Every table has one owner package (`tableOwners` in
  `internal/repoguard/datalayer_test.go`): profiles owns `agent_profiles`, keyed by `(agent,
  name)`, and worklog owns `worktree_records` and `worktree_cleanups`, for instance. The owner
  keeps its SQL in `internal/<owner>/internal/queries/*.sql`, and sqlc generates package
  `queries` beside it, so Go's `internal/` rule lets only the owner import it. Other packages call the owner's API,
  usually through a small interface the consumer declares and `internal/core` wires. SQL
  appears nowhere else but `internal/store`, and a query file never names another owner's table.
- **Adding a query.** Write it in the owner's query file under a `-- name: <Name> :one`
  (`:many`, `:exec`, `:execrows`) comment, run `magex db:generate`, and commit the generated code
  with it. A new owner also adds an entry to `sqlc.yaml`. Never edit a `queries` package by hand.
  `magex db:check` fails on stale generated code or a query that doesn't prepare against the
  schema. sqlc on SQLite has sharp edges:
  - Put scalar parameters before a `sqlc.slice(...)`: one after it is numbered into the
    expanded list. Return early on an empty slice in Go.
  - Never mix `sqlc.arg` / `sqlc.narg` with `?` in one query; use all named or all `?`.
  - Never name a parameter after a Go builtin (`max`, `min`, `len`); use `row_limit`.
  - In `sqlc.yaml`, write merge keys in the formatter's `!!merge <<:` form.
  - sqlc mistypes `COALESCE`, so a LEFT JOIN selects the raw nullable columns and the owner maps
    the defaults in Go.
- **Transactions.** `store.InTx(ctx, db, fn)` commits when `fn` returns nil and rolls back on an
  error or a panic. Every transaction begins IMMEDIATE, so one that reads and then writes waits
  for the write lock instead of failing. Inside, run the owner's queries with `q.WithTx(tx)`, and
  join another owner's store with its `WithTx(tx)` (`prefs.WithTx` most often). Never call a
  pool-backed store from inside an open transaction: it waits on the lock the transaction holds.
- **Prefs.** `internal/prefs` owns the `prefs` table. Any package reads any key, but each key has
  exactly one writer: settings writes the user's settings, including the rule keys that the trust,
  snooze, sensitive, notifyprefs, branchrules, reporules, integrationprefs, threadrules,
  statusprefs, updateprefs, autopilotprefs, securityprefs, and heldruns packages declare
  (`update.mode`, the `autopilot.*` settings, `security.enabled`, and `checks.ignoredWorkflows`
  among them); inbox writes `inbox.*`; prompts writes `prompts.*`; secalerts writes
  `security.view.*`; setup writes `setup.*`; milestones writes `milestones.*`; update writes its state,
  the other `update.*` keys (the package doc has the full list); Autopilot's engine writes its
  own state, `autopilot.engine`, never a setting. Settings and
  those leaves write a switch and a list of strings one way, through the leaf
  `internal/prefs/prefval` (`Bool` and `EncodeBool`, `List` and `EncodeList`, which stores a nil
  list as `[]`).
- **Values.** Owners stamp `created_at`, `updated_at`, and every other time from their injected
  `clock.Clock`; nothing fills them in. The one exception is a release's follow, whose times in
  its run's result come from the real clock its waits run on (see `internal/release/`). The
  driver stores every `time.Time` as UTC text (`2006-01-02 15:04:05.999999999+00:00`), so
  stamps compare and sort as text in time order.
  JSON columns are TEXT, written with `store.EncodeJSON` and read with `store.DecodeJSON[T]`.
  An owner converts its query rows with `store.ConvertRows`, whose list is never nil, and reads
  a nullable or LEFT JOIN column with `store.Deref`.
- **Self-heal.** `store.Open` backs the database up before applying pending migrations, sets a
  damaged database, a schema the migrations did not create, or a history this build disagrees
  with aside as `<path>.broken-<UTC stamp>` for a fresh one, and refuses a database from a newer
  build (`store.ErrNewerSchema`), leaving it untouched. A reset the user asked for, `store.Backup`,
  and `store.RestoreBackup` are in [`internal/store`](../architecture/store.md).
- **Prompts, launch defaults, the Autopilot routines, and the user's scripts outlive the
  database.** They keep copies beside it (`prompts.json`, `launch-defaults.json`,
  `autopilot.json`) or come back from a database set aside, and their file formats
  ([`docs/prompt-files.md`](../prompt-files.md), [`docs/backup-files.md`](../backup-files.md))
  stay in step.
- **Tests** open a fresh, migrated database with `testutil.DB(t)`, a given file with
  `testutil.DBAt(t, path)`, and a closed one with `testutil.ClosedDB(t)`. To make a write fail,
  add a trigger that calls `RAISE(ABORT, ...)`, or drop the table.

# CLAUDE.md — read this first

This is **Nilbox**, a local-first desktop app (Go + Wails v3 + React) that turns a GitHub account
spanning hundreds of repositories into one focused inbox and launches coding agents (Claude Code
and OpenAI Codex) on pull requests and issues. The shared engineering rulebook is
[`.github/AGENTS.md`](.github/AGENTS.md). Read it before changing anything. The rules in this file
are Nilbox's own, and they win wherever the two differ.

<br>

## Non-negotiable rules

1. **This is a public, open-source project under the MIT license.** Never write the names of
   employers, clients, customers, companies, private projects, or private repositories into this
   repo. Never write personal machine paths (absolute home directories) or private tracker or
   ticket IDs. That applies to code, comments, tests, fixtures, docs, commit messages, branch
   names, and pull request titles and bodies. Use neutral placeholders such as `acme-org`,
   `example-repo`, and `~/projects`. A contributor's own private names can be listed in
   `.git/info/private-terms`, and the guard tests then fail wherever one appears (README,
   "Keep private names out of the repository"). Never write that file's terms anywhere else.
2. **Never bypass git hooks.** No `--no-verify`, no `-n`, no `core.hooksPath` tricks. If a hook
   fails, fix the cause.
3. **The product name lives only in `internal/brand`.** Reference `brand.Name`, `brand.Slug`, and
   friends. Never hard-code the name elsewhere.
4. **User data stays local.** Nothing of a user's goes anywhere but GitHub's own API: not their
   data, preferences, triage state, or caches. The few other hosts and apps, and exactly what each
   one gets, are in [What leaves the Mac](docs/development/what-leaves-the-mac.md). A change that
   adds one, or gives one more, says so there.
5. **Optimize for local-first operation.** Nilbox should minimize network requests and rely on local caches and state wherever possible, ensuring responsiveness and reducing dependency on external services. Try and use the least amount of GitHub requests necessary for any operation.
6. **No shell or Python scripts.** A build, check, or release step is a `magex` target written in
   Go (`magefiles/`, see Layout), never a `.sh`, `.py`, or other script, and a workflow runs the
   target rather than a script. `TestNoScripts` in `internal/repoguard` fails on any script file
   (by extension or `#!` line) outside the synced `.github/env/` and `.github/scripts/`, which
   are fixed in go-broadcast instead.

<br>

## The gate

Every change must pass, in order:

```bash
magex format:fix
magex lint
magex test:race
go-pre-commit run --all-files
magex frontend:gate   # format, lint, typecheck, tests, compiled render check, build, first paint; CI runs it too
magex db:check        # the generated queries are current and every query prepares; CI runs it too
```

After changing a query file (`internal/<owner>/internal/queries/*.sql`) or a migration, run
`magex db:generate` and commit the regenerated code with the change. Both targets run the sqlc
version `SQLC_VERSION` pins in `.github/env/90-project.env`, through `go run`, so sqlc never
enters `go.mod`.

On macOS, a change to the desktop shell, the bound services, or the frontend must also pass
`magex app:check` (bindings drift, desktop lint and tests, and the app bundle build). No CI
check runs on macOS (only `desktop-release.yml`'s release builds do), so this check is local.

**Look before guessing.** A build from source (Nilbox Dev, `magex app:dev`) carries an
inspector: when the owner reports something wrong in the window, `magex inspect:trail` shows
what they clicked, and `inspect:shot`, `inspect:cards`, `inspect:dom`, `inspect:js`,
`inspect:console`, `inspect:logs`, and `inspect:sql` show the window, the page, the log, and the
live database now ([the inspector](docs/development/inspector.md)). The owner can also point at
an element (⌥⌘P) and leave a note: `magex inspect:notes` has the open ones (the words, the
element and where, its styles, components, source file, and a boxed picture). While working on
the window with them, keep `inspect:notes follow=true` running in the background so each new
note reaches you, and mark one fixed with `inspect:notes done=<n>`. Run them outside the
sandbox, which refuses the socket.

<br>

## Tests

Read [Testing](docs/development/testing.md) before writing a Go test. In short:

- **Parallel.** `t.Parallel()` in every test and subtest that can take it, as the linters enforce.
  A serial one names its process-wide state: `//nolint:paralleltest // <reason>`. This overrides
  the synced [`testing-standards.md`](.github/tech-conventions/testing-standards.md).
- **Nothing of the user's.** Real git runs under `testutil.GitEnv` or `testutil.Git`, an external
  tool is a `testutil.FakeTool`, and a database is `testutil.DB(t)`.
- **No sleeping.** Timers run in a `testing/synctest` bubble. Golden files are rewritten with the
  test's `-update` flag.

<br>

## Logging and errors

Log only through the `*slog.Logger` a service is given (`cmd/nilbox` builds the one logger with
`internal/logging` and passes it down; nil means discard, never `slog.Default`, and
`internal/repoguard` bans the global loggers), and turn an error into text for the window only with
`uierr.Message`, attaching a worded sentence with `uierr.New` where the error's own text would not
help the user. Bind every service with `boundOptions` (`cmd/nilbox`): bound otherwise, its errors
reach the window with neither words nor detail ([why](docs/architecture/event-and-desktop.md)). A
repoguard test fails on one.

<br>

## Synced files

Shared tooling is synced from [go-broadcast](https://github.com/mrz1836/go-broadcast), and every
sync overwrites these files. Anything Nilbox-specific written into them is lost, so keep project
rules in this file and project CI and tooling settings in `.github/env/90-project.env`. The sync
covers at least:

- `.github/AGENTS.md`, `.github/SECURITY.md`, `.goreleaser.yml`, `.mage.yaml`, and `codecov.yml`
- everything under `.github/workflows/`, `.github/actions/`, `.github/scripts/`,
  `.github/tech-conventions/`, `.github/ISSUE_TEMPLATE/`, `.github/docs/`, and `.vscode/`
- `.github/env/`, except `20-guardian.env`, `90-project.env`, and `99-local.env`

Files the shared source doesn't have, such as `.github/workflows/`'s `frontend.yml`, `sqlc.yml`,
and `desktop-release.yml`, are left alone.

A sync that changes the synced `bug_report.yml`, `config.yml`, or `10-mage-x.env` can fail the
tests that read them ([`internal/appinfo`](docs/architecture/appinfo.md) says how).

<br>

## Rules every change keeps

These hold across packages, and most have a guard test in `internal/repoguard`.

- **GitHub requests.** Every GitHub request goes through `(*github.Client).do`, apart from three
  tokenless reads that aren't the API (`FetchAvatar`/`FetchLoginAvatar`, `DownloadAsset`,
  `FetchStatus`). Never build an HTTP request anywhere else, nor run `gh api`
  (`githubrequests_test.go`). Every write goes through the `WriteGate` (`edit` for REST,
  `mutate` for a GraphQL mutation), but marking a notification thread done or read goes
  through `chore` (`githubwrites_test.go`). Every request carries its purpose
  (`github.WithPurpose`).
- **Processes.** Only `internal/execpath` starts a process (`TestOnlyExecpathStartsProcesses`,
  with named exceptions), and nothing runs `go install` or `sudo` (`TestNoGoInstall`,
  `TestNoSudo`).
- **Git.** Nothing the app runs changes a clone's own checkout (`TestNoGitCommandChangesAClone`)
  but a release's magex, on the user's click, and the one pull (`internal/scripts/pull.go`), on
  a click or, while **Pull after merging** is on, after a merge. Only
  `internal/worktrees/create.go` fetches (`internal/catchup` through it) or runs `git worktree
  add`. A branch is deleted only with the conditional `git update-ref -d <ref> <oid>`, never
  `git branch -d/-D`. Release, hooks, Repo scripts, and Deps read git only through
  `internal/gitread`'s allowlist, and the commands that change a clone run under its guarded
  setups.
- **Clone locks.** Every job that changes a clone holds that clone's lock from
  `internal/clonelock`, one `Set` that core builds and hands to each, keyed by
  `paths.Resolved`. Lock `act` before a clone's lock, never after. A run is never waited for:
  a launch or a click fails at once with a sentence naming the run (a fetch is waited for).
- **Stable UUIDs.** Prompts, the user's scripts, and routines carry a `uuid` that never changes;
  a reference resolves it first (`draft.PromptIndex`, `draft.FindScript`), its name the fallback.
- **Untrusted files.** A file a repository or an agent controls is read only through
  `paths.OpenRegular` (`ReadHead`, `ReadTail`), so a named pipe swapped in is refused, never
  waited on.
- **Agents.** `internal/agent` is the one registry of the coding agents, one spec each; an
  agent's flags and program name are spelled only there and in its parsers and observers
  (`TestOnlyTheAgentsHomesSpellTheirFlags`). Every agent start's environment comes from
  `launcher.AgentEnv`.
- **Shell quoting.** `textutil.ShellQuote` (always quotes) for every word of a script the app
  writes, and `textutil.ShellWord` for commands the window shows or copies; no other quoting.
- **Dependencies.** When a service needs another, prefer a narrow interface or value type
  declared where it is used (the launcher's `ItemStore`, `LaunchSettings`, `WorktreeMaker`, and
  per-agent `Truster` map, the worktree service's `SweepSettings` and `GitHub`) over importing
  the other service;
  `internal/core/adapters_<consumer>.go` (one file per consumer, the shared `settingsPart` in
  `adapters.go`) adapts the real services to them. The repoguard boundary test
  (`internal/repoguard/deps_test.go`) keeps the cuts it lists. Every `internal/*` package is
  plain Go, built and tested on Linux without CGO; only the desktop bootstrap imports Wails.
- **Events.** Services emit `internal/event` types into the one `event.Sink` they are given. A
  window event is registered in `main_desktop.go` with `application.RegisterEvent`, which
  generates its TypeScript type and name in `frontend/bindings`; a repository test fails on one
  that isn't.
- **The bound API's shapes.** A closed set of string values is a named Go string type with
  constants (`item.Kind`, `settings.Theme`, `sensitive.Scope`, ...), which `magex
  app:bindings` writes as a TypeScript union of its values plus a const object of the same
  name, so a plain `'pr'` still type-checks. Declare all of a type's constants in one
  file: the generator orders constants from several files differently each run, so
  `magex app:bindings` refuses them (`checkEnumFiles` in `magefiles/bindings.go`). A bound
  result never holds a nil slice or map, so the window gets `[]`, never `null`
  (`internal/core/bound_test.go` checks every bound method). Each settings setter writes and
  reads the settings back in one transaction and returns them, so a setter that fails has
  stored nothing.
- **The window.** `frontend/` reaches Go only through the generated bindings in
  `frontend/bindings/`, funneled through `frontend/src/platform/`, and its tests stand in for Go
  only with the shared fake in `frontend/src/test/platform.tsx`. The React Compiler memoizes
  the build, so components hold no hand-written `useMemo` or `useCallback`. Colors, text sizes,
  and shadows come from the theme's tokens (`--color-*`, `index.css`'s `@theme`), and text is
  sized in rem, never px, each enforced by a repoguard test; checkboxes and radio buttons take
  the `checkbox` and `radio` classes.
- **magefiles.** `magefiles/` holds the custom `magex` targets. A target checks the OS and reads
  its arguments, then hands the work to methods of a `runner`, so its tests run on Linux with fake
  tools ([how](docs/development/ci.md)). Keep new targets testable the same way.

<br>

## Layout

A package's design is its file in [`docs/architecture/`](docs/README.md#architecture), at its path
minus `internal/`: `internal/launcher` is `docs/architecture/launcher.md`, and one with a folder,
such as `inbox`, its `README.md` (`event` and `desktop` share one, as do `budget` and `github`).
**Read it before changing the package**, and put new design
detail there, never here (`TestProjectGuideStaysSmall` caps this file).
[`docs/README.md`](docs/README.md) lists every doc, and what's in it.

- **The app and its shell:** `cmd/nilbox`, `brand`, `core` (builds every service), `event`,
  `desktop`, `menubar`, `appinfo`, `devtools` (the inspector), `store`.
- **Shared building blocks**, in [one file](docs/architecture/shared-building-blocks.md): `repo`,
  `item`, `agent`, `procs`, `execpath`, `shellenv`, `clock`, `periodic`, `flight`, `paths`,
  `progress`, `textutil`, `toolsigns`, `trash`, and the test fakes (`testutil`, `*test`).
- **GitHub, the inbox, and notifications:** `budget` and `github` (the one client), `inbox`,
  `reporules`, `heldruns`, `failedruns`, `threadrules` and `ghthreads` (the user's GitHub
  notifications), `notify` and `notifyprefs` (the app's own), `statusprefs`, `svcstatus`,
  `milestones`, `secalerts` (the Security tab).
- **The sheets:** `review`, `issues`, `advisories`, `timeline`, `avatars`, `people`, `assignees`,
  `bump` (reads a bot's dependency update).
- **Agents and launches:** `launcher`, `sessions`, `endedtogether`, `fixes`, `pane`, `prompts`,
  `launchdefaults`, `profiles`, `trust`, `sensitive`.
- **Clones and worktrees:** `localrepos`, `pushwatch`, `catchup`, `forkclones`, `worktrees`,
  `gitread`, `clonelock`.
- **Integrations and runs:** `integrations`, `scriptrun`, `release`, `hooks`, `scripts`,
  `manifests` (the Deps page).
- **Updates:** `update`, `updateprefs`, `semver`.
- **Autopilot and Describe it:** `autopilot`, `autopilot/draft`, `autopilot/kit`, `agentrun`,
  `agentrun/stream`, `fence`, `describeit`, `mcpserver`.
- **Backup and setup:** `backup`, `setup`.
- **The window and the tools:** [`frontend/`](docs/architecture/frontend/README.md); `magefiles/`,
  the custom `magex` targets (above); `measure`, whose numbers are in
  [`docs/performance/`](docs/performance/).

Conventions for commits, branches, pull requests, testing, and security live in
[`.github/tech-conventions/`](.github/tech-conventions/README.md).

<br>

## Data layer

One local SQLite database, which only `internal/store` opens (pure-Go `modernc.org/sqlite`, no
ORM). Read [The data layer](docs/development/data-layer.md) before touching a table, a query, a
migration, or a preference. What must never slip:

- **Migrations.** Never edit, renumber, or delete one a build has shipped: every database that ran
  it is then set aside for a fresh one, with most of what the user had in it. Change the schema
  only with a new `NNNN_<name>.sql`.
- **Ownership.** Every table has one owner (`tableOwners`), whose SQL lives in
  `internal/<owner>/internal/queries/*.sql`; every other package calls the owner's API. Run
  `magex db:generate` after a change, and never edit a generated `queries` package.
- **Transactions.** Inside `store.InTx`, join another owner's store with its `WithTx(tx)`. A
  pool-backed store called there waits on the lock the transaction holds, for good.
- **Prefs.** Any package reads any key, and exactly one writes it.
- **Times** come from the injected `clock.Clock`, and nothing fills them in.

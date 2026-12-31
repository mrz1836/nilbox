# Testing

[Docs](../README.md) › [Development](../README.md#development) · See also: [Shared building blocks](../architecture/shared-building-blocks.md), [Build targets](build-targets.md)

How Nilbox's tests are written: what runs in parallel, and the shared fakes that keep a test off the
user's git configuration, database, and tools. Read it before writing a Go test.

Tests call `t.Parallel()` wherever it is safe, in top-level tests and subtests alike, and
`.golangci.json` enforces it with `paralleltest`, `tparallel`, and `usetesting` (`t.Context()`,
`t.TempDir()`, `t.Setenv()`, and `t.Chdir()` over their `os` and `context` counterparts). The
exception is a test that changes process-wide state: one that uses `t.Setenv` or `t.Chdir`
(Go refuses both in a parallel test), swaps `os.Stdout`, or reads what its own subtests left
behind. `paralleltest` already skips a test that calls `t.Setenv` itself; any other serial
test carries a `//nolint:paralleltest // <reason>` comment that names the process-wide state.
This overrides the synced [`testing-standards.md`](../../.github/tech-conventions/testing-standards.md),
which says to avoid `t.Parallel()` outside concurrency tests.

A test that runs real git isolates it through the runner, not the process: hand the service
under test `execpath.Exec{Env: testutil.GitEnv(home)}` (or `testutil.Git(t)` for a fresh home),
which reads none of the user's git configuration, and run fixture commands with
`testutil.RunGit`. A suite whose rigs start from the same repositories builds them once per
test binary with `testutil.GitTemplate` (or `GitTemplates`, one per key) and copies them into
each test, and `testutil.DB` likewise hands each test a copy of a database migrated once per
test binary. A test that runs an external tool runs a fake one: `testutil.FakeTool`
links the tool's name to the test binary, which replays a recorded run or a scripted behavior
when the package's `TestMain` calls `testutil.FakeToolMain` first, so no test writes a script
to run.
Tests of the real magex or go-pre-commit carry the `integration` build tag and `Integration` in
their names; the gate never runs them (`magex test:integration` does). Timer tests run in a
`testing/synctest` bubble instead of sleeping or polling, fuzz tests seed their corpus with `f.Add` (`testdata/fuzz/` is ignored), and golden
files are rewritten with the test's `-update` flag.

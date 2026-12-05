# Autopilot's engine

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [The engine and the ledger](../architecture/autopilot/engine-and-ledger.md)

How one cycle of Autopilot's engine was measured, and every recorded run. The numbers and their
targets are in [Results](README.md#results).

<br>

## The engine's cycle

**What is measured.** One cycle of Autopilot's engine (`internal/autopilot`, `cycle.go`), the
work each 1-minute tick and each wake does: the routines and what the ledger keeps of each read
from SQLite, every routine decided on every item it watches, what changed written, and the
cycle recorded. 20 routines over 500 pull requests, the shape the plan sets the target for:
the template gallery's routines, repeated to 20, in Dry run, every one watching every item, a
Dependabot update whose checks failed. The first cycle records what each would do on each
(3,500 matches) and what each first saw of each (10,000 baselines); a steady cycle, which every
tick after it runs, finds every occurrence recorded and writes nothing. The inbox's own read of
the items' facts is measured apart (`BenchmarkRefreshCycle`), so the benchmark hands them over
ready.

**How.** `go test ./internal/autopilot -run '^$' -bench BenchmarkEngine -benchtime 30x`, over a real
database (`testutil.DB`): `BenchmarkEngineCycle` times the steady cycle, `BenchmarkEngineFirstCycle`
the first. `-bench BenchmarkLedgerKeys` times building the ledger's keys in memory from the database
(`BenchmarkLedgerKeysBuild`) and the one read a steady cycle makes of them
(`BenchmarkLedgerKeysCheck`). The evaluation alone, with two routines whose regex and path patterns
run on every item beside the gallery's, is `BenchmarkEvaluateACycle` in `internal/autopilot/eval`,
which prepares each routine once and decides it on every item, as a cycle does. Measured on the M1
Max (2026-11-17) while other branches built and tested on it (a load average of about 30), the
steady cycle before and after the change run one after the other, so the numbers are high rather
than low. The routines prepared once a cycle were measured on 2026-11-21 under a heavier load still
(a load average of 30 to 160): the commits before and after built as test binaries and run in turn,
ten runs each with `-benchmem`, once on every core and once with `-cpu 1`, and compared with
`benchstat`.

**Results.** The evaluation takes 10 ms (10.2 ms, the median of ten runs, against 15.9 ms just
before each routine was prepared once a cycle, run in turn with it: 36% less; 39% less with
`-cpu 1`, 46.1 against 75.6 ms on one core of that loaded machine), and allocates half as much,
82,300 allocations and 4.5 MiB a cycle instead of 165,500 and 8.9 MiB. Before that change it took
14 ms (13.6 to 13.8 ms over three runs; 22 ms under the heavier load of the first measurement,
12 ms when the routines core landed, on a quiet machine). A steady cycle takes 18 ms (17.5 to
18.3 ms over three runs), under the 20 ms target; it took 40 ms (40.1 to 41.8 ms on the same
machine just before) while it read every match and baseline each routine had recorded, which a
profile showed spending their time in SQLite's page reads. Then a profile found the evaluation
nearly all of a steady cycle. With each routine prepared once a cycle, a steady cycle allocates
46% less, 81,100 allocations and 10.6 MiB instead of 151,300 and 14.2 MiB; how long it takes
varied too widely under that load to compare (25 against 32 ms, p = 0.06 on every core, 0.19
with `-cpu 1`), so its 18 ms stands until a quiet machine measures it again. The first cycle
takes 1.2 s (1.16 to 1.18 s, unchanged), writing its 13,500 rows one at a time; it runs once,
after the routines are switched on.

**The ledger's keys in memory.** The engine is the ledger's only writer, so it keeps what a
cycle needs of it between cycles (`internal/autopilot/ledgerindex.go`): each routine's matches
by occurrence (their state, why they closed, and whether they started a step) and what it
first saw of each item. Every write of the engine's notes what it wrote where it writes it (the
ledger's `insert`, `update`, and `saveBaseline`, a transaction's notes applied only once it
commits, and the prune's deletions), and a guard test holds those writes to those functions.
The keys are built from the database when the engine takes the lock, as another copy of the
app may have written the ledger while it held it, in 18 ms (17.7 to 18.3 ms) over the first
cycle's 13,500 rows. A steady cycle reads one count of the rows instead (0.08 ms): what deletes
them besides the engine (the inbox's prune of an old item, which takes its baselines with it
and leaves its matches without it) only deletes, so counts that differ from the keys' have them
built again before the cycle uses them. The items each routine leaves alone, which another copy
records too, and its resets of the tries, a few rows each, are still read every cycle. The
simulator compares the keys with the database after every cycle, command, tick, and worker's
result of every scenario, and fails on any difference.

**Each routine prepared once a cycle.** Every decision used to work out again what depends on
the routine alone: the cost order of each list of conditions and the keys that sort it, each
condition's path in the spec, its phrase for the trace (`spec.Phrase`, about a fifth of the
evaluation in a profile), and the trigger's catalog entry and words. `eval.Prepare` now works
them out once into a plan, which decides every item (`eval.Evaluate` prepares one for a single
decision). The engine prepares a routine's plan the first time it decides it in a cycle and
keeps it on the routine's run, which each cycle builds afresh from the stored routine, so no
plan outlives a change to it and none is shared between cycles. Phrasing a trace only when it
is kept or shown, the next step this page named before, was set aside: every trace still holds
its words, phrased once per routine now, and the decisions' golden files
(`internal/autopilot/eval/testdata`), decided through one plan per routine, are unchanged byte
for byte.

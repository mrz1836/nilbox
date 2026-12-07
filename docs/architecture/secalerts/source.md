# A source standing in

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`source.go`](../../../internal/secalerts/source.go) · Guide: [Security alerts](../../guide/security-alerts.md) · See also: [The inspector](../../development/inspector.md)

A build from source can stand another source of alerts in for the Service's own (`source.go`):
`StandIn(ctx, s, src)`, a function, not a bound method, so the window never reaches it. A
`Source` is a database of its own, migrated as the app's is, and what reads GitHub, the
repositories, the inbox's pull requests, the sessions, Autopilot, and the clones' Go
requirements, plus the fixes to record in it (`Fix`, through `AddFix`, the query a launch
records a fix of one alert with). Every call of the
Service holds its source to read for as long as it runs (`swap`, an RWMutex; a sweep holds it
from start to end), and `StandIn` holds it to write as it changes the source, so no call ever
reads one source and writes the other; it forgets what the Service held of the source it
leaves (the last sweep's time and error, what its views related, the clones' Go requirements
it read), and tells the window the tab
changed, nothing found or closed. A source standing in tells no notice, so no banner or entry
in the history names one of its alerts; `nil` puts the Config's own back, the user's tables
exactly as they were. The tab's order and the settings are the user's whichever source is in.
The inspector's sample alerts (`internal/devtools`, [`magex
inspect:security`](../../development/inspector.md)) are such a source, and a repoguard test
(`TestOnlyTheInspectorStandsSampleAlertsIn`) keeps every other caller of `StandIn` out, since
every release compiles secalerts.

While one stands in, the view says so (`View.Samples`), so the window offers nothing that acts on
its repositories, neither Clone it nor a fix, and `MayClone(s)`, a function the window never
reaches, which the launcher asks before `CloneRepo` (core's `securityClones`), refuses one anyway (`ErrSampleRepository`, in words:
"Clone it is off on sample alerts: their repositories are samples, not yours."); a fix of one is
refused as well (`OpenAlert.Sample`, [Fixes launched](rows.md#fixes-launched)), and so is a
batch (`ErrSampleRepository`, [a batch](units.md#a-batch)), whose follower reads nothing
meanwhile. The merges the
inbox reports meanwhile (`Sweeper.Merged`, through `outside`) belong to the user's own tables, so
the Service keeps them (`held`) and hands them to the Sweeper as the Config's own comes back,
while the merges the stand-in's own sweeps find are followed in it. Putting the Config's own back
while the switch is on asks for the sweep the switch asks for as it turns on (`pending`, waking
the timed sweep through `onStandIn`), so the user's own alerts are read again at once and
Settings → Security says what that sweep learned. With its context done, as the app quits, `StandIn`
only swaps the source back, telling nothing and asking for no sweep: the inspector puts the
user's own back that way before it closes the samples' database, so nothing still under way
meets it closed.

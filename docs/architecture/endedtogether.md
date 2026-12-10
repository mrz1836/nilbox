# internal/endedtogether

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/endedtogether`](../../internal/endedtogether) · Guide: [Following a session](../guide/following-a-session.md#sessions-that-ended-together)

`internal/endedtogether/` is the window's bound service for the agent sessions that ended together,
as a terminal quitting, a pane Pane pauses, or a closed window ends every session in it: which they
are (`EndedTogether`), setting them aside (`Dismiss`), and resuming the ones the user ticks in one
click (`ResumeMany`). It holds no logic of its own, only two interfaces declared where they are used,
which core wires: `Sessions`, the sessions' `Together`
([internal/sessions](sessions.md#sessions-that-ended-together)), and `Resumer`, core's
`resumeMany` over the launcher's package-level `ResumeMany`
([internal/launcher](launcher.md)). It is a service of its own, never methods of the sessions' or
the launcher's bound services, so its generated bindings are imported only by the window's lazy
`platform/endedTogether.ts` and load with the code that calls them, never with the first paint
([frontend](frontend/README.md)). Both lists come back `[]`, never null (`boundCalls`), and it is
bound with `boundOptions` like every service.

The menu bar reads the same `Together` through core's `ShellSessions`, so a burst dismissed in the
window leaves the menu too ([internal/menubar](menubar.md#the-sessions-that-ended-together-togethergo)).

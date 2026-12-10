// The calls of the sessions that ended together, a platform module of their own: the line a
// sessions panel shows of them and the dialog that resumes them (components/EndedTogether),
// which load on their own, as Settings → Pane's calls do (platform/pane.ts). The platform's
// index is in the script the window runs before its first paint, so these stay out of it.
// The test fake for it is installed once for every test file (src/test/setup.ts), as
// test/platform.tsx's endedTogetherPlatform.

import * as launcher from '../../bindings/github.com/mrz1836/nilbox/internal/launcher'
import * as sessions from '../../bindings/github.com/mrz1836/nilbox/internal/sessions'
import type { AgentSession, CancellablePromise, ResumeOutcome } from './index'

export type { AgentSession, ResumeOutcome, ResumeState } from './index'

// endedTogether reads the sessions that ended together, the last to end first: two or more
// the user can resume from their items, or none. Go sends [] for none, never null.
export const endedTogether = sessions.Service.EndedTogether as () => CancellablePromise<AgentSession[]>

// dismissEndedTogether sets them aside, by the newest end the window showed, until a newer
// burst; the app tells the window and the menu bar once it has.
export const dismissEndedTogether: (endedAt: string) => CancellablePromise<void> = sessions.Service.DismissEndedTogether

// resumeMany resumes the sessions ids, one at a time, in order, each as its own Resume would,
// and answers how each came out, one outcome per session; a session that needs a confirmation
// is left for the user, never confirmed. Cancelling it stops it before the next session.
export const resumeMany = launcher.Service.ResumeMany as (ids: string[]) => CancellablePromise<ResumeOutcome[]>

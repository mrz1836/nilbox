import { useEffect, useRef, useState, type ReactNode } from 'react'

import { attempt } from '../lib/call'
import { agentName as agentLabel } from '../lib/launch'
import { noChoices, type Choices } from '../lib/launchChoices'
import { useQuery } from '../lib/useQuery'
import {
  cloneRepository,
  focusSession,
  launchRepo,
  previewRepoLaunch,
  resolveRepoLaunch,
  type AgentInfo,
  type LaunchHold,
  type LaunchResult,
  type RepoLaunchPreview,
  type RepoLaunchRequest,
  type RepoResolution,
} from '../platform'
import { LaunchHoldDialog } from './LaunchHoldDialog'
import type { LaunchSubject } from './LaunchPreviewSection'

// StartState is where a repository's launch stands. One the app held back for a session
// running where it would start ends in held, which keeps the request to send again; one
// that started ends in started only when its launch worked something around, which the
// dialog stays open to say.
type StartState =
  | { kind: 'idle' }
  | { kind: 'cloning' }
  | { kind: 'starting' }
  | { kind: 'held'; hold: LaunchHold; request: RepoLaunchRequest }
  | { kind: 'started'; result: LaunchResult }
  | { kind: 'failed'; message: string }

export interface RepoLaunchOptions {
  // repo is the repository, "owner/name", and dir its clone, with ~, or '' while it has
  // none, which start then makes first.
  repo: string
  dir: string
  agents: readonly AgentInfo[]
  // defaultPrompt is the prompt launched while none is chosen, 0 while there is none yet.
  defaultPrompt: number
  // request is the launch's request in the clone dir with the prompt and the choices.
  request: (dir: string, promptId: number, choices: Choices) => RepoLaunchRequest
  // enabled holds the launch until what it needs is known; true by default.
  enabled?: boolean
  // onClose closes the dialog, as a launch that started with nothing to say does.
  onClose: () => void
}

// RepoLaunch is one repository's launch as its dialog shows it.
export interface RepoLaunch {
  // choices are the choices made, and choose takes new ones; promptId is the prompt they
  // launch.
  choices: Choices
  choose: (next: Choices) => void
  promptId: number
  // resolution is what the launch resolves to, undefined until it has, with pending while it
  // is worked out; and plan the launch planned, for the worktree it makes.
  resolution: RepoResolution | undefined
  pending: boolean
  plan: RepoLaunchPreview | undefined
  // subject is the repository as the launch options see it.
  subject: LaunchSubject
  // canStart is whether start may run, starting that it does, cloning that it clones first,
  // started what a launch that worked something around said, and error why the last start,
  // or the launch as chosen, can't go ahead, or ''.
  canStart: boolean
  starting: boolean
  cloning: boolean
  started: LaunchResult | null
  error: string
  start: () => void
  // hold asks before a start held back for a running session goes ahead; the dialog renders
  // it last.
  hold: ReactNode
}

// useRepoLaunch runs one repository's launch for its dialog: the Deps page's upgrade, and a
// failed workflow run's fix. It resolves the launch with the prompt, agent, and profile chosen
// and plans it, again as they change, as the launch options do an item's: the resolution shows
// each setting's default, and the plan names the worktree it makes and finds anything that
// would refuse it there, such as every name for today's being taken, so a refusal shows before
// the start rather than after it. A repository with no clone resolves and plans nothing until
// start clones it.
//
// A refusal shows as error, and start waits until the choices resolve and plan again. A start
// held back for a session running where it would start asks first (LaunchHoldDialog), and its
// Start another starts beside it. A start says nothing once it starts, as a launch from a card
// says nothing: the dialog closes. Only what the launch worked around keeps it open, to say it.
export function useRepoLaunch({
  repo,
  dir,
  agents,
  defaultPrompt,
  request,
  enabled = true,
  onClose,
}: RepoLaunchOptions): RepoLaunch {
  const [choices, setChoices] = useState<Choices>(noChoices)
  const [state, setState] = useState<StartState>({ kind: 'idle' })
  // showing says the dialog is still open, so a start that ends after it closed closes
  // nothing: by then its host may show another.
  const showing = useRef(true)

  useEffect(() => {
    showing.current = true

    return () => {
      showing.current = false
    }
  }, [])

  const promptId = choices.promptId !== 0 ? choices.promptId : defaultPrompt
  const ready = enabled && promptId !== 0
  const cloned = dir !== ''
  // asked is what the dialog resolves and plans as its choices change: the prompt, agent,
  // and profile chosen, under which each other setting's default is worked out, as the
  // launch options re-resolve an item's. Each answer is the latest request's alone.
  const asked = request(dir, promptId, { ...noChoices, agent: choices.agent, profile: choices.profile })
  const askedKey = JSON.stringify(asked)
  const resolved = useQuery(() => resolveRepoLaunch(asked), [askedKey], { enabled: ready && cloned })
  const planned = useQuery(() => previewRepoLaunch(asked), [askedKey], { enabled: ready && cloned })
  const refused = [resolved, planned].find((q) => !q.pending && q.error !== '')?.error ?? ''
  const settled = resolved.data !== undefined && !resolved.pending && !planned.pending && refused === ''
  const starting = state.kind === 'starting' || state.kind === 'cloning'

  // choose takes the choices made, and drops why the last start failed, which was for
  // others.
  const choose = (next: Choices) => {
    setChoices(next)

    if (state.kind === 'failed') {
      setState({ kind: 'idle' })
    }
  }

  // run starts the launch asked for. One held back asks the user first; one that starts
  // closes the dialog, unless it worked something around.
  const run = async (asking: RepoLaunchRequest) => {
    setState({ kind: 'starting' })

    const launched = await attempt(launchRepo(asking))

    if (!launched.ok) {
      setState({ kind: 'failed', message: launched.error })

      return
    }

    const result = launched.data

    if (result.hold !== null) {
      setState({ kind: 'held', hold: result.hold, request: asking })
    } else if (result.notice !== '') {
      setState({ kind: 'started', result })
    } else if (showing.current) {
      onClose()
    }
  }

  // cloneThenRun clones a repository that has no clone, then starts the launch in it, unless
  // the dialog closed meanwhile.
  const cloneThenRun = async () => {
    setState({ kind: 'cloning' })

    const made = await attempt(cloneRepository(repo))

    if (!made.ok) {
      setState({ kind: 'failed', message: made.error })
    } else if (showing.current) {
      await run(request(made.data.dir, promptId, choices))
    }
  }

  // show brings a running session's terminal tab forward instead of starting another,
  // saying why when it can't.
  const show = async (sessionId: string) => {
    const shown = await attempt(focusSession(sessionId))

    setState(shown.ok ? { kind: 'idle' } : { kind: 'failed', message: shown.error })
  }

  return {
    choices,
    choose,
    promptId,
    resolution: resolved.data,
    pending: resolved.pending,
    plan: planned.data,
    subject: {
      kind: '',
      trusted: true,
      key: JSON.stringify([repo, dir]),
      preview: (c) => previewRepoLaunch(request(dir, c.promptId, c)),
    },
    canStart: ready && (settled || !cloned) && !starting,
    starting,
    cloning: state.kind === 'cloning',
    started: state.kind === 'started' ? state.result : null,
    error: state.kind === 'failed' ? state.message : refused,
    start: () => {
      void (cloned ? run(request(dir, promptId, choices)) : cloneThenRun())
    },
    hold: state.kind === 'held' && (
      <LaunchHoldDialog
        hold={state.hold}
        // The agent named is the one chosen, else the one resolved.
        agentName={choices.agent !== '' ? agentLabel(agents, choices.agent) : (resolved.data?.agent.name ?? '')}
        agents={agents}
        item={{ repo, number: 0 }}
        onCancel={() => {
          setState({ kind: 'idle' })
        }}
        onConfirm={() => {
          void run({ ...state.request, alongside: state.hold.key })
        }}
        onShow={(sessionId) => {
          void show(sessionId)
        }}
      />
    ),
  }
}

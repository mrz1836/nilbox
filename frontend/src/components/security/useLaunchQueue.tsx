import { useEffect, useRef, useState, type ReactNode } from 'react'

import { attempt } from '../../lib/call'
import { stoppedReport, type BatchOutcome } from '../../lib/securityFix'
import {
  cloneRepository,
  focusSession,
  launchRepo,
  type AgentInfo,
  type LaunchHold,
  type LaunchResult,
  type RepoLaunchRequest,
  type RepoTarget,
} from '../../platform'
import { LaunchHoldDialog } from '../LaunchHoldDialog'
import type { ToastMessage } from '../Toast'
import { useTicks, type Ticks } from '../worktrees/BranchChoices'

// The launch queue the Security tab's Fix dialogs share (useLaunchQueue): the Fix dialog by
// fix, which launches one session for each repository ticked, and a repository's own, which
// launches one session for the fixes ticked there. Each launch it runs is one repository's:
// cloned first when it has no clone, then started, one after another, each once the one
// before it ended, its outcome said on its row, a hold confirmed with the launch menu's
// LaunchHoldDialog and sent again beside the session it waits on.

// RowLaunch is where one launch of the queue stands: waiting its turn, cloning, starting,
// started, held back for a session running where it would start (with the request to send
// again once the user confirms), or refused, in words.
export type RowLaunch =
  | { kind: 'waiting' }
  | { kind: 'cloning' }
  | { kind: 'starting' }
  | { kind: 'started'; result: LaunchResult }
  | { kind: 'held'; hold: LaunchHold; request: RepoLaunchRequest }
  | { kind: 'failed'; message: string }

// retryable reports a launch the user may tick and open again: one never launched,
// refused, held and not confirmed, or started with something to say, as a fix the Security
// tab couldn't record. One started with nothing to say, or still on its way, is done with.
export function retryable(launch: RowLaunch | undefined): boolean {
  return (
    launch === undefined ||
    launch.kind === 'failed' ||
    launch.kind === 'held' ||
    (launch.kind === 'started' && launch.result.notice !== '')
  )
}

// launchWords say where the launch on repo stands, in its tone.
export function launchWords(launch: RowLaunch, repo: string): { text: string; tone: string } {
  switch (launch.kind) {
    case 'waiting':
      return { text: 'Waiting its turn…', tone: 'text-muted' }
    case 'cloning':
      return { text: `Cloning ${repo}…`, tone: 'text-muted' }
    case 'starting':
      return { text: 'Starting…', tone: 'text-muted' }
    case 'started':
      return {
        text: `Started in ${launch.result.worktree}${launch.result.notice === '' ? '' : `. ${launch.result.notice}`}`,
        tone: launch.result.notice === '' ? 'text-success' : 'text-warning',
      }
    case 'held':
      return { text: 'Held: a session is already running where it would start.', tone: 'text-warning' }
    case 'failed':
      return { text: launch.message, tone: 'text-danger' }
  }
}

// targetProblem is why a repository's launch can't go ahead, as its target says, '' for
// none: its launch can't resolve, or its clone can't be made where Clone it would make it.
export function targetProblem(target: RepoTarget | undefined): string {
  if (target === undefined) {
    return ''
  }

  if (target.problem !== '') {
    return target.problem
  }

  return !target.clone.cloned && target.clone.taken
    ? `Not cloned, and ${target.clone.dir} is taken, so it can’t be cloned there.`
    : ''
}

// outcomeOf is a settled launch of repo as the queue's report sums it up.
function outcomeOf(repo: string, launch: RowLaunch): BatchOutcome {
  switch (launch.kind) {
    case 'started':
      return { repo, kind: 'started', message: launch.result.notice }
    case 'held':
      return { repo, kind: 'held', message: 'a session is already running where it would start' }
    case 'failed':
      return { repo, kind: 'failed', message: launch.message }
    default:
      return { repo, kind: 'failed', message: '' }
  }
}

// QueuedLaunch is one launch the queue runs: the key its row and its box go by, its
// repository (owner/name), where its clone is or would go and whether it is there, and the
// request it sends once a clone is there, by the clone's folder. boxes are the boxes its
// start unticks whatever it said, as the units a repository's one session took, so the same
// ticks never launch twice; without them, its own box is unticked when the start had
// something to say, for the user to tick again if they choose.
export interface QueuedLaunch {
  key: string
  repo: string
  cloned: boolean
  dir: string
  request: (dir: string) => RepoLaunchRequest
  boxes?: readonly string[]
}

export interface LaunchQueueOptions {
  // agents are the coding agents, which a hold's dialog names a running session's by.
  agents: readonly AgentInfo[]
  // onClose closes the dialog: once every launch started with nothing to say, and on close.
  onClose: () => void
  // onReport says, in the tab's toast, what started and what didn't once the dialog closed
  // while its launches ran.
  onReport: (message: Omit<ToastMessage, 'id'>) => void
  // onStarted hears of each launch that started, by its key, a held one's too once started
  // beside its session, as a dialog that reads again what its launch took on, or select mode
  // unticking what it launched.
  onStarted?: ((key: string) => void) | undefined
}

// LaunchQueue is a dialog's launches as useLaunchQueue runs them.
export interface LaunchQueue {
  // ticks are the dialog's boxes, by key, each showing its default until the user changes it.
  ticks: Ticks
  // launches are where each launch run stands, by its key.
  launches: ReadonlyMap<string, RowLaunch>
  // running says launches are under way; launched, that some ran and none runs now.
  running: boolean
  launched: boolean
  // error is why the last thing the dialog asked failed, '' for nothing.
  error: string
  setError: (error: string) => void
  // close closes the dialog, stopping the launches under way after the one in flight.
  close: () => void
  // openAll runs queue, one launch after another, and resolves to how each went while the
  // dialog stays open, null once it closed (each started with nothing to say, or the user
  // closed it).
  openAll: (queue: readonly QueuedLaunch[]) => Promise<readonly BatchOutcome[] | null>
  // confirmHold asks the user to start the held launch keyed key beside its session.
  confirmHold: (key: string) => void
  // hold is the hold's dialog while the user is asked, naming the session's agent as
  // agentName, else null.
  hold: (agentName: string) => ReactNode
}

// useLaunchQueue runs a Fix dialog's launches, one after another, each once the one before
// it ended: a repository with no clone is cloned first (CloneRepo), then its request starts
// (LaunchRepo), and its row says how it went. A refusal or a hold shows on its row, and the
// others start all the same; a hold's Start beside it asks first, as the launch menu does,
// and sends its request again with alongside. A launch that started with something to say,
// as a fix the Security tab couldn't record, is unticked, for the user to open again if
// they choose. When every one started with nothing to say, the dialog closes; otherwise it
// stays, its refused and held ones ready to open again. Closing it while they run (close,
// or the dialog unmounting as its page hides) stops them after the one in flight, the rest
// left to do, and the tab's toast says what started and what didn't (onReport).
export function useLaunchQueue({ agents, onClose, onReport, onStarted }: LaunchQueueOptions): LaunchQueue {
  const ticks = useTicks()
  const [launches, setLaunches] = useState<ReadonlyMap<string, RowLaunch>>(() => new Map())
  const [running, setRunning] = useState(false)
  const [confirming, setConfirming] = useState<string | null>(null)
  const [error, setError] = useState('')
  // stopped says the dialog closed, by Cancel, Escape, or its page hiding: the launches
  // under way stop after the one in flight, and say what they did in the tab's toast.
  const stopped = useRef(false)
  // took are the boxes each launch takes, by its key, which its start unticks, a held one's
  // once the user starts it beside the session it waits on.
  const took = useRef(new Map<string, readonly string[]>())

  useEffect(() => {
    stopped.current = false

    return () => {
      stopped.current = true
    }
  }, [])

  const close = () => {
    stopped.current = true
    onClose()
  }

  const set = (key: string, launch: RowLaunch) => {
    setLaunches((was) => new Map(was).set(key, launch))
  }

  // start sends one launch's request, and its row says how it went, which it returns. Once
  // it started, the boxes its launch took are unticked (QueuedLaunch.boxes), or, without
  // them, its own box when it had something to say.
  const start = async (key: string, request: RepoLaunchRequest): Promise<RowLaunch> => {
    set(key, { kind: 'starting' })

    const result = await attempt(launchRepo(request))
    const outcome: RowLaunch = !result.ok
      ? { kind: 'failed', message: result.error }
      : result.data.hold === null
        ? { kind: 'started', result: result.data }
        : { kind: 'held', hold: result.data.hold, request }

    if (outcome.kind === 'started') {
      const boxes = took.current.get(key)

      if (boxes !== undefined) {
        ticks.set(boxes, false)
      } else if (outcome.result.notice !== '') {
        ticks.set([key], false)
      }

      onStarted?.(key)
    }

    set(key, outcome)

    return outcome
  }

  // launchOne runs one launch: clones its repository first when it has no clone, then
  // starts it there. Its row says how it went, which it returns; nothing stops the others.
  const launchOne = async (entry: QueuedLaunch): Promise<RowLaunch> => {
    let dir = entry.dir

    if (!entry.cloned) {
      set(entry.key, { kind: 'cloning' })

      const made = await attempt(cloneRepository(entry.repo))

      if (!made.ok) {
        const failed: RowLaunch = { kind: 'failed', message: made.error }

        set(entry.key, failed)

        return failed
      }

      dir = made.data.dir
    }

    return start(entry.key, entry.request(dir))
  }

  const openAll = async (queue: readonly QueuedLaunch[]): Promise<readonly BatchOutcome[] | null> => {
    setRunning(true)
    setError('')
    setLaunches((was) => {
      const next = new Map(was)

      for (const entry of queue) {
        next.set(entry.key, { kind: 'waiting' })
      }

      return next
    })

    for (const entry of queue) {
      if (entry.boxes === undefined) {
        took.current.delete(entry.key)
      } else {
        took.current.set(entry.key, entry.boxes)
      }
    }

    const outcomes: BatchOutcome[] = []

    for (const entry of queue) {
      if (stopped.current) {
        break
      }

      outcomes.push(outcomeOf(entry.repo, await launchOne(entry)))
    }

    if (stopped.current) {
      onReport(
        stoppedReport(
          outcomes,
          queue.slice(outcomes.length).map((entry) => entry.repo),
        ),
      )

      return null
    }

    setRunning(false)

    if (outcomes.every((o) => o.kind === 'started' && o.message === '')) {
      onClose()

      return null
    }

    return outcomes
  }

  // confirm sends a held launch's request again, beside the session the user confirmed, as
  // the launch menu confirms a hold.
  const confirm = async (key: string) => {
    const launch = launches.get(key)

    setConfirming(null)

    if (launch?.kind !== 'held') {
      return
    }

    setRunning(true)
    await start(key, { ...launch.request, alongside: launch.hold.key })
    setRunning(false)
  }

  // show brings a running session's terminal tab forward instead of starting another.
  const show = async (sessionId: string) => {
    setConfirming(null)

    const shown = await attempt(focusSession(sessionId))

    if (!shown.ok) {
      setError(shown.error)
    }
  }

  const confirmingLaunch = confirming === null ? undefined : launches.get(confirming)

  return {
    ticks,
    launches,
    running,
    launched: launches.size > 0 && !running,
    error,
    setError,
    close,
    openAll,
    confirmHold: setConfirming,
    hold: (agentName) =>
      confirming !== null && confirmingLaunch?.kind === 'held' ? (
        <LaunchHoldDialog
          hold={confirmingLaunch.hold}
          agentName={agentName}
          agents={agents}
          item={{ repo: confirmingLaunch.request.repo, number: 0 }}
          onCancel={() => {
            setConfirming(null)
          }}
          onConfirm={() => {
            void confirm(confirming)
          }}
          onShow={(sessionId) => {
            void show(sessionId)
          }}
        />
      ) : null,
  }
}

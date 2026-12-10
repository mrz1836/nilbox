import { useEffect, useEffectEvent, useId, useRef, useState } from 'react'

import { attempt, cancel } from '../lib/call'
import { agentName } from '../lib/launch'
import { terminalName } from '../lib/sessions'
import { formatAgo } from '../lib/time'
import { useModalDialog } from '../lib/useModalDialog'
import { useMutation } from '../lib/useMutation'
import { useOn } from '../lib/useOn'
import { useQuery } from '../lib/useQuery'
import { listAgents, listSessions, type AgentInfo, type CancellablePromise } from '../platform'
import {
  dismissEndedTogether,
  endedTogether,
  resumeMany,
  type AgentSession,
  type ResumeOutcome,
} from '../platform/endedTogether'
import { buttonClass, ErrorText, linkClass, modalClass, primaryButtonClass, smallIconButtonClass } from './controls'
import { XIcon } from './icons'
import { RelativeTime } from './RelativeTime'
import { Spinner } from './Spinner'

// The sessions that ended together, as a terminal quitting ends every session in it: the
// line a sessions panel shows of them (EndedTogetherLine), and the dialog that resumes those
// the user ticks in one click (EndedTogetherDialog), which the window's one host
// (EndedTogetherHost) opens, for a panel's line and for the menu bar's. The module loads on
// its own, after the first paint, with its calls (platform/endedTogether).

// asks carries a line's Resume… to the host, which opens the dialog.
const asks = new EventTarget()

// askToResume asks the host to open the dialog.
function askToResume() {
  asks.dispatchEvent(new Event('open'))
}

// EndedTogetherLine says, above a sessions panel's list, that sessions ended together and
// when, with Resume…, which opens the dialog, and ×, which sets them aside until more end
// together. It reads them again whenever the sessions change, and shows nothing while none
// did.
export function EndedTogetherLine() {
  const ended = useQuery(() => endedTogether(), [], { log: 'Could not read the sessions that ended together' })
  const dismiss = useMutation((endedAt: string) => dismissEndedTogether(endedAt))

  useOn('sessions:updated', () => {
    void ended.refetch()
  })

  const sessions = ended.data ?? []
  const newest = sessions[0]

  if (newest === undefined) {
    return null
  }

  return (
    <div className="flex flex-col gap-1">
      <p className="flex items-center gap-1.5 rounded-md wash-accent py-1 pr-1 pl-2 text-xs text-text">
        <span className="min-w-0 flex-1">
          {sessions.length} sessions ended together <RelativeTime iso={newest.endedAt} show={formatAgo} /> ·{' '}
          <button type="button" onClick={askToResume} className={linkClass}>
            Resume…
          </button>
        </span>
        <button
          type="button"
          disabled={dismiss.pending}
          onClick={() => {
            void dismiss.run(newest.endedAt)
          }}
          aria-label="Dismiss"
          title="Hide this until more sessions end together"
          className={`${smallIconButtonClass} disabled:opacity-disabled`}
        >
          <XIcon className="size-3.5" />
        </button>
      </p>
      <ErrorText error={dismiss.error} />
    </div>
  )
}

// whatOf names a session as the dialog lists it: the agent, the prompt it started with (or
// that it resumed an earlier one), and the terminal it ran in.
function whatOf(s: AgentSession, agents: readonly AgentInfo[]): string {
  const terminal = terminalName(s)

  return [agentName(agents, s.agent), s.prompt === '' ? 'resumed' : s.prompt, terminal === '' ? '' : `in ${terminal}`]
    .filter((part) => part !== '')
    .join(' · ')
}

// nameOf names a session's item as "example-repo #12".
function nameOf(s: AgentSession): string {
  return `${s.repo.split('/').at(-1) ?? s.repo} #${String(s.number)}`
}

// outcomeWords is how a resume came out, in a word, and the tone it shows in.
const outcomeWords: Readonly<Record<ResumeOutcome['state'], { text: string; tone: string }>> = {
  resumed: { text: 'Resumed', tone: 'text-success' },
  needsYou: { text: 'Needs you', tone: 'text-warning' },
  failed: { text: 'Not resumed', tone: 'text-danger' },
}

// Phase is where the dialog is: choosing what to resume, resuming them, or showing how
// each came out.
type Phase = 'choosing' | 'resuming' | 'done'

export interface EndedTogetherDialogProps {
  // onReveal shows an item's card, or its page when the inbox no longer holds it.
  onReveal: (itemId: number, url: string) => void
  onClose: () => void
}

// EndedTogetherDialog lists the sessions that ended together as it opened, each ticked, and
// resumes the ones still ticked in one click, through the app, which resumes them one at a
// time, each as its own Resume would, and leaves one that would need a confirmation to the
// user. In a terminal that has to open each, Pane above all, that can take a while: the
// dialog says so and marks each one resumed as the app records it, and Stop (or Escape)
// stops before the next and closes, the one opening left to its terminal. Once done it shows
// how each came out, with a link to the card of one that needs the user.
export function EndedTogetherDialog({ onReveal, onClose }: EndedTogetherDialogProps) {
  const id = useId()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const cancelRef = useRef<HTMLButtonElement>(null)
  // listed is what ended together as the dialog opened, read once: resuming them takes them
  // out of what ended together, and the dialog keeps showing them.
  const listed = useQuery(() => endedTogether(), [])
  const sessions = listed.data ?? []
  // agents name the sessions' agents, by their IDs until they are read.
  const agents = useQuery(() => listAgents(), [], { log: 'Could not read the agents' }).data ?? []
  const [unticked, setUnticked] = useState<ReadonlySet<string>>(new Set())
  const [phase, setPhase] = useState<Phase>('choosing')
  const [outcomes, setOutcomes] = useState<readonly ResumeOutcome[]>([])
  const [error, setError] = useState('')
  // running is the call resuming them, which Stop cancels.
  const running = useRef<CancellablePromise<ResumeOutcome[]> | null>(null)
  const resuming = phase === 'resuming'
  // now is the sessions as they are while they resume, read again as they change: one whose
  // conversation a session carries on again was resumed.
  const now = useQuery(() => listSessions(), [], { enabled: resuming, log: 'Could not follow the sessions resuming' })

  useOn(
    'sessions:updated',
    () => {
      void now.refetch()
    },
    resuming,
  )

  const stop = () => {
    if (running.current !== null) {
      cancel(running.current)
    }

    onClose()
  }

  const onCancel = useModalDialog(dialogRef, stop, () => cancelRef.current)
  const ticked = sessions.filter((s) => !unticked.has(s.id))

  const resume = async () => {
    setPhase('resuming')
    setError('')

    const call = resumeMany(ticked.map((s) => s.id))

    running.current = call

    const result = await attempt(call)

    running.current = null

    if (result.ok) {
      setOutcomes(result.data)
      setPhase('done')
    } else {
      setError(result.error)
      setPhase('choosing')
    }
  }

  const tick = (sessionId: string, on: boolean) => {
    const next = new Set(unticked)

    if (on) {
      next.delete(sessionId)
    } else {
      next.add(sessionId)
    }

    setUnticked(next)
  }

  const resumed = (s: AgentSession) => now.data?.sessions.some((n) => n.id === s.id && n.carriedBy !== '') === true
  const newest = sessions[0]

  return (
    <dialog
      ref={dialogRef}
      aria-modal="true"
      aria-labelledby={`${id}-title`}
      onCancel={onCancel}
      className={`${modalClass} max-w-lg`}
    >
      <h2 id={`${id}-title`} className="text-base font-semibold">
        Resume sessions that ended together
      </h2>
      <div className="mt-2 flex flex-col gap-3 text-sm text-muted">
        {listed.pending && listed.data === undefined && <p>Reading the sessions…</p>}
        <ErrorText error={listed.error} />
        {newest === undefined && listed.data !== undefined && <p>No sessions ended together now.</p>}
        {newest !== undefined && (
          <p>
            {sessions.length} sessions ended together <RelativeTime iso={newest.endedAt} show={formatAgo} />. Each opens
            again in its own folder, one at a time, in the terminal chosen in Settings → Launching. One that would ask
            you first, as when a session runs in its folder, is left for you to resume from its card.
          </p>
        )}
        {sessions.length > 0 && (
          <ul aria-label="Sessions that ended together" className="flex flex-col gap-2">
            {sessions.map((s) => {
              const outcome = outcomes.find((o) => o.sessionId === s.id)
              const words = outcome === undefined ? undefined : outcomeWords[outcome.state]

              return (
                <li key={s.id} className="flex flex-col gap-0.5">
                  <label className="flex items-start gap-2 text-text">
                    <input
                      type="checkbox"
                      checked={!unticked.has(s.id)}
                      disabled={phase !== 'choosing'}
                      onChange={(e) => {
                        tick(s.id, e.target.checked)
                      }}
                      className="checkbox mt-0.5"
                    />
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="font-medium">{nameOf(s)}</span>
                      <span className="text-xs text-muted">{whatOf(s, agents)}</span>
                    </span>
                    {resuming && resumed(s) && <span className="text-xs font-medium text-success">Resumed</span>}
                    {words !== undefined && <span className={`text-xs font-medium ${words.tone}`}>{words.text}</span>}
                  </label>
                  {outcome !== undefined && outcome.message !== '' && <p className="pl-6 text-xs">{outcome.message}</p>}
                  {outcome?.state === 'needsYou' && (
                    <button
                      type="button"
                      onClick={() => {
                        onClose()
                        onReveal(s.itemId, s.url)
                      }}
                      className={`${linkClass} self-start pl-6 text-xs`}
                    >
                      Open its card
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {resuming && (
          <p role="status">
            Resuming {ticked.length === 1 ? 'it' : 'them'} one at a time. A terminal that has to open each, as Pane
            does, can take a while; Stop leaves the rest as they are.
          </p>
        )}
        <ErrorText error={error} />
      </div>
      <div className="mt-4 flex justify-end gap-2">
        {phase === 'done' ? (
          <button ref={cancelRef} type="button" onClick={onClose} className={primaryButtonClass}>
            Done
          </button>
        ) : (
          <>
            <button ref={cancelRef} type="button" onClick={stop} className={buttonClass}>
              {resuming ? 'Stop' : 'Cancel'}
            </button>
            <button
              type="button"
              disabled={resuming || ticked.length === 0}
              aria-busy={resuming || undefined}
              onClick={() => {
                void resume()
              }}
              className={primaryButtonClass}
            >
              {resuming && <Spinner className="size-3.5" />}
              {resuming ? 'Resuming…' : `Resume ${String(ticked.length)}`}
            </button>
          </>
        )}
      </div>
    </dialog>
  )
}

export interface EndedTogetherHostProps {
  // held lets every ask go while the first-run setup holds the window.
  held: boolean
  // onReveal shows an item's card, or its page when the inbox no longer holds it.
  onReveal: (itemId: number, url: string) => void
}

// EndedTogetherHost is the window's one home of the dialog: it opens it when the menu bar's
// line asks (the sessions:endedTogether event) and when a sessions panel's line does, and
// never resumes anything itself.
export function EndedTogetherHost({ held, onReveal }: EndedTogetherHostProps) {
  const [open, setOpen] = useState(false)

  const show = () => {
    if (!held) {
      setOpen(true)
    }
  }

  useOn('sessions:endedTogether', show)

  const asked = useEffectEvent(show)

  useEffect(() => {
    const heard = () => {
      asked()
    }

    asks.addEventListener('open', heard)

    return () => {
      asks.removeEventListener('open', heard)
    }
  }, [])

  if (!open) {
    return null
  }

  return (
    <EndedTogetherDialog
      onReveal={onReveal}
      onClose={() => {
        setOpen(false)
      }}
    />
  )
}

// EndedTogetherProps asks for a sessions panel's line, or else for the window's home of the
// dialog.
export type EndedTogetherProps = { line: true } | EndedTogetherHostProps

// EndedTogether is what this module loads as: a sessions panel's line, given line, or else
// the window's home of the dialog, which App keeps mounted. One default export serves both,
// so each lazy load of the module costs the first paint as little as it can.
export default function EndedTogether(props: EndedTogetherProps) {
  return 'line' in props ? <EndedTogetherLine /> : <EndedTogetherHost {...props} />
}

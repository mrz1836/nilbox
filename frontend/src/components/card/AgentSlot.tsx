import type { MouseEvent, ReactNode } from 'react'

import { agentName as agentLabel } from '../../lib/launch'
import { showable, sinceWhen, stateLabel, stateText } from '../../lib/sessions'
import { formatAge } from '../../lib/time'
import type { AgentInfo, AgentSession } from '../../platform'
import { useWatch } from '../autopilot/AutopilotChip'
import { AutopilotIcon, LockIcon, SparkIcon, TerminalIcon } from '../icons'
import { FixWords } from './FixChip'
import { RelativeTime } from '../RelativeTime'
import { SessionDot } from '../SessionDot'
import { SessionsButton } from '../SessionTag'

// The agent's slot of a card's action column (CardActions): one split control closed by its
// ▾, the agent's launch while no session shows, else the card's session as a pill. The
// inbox's card draws it through LaunchControls' card variant, and the Security tab's card
// draws the same, its launch a Fix… of its own.

// partRing draws a focus ring inside a part of the slot's split control, so it follows that
// part's own shape within the control rather than crossing its neighbors.
export const partRing = 'focus-visible:-outline-offset-2'

// joinedPart is a part of the slot's split control after its first: the top, right, and
// bottom of a border, its left edge the part before it.
export const joinedPart = `border border-l-0 border-border ${partRing}`

// optionsClass is the ▾'s shape: the split control's last part (joined), drawing the top,
// right, and bottom of its border, its left edge the part before it, or on its own. Its
// focus ring is drawn inside it, following its rounded end within the border. It never
// narrows: the part before it gives way.
export function optionsClass(joined: boolean): string {
  return `inline-flex shrink-0 items-center gap-1 px-1.75 text-muted transition-colors hover:bg-raised hover:text-text disabled:opacity-disabled aria-expanded:bg-raised ${joined ? `rounded-r-lg ${joinedPart}` : 'h-7.5 rounded-lg border border-border'}`
}

// SlotLaunch is the slot's first part while no session shows: the agent's launch, with
// its words (a prompt's nickname, or the agent's name), its accessible name and tooltip,
// whether it waits, the lock of a launch that starts read-only, and what a click does,
// opening the launch's options as the ▾ does. haspopup and expanded say what it opens, and
// controls names it while it shows.
export interface SlotLaunch {
  words: string
  label: string
  title: string
  disabled: boolean
  locked?: string
  haspopup?: 'dialog' | 'menu'
  expanded?: boolean
  controls?: string | undefined
  onClick: (e: MouseEvent<HTMLButtonElement>) => void
}

export interface AgentSlotProps {
  // session is the card's session, or null for none: a session that failed long enough ago
  // is none, and the slot offers its launch again.
  session: AgentSession | null
  // sessions are all the card's sessions, newest first, which its pills open in the
  // sessions panel.
  sessions: readonly AgentSession[]
  agents: readonly AgentInfo[]
  // busy reports a launch or a clone under way, which every part waits on.
  busy: boolean
  launch: SlotLaunch
  // options is the ▾: the split's last part (joined), or on its own.
  options: (joined: boolean) => ReactNode
  onShowTerminal: (sessionId: string) => void
  // onFindings opens what an ended session found, the card's item in its sheet; without it
  // Findings opens the card's sessions, as a session at work does.
  onFindings?: (() => void) | undefined
  // waits shows a session waiting on the user, or one that failed, as a pill of the slot
  // too, on a card whose primary is a move of its own (the Security tab's); the inbox's
  // card says those with its primary instead, its slot keeping the ▾ alone.
  waits?: boolean
}

// pill is a pill's shape, the split's first part: it narrows within the slot, its mark held
// and its words cut short, so nothing of it ever runs past its border.
const pill = `inline-flex min-w-0 items-center gap-1.75 rounded-l-lg px-2.5 font-semibold ${partRing}`

// done is a pill once the session's turn is done, or it ended, in the success color.
const done = `${pill} border border-success/22 bg-success/10 text-success transition-colors hover:bg-success/14`

// waiting is a pill for a session waiting on the user, in the warning color, and failed one
// for a session that failed, in the danger color, as the inbox card's primaries for them are.
const waiting = `${pill} border border-warning/45 bg-warning/14 text-warning transition-colors hover:bg-warning/22`
const failed = `${pill} border border-danger/22 bg-danger/10 text-danger transition-colors hover:bg-danger/14`

// iconPart is a part between the pill and the ▾: an icon button, as wide as it is tall.
const iconPart = `inline-flex w-7.5 shrink-0 items-center justify-center text-muted transition-colors hover:bg-raised hover:text-text disabled:opacity-disabled disabled:hover:bg-transparent ${joinedPart}`

// AgentSlot is a card's agent slot, by its session, one split control closed by the ▾: with
// none, the launch (the launch prop), which opens the options rather than launching at
// once; while one starts or works, a pill with its state and age that opens the card's
// sessions, its border running slowly round, then Show in terminal, or Watch for a
// background run; once its turn is done, a pill that shows its terminal; once it ended, a
// pill that opens what it found, or the run's view for a background run. Waiting on the
// user or failed, the inbox's card says so with its primary, and the slot has only the ▾;
// a card that waits keeps them as pills of its own.
export function AgentSlot({
  session,
  sessions,
  agents,
  busy,
  launch,
  options,
  onShowTerminal,
  onFindings,
  waits = false,
}: AgentSlotProps) {
  const watch = useWatch()

  // split is the slot's one control: its parts, the first narrowing and cutting its words
  // short when the action column is short, then the ▾, always last, so the ▾ sits at the
  // slot's right edge whatever the session's state.
  const split = (parts: ReactNode) => (
    <div className="inline-flex h-7.5 max-w-full min-w-0 items-stretch text-body">
      {parts}
      {options(true)}
    </div>
  )

  if (session === null) {
    return split(
      <button
        type="button"
        disabled={launch.disabled}
        onClick={launch.onClick}
        aria-label={launch.label}
        aria-haspopup={launch.haspopup ?? 'dialog'}
        aria-expanded={launch.expanded}
        aria-controls={launch.controls}
        title={launch.title}
        className={`inline-flex min-w-0 items-center gap-1.5 rounded-l-lg border border-border pr-1.75 pl-2.25 font-semibold text-text transition-colors hover:bg-raised disabled:opacity-disabled disabled:hover:bg-transparent ${partRing}`}
      >
        <SparkIcon className="size-3.5 shrink-0 text-accent" />
        <span className="min-w-0 truncate @max-3xl:sr-only">{launch.words}</span>
        {launch.locked !== undefined && (
          <span title={launch.locked} className="inline-flex shrink-0">
            <LockIcon className="size-3 shrink-0 text-warning" />
          </span>
        )}
      </button>,
    )
  }

  const shown = sessions.length > 0 ? sessions : [session]
  const name = agentLabel(agents, session.agent)
  const label = stateLabel(session.state)
  const since = sinceWhen(session)
  // words are a pill's words, then how long the session has been as it is, after a dot
  // when dotted, as one line that truncates at its end, so the age is cut before the words
  // are; a list narrower than 48rem leaves the age out (and CardActions the words,
  // data-pill-label, but for screen readers).
  const words = (text: ReactNode, dotted: boolean) => (
    <span data-pill-label className="min-w-0 truncate">
      {text}
      {since !== '' && (
        <>
          {' '}
          <span className="@max-3xl:hidden">
            {dotted && '· '}
            <RelativeTime iso={since} show={formatAge} className="font-medium text-muted tabular-nums" />
          </span>
        </>
      )}
    </span>
  )
  // terminal is the part that brings a session's terminal tab forward, or Watch for a run in
  // the background.
  const terminal =
    session.runId !== 0 ? (
      <button
        type="button"
        aria-label="Watch"
        disabled={busy || watch === undefined}
        onClick={() => {
          watch?.(session.id)
        }}
        title={`${name} ${label} in the background, for Autopilot: watch it, stop it, or take it over from its run.`}
        className={iconPart}
      >
        <AutopilotIcon className="size-3.5" />
      </button>
    ) : (
      <button
        type="button"
        aria-label="Show in terminal"
        disabled={busy || !showable(session)}
        onClick={() => {
          onShowTerminal(session.id)
        }}
        title={
          showable(session)
            ? `${name} ${label}: show its terminal tab. To start another session, use the launch options.`
            : `${name} is starting; its terminal tab can be shown once it has started.`
        }
        className={iconPart}
      >
        <TerminalIcon className="size-3.5" />
      </button>
    )

  switch (session.state) {
    case 'starting':
    case 'working':
    case 'unknown':
      return split(
        <>
          <SessionsButton
            sessions={shown}
            agents={agents}
            align="right"
            shrinks
            label={`${name} session: ${label}. Show the item's sessions`}
            title={session.detail === '' ? `${name} ${label}` : `${name} ${label}: ${session.detail}`}
            className={`${pill} border-run ${stateText[session.state]} motion-safe:animate-border-run`}
          >
            <SessionDot state={session.state} />
            {words(`${name} ${label}`, false)}
          </SessionsButton>
          {terminal}
        </>,
      )
    case 'idle':
      return split(
        showable(session) ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              onShowTerminal(session.id)
            }}
            title={`${name}’s turn is done: show its terminal tab`}
            className={done}
          >
            <SessionDot state={session.state} />
            {words(`${name}’s done`, true)}
          </button>
        ) : (
          <SessionsButton
            sessions={shown}
            agents={agents}
            align="right"
            shrinks
            title={`${name}’s turn is done`}
            className={done}
          >
            <SessionDot state={session.state} />
            {words(`${name}’s done`, true)}
          </SessionsButton>
        ),
      )
    case 'ended': {
      const background = session.runId !== 0 && watch !== undefined
      // A fix pass's session says what it fixed (FixWords), as "Fixed 2 of 3", rather than
      // Findings.
      const found = <FixWords repo={session.repo} number={session.number} sessionId={session.id} fallback="Findings" />

      return split(
        background || onFindings !== undefined ? (
          <button
            type="button"
            onClick={() => {
              if (background) {
                watch(session.id)
              } else {
                onFindings?.()
              }
            }}
            title={`${name}’s session ended: read what it found`}
            className={done}
          >
            <SparkIcon className="size-3.5 shrink-0" />
            {words(found, true)}
          </button>
        ) : (
          <SessionsButton
            sessions={shown}
            agents={agents}
            align="right"
            shrinks
            label={`${name} session ended. Read what it found`}
            title={`${name}’s session ended: read what it found`}
            className={done}
          >
            <SparkIcon className="size-3.5 shrink-0" />
            {words(found, true)}
          </SessionsButton>
        ),
      )
    }
    case 'needs_approval':
    case 'needs_input':
    case 'failed':
      if (!waits) {
        return options(false)
      }

      return split(
        <>
          <SessionsButton
            sessions={shown}
            agents={agents}
            align="right"
            shrinks
            label={`${name} session: ${label}. Show the item's sessions`}
            title={session.detail === '' ? `${name} ${label}` : `${name} ${label}: ${session.detail}`}
            className={session.state === 'failed' ? failed : waiting}
          >
            <SessionDot state={session.state} />
            {words(`${name} ${label}`, false)}
          </SessionsButton>
          {session.state !== 'failed' && terminal}
        </>,
      )
  }
}

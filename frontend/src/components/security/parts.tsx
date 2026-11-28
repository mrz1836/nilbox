import type { ReactNode } from 'react'

import { logFailure } from '../../lib/call'
import { agentName } from '../../lib/launch'
import {
  kindLabels,
  severityLabels,
  severityTones,
  stateLabels,
  stateTones,
  validityWords,
  type TrackLook,
  type TrackStep,
} from '../../lib/security'
import { formatAge } from '../../lib/time'
import { toneFill, toneText, type Tone } from '../../lib/tone'
import { focusSession, type AgentInfo, type SecurityAlertKind, type SecurityContext } from '../../platform'
import { tagClass } from '../card/CardParts'
import { smallIconButtonClass } from '../controls'
import { CheckIcon, ClockIcon, TerminalIcon, XIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { SessionDot } from '../SessionDot'

// The small parts the Security tab's cards, rows, and drawers share: the chips, a row's
// state, the track of where a fix stands, and an agent's session.

// chipTints are each tone's chip, spelled out in full so Tailwind finds them.
const chipTints: Readonly<Record<Tone, string>> = {
  accent: 'border-accent/45 bg-accent/10 text-accent',
  info: 'border-info/45 bg-info/10 text-info',
  success: 'border-success/45 bg-success/10 text-success',
  warning: 'border-warning/45 bg-warning/10 text-warning',
  caution: 'border-caution/45 bg-caution/10 text-caution',
  danger: 'border-danger/45 bg-danger/10 text-danger',
  muted: 'border-border bg-raised text-muted',
}

const chipShape =
  'inline-flex shrink-0 items-center gap-1 rounded-full border px-1.5 py-px text-caption leading-4 font-medium whitespace-nowrap'

// Chip is a card's chip in a tone, with its tooltip.
export function Chip({ tone, title, children }: { tone: Tone; title?: string; children: ReactNode }) {
  return (
    <span title={title} className={`${chipShape} ${chipTints[tone]}`}>
      {children}
    </span>
  )
}

// SeverityChip is an alert's severity in its tone.
export function SeverityChip({ severity }: { severity: keyof typeof severityLabels }) {
  return (
    <Chip tone={severityTones[severity]} title={`Severity: ${severityLabels[severity].toLowerCase()}`}>
      {severityLabels[severity]}
    </Chip>
  )
}

// KindChip names the kind of alert, quietly.
export function KindChip({ kind, tool = '' }: { kind: SecurityAlertKind; tool?: string }) {
  return <Chip tone="muted">{kind === 'code-scanning' && tool !== '' ? tool : kindLabels[kind]}</Chip>
}

// ValidityChip says whether a leaked secret's provider says it still works.
export function ValidityChip({ validity }: { validity: keyof typeof validityWords }) {
  const words = validityWords[validity]

  return (
    <Chip tone={words.tone} title={words.title}>
      {words.label}
    </Chip>
  )
}

// StateTag is a row's state, a dot and its name in its tone.
export function StateTag({ state }: { state: SecurityContext['state'] }) {
  const tone = stateTones[state]

  return (
    <span data-state={state} className={`${tagClass} inline-flex items-center gap-1.5 ${toneText[tone]}`}>
      <span aria-hidden="true" className={`size-1.5 shrink-0 rounded-full ${toneFill[tone]}`} />
      {stateLabels[state]}
    </span>
  )
}

// looks are each step's circle in the track, spelled out in full so Tailwind finds them,
// as the inbox card's StateTrack draws its own.
const looks: Readonly<Record<TrackLook, string>> = {
  ok: 'border-success text-success wash-success',
  bad: 'border-danger text-danger wash-danger',
  held: 'border-warning text-warning wash-warning',
  running: 'border-info text-info wash-accent',
  waiting: 'border-dashed border-muted/75 bg-surface text-muted/75',
  none: 'border-dotted border-muted/45 bg-surface text-muted/45',
}

// stepIcon is what a step's circle holds.
function stepIcon(look: TrackLook) {
  switch (look) {
    case 'ok':
      return <CheckIcon className="size-2.5 [stroke-width:2.4]" />
    case 'bad':
      return <XIcon className="size-2.5 [stroke-width:2.4]" />
    case 'held':
    case 'waiting':
      return <ClockIcon className="size-2.5 [stroke-width:2.4]" />
    case 'running':
      return <span className="size-1.5 rounded-full bg-info motion-safe:animate-pulse" />
    case 'none':
      return null
  }
}

// SecurityTrack is where a card's fix stands, in the inbox card's StateTrack's look: three
// circles joined by a line, someone on it, a pull request, and the merge waiting for
// GitHub, each with its mark; sentence says it for a screen reader and its tooltip.
export function SecurityTrack({ steps, sentence }: { steps: readonly TrackStep[]; sentence: string }) {
  return (
    <div role="img" aria-label={sentence} title={sentence} className="relative flex items-center gap-2.75">
      <span aria-hidden="true" className="absolute inset-x-2.5 top-1/2 h-px -translate-y-1/2 bg-border" />
      {steps.map((s) => (
        <span
          key={s.step}
          aria-hidden="true"
          data-step={s.step}
          data-look={s.look}
          className={`relative grid size-4.75 shrink-0 place-items-center rounded-full border-[1.5px] ${looks[s.look]}`}
        >
          {stepIcon(s.look)}
        </span>
      ))}
    </div>
  )
}

// SessionPill is the agent session working on a row's alerts: "Claude · working · 4m", or
// needs approval, with Show in terminal while its tab can be brought forward.
export function SessionPill({
  ctx,
  agents,
}: {
  ctx: SecurityContext
  agents: readonly Pick<AgentInfo, 'id' | 'name'>[]
}) {
  const session = ctx.session

  if (session === null) {
    return null
  }

  const name = agentName(agents, session.agent)
  const state = session.needsYou ? 'needs approval' : 'working'

  return (
    <span className="inline-flex min-w-0 items-center gap-1">
      <span
        data-session={session.id}
        className={`inline-flex min-w-0 items-center gap-1.5 rounded-full px-2 py-px text-caption leading-4 font-medium ${
          session.needsYou ? 'bg-warning/10 text-warning' : 'bg-info/10 text-info'
        }`}
      >
        <SessionDot state={session.needsYou ? 'needs_approval' : 'working'} />
        <span className="truncate">
          {name} · {state}
          {session.since !== '' && (
            <>
              {' · '}
              <RelativeTime iso={session.since} show={formatAge} />
            </>
          )}
        </span>
      </span>
      {session.canFocus && (
        <button
          type="button"
          aria-label="Show in terminal"
          title="Show in terminal"
          onClick={() => {
            logFailure(focusSession(session.id), 'could not show the session’s terminal tab:')
          }}
          className={smallIconButtonClass}
        >
          <TerminalIcon className="size-3.5" />
        </button>
      )}
    </span>
  )
}

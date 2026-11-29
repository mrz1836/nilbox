import type { ReactNode } from 'react'

import { severityLabels, severityTones, stateLabels, stateTones, validityWords } from '../../lib/security'
import { toneFill, toneText, type Tone } from '../../lib/tone'
import type { SecurityContext } from '../../platform'
import { tagClass } from '../card/CardParts'

// The small parts the Security tab's cards, rows, and drawers share: the chips and a row's
// state. A card's track and its sessions' tag are the inbox's own (card/StateTrack's Track,
// SessionTag).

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

// ValidityChip says whether a leaked secret's provider says it still works.
export function ValidityChip({ validity }: { validity: keyof typeof validityWords }) {
  const words = validityWords[validity]

  return (
    <Chip tone={words.tone} title={words.title}>
      {words.label}
    </Chip>
  )
}

// StateTag is a row's state, a dot and its name in its tone; label names it otherwise
// (stateLabelOf).
export function StateTag({ state, label = stateLabels[state] }: { state: SecurityContext['state']; label?: string }) {
  const tone = stateTones[state]

  return (
    <span data-state={state} className={`${tagClass} inline-flex items-center gap-1.5 ${toneText[tone]}`}>
      <span aria-hidden="true" className={`size-1.5 shrink-0 rounded-full ${toneFill[tone]}`} />
      {label}
    </span>
  )
}

import { severityLabels, severityTones, stateLabels, stateTones, validityWords } from '../../lib/security'
import { toneFill, toneText } from '../../lib/tone'
import type { SecurityContext } from '../../platform'
import { tagClass, ToneChip } from '../card/CardParts'

// The small parts the Security tab's cards, rows, and drawers share: the chips, drawn with
// the inbox card's ToneChip, and a row's state. A card's track and its sessions' tag are the
// inbox's own (card/StateTrack's Track, SessionTag).

// SeverityChip is an alert's severity in its tone.
export function SeverityChip({ severity }: { severity: keyof typeof severityLabels }) {
  return (
    <ToneChip tone={severityTones[severity]} title={`Severity: ${severityLabels[severity].toLowerCase()}`}>
      {severityLabels[severity]}
    </ToneChip>
  )
}

// ValidityChip says whether a leaked secret's provider says it still works.
export function ValidityChip({ validity }: { validity: keyof typeof validityWords }) {
  const words = validityWords[validity]

  return (
    <ToneChip tone={words.tone} title={words.title}>
      {words.label}
    </ToneChip>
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

import { severityLabels, severityTones, stateLabels, stateTones, validityWords } from '../../lib/security'
import { toneFill, toneText } from '../../lib/tone'
import type { SecurityContext, SecuritySeverity } from '../../platform'
import { tagClass, ToneChip } from '../card/CardParts'

// The small parts the Security tab's cards, rows, and drawers share: the chips, drawn with
// the inbox card's ToneChip, a row's state, and the severities' fills. A card's track and
// its sessions' tag are the inbox's own (card/StateTrack's Track, SessionTag).

// severityFills are each severity's part of a repository card's severity bar and its
// swatch, as the posture strip's tiles show them: the brand's severity ramp, one hue, the
// danger token's, a step weaker for each severity less bad, so the worst is the strongest in
// either theme. They only order the severities; the words beside them say which is which.
export const severityFills: Readonly<Record<SecuritySeverity, string>> = {
  critical: 'bg-severity-critical',
  high: 'bg-severity-high',
  medium: 'bg-severity-medium',
  low: 'bg-severity-low',
}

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

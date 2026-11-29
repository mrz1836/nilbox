import { createContext, use } from 'react'

import type { SecurityChips } from '../../lib/useSecurity'
import type { SecurityChipInfo, SecuritySeverity } from '../../platform'
import { ShieldAlertIcon } from '../icons'

// The chip on a pull request that relates to a security alert (Labs): an inbox card's, in
// the risk chip's family, and the review sheet's header's. It reads the chips from
// SecurityChipsContext, which App provides only while the Security tab is on, so with it
// off no card or sheet carries one, and no row renders when they change but those whose
// chip did.

// SecurityChipRows is what every chip reads: the chips by item, and what a click opens,
// the chip's card in the Security tab, or its alert on GitHub once every alert of it closed.
export interface SecurityChipRows {
  chips: SecurityChips
  onOpen: (chip: SecurityChipInfo) => void
}

// SecurityChipsContext holds the chips; null while the Security tab is off.
export const SecurityChipsContext = createContext<SecurityChipRows | null>(null)

// tones are each severity's chip, spelled out in full so Tailwind finds them, as the risk
// chip spells its own.
const tones: Readonly<Record<SecuritySeverity, string>> = {
  critical: 'border-danger/45 bg-danger/10 text-danger hover:bg-danger/14',
  high: 'border-warning/45 bg-warning/10 text-warning hover:bg-warning/14',
  medium: 'border-caution/45 bg-caution/10 text-caution hover:bg-caution/14',
  low: 'border-border bg-raised text-muted hover:bg-border',
}

const chipClass =
  'relative z-10 inline-flex max-w-64 shrink-0 items-center gap-1 rounded-full border px-1.5 py-px text-caption leading-4 font-medium transition-colors'

// chipWords is what a chip says: "GHSA-2c6m-9xrv-q8fj · high" for an advisory, "CodeQL
// go/clear-text-logging" for a rule, "Leaked secret" for a secret, and "fixed" once every
// alert of it closed.
export function chipWords(chip: SecurityChipInfo): string {
  let words: string

  switch (chip.kind) {
    case 'dependabot':
      words = `${chip.ghsa} · ${chip.severity}`
      break
    case 'code-scanning':
      words = [chip.tool, chip.ruleId].filter((w) => w !== '').join(' ')
      break
    case 'secret-scanning':
      words = 'Leaked secret'
      break
  }

  return chip.fixed ? `${words} · fixed` : words
}

// chipTitle is a chip's tooltip: each related alert's summary, and what a click does.
function chipTitle(chips: readonly SecurityChipInfo[]): string {
  const first = chips[0]
  const lines = chips.map((c) => `${chipWords(c)}: ${c.summary}`)
  const click =
    first === undefined || first.cardKey === '' ? 'Click to open it on GitHub' : 'Click to open it in the Security tab'

  return [...lines, click].join('\n')
}

// iconTones are each severity's shield alone, as a compact card shows it beside its risk.
const iconTones: Readonly<Record<SecuritySeverity, string>> = {
  critical: 'text-danger',
  high: 'text-warning',
  medium: 'text-caution',
  low: 'text-muted',
}

export interface ShieldChipProps {
  severity: SecuritySeverity
  // words are what it says, label its accessible name, and title its tooltip.
  words: string
  label: string
  title: string
  // more is how many more it stands for, after "+".
  more?: number
  look?: 'chip' | 'tag' | 'icon'
  onClick: () => void
}

// ShieldChip is the 🛡 chip, in the risk chip's family: a shield and its words in a
// severity's tone, a click away from what it names. A narrow list keeps the shield alone,
// and the icon look is the shield alone. A related pull request's (SecurityChip) and the
// Security tab's card's are both it, so they look the same.
export function ShieldChip({ severity, words, label, title, more = 0, look = 'chip', onClick }: ShieldChipProps) {
  if (look === 'icon') {
    return (
      <button
        type="button"
        data-security-chip
        aria-label={label}
        title={title}
        onClick={onClick}
        className={`relative z-10 grid place-items-center rounded-sm hover:opacity-80 ${iconTones[severity]}`}
      >
        <ShieldAlertIcon className="size-3.5 shrink-0" />
      </button>
    )
  }

  return (
    <button
      type="button"
      data-security-chip
      aria-label={label}
      title={title}
      onClick={onClick}
      className={`${chipClass} ${tones[severity]}`}
    >
      <ShieldAlertIcon className="size-3.5 shrink-0" />
      <span className={`truncate ${look === 'chip' ? '@max-3xl:sr-only' : ''}`}>{words}</span>
      {more > 0 && <span className="shrink-0 tabular-nums">+{more}</span>}
    </button>
  )
}

// SecurityChip is a pull request's chip for the security alerts it relates to: the first
// card's words, in its severity's tone, and how many more it relates to; its tooltip has
// each alert's summary, and a click opens the first one's card in the Security tab (its
// alert on GitHub once fixed). Nothing while none relates, or the Security tab is off. A
// narrow list keeps the shield alone, and a compact card (look "icon") shows only the
// shield, beside its risk, with the same words, tooltip, and click.
export function SecurityChip({ itemId, look = 'chip' }: { itemId: number; look?: 'chip' | 'tag' | 'icon' }) {
  const rows = use(SecurityChipsContext)
  const chips = rows?.chips.get(itemId)
  const first = chips?.[0]

  if (rows === null || chips === undefined || first === undefined) {
    return null
  }

  const more = chips.length - 1
  const words = chipWords(first)

  return (
    <ShieldChip
      severity={first.severity}
      words={words}
      label={`Security alert: ${words}${more > 0 ? `, and ${String(more)} more` : ''}`}
      title={chipTitle(chips)}
      more={more}
      look={look}
      onClick={() => {
        rows.onOpen(first)
      }}
    />
  )
}

import { createContext, use } from 'react'

import { fixApproves, fixOf, fixTitle, fixTone, fixWords, noFixes, type ItemFixes } from '../../lib/fixes'
import { toneText } from '../../lib/tone'
import { ChecklistIcon } from '../icons'
import { ToneChip } from './CardParts'

// The chip of a pull request a fix pass works on: how many of the issues its agent found
// are fixed. Each chip reads the passes from FixesContext, which App provides, so a pass
// that changes renders only the chips, never the rows: a row learns only whether it has a
// chip at all, a plain string its list hands it (rowFix).

// FixesContext holds each pull request's newest fix pass (useFixes).
export const FixesContext = createContext<ItemFixes>(noFixes)

// rowFix is what a row's list hands it of its pull request's pass: the chip's words, '' for
// no chip, so a pass that changes renders the row only when its words do.
export function rowFix(fixes: ItemFixes, repo: string, number: number): string {
  return fixWords(fixOf(fixes, repo, number))
}

// rowFixApproves is what a row's list hands it of whether its pull request's pass is done
// and recommends approving it (fixApproves), a plain value, so the card says Approve and
// renders again only when that changes.
export function rowFixApproves(fixes: ItemFixes, repo: string, number: number): boolean {
  return fixApproves(fixOf(fixes, repo, number))
}

// FixChip is the chip of the pull request of repo and number, in its pass's tone (fixTone):
// the accent's while it works, then the warning's when what it left blocks the merge, else
// success, and muted when it found nothing; its tooltip lists the issues and the review it
// recommends. A narrow list keeps the icon and the count.
export function FixChip({ repo, number }: { repo: string; number: number }) {
  const pass = fixOf(use(FixesContext), repo, number)
  const words = fixWords(pass)

  if (pass === undefined || words === '') {
    return null
  }

  return (
    <ToneChip tone={fixTone(pass)} title={fixTitle(pass)}>
      <ChecklistIcon className="size-3 shrink-0" />
      <span>{words}</span>
    </ToneChip>
  )
}

// FixMark is FixChip for a compact card's title line: the icon and the count alone, in the
// chip's tone, the words for a screen reader, with the issues in its title.
export function FixMark({ repo, number }: { repo: string; number: number }) {
  const pass = fixOf(use(FixesContext), repo, number)
  const words = fixWords(pass)

  if (pass === undefined || words === '') {
    return null
  }

  return (
    <span
      role="img"
      aria-label={words}
      title={fixTitle(pass)}
      className={`relative z-10 inline-flex shrink-0 items-center gap-0.5 text-caption tabular-nums ${toneText[fixTone(pass)]}`}
    >
      <ChecklistIcon className="size-3" />
      {pass.nothing ? null : `${String(pass.fixed)}/${String(pass.total)}`}
    </span>
  )
}

// FixWords says what the pass of session found, as an ended session's pill does, or
// fallback when the session is no fix pass's or its agent listed nothing.
export function FixWords({
  repo,
  number,
  sessionId,
  fallback,
}: {
  repo: string
  number: number
  sessionId: string
  fallback: string
}) {
  const pass = fixOf(use(FixesContext), repo, number)
  const words =
    pass !== undefined && (pass.sessionId === sessionId || pass.followId === sessionId) ? fixWords(pass) : ''

  return words === '' ? fallback : words
}

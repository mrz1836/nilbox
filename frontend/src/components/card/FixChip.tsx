import { createContext, use } from 'react'

import { fixOf, fixTitle, fixWords, noFixes, type ItemFixes } from '../../lib/fixes'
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

// FixChip is the chip of the pull request of repo and number, in the success tone once every
// issue it can fix is fixed and pushed, the accent's while it works, and muted when it
// found nothing; its tooltip lists the issues. A narrow list keeps the icon and the count.
export function FixChip({ repo, number }: { repo: string; number: number }) {
  const pass = fixOf(use(FixesContext), repo, number)
  const words = fixWords(pass)

  if (pass === undefined || words === '') {
    return null
  }

  const tone = pass.nothing ? 'muted' : pass.pushed && pass.fixed + pass.forAuthor >= pass.total ? 'success' : 'accent'

  return (
    <ToneChip tone={tone} title={fixTitle(pass)}>
      <ChecklistIcon className="size-3 shrink-0" />
      <span>{words}</span>
    </ToneChip>
  )
}

// FixMark is FixChip for a compact card's title line: the icon and the count alone, the
// words for a screen reader, with the issues in its title.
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
      className="relative z-10 inline-flex shrink-0 items-center gap-0.5 text-caption text-accent tabular-nums"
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

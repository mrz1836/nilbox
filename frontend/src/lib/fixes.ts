// What the window shows of the fix passes: a launch of a fix prompt on a pull request,
// whose agent fixes what it finds rather than asking the author to, with the list it last
// showed. The cards count it ("Fixed 2 of 3"), and the review sheet shows its checklist.

import type { AgentSession, FixPass } from '../platform'
import { counted, formatCount } from './format'

// ItemFixes holds each pull request's newest fix pass, by fixKey.
export type ItemFixes = ReadonlyMap<string, FixPass>

// noFixes is the passes while there are none.
export const noFixes: ItemFixes = new Map()

// fixKey names a pull request across the inbox's reads, as a pass names it: its repository,
// folded, and its number.
export function fixKey(repo: string, number: number): string {
  return `${repo.toLowerCase()}#${String(number)}`
}

// itemFixes holds each pull request's newest pass, from passes, newest first, as the fix
// passes' service lists them.
export function itemFixes(passes: readonly FixPass[] | undefined): ItemFixes {
  if (passes === undefined || passes.length === 0) {
    return noFixes
  }

  const out = new Map<string, FixPass>()

  for (const pass of passes) {
    const key = fixKey(pass.repo, pass.number)

    if (!out.has(key)) {
      out.set(key, pass)
    }
  }

  return out
}

// fixOf is the newest pass on the pull request of repo and number, if any.
export function fixOf(fixes: ItemFixes, repo: string, number: number): FixPass | undefined {
  return fixes.get(fixKey(repo, number))
}

// sessionFix is the pass session started or carries on, if it is one: the newest pass on its
// pull request, started by it, or followed through it since it resumed the one that did.
export function sessionFix(fixes: ItemFixes, session: AgentSession | null | undefined): FixPass | undefined {
  if (session === null || session === undefined || session.kind !== 'pr') {
    return undefined
  }

  const pass = fixOf(fixes, session.repo, session.number)

  return pass !== undefined && (pass.sessionId === session.id || pass.followId === session.id) ? pass : undefined
}

// fixWords says where a pass stands: "Fixed 2 of 3" once one is fixed, "3 issues" before,
// "Nothing to fix", or '' before its agent showed a list.
export function fixWords(pass: FixPass | undefined): string {
  if (pass === undefined || !pass.listed) {
    return ''
  }

  if (pass.nothing) {
    return 'Nothing to fix'
  }

  if (pass.fixed > 0) {
    return `Fixed ${formatCount(pass.fixed)} of ${formatCount(pass.total)}`
  }

  return counted(pass.total, 'issue', 'issues')
}

// fixTitle is a pass's tooltip: each issue, ticked once fixed, then what is left for the
// author and whether the fixes are on GitHub yet.
export function fixTitle(pass: FixPass): string {
  const lines = pass.items.map((it) => `${it.done ? '✓' : '○'} ${it.text}`)

  if (pass.fixed > 0) {
    lines.push(pass.pushed ? 'The fixes are pushed.' : 'The fixes aren’t pushed yet.')
  }

  return [fixWords(pass), ...lines].join('\n')
}

// fixedAndPushed reports a pass that fixed something on its pull request and pushed it: the
// review sheet's approval then starts from the default for pull requests you fixed.
export function fixedAndPushed(pass: FixPass | undefined): boolean {
  return pass !== undefined && pass.fixed > 0 && pass.pushed
}

// noticeWords says what the app told a pass's pull request's author on GitHub, for the review
// sheet: "Told the author", with where, once its comment is posted, saying the user is
// reviewing, or its checklist is in the description, that it writes no more once the author
// took its checklist out, or '' before it told them anything.
export function noticeWords(pass: FixPass): string {
  const { notice } = pass

  switch (notice.state) {
    case 'told':
      return notice.inBody ? 'Told the author · checklist in the description' : 'Told the author'
    case 'stopped':
      return 'The checklist in the description was taken out or edited by hand, so it is no longer updated'
    default:
      return ''
  }
}

// What the window shows of the fix passes: a launch of a fix prompt on a pull request,
// whose agent fixes what it finds rather than asking the author to, with the list it last
// showed. The cards count it ("Fixed 2 of 3"), and the review sheet shows its checklist.

import { brand } from '../generated/brand'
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

// forAuthorSep is how the app writes what an agent wrote before why it left an issue for the
// pull request's author (fixlist's authorSep), and forAuthorEnd the words it writes when the
// agent gave no reason.
const forAuthorSep = ' — for the author: '
const forAuthorEnd = ' — for the author'

// FixItemParts is one issue of a pass's list as the review sheet shows it: what is wrong,
// and, for one left for the author, why, '' when the agent didn't say.
export interface FixItemParts {
  what: string
  why: string
}

// itemParts splits an issue's text into what is wrong and why it was left for the author.
export function itemParts(text: string): FixItemParts {
  const at = text.indexOf(forAuthorSep)

  if (at >= 0) {
    return { what: text.slice(0, at), why: text.slice(at + forAuthorSep.length) }
  }

  return { what: text.endsWith(forAuthorEnd) ? text.slice(0, -forAuthorEnd.length) : text, why: '' }
}

// FixGroups are a pass's issues as the Fix tab lists them: fixed, left for the author, and
// still to fix.
export interface FixGroups {
  fixed: FixPass['items']
  forAuthor: FixPass['items']
  open: FixPass['items']
}

// fixGroups sorts a pass's issues into the Fix tab's groups, each in the agent's order.
export function fixGroups(pass: FixPass): FixGroups {
  return {
    fixed: pass.items.filter((it) => it.done),
    forAuthor: pass.items.filter((it) => !it.done && it.forAuthor),
    open: pass.items.filter((it) => !it.done && !it.forAuthor),
  }
}

// authorNotes is what a review says of the issues a pass left for the author, as markdown
// to add to it: each issue, and why when the agent said, or '' when it left none.
export function authorNotes(pass: FixPass): string {
  const left = fixGroups(pass).forAuthor.map((it) => itemParts(it.text))

  if (left.length === 0) {
    return ''
  }

  const lines = left.map(({ what, why }) => (why === '' ? `- ${what}` : `- ${what}: ${why}`))

  return [left.length === 1 ? 'One thing is left for you:' : 'A few things are left for you:', '', ...lines].join('\n')
}

// FixAction is what the fix banner's button does: tell the author (or add the checklist to
// the description, once the comment is posted), try a failed write again, add the issues
// left for the author to the review, or nothing.
export type FixAction = 'tell' | 'checklist' | 'retry' | 'notes' | ''

// FixNext is the next step on a pull request a fix pass worked on, as the review sheet's
// banner says it: words to read, the tone they take, and what its button does.
export interface FixNext {
  words: string
  tone: 'accent' | 'success' | 'warning' | 'muted'
  action: FixAction
}

// fixNext works out the next step on a pass's pull request, its agent working or not:
// telling the author when the app may and hasn't, then the review, an approval with what is
// left for the author noted, once the fixes are on GitHub. agent names the agent, as in
// "Claude".
export function fixNext(pass: FixPass, working: boolean, agent: string): FixNext {
  const ask: FixAction = pass.canTell ? (pass.notice.state === 'told' ? 'checklist' : 'tell') : ''

  if (pass.notice.problem !== '') {
    return {
      words: `Couldn’t tell the author: ${pass.notice.problem}`,
      tone: 'warning',
      action: pass.canTell ? 'retry' : '',
    }
  }

  if (working) {
    return {
      words: pass.listed
        ? `${agent} is fixing what it found: ${fixWords(pass).toLowerCase()} so far.`
        : `${agent} is reviewing this pull request, to fix what it finds.`,
      tone: 'accent',
      action: ask === 'tell' ? 'tell' : '',
    }
  }

  return settledNext(pass, agent, ask)
}

// settledNext is fixNext once the agent stopped: what it left, and the step it asks of the
// user, ask being what telling the author would do now.
function settledNext(pass: FixPass, agent: string, ask: FixAction): FixNext {
  if (!pass.listed) {
    return {
      words: `${agent} stopped without listing what it found: read its last message.`,
      tone: 'muted',
      action: '',
    }
  }

  if (pass.nothing) {
    return { words: `${agent} found nothing to fix. Next: approve, if you agree.`, tone: 'success', action: '' }
  }

  if (pass.fixed > 0 && !pass.pushed) {
    return {
      words: `${fixWords(pass)}, not on GitHub yet: the agent’s push hasn’t been seen. Check its terminal.`,
      tone: 'warning',
      action: '',
    }
  }

  const done = pass.fixed > 0 ? `${fixWords(pass)} and pushed.` : `${fixWords(pass)}, none fixed.`

  if (ask !== '') {
    return {
      words:
        ask === 'tell'
          ? `${done} Next: tell the author, who hasn’t heard from you yet.`
          : `${done} Next: add the checklist to the description.`,
      tone: 'accent',
      action: ask,
    }
  }

  if (pass.forAuthor > 0) {
    return {
      words: `${done} ${counted(pass.forAuthor, 'issue is', 'issues are')} left for the author: approve and note ${pass.forAuthor === 1 ? 'it' : 'them'}, or ask for changes.`,
      tone: 'success',
      action: 'notes',
    }
  }

  return { words: `${done} Next: approve.`, tone: 'success', action: '' }
}

// actionLabels name the fix banner's button for each action.
export const actionLabels: Readonly<Record<Exclude<FixAction, ''>, string>> = {
  tell: 'Tell the author',
  checklist: 'Add the checklist',
  retry: 'Try again',
  notes: 'Add them to your review',
}

// fixMarker is the line a fix pass's agent writes above its list (fixlist.Marker).
const fixMarker = new RegExp(`^\\s*<!--\\s*${brand.slug}:fixes\\s*-->\\s*$`)

// taskLine is a line of a GitHub task list, as the agent writes each issue.
const taskLine = /^\s*(?:[-*+]|\d{1,3}[.)])\s+\[[ xX]\]\s+/

// fenceLine opens or closes a code fence.
const fenceLine = /^\s*(?:```|~~~)/

// agentSummary is what an agent said around its last list, as markdown: its message with the
// marker line and the task list under it left out, since the Fix tab lists the issues itself,
// trimmed; the message as it is when it holds no list.
export function agentSummary(message: string): string {
  const lines = message.replace(/\r\n/g, '\n').split('\n')
  const marker = lines.findLastIndex((line) => fixMarker.test(line))

  if (marker < 0) {
    return message.trim()
  }

  let end = marker + 1

  while (end < lines.length) {
    const line = lines[end] ?? ''

    if (line.trim() !== '' && !taskLine.test(line) && !fenceLine.test(line)) {
      break
    }

    end++
  }

  return [lines.slice(0, marker), lines.slice(end)]
    .map((part) => part.join('\n').trim())
    .filter((part) => part !== '')
    .join('\n\n')
}

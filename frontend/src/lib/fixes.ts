// What the window shows of the fix passes: a launch of a fix prompt on a pull request,
// whose agent fixes what it finds rather than asking the author to, with the list it last
// showed. The cards count it ("Fixed 2 of 3"), and the review sheet shows its checklist.

import { brand } from '../generated/brand'
import type { AgentSession, FixPass, FixSeverity, FixVerdict, ReviewAction, ReviewOffer, YourReview } from '../platform'
import { counted, formatCount } from './format'
import type { Tone } from './tone'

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

// ReviewVerdict is a review a pass can recommend, and the user can set up from it.
export type ReviewVerdict = Exclude<FixVerdict, ''>

// verdictLabels name each review a pass recommends, as the review sheet offers it.
export const verdictLabels: Readonly<Record<ReviewVerdict, string>> = {
  approve: 'Approve',
  approve_with_notes: 'Approve with notes',
  request_changes: 'Request changes',
}

// severityMarks mark an issue left for the author in a tooltip by how its agent rated it.
const severityMarks: Readonly<Record<FixSeverity, string>> = { '': '', blocking: ' (blocking)', minor: ' (minor)' }

// fixTitle is a pass's tooltip: each issue, ticked once fixed, with how its agent rated one
// it left for the author, then whether the fixes are on GitHub yet, and the review the pass
// recommends once they are.
export function fixTitle(pass: FixPass): string {
  const lines = pass.items.map((it) => `${it.done ? '✓' : '○'} ${it.text}${it.done ? '' : severityMarks[it.severity]}`)

  if (pass.fixed > 0) {
    lines.push(pass.pushed ? 'The fixes are pushed.' : 'The fixes aren’t pushed yet.')
  }

  if (pass.verdict !== '' && (pass.fixed === 0 || pass.pushed)) {
    lines.push(`Recommended: ${verdictLabels[pass.verdict]}.`)
  }

  return [fixWords(pass), ...lines].join('\n')
}

// fixTone is the tone of a pass's chip and mark: muted once it found nothing, the accent's
// while an issue is still to fix or a fix isn't on GitHub yet, then the warning's when
// something it left for the author blocks the merge, and success otherwise.
export function fixTone(pass: FixPass): Tone {
  if (pass.nothing) {
    return 'muted'
  }

  if (pass.fixed + pass.forAuthor < pass.total || (pass.fixed > 0 && !pass.pushed)) {
    return 'accent'
  }

  return pass.verdict === 'request_changes' ? 'warning' : 'success'
}

// fixedInDescription reports a pass that fixed something on its pull request, pushed it, and
// has its checklist in the description: the review sheet's approval then starts from the
// default for pull requests you fixed, which points the author to that checklist.
export function fixedInDescription(pass: FixPass | undefined): boolean {
  return pass !== undefined && pass.fixed > 0 && pass.pushed && pass.notice.inBody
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

// FixGroups are a pass's issues as the Fix tab lists them: those left for the author, by how
// its agent rated them, blocking the merge, minor, or unrated, as a list from before the
// ratings leaves them; then those still to fix, and those fixed.
export interface FixGroups {
  blocking: FixPass['items']
  minor: FixPass['items']
  unrated: FixPass['items']
  open: FixPass['items']
  fixed: FixPass['items']
}

// fixGroups sorts a pass's issues into the Fix tab's groups, each in the agent's order.
export function fixGroups(pass: FixPass): FixGroups {
  const left = pass.items.filter((it) => !it.done && it.forAuthor)

  return {
    blocking: left.filter((it) => it.severity === 'blocking'),
    minor: left.filter((it) => it.severity === 'minor'),
    unrated: left.filter((it) => it.severity === ''),
    open: pass.items.filter((it) => !it.done && !it.forAuthor),
    fixed: pass.items.filter((it) => it.done),
  }
}

// noteLines are issues as a review lists them: what is wrong, and why when the agent said.
function noteLines(items: FixPass['items']): string[] {
  return items.map((it) => {
    const { what, why } = itemParts(it.text)

    return why === '' ? `- ${what}` : `- ${what}: ${why}`
  })
}

// reviewNotes is what a review sent as verdict says of a pass, as markdown to add under the
// reply it starts from: what the agent fixed, unless that reply says so (the reply for pull
// requests you fixed does, once the checklist is in the description), then what it left for
// the author. A request for changes lists what blocks the merge, the unrated issues among it,
// as the user chose them, then the rest as not blocking; an approval lists all it left,
// unrated or minor, as small things for later. '' when there is nothing to add.
export function reviewNotes(pass: FixPass, verdict: ReviewVerdict): string {
  const groups = fixGroups(pass)
  const approving = verdict !== 'request_changes'
  const blocking = approving ? groups.blocking : [...groups.blocking, ...groups.unrated]
  const notes = approving ? [...groups.minor, ...groups.unrated] : groups.minor
  const parts: string[] = []

  if (pass.fixed > 0 && pass.pushed && !(approving && pass.notice.inBody)) {
    const where = pass.notice.inBody ? ', ticked at the end of the description' : ''

    parts.push(`I fixed ${counted(pass.fixed, 'thing', 'things')} here on the branch myself${where}.`)
  }

  if (blocking.length > 0) {
    parts.push(['Blocking:', '', ...noteLines(blocking)].join('\n'))
  }

  if (notes.length > 0) {
    const head = !approving
      ? 'Not blocking:'
      : notes.length === 1
        ? 'One small thing for later, not blocking:'
        : 'A few small things for later, none of them blocking:'

    parts.push([head, '', ...noteLines(notes)].join('\n'))
  }

  return parts.join('\n\n')
}

// checklistMessage is the approval a pass's checklist sends, as markdown: a line that tells
// the pull request's author (by login, unless a bot opened it) it is approved, and what the
// agent fixed and what is still open, then the checklist itself, ticked where fixed. ''
// when the pass has no checklist to offer.
export function checklistMessage(pass: FixPass, author: string, isBot: boolean): string {
  const list = pass.text.trim()

  if (!pass.listed || pass.nothing || list === '') {
    return ''
  }

  const open = pass.items.filter((it) => !it.done).length
  const fixed = counted(pass.fixed, 'thing', 'things')
  const left =
    open === 1 ? 'one is still open (unticked), for later' : `${String(open)} are still open (unticked), for later`
  const done =
    pass.fixed > 0 && open > 0
      ? `I fixed ${fixed} here on the branch myself (ticked below), and ${left}.`
      : pass.fixed > 0
        ? `I fixed ${fixed} here on the branch myself, listed below.`
        : open > 0
          ? `What I found is below: ${open === 1 ? 'one thing is' : `${String(open)} things are`} still open, for later.`
          : ''
  const greet = isBot || author === '' ? 'Approved.' : `Thanks for the work on this, @${author}, it’s approved.`

  return `${[greet, done].filter((s) => s !== '').join(' ')}\n\n${list}`
}

// verdictAction is the action that sends a review a pass recommends, among offers: a plain
// approval, never one that merges too, which stays a step of its own, or a request for
// changes; '' when the sheet doesn't offer it now, as on the user's own pull request.
export function verdictAction(verdict: ReviewVerdict, offers: readonly ReviewOffer[]): ReviewAction | '' {
  const action: ReviewAction = verdict === 'request_changes' ? 'request_changes' : 'approve'

  return offers.some((o) => o.action === action && o.enabled) ? action : ''
}

// reviewedSince is the user's standing review when they left it after the pass started, as
// its state, APPROVED or CHANGES_REQUESTED, or '' with none since.
export function reviewedSince(yours: YourReview | null | undefined, pass: FixPass): YourReview['state'] {
  if (yours === null || yours === undefined || !(Date.parse(yours.at) >= Date.parse(pass.launchedAt))) {
    return ''
  }

  return yours.state
}

// FixAction is a write to GitHub the fix banner's button asks for: telling the author, or
// adding the checklist to the description once the comment is posted, or trying a failed
// write again, or none.
export type FixAction = 'tell' | 'checklist' | 'retry' | ''

// FixNext is the next step on a pull request a fix pass worked on, as the review sheet's
// banner says it: the review it recommends, in a few words, or '', words to read, the tone
// they take, a write its button asks for, and the reviews it recommends, the one Your
// review starts on first.
export interface FixNext {
  lead: string
  words: string
  tone: 'accent' | 'success' | 'warning' | 'muted'
  action: FixAction
  reviews: readonly ReviewVerdict[]
}

// step is a FixNext with no lead, write, or review but those given.
function step(next: Pick<FixNext, 'words' | 'tone'> & Partial<FixNext>): FixNext {
  return { lead: '', action: '', reviews: [], ...next }
}

// fixNext works out the next step on a pass's pull request, its agent working or not, and
// the review the user left since the pass started (reviewedSince), if any: trying a failed
// write again; while the agent works, telling the author when the app may and hasn't; once
// the user reviewed, nothing, but that it isn't merged yet when they approved it and the
// sheet offers them the merge (canMerge); else the review the agent's ratings recommend, once its fixes are on
// GitHub, an approval with notes first when what it left is unrated, the user's call, saying
// what Your review sends once it starts on it (prepared). agent names the agent, as in
// "Claude".
export function fixNext(
  pass: FixPass,
  working: boolean,
  agent: string,
  reviewed: YourReview['state'] = '',
  prepared = false,
  canMerge = false,
): FixNext {
  if (pass.notice.problem !== '') {
    return step({
      words: `Couldn’t tell the author: ${pass.notice.problem}`,
      tone: 'warning',
      action: pass.canTell ? 'retry' : '',
    })
  }

  if (working) {
    return step({
      words: !pass.listed
        ? `${agent} is reviewing this pull request, to fix what it finds.`
        : pass.nothing
          ? `${agent} found nothing to fix, and is finishing up.`
          : `${agent} is fixing what it found: ${fixWords(pass).toLowerCase()} so far.`,
      tone: 'accent',
      action: pass.canTell && pass.notice.state !== 'told' ? 'tell' : '',
    })
  }

  if (reviewed === 'APPROVED') {
    return step({
      words: canMerge
        ? 'You approved it after the fix, but it isn’t merged yet.'
        : 'You approved it after the fix: nothing more to do here.',
      tone: 'success',
    })
  }

  if (reviewed === 'CHANGES_REQUESTED') {
    return step({ words: 'You asked for changes after the fix: it’s with the author now.', tone: 'muted' })
  }

  return settledNext(pass, agent, prepared)
}

// settledNext is fixNext once the agent stopped, before the user reviewed: what holds the
// pass up, if anything, with telling the author while the agent stopped short of its list,
// else the review it recommends, with what it fixed and left, and, once Your review starts
// on that review (prepared), what it says. Once the agent is done the review is what tells
// the author, so the banner no longer offers the comment, which says a review is starting.
function settledNext(pass: FixPass, agent: string, prepared: boolean): FixNext {
  if (!pass.listed) {
    return step({ words: `${agent} stopped without listing what it found: read its last message.`, tone: 'muted' })
  }

  if (pass.fixed > 0 && !pass.pushed) {
    return step({
      words: `${fixWords(pass)}, not on GitHub yet: the agent’s push hasn’t been seen. Check its terminal.`,
      tone: 'warning',
    })
  }

  const groups = fixGroups(pass)

  if (groups.open.length > 0) {
    return step({
      words: `${agent} stopped with ${counted(groups.open.length, 'issue', 'issues')} still to fix: see its terminal.`,
      tone: 'warning',
      action: pass.canTell ? (pass.notice.state === 'told' ? 'checklist' : 'tell') : '',
    })
  }

  const done = pass.nothing
    ? `${agent} found nothing to fix.`
    : pass.fixed > 0
      ? `${fixWords(pass)} and pushed.`
      : `${fixWords(pass)}, none fixed.`
  const minor = groups.minor.length
  const blocking = groups.blocking.length

  switch (pass.verdict) {
    case 'approve':
      return step({
        lead: 'Recommended: Approve.',
        words: prepared ? `${done} Your review is ready to send.` : done,
        tone: 'success',
        reviews: ['approve'],
      })
    case 'approve_with_notes': {
      const them = minor === 1 ? 'it' : 'them'

      return step({
        lead: 'Recommended: Approve with notes.',
        words: `${done} ${minor === 1 ? 'The issue' : `The ${String(minor)} issues`} left for the author ${minor === 1 ? 'is' : 'are'} minor${prepared ? `: Your review approves, noting ${them}.` : '.'}`,
        tone: 'success',
        reviews: ['approve_with_notes'],
      })
    }
    case 'request_changes': {
      const them = blocking === 1 ? 'it' : 'them'

      return step({
        lead: 'Recommended: Request changes.',
        words: `${done} ${blocking === 1 ? 'One issue' : `${String(blocking)} issues`} left for the author ${blocking === 1 ? 'blocks' : 'block'} the merge${prepared ? `: Your review asks for changes, listing ${them}.` : '.'}`,
        tone: 'warning',
        reviews: ['request_changes'],
      })
    }
    case '': {
      const one = pass.forAuthor === 1
      const left = `${done} ${counted(pass.forAuthor, 'issue is', 'issues are')} left for the author, ${groups.unrated.length < pass.forAuthor ? 'not all rated' : 'unrated'}`

      return step({
        words: prepared
          ? `${left}: Your review approves, noting ${one ? 'it' : 'them'}. Choose Request changes there if ${one ? 'it blocks' : 'any blocks'} the merge.`
          : `${left}: approve and note ${one ? 'it' : 'them'}, or ask for changes.`,
        tone: 'accent',
        reviews: ['approve_with_notes', 'request_changes'],
      })
    }
  }
}

// fixApproves reports a pass that is done and recommends approving its pull request, with
// notes or not, as the review sheet starts Your review on (fixNext's first review), for a
// card that asks for the user's review to say Approve. While its agent works, the card says
// so instead, so the pass is taken as stopped here.
export function fixApproves(pass: FixPass | undefined): boolean {
  if (pass === undefined) {
    return false
  }

  const first = fixNext(pass, false, '').reviews[0]

  return first === 'approve' || first === 'approve_with_notes'
}

// actionLabels name the fix banner's button for each write it asks for.
export const actionLabels: Readonly<Record<Exclude<FixAction, ''>, string>> = {
  tell: 'Tell the author',
  checklist: 'Add the checklist',
  retry: 'Try again',
}

// isApproval reports an action that approves, a merge after it or not.
function isApproval(action: ReviewAction): boolean {
  return (
    action === 'approve' ||
    action === 'approve_merge' ||
    action === 'approve_auto_merge' ||
    action === 'approve_merge_bypass'
  )
}

// fixNotes is what a pass adds to the review action sends (reviewNotes): under an approval,
// what it left as small things for later, under a request for changes, what blocks the
// merge and the rest, and nothing under any other action.
export function fixNotes(pass: FixPass, action: ReviewAction): string {
  if (action === 'request_changes') {
    return reviewNotes(pass, 'request_changes')
  }

  return isApproval(action) ? reviewNotes(pass, 'approve_with_notes') : ''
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

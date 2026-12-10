// The agent sessions the inbox's cards follow: each item's sessions, from the sessions
// service's latest list (useSessions), which session a card shows, and how each state
// reads. The backend names the states (internal/sessions); this file only words them.

import type {
  AgentSession,
  InboxItem,
  SessionState,
  SessionsSnapshot,
  SessionUsage,
  SessionWorktreeAction,
} from '../platform'
import { counted, formatCount } from './format'
import { itemKey } from './itemWorktrees'
import { terminalLabel } from './terminals'
import { toneFill, toneText } from './tone'

// noSessions is the empty map, shared so it stays the same object.
export const noSessions: ReadonlyMap<string, readonly AgentSession[]> = new Map()

// endedShownMs is how long after it ended a session still shows on its item's card.
export const endedShownMs = 24 * 60 * 60 * 1000

// itemSessions maps each item, by itemKey, to its sessions, newest first, as the list
// holds them. It is empty while the app does not follow sessions.
export function itemSessions(snapshot: SessionsSnapshot | null): ReadonlyMap<string, readonly AgentSession[]> {
  if (snapshot === null || !snapshot.following || snapshot.sessions.length === 0) {
    return noSessions
  }

  const out = new Map<string, AgentSession[]>()

  for (const s of snapshot.sessions) {
    const key = itemKey(s.repo, s.number)
    const list = out.get(key)

    if (list === undefined) {
      out.set(key, [s])
    } else {
      list.push(s)
    }
  }

  return out
}

// sessionsOf returns the item's sessions, newest first, if it has any.
export function sessionsOf(
  sessions: ReadonlyMap<string, readonly AgentSession[]>,
  item: InboxItem,
): readonly AgentSession[] | undefined {
  return sessions.get(itemKey(item.repo, item.number))
}

// isLive reports a session that has not ended.
export function isLive(state: SessionState): boolean {
  return state !== 'ended'
}

// showable reports a session whose terminal tab Show terminal can bring forward, as the
// backend decides it (canFocus), the one rule every control follows: one running whose
// process is known, or one whose tab Pane keeps, even once it ended; never a session still
// starting elsewhere, or an agent's run in the background.
export function showable(s: AgentSession | null | undefined): s is AgentSession & { canFocus: true } {
  return s?.canFocus === true
}

// showWords is the Show button's label for a session: Show in Pane for a Pane session that
// ended, whose tab Pane keeps, else Show in terminal.
export function showWords(s: AgentSession): string {
  return isLive(s.state) || s.terminal !== 'pane' ? 'Show in terminal' : 'Show in Pane'
}

// needsYou reports a session waiting for the user.
export function needsYou(state: SessionState): boolean {
  return state === 'needs_approval' || state === 'needs_input'
}

// runningSession is the newest of an item's sessions that has not ended, or null.
export function runningSession(sessions: readonly AgentSession[] | undefined): AgentSession | null {
  return sessions?.find((s) => isLive(s.state)) ?? null
}

// carrierOf is the session among sessions that carries s's conversation on, as the
// backend names it (carriedBy): one resumed from it, or a background run's take over, still
// running. It is undefined when none does, or when that session isn't among them.
export function carrierOf(s: AgentSession, sessions: readonly AgentSession[]): AgentSession | undefined {
  return s.carriedBy === '' ? undefined : sessions.find((o) => o.id === s.carriedBy)
}

// silent reports a session that ended with nothing to read: the agent said nothing and left
// no review, merge, or close on GitHub, as when the user quits it before its first answer.
// Its card claims no Findings; a session that failed still shows what happened.
export function silent(session: AgentSession): boolean {
  return session.state === 'ended' && session.lastMessage.trim() === '' && session.githubEvent === ''
}

// cardSession picks the session an item's card shows: the newest still running, else the
// newest that ended in the last day, unless it ended with nothing to read (silent) or the
// item, when given, has moved past it (superseded), else none. The card then offers its own
// next step, and the session stays in the agent's list.
export function cardSession(
  sessions: readonly AgentSession[] | undefined,
  now: Date,
  item?: InboxItem,
): AgentSession | null {
  if (sessions === undefined) {
    return null
  }

  const live = sessions.find((s) => isLive(s.state))
  if (live !== undefined) {
    return live
  }

  const ended = sessions.find((s) => s.endedAt !== '')
  if (
    ended === undefined ||
    now.getTime() - Date.parse(ended.endedAt) > endedShownMs ||
    silent(ended) ||
    (item !== undefined && superseded(ended, item))
  ) {
    return null
  }

  return ended
}

// superseded reports an ended session whose findings a pull request has moved past, so
// its card offers a fresh launch rather than them: the review the session left was on a
// commit other than the head the details last read, or a request of the user's review
// arrived after the session ended, as one does when the author asks again after a push, or
// the user re-requests their own review. An older session ended earlier still, so it is
// past too.
export function superseded(session: AgentSession, item: InboxItem): boolean {
  const reviewed = session.githubEventCommit.toLowerCase()
  const head = (item.details?.headOid ?? '').toLowerCase()

  if (reviewed !== '' && head !== '' && reviewed !== head) {
    return true
  }

  return (
    item.reviewRequestedAt !== '' &&
    session.endedAt !== '' &&
    Date.parse(item.reviewRequestedAt) > Date.parse(session.endedAt)
  )
}

// stateLabels are how each state reads after the agent's name: "Claude · needs approval".
const stateLabels: Readonly<Record<SessionState, string>> = {
  starting: 'starting',
  working: 'working',
  needs_approval: 'needs approval',
  needs_input: 'needs input',
  idle: 'idle',
  ended: 'ended',
  failed: 'failed',
  unknown: 'status unavailable',
}

// stateLabel words a state.
export function stateLabel(state: SessionState): string {
  return stateLabels[state]
}

// stateDot is each state's dot: blue while working, amber while it waits for the user,
// green once its turn is done, red when it failed, grey otherwise.
export const stateDot: Readonly<Record<SessionState, string>> = {
  starting: toneFill.muted,
  working: toneFill.info,
  needs_approval: toneFill.warning,
  needs_input: toneFill.warning,
  idle: toneFill.success,
  ended: toneFill.muted,
  failed: toneFill.danger,
  unknown: toneFill.muted,
}

// stateText is each state's text color on the card's tag.
export const stateText: Readonly<Record<SessionState, string>> = {
  starting: toneText.muted,
  working: toneText.info,
  needs_approval: toneText.warning,
  needs_input: toneText.warning,
  idle: toneText.success,
  ended: toneText.muted,
  failed: toneText.danger,
  unknown: toneText.muted,
}

// stateTint is the faint backing of the card's tag in a state the user should see at a
// glance: a session at work, waiting on them, or failed, so it stands apart from the
// card's other details. The rest, starting included, have none.
export const stateTint: Readonly<Record<SessionState, string>> = {
  starting: '',
  working: 'bg-info/10 ring-1 ring-info/22',
  needs_approval: 'bg-warning/10 ring-1 ring-warning/22',
  needs_input: 'bg-warning/10 ring-1 ring-warning/22',
  idle: '',
  ended: '',
  failed: 'bg-danger/10',
  unknown: '',
}

// pings reports a state whose dot has a ring swelling out of it: a session at work.
export function pings(state: SessionState): boolean {
  return state === 'working'
}

// pulses reports a state whose dot pulses: a session starting up.
export function pulses(state: SessionState): boolean {
  return state === 'starting'
}

// sinceWhen is the time a session's state is counted from: when it ended, or came to the
// state it is in.
export function sinceWhen(s: AgentSession): string {
  return s.endedAt === '' ? s.stateAt : s.endedAt
}

// failedLately reports a card's session that failed under a day ago at now, which its card
// puts first (nextStep's rule 3).
export function failedLately(s: AgentSession | null, now: Date): boolean {
  return s?.state === 'failed' && now.getTime() - Date.parse(sinceWhen(s)) < endedShownMs
}

// worktreeWords say what a session's launch did to its item's worktree.
const worktreeWords: Readonly<Record<SessionWorktreeAction, string>> = {
  '': 'in its worktree',
  create: 'new worktree',
  resume: 'worktree reused',
  adopt: 'worktree taken over',
  attach: 'worktree made again',
}

// whereWords says where a session runs: in the clone, or in the item's worktree and what
// its launch did to it, "new worktree".
export function whereWords(s: AgentSession): string {
  return s.worktree === '' ? 'in the clone' : worktreeWords[s.worktreeAction]
}

// setupWords says what a session started with: its permissions, as the launch worded
// them, and where it runs, "full access · new worktree".
export function setupWords(s: AgentSession): string {
  return [s.permission, whereWords(s)].filter((part) => part !== '').join(' · ')
}

// githubEventNames word what came of a session's item on GitHub while it ran.
const githubEventNames: Readonly<Record<AgentSession['githubEvent'], string>> = {
  '': '',
  approved: 'Approved',
  changes_requested: 'Changes requested',
  merged: 'Merged',
  closed: 'Closed',
}

// shortCommit is the length a commit is shown at, as GitHub shows one.
const shortCommit = 7

// githubEventWords says what came of a session's item on GitHub while it ran, as the
// inbox learned it: "Approved at abc1234", "Merged", or '' when nothing did (or this build
// doesn't know the event). It never says who did it: the agent, or the user in a browser or
// the app.
export function githubEventWords(s: AgentSession): string {
  const name = Object.hasOwn(githubEventNames, s.githubEvent) ? githubEventNames[s.githubEvent] : ''
  if (name === '' || s.githubEventAt === '') {
    return ''
  }

  const decided = s.githubEvent === 'approved' || s.githubEvent === 'changes_requested'

  return decided && s.githubEventCommit !== '' ? `${name} at ${s.githubEventCommit.slice(0, shortCommit)}` : name
}

// githubEventTone is the color what came of a session's item reads in: a success for an
// approval or a merge, a warning for changes requested, and muted for a close.
export function githubEventTone(s: AgentSession): string {
  switch (s.githubEvent) {
    case 'approved':
    case 'merged':
      return 'text-success'
    case 'changes_requested':
      return 'text-warning'
    case 'closed':
    case '':
      return 'text-muted'
  }
}

// terminalName names the terminal app a session runs in, "iTerm2", or '' for one this
// build doesn't know.
export function terminalName(s: AgentSession): string {
  return terminalLabel(s.terminal, '')
}

// tabWords names the tab a session runs in, for a tooltip of Show terminal's: "the iTerm2
// tab", "the Pane tab", or "the terminal tab" in a terminal this build doesn't know.
export function tabWords(s: AgentSession): string {
  const terminal = terminalName(s)

  return `the ${terminal === '' ? 'terminal' : terminal} tab`
}

const compactCounts = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 })

// compactCount writes a count short, as the user's locale does: "840", "12K", "1.2M".
export function compactCount(n: number): string {
  return compactCounts.format(n)
}

// UsageWords is a session's token counts as its entry says them: a short line, and every
// count in full for its title.
export interface UsageWords {
  text: string
  title: string
}

// usageWords says how many tokens a session used, "1.2M tokens · 840K cached", or "at
// least" that many when its files were too long to read whole; null while it reports
// none. Its title gives every count in full and where they come from: the agent's own
// files, or, for a run in the background, what its run reported, which counts what it
// wrote to the cache within its input.
export function usageWords(u: SessionUsage | undefined): UsageWords | null {
  if (u === undefined || !u.known || u.total <= 0) {
    return null
  }

  const total = `${u.partial ? 'at least ' : ''}${compactCount(u.total)} ${u.total === 1 ? 'token' : 'tokens'}`
  const cached = u.cacheRead > 0 ? ` · ${compactCount(u.cacheRead)} cached` : ''
  const parts = u.fromRun
    ? [
        `${formatCount(u.input)} in, cache writes included`,
        `${formatCount(u.output)} out`,
        `${formatCount(u.cacheRead)} read from the cache, as its run reported them`,
      ]
    : [
        `${formatCount(u.input)} in`,
        `${formatCount(u.output)} out`,
        `${formatCount(u.cacheRead)} read from the cache`,
        `${formatCount(u.cacheWrite)} written to it, as the agent’s own files on this Mac report them`,
      ]

  return {
    text: total + cached,
    title: `${counted(u.total, 'token', 'tokens')}: ${parts.join(', ')}${
      u.partial ? '. Its files were too long to read whole, so it used at least this many' : ''
    }.`,
  }
}

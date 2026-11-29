// The Security tab's words (Labs): what a card, a row, and its drawer say of the alerts Go
// read and decided about. Go decides everything here (each row's state and context, each
// card's counts, the order and the sections); these only word it, and decide nothing.

import type {
  SecurityAlert,
  SecurityAlertKind,
  SecurityBlast,
  SecurityBlastRequirement,
  SecurityCard,
  SecurityCardBlast,
  SecurityContext,
  SecurityList,
  SecurityRow,
  SecurityRowState,
  SecuritySection,
  SecuritySeverity,
  SecuritySortOrder,
  SecurityStatus,
  SecurityValidity,
  SecurityView,
} from '../platform'
import { counted, formatCount } from './format'
import type { Edge } from './nextStep'
import { formatFull } from './time'
import type { Tone } from './tone'

// SecurityTab is one of the tab's lists.
export type SecurityTab = 'open' | 'snoozed' | 'dismissed'

// securityTabs are the lists, in the order the tab offers them, each with its label.
export const securityTabs: readonly { id: SecurityTab; label: string }[] = [
  { id: 'open', label: 'Open' },
  { id: 'snoozed', label: 'Snoozed' },
  { id: 'dismissed', label: 'Dismissed' },
]

// sortChoices are the tab's orders, as its toggle offers them, each with its tooltip.
export const sortChoices: readonly { value: SecuritySortOrder; label: string; title: string }[] = [
  { value: 'level', label: 'Level', title: 'Worst first, the cards with more to do first within a level' },
  { value: 'recent', label: 'Recent', title: 'The newest alert first' },
  { value: 'repo', label: 'Repo', title: 'By repository, A–Z, one card per repository' },
  { value: 'org', label: 'Org', title: 'By owner, A–Z, pinned repositories first, one card per repository' },
]

// severityLabels name each severity.
export const severityLabels: Readonly<Record<SecuritySeverity, string>> = {
  critical: 'Critical',
  high: 'High',
  medium: 'Medium',
  low: 'Low',
}

// severityTones are each severity's tone.
export const severityTones: Readonly<Record<SecuritySeverity, Tone>> = {
  critical: 'danger',
  high: 'warning',
  medium: 'caution',
  low: 'muted',
}

// kindLabels name each kind of alert.
export const kindLabels: Readonly<Record<SecurityAlertKind, string>> = {
  dependabot: 'Dependabot',
  'code-scanning': 'Code scanning',
  'secret-scanning': 'Secret scanning',
}

// listLabels name each of the sweep's lists, in a sentence.
export const listLabels: Readonly<Record<SecurityList, string>> = {
  dependabot: 'Dependabot alerts',
  'code-scanning': 'code scanning',
  'secret-scanning': 'secret scanning',
  'generic-secrets': 'generic secrets',
}

// validityWords say whether a leaked secret's provider says it still works, and its tone.
export const validityWords: Readonly<Record<SecurityValidity, { label: string; title: string; tone: Tone }>> = {
  active: { label: 'Active', title: 'Its provider says it still works: revoke it first', tone: 'danger' },
  inactive: { label: 'Inactive', title: 'Its provider says it no longer works', tone: 'success' },
  unknown: { label: 'Validity unknown', title: 'Its provider can’t say whether it still works', tone: 'warning' },
}

// stateCounts word each state in a card's one line, one and many: "3 fixing, 1 PR open".
const stateCounts: Readonly<Record<SecurityRowState, readonly [string, string]>> = {
  fixing: ['fixing', 'fixing'],
  session: ['agent on its pull request', 'agents on their pull requests'],
  routine: ['on Autopilot', 'on Autopilot'],
  'fix-open': ['PR open', 'PRs open'],
  'dependabot-open': ['Dependabot PR', 'Dependabot PRs'],
  bumped: ['bumped', 'bumped'],
  waiting: ['waiting for GitHub', 'waiting for GitHub'],
  resolve: ['to resolve on GitHub', 'to resolve on GitHub'],
  behind: ['clone behind', 'clones behind'],
  'dependabot-failed': ['Dependabot couldn’t', 'Dependabot couldn’t'],
  snoozed: ['snoozed', 'snoozed'],
  dismissed: ['dismissed', 'dismissed'],
  todo: ['to do', 'to do'],
}

// stateLabels name each state on its own, as a row's tag shows it.
export const stateLabels: Readonly<Record<SecurityRowState, string>> = {
  fixing: 'Fixing',
  session: 'Agent on its PR',
  routine: 'Autopilot',
  'fix-open': 'PR open',
  'dependabot-open': 'Dependabot PR',
  bumped: 'Bumped',
  waiting: 'Waiting for GitHub',
  resolve: 'Resolve on GitHub',
  behind: 'Clone behind',
  'dependabot-failed': 'Dependabot couldn’t',
  snoozed: 'Snoozed',
  dismissed: 'Dismissed',
  todo: 'To do',
}

// stateTones are each state's tone: the user's move in the accent, an agent's in the
// info color, someone else's muted.
export const stateTones: Readonly<Record<SecurityRowState, Tone>> = {
  fixing: 'info',
  session: 'info',
  routine: 'info',
  'fix-open': 'muted',
  'dependabot-open': 'muted',
  bumped: 'muted',
  waiting: 'muted',
  resolve: 'accent',
  behind: 'muted',
  'dependabot-failed': 'accent',
  snoozed: 'muted',
  dismissed: 'muted',
  todo: 'accent',
}

// asks reports a row state that still asks something of the user: to do, Dependabot
// couldn't, or a secret to resolve on GitHub (Go's RowState.Asks).
export function asks(state: SecurityRowState): boolean {
  return state === 'todo' || state === 'dependabot-failed' || state === 'resolve'
}

// agentOn reports a row state an agent or a routine is working in.
function agentOn(state: SecurityRowState): boolean {
  return state === 'fixing' || state === 'session' || state === 'routine'
}

// cardEdge is the color down a card's left side, for whose move it is: the user's while a
// row asks something of them, an agent's (blue) while one is on it and none asks, and
// someone else's (GitHub's, a reviewer's) otherwise; none set aside.
export function cardEdge(card: SecurityCard, tab: SecurityTab): Edge {
  if (tab !== 'open') {
    return 'none'
  }

  if (card.rows.some((r) => asks(r.state))) {
    return 'yours'
  }

  return card.rows.some((r) => agentOn(r.state)) ? 'agent' : 'waiting'
}

// statesLine sums a card's rows by state: "3 fixing, 1 PR open, 4 to do".
export function statesLine(card: SecurityCard): string {
  return card.states
    .map(({ state, count }) => {
      const [one, many] = stateCounts[state]

      return `${formatCount(count)} ${count === 1 ? one : many}`
    })
    .join(', ')
}

// countStates counts rows by state in the order Go counts a card's (RowState's, which
// stateCounts keeps), for a card the filter narrowed to some of its rows.
export function countStates(rows: readonly SecurityRow[]): SecurityCard['states'] {
  return (Object.keys(stateCounts) as SecurityRowState[])
    .map((state) => ({ state, count: rows.filter((r) => r.state === state).length }))
    .filter(({ count }) => count > 0)
}

// repoName is a row's repository as owner/name.
export function repoName(row: Pick<SecurityRow, 'owner' | 'name'>): string {
  return `${row.owner}/${row.name}`
}

// whatFixes says, in a few words, what fixes a card: the advisory's package, the tool and
// rule, or the secret's type.
export function whatFixes(card: SecurityCard): string {
  if (card.advisory !== null) {
    return card.advisory.package || card.group
  }

  if (card.rule !== null) {
    return [card.rule.tool, card.rule.id].filter((p) => p !== '').join(' ') || card.title
  }

  return card.secret?.typeName || card.secret?.type || card.title
}

// cardLine is a card's one line of why, from its counts: "golang.org/x/net · high · fixed
// in 0.31.0 · 10 repositories: 3 fixing, 1 PR open, 2 Dependabot PRs, 4 to do."
export function cardLine(card: SecurityCard): string {
  const parts: string[] = []

  if (card.kind === 'secret-scanning') {
    parts.push('Leaked secret')
  } else {
    parts.push(whatFixes(card), severityLabels[card.severity].toLowerCase())
  }

  if (card.advisory !== null && card.advisory.patchedVersion !== '') {
    parts.push(`fixed in ${card.advisory.patchedVersion}`)
  }

  if (card.developmentOnly) {
    parts.push('development only')
  }

  const only = card.rows.length === 1 ? card.rows[0] : undefined
  const where = only === undefined ? counted(card.repos, 'repository', 'repositories') : repoName(only)

  return `${parts.join(' · ')} · ${where}: ${statesLine(card)}.`
}

// TrackLook is how a step of a card's track is drawn, as the inbox card's StateTrack draws
// its own (card/StateTrack's Look).
export type TrackLook = 'ok' | 'bad' | 'running' | 'held' | 'waiting' | 'none'

// TrackStep is one step of where a card's fix stands: someone on it, a pull request, and
// the merge waiting for GitHub to close the alert.
export interface TrackStep {
  step: 'fix' | 'pull' | 'merge'
  look: TrackLook
}

// rowStage is how far a row's fix has come: 0 nothing, 1 someone on it, 2 a pull request
// open, 3 merged, waiting for GitHub (or, for a secret, for the user to resolve it). A
// clone behind an alert GitHub closed has no fix of its own under way, so the track leaves
// it out (onTrack).
function rowStage(state: SecurityRowState): number {
  switch (state) {
    case 'fixing':
    case 'session':
    case 'routine':
      return 1
    case 'fix-open':
    case 'dependabot-open':
    case 'bumped':
      return 2
    case 'waiting':
    case 'resolve':
      return 3
    default:
      return 0
  }
}

// cardTrack is where a card's fix stands, in three steps: each done once every row has
// passed it, running while some row is at it, and waiting with none there yet; the pull
// request's step fails while one's checks fail, and the merge's is held while a secret
// waits to be resolved on GitHub.
export function cardTrack(card: SecurityCard): TrackStep[] {
  const stages = card.rows.filter(onTrack).map((r) => rowStage(r.state))
  const failing = card.rows.some((r) => r.context.pull?.checksFailing === true)
  const resolve = card.rows.some((r) => r.state === 'resolve')
  const lookOf = (stage: number): TrackLook => {
    if (stages.every((s) => s > stage)) {
      return 'ok'
    }

    if (!stages.some((s) => s === stage)) {
      return stages.some((s) => s > stage) ? 'ok' : 'none'
    }

    if (stage === 2 && failing) {
      return 'bad'
    }

    return stage === 3 && resolve ? 'held' : stage === 3 ? 'waiting' : 'running'
  }

  return [
    { step: 'fix', look: lookOf(1) },
    { step: 'pull', look: lookOf(2) },
    { step: 'merge', look: lookOf(3) },
  ]
}

// onTrack reports a row the track follows: every one but a clone behind an alert GitHub
// closed, which fetching clears, not a fix.
function onTrack(row: SecurityRow): boolean {
  return row.state !== 'behind'
}

// trackSentence says a card's track in words, for a screen reader and its tooltip.
export function trackSentence(card: SecurityCard): string {
  const n = (stage: number) => card.rows.filter((r) => rowStage(r.state) === stage).length
  const parts = [
    n(1) > 0 ? `${formatCount(n(1))} being fixed` : '',
    n(2) > 0 ? counted(n(2), 'pull request open', 'pull requests open') : '',
    n(3) > 0 ? `${formatCount(n(3))} merged, waiting` : '',
  ].filter((p) => p !== '')

  return parts.length === 0 ? 'No fix under way yet' : parts.join(', ')
}

// pullWords names a related pull request: "#123", "Dependabot #12", or "#45".
export function pullWords(ctx: SecurityContext): string {
  const pull = ctx.pull

  if (pull === null) {
    return ''
  }

  return pull.by === 'dependabot' ? `Dependabot #${String(pull.number)}` : `#${String(pull.number)}`
}

// ContextLine is a context in words: its sentence, and what follows it, quieter.
export interface ContextLine {
  text: string
  detail: string
}

// checksWords says where a pull request's checks stand, from the inbox's read: "checks
// failing", "checks passing", or '' when not known.
function checksWords(ctx: SecurityContext): string {
  const checks = ctx.pull?.checks ?? ''

  if (ctx.pull?.checksFailing === true) {
    return 'checks failing'
  }

  switch (checks) {
    case 'SUCCESS':
      return 'checks passing'
    case 'PENDING':
    case 'EXPECTED':
      return 'checks running'
    default:
      return ''
  }
}

// contextLine words one context of a row, for a card of kind: what is happening about its
// alerts there. A row the clones alone raise (clone) has no alert for GitHub to close: once
// its fix merged, it clears when the clone has fetched the fix.
export function contextLine(
  ctx: SecurityContext,
  kind: SecurityAlertKind,
  stillWaiting = false,
  clone = false,
): ContextLine {
  const pull = pullWords(ctx)
  const on = pull === '' ? '' : `on ${pull}`

  switch (ctx.state) {
    case 'fixing':
      return { text: 'A fix’s agent session is running', detail: pull === '' ? '' : `${pull} open` }
    case 'session':
      return { text: 'An agent session works on the related pull request', detail: on }
    case 'routine':
      return {
        text: `⚡ ${ctx.routine?.name ?? 'A routine'}`,
        detail: [ctx.routine?.next ?? '', on].filter(Boolean).join(' · '),
      }
    case 'fix-open':
      return { text: `${pull} is open`, detail: [checksWords(ctx), ctx.pull?.title ?? ''].filter(Boolean).join(' · ') }
    case 'dependabot-open':
      return {
        text: `${pull} is open`,
        detail: [checksWords(ctx), ctx.pull?.autoMergePending === true ? 'auto-merge pending' : '']
          .filter(Boolean)
          .join(' · '),
      }
    case 'bumped':
      return { text: `${pull} bumps it to ${ctx.pull?.bumpsTo ?? ''}`.trim(), detail: ctx.pull?.title ?? '' }
    case 'waiting':
      if (clone) {
        return {
          text: `${pull} merged · clears once your clone has fetched it`,
          detail: stillWaiting ? 'Your clone still requires it after a day' : '',
        }
      }

      return {
        text: `${pull} merged · waiting for ${kind === 'code-scanning' ? 'the next analysis' : 'GitHub to close the alert'}`,
        detail: stillWaiting ? 'Still waiting after a day' : '',
      }
    case 'resolve':
      return {
        text: `${pull} merged · resolve the alert on GitHub`,
        detail: 'A secret never closes on a merge: mark it revoked on GitHub',
      }
    case 'behind':
      return { text: 'Fixed on GitHub · your clone is behind', detail: '' }
    case 'dependabot-failed':
      return { text: ctx.dependabotError?.title ?? 'It opened no pull request', detail: '' }
    case 'snoozed':
      return {
        text: ctx.snoozedUntil === '' ? 'On this Mac' : `On this Mac, until ${formatFull(ctx.snoozedUntil)}`,
        detail: '',
      }
    case 'dismissed':
      return { text: 'On this Mac', detail: 'GitHub still has it open' }
    case 'todo':
      return { text: 'Nothing is happening about it yet', detail: '' }
  }
}

// alertWhere says where an alert is: the manifest and what it requires, the file and line,
// or where GitHub first found a secret, and whether it is in more places.
export function alertWhere(alert: SecurityAlert): string {
  if (alert.manifestPath !== '') {
    const scope = alert.scope === 'development' ? ' · development' : ''

    return `${alert.manifestPath}${alert.requirements === '' ? '' : ` requires ${alert.requirements}`}${scope}`
  }

  if (alert.location === null) {
    return ''
  }

  const line = alert.location.startLine > 0 ? `:${String(alert.location.startLine)}` : ''

  return `${alert.location.path}${line}${alert.moreLocations ? ' and more places' : ''}`
}

// bareVersion is a version as an advisory writes one, without go.mod's leading v: 0.30.0.
export function bareVersion(version: string): string {
  return version.replace(/^v/, '')
}

// requirementWhere says where a clone requires an advisory's package: "go.mod requires
// 0.30.0", "tools/go.mod requires 0.29.0 · indirect".
export function requirementWhere(req: SecurityBlastRequirement): string {
  return `${req.manifestPath} requires ${bareVersion(req.version)}${req.indirect ? ' · indirect' : ''}`
}

// blastWhere says where a row the clones alone raise requires the package: its shallowest
// go.mod's, and how many more do; '' for none.
export function blastWhere(blast: SecurityBlast): string {
  const first = blast.requires[0]

  if (first === undefined) {
    return ''
  }

  const more = blast.requires.length - 1

  return `${requirementWhere(first)}${more > 0 ? ` and ${counted(more, 'more go.mod', 'more go.mod files')}` : ''}`
}

// blastLine is what a row the clones alone raise says in a few words: "No alert, but the
// clone requires 0.30.0", with no alert of the advisory on GitHub there.
export function blastLine(blast: SecurityBlast): string {
  const first = blast.requires[0]

  return first === undefined
    ? 'No alert, but the clone requires a version it covers'
    : `No alert, but the clone requires ${bareVersion(first.version)}`
}

// cardBlastLines say what a Go advisory's card learned of the clones with no alert of it:
// how many were checked, and those left out, the repositories with no clone, those whose
// clone couldn't be read, and a range that can't be read, each a sentence; none when no
// clone without an alert was there to check.
export function cardBlastLines(blast: SecurityCardBlast): string[] {
  if (blast.checked === 0 && blast.uncloned.length === 0 && blast.unread.length === 0 && blast.rangeProblem === '') {
    return []
  }

  const names = (repos: readonly string[]) =>
    repos.length <= 3 ? repos.join(', ') : `${repos.slice(0, 3).join(', ')} and ${formatCount(repos.length - 3)} more`

  return [
    `Your clones without an alert: ${formatCount(blast.checked)} checked, from origin’s default branch, no request to GitHub.`,
    blast.uncloned.length > 0
      ? `${counted(blast.uncloned.length, 'repository has', 'repositories have')} no clone, so ${blast.uncloned.length === 1 ? 'it isn’t' : 'they aren’t'} checked: ${names(blast.uncloned)}.`
      : '',
    blast.unread.length > 0
      ? `${counted(blast.unread.length, 'clone', 'clones')} couldn’t be told: ${names(blast.unread)}.`
      : '',
    blast.rangeProblem !== ''
      ? `The range “${blast.rangeProblem}” can’t be read, so no clone is checked against it.`
      : '',
  ].filter((l) => l !== '')
}

// secretFlags are what a leaked secret's alert says of where it went, each a chip.
export function secretFlags(alert: SecurityAlert): string[] {
  return [
    alert.publiclyLeaked ? 'Leaked publicly' : '',
    alert.multiRepo ? 'In other repositories' : '',
    alert.pushProtectionBypassed ? 'Push protection bypassed' : '',
  ].filter((f) => f !== '')
}

// secretSteps are what a leaked secret asks, in order: revoke it where it was issued,
// remove it from the code, and resolve the alert on GitHub.
export function secretSteps(card: SecurityCard): string[] {
  const provider = card.secret?.provider ?? ''

  return [
    provider === '' ? 'Revoke it where it was issued' : `Revoke it at ${provider}`,
    'Remove it from the code, never rewriting history',
    'Resolve the alert on GitHub',
  ]
}

// triageWords say a triage in a toast: "Snoozed golang.org/x/net for 3 days", "Dismissed
// an alert on acme-org/web".
export function triageWords(what: 'snooze' | 'dismiss', name: string, days = 0): string {
  return what === 'snooze' ? `Snoozed ${name} for ${counted(days, 'day', 'days')}` : `Dismissed ${name} on this Mac`
}

// listOf is a view's cards in one list, in the Level order.
export function listOf(view: SecurityView, tab: SecurityTab): SecurityCard[] {
  return view[tab]
}

// sectionsOf is a view's list as the tab shows it, in the order the user chose.
export function sectionsOf(view: SecurityView, tab: SecurityTab): SecuritySection[] {
  return view.shown[tab]
}

// CardAt is where a card is: its list, and its key.
export interface CardAt {
  tab: SecurityTab
  key: string
}

// findCard finds the card with key in view, the open list first.
export function findCard(view: SecurityView, key: string): CardAt | null {
  for (const { id } of securityTabs) {
    if (view[id].some((c) => c.key === key)) {
      return { tab: id, key }
    }
  }

  return null
}

// findCardByURL finds the card a page on GitHub belongs to, as a banner names one: an
// alert's page, or an advisory's; the open list first.
export function findCardByURL(view: SecurityView, url: string): CardAt | null {
  if (url === '') {
    return null
  }

  for (const { id } of securityTabs) {
    const card = view[id].find(
      (c) => c.advisory?.url === url || c.rows.some((r) => r.alerts.some((a) => a.url === url)),
    )

    if (card !== undefined) {
      return { tab: id, key: card.key }
    }
  }

  return null
}

// capabilityLine is what the sweeps learned of the repositories, in one sentence, as
// turning the tab on says it, or what a sweep that hasn't read yet says.
export function capabilityLine(status: SecurityStatus | null): string {
  if (status === null || !status.enabled) {
    return ''
  }

  if (status.summary !== '') {
    return status.summary
  }

  return status.sweeping ? 'Reading your repositories’ alerts…' : 'No sweep has read your repositories yet.'
}

// unreadableLine says which repositories' lists can't be read now, never clean: "Code
// scanning can't be read on octo-user/notes: Resource not accessible by integration".
export function unreadableLine(status: SecurityStatus): string[] {
  return status.unreadable.map((u) => {
    const list = listLabels[u.list]
    const words = `${list.charAt(0).toUpperCase()}${list.slice(1)} can’t be read on ${u.owner}/${u.name}`

    return u.problem === '' ? words : `${words}: ${u.problem}`
  })
}

// badgeTitle explains the tab's badge.
export function badgeTitle(badge: number): string {
  return badge === 0 ? 'Nothing to do' : `${counted(badge, 'card', 'cards')} to do`
}

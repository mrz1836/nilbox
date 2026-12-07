// The Security tab's words (Labs): what a card, a row, and its drawer say of the alerts Go
// read and decided about. Go decides everything here (each row's state and context, each
// card's counts, the order and the sections); these only word it, and decide nothing.

import type {
  SecurityAlert,
  SecurityAlertKind,
  SecurityPull,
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
  SecurityUnreadable,
  SecurityValidity,
  SecurityView,
} from '../platform'
import { counted, formatCount, joinList } from './format'
import type { Edge, Story } from './nextStep'
import { formatFull } from './time'
import type { Tone } from './tone'
import type { Safety } from './worktrees'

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

// ecosystemNames are what people call the ecosystems GitHub's advisories name, by GitHub's
// word for each.
const ecosystemNames: Readonly<Record<string, string>> = {
  ACTIONS: 'Actions',
  COMPOSER: 'Composer',
  ERLANG: 'Hex',
  GO: 'Go',
  MAVEN: 'Maven',
  NPM: 'npm',
  NUGET: 'NuGet',
  PIP: 'pip',
  PUB: 'pub',
  RUBYGEMS: 'RubyGems',
  RUST: 'Rust',
  SWIFT: 'Swift',
}

// ecosystemName is an ecosystem as people call it ("npm", "Go"), GitHub's own word for one
// this build doesn't know, and '' for none.
export function ecosystemName(ecosystem: string): string {
  return ecosystemNames[ecosystem.toUpperCase()] ?? ecosystem
}

// SecurityPackage is a Dependabot card's package: its bump and its advisories.
export type SecurityPackage = NonNullable<SecurityCard['package']>

// SecurityAdvisory is one advisory of a package card.
export type SecurityAdvisory = SecurityPackage['advisories'][number]

// bumpWords say what a package card's bump moves the package to, after its name: "→ 4.17.21",
// "→ at least 1.2.0 and 1.0.post1" where the versions don't compare, or "no fixed version
// yet".
export function bumpWords(pkg: SecurityPackage): string {
  if (pkg.noFix) {
    return 'no fixed version yet'
  }

  return pkg.to !== '' ? `→ ${pkg.to}` : `→ at least ${joinList(pkg.atLeast)}`
}

// advisoryOf is the advisory ghsa of card's package, undefined for none.
export function advisoryOf(card: SecurityCard, ghsa: string): SecurityAdvisory | undefined {
  return card.package?.advisories.find((a) => a.ghsa === ghsa)
}

// advisoryLine is one advisory as a package card's detail lists it, after its ID and its
// severity: its one line, and the version that fixes it.
export function advisoryLine(advisory: SecurityAdvisory): string {
  const fixed = advisory.patchedVersion === '' ? 'no fixed version yet' : `fixed in ${advisory.patchedVersion}`

  return [advisory.summary, fixed].filter((p) => p !== '').join(' · ')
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
  behind: ['fixed on GitHub', 'fixed on GitHub'],
  'maybe-fixed': ['clone behind GitHub', 'clones behind GitHub'],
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
  behind: 'Fixed on GitHub',
  'maybe-fixed': 'Clone behind GitHub',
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
  'maybe-fixed': 'muted',
  'dependabot-failed': 'accent',
  snoozed: 'muted',
  dismissed: 'muted',
  todo: 'accent',
}

// stateLabelOf names a row's state on its tag: its state's name, but a row the clones
// alone raise waits for the clone to fetch the merge, never for GitHub.
export function stateLabelOf(row: Pick<SecurityRow, 'state' | 'blast'>): string {
  return row.state === 'waiting' && row.blast !== null ? 'Waiting for your clone' : stateLabels[row.state]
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

// countWords words a count of rows in a state: "3 fixing", "1 PR open".
function countWords(state: SecurityRowState, count: number): string {
  const [one, many] = stateCounts[state]

  return `${formatCount(count)} ${count === 1 ? one : many}`
}

// statesLine sums a card's rows by state: "3 fixing, 1 PR open, 4 to do", leaving out the
// state its story leads with (except), which says its own count.
export function statesLine(card: SecurityCard, except?: SecurityRowState): string {
  return card.states
    .filter(({ state }) => state !== except)
    .map(({ state, count }) => countWords(state, count))
    .join(', ')
}

// leadStates are the states a card's story may lead with, in the order it picks one: what
// asks something of the user first, then what an agent does, then what others do.
const leadStates: readonly SecurityRowState[] = [
  'resolve',
  'todo',
  'dependabot-failed',
  'fixing',
  'session',
  'routine',
  'fix-open',
  'dependabot-open',
  'bumped',
  'waiting',
  'maybe-fixed',
  'behind',
  'snoozed',
  'dismissed',
]

// cardLead is the state a card's story leads with, and how many of its rows are in it:
// the first of leadStates any row is in; null for a card with no row.
export function cardLead(card: SecurityCard): { state: SecurityRowState; count: number } | null {
  for (const state of leadStates) {
    const count = card.states.find((c) => c.state === state)?.count ?? 0

    if (count > 0) {
      return { state, count }
    }
  }

  return null
}

// cardStory is a card's story, the inbox card's (card/CardStory) at the start of its second
// line, in its edge's color: where it stands, by the state its rows lead with ("To do", or
// on a card of many rows "2 to do"). In the Snoozed and Dismissed lists it is the inbox's
// triage story: the triage tag (TriageTag, from setAsideOf: when it comes back, or when it
// was dismissed), then, muted, where it stands. The byline after it (cardLine) counts the
// other states.
export function cardStory(card: SecurityCard, tab: SecurityTab): Story {
  const story: Story = { text: '', detail: '', icon: 'dot', triage: false, state: '' }
  const lead = cardLead(card)
  const text =
    lead === null
      ? ''
      : card.rows.length === 1
        ? stateLabelOf(card.rows[0] ?? { state: lead.state, blast: null })
        : countWords(lead.state, lead.count)

  if (tab !== 'open') {
    // Where it stands, after the tag that says it is set aside, never that again.
    const stands = lead === null || lead.state === 'snoozed' || lead.state === 'dismissed' ? '' : text

    return { ...story, icon: tab === 'snoozed' ? 'clock' : 'archive', triage: true, state: stands }
  }

  if (lead === null) {
    return story
  }

  return { ...story, text, icon: lead.state === 'fixing' || lead.state === 'session' ? 'ping' : 'dot' }
}

// setAsideOf is what a card in the Snoozed or Dismissed list says of its triage (TriageTag):
// its own, or, for a card whose alerts were set aside one by one or with their repository,
// the soonest an alert comes back (an alert's, a row's, or a repository's snooze) and the
// latest one was dismissed; '' where none says. repo names the repository a card of one
// row is set aside with, when that repository's own triage alone put it there (the tag
// says "with" it); '' otherwise. No routine sets an alert aside.
export function setAsideOf(card: SecurityCard): {
  snoozedUntil: string
  dismissedAt: string
  setAsideBy: number
  repo: string
} {
  const alerts = card.rows.flatMap((r) => r.alerts)
  const contexts = card.rows.flatMap((r) => [r.context, ...r.lines])
  const until = [...alerts, ...contexts, ...card.rows].map((a) => a.snoozedUntil).filter((t) => t !== '')
  const dismissed = [...alerts, ...card.rows].map((a) => a.dismissedAt).filter((t) => t !== '')
  const own =
    card.snoozedUntil !== '' ||
    card.dismissedAt !== '' ||
    alerts.some((a) => a.snoozedUntil !== '' || a.dismissedAt !== '')
  const only = card.rows.length === 1 ? card.rows[0] : undefined
  const withRepo = !own && only !== undefined && (only.snoozedUntil !== '' || only.dismissedAt !== '')

  return {
    snoozedUntil: card.snoozedUntil || ([...until].sort()[0] ?? ''),
    dismissedAt: card.dismissedAt || ([...dismissed].sort().at(-1) ?? ''),
    setAsideBy: 0,
    repo: withRepo ? repoName(only) : '',
  }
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

// alertsOnRepo counts the alerts cards hold on the repository keyed key (SecurityRow's
// repoKey), each once, whichever cards they are on.
export function alertsOnRepo(cards: readonly SecurityCard[], key: string): number {
  const alerts = new Set<string>()

  for (const card of cards) {
    for (const row of card.rows) {
      if (row.repoKey === key) {
        for (const alert of row.alerts) {
          alerts.add(alert.key)
        }
      }
    }
  }

  return alerts.size
}

// repoTriageName names a repository set aside whole in its toast: how many of its alerts
// that sets aside, open counting them, on it, as "52 alerts on acme-org/example-repo", or
// the repository alone when none is counted.
export function repoTriageName(repo: string, open: number): string {
  return open > 0 ? `${counted(open, 'alert', 'alerts')} on ${repo}` : repo
}

// whatFixes says, in a few words, what fixes a card: the package, the tool and rule, or the
// secret's type.
export function whatFixes(card: SecurityCard): string {
  if (card.package !== null) {
    return card.package.name || card.group
  }

  if (card.rule !== null) {
    return [card.rule.tool, card.rule.id].filter((p) => p !== '').join(' ') || card.title
  }

  return card.secret?.typeName || card.secret?.type || card.title
}

// cardLine is a card's one line, which never says again what its title and its chips say
// (the package and its bump, the kind, the severity, development only, the rule ID, a rule's
// tool): for a package its ecosystem and how many advisories and alerts it holds ("npm · 6
// advisories · 24 alerts"), for a rule, on a card of one repository, the file and line it is
// at, and for a secret where it is; then, on a card of more than one repository, each state
// counted ("4 repositories: 3 fixing, 1 to do"). A card of one repository never names it:
// its row does.
export function cardLine(card: SecurityCard, except?: SecurityRowState): string {
  const states = statesLine(card, except)
  const repos = counted(card.repos, 'repository', 'repositories')
  const counts = card.rows.length > 1 ? (states === '' ? repos : `${repos}: ${states}`) : ''

  return [...cardWhat(card), counts].filter((p) => p !== '').join(' · ')
}

// ShieldWords are what a card's 🛡 chip says, the inbox chip's words for its kind and its
// severity: what it is, its accessible name, its tooltip, and the page a click opens.
export interface ShieldWords {
  words: string
  label: string
  title: string
  url: string
}

// shieldWords are a card's 🛡 chip, as a related pull request's chip says its card
// (card/SecurityChip's chipWords), with its severity always: "GHSA-2c6m-9xrv-q8fj · high"
// for a package of one advisory, whose click opens the advisory's page, and "3 advisories ·
// critical" for one of more, each listed in its tooltip, whose click opens the worst's;
// "CodeQL go/clear-text-logging · medium" for a rule, its first alert's page, where GitHub
// shows the rule's help; and "Leaked secret · critical", the alert's page.
export function shieldWords(card: SecurityCard): ShieldWords {
  const first = card.rows[0]?.alerts[0]
  const severity = severityLabels[card.severity].toLowerCase()
  const alertURL = first?.url ?? ''

  switch (card.kind) {
    case 'dependabot': {
      const advisories = card.package?.advisories ?? []
      const worst = advisories[0]
      const url = worst?.url || alertURL

      if (advisories.length > 1) {
        const lines = advisories.map((a) => `${a.ghsa} · ${severityLabels[a.severity].toLowerCase()}: ${a.summary}`)
        const many = counted(advisories.length, 'advisory', 'advisories')

        return {
          words: `${many} · ${severity}`,
          label: `Dependabot alerts of ${many}, ${severity}`,
          title: [...lines, 'Click to open the worst advisory on GitHub'].join('\n'),
          url,
        }
      }

      const ghsa = worst?.ghsa || first?.ghsa || card.group

      return {
        words: `${ghsa} · ${severity}`,
        label: `Dependabot alert ${ghsa}, ${severity}`,
        title: `${worst?.summary || card.title}\nClick to open the advisory on GitHub`,
        url,
      }
    }
    case 'code-scanning': {
      const rule = card.rule === null ? card.group : [card.rule.tool, card.rule.id].filter((p) => p !== '').join(' ')

      return {
        words: `${rule} · ${severity}`,
        label: `Code scanning alert ${rule}, ${severity}`,
        title: `${card.rule?.name || card.title}\nClick to open the alert, with the rule’s help, on GitHub`,
        url: alertURL,
      }
    }
    case 'secret-scanning':
      return {
        words: `Leaked secret · ${severity}`,
        label: `Secret scanning alert, ${severity}`,
        title: `${card.title}\nClick to open the alert on GitHub`,
        url: alertURL,
      }
  }
}

// cardWhat is what fixes a card, in a few words each, as its line says it: its group when
// its kind's part is missing.
function cardWhat(card: SecurityCard): string[] {
  const first = card.rows[0]?.alerts[0]

  switch (card.kind) {
    case 'dependabot': {
      if (card.package === null) {
        return [card.group]
      }

      return [
        ecosystemName(card.package.ecosystem),
        counted(card.package.advisories.length, 'advisory', 'advisories'),
        counted(card.alerts, 'alert', 'alerts'),
      ]
    }
    case 'code-scanning':
      // Its chip says the tool and the rule: a card of one repository says where the
      // alert is instead, and one of many counts them (cardLine).
      return card.rows.length === 1 && first !== undefined ? [alertWhere(first)] : []
    case 'secret-scanning':
      return [first === undefined ? '' : alertWhere(first)]
  }
}

// TrackLook is how a step of a card's track is drawn, each exactly as the inbox card's
// track draws it and its key says (card/StateTrack's Look): ok is fine, bad failing,
// running running, held waiting for approval, waiting a dashed ring that waits, and none a
// dotted ring with nothing to say yet.
export type TrackLook = 'ok' | 'bad' | 'running' | 'held' | 'waiting' | 'none'

// TrackStep is one step of where a card's fix stands, the fix, its pull request, and the
// merge GitHub closes the alert after, with the sentence its hover title and accessible
// name say.
export interface TrackStep {
  step: 'fix' | 'pull' | 'merge'
  look: TrackLook
  sentence: string
}

// RowTrack is where one row's fix stands on each step, with the pull request its pull
// request's step is about.
interface RowTrack {
  fix: TrackLook
  pull: TrackLook
  merge: TrackLook
  shown: SecurityPull | null
}

// rowContexts are every context of a row: what sets its state, and the rest its drawer lists.
function rowContexts(row: SecurityRow): SecurityContext[] {
  return [row.context, ...row.lines]
}

// checksLook is how the pull request's step looks by its checks: failing, running, fine
// once they pass, and waiting while none said.
function checksLook(pull: SecurityPull): TrackLook {
  if (pull.checksFailing || pull.checksState === 'failing') {
    return 'bad'
  }

  switch (pull.checksState) {
    case 'running':
      return 'running'
    case 'passing':
      return 'ok'
    default:
      return 'waiting'
  }
}

// pullsOf are a row's related pull requests, each once: those Go listed for it, and those
// its contexts name.
export function pullsOf(row: SecurityRow): SecurityPull[] {
  const seen = new Set<string>()

  return [...row.pulls, ...rowContexts(row).flatMap((c) => c.pull ?? [])].filter((p) => {
    const key = `${p.repo}#${String(p.number)}`

    if (seen.has(key)) {
      return false
    }

    seen.add(key)

    return true
  })
}

// openPull is a row's related pull request open, the fix's first, then Dependabot's, then
// one that bumps the package; null for none.
function openPull(row: SecurityRow): SecurityPull | null {
  const open = pullsOf(row).filter((p) => p.state === 'open')

  return open.find((p) => p.by === 'fix') ?? open.find((p) => p.by === 'dependabot') ?? open[0] ?? null
}

// cardPull is the related pull request a card's next move opens, while one is open: the
// fix's first (as soon as it is known, even while its session still works), then
// Dependabot's, then one that bumps the package; null for none.
export function cardPull(card: SecurityCard): SecurityPull | null {
  const open = [...card.pulls, ...card.rows.flatMap(pullsOf)].filter((p) => p.state === 'open')

  return open.find((p) => p.by === 'fix') ?? open.find((p) => p.by === 'dependabot') ?? open[0] ?? null
}

// samePull reports a and b the same pull request.
export function samePull(a: SecurityPull, b: SecurityPull | null): boolean {
  return b !== null && a.repo === b.repo && a.number === b.number
}

// rowTrack is where a row's fix stands: an agent on it (running, or waiting for the user's
// approval), its pull request open (by its checks) or merged, and the merge waiting for
// GitHub (or, for a secret, for the user to resolve it).
function rowTrack(row: SecurityRow): RowTrack {
  const contexts = rowContexts(row)
  const agent = contexts.find((c) => c.state === 'fixing' || c.state === 'session' || c.state === 'routine')
  const merged = contexts.find((c) => c.state === 'waiting' || c.state === 'resolve')
  const pull = openPull(row)
  const fixed = merged !== undefined || pull !== null
  const needsYou = row.sessions.some((s) => s.active && s.needsYou) || agent?.session?.needsYou === true
  let fix: TrackLook = fixed ? 'ok' : 'none'

  if (agent !== undefined) {
    fix = needsYou ? 'held' : 'running'
  }

  if (merged !== undefined) {
    return { fix, pull: 'ok', merge: 'waiting', shown: merged.pull }
  }

  return { fix, pull: pull === null ? 'none' : checksLook(pull), merge: 'none', shown: pull }
}

// lookOrder is the order a step's look is chosen in across a card's rows: what fails, then
// what waits for the user, then what runs, then what waits, then fine once a row passed it,
// and nothing to say only while none did.
const lookOrder: readonly TrackLook[] = ['bad', 'held', 'running', 'waiting', 'ok', 'none']

// worstLook is the look of a step across rows, by lookOrder.
function worstLook(looks: readonly TrackLook[]): TrackLook {
  return lookOrder.find((l) => looks.includes(l)) ?? 'none'
}

// pullSentence names the pull request a step is about and where its checks stand: "#77 ·
// checks running", "#31 merged".
function pullSentence(pull: SecurityPull | null, look: TrackLook): string {
  if (pull === null) {
    return look === 'ok' ? 'merged' : 'open'
  }

  const number = `#${String(pull.number)}`

  if (pull.state === 'merged') {
    return `${number} merged`
  }

  const checks = checksWordsOf(pull)

  return checks === '' ? `${number} open` : `${number} · ${checks}`
}

// mergeSentence says what a merge waits for, for a card of kind: GitHub to close the alert,
// at its next analysis for code scanning, the user to resolve a secret on GitHub, or, for a
// row the clones alone raise (clone), the clone to fetch it.
function mergeSentence(kind: SecurityAlertKind, clone: boolean): string {
  if (kind === 'secret-scanning') {
    return 'Merged: resolve the alert on GitHub, as a secret never closes on a merge'
  }

  if (clone) {
    return 'Merged: waiting for your clone to fetch it'
  }

  return kind === 'code-scanning'
    ? 'Merged: waiting for GitHub’s next analysis to close the alert'
    : 'Merged: waiting for GitHub to close the alert'
}

// cardTrack is where a card's fix stands, in three steps: the fix (an agent on it), its
// pull request (by its checks: the one the card's next move opens, cardPull, the others
// counted in its sentence), and the merge GitHub closes the alert after, each other step's
// look the worst of its rows' (lookOrder), fine once every row passed it, and each with
// its sentence. A clone behind GitHub (an alert closed there, or none that may already be
// fixed) has no fix of its own under way, so the track leaves it out; a card of none but
// those is fine throughout.
export function cardTrack(card: SecurityCard): TrackStep[] {
  const rows = card.rows.filter(onTrack)
  const tracks = rows.map(rowTrack)
  const fix = rows.length === 0 ? 'ok' : worstLook(tracks.map((t) => t.fix))
  // The pull request's step is the one the card's next move opens, while one is open, as an
  // inbox card's track and primary are about one pull request; the rest are counted in its
  // sentence. With none open, it is the worst of the rows'.
  const opened = cardPull(card)
  const pull = opened !== null ? checksLook(opened) : rows.length === 0 ? 'ok' : worstLook(tracks.map((t) => t.pull))
  const merge = rows.length === 0 ? 'ok' : worstLook(tracks.map((t) => t.merge))
  const pullRow = opened !== null ? { shown: opened } : tracks.find((t) => t.pull === pull)
  const agents = tracks.filter((t) => t.fix === 'running' || t.fix === 'held').length
  const others = tracks.filter((t) => t.shown !== null && !samePull(t.shown, pullRow?.shown ?? null))
  const more =
    others.length === 0
      ? ''
      : `, and ${counted(others.length, 'more', 'more')}: ${others.map((t) => pullSentence(t.shown, t.pull)).join(', ')}`
  const mergeRow = rows.find((_, i) => tracks[i]?.merge === 'waiting')

  const fixSentence: Record<TrackLook, string> = {
    ok: 'The fix: done',
    bad: 'The fix: done',
    held: 'The fix: an agent waits for your approval',
    running: agents > 1 ? `The fix: agents on ${formatCount(agents)} repositories` : 'The fix: an agent is on it',
    waiting: 'The fix: done',
    none: 'The fix: not started yet',
  }

  return [
    { step: 'fix', look: fix, sentence: fixSentence[fix] },
    {
      step: 'pull',
      look: pull,
      sentence:
        pull === 'none'
          ? 'Its pull request: none yet'
          : rows.length === 0
            ? 'Its pull request: fixed on GitHub'
            : `Its pull request: ${pullSentence(pullRow?.shown ?? null, pull)}${more}`,
    },
    {
      step: 'merge',
      look: merge,
      sentence:
        merge === 'none'
          ? 'Merged: not yet'
          : mergeRow === undefined
            ? 'GitHub closed it'
            : mergeSentence(card.kind, mergeRow.blast !== null),
    },
  ]
}

// onTrack reports a row the track follows: every one but a clone behind GitHub, an alert
// closed there or none at all, which fetching tells, not a fix.
function onTrack(row: SecurityRow): boolean {
  return row.state !== 'behind' && row.state !== 'maybe-fixed'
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

// reviewWords says where a context's pull request's review stands (reviewWordsOf).
function reviewWords(ctx: SecurityContext): string {
  return reviewWordsOf(ctx.pull?.review ?? '')
}

// reviewWordsOf says where a pull request's review stands, from its review decision:
// "approved", "changes requested", "review required", or '' when none is needed or it
// isn't known.
function reviewWordsOf(review: string): string {
  switch (review) {
    case 'APPROVED':
      return 'approved'
    case 'CHANGES_REQUESTED':
      return 'changes requested'
    case 'REVIEW_REQUIRED':
      return 'review required'
    default:
      return ''
  }
}

// checksWordsOf says where a pull request's checks stand, as Go said it in a word
// (checksState, from the inbox's read while it holds the pull request, else the sweep's):
// "checks failing", "checks passing", "checks running", or '' when none said.
export function checksWordsOf(pull: SecurityPull): string {
  if (pull.checksFailing) {
    return 'checks failing'
  }

  switch (pull.checksState) {
    case 'failing':
      return 'checks failing'
    case 'passing':
      return 'checks passing'
    case 'running':
      return 'checks running'
    case 'none':
      return ''
  }
}

// checksWords says where a context's pull request's checks stand (checksWordsOf), '' for
// none.
function checksWords(ctx: SecurityContext): string {
  return ctx.pull === null ? '' : checksWordsOf(ctx.pull)
}

// pullLine names a pull request with where its checks and review stand: "#77 · checks
// running · review required", as a row says its fix's.
export function pullLine(pull: SecurityPull): string {
  return [`#${String(pull.number)}`, checksWordsOf(pull), reviewWordsOf(pull.review)].filter(Boolean).join(' · ')
}

// contextLine words one context of a row, for a card of kind: what is happening about its
// alerts there, never its state's tag again (a pull request open says "#123 · checks
// failing", never that it is open). A row the clones alone raise (clone) has no alert for
// GitHub to close: once its fix merged, it clears once the clone has fetched it.
export function contextLine(
  ctx: SecurityContext,
  kind: SecurityAlertKind,
  stillWaiting = false,
  clone = false,
): ContextLine {
  // number is the pull request's number alone: the row's state already says whose it is.
  const number = ctx.pull === null ? '' : `#${String(ctx.pull.number)}`

  switch (ctx.state) {
    case 'fixing':
      return { text: 'An agent session is running', detail: number === '' ? '' : `${number} open` }
    case 'session':
      return { text: number, detail: '' }
    case 'routine':
      return {
        text: `⚡ ${ctx.routine?.name ?? 'A routine'}`,
        detail: [ctx.routine?.next ?? '', number === '' ? '' : `on ${number}`].filter(Boolean).join(' · '),
      }
    case 'fix-open':
      return {
        text: [number, checksWords(ctx), reviewWords(ctx)].filter(Boolean).join(' · '),
        detail: ctx.pull?.title ?? '',
      }
    case 'dependabot-open':
      return {
        text: [number, checksWords(ctx), ctx.pull?.autoMergePending === true ? 'auto-merge pending' : '']
          .filter(Boolean)
          .join(' · '),
        detail: ctx.pull !== null && ctx.pull.itemId === 0 ? dependabotInboxWords : '',
      }
    case 'bumped':
      return { text: `${number} to ${ctx.pull?.bumpsTo ?? ''}`.trim(), detail: ctx.pull?.title ?? '' }
    case 'waiting':
      return { text: `${number} merged`, detail: waitingDetail(kind, clone, stillWaiting) }
    case 'resolve':
      return { text: `${number} merged`, detail: 'A secret never closes on a merge: mark it revoked on GitHub' }
    case 'behind':
      return { text: 'Your clone is behind', detail: 'Fetch it, and the next sweep clears this row' }
    case 'maybe-fixed':
      return {
        text: 'GitHub shows no alert, so it may already be fixed',
        detail: 'Fetch your clone, and the next sweep tells',
      }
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

// rowBand is what a row's drawer says on top, as a Worktrees drawer's band says what a
// removal would cost: its state and what is happening there, in its context's words, then,
// quieter, what follows them; in the tone of whose move it is: amber while it asks something
// of the user, blue while an agent or a routine is on it or a pull request is open, green
// once a merge or GitHub fixed it and only the closing is left.
export function rowBand(row: SecurityRow, kind: SecurityAlertKind): Safety {
  const said = contextLine(row.context, kind, row.stillWaiting, row.blast !== null)
  // A fix's session names its pull request after it ("#77 open"), which a line of the drawer
  // names already with where it stands: the band leaves it to that line.
  const pull = row.context.pull
  const named = pull !== null && row.lines.some((l) => l.pull !== null && samePull(l.pull, pull))
  const line = named && row.context.state === 'fixing' ? { ...said, detail: '' } : said
  const text = line.text === '' ? stateLabelOf(row) : `${stateLabelOf(row)}: ${line.text}`
  const failing = row.context.pull?.checksFailing === true

  if (asks(row.state) || failing) {
    return { tone: 'warning', icon: 'alert', text: [text], also: line.detail === '' ? [] : [line.detail], command: '' }
  }

  if (row.state === 'waiting' || row.state === 'behind') {
    return { tone: 'success', icon: 'shield', text: [text], also: line.detail === '' ? [] : [line.detail], command: '' }
  }

  return {
    tone: 'info',
    icon: agentOn(row.state) ? 'ring' : 'info',
    text: [text],
    also: line.detail === '' ? [] : [line.detail],
    command: '',
  }
}

// dependabotInboxWords say why Dependabot's pull request opens on GitHub rather than in
// the review sheet: the inbox holds it only once it asks for the user's review.
export const dependabotInboxWords =
  'Dependabot’s pull requests come to your inbox only when they ask for your review, so this one opens on GitHub'

// waitingDetail is what a merge waits for, for a card of kind: GitHub to close the alert,
// at its next analysis for code scanning, or, for a row the clones alone raise (clone), the
// clone to fetch it; and, a day on (stillWaiting), that it still hasn't.
function waitingDetail(kind: SecurityAlertKind, clone: boolean, stillWaiting: boolean): string {
  if (clone) {
    return stillWaiting ? 'Your clone still requires it after a day' : 'It clears once your clone has fetched it'
  }

  if (stillWaiting) {
    return 'GitHub still hasn’t closed the alert after a day'
  }

  return kind === 'code-scanning'
    ? 'GitHub closes the alert at its next analysis'
    : 'GitHub closes the alert on its own'
}

// requirementWords is what a manifest requires as people read it: an exact version without
// GitHub's "=" ("= v0.3.7" reads "v0.3.7"), and a range or a constraint as GitHub writes it
// (">= 1.0.0, < 1.2.3", "^4.1.0"), as Go words it for a prompt (secalerts.RequirementWords).
export function requirementWords(requirements: string): string {
  const words = requirements.trim()
  const exact = /^=\s*([^\s,<>=!~^|]+)$/.exec(words)

  return exact?.[1] ?? words
}

// alertWhere says where an alert is: the manifest and what it requires, the file and line,
// or where GitHub first found a secret, and whether it is in more places.
export function alertWhere(alert: SecurityAlert): string {
  if (alert.manifestPath !== '') {
    const scope = alert.scope === 'development' ? ' · development' : ''
    const requires = requirementWords(alert.requirements)

    return `${alert.manifestPath}${requires === '' ? '' : ` requires ${requires}`}${scope}`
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

// blastLine is what a row the clones alone raise says, to do, in a few words: why GitHub
// shows no alert there, and what the clone requires: "No alert yet, but the clone requires
// 0.30.0" with Dependabot alerts on (its clone current with GitHub, or it would be a row
// that may already be fixed), "Dependabot alerts are off here, but the clone requires
// 0.30.0" with them off ("may be off" when GitHub didn't say), and "· clone behind GitHub"
// when it is.
export function blastLine(blast: SecurityBlast): string {
  const first = blast.requires[0]
  const requires = `the clone requires ${first === undefined ? 'a version it covers' : bareVersion(first.version)}`
  const behind = blast.current ? '' : ' · clone behind GitHub'

  switch (blast.alerts) {
    case 'disabled':
      return `Dependabot alerts are off here, but ${requires}${behind}`
    case 'unknown':
      return `Dependabot alerts may be off here, but ${requires}${behind}`
    case 'enabled':
      return `No alert yet, but ${requires}${behind}`
  }
}

// blastSentence is what a row the clones alone raise, in state, says of GitHub and its
// clone in its drawer: that GitHub closed its alert while the clone still requires a
// version the advisory covers; that it shows none and the clone is behind, so it may
// already be fixed; or why it shows none (Dependabot alerts off, perhaps, or the alert not
// raised yet), and that the clone is behind when it is.
export function blastSentence(blast: SecurityBlast, state: SecurityRowState): string {
  if (state === 'behind') {
    return 'GitHub closed its alert here, but your clone still requires a version the advisory covers.'
  }

  if (state === 'maybe-fixed') {
    return 'GitHub shows no alert here, and your clone, which requires a version the advisory covers, is behind GitHub’s default branch: its newer commits may already have fixed it.'
  }

  const behind = blast.current
    ? ''
    : ' Your clone is behind GitHub’s default branch, whose newer commits may require another version.'

  switch (blast.alerts) {
    case 'disabled':
      return `Dependabot alerts are off on this repository, so GitHub raises none here, but your clone requires a version the advisory covers.${behind}`
    case 'unknown':
      return `GitHub didn’t say whether Dependabot alerts are on here, and shows no alert, but your clone requires a version the advisory covers.${behind}`
    case 'enabled':
      return `GitHub hasn’t raised an alert here yet, but your clone requires a version the advisory covers.${behind}`
  }
}

// noAlertTitle is a No alert tag's title, the whole sentence, on a row the clones alone
// raise whose state says something else (a fix running, a merge): GitHub shows no alert
// there, its Dependabot alerts off, perhaps, or the alert not raised yet, but the clone
// requires a version the advisory covers.
export function noAlertTitle(blast: SecurityBlast): string {
  switch (blast.alerts) {
    case 'disabled':
      return 'No alert, as Dependabot alerts are off here, but the clone requires a version the advisory covers'
    case 'unknown':
      return 'No alert, as Dependabot alerts may be off here, but the clone requires a version the advisory covers'
    case 'enabled':
      return 'No alert, as GitHub hasn’t raised it here yet, but the clone requires a version the advisory covers'
  }
}

// cardBlastLines say what a Go package's card learned of the clones with no alert of it:
// how many were checked, and those left out, the repositories with no clone, the archived
// ones, those whose clone or Dependabot read couldn't be read whole, a range that can't be
// read, and an advisory whose list of ranges couldn't be, each a sentence; none when no
// clone without an alert was there to check.
export function cardBlastLines(blast: SecurityCardBlast): string[] {
  const leftOut = blast.uncloned.length + blast.archived.length + blast.unread.length

  if (blast.checked === 0 && leftOut === 0 && blast.rangeProblem === '' && !blast.rangesPartial) {
    return []
  }

  return [
    `Checked ${counted(blast.checked, 'other clone', 'other clones')} at origin’s default branch, where GitHub shows no alert.`,
    blast.uncloned.length > 0
      ? `${counted(blast.uncloned.length, 'repository has', 'repositories have')} no clone, so ${blast.uncloned.length === 1 ? 'it isn’t' : 'they aren’t'} checked: ${names(blast.uncloned)}.`
      : '',
    blast.archived.length > 0
      ? `${counted(blast.archived.length, 'archived repository is', 'archived repositories are')} left out, as nothing can be fixed there: ${names(blast.archived)}.`
      : '',
    blast.unread.length > 0
      ? `${counted(blast.unread.length, 'repository', 'repositories')} couldn’t be checked, as ${blast.unread.length === 1 ? 'its clone or its' : 'their clones or their'} Dependabot alerts weren’t read whole: ${names(blast.unread)}.`
      : '',
    blast.rangeProblem !== ''
      ? `The range “${blast.rangeProblem}” can’t be read, so no clone is checked against it.`
      : '',
    blast.rangesPartial
      ? 'GitHub’s list of the advisory’s versions couldn’t be read whole, so each clone is checked against its alerts’ own.'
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

// advisoryKey is the prefix of a Dependabot card's key from before a card was a package
// (dependabot:GHSA-...), as a banner recorded then still names one.
const advisoryKey = 'dependabot:GHSA-'

// findCard finds the card with key in view, the open list first; for a Dependabot card's key
// from before a card was a package, one advisory's (dependabot:GHSA-...), the card of the
// package that holds that advisory now, so a banner delivered then still opens it.
export function findCard(view: SecurityView, key: string): CardAt | null {
  for (const { id } of securityTabs) {
    if (view[id].some((c) => c.key === key)) {
      return { tab: id, key }
    }
  }

  if (!key.startsWith(advisoryKey)) {
    return null
  }

  const ghsa = key.slice('dependabot:'.length)

  for (const { id } of securityTabs) {
    const card = view[id].find((c) => advisoryOf(c, ghsa) !== undefined)

    if (card !== undefined) {
      return { tab: id, key: card.key }
    }
  }

  return null
}

// findCardByURL finds the card a page on GitHub belongs to, as a banner names one: an
// alert's page, or one of its package's advisories'; the open list first.
export function findCardByURL(view: SecurityView, url: string): CardAt | null {
  if (url === '') {
    return null
  }

  for (const { id } of securityTabs) {
    const card = view[id].find(
      (c) =>
        (c.package?.advisories.some((a) => a.url === url) ?? false) ||
        c.rows.some((r) => r.alerts.some((a) => a.url === url)),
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

// unreadableLine says a repository's list can't be read now, never clean: "Code scanning
// can't be read on octo-user/notes: Resource not accessible by integration".
export function unreadableLine(u: SecurityUnreadable): string {
  const list = listLabels[u.list]
  const words = `${list.charAt(0).toUpperCase()}${list.slice(1)} can’t be read on ${u.owner}/${u.name}`

  return u.problem === '' ? words : `${words}: ${u.problem}`
}

// names lists repositories, three at most and how many more: "acme-org/a, acme-org/b, and 2
// more".
function names(repos: readonly string[]): string {
  return repos.length <= 3
    ? repos.join(', ')
    : `${repos.slice(0, 3).join(', ')} and ${formatCount(repos.length - 3)} more`
}

// adminOnlyRepos are the repositories whose secret scanning isn't read because GitHub shows
// it to their admins alone, each once, in the status's order.
export function adminOnlyRepos(status: SecurityStatus): string[] {
  return [...new Set(status.adminOnly.map((u) => `${u.owner}/${u.name}`))]
}

// warningsLine says in one short line what the sweep couldn't read, never as clean, for a
// notice that lists the rest under it: "Code scanning and secret scanning can’t be read on 3
// repositories · Secret scanning needs another scope".
export function warningsLine(
  unreadable: readonly SecurityUnreadable[],
  scopes: readonly Pick<SecurityStatus['scopes'][number], 'kind'>[],
): string {
  const repos = new Set(unreadable.map((u) => `${u.owner}/${u.name}`))
  const lists = [...new Set(unreadable.map((u) => listLabels[u.list]))]
  const parts =
    repos.size === 0
      ? []
      : [`${sentence(joinList(lists))} can’t be read on ${counted(repos.size, 'repository', 'repositories')}`]

  for (const p of scopes) {
    parts.push(`${sentence(listLabels[p.kind])} needs another scope`)
  }

  return parts.join(' · ')
}

// sentence starts words with a capital, as a sentence starts.
function sentence(words: string): string {
  return `${words.charAt(0).toUpperCase()}${words.slice(1)}`
}

// rowAdminOnlyLine says, in a row's drawer, that its repository's secret scanning isn't read
// because GitHub shows it to admins alone; '' when it is.
export function rowAdminOnlyLine(lists: readonly SecurityList[]): string {
  return lists.length === 0
    ? ''
    : 'Secret scanning alerts are shown only to the repository’s admins, so what is open there isn’t known.'
}

// badgeTitle explains the tab's badge: the open cards, the Open list's count, then how
// many of them ask something of the user (the view's asking), which mark the badge.
export function badgeTitle(badge: number, asking: number): string {
  if (badge === 0) {
    return 'Nothing open'
  }

  const open = counted(badge, 'open card', 'open cards')

  return asking > 0 ? `${open} · ${formatCount(asking)} ${asking === 1 ? 'needs' : 'need'} you` : open
}

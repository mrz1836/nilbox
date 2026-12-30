// The repository lens's words (Labs): what a repository's card and its fix units say of
// what Go summed up for them (RepoCard, UnitSummary), and how many cards a list holds in
// either lens. Go decides everything here, the units, their groups and order, each one's
// state, and the card's edge; these only word it. Only the tab loads it, never the first
// paint.

import type {
  SecurityLens,
  SecurityRepoCard,
  SecuritySection,
  SecuritySeverity,
  SecuritySeverityCounts,
  SecuritySortOrder,
  SecurityUnit,
  SecurityView,
} from '../platform'
import { counted, formatCount, joinList } from './format'
import type { Story } from './nextStep'
import { contextLine, sortChoices, stateLabels } from './security'
import type { SecurityTab } from './securityTab'
import { ecosystemName } from './securityCard'

// severityOrder are the severities, worst first.
export const severityOrder: readonly SecuritySeverity[] = ['critical', 'high', 'medium', 'low']

// lensChoices are the tab's lenses, as its switch offers them, each with its tooltip.
export const lensChoices: readonly { value: SecurityLens; label: string; title: string }[] = [
  { value: 'repo', label: 'Repositories', title: 'A card per repository, the fixes that clear its alerts under it' },
  { value: 'fix', label: 'Fixes', title: 'A card per fix, the repositories it is needed on under it' },
]

// repoSortChoices are the orders as the repository lens names them: the same stored values
// as the fix lens's, the repositories' cards by name for Repo (A–Z).
const repoSortChoices: readonly { value: SecuritySortOrder; label: string; title: string }[] = [
  { value: 'level', label: 'Level', title: 'Worst first, then the most alerts' },
  { value: 'recent', label: 'Recent', title: 'The newest alert first' },
  { value: 'repo', label: 'A–Z', title: 'By repository, A–Z' },
  { value: 'org', label: 'Org', title: 'By owner, A–Z, pinned repositories first' },
]

// sortChoicesOf are the orders the tab offers in lens.
export function sortChoicesOf(
  lens: SecurityLens,
): readonly { value: SecuritySortOrder; label: string; title: string }[] {
  return lens === 'repo' ? repoSortChoices : sortChoices
}

// listCount is how many cards a view's list holds in its lens: its cards by fix, or its
// repositories' cards, each once whatever section it is in.
export function listCount(view: SecurityView, tab: SecurityTab): number {
  return view.lens === 'repo' ? view.shown[tab].reduce((n, s) => n + s.repos.length, 0) : view[tab].length
}

// listTabTitle names what a list's tab counts, for its tooltip, since the small count alone
// doesn't say: in the Repositories view its repositories and the alerts they hold, "1
// repository · 6 alerts", alerts as the strip counts them; in the Fixes view its cards by
// fix, "3 cards by fix".
export function listTabTitle(view: SecurityView, tab: SecurityTab): string {
  if (view.lens === 'repo') {
    const cards = repoCardsOf(view.shown[tab])
    const alerts = cards.reduce((n, c) => n + c.alerts, 0)

    return `${counted(cards.length, 'repository', 'repositories')} · ${counted(alerts, 'alert', 'alerts')}`
  }

  return counted(view[tab].length, 'card by fix', 'cards by fix')
}

// repoCardsOf are the repositories' cards of sections, in order.
export function repoCardsOf(sections: readonly SecuritySection[]): SecurityRepoCard[] {
  return sections.flatMap((s) => s.repos)
}

// initials are a repository's mark where an inbox card shows its author: the first letters
// of its name's first two words, "EA" for example-api, or its first two letters.
export function initials(name: string): string {
  const words = name.split(/[-_.\s]+/).filter((w) => w !== '')
  const marks = words.length > 1 ? words.map((w) => w.charAt(0)).join('') : name

  return marks.slice(0, 2).toUpperCase()
}

// worstOf is the worst severity counts holds an alert of, null for none.
export function worstOf(counts: SecuritySeverityCounts): SecuritySeverity | null {
  return severityOrder.find((s) => counts[s] > 0) ?? null
}

// severityWords say counts by severity, worst first: "2 high, 4 medium".
export function severityWords(counts: SecuritySeverityCounts): string {
  return severityOrder
    .filter((s) => counts[s] > 0)
    .map((s) => `${formatCount(counts[s])} ${s}`)
    .join(', ')
}

// pullsWords name a card's open pull requests: "PR #88 open", "PRs #88 and #91 open".
function pullsWords(pulls: readonly number[]): string {
  const numbers = joinList(pulls.map((n) => `#${String(n)}`))

  return pulls.length === 1 ? `PR ${numbers} open` : `PRs ${numbers} open`
}

// repoStory is a repository card's story, at the start of its second line, in its edge's
// color: what to do while a fix is to do ("24 fixes to do"), what an agent is on ("3
// fixing"), or what it waits on ("PR #88 open", "Waiting for GitHub"). In the Snoozed and
// Dismissed lists it is the inbox's triage story, its tag first.
export function repoStory(card: SecurityRepoCard, tab: SecurityTab): Story {
  const story: Story = { text: '', detail: '', icon: 'dot', triage: false, state: '' }

  if (tab !== 'open') {
    return { ...story, icon: tab === 'snoozed' ? 'clock' : 'archive', triage: true }
  }

  switch (card.edge) {
    case 'agent':
      return { ...story, icon: 'ping', text: card.fixing > 0 ? `${formatCount(card.fixing)} fixing` : 'Agent at work' }
    case 'yours':
      return { ...story, text: counted(card.toDo, 'fix to do', 'fixes to do') }
    default:
      return { ...story, text: card.pulls.length > 0 ? pullsWords(card.pulls) : 'Waiting for GitHub' }
  }
}

// repoLine is the byline after a repository card's story, never its words again: the
// alerts, the worst, and while it waits what it waits for ("they close when it merges");
// with an agent on it, the fixes still to do first; in Snoozed, Dismissed, and while it
// waits, how many fixes it holds. The card adds its oldest alert's age.
export function repoLine(card: SecurityRepoCard, tab: SecurityTab): string {
  const alerts = card.alerts > 0 ? counted(card.alerts, 'alert', 'alerts') : 'no alert, raised by the clones'
  const worst = card.alerts > 0 ? `worst ${card.severity}` : ''
  const fixes = counted(card.units.length, 'fix', 'fixes')

  if (tab !== 'open') {
    return [fixes, alerts, worst].filter((p) => p !== '').join(' · ')
  }

  switch (card.edge) {
    case 'agent':
      return [card.toDo > 0 ? `${formatCount(card.toDo)} to do` : '', alerts, worst].filter((p) => p !== '').join(' · ')
    case 'yours':
      return [alerts, worst].filter((p) => p !== '').join(' · ')
    default:
      return [fixes, alerts, card.pulls.length > 0 ? 'they close when it merges' : '']
        .filter((p) => p !== '')
        .join(' · ')
  }
}

// UnitGroup is a run of a repository's units under one heading: Dependabot's in one
// ecosystem and manifest, code scanning's of one tool, or the leaked secrets.
export interface UnitGroup {
  key: string
  units: SecurityUnit[]
}

// groupsOf are units in their groups, as Go ordered them: each run of one group, never
// reordered.
export function groupsOf(units: readonly SecurityUnit[]): UnitGroup[] {
  const out: UnitGroup[] = []

  for (const unit of units) {
    const last = out.at(-1)

    if (last?.key === unit.group) {
      last.units.push(unit)
    } else {
      out.push({ key: unit.group, units: [unit] })
    }
  }

  return out
}

// groupHeading names a group by its first unit, as its heading says it: "Dependabot · npm ·
// web/package.json", "Code scanning · CodeQL", "Leaked secrets".
export function groupHeading(group: UnitGroup): string {
  const first = group.units[0]

  if (first === undefined) {
    return ''
  }

  switch (first.kind) {
    case 'dependabot':
      return ['Dependabot', ecosystemName(first.ecosystem), first.manifest].filter((p) => p !== '').join(' · ')
    case 'code-scanning':
      return ['Code scanning', first.tool].filter((p) => p !== '').join(' · ')
    case 'secret-scanning':
      return group.units.length === 1 ? 'Leaked secret' : 'Leaked secrets'
  }
}

// groupCount counts a group's fixes and the alerts they clear: "9 fixes · 35 alerts".
export function groupCount(group: UnitGroup): string {
  const alerts = group.units.reduce((n, u) => n + u.alertCount, 0)

  return `${counted(group.units.length, 'fix', 'fixes')} · ${counted(alerts, 'alert', 'alerts')}`
}

// ShownUnit is a unit as the filter shows it: its counts narrowed to the alerts the filter
// keeps, and how many of its alerts it hides (notInView, none when it hides none).
export type ShownUnit = SecurityUnit & { readonly notInView?: number }

// ShownRepoCard is a repository's card as the filter shows it: its units those the filter
// keeps, each narrowed to the alerts it keeps (ShownUnit), its counts summed over them.
export type ShownRepoCard = Omit<SecurityRepoCard, 'units'> & { units: ShownUnit[] }

// UnitWords are what a unit's line says: its name, strong, then what it changes to, and
// what it clears or where it is, muted.
export interface UnitWords {
  name: string
  to: string
  detail: string
}

// bumpTo says what a Dependabot unit bumps its package to: "→ 4.17.21", "→ at least 1.2.0
// and 1.0.post1" where the versions don't compare, or "No fix released yet".
function bumpTo(unit: SecurityUnit): string {
  if (unit.noFix) {
    return 'No fix released yet'
  }

  if (unit.to !== '') {
    return `→ ${unit.to}`
  }

  return unit.atLeast.length > 0 ? `→ at least ${joinList(unit.atLeast)}` : ''
}

// unitWords word a unit's line: a package's bump and the alerts it clears, by severity
// ("lodash → 4.17.21 · clears 6 alerts (2 high, 4 medium)"), counted as the strip counts
// them, one per manifest an advisory is in, and the advisories the clones alone raise; a
// rule's places ("go/sql-injection · 14 places in 6 files · SQL query built from
// user-controlled sources"); a secret's place, and that it is fixed alone.
// Under a filter, it says what the filter keeps and how many more it hides ("4 more not in
// view").
export function unitWords(unit: ShownUnit): UnitWords {
  const more =
    unit.notInView !== undefined && unit.notInView > 0 ? `${formatCount(unit.notInView)} more not in view` : ''

  switch (unit.kind) {
    case 'dependabot': {
      const severity = severityWords(unit.counts)
      const clears =
        unit.alertCount > 0
          ? `clears ${counted(unit.alertCount, 'alert', 'alerts')}${severity === '' ? '' : ` (${severity})`}`
          : ''
      const clones = unit.cloneCount > 0 ? `${formatCount(unit.cloneCount)} raised by the clones` : ''

      return {
        name: unit.package || unit.label,
        to: bumpTo(unit),
        detail: [clears, clones, more].filter((p) => p !== '').join(' · '),
      }
    }
    case 'code-scanning':
      return {
        name: unit.rule || unit.label,
        to: '',
        detail: [
          `${counted(unit.places, 'place', 'places')} in ${counted(unit.fileCount, 'file', 'files')}`,
          unit.ruleName,
          more,
        ]
          .filter((p) => p !== '')
          .join(' · '),
      }
    case 'secret-scanning': {
      const where = unit.where
      const place = where === null ? '' : `${where.path}${where.startLine > 0 ? `:${String(where.startLine)}` : ''}`

      return {
        name: unit.secretTypeName || unit.secretType || unit.label,
        to: '',
        detail: [place, 'revoke, then fix alone'].filter((p) => p !== '').join(' · '),
      }
    }
  }
}

// unitStateLabel names a unit's state as its line's tag says it: its pull request's number
// once one is open ("PR #88 open", "Dependabot #12"), "Still waiting" a day after its merge,
// "Done in session" once its batch's session ticked it (UnitSummary.doneIn), which reads
// Fixing until the batch resolves, else its state's own name.
export function unitStateLabel(unit: SecurityUnit): string {
  const pull = unit.context.pull

  if (pull !== null && unit.state === 'fix-open') {
    return `PR #${String(pull.number)} open`
  }

  if (pull !== null && unit.state === 'dependabot-open') {
    return `Dependabot #${String(pull.number)}`
  }

  if (unit.state === 'waiting' && unit.stillWaiting) {
    return 'Still waiting'
  }

  if (unit.state === 'fixing' && unit.doneIn !== '') {
    return 'Done in session'
  }

  return stateLabels[unit.state]
}

// unitFixing says who is at work on a unit that reads Fixing, '' for any other: its session
// at work, else its batch's (contextLine's words), and the batch that claims it, or whose
// session did it, by its task (UnitSummary.claimedBy, doneIn), as the Fix dialog names it.
export function unitFixing(unit: SecurityUnit): string {
  if (unit.state !== 'fixing') {
    return ''
  }

  const at = contextLine(unit.context, unit.kind).text
  const batch = unit.claimedBy || unit.doneIn

  return batch === '' ? at : `${at} · batch ${batch}`
}

// unitReason is the agent's reason for leaving a unit its batch gave back, to do again,
// quoted ("“needs go 1.23; the module is on 1.21”"), which its line says; '' for any other.
export function unitReason(unit: SecurityUnit): string {
  return unit.releasedBy === '' || unit.reason === '' ? '' : `“${unit.reason}”`
}

// kindTitle says a card's alerts of a kind, in its count's tooltip.
export function kindTitle(n: number, kind: 'dependabot' | 'code-scanning'): string {
  return kind === 'dependabot'
    ? counted(n, 'Dependabot alert', 'Dependabot alerts')
    : counted(n, 'code scanning alert', 'code scanning alerts')
}

// RepoFixScope is what a repository's ✦ Fix… takes into its one session: every fix it may
// batch, or those of its ▾: the critical and high ones, Dependabot's, code scanning's, or
// the ones the user ticks (choose); or the next pass the repository offers once a pass's
// pull request merged (RepoCard.next).
export type RepoFixScope = 'all' | 'critical-high' | 'dependabot' | 'code-scanning' | 'choose' | 'next'

// repoFixScopes are the ▾'s scopes, in its order, each with its name.
export const repoFixScopes: readonly { scope: Exclude<RepoFixScope, 'all' | 'next'>; label: string }[] = [
  { scope: 'critical-high', label: 'Critical & high' },
  { scope: 'dependabot', label: 'Dependabot only' },
  { scope: 'code-scanning', label: 'Code scanning only' },
  { scope: 'choose', label: 'Choose…' },
]

// scopeUnits are a card's units scope takes: those the Fix dialog ticks to start
// (UnitSummary.ticked: a batch may take them, to do or Dependabot couldn't, never a
// secret), as Go counts each scope (FixScopes), so "Fix 23 in one session" is what the
// dialog ticks; 'choose' takes every one a batch may take (UnitSummary.batchable), which
// the user ticks there.
export function scopeUnits(units: readonly SecurityUnit[], scope: RepoFixScope): SecurityUnit[] {
  return units.filter((u) => {
    if (!(scope === 'choose' ? u.batchable : u.ticked)) {
      return false
    }

    switch (scope) {
      case 'critical-high':
        return u.severity === 'critical' || u.severity === 'high'
      case 'dependabot':
      case 'code-scanning':
        return u.kind === scope
      default:
        return true
    }
  })
}

// pullOf is the pull request numbered n a card's units name (their context, or a partial
// one), with where it stands, null when none does.
export function pullOf(units: readonly SecurityUnit[], n: number): SecurityUnit['context']['pull'] {
  for (const u of units) {
    for (const c of [u.context, ...u.partly]) {
      if (c.pull?.number === n) {
        return c.pull
      }
    }
  }

  return null
}

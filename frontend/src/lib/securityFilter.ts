// Filtering the Security tab with the toolbar's search field (see lib/query): which cards a
// query keeps in either lens, and which of their rows or fixes, and what the field suggests
// while it is typed. It narrows the sections as Go ordered them and never reorders them,
// reading only what the view holds, so it asks nothing of Go or GitHub, and the tab's badge
// counts the same whatever it keeps. Only the tab, and the toolbar once the window has
// painted, load it, never the first paint.
//
// Every key, and every advisory's GHSA or CVE ID, keeps the same alerts in either lens. Each
// key is answered by what it is about, the same in both: kind: and package: by the card (a
// repository's fix, its own), repo: by the row (the repository), state:, scope:, and is: by
// each fix unit, and severity: by each alert. So a card by fix keeps of each row only its fix
// units that match (Row.units, each naming its alerts), each with only its alerts of the
// severities asked for, as a repository's card keeps its fixes, each counting only those ("4
// more not in view"), and a card's counts are summed over what it keeps: the alerts the cards
// show sum to the same in either lens, and to what the view counts of them (its rows' units),
// whatever the filter. An ID is a fix unit's own (UnitSummary.ids; a row's unit's alerts' and
// clone rows' advisories), so it keeps the same fixes in both.
//
// Other words differ by lens. The fix lens finds what its cards and rows say, as it always
// has: an advisory's summary, an alert's message, a code scanning place, what a clone
// requires. The repository lens finds names and IDs alone: a repository, a package, a rule, a
// secret's type, a manifest.

import type {
  SecurityAlert,
  SecurityCard,
  SecurityRepoCard,
  SecurityRow,
  SecuritySection,
  SecuritySeverity,
  SecuritySeverityCounts,
  SecurityUnit,
  SecurityView,
} from '../platform'
import {
  fold,
  haystack,
  isEmpty,
  matchesFilter,
  matchesTerms,
  parseQuery,
  suggest,
  weakCache,
  type Facet,
  type Filter,
  type Query,
  type Suggestions,
  type Term,
} from './query'
import { asks, countStates, listOf, repoName, sectionsOf } from './security'
import { securitySpec, type SecurityTab } from './securityTab'
import { repoCardsOf, severityOrder, worstOf, type ShownRepoCard, type ShownUnit } from './securityRepo'

// securityHint says what words match among cards by fix, at the foot of the field's
// suggestions.
export const securityHint = 'Matches titles, packages, rules, GHSA and CVE IDs, repos, and files · -word excludes'

// repoHint says what words match among repositories' cards.
export const repoHint = 'Matches repos, packages, rules, secrets, manifests, and GHSA and CVE IDs · -word excludes'

// RowUnit is one fix unit of a card's row, as the row lists it.
type RowUnit = SecurityRow['units'][number]

// unitKeys are the keys a fix unit answers for itself, in either lens: a card by fix's row
// keeps only its units that match them, as a repository's card keeps its fixes.
const unitKeys: ReadonlySet<string> = new Set(['state', 'scope', 'is'])

// cardHay folds what a card by fix says of itself, which each of its rows' units' words
// match too: its title and group, its package and ecosystem, its rule's tool, ID, and name,
// and its secret's type. Each card is folded once.
const cardHay = weakCache((card: SecurityCard): string =>
  haystack([
    card.title,
    card.group,
    card.package?.name ?? '',
    card.package?.ecosystem ?? '',
    card.rule?.tool ?? '',
    card.rule?.id ?? '',
    card.rule?.name ?? '',
    card.secret?.type ?? '',
    card.secret?.typeName ?? '',
  ]),
)

// rowHay folds what a row says of itself, which each of its units' words match too: its
// repository, and the manifests and modules its clone requires. Each row is folded once.
const rowHay = weakCache((row: SecurityRow): string =>
  haystack([
    repoName(row),
    ...[row.blast, row.raised].flatMap((b) =>
      b === null ? [] : b.requires.flatMap((q) => [q.manifestPath, q.module]),
    ),
  ]),
)

// unitsOf are a row's fix units (Row.units); a row Go sent none is one unit of its own alerts
// and its clone's advisories, in its own state. The posture strip counts a card by fix's rows
// by them.
export const unitsOf = weakCache((row: SecurityRow): readonly RowUnit[] => {
  if (row.units.length > 0) {
    return row.units
  }

  const counts = { critical: 0, high: 0, medium: 0, low: 0 }

  for (const a of row.alerts) {
    counts[a.severity] += 1
  }

  return [
    {
      counts,
      severity: row.severity,
      state: row.state,
      dev: row.developmentOnly,
      pulls: [],
      alerts: row.alerts.map((a) => a.number),
      clones: [row.blast, row.raised].flatMap((b) => b?.advisories ?? []),
      oldestCriticalAt:
        row.alerts
          .filter((a) => a.severity === 'critical')
          .map((a) => a.createdAt || a.firstSeenAt)
          .sort()[0] ?? '',
      claimedBy: '',
      doneIn: '',
      releasedBy: '',
      reason: '',
    },
  ]
})

// unitAlertsOf are the alerts of each of a row's units (RowUnit.alerts), as the row lists
// them: a row of one unit's are the row's own.
const unitAlertsOf = weakCache((row: SecurityRow): readonly (readonly SecurityAlert[])[] => {
  const units = unitsOf(row)

  if (units.length === 1) {
    return [row.alerts]
  }

  const byNumber = new Map(row.alerts.map((a) => [a.number, a]))

  return units.map((u) =>
    u.alerts.flatMap((n) => {
      const a = byNumber.get(n)

      return a === undefined ? [] : [a]
    }),
  )
})

// advisoriesOf are a package card's advisories by GHSA ID.
const advisoriesOf = weakCache(
  (card: SecurityCard) => new Map((card.package?.advisories ?? []).map((a) => [a.ghsa, a] as const)),
)

// unitHays are each row's units' own words, folded once (unitHaysOf).
const unitHays = new WeakMap<SecurityRow, readonly string[]>()

// unitHaysOf folds what each unit of a row of card says of its own: its Dependabot alerts'
// advisories by GHSA and CVE ID, and their summaries; its alerts' manifests, messages, and
// places; and the advisories its clone rows raise, by GHSA ID (as Go names a fix's,
// UnitSummary.ids) and summary.
function unitHaysOf(card: SecurityCard, row: SecurityRow): readonly string[] {
  const kept = unitHays.get(row)

  if (kept !== undefined) {
    return kept
  }

  const advisories = advisoriesOf(card)
  const dependabot = card.kind === 'dependabot'
  const alerts = unitAlertsOf(row)
  const hays = unitsOf(row).map((u, i) =>
    haystack([
      ...(alerts[i] ?? []).flatMap((a) => {
        const advisory = dependabot ? advisories.get(a.ghsa) : undefined

        return [
          dependabot ? a.ghsa : '',
          ...(advisory?.cves ?? []),
          advisory?.summary ?? '',
          a.manifestPath,
          a.message,
          a.location?.path ?? '',
        ]
      }),
      ...u.clones.flatMap((ghsa) => [ghsa, advisories.get(ghsa)?.summary ?? '']),
    ]),
  )

  unitHays.set(row, hays)

  return hays
}

// scopeOf is the scope of a fix unit of alerts, a card of kind's, as Go's unitScope says it
// (a repository's fix's scope): runtime when any is on a runtime dependency, development when
// each is on a development one, and unknown otherwise, as for a unit of no Dependabot alert.
function scopeOf(kind: SecurityCard['kind'], alerts: readonly SecurityAlert[]): string {
  if (kind !== 'dependabot' || alerts.length === 0) {
    return 'unknown'
  }

  if (alerts.some((a) => a.scope === 'runtime')) {
    return 'runtime'
  }

  return alerts.every((a) => a.scope === 'development') ? 'development' : 'unknown'
}

// rowUnitValues are a row's unit's values for one of unitKeys, as a repository's fix's are
// (unitValues): its state, its scope, and is: secret, dev, or todo.
function rowUnitValues(card: SecurityCard, unit: RowUnit, alerts: readonly SecurityAlert[], key: string): string[] {
  switch (key) {
    case 'state':
      return [unit.state]
    case 'scope':
      return [scopeOf(card.kind, alerts)]
    case 'is':
      return [
        card.kind === 'secret-scanning' ? 'secret' : '',
        unit.dev ? 'dev' : '',
        asks(unit.state) ? 'todo' : '',
      ].filter((v) => v !== '')
    default:
      return []
  }
}

// rowValues are a row's values for repo:, folded.
function rowValues(row: SecurityRow): string[] {
  return [fold(repoName(row)), fold(row.name)]
}

// cardValues are a card's own values for a key, as the field offers them.
function cardValues(card: SecurityCard, key: string): string[] {
  switch (key) {
    case 'kind':
      return [card.kind]
    case 'package':
      return [card.package?.name ?? '', card.rule?.id ?? '', card.secret?.type ?? ''].filter((v) => v !== '')
    default:
      return []
  }
}

// QueryParts are a query's filters by what answers them: the card, the row, each fix unit,
// and each alert (severity, shownSeverities).
interface QueryParts {
  terms: readonly Term[]
  cardFilters: Filter[]
  rowFilters: Filter[]
  unitFilters: Filter[]
  shown: ReadonlySet<SecuritySeverity> | null
}

// partsOf splits query by what answers each of its filters.
function partsOf(query: Query): QueryParts {
  const parts: QueryParts = {
    terms: query.terms,
    cardFilters: [],
    rowFilters: [],
    unitFilters: [],
    shown: shownSeverities(query),
  }

  for (const f of query.filters) {
    if (f.key === 'repo') {
      parts.rowFilters.push(f)
    } else if (unitKeys.has(f.key)) {
      parts.unitFilters.push(f)
    } else if (f.key !== 'severity') {
      parts.cardFilters.push(f)
    }
  }

  return parts
}

// known is no set of values: every value matches as a part of one a card has, as while
// it is typed, so "repo:web" keeps acme-org/web.
const known: ReadonlySet<string> = new Set()

// shownSeverities are the severities an alert may have and match every severity filter of
// query, as each alert answers them; null for a query with none, which keeps every alert.
export function shownSeverities(query: Query): ReadonlySet<SecuritySeverity> | null {
  const filters = query.filters.filter((f) => f.key === 'severity')

  if (filters.length === 0) {
    return null
  }

  return new Set(severityOrder.filter((s) => filters.every((f) => matchesFilter(f, [s], known))))
}

// countIn sums counts over the severities shown.
function countIn(counts: SecuritySeverityCounts, shown: ReadonlySet<SecuritySeverity>): number {
  return severityOrder.reduce((n, s) => n + (shown.has(s) ? counts[s] : 0), 0)
}

// countsIn are counts with every severity but those shown at none.
function countsIn(counts: SecuritySeverityCounts, shown: ReadonlySet<SecuritySeverity>): SecuritySeverityCounts {
  return {
    critical: shown.has('critical') ? counts.critical : 0,
    high: shown.has('high') ? counts.high : 0,
    medium: shown.has('medium') ? counts.medium : 0,
    low: shown.has('low') ? counts.low : 0,
  }
}

// FilteredSecurity is a list as the filter shows it: its sections, each card with only its
// rows (or a repository's, its fixes) that match, sections left empty dropped, and how many
// cards match, each card once however many of its repositories show it, as the list's own
// count counts them, so the Repo and Org orders never say "16 of 11".
export interface FilteredSecurity {
  sections: SecuritySection[]
  matches: number
}

// PackageNarrower is a package as some of its card's rows show it: lib/securityPackage's
// narrowPackage, which the tab hands filterSecurity, so the toolbar, which counts the cards a
// filter keeps, never loads it.
export type PackageNarrower = (pkg: SecurityCard['package'], rows: readonly SecurityRow[]) => SecurityCard['package']

// keepPackage leaves a narrowed card's package as it was, for a caller that only counts.
const keepPackage: PackageNarrower = (pkg) => pkg

// stateIn is a narrowed row's state, what sets it, and the rest of what applies, over the
// units it keeps: its own while one of them is in it, else the first of its other lines one of
// them is in, which its lines then leave out.
function stateIn(row: SecurityRow, units: readonly RowUnit[]): Pick<SecurityRow, 'state' | 'context' | 'lines'> {
  const context = units.some((u) => u.state === row.state)
    ? undefined
    : row.lines.find((c) => units.some((u) => u.state === c.state))

  return context === undefined
    ? { state: row.state, context: row.context, lines: row.lines }
    : { state: context.state, context, lines: row.lines.filter((c) => c !== context) }
}

// rowIn is row of card with only its fix units whose words (over hay, what the card says)
// and unit filters match, each with only its alerts of the severities shown, unitIn's rule;
// the row itself while it keeps every unit whole, or null when it keeps none: a unit the
// clones alone raise, with no alert, among severities asked for.
function rowIn(card: SecurityCard, row: SecurityRow, parts: QueryParts, hay: string): SecurityRow | null {
  const { terms, unitFilters, shown } = parts
  const units = unitsOf(row)
  const alerts = unitAlertsOf(row)
  const hays = terms.length === 0 ? null : unitHaysOf(card, row)
  const head = terms.length === 0 ? '' : `${hay}\n${rowHay(row)}\n`
  const kept: RowUnit[] = []
  const keptAlerts: SecurityAlert[] = []

  units.forEach((u, i) => {
    const own = alerts[i] ?? []

    if (
      (hays !== null && !matchesTerms(terms, `${head}${hays[i] ?? ''}`)) ||
      !unitFilters.every((f) => matchesFilter(f, rowUnitValues(card, u, own, f.key), known))
    ) {
      return
    }

    if (shown === null) {
      kept.push(u)
      keptAlerts.push(...own)

      return
    }

    const n = countIn(u.counts, shown)

    if (n === 0) {
      return
    }

    if (n === own.length && own.every((a) => shown.has(a.severity))) {
      kept.push(u)
      keptAlerts.push(...own)

      return
    }

    const counts = countsIn(u.counts, shown)

    kept.push({ ...u, counts, severity: worstOf(counts) ?? u.severity })
    keptAlerts.push(...own.filter((a) => shown.has(a.severity)))
  })

  if (kept.length === 0) {
    return null
  }

  if (kept.length === units.length && kept.every((u, i) => u === units[i])) {
    return row
  }

  const numbers = new Set(keptAlerts.map((a) => a.number))

  return {
    ...row,
    ...stateIn(row, kept),
    units: kept,
    alerts: row.alerts.filter((a) => numbers.has(a.number)),
    severity: severityOrder.find((s) => kept.some((u) => u.severity === s)) ?? row.severity,
  }
}

// matchCard is card as a query shows it, with only its rows its row filters keep, each with
// only its fix units its words and unit filters keep, each with only its alerts of the
// severities asked for (rowIn), its package narrowed by narrow, or null when it doesn't
// match.
function matchCard(card: SecurityCard, query: Query, narrow: PackageNarrower = keepPackage): SecurityCard | null {
  const parts = partsOf(query)

  if (!parts.cardFilters.every((f) => matchesFilter(f, cardValues(card, f.key), known))) {
    return null
  }

  if (
    parts.terms.length === 0 &&
    parts.rowFilters.length === 0 &&
    parts.unitFilters.length === 0 &&
    parts.shown === null
  ) {
    return card
  }

  const hay = parts.terms.length === 0 ? '' : cardHay(card)
  const rows = card.rows.flatMap((r) => {
    if (!parts.rowFilters.every((f) => matchesFilter(f, rowValues(r), known))) {
      return []
    }

    const kept = rowIn(card, r, parts, hay)

    return kept === null ? [] : [kept]
  })

  if (rows.length === 0) {
    return null
  }

  return rows.length === card.rows.length && rows.every((r, i) => r === card.rows[i])
    ? card
    : narrowed(card, rows, narrow)
}

// narrowed is card with only rows, its counts and worst severity recounted over them and its
// package narrowed to them by narrow (narrowPackage, as Go narrows the repository order's
// card), so its title's bump and its line say what it shows.
function narrowed(card: SecurityCard, rows: SecurityRow[], narrow: PackageNarrower): SecurityCard {
  return {
    ...card,
    package: narrow(card.package, rows),
    rows,
    states: countStates(rows),
    repos: rows.length,
    alerts: rows.reduce((n, r) => n + r.alerts.length, 0),
    severity: severityOrder.find((s) => rows.some((r) => r.severity === s)) ?? card.severity,
  }
}

// filterSecurity narrows sections of cards by fix by src, each card's package by narrow (the
// tab's narrowPackage; left as it was for a caller that only counts), or is null for a query
// that filters nothing.
export function filterSecurity(
  sections: readonly SecuritySection[],
  src: string,
  narrow: PackageNarrower = keepPackage,
): FilteredSecurity | null {
  return cardsBy(sections, parseQuery(src, securitySpec), narrow)
}

// cardsBy is filterSecurity by a parsed query.
function cardsBy(sections: readonly SecuritySection[], query: Query, narrow: PackageNarrower): FilteredSecurity | null {
  if (isEmpty(query)) {
    return null
  }

  const matched = new Set<string>()
  const out: SecuritySection[] = []

  for (const section of sections) {
    const cards = section.cards.map((c) => matchCard(c, query, narrow)).filter((c): c is SecurityCard => c !== null)

    for (const c of cards) {
      matched.add(c.key)
    }

    if (cards.length > 0) {
      out.push({ ...section, cards })
    }
  }

  return { sections: out, matches: matched.size }
}

// repoHay folds a repository's name, which every one of its fixes' words match too.
const repoHay = weakCache((card: SecurityRepoCard): string => haystack([`${card.owner}/${card.name}`]))

// unitHay folds a fix's names and IDs into the text its words match, with its repository's
// name: its label, its package and ecosystem, its manifests, its advisories by GHSA and CVE
// ID, its rule and the rule's name and tool, its secret's type, and where it is. Never an
// advisory's summary or an alert's message, which a fix doesn't carry. Each fix is folded
// once.
const unitHay = weakCache((unit: SecurityUnit): string =>
  haystack([
    ...unit.ids,
    unit.label,
    unit.package,
    unit.ecosystem,
    unit.manifest,
    ...unit.manifests,
    unit.tool,
    unit.rule,
    unit.ruleName,
    unit.secretType,
    unit.secretTypeName,
    unit.where?.path ?? '',
  ]),
)

// unitValues are a fix's values for a key, as a card's by fix and its rows' units' are
// (cardValues, rowUnitValues): its kind, its alerts' severities, its dependency's scope, its
// package (or rule, or secret's type), its state, and is: secret, dev, or todo.
function unitValues(unit: SecurityUnit, key: string): string[] {
  switch (key) {
    case 'kind':
      return [unit.kind]
    case 'severity':
      return severityOrder.filter((s) => unit.counts[s] > 0)
    case 'scope':
      return [unit.scope === '' ? 'unknown' : unit.scope]
    case 'package':
      return [unit.package, unit.rule, unit.secretType].filter((v) => v !== '')
    case 'state':
      return [unit.state]
    case 'is':
      return [
        unit.kind === 'secret-scanning' ? 'secret' : '',
        unit.scope === 'development' ? 'dev' : '',
        asks(unit.state) ? 'todo' : '',
      ].filter((v) => v !== '')
    default:
      return []
  }
}

// unitIn is unit counting only its alerts of the severities shown, how many more it holds
// said apart (notInView), unit itself while it holds no other, or null when it holds none:
// a fix the clones alone raise, with no alert, among those.
function unitIn(unit: SecurityUnit, shown: ReadonlySet<SecuritySeverity>): ShownUnit | null {
  const n = countIn(unit.counts, shown)

  if (n === 0) {
    return null
  }

  if (n === unit.alertCount) {
    return unit
  }

  const counts = countsIn(unit.counts, shown)

  return { ...unit, counts, alertCount: n, severity: worstOf(counts) ?? unit.severity, notInView: unit.alertCount - n }
}

// matchRepo is a repository's card as a query shows it, with only its fixes that match, or
// null when none does: its name answers repo:, and each fix the rest, its words with its
// repository's name, each severity alert by alert (unitIn).
function matchRepo(card: SecurityRepoCard, query: Query): ShownRepoCard | null {
  const repoFilters = query.filters.filter((f) => f.key === 'repo')
  const unitFilters = query.filters.filter((f) => f.key !== 'repo' && f.key !== 'severity')
  const shown = shownSeverities(query)
  const name = [fold(`${card.owner}/${card.name}`), fold(card.name)]

  if (!repoFilters.every((f) => matchesFilter(f, name, known))) {
    return null
  }

  if (query.terms.length === 0 && unitFilters.length === 0 && shown === null) {
    return card
  }

  const hay = repoHay(card)
  const units = card.units.flatMap((u) => {
    if (
      !matchesTerms(query.terms, `${hay}\n${unitHay(u)}`) ||
      !unitFilters.every((f) => matchesFilter(f, unitValues(u, f.key), known))
    ) {
      return []
    }

    const kept = shown === null ? u : unitIn(u, shown)

    return kept === null ? [] : [kept]
  })

  if (units.length === 0) {
    return null
  }

  return units.length === card.units.length && units.every((u, i) => u === card.units[i])
    ? card
    : narrowedRepo(card, units)
}

// agentOn reports a unit's state an agent or a routine is working in (Go's RowFixing, an
// agent on its pull request, and Autopilot).
function agentOn(state: SecurityUnit['state']): boolean {
  return state === 'fixing' || state === 'session' || state === 'routine'
}

// edgeIn is whose move a repository's card is over the units it shows, as Go sets its edge
// over them all (repoEdge): none while set aside; an agent's while one works on a unit, else
// the user's while one asks, else someone else's.
function edgeIn(card: SecurityRepoCard, units: readonly SecurityUnit[]): SecurityRepoCard['edge'] {
  if (card.edge === 'none') {
    return 'none'
  }

  if (units.some((u) => agentOn(u.state))) {
    return 'agent'
  }

  return units.some((u) => asks(u.state)) ? 'yours' : 'waiting'
}

// pullsIn are the pull requests of a repository's card open about the units it shows, in
// Go's order: each of its own its units' contexts name.
function pullsIn(card: SecurityRepoCard, units: readonly SecurityUnit[]): number[] {
  return card.pulls.filter((n) => units.some((u) => [u.context, ...u.partly].some((c) => c.pull?.number === n)))
}

// narrowedRepo is card with only units, its alerts counted again over them, by severity and
// by kind, the fixes to do and at work, their oldest alert's time, whose move it is, and the
// pull requests open about them, so its story, its edge, and Open #88 say what it shows.
function narrowedRepo(card: SecurityRepoCard, units: ShownUnit[]): ShownRepoCard {
  const counts = { critical: 0, high: 0, medium: 0, low: 0 }
  const kinds = { dependabot: 0, codeScanning: 0, secretScanning: 0 }

  for (const u of units) {
    for (const s of severityOrder) {
      counts[s] += u.counts[s]
    }

    kinds[u.kind === 'dependabot' ? 'dependabot' : u.kind === 'code-scanning' ? 'codeScanning' : 'secretScanning'] +=
      u.alertCount
  }

  return {
    ...card,
    units,
    counts,
    kinds,
    alerts: units.reduce((n, u) => n + u.alertCount, 0),
    severity: worstOf(counts) ?? card.severity,
    toDo: units.filter((u) => asks(u.state)).length,
    fixing: units.filter((u) => u.state === 'fixing').length,
    edge: edgeIn(card, units),
    pulls: pullsIn(card, units),
    oldestAt:
      units
        .map((u) => u.oldestAt)
        .filter((t) => t !== '')
        .sort()[0] ?? '',
  }
}

// filterRepos narrows sections of repositories' cards by src (matchRepo), or is null for a
// query that filters nothing.
export function filterRepos(sections: readonly SecuritySection[], src: string): FilteredSecurity | null {
  return reposBy(sections, parseQuery(src, securitySpec))
}

// reposBy is filterRepos by a parsed query.
function reposBy(sections: readonly SecuritySection[], query: Query): FilteredSecurity | null {
  if (isEmpty(query)) {
    return null
  }

  const out: SecuritySection[] = []
  let matches = 0

  for (const section of sections) {
    const repos = section.repos.map((r) => matchRepo(r, query)).filter((r): r is ShownRepoCard => r !== null)

    matches += repos.length

    if (repos.length > 0) {
      out.push({ ...section, repos })
    }
  }

  return { sections: out, matches }
}

// filterView narrows a view's list by src in the view's lens (filterRepos, or filterSecurity
// with narrow), or is null for a query that filters nothing.
export function filterView(
  view: SecurityView,
  tab: SecurityTab,
  src: string,
  narrow: PackageNarrower = keepPackage,
): FilteredSecurity | null {
  return filterViewBy(view, tab, parseQuery(src, securitySpec), narrow)
}

// filterViewBy is filterView by a parsed query, as the posture strip counts a view under a
// query with some of its filters left out.
export function filterViewBy(
  view: SecurityView,
  tab: SecurityTab,
  query: Query,
  narrow: PackageNarrower = keepPackage,
): FilteredSecurity | null {
  const sections = sectionsOf(view, tab)

  return view.lens === 'repo' ? reposBy(sections, query) : cardsBy(sections, query, narrow)
}

// facets are what the field offers on an empty query, those no card has left out.
const facets: readonly Facet[] = [
  { label: 'To do', key: 'is', value: 'todo' },
  { label: 'Leaked secrets', key: 'is', value: 'secret', optional: true },
  { label: 'Development only', key: 'is', value: 'dev', optional: true },
  { label: 'Critical', key: 'severity', value: 'critical', optional: true },
  { label: 'High', key: 'severity', value: 'high', optional: true },
  { label: 'Kind', key: 'kind', noun: ['kind', 'kinds'] },
  { label: 'Repository', key: 'repo', noun: ['repo', 'repos'] },
  { label: 'Package or rule', key: 'package', noun: ['package', 'packages'] },
  { label: 'State', key: 'state', noun: ['state', 'states'] },
  { label: 'Scope', key: 'scope', noun: ['scope', 'scopes'], optional: true },
]

// nouns name each key's values, for the suggestions list.
const nouns: Readonly<Record<string, string>> = {
  kind: 'Kinds',
  severity: 'Severities',
  scope: 'Scopes',
  repo: 'Repositories',
  package: 'Packages and rules',
  state: 'States',
  is: 'Filters',
}

// valuesOf lists a card's values for a key, as they read: its own, its rows', its rows' fix
// units', or its alerts' severities.
function valuesOf(card: SecurityCard, key: string): string[] {
  if (key === 'repo') {
    return card.rows.map(repoName)
  }

  if (key === 'severity') {
    return severityOrder.filter((s) => card.rows.some((r) => r.alerts.some((a) => a.severity === s)))
  }

  if (unitKeys.has(key)) {
    return card.rows.flatMap((r) => {
      const alerts = unitAlertsOf(r)

      return unitsOf(r).flatMap((u, i) => rowUnitValues(card, u, alerts[i] ?? [], key))
    })
  }

  return cardValues(card, key)
}

// securitySuggestions offers what fits where the caret is in src, among cards by fix.
export function securitySuggestions(cards: readonly SecurityCard[], src: string, caret: number): Suggestions {
  return suggest(src, caret, {
    spec: securitySpec,
    items: cards,
    matches: (card, query) => matchCard(card, query) !== null,
    values: valuesOf,
    facets,
    hint: securityHint,
    nouns,
  })
}

// repoValuesOf lists a repository's card's values for a key, as they read: its name, or
// its fixes'.
function repoValuesOf(card: SecurityRepoCard, key: string): string[] {
  return key === 'repo' ? [`${card.owner}/${card.name}`] : card.units.flatMap((u) => unitValues(u, key))
}

// repoSuggestions offers what fits where the caret is in src, among repositories' cards.
export function repoSuggestions(cards: readonly SecurityRepoCard[], src: string, caret: number): Suggestions {
  return suggest(src, caret, {
    spec: securitySpec,
    items: cards,
    matches: (card, query) => matchRepo(card, query) !== null,
    values: repoValuesOf,
    facets,
    hint: repoHint,
    nouns,
  })
}

// suggestView offers what fits where the caret is in src, among a view's list in its lens.
export function suggestView(view: SecurityView, tab: SecurityTab, src: string, caret: number): Suggestions {
  return view.lens === 'repo'
    ? repoSuggestions(repoCardsOf(sectionsOf(view, tab)), src, caret)
    : securitySuggestions(listOf(view, tab), src, caret)
}

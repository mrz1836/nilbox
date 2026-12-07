// Filtering the Security tab with the toolbar's search field (see lib/query): which cards a
// query keeps in either lens, and which of their rows or fixes, and what the field suggests
// while it is typed. It narrows the sections as Go ordered them and never reorders them,
// reading only what the view holds, so it asks nothing of Go or GitHub, and the tab's badge
// counts the same whatever it keeps. Only the tab, and the toolbar once the window has
// painted, load it, never the first paint.
//
// Severity is matched alert by alert: a card by fix keeps its rows that hold an alert of a
// severity asked for, each with only those alerts, and a repository's card keeps its fixes
// that clear one, each counting only those ("4 more not in view"); a card's counts are summed
// over what it keeps. So the alerts the cards show sum to the same in either lens, and to
// what the view counts of them (its posture's, and its rows' severities), whatever the
// filter.

import type {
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
} from './query'
import { asks, countStates, listOf, repoName, sectionsOf, securitySpec, type SecurityTab } from './security'
import { repoCardsOf, severityOrder, worstOf, type ShownRepoCard, type ShownUnit } from './securityRepo'

// securityHint says what words match, at the foot of the field's suggestions, in either lens.
export const securityHint = 'Matches packages, rules, secrets, GHSA and CVE IDs, repos, and manifests · -word excludes'

// rowKeys are the keys a row answers for itself, so a card keeps only its rows that match
// them; the rest are the card's own, but severity, which an alert answers (shownSeverities).
const rowKeys: ReadonlySet<string> = new Set(['repo', 'state', 'scope'])

// isRowValue are the is: values a row answers for itself.
const isRowValue: ReadonlySet<string> = new Set(['todo'])

// Words match row by row, each row's alerts over what the card says of itself and what the
// row says of its own: its repository, its alerts' advisories by ID and their manifests, a
// secret's place, and what a clone requires. A repository's fix carries the same of its own
// (UnitSummary's IDs), so a word keeps the same alerts in either lens. An advisory's summary,
// an alert's message, and a rule's places are a card's detail, which a fix doesn't carry,
// and no word finds.

// cardHay folds what a card by fix says of itself, which each of its rows' words match
// too: its title, its package and ecosystem, its rule's tool, ID, and name, and its secret's
// type. Each card is folded once.
const cardHay = weakCache((card: SecurityCard): string =>
  haystack([
    card.title,
    card.package?.name ?? '',
    card.package?.ecosystem ?? '',
    card.rule?.tool ?? '',
    card.rule?.id ?? '',
    card.rule?.name ?? '',
    card.secret?.type ?? '',
    card.secret?.typeName ?? '',
  ]),
)

// rowHays are each row's own words, folded once (rowHay).
const rowHays = new WeakMap<SecurityRow, string>()

// rowHay folds what a row of card says of its own: its repository; its Dependabot alerts'
// advisories, by GHSA and CVE ID, and manifests; a secret's place; and the advisories its
// clone alone raises, and what the clone requires of them.
function rowHay(card: SecurityCard, row: SecurityRow): string {
  const kept = rowHays.get(row)

  if (kept !== undefined) {
    return kept
  }

  const cves = (ghsa: string) => card.package?.advisories.find((a) => a.ghsa === ghsa)?.cves ?? []
  const clones = [row.blast, row.raised].flatMap((b) => (b === null ? [] : [b]))
  const hay = haystack([
    repoName(row),
    ...row.alerts.flatMap((a) =>
      card.kind === 'dependabot'
        ? [a.ghsa, ...cves(a.ghsa), a.manifestPath]
        : card.kind === 'secret-scanning'
          ? [a.location?.path ?? '']
          : [],
    ),
    ...clones.flatMap((b) => [...b.advisories, ...b.requires.flatMap((q) => [q.manifestPath, q.module])]),
  ])

  rowHays.set(row, hay)

  return hay
}

// rowValues are a row's values for one of rowKeys, folded.
function rowValues(row: SecurityRow, key: string): string[] {
  switch (key) {
    case 'repo':
      return [fold(repoName(row)), fold(row.name)]
    case 'state':
      return [row.state]
    case 'scope':
      return row.alerts.map((a) => (a.scope === '' ? 'unknown' : a.scope))
    case 'is':
      return asks(row.state) ? ['todo'] : []
    default:
      return []
  }
}

// cardValues are a card's own values for a key, as the field offers them.
function cardValues(card: SecurityCard, key: string): string[] {
  switch (key) {
    case 'kind':
      return [card.kind]
    case 'severity':
      return severityOrder.filter((s) => card.rows.some((r) => r.severities[s] > 0))
    case 'package':
      return [card.package?.name ?? '', card.rule?.id ?? '', card.secret?.type ?? ''].filter((v) => v !== '')
    case 'is':
      return [card.kind === 'secret-scanning' ? 'secret' : '', card.developmentOnly ? 'dev' : ''].filter(
        (v) => v !== '',
      )
    default:
      return []
  }
}

// rowFilters are a query's filters a row answers for itself, and cardFilters the rest but
// severity, which an alert answers; an is: filter splits by its values.
function splitFilters(query: Query): { rowFilters: Filter[]; cardFilters: Filter[] } {
  const rowFilters: Filter[] = []
  const cardFilters: Filter[] = []

  for (const f of query.filters) {
    if (f.key === 'severity') {
      continue
    }

    if (rowKeys.has(f.key) || (f.key === 'is' && f.values.every((v) => isRowValue.has(v)))) {
      rowFilters.push(f)
    } else {
      cardFilters.push(f)
    }
  }

  return { rowFilters, cardFilters }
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

// rowIn is row with only its alerts of the severities shown, row itself while it holds no
// other, or null when it holds none of them: a row the clones alone raise, with no alert,
// among those.
function rowIn(row: SecurityRow, shown: ReadonlySet<SecuritySeverity>): SecurityRow | null {
  const n = countIn(row.severities, shown)

  if (n === 0) {
    return null
  }

  if (n === row.alerts.length) {
    return row
  }

  const severities = countsIn(row.severities, shown)

  return {
    ...row,
    alerts: row.alerts.filter((a) => shown.has(a.severity)),
    severities,
    severity: worstOf(severities) ?? row.severity,
  }
}

// matchCard is card as a query shows it, with only its rows its words and row filters keep,
// each with only its alerts of the severities asked for, its package narrowed by narrow, or
// null when it doesn't match.
function matchCard(card: SecurityCard, query: Query, narrow: PackageNarrower = keepPackage): SecurityCard | null {
  const { rowFilters, cardFilters } = splitFilters(query)
  const shown = shownSeverities(query)

  if (!cardFilters.every((f) => matchesFilter(f, cardValues(card, f.key), known))) {
    return null
  }

  if (query.terms.length === 0 && rowFilters.length === 0 && shown === null) {
    return card
  }

  const hay = cardHay(card)
  const rows = card.rows.flatMap((r) => {
    if (
      !matchesTerms(query.terms, `${hay}\n${rowHay(card, r)}`) ||
      !rowFilters.every((f) => matchesFilter(f, rowValues(r, f.key), known))
    ) {
      return []
    }

    const kept = shown === null ? r : rowIn(r, shown)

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
  const query = parseQuery(src, securitySpec)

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

// unitHay folds what a fix says into the text its words match, with its repository's name:
// its label, its package and ecosystem, its manifests, its advisories by GHSA and CVE ID,
// its rule and the rule's name and tool, its secret's type, and where it is: what a card by
// fix's row says of the same alerts (rowHay). Each fix is folded once.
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

// unitValues are a fix's values for a key, as a row's and a card's are by fix: its kind,
// its alerts' severities, its dependency's scope, its package (or rule, or secret's type),
// its state, and is: secret, dev, or todo.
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
  const query = parseQuery(src, securitySpec)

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
  const sections = sectionsOf(view, tab)

  return view.lens === 'repo' ? filterRepos(sections, src) : filterSecurity(sections, src, narrow)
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

// valuesOf lists a card's values for a key, as they read, its rows' and its own.
function valuesOf(card: SecurityCard, key: string): string[] {
  if (key === 'repo') {
    return card.rows.map(repoName)
  }

  if (rowKeys.has(key)) {
    return card.rows.flatMap((r) => rowValues(r, key))
  }

  return key === 'is'
    ? [...cardValues(card, key), ...card.rows.flatMap((r) => rowValues(r, key))]
    : cardValues(card, key)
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
    hint: securityHint,
    nouns,
  })
}

// suggestView offers what fits where the caret is in src, among a view's list in its lens.
export function suggestView(view: SecurityView, tab: SecurityTab, src: string, caret: number): Suggestions {
  return view.lens === 'repo'
    ? repoSuggestions(repoCardsOf(sectionsOf(view, tab)), src, caret)
    : securitySuggestions(listOf(view, tab), src, caret)
}

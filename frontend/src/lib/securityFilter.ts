// Filtering the Security tab with the toolbar's search field (see lib/query): which cards a
// query keeps, and which of their rows, and what the field suggests while it is typed. It
// narrows the sections as Go ordered them and never reorders them, reading only what the
// view holds, so it asks nothing of Go or GitHub, and the tab's badge counts the same
// whatever it keeps.

import type { SecurityCard, SecurityRow, SecuritySection } from '../platform'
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
  type QuerySpec,
  type Suggestions,
} from './query'
import { asks, countStates, repoName } from './security'

// securitySpec is what the tab's filter understands: the kind of alert, its severity, its
// dependency's scope, the repository, the package (or the rule), the row's state, and is:
// secret, todo, or dev. A card can be several of is:'s at once, so repeats must all match.
export const securitySpec: QuerySpec = {
  keys: ['kind', 'severity', 'scope', 'repo', 'package', 'state', 'is'],
  multi: ['is'],
}

// securityHint says what words match, at the foot of the field's suggestions.
export const securityHint = 'Matches titles, packages, rules, GHSA and CVE IDs, repos, and files · -word excludes'

// rowKeys are the keys a row answers for itself, so a card keeps only its rows that match
// them; the rest are the card's own.
const rowKeys: ReadonlySet<string> = new Set(['repo', 'state', 'scope'])

// isRowValue are the is: values a row answers for itself.
const isRowValue: ReadonlySet<string> = new Set(['todo'])

// cardHay folds what a card says into the text its words match: its title and what fixes
// it, the package and each of its advisories' GHSA and CVE IDs and summary, the rule, the
// secret's type, and each row's repository and alerts' places and messages, or what its
// clone requires. Each card is folded once.
const cardHay = weakCache((card: SecurityCard): string =>
  haystack([
    card.title,
    card.group,
    card.package?.name ?? '',
    ...(card.package?.advisories ?? []).flatMap((a) => [a.ghsa, a.summary, ...a.cves]),
    card.rule?.tool ?? '',
    card.rule?.id ?? '',
    card.rule?.name ?? '',
    card.secret?.type ?? '',
    card.secret?.typeName ?? '',
    ...card.rows.flatMap((r) => [
      repoName(r),
      ...r.alerts.flatMap((a) => [a.manifestPath, a.location?.path ?? '', a.message]),
      ...(r.blast?.requires ?? []).flatMap((q) => [q.manifestPath, q.module]),
    ]),
  ]),
)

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
      return [card.severity]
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

// rowFilters are a query's filters a row answers for itself, and cardFilters the rest; an
// is: filter splits by its values.
function splitFilters(query: Query): { rowFilters: Filter[]; cardFilters: Filter[] } {
  const rowFilters: Filter[] = []
  const cardFilters: Filter[] = []

  for (const f of query.filters) {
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

// FilteredSecurity is a list as the filter shows it: its sections, each card with only its
// rows that match, sections left empty dropped, and how many cards match, each card once
// however many of its repositories show it, as the list's own count counts them, so the
// Repo and Org orders never say "16 of 11".
export interface FilteredSecurity {
  sections: SecuritySection[]
  matches: number
}

// PackageNarrower is a package as some of its card's rows show it: lib/securityPackage's
// narrowPackage, which the tab hands filterSecurity, so the first paint, which counts the
// cards a filter keeps for the toolbar, never loads it.
export type PackageNarrower = (pkg: SecurityCard['package'], rows: readonly SecurityRow[]) => SecurityCard['package']

// keepPackage leaves a narrowed card's package as it was, for a caller that only counts.
const keepPackage: PackageNarrower = (pkg) => pkg

// matchCard is card as a query shows it, with only its rows the row filters keep, its package
// narrowed by narrow, or null when it doesn't match.
function matchCard(card: SecurityCard, query: Query, narrow: PackageNarrower = keepPackage): SecurityCard | null {
  const { rowFilters, cardFilters } = splitFilters(query)

  if (!matchesTerms(query.terms, cardHay(card))) {
    return null
  }

  if (!cardFilters.every((f) => matchesFilter(f, cardValues(card, f.key), known))) {
    return null
  }

  if (rowFilters.length === 0) {
    return card
  }

  const rows = card.rows.filter((r) => rowFilters.every((f) => matchesFilter(f, rowValues(r, f.key), known)))

  if (rows.length === 0) {
    return null
  }

  return rows.length === card.rows.length ? card : narrowed(card, rows, narrow)
}

// narrowed is card with only rows, its counts recounted over them and its package narrowed
// to them by narrow (narrowPackage, as Go narrows the repository order's card), so its
// title's bump and its line say what it shows.
function narrowed(card: SecurityCard, rows: SecurityRow[], narrow: PackageNarrower): SecurityCard {
  return {
    ...card,
    package: narrow(card.package, rows),
    rows,
    states: countStates(rows),
    repos: rows.length,
    alerts: rows.reduce((n, r) => n + r.alerts.length, 0),
  }
}

// filterSecurity narrows sections by src, each card's package by narrow (the tab's
// narrowPackage; left as it was for a caller that only counts), or is null for a query that
// filters nothing.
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

// securitySuggestions offers what fits where the caret is in src, among cards.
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

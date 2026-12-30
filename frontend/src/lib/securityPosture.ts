// The Security tab's posture strip (Labs): where the Open list's alerts stand as the
// toolbar's filter shows them, in either lens, and which of the strip's tiles and switches
// the filter has on. With no filter the numbers are Go's own (View.Posture); under one, they
// are counted again from the fix units the filter keeps (securityFilter), each as Go counted
// it: a repository's fixes (UnitSummary), or a card by fix's rows' units (Row.units), which
// the filter narrows alike, so both lenses say the same. Only the strip loads it, with the
// tab, never the first paint.

import type {
  SecurityAlertKind,
  SecurityCard,
  SecurityKindCounts,
  SecurityPosture,
  SecurityRowState,
  SecuritySeverity,
  SecuritySeverityCounts,
  SecurityView,
} from '../platform'
import { filterValues, isEmpty, parseQuery, type Query } from './query'
import { asks, sectionsOf } from './security'
import { securitySpec } from './securityTab'
import { filterViewBy, unitsOf } from './securityFilter'
import { severityOrder } from './securityRepo'

// StripPosture is the strip's posture: Go's shape, its tiles (Counts, Fixes) counted under
// every filter but severity, so a tile never reads none for being off, and secrets those of
// the critical tile's alerts that are leaked secrets; its kinds under every filter but kind;
// the rest under the whole filter.
export type StripPosture = SecurityPosture & { secrets: number }

// postureIn is where the Open list's alerts stand under src, the toolbar's filter. A part
// that no filter narrows is Go's own.
export function postureIn(view: SecurityView, src: string): StripPosture {
  const query = parseQuery(src, securitySpec)
  const under = (q: Query) => (isEmpty(q) ? view.posture : countPosture(view, q))
  const all = under(query)
  const without = (key: string) =>
    query.filters.some((f) => f.key === key)
      ? under({ ...query, filters: query.filters.filter((f) => f.key !== key) })
      : all
  const tiles = without('severity')

  return {
    ...all,
    counts: tiles.counts,
    fixes: tiles.fixes,
    secrets: tiles.kinds.secretScanning,
    kinds: without('kind').kinds,
  }
}

// noCounts counts nothing by severity.
function noCounts(): SecuritySeverityCounts {
  return { critical: 0, high: 0, medium: 0, low: 0 }
}

// kindKey is where KindCounts counts a kind.
function kindKey(kind: SecurityAlertKind): keyof SecurityKindCounts {
  return kind === 'dependabot' ? 'dependabot' : kind === 'code-scanning' ? 'codeScanning' : 'secretScanning'
}

// Oldest is an alert the strip may name as its oldest critical: when it was raised, and
// what names it.
type Oldest = NonNullable<SecurityPosture['oldestCritical']>

// Fix is one fix unit in view as the strip counts it, either lens's: its repository and
// kind, its alerts by severity, its state, the pull requests open about it, and when its
// oldest critical alert was raised, with what names it.
interface Fix {
  repo: string
  kind: SecurityAlertKind
  counts: SecuritySeverityCounts
  state: SecurityRowState
  pulls: readonly number[]
  oldestCriticalAt: string
  name: Omit<Oldest, 'at' | 'key'>
}

// older reports whether a was raised before b; of two raised at once, the one whose fix and
// repository come first, so both lenses name the same.
function older(a: Oldest, b: Oldest | null): boolean {
  if (b === null) {
    return true
  }

  const at = Date.parse(a.at)
  const bt = Date.parse(b.at)
  const named = (o: Oldest) => `${o.label}\n${o.owner}/${o.name}`

  return at !== bt ? at < bt : named(a) < named(b)
}

// unitLabel is what a card by fix's fix changes, as its unit's label says it: the package,
// the rule, or the secret's type.
function unitLabel(card: SecurityCard): string {
  return card.package?.name ?? card.rule?.id ?? (card.secret?.typeName || card.secret?.type || 'Secret')
}

// InView are the fix units a filter keeps in the Open list, the cards by fix they are on, and
// whether Go's oldest critical alert is among their alerts.
interface InView {
  fixes: Fix[]
  cards: ReadonlySet<string>
  knownShown: boolean
}

// fixesIn are the fix units the query keeps in the Open list of view, in its lens: each
// repository's card's fixes, or each card by fix's rows' units, each narrowed to its alerts
// of the severities asked for. Go's oldest critical alert is in view while its fix is, found
// by the fix's key by repository and by the alert's key by fix (its row lists the alerts its
// kept units clear).
function fixesIn(view: SecurityView, query: Query): InView {
  const sections = filterViewBy(view, 'open', query)?.sections ?? sectionsOf(view, 'open')
  const known = view.posture.oldestCritical
  const fixes: Fix[] = []
  const cards = new Set<string>()
  let knownShown = false

  if (view.lens === 'repo') {
    for (const card of sections.flatMap((s) => s.repos)) {
      for (const u of card.units) {
        fixes.push({
          repo: card.repoKey,
          kind: u.kind,
          counts: u.counts,
          state: u.state,
          pulls: u.pulls,
          oldestCriticalAt: u.oldestCriticalAt,
          name: { unit: u.key, label: u.label, owner: card.owner, name: card.name },
        })

        if (u.card !== '') {
          cards.add(u.card)
        }

        knownShown ||= known !== null && u.key === known.unit && u.counts.critical > 0
      }
    }

    return { fixes, cards, knownShown }
  }

  for (const card of sections.flatMap((s) => s.cards)) {
    cards.add(card.key)

    for (const row of card.rows) {
      for (const u of unitsOf(row)) {
        fixes.push({
          repo: row.repoKey,
          kind: card.kind,
          counts: u.counts,
          state: u.state,
          pulls: u.pulls,
          oldestCriticalAt: u.oldestCriticalAt,
          name: { unit: '', label: unitLabel(card), owner: row.owner, name: row.name },
        })
      }

      knownShown ||= known !== null && row.alerts.some((a) => a.key === known.key && a.severity === 'critical')
    }
  }

  return { fixes, cards, knownShown }
}

// countPosture counts the Open list's alerts the query keeps, in the view's lens, from the
// fix units it keeps (fixesIn): by severity and by kind, the units and those holding each
// severity, to do, being fixed, and the pull requests open about them, each once on its
// repository; the oldest critical alert, Go's while its fix is in view, else the oldest of the
// fixes' own oldest critical alerts (UnitSummary and RowUnit's oldestCriticalAt); and the
// repositories and cards by fix that hold them. With an empty query its sums are Go's
// posture.
export function countPosture(view: SecurityView, query: Query): SecurityPosture {
  const { fixes: inView, cards, knownShown } = fixesIn(view, query)
  const counts = noCounts()
  const fixes = noCounts()
  const kinds = { dependabot: 0, codeScanning: 0, secretScanning: 0 }
  const pulls = new Set<string>()
  const repos = new Set<string>()
  let toDo = 0
  let fixing = 0
  let oldest: Oldest | null = null

  for (const f of inView) {
    repos.add(f.repo)
    toDo += asks(f.state) ? 1 : 0
    fixing += f.state === 'fixing' ? 1 : 0

    for (const s of severityOrder) {
      counts[s] += f.counts[s]
      kinds[kindKey(f.kind)] += f.counts[s]
      fixes[s] += f.counts[s] > 0 ? 1 : 0
    }

    for (const n of f.pulls) {
      pulls.add(`${f.repo}#${String(n)}`)
    }

    const candidate = { at: f.oldestCriticalAt, key: '', ...f.name }

    if (f.counts.critical > 0 && f.oldestCriticalAt !== '' && older(candidate, oldest)) {
      oldest = candidate
    }
  }

  return {
    alerts: severityOrder.reduce((n, s) => n + counts[s], 0),
    counts,
    kinds,
    units: inView.length,
    fixes,
    toDo,
    fixing,
    pulls: pulls.size,
    oldestCritical: knownShown ? view.posture.oldestCritical : oldest,
    repos: repos.size,
    cards: cards.size,
  }
}

// StripFilters are the strip's tiles and switches the filter has on, read from its text, as
// pressing them writes it: each severity of severity:, each kind of kind:, and Runtime only,
// -is:dev.
export interface StripFilters {
  severities: ReadonlySet<SecuritySeverity>
  kinds: ReadonlySet<SecurityAlertKind>
  runtime: boolean
}

// kindOrder are the kinds of alert, as the strip's chips offer them.
export const kindOrder: readonly SecurityAlertKind[] = ['dependabot', 'code-scanning', 'secret-scanning']

// stripFilters reads which of the strip's tiles and switches src has on.
export function stripFilters(src: string): StripFilters {
  const severities = filterValues(src, 'severity', securitySpec)
  const kinds = filterValues(src, 'kind', securitySpec)

  return {
    severities: new Set(severityOrder.filter((s) => severities.includes(s))),
    kinds: new Set(kindOrder.filter((k) => kinds.includes(k))),
    runtime: filterValues(src, 'is', securitySpec, true).includes('dev'),
  }
}

// The Security tab's posture strip (Labs): where the Open list's alerts stand as the
// toolbar's filter shows them, in either lens, and which of the strip's tiles and switches
// the filter has on. With no filter the numbers are Go's own (View.Posture); under one, they
// are counted again from what the filter keeps (securityFilter), each from what Go counted
// of it: a repository's fixes (UnitSummary), or a card by fix's rows (Row.Severities,
// Row.Units), so both lenses say the same. Only the strip loads it, with the tab, never the
// first paint.

import type {
  SecurityAlertKind,
  SecurityCard,
  SecurityKindCounts,
  SecurityPosture,
  SecurityPull,
  SecurityRow,
  SecurityRowState,
  SecuritySeverity,
  SecuritySeverityCounts,
  SecurityView,
} from '../platform'
import { filterValues, isEmpty, parseQuery, type Query } from './query'
import { asks, sectionsOf, securitySpec } from './security'
import { filterViewBy } from './securityFilter'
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

// RowFix is a fix unit of a card by fix's row, as the strip counts it: whether it holds an
// alert of each severity, its state, and the pull request about it.
interface RowFix {
  holds: (severity: SecuritySeverity) => boolean
  state: SecurityRowState
  pull: SecurityPull | null
}

// rowFixes are the fix units of a card by fix's row in view. A row says how many it makes
// (Row.Units) but its own state alone, so one of more than one unit is counted as that many,
// fewer as a severity filter leaves it fewer alerts, its first in the row's state and its
// pull request and the rest to do, the nth holding a severity while the row holds n alerts
// of it. A row of one unit, as most are, is that unit exactly. (Until each row says each of
// its units' own counts and state.)
function rowFixes(row: SecurityRow): RowFix[] {
  const most = Math.max(...severityOrder.map((s) => row.severities[s]))
  const n = row.alerts.length === 0 ? row.units : Math.min(row.units, most)

  return Array.from({ length: n }, (_, i) => ({
    holds: (s) => row.severities[s] > i,
    state: i === 0 ? row.state : 'todo',
    pull: i === 0 ? row.context.pull : null,
  }))
}

// Oldest is an alert the strip may name as its oldest critical: when it was raised, and
// what names it.
type Oldest = NonNullable<SecurityPosture['oldestCritical']>

// older reports whether a was raised before b, the lower key first of two raised at once,
// as Go orders them.
function older(a: Oldest, b: Oldest | null): boolean {
  if (b === null) {
    return true
  }

  const at = Date.parse(a.at)
  const bt = Date.parse(b.at)

  return at !== bt ? at < bt : a.key < b.key
}

// unitLabel is what a card by fix's fix changes, as its unit's label says it: the package,
// the rule, or the secret's type.
function unitLabel(card: SecurityCard): string {
  return card.package?.name ?? card.rule?.id ?? (card.secret?.typeName || card.secret?.type || 'Secret')
}

// countPosture counts the Open list's alerts the query keeps, in the view's lens: by
// severity and by kind, the fix units that clear them and those of each severity, to do,
// being fixed, and the pull requests open about them, each once; the oldest critical alert;
// and the repositories and cards by fix that hold them. With an empty query its sums are
// Go's posture.
export function countPosture(view: SecurityView, query: Query): SecurityPosture {
  const sections = filterViewBy(view, 'open', query)?.sections ?? sectionsOf(view, 'open')
  const counts = noCounts()
  const fixes = noCounts()
  const kinds = { dependabot: 0, codeScanning: 0, secretScanning: 0 }
  const pulls = new Set<string>()
  const repos = new Set<string>()
  const cards = new Set<string>()
  let units = 0
  let toDo = 0
  let fixing = 0
  let oldest: Oldest | null = null

  const addAlerts = (kind: SecurityAlertKind, by: SecuritySeverityCounts) => {
    for (const s of severityOrder) {
      counts[s] += by[s]
      kinds[kindKey(kind)] += by[s]
    }
  }
  const addFix = (repo: string, holds: RowFix['holds'], state: SecurityRowState, pull: SecurityPull | null) => {
    units += 1
    toDo += asks(state) ? 1 : 0
    fixing += state === 'fixing' ? 1 : 0

    for (const s of severityOrder) {
      fixes[s] += holds(s) ? 1 : 0
    }

    if (pull?.state === 'open') {
      pulls.add(`${repo}#${String(pull.number)}`)
    }
  }
  const consider = (candidate: Oldest) => {
    if (older(candidate, oldest)) {
      oldest = candidate
    }
  }

  if (view.lens === 'repo') {
    const known = view.posture.oldestCritical
    let knownShown = false

    for (const card of sections.flatMap((s) => s.repos)) {
      repos.add(card.repoKey)

      for (const u of card.units) {
        addAlerts(u.kind, u.counts)
        addFix(card.repoKey, (s) => u.counts[s] > 0, u.state, u.context.pull)

        if (u.card !== '') {
          cards.add(u.card)
        }

        if (u.counts.critical > 0) {
          const where = { label: u.label, owner: card.owner, name: card.name }

          knownShown ||=
            known !== null && known.label === where.label && known.owner === where.owner && known.name === where.name
          consider({ at: u.oldestAt, key: u.key, ...where })
        }
      }
    }

    // A unit says when its oldest alert was raised, of any severity, so Go's oldest critical
    // stands while the filter keeps it.
    oldest = knownShown ? known : oldest
  } else {
    for (const card of sections.flatMap((s) => s.cards)) {
      cards.add(card.key)

      for (const row of card.rows) {
        repos.add(row.repoKey)
        addAlerts(card.kind, row.severities)

        for (const f of rowFixes(row)) {
          addFix(row.repoKey, f.holds, f.state, f.pull)
        }

        for (const a of row.alerts.filter((x) => x.severity === 'critical')) {
          consider({
            at: a.createdAt || a.firstSeenAt,
            key: a.key,
            label: unitLabel(card),
            owner: row.owner,
            name: row.name,
          })
        }
      }
    }
  }

  return {
    alerts: severityOrder.reduce((n, s) => n + counts[s], 0),
    counts,
    kinds,
    units,
    fixes,
    toDo,
    fixing,
    pulls: pulls.size,
    oldestCritical: oldest,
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

import { describe, expect, it } from 'vitest'

import type { SecurityAlert, SecurityCard, SecurityRow } from '../platform'
import {
  mixedPosture,
  mixedSecurityView as mixedView,
  repoLensOf,
  securityAlert,
  securityCard,
  securityRow,
  securityView,
} from '../test/fixtures'
import { addFilterValue, parseQuery } from './query'
import { securitySpec } from './security'
import { countPosture, postureIn, stripFilters, type StripPosture } from './securityPosture'
import { severityOrder } from './securityRepo'

// posture is where mixedView's open alerts stand, as Go counts them.
const posture = mixedPosture()

// alert is alert n on acme-org/example-repo, of a severity.
function alert(n: number, severity: SecurityAlert['severity']) {
  return securityAlert({ key: `x:acme-org/example-repo#${String(n)}`, number: n, severity })
}

// card is a card by fix whose counts are its rows', as Go counts them.
function card(overrides: Partial<SecurityCard> & Pick<SecurityCard, 'rows'>): SecurityCard {
  return securityCard({
    ...overrides,
    repos: overrides.rows.length,
    alerts: overrides.rows.reduce((n, r) => n + r.alerts.length, 0),
  })
}

// fixing is a row's state while a fix's session works on it.
const fixing: Partial<SecurityRow> = {
  state: 'fixing',
  context: { state: 'fixing', pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
}

// combinations are every set of severities, the empty one for none asked.
const combinations: readonly (readonly string[])[] = Array.from({ length: 16 }, (_, bits) =>
  severityOrder.filter((_s, i) => (bits & (1 << i)) !== 0),
)

// bases are filters besides severity: of a kind, a repository or all but it, the secrets,
// what development alone needs and all but it, a word, and what is to do.
const bases = [
  '',
  'kind:dependabot',
  'kind:code-scanning',
  'kind:secret-scanning',
  'repo:example-web',
  '-repo:example-web',
  'is:secret',
  'is:dev',
  '-is:dev',
  'lodash',
  'state:todo',
  'is:todo',
]

// named is a strip's posture without its oldest critical alert's key, which names the alert
// by fix and its fix by repository.
function named(p: StripPosture): unknown {
  return { ...p, oldestCritical: p.oldestCritical === null ? null : { ...p.oldestCritical, key: '' } }
}

describe('countPosture', () => {
  it('sums to Go’s posture with no filter, in either lens', () => {
    const byFix = mixedView()
    const empty = parseQuery('', securitySpec)

    expect(countPosture(byFix, empty)).toEqual(posture)
    expect(countPosture(repoLensOf(byFix), empty)).toEqual(posture)
  })

  it('counts a row of more than one fix as that many, its first in the row’s state', () => {
    const view = securityView({
      open: [
        card({ rows: [securityRow({ units: 2, ...fixing }, [alert(1, 'high'), alert(2, 'high'), alert(3, 'low')])] }),
      ],
    })

    expect(countPosture(view, parseQuery('', securitySpec))).toMatchObject({
      units: 2,
      fixing: 1,
      toDo: 1,
      fixes: { critical: 0, high: 2, medium: 0, low: 1 },
    })
    // A severity filter leaves it as many fixes as it leaves alerts of the most of one.
    expect(countPosture(view, parseQuery('severity:low', securitySpec))).toMatchObject({ units: 1, alerts: 1 })
  })
})

describe('countPosture’s oldest critical alert', () => {
  it('names it by its fix, the lower key first of two raised at once', () => {
    const at = '2026-05-01T09:00:00Z'
    const view = securityView({
      open: [
        card({
          key: 'code-scanning:CodeQL/go/xss',
          kind: 'code-scanning',
          package: null,
          rule: { tool: 'CodeQL', id: 'go/xss', name: 'Cross-site scripting', description: '' },
          rows: [
            securityRow({ name: 'example-b' }, [
              securityAlert({ key: 'x:acme-org/example-b#2', severity: 'critical', createdAt: at }),
            ]),
          ],
        }),
        card({
          key: 'secret-scanning:acme-org/example-a#1',
          kind: 'secret-scanning',
          package: null,
          secret: { type: 'example_token', typeName: '', generic: false, provider: '' },
          rows: [
            // GitHub gave it no time, so it counts from when the app first saw it.
            securityRow({ name: 'example-a' }, [
              securityAlert({ key: 'x:acme-org/example-a#1', severity: 'critical', createdAt: '', firstSeenAt: at }),
            ]),
          ],
        }),
      ],
    })

    expect(countPosture(view, parseQuery('', securitySpec)).oldestCritical).toEqual({
      at,
      key: 'x:acme-org/example-a#1',
      label: 'example_token',
      owner: 'acme-org',
      name: 'example-a',
    })
    expect(countPosture(view, parseQuery('kind:code-scanning', securitySpec)).oldestCritical).toMatchObject({
      label: 'go/xss',
      name: 'example-b',
    })
  })
})

describe('postureIn', () => {
  it('is Go’s posture with no filter', () => {
    const view = mixedView()

    expect(postureIn(view, '')).toEqual({ ...posture, secrets: 1 })
    expect(postureIn(view, '  ')).toEqual({ ...posture, secrets: 1 })
  })

  it('counts the tiles under every filter but severity, and the kinds under every filter but kind', () => {
    const view = mixedView()
    const got = postureIn(view, 'severity:critical kind:dependabot')

    // Pressed or not, each tile counts its severity's Dependabot alerts.
    expect(got.counts).toEqual({ critical: 1, high: 1, medium: 2, low: 1 })
    expect(got.fixes).toEqual({ critical: 1, high: 1, medium: 2, low: 1 })
    // The kinds count the critical alerts of every kind.
    expect(got.kinds).toEqual({ dependabot: 1, codeScanning: 0, secretScanning: 1 })
    // The rest counts what the whole filter shows: lodash's critical alert on example-api.
    expect(got).toMatchObject({ alerts: 1, units: 1, fixing: 1, pulls: 1, repos: 1, cards: 1, secrets: 0 })
    expect(got.oldestCritical).toEqual(posture.oldestCritical)
  })

  it('names the oldest critical alert the filter keeps, or none', () => {
    const view = mixedView()

    for (const shown of [view, repoLensOf(view)]) {
      expect(postureIn(shown, 'repo:example-web').oldestCritical).toMatchObject({
        at: '2026-06-01T09:00:00Z',
        label: 'Generic API key',
        name: 'example-web',
      })
      expect(postureIn(shown, 'severity:high,low').oldestCritical).toBeNull()
    }
  })

  it('counts the same in either lens, for every set of severities under each other filter', () => {
    const byFix = mixedView()
    const byRepo = repoLensOf(byFix)

    for (const base of bases) {
      for (const severities of combinations) {
        const src = [base, severities.length === 0 ? '' : `severity:${severities.join(',')}`].join(' ').trim()

        expect(named(postureIn(byRepo, src)), `by repository, ${src}`).toEqual(named(postureIn(byFix, src)))
      }
    }
  })

  it('keeps what is to do out once Runtime only joins -is:todo, in either lens', () => {
    // Runtime only writes -is:dev as a filter of its own, so the row's is: stays a row's.
    const src = addFilterValue('-is:todo', 'is', 'dev', securitySpec, true)

    expect(src).toBe('-is:todo -is:dev')

    for (const view of [mixedView(), repoLensOf(mixedView())]) {
      // lodash on example-api, being fixed, and the CodeQL rule, its pull request open.
      expect(postureIn(view, src), `in the ${view.lens} lens`).toMatchObject({
        alerts: 6,
        units: 2,
        toDo: 0,
        fixing: 1,
        pulls: 2,
      })
    }
  })

  it('counts the alerts of the severities asked for as the tiles count them', () => {
    const byFix = mixedView()

    for (const [src, severities] of [
      ['severity:critical,high', ['critical', 'high']],
      ['kind:code-scanning severity:low', ['low']],
      ['-is:dev severity:medium', ['medium']],
    ] as const) {
      const got = postureIn(byFix, src)

      expect(got.alerts, `alerts, ${src}`).toBe(severities.reduce((n, s) => n + got.counts[s], 0))
    }
  })
})

describe('stripFilters', () => {
  it.each([
    ['', [], [], false],
    ['severity:critical,high', ['critical', 'high'], [], false],
    ['Severity:HIGH lodash severity:low', ['high', 'low'], [], false],
    // A value being typed, an excluding filter, or one the strip has no tile for presses none.
    ['severity:crit -severity:low severity:none', [], [], false],
    ['kind:dependabot,secret-scanning', [], ['dependabot', 'secret-scanning'], false],
    ['-is:dev', [], [], true],
    ['-is:secret,dev', [], [], true],
    ['is:dev', [], [], false],
  ])('reads %j', (src, severities, kinds, runtime) => {
    const got = stripFilters(src)

    expect([...got.severities]).toEqual(severities)
    expect([...got.kinds]).toEqual(kinds)
    expect(got.runtime).toBe(runtime)
  })
})

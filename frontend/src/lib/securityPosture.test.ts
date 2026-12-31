import { describe, expect, it } from 'vitest'

import type { SecurityAlert, SecurityCard, SecurityRow, SecurityView } from '../platform'
import {
  mixedPosture,
  mixedSecurityView as mixedView,
  repoLensOf,
  securityAlert,
  securityCard,
  securityPackage,
  securityPosture,
  securityRow,
  securityView,
} from '../test/fixtures'
import { addFilterValue, parseQuery } from './query'
import { securitySpec } from './securityTab'
import { countPosture, postureIn, stripFilters, type StripPosture } from './securityPosture'
import { severityOrder } from './securityRepo'

// posture is where mixedView's open alerts stand, as Go counts them.
const posture = mixedPosture()

// alert is alert n on acme-org/repo, of a severity, raised on a day of 2026 ("05-01").
function alert(repo: string, n: number, severity: SecurityAlert['severity'], day = '05-20', more = {}) {
  return securityAlert({
    key: `x:acme-org/${repo}#${String(n)}`,
    number: n,
    severity,
    createdAt: `2026-${day}T09:00:00Z`,
    ...more,
  })
}

// card is a card by fix whose counts are its rows', as Go counts them.
function card(overrides: Partial<SecurityCard> & Pick<SecurityCard, 'rows'>): SecurityCard {
  return securityCard({
    ...overrides,
    repos: overrides.rows.length,
    alerts: overrides.rows.reduce((n, r) => n + r.alerts.length, 0),
  })
}

// unit is a row's fix unit of alerts, as Go lists it (Row.units), in state, with the pull
// requests open about it.
function unit(alerts: SecurityAlert[], state: SecurityRow['state'] = 'todo', pulls: number[] = []) {
  const counts = { critical: 0, high: 0, medium: 0, low: 0 }

  for (const a of alerts) {
    counts[a.severity] += 1
  }

  return {
    counts,
    severity: severityOrder.find((s) => counts[s] > 0) ?? 'low',
    state,
    dev: alerts.length > 0 && alerts.every((a) => a.scope === 'development'),
    pulls,
    alerts: alerts.map((a) => a.number),
    clones: [],
    oldestCriticalAt:
      alerts
        .filter((a) => a.severity === 'critical')
        .map((a) => a.createdAt)
        .sort()[0] ?? '',
    claimedBy: '',
    doneIn: '',
    releasedBy: '',
    reason: '',
  }
}

// lodash is lodash on example-api as two fix units, one per manifest: web/package.json's on a
// runtime dependency (critical, raised May 10, and high, older, to do) and
// tools/package.json's on a development one (critical, raised May 1, the view's oldest, and
// medium; being fixed, its pull request #88 open).
function lodash(): SecurityCard {
  const web = { manifestPath: 'web/package.json', scope: 'runtime' } as const
  const tools = { manifestPath: 'tools/package.json', scope: 'development' } as const
  const ofWeb = [alert('example-api', 1, 'critical', '05-10', web), alert('example-api', 2, 'high', '04-01', web)]
  const ofTools = [
    alert('example-api', 3, 'critical', '05-01', tools),
    alert('example-api', 4, 'medium', '05-02', tools),
  ]

  return card({
    key: 'dependabot:npm/lodash',
    title: 'lodash',
    severity: 'critical',
    package: securityPackage({ ecosystem: 'NPM', name: 'lodash', to: '4.17.21' }),
    rows: [
      securityRow(
        {
          name: 'example-api',
          severity: 'critical',
          units: [unit(ofWeb), unit(ofTools, 'fixing', [88])],
          lines: [
            {
              state: 'fixing',
              pull: null,
              session: null,
              routine: null,
              dependabotError: null,
              snoozedUntil: '',
            },
          ],
        },
        [...ofWeb, ...ofTools],
      ),
    ],
  })
}

// secret is a generic API key leaked on example-web, numbered n, raised on day, in state.
function secret(n: number, day: string, state: SecurityRow['state']): SecurityCard {
  const leaked = alert('example-web', n, 'critical', day, { manifestPath: '' })

  return card({
    key: `secret-scanning:acme-org/example-web#${String(n)}`,
    kind: 'secret-scanning',
    title: 'Generic API key',
    severity: 'critical',
    package: null,
    secret: { type: 'generic_api_key', typeName: 'Generic API key', generic: true, provider: '' },
    rows: [
      securityRow(
        {
          name: 'example-web',
          severity: 'critical',
          state,
          context: { state, pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
          units: [unit([leaked], state)],
        },
        [leaked],
      ),
    ],
  })
}

// twoFixView is a view by fix whose rows hold more than one fix unit, or fix units that share
// what names them: lodash on example-api in two manifests, and two generic API keys on
// example-web, the older being fixed; Go's oldest critical alert is lodash's in
// tools/package.json.
function twoFixView(): SecurityView {
  return securityView({
    open: [secret(8, '05-15', 'fixing'), secret(9, '06-01', 'todo'), lodash()],
    snoozed: [],
    dismissed: [],
    posture: securityPosture({
      oldestCritical: {
        at: '2026-05-01T09:00:00Z',
        key: 'x:acme-org/example-api#3',
        unit: 'dependabot:npm/lodash@acme-org/example-api#1',
        label: 'lodash',
        owner: 'acme-org',
        name: 'example-api',
      },
    }),
  })
}

// batchView is a view by fix after a batch on example-api ended, as Go sends it: lodash done
// in its session, Fixing until the batch resolves, and axios and vite given back, to do again,
// one with the agent's reason and one left unticked with none.
function batchView(): SecurityView {
  const task = 'sec-example-api-20261128'
  const web = { manifestPath: 'web/package.json', scope: 'runtime' } as const
  const dev = { manifestPath: 'web/package.json', scope: 'development' } as const
  const ofLodash = [alert('example-api', 1, 'critical', '05-10', web), alert('example-api', 2, 'high', '04-01', web)]
  const ofAxios = [alert('example-api', 5, 'medium', '05-12', web)]
  const ofVite = [alert('example-api', 6, 'low', '05-14', dev)]
  const did = (alerts: SecurityAlert[], state: SecurityRow['state'], more: object) => ({
    ...unit(alerts, state),
    ...more,
  })
  const context = (state: SecurityRow['state']) => ({
    state,
    pull: null,
    session: null,
    routine: null,
    dependabotError: null,
    snoozedUntil: '',
  })
  const bump = (
    name: string,
    severity: SecurityAlert['severity'],
    alerts: SecurityAlert[],
    u: SecurityRow['units'][0],
  ) =>
    card({
      key: `dependabot:npm/${name}`,
      title: name,
      severity,
      package: securityPackage({ ecosystem: 'NPM', name, to: '9.9.9' }),
      rows: [
        securityRow({ name: 'example-api', severity, state: u.state, context: context(u.state), units: [u] }, alerts),
      ],
    })

  return securityView({
    open: [
      bump('lodash', 'critical', ofLodash, did(ofLodash, 'fixing', { doneIn: task })),
      bump('axios', 'medium', ofAxios, did(ofAxios, 'todo', { releasedBy: task, reason: 'It drops an adapter.' })),
      bump(
        'vite',
        'low',
        ofVite,
        did(ofVite, 'todo', { releasedBy: task, reason: 'Left unticked, with no reason given.' }),
      ),
    ],
    snoozed: [],
    dismissed: [],
  })
}

// combinations are every set of severities, the empty one for none asked.
const combinations: readonly (readonly string[])[] = Array.from({ length: 16 }, (_, bits) =>
  severityOrder.filter((_s, i) => (bits & (1 << i)) !== 0),
)

// bases are filters besides severity: of a kind, a repository or all but it, the secrets,
// what development alone needs and all but it, a word, a fix's state, and what is to do.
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
  'state:fixing',
  'is:todo',
  '-is:todo -is:dev',
]

// named is a strip's posture without what names its oldest critical alert by lens alone: the
// alert's key, which a fix's own time lacks, and its unit's key by repository.
function named(p: StripPosture): unknown {
  return { ...p, oldestCritical: p.oldestCritical === null ? null : { ...p.oldestCritical, key: '', unit: '' } }
}

describe('countPosture', () => {
  it('sums to Go’s posture with no filter, in either lens', () => {
    const byFix = mixedView()
    const empty = parseQuery('', securitySpec)

    expect(countPosture(byFix, empty)).toEqual(posture)
    expect(countPosture(repoLensOf(byFix), empty)).toEqual(posture)
  })

  it('counts a row’s fixes from its units: their severities, states, and pull requests', () => {
    const view = twoFixView()

    for (const shown of [view, repoLensOf(view)]) {
      expect(countPosture(shown, parseQuery('', securitySpec)), `in the ${shown.lens} lens`).toMatchObject({
        alerts: 6,
        units: 4,
        fixing: 2,
        toDo: 2,
        pulls: 1,
        fixes: { critical: 4, high: 1, medium: 1, low: 0 },
      })
      // A severity filter keeps lodash's fixes that hold one, each with only those alerts.
      expect(countPosture(shown, parseQuery('severity:medium', securitySpec)), `in the ${shown.lens} lens`).toEqual(
        expect.objectContaining({ alerts: 1, units: 1, fixing: 1, toDo: 0, pulls: 1 }),
      )
    }
  })
})

describe('countPosture’s oldest critical alert', () => {
  it('is Go’s while its fix is in view, else the oldest fix’s own oldest critical alert, in either lens', () => {
    const view = twoFixView()

    for (const shown of [view, repoLensOf(view)]) {
      const oldest = (src: string) => countPosture(shown, parseQuery(src, securitySpec)).oldestCritical

      expect(oldest('lodash'), `in the ${shown.lens} lens`).toEqual(view.posture.oldestCritical)
      // lodash in web/package.json shares its label and repository with the unit Go names,
      // but is a fix of its own: its oldest critical alert, never its older high one.
      expect(oldest('-is:dev'), `in the ${shown.lens} lens`).toMatchObject({
        at: '2026-05-10T09:00:00Z',
        label: 'lodash',
        name: 'example-api',
      })
      // Two leaked secrets of one type on one repository: the one to do, not the older.
      expect(oldest('is:todo kind:secret-scanning'), `in the ${shown.lens} lens`).toMatchObject({
        at: '2026-06-01T09:00:00Z',
        label: 'Generic API key',
        name: 'example-web',
      })
      expect(oldest('kind:secret-scanning'), `in the ${shown.lens} lens`).toMatchObject({ at: '2026-05-15T09:00:00Z' })
      expect(oldest('severity:high,medium'), `in the ${shown.lens} lens`).toBeNull()
    }
  })

  it('names the first by fix and repository of two raised at once, a time GitHub gave none the app’s', () => {
    const at = '2026-05-01T09:00:00Z'
    const view = securityView({
      open: [
        card({
          key: 'code-scanning:CodeQL/go/xss',
          kind: 'code-scanning',
          title: 'go/xss',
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
          title: 'example_token',
          package: null,
          secret: { type: 'example_token', typeName: '', generic: false, provider: '' },
          rows: [
            securityRow({ name: 'example-a' }, [
              securityAlert({ key: 'x:acme-org/example-a#1', severity: 'critical', createdAt: '', firstSeenAt: at }),
            ]),
          ],
        }),
      ],
    })

    for (const shown of [view, repoLensOf(view)]) {
      expect(
        countPosture(shown, parseQuery('repo:example', securitySpec)).oldestCritical,
        `in the ${shown.lens} lens`,
      ).toMatchObject({
        at,
        name: 'example-a',
      })
      expect(
        countPosture(shown, parseQuery('kind:code-scanning', securitySpec)).oldestCritical,
        `in the ${shown.lens} lens`,
      ).toMatchObject({ label: 'go/xss', name: 'example-b' })
    }

    expect(countPosture(view, parseQuery('repo:example', securitySpec)).oldestCritical?.label).toBe('example_token')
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
    // Every number: the alerts by severity and kind, the fixes and those of each severity,
    // what is to do, being fixed, and the pull requests open, the oldest critical alert, and
    // the repositories and cards that hold them, on rows of one fix and of several.
    for (const byFix of [mixedView(), twoFixView(), batchView()]) {
      const byRepo = repoLensOf(byFix)

      for (const base of bases) {
        for (const severities of combinations) {
          const src = [base, severities.length === 0 ? '' : `severity:${severities.join(',')}`].join(' ').trim()

          expect(named(postureIn(byRepo, src)), `by repository, ${src}`).toEqual(named(postureIn(byFix, src)))
        }
      }
    }
  })

  it('counts what a batch did as Fixing and what it gave back as to do, in either lens', () => {
    const byFix = batchView()

    for (const shown of [byFix, repoLensOf(byFix)]) {
      expect(postureIn(shown, 'kind:dependabot'), `in the ${shown.lens} lens`).toMatchObject({
        units: 3,
        fixing: 1,
        toDo: 2,
      })
      expect(postureIn(shown, 'state:fixing'), `in the ${shown.lens} lens`).toMatchObject({
        units: 1,
        fixing: 1,
        toDo: 0,
      })
      expect(postureIn(shown, 'is:todo'), `in the ${shown.lens} lens`).toMatchObject({ units: 2, fixing: 0, toDo: 2 })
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

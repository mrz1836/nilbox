import { describe, expect, it } from 'vitest'

import type {
  SecurityAlert,
  SecurityCard,
  SecurityRepoCard,
  SecurityRow,
  SecuritySection,
  SecurityView,
} from '../platform'
import {
  blastRow,
  repoLensOf,
  rowUnitsOf,
  securityAlert,
  securityCard,
  securityPackage,
  securityPull,
  securityRepoCard,
  securityRow,
  securitySection,
  securityUnit,
  securityView,
  securityViewOf,
} from '../test/fixtures'
import { sectionsOf } from './security'
import {
  filterRepos,
  filterSecurity,
  filterView,
  repoSuggestions,
  securitySuggestions,
  suggestView,
} from './securityFilter'
import { narrowPackage } from './securityPackage'
import { severityOrder, unitWords, type ShownRepoCard } from './securityRepo'

// cards are a list's cards: a critical advisory on two repositories, one to do and one with
// Dependabot's pull request; a low development-only advisory; a code scanning rule; and a
// leaked secret.
function cards(): SecurityCard[] {
  return [
    securityCard({
      key: 'secret-scanning:acme-org/web#1',
      group: 'github_personal_access_token',
      kind: 'secret-scanning',
      title: 'GitHub Personal Access Token',
      severity: 'critical',
      secret: {
        type: 'github_personal_access_token',
        typeName: 'GitHub Personal Access Token',
        generic: false,
        provider: 'GitHub',
      },
      rows: [
        securityRow({ name: 'web', severity: 'critical' }, [
          securityAlert({ key: 'secret-scanning:acme-org/web#1', severity: 'critical', manifestPath: '' }),
        ]),
      ],
    }),
    securityCard({
      key: 'dependabot:go/golang.org/x/net',
      severity: 'critical',
      title: 'golang.org/x/net',
      package: securityPackage({
        advisories: [
          {
            ghsa: 'GHSA-net',
            cves: ['CVE-2026-40049'],
            severity: 'critical',
            summary: 'Excessive memory growth',
            url: '',
            patchedVersion: '0.31.0',
            alerts: 1,
          },
          {
            ghsa: 'GHSA-html',
            cves: ['CVE-2026-40050'],
            severity: 'medium',
            summary: 'A panic in the tokenizer',
            url: '',
            patchedVersion: '0.33.0',
            alerts: 1,
          },
        ],
      }),
      rows: [
        securityRow({ name: 'web', severity: 'critical' }, [
          securityAlert({ key: 'dependabot:acme-org/web#2', severity: 'critical', ghsa: 'GHSA-net' }),
        ]),
        securityRow(
          {
            name: 'api',
            state: 'dependabot-open',
            context: {
              state: 'dependabot-open',
              pull: null,
              session: null,
              routine: null,
              dependabotError: null,
              snoozedUntil: '',
            },
          },
          [securityAlert({ key: 'dependabot:acme-org/api#3', ghsa: 'GHSA-html' })],
        ),
      ],
    }),
    securityCard({
      key: 'dependabot:npm/example-dev',
      group: 'npm/example-dev',
      severity: 'low',
      developmentOnly: true,
      title: 'example-dev',
      package: securityPackage({
        ecosystem: 'NPM',
        name: 'example-dev',
        to: '1.0.1',
        advisories: [
          {
            ghsa: 'GHSA-dev',
            cves: [],
            severity: 'low',
            summary: 'A low one',
            url: '',
            patchedVersion: '1.0.1',
            alerts: 1,
          },
        ],
      }),
      rows: [
        securityRow({ owner: 'octo-user', name: 'tools' }, [
          securityAlert({ scope: 'development', ghsa: 'GHSA-dev', manifestPath: 'tools/package.json' }),
        ]),
      ],
    }),
    securityCard({
      key: 'code-scanning:CodeQL/go/clear-text-logging',
      group: 'CodeQL/go/clear-text-logging',
      kind: 'code-scanning',
      severity: 'high',
      title: 'Clear-text logging',
      rule: { tool: 'CodeQL', id: 'go/clear-text-logging', name: 'Clear-text logging', description: '' },
      rows: [
        securityRow({ name: 'api' }, [
          securityAlert({
            manifestPath: '',
            message: 'Logs the session token.',
            location: { path: 'internal/auth/log.go', startLine: 12, endLine: 12, commit: '' },
          }),
        ]),
      ],
    }),
  ]
}

// sections are cards in one section, as the Level order shows them.
function sections(): SecuritySection[] {
  return [securitySection({ heading: '', pinned: false, cards: cards() })]
}

// keys are the cards a filter keeps, each with the repositories of its rows it keeps.
function keys(src: string): string[] | null {
  const got = filterSecurity(sections(), src)

  return got?.sections.flatMap((s) => s.cards.map((c) => `${c.key} ${c.rows.map((r) => r.name).join(',')}`)) ?? null
}

describe('filterSecurity', () => {
  it('filters nothing on an empty query', () => {
    expect(filterSecurity(sections(), '  ')).toBeNull()
  })

  it('keeps the cards a key names, in the order they came', () => {
    expect(keys('kind:dependabot')).toEqual([
      'dependabot:go/golang.org/x/net web,api',
      'dependabot:npm/example-dev tools',
    ])
    expect(keys('kind:code')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    // Severity is each alert's own: the critical advisory's row alone, not api's high one.
    expect(keys('severity:critical')).toEqual([
      'secret-scanning:acme-org/web#1 web',
      'dependabot:go/golang.org/x/net web',
    ])
    expect(keys('package:golang.org/x/net')).toEqual(['dependabot:go/golang.org/x/net web,api'])
    expect(keys('package:go/clear-text-logging')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('is:secret')).toEqual(['secret-scanning:acme-org/web#1 web'])
    expect(keys('is:dev')).toEqual(['dependabot:npm/example-dev tools'])
    expect(keys('-is:secret severity:critical')).toEqual(['dependabot:go/golang.org/x/net web'])
  })

  it('matches severity alert by alert, a row keeping its alerts of it alone, the card counting them', () => {
    const alert = (name: string, number: number, severity: SecurityAlert['severity']) =>
      securityAlert({ key: `dependabot:acme-org/${name}#${String(number)}`, number, severity })
    const lodash = securityCard({
      key: 'dependabot:npm/lodash',
      title: 'lodash',
      severity: 'critical',
      rows: [
        securityRow({ name: 'web', severity: 'critical' }, [alert('web', 1, 'critical'), alert('web', 2, 'medium')]),
        securityRow({ name: 'api', severity: 'medium' }, [alert('api', 3, 'medium')]),
        blastRow({ name: 'billing' }),
      ],
    })
    const first = (query: string) =>
      filterSecurity([securitySection({ cards: [lodash] })], query)?.sections[0]?.cards[0]

    const critical = first('severity:critical')
    expect(
      critical?.rows.map((r) => [r.name, r.alerts.map((a) => a.number), r.units.map((u) => u.counts.critical)]),
    ).toEqual([['web', [1], [1]]])
    expect(critical?.alerts).toBe(1)

    const medium = first('severity:medium')
    expect(medium?.rows.map((r) => [r.name, r.alerts.map((a) => a.number), r.severity])).toEqual([
      ['web', [2], 'medium'],
      ['api', [3], 'medium'],
    ])
    expect(medium?.alerts).toBe(2)
    expect(medium?.severity, 'the worst of what it shows').toBe('medium')

    // A row the clones alone raise holds no alert of any severity.
    expect(first('-severity:critical')?.rows.map((r) => r.name)).toEqual(['web', 'api'])
    expect(first('severity:high')).toBeUndefined()
    expect(first('kind:dependabot'), 'no severity asked: every row, the card as it was').toBe(lodash)
  })

  it('keeps only the rows a row’s key names', () => {
    expect(keys('repo:api')).toEqual([
      'dependabot:go/golang.org/x/net api',
      'code-scanning:CodeQL/go/clear-text-logging api',
    ])
    expect(keys('state:dependabot-open')).toEqual(['dependabot:go/golang.org/x/net api'])
    expect(keys('is:todo kind:dependabot')).toEqual([
      'dependabot:go/golang.org/x/net web',
      'dependabot:npm/example-dev tools',
    ])
    expect(keys('scope:development')).toEqual(['dependabot:npm/example-dev tools'])
  })

  it('matches words in what the card says, what each row says, and what each of its fixes says', () => {
    // What the card says of itself, its package, keeps every row.
    expect(keys('golang.org/x/net')).toEqual(['dependabot:go/golang.org/x/net web,api'])
    // An advisory's GHSA or CVE ID keeps the rows whose alerts it raised, not the card whole.
    expect(keys('CVE-2026-40049')).toEqual(['dependabot:go/golang.org/x/net web'])
    expect(keys('GHSA-html')).toEqual(['dependabot:go/golang.org/x/net api'])
    expect(keys('CVE-2026-40050')).toEqual(['dependabot:go/golang.org/x/net api'])
    expect(keys('GHSA-dev')).toEqual(['dependabot:npm/example-dev tools'])
    expect(keys('tools/package.json')).toEqual(['dependabot:npm/example-dev tools'])
    // A repository's name keeps its rows alone.
    expect(keys('acme-org/web')).toEqual(['secret-scanning:acme-org/web#1 web', 'dependabot:go/golang.org/x/net web'])
    expect(keys('-acme-org/web kind:dependabot')).toEqual([
      'dependabot:go/golang.org/x/net api',
      'dependabot:npm/example-dev tools',
    ])
    expect(keys('package:example-dev')).toEqual(['dependabot:npm/example-dev tools'])
    // An advisory's summary, an alert's message, and a code scanning place find the rows
    // whose alerts say them, as this lens always has.
    expect(keys('tokenizer')).toEqual(['dependabot:go/golang.org/x/net api'])
    expect(keys('session token')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('internal/auth')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('nothing-like-it')).toEqual([])
    expect(filterSecurity(sections(), 'repo:web')?.matches).toBe(2)
  })

  it('narrows a row of several fixes to those a key or a word keeps, each with its own alerts', () => {
    const alert = (number: number, severity: SecurityAlert['severity'], more: Partial<SecurityAlert>) =>
      securityAlert({ key: `dependabot:acme-org/example-api#${String(number)}`, number, severity, ...more })
    const web = { ghsa: 'GHSA-lodash-aaaa', manifestPath: 'web/package.json', scope: 'runtime' } as const
    const tools = { ghsa: 'GHSA-lodash-bbbb', manifestPath: 'tools/package.json', scope: 'development' } as const
    const fixing = {
      state: 'fixing' as const,
      pull: null,
      session: null,
      routine: null,
      dependabotError: null,
      snoozedUntil: '',
    }
    const lodash = securityCard({
      key: 'dependabot:npm/lodash',
      title: 'lodash',
      severity: 'critical',
      package: securityPackage({ ecosystem: 'NPM', name: 'lodash', to: '4.17.21', advisories: [] }),
      rows: [
        securityRow(
          {
            name: 'example-api',
            severity: 'critical',
            lines: [fixing],
            units: [
              {
                counts: { critical: 1, high: 1, medium: 0, low: 0 },
                severity: 'critical',
                state: 'todo',
                dev: false,
                pulls: [],
                alerts: [1, 2],
                clones: [],
                oldestCriticalAt: '2026-11-20T09:00:00Z',
                claimedBy: '',
                doneIn: '',
                releasedBy: '',
                reason: '',
              },
              {
                counts: { critical: 0, high: 0, medium: 1, low: 0 },
                severity: 'medium',
                state: 'fixing',
                dev: true,
                pulls: [],
                alerts: [3],
                clones: [],
                oldestCriticalAt: '',
                claimedBy: '',
                doneIn: '',
                releasedBy: '',
                reason: '',
              },
            ],
          },
          [alert(1, 'critical', web), alert(2, 'high', web), alert(3, 'medium', tools)],
        ),
      ],
    })
    const row = (query: string) => {
      const got = filterSecurity([securitySection({ cards: [lodash] })], query)?.sections[0]?.cards[0]?.rows[0]

      return got === undefined ? null : [got.alerts.map((a) => a.number), got.units.length, got.state, got.severity]
    }

    expect(row('is:dev')).toEqual([[3], 1, 'fixing', 'medium'])
    expect(row('-is:dev')).toEqual([[1, 2], 1, 'todo', 'critical'])
    expect(row('scope:development')).toEqual([[3], 1, 'fixing', 'medium'])
    expect(row('scope:runtime')).toEqual([[1, 2], 1, 'todo', 'critical'])
    expect(row('state:fixing')).toEqual([[3], 1, 'fixing', 'medium'])
    expect(row('is:todo')).toEqual([[1, 2], 1, 'todo', 'critical'])
    expect(row('GHSA-lodash-bbbb')).toEqual([[3], 1, 'fixing', 'medium'])
    expect(row('tools/package.json')).toEqual([[3], 1, 'fixing', 'medium'])
    expect(row('-GHSA-lodash-bbbb')).toEqual([[1, 2], 1, 'todo', 'critical'])
    expect(row('is:todo severity:high')).toEqual([[2], 1, 'todo', 'high'])
    expect(row('is:dev severity:critical')).toBeNull()
    expect(row('lodash')).toEqual([[1, 2, 3], 2, 'todo', 'critical'])
  })

  it('recounts a card it narrows over the rows it keeps, so its line sums what it shows', () => {
    const card = filterSecurity(sections(), 'repo:api kind:dependabot')?.sections[0]?.cards[0]

    expect(card?.rows.map((r) => r.name)).toEqual(['api'])
    expect(card?.repos).toBe(1)
    expect(card?.alerts).toBe(1)
    expect(card?.states).toEqual([{ state: 'dependabot-open', count: 1 }])
  })

  it('narrows a package card’s advisories and bump to the rows it keeps, as Go narrows the Repo order’s', () => {
    const advisory = (ghsa: string, patchedVersion: string, alerts: number) => ({
      ghsa,
      cves: [],
      severity: 'high' as const,
      summary: `A flaw ${ghsa} fixes`,
      url: '',
      patchedVersion,
      alerts,
    })
    const alert = (name: string, number: number, ghsa: string) =>
      securityAlert({ key: `dependabot:acme-org/${name}#${String(number)}`, number, ghsa })
    const lodash = securityCard({
      key: 'dependabot:npm/lodash',
      title: 'lodash',
      repos: 2,
      alerts: 3,
      package: securityPackage({
        ecosystem: 'NPM',
        name: 'lodash',
        to: '4.17.21',
        advisories: [advisory('GHSA-bbbb', '4.17.21', 1), advisory('GHSA-aaaa', '4.17.12', 2)],
      }),
      rows: [
        securityRow({ name: 'web' }, [alert('web', 1, 'GHSA-aaaa'), alert('web', 2, 'GHSA-bbbb')]),
        securityRow({ name: 'api' }, [alert('api', 3, 'GHSA-aaaa')]),
      ],
    })
    const first = (query: string, narrow?: typeof narrowPackage) =>
      filterSecurity([securitySection({ cards: [lodash] })], query, narrow)?.sections[0]?.cards[0]

    expect(first('repo:api', narrowPackage)?.package).toEqual({
      ...lodash.package,
      to: '4.17.12',
      advisories: [advisory('GHSA-aaaa', '4.17.12', 1)],
    })
    expect(first('kind:dependabot', narrowPackage)?.package, 'every row kept: the card as it was').toBe(lodash.package)
    expect(first('repo:api')?.package, 'a caller that only counts leaves it be').toBe(lodash.package)
    expect(first('repo:api')?.repos).toBe(1)
  })

  it('counts a card the Repo and Org orders show once per repository once, as the list counts it', () => {
    const net = cards()[1] as SecurityCard
    const byRepo: SecuritySection[] = net.rows.map((row) =>
      securitySection({ heading: `acme-org/${row.name}`, repo: row.repoKey, cards: [{ ...net, rows: [row] }] }),
    )

    const got = filterSecurity(byRepo, 'kind:dependabot')

    expect(got?.sections).toHaveLength(2)
    expect(got?.matches).toBe(1)
  })

  it('drops a section none of whose cards match, and keeps its heading otherwise', () => {
    const headed: SecuritySection[] = [
      securitySection({ heading: 'acme-org/api', pinned: true, cards: [cards()[3] as SecurityCard] }),
      securitySection({ heading: 'octo-user/tools', pinned: false, cards: [cards()[2] as SecurityCard] }),
    ]

    expect(filterSecurity(headed, 'kind:code')?.sections.map((s) => [s.heading, s.pinned])).toEqual([
      ['acme-org/api', true],
    ])
  })

  it('finds a row the clones alone raise by its repository, its state, and what its clone requires', () => {
    const card = securityCard({
      rows: [securityRow({ name: 'web' }), blastRow({ name: 'billing' })],
      repos: 2,
    })
    const sections: SecuritySection[] = [securitySection({ heading: '', pinned: false, cards: [card] })]
    const rowsOf = (src: string) => filterSecurity(sections, src)?.sections[0]?.cards[0]?.rows.map((r) => r.name)

    expect(rowsOf('repo:billing')).toEqual(['billing'])
    expect(rowsOf('is:todo')).toEqual(['web', 'billing'])
    expect(filterSecurity(sections, 'golang.org/x/net')?.matches).toBe(1)
  })

  it('suggests its filters, and a key’s values while one is typed', () => {
    const facets = securitySuggestions(cards(), '', 0)
    const offered = facets.options.map((o) => o.detail)

    expect(offered).toEqual(
      expect.arrayContaining([
        'is:todo',
        'is:secret',
        'is:dev',
        'severity:critical',
        'severity:high',
        'kind:',
        'repo:',
        'package:',
        'state:',
      ]),
    )
    expect(facets.auto).toBe(true)

    expect(securitySuggestions(cards(), 'is:', 3).options.map((o) => o.label)).toEqual(['todo', 'dev', 'secret'])

    const repos = securitySuggestions(cards(), 'repo:', 5)
    expect(repos.options.map((o) => o.label)).toEqual(['acme-org/api', 'acme-org/web', 'octo-user/tools'])
  })
})

// repoCards are a list's repositories' cards: example-api, with two npm bumps (lodash
// clearing a high and four medium advisories, and a development-only one fixing), a CodeQL
// rule, and a leaked secret; and example-web, with one lodash bump.
function repoCards(): SecurityRepoCard[] {
  const lodash = securityUnit({ counts: { critical: 0, high: 1, medium: 4, low: 0 }, alertCount: 5, alsoIn: 1 })
  const devTool = securityUnit({
    key: 'dependabot:npm:left-pad:tools/package.json',
    label: 'left-pad',
    package: 'left-pad',
    group: 'dependabot:npm:tools/package.json',
    manifest: 'tools/package.json',
    manifests: ['tools/package.json'],
    scope: 'development',
    state: 'fixing',
    counts: { critical: 0, high: 0, medium: 0, low: 1 },
    alertCount: 1,
    severity: 'low',
    oldestAt: '2026-04-01T09:00:00Z',
    ids: ['GHSA-leftpad-0001-0001'],
  })
  const sql = securityUnit({
    key: 'code-scanning:CodeQL:go/sql-injection',
    kind: 'code-scanning',
    label: 'go/sql-injection',
    group: 'code-scanning:CodeQL',
    package: '',
    manifest: '',
    manifests: [],
    ids: [],
    tool: 'CodeQL',
    rule: 'go/sql-injection',
    ruleName: 'Database query built from user-controlled sources',
    counts: { critical: 1, high: 2, medium: 0, low: 0 },
    alertCount: 3,
    severity: 'critical',
  })
  const leak = securityUnit({
    key: 'secret:9',
    kind: 'secret-scanning',
    label: 'Generic API key',
    group: 'secret-scanning',
    package: '',
    manifest: '',
    manifests: [],
    ids: [],
    scope: '',
    secretType: 'generic_api_key',
    secretTypeName: 'Generic API key',
    counts: { critical: 1, high: 0, medium: 0, low: 0 },
    alertCount: 1,
    severity: 'critical',
  })

  return [
    securityRepoCard({}, [lodash, devTool, sql, leak]),
    securityRepoCard({ name: 'example-web' }, [securityUnit({ key: 'dependabot:npm:lodash:web@example-web' })]),
  ]
}

// repoKeys are the repositories' cards a filter keeps, each with the fixes it keeps.
function repoKeys(src: string): string[] | null {
  const got = filterRepos([securitySection({ repos: repoCards() })], src)

  return got?.sections.flatMap((s) => s.repos.map((r) => `${r.name} ${r.units.map((u) => u.label).join(',')}`)) ?? null
}

describe('filterRepos', () => {
  it('filters nothing on an empty query', () => {
    expect(filterRepos([securitySection({ repos: repoCards() })], ' ')).toBeNull()
  })

  it('keeps a repository by its name, and its fixes by what each is', () => {
    expect(repoKeys('repo:web')).toEqual(['example-web lodash'])
    expect(repoKeys('kind:code')).toEqual(['example-api go/sql-injection'])
    expect(repoKeys('package:lodash')).toEqual(['example-api lodash', 'example-web lodash'])
    expect(repoKeys('package:go/sql')).toEqual(['example-api go/sql-injection'])
    expect(repoKeys('is:secret')).toEqual(['example-api Generic API key'])
    expect(repoKeys('is:dev')).toEqual(['example-api left-pad'])
    expect(repoKeys('scope:development')).toEqual(['example-api left-pad'])
    expect(repoKeys('state:fixing')).toEqual(['example-api left-pad'])
    expect(repoKeys('is:todo repo:api')).toEqual(['example-api lodash,go/sql-injection,Generic API key'])
    expect(repoKeys('-repo:api kind:dependabot')).toEqual(['example-web lodash'])
  })

  it('matches words in what a fix says, with its repository’s name', () => {
    expect(repoKeys('sql-injection')).toEqual(['example-api go/sql-injection'])
    expect(repoKeys('tools/package.json')).toEqual(['example-api left-pad'])
    expect(repoKeys('example-web')).toEqual(['example-web lodash'])
    expect(repoKeys('-lodash')).toEqual(['example-api left-pad,go/sql-injection,Generic API key'])
    // Its advisories by ID, as a card by fix's rows are found by them.
    expect(repoKeys('GHSA-leftpad')).toEqual(['example-api left-pad'])
    expect(repoKeys('CVE-2026-31000')).toEqual(['example-api lodash', 'example-web lodash'])
    expect(repoKeys('nothing-like-it')).toEqual([])
  })

  it('counts each fix’s alerts of the severities asked for alone, and the card its counts over what it keeps', () => {
    const got = filterRepos([securitySection({ repos: repoCards() })], 'severity:high')
    const api = got?.sections[0]?.repos[0] as ShownRepoCard
    const lodash = api.units[0]

    expect(api.units.map((u) => u.label)).toEqual(['lodash', 'go/sql-injection'])
    expect(lodash?.counts).toEqual({ critical: 0, high: 1, medium: 0, low: 0 })
    expect(lodash === undefined ? '' : unitWords(lodash).detail).toBe('clears 1 advisory (1 high) · 4 more not in view')
    expect(api.counts).toEqual({ critical: 0, high: 3, medium: 0, low: 0 })
    expect(api.alerts).toBe(3)
    expect(api.severity).toBe('high')
    expect(api.kinds).toEqual({ dependabot: 1, codeScanning: 2, secretScanning: 0 })
    expect(api.toDo).toBe(2)
    expect(got?.matches).toBe(2)

    const unfiltered = repoCards()[0]
    const kept = filterRepos([securitySection({ repos: [unfiltered as SecurityRepoCard] })], 'repo:api')
    expect(kept?.sections[0]?.repos[0], 'every fix kept: the card as it was').toBe(unfiltered)
  })

  it('says whose move it is, and the pull requests open, over the fixes it keeps', () => {
    const pull = securityPull({ number: 88, repo: 'acme-org/example-api' })
    const card = securityRepoCard({ edge: 'yours', pulls: [88] }, [
      securityUnit({ counts: { critical: 0, high: 1, medium: 0, low: 0 }, alertCount: 1 }),
      securityUnit({
        key: 'dependabot:npm:qs:web/package.json',
        label: 'qs',
        package: 'qs',
        state: 'fix-open',
        context: { state: 'fix-open', pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
        counts: { critical: 0, high: 0, medium: 2, low: 0 },
        alertCount: 2,
        severity: 'medium',
      }),
      securityUnit({
        key: 'dependabot:npm:ws:web/package.json',
        label: 'ws',
        package: 'ws',
        state: 'fixing',
        counts: { critical: 0, high: 0, medium: 0, low: 1 },
        alertCount: 1,
        severity: 'low',
      }),
    ])
    const shown = (src: string) => filterRepos([securitySection({ repos: [card] })], src)?.sections[0]?.repos[0]

    // The pull request's fix alone: waiting on it, nothing to do.
    expect(shown('severity:medium')).toMatchObject({ edge: 'waiting', toDo: 0, pulls: [88] })
    // The fix to do alone: the user's move, and no pull request of a fix it hides.
    expect(shown('severity:high')).toMatchObject({ edge: 'yours', toDo: 1, pulls: [] })
    // An agent at work comes first.
    expect(shown('-severity:high')).toMatchObject({ edge: 'agent', fixing: 1, pulls: [88] })
    // Set aside, it stays so.
    expect(
      filterRepos([securitySection({ repos: [{ ...card, edge: 'none' }] })], 'severity:high')?.sections[0]?.repos[0]
        ?.edge,
    ).toBe('none')
  })

  it('recounts the fixes to do and at work, and the oldest alert, over what it keeps', () => {
    const got = filterRepos([securitySection({ repos: repoCards() })], 'is:dev')?.sections[0]?.repos[0]

    expect(got?.toDo).toBe(0)
    expect(got?.fixing).toBe(1)
    expect(got?.oldestAt).toBe('2026-04-01T09:00:00Z')
  })

  it('drops a section none of whose repositories match, and counts each repository once', () => {
    const sections = [
      securitySection({ heading: 'acme-org', repos: repoCards() }),
      securitySection({ heading: 'octo-user', repos: [securityRepoCard({ owner: 'octo-user', name: 'notes' })] }),
    ]

    const got = filterRepos(sections, 'repo:acme-org')
    expect(got?.sections.map((s) => s.heading)).toEqual(['acme-org'])
    expect(got?.matches).toBe(2)
  })

  it('suggests the repositories, the packages and rules, and the filters of what the list holds', () => {
    expect(repoSuggestions(repoCards(), 'repo:', 5).options.map((o) => o.label)).toEqual([
      'acme-org/example-api',
      'acme-org/example-web',
    ])
    expect(repoSuggestions(repoCards(), 'package:', 8).options.map((o) => o.label)).toEqual(
      expect.arrayContaining(['lodash', 'left-pad', 'go/sql-injection', 'generic_api_key']),
    )
    expect(repoSuggestions(repoCards(), 'is:', 3).options.map((o) => o.label)).toEqual(
      expect.arrayContaining(['todo', 'dev', 'secret']),
    )
  })
})

// mixedView is a view by fix whose rows hold alerts of mixed severities: lodash on
// example-api, a row of two fixes (web/package.json's runtime bump clearing a critical and
// a high, to do, and tools/package.json's development-only bump clearing a medium, which a
// batch is fixing), and on example-web (medium), and a row the clones alone raise on
// example-docs; a CodeQL rule on example-api (high, high, low); a leaked secret on
// example-web (critical); and a development-only package on example-api (low).
function mixedView(): SecurityView {
  const alert = (repo: string, n: number, severity: SecurityAlert['severity'], more: Partial<SecurityAlert> = {}) =>
    securityAlert({ key: `x:acme-org/${repo}#${String(n)}`, number: n, severity, ...more })
  // card is a card whose counts are its rows', as Go counts them.
  const card = (overrides: Partial<SecurityCard> & Pick<SecurityCard, 'rows'>) =>
    securityCard({
      ...overrides,
      repos: overrides.rows.length,
      alerts: overrides.rows.reduce((n, r) => n + r.alerts.length, 0),
    })
  const web = { ghsa: 'GHSA-lodash-aaaa', manifestPath: 'web/package.json', scope: 'runtime' } as const
  const tools = { ghsa: 'GHSA-lodash-bbbb', manifestPath: 'tools/package.json', scope: 'development' } as const
  const advisory = (ghsa: string, cve: string, severity: SecurityAlert['severity']) => ({
    ghsa,
    cves: [cve],
    severity,
    summary: `A flaw in lodash ${ghsa} fixes`,
    url: '',
    patchedVersion: '4.17.21',
    alerts: 1,
  })
  const apiAlerts = [
    alert('example-api', 1, 'critical', web),
    alert('example-api', 2, 'high', web),
    alert('example-api', 3, 'medium', tools),
  ]
  const lodash = card({
    key: 'dependabot:npm/lodash',
    title: 'lodash',
    severity: 'critical',
    package: securityPackage({
      ecosystem: 'NPM',
      name: 'lodash',
      to: '4.17.21',
      advisories: [
        advisory('GHSA-lodash-aaaa', 'CVE-2026-50001', 'critical'),
        advisory('GHSA-lodash-bbbb', 'CVE-2026-50002', 'medium'),
        ...securityPackage().advisories,
      ],
    }),
    rows: [
      securityRow(
        {
          name: 'example-api',
          severity: 'critical',
          lines: [
            { state: 'fixing', pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
          ],
          units: [
            {
              ...(rowUnitsOf(apiAlerts.slice(0, 2))[0] as SecurityRow['units'][number]),
              state: 'todo',
            },
            {
              ...(rowUnitsOf(apiAlerts.slice(2))[0] as SecurityRow['units'][number]),
              state: 'fixing',
            },
          ],
        },
        apiAlerts,
      ),
      securityRow({ name: 'example-web', severity: 'medium' }, [alert('example-web', 4, 'medium', web)]),
      blastRow({ name: 'example-docs' }),
    ],
  })
  const sql = card({
    key: 'code-scanning:CodeQL/go/sql-injection',
    kind: 'code-scanning',
    title: 'go/sql-injection',
    severity: 'high',
    rule: { tool: 'CodeQL', id: 'go/sql-injection', name: 'SQL injection', description: '' },
    rows: [
      securityRow({ name: 'example-api', severity: 'high' }, [
        alert('example-api', 5, 'high', { manifestPath: '', scope: '' }),
        alert('example-api', 6, 'high', { manifestPath: '', scope: '' }),
        alert('example-api', 7, 'low', { manifestPath: '', scope: '' }),
      ]),
    ],
  })
  const leak = card({
    key: 'secret-scanning:acme-org/example-web#8',
    kind: 'secret-scanning',
    title: 'Generic API key',
    severity: 'critical',
    secret: { type: 'generic_api_key', typeName: 'Generic API key', generic: true, provider: '' },
    rows: [
      securityRow({ name: 'example-web', severity: 'critical' }, [
        alert('example-web', 8, 'critical', { manifestPath: '', scope: '' }),
      ]),
    ],
  })
  const dev = card({
    key: 'dependabot:npm/left-pad',
    title: 'left-pad',
    severity: 'low',
    developmentOnly: true,
    package: securityPackage({ ecosystem: 'NPM', name: 'left-pad', to: '1.3.0' }),
    rows: [
      securityRow({ name: 'example-api', severity: 'low' }, [alert('example-api', 9, 'low', { scope: 'development' })]),
    ],
  })

  return securityView({ open: [leak, lodash, sql, dev], snoozed: [], dismissed: [] })
}

// combinations are every set of severities, the empty one for none asked.
const combinations: readonly (readonly string[])[] = Array.from({ length: 16 }, (_, bits) =>
  severityOrder.filter((_s, i) => (bits & (1 << i)) !== 0),
)

// Keeps reports whether a filter keeps a fix unit of a card's row, by what the unit is: its
// card, its row, the unit (Row.units), and its alerts.
type Keeps = (
  card: SecurityCard,
  row: SecurityRow,
  unit: SecurityRow['units'][number],
  alerts: readonly SecurityAlert[],
) => boolean

describe('tiles, and each lens’s cards, count the same alerts', () => {
  const asksOf = (state: SecurityRow['state']) =>
    state === 'todo' || state === 'dependabot-failed' || state === 'resolve'
  // scope is a unit's scope as Go's unitScope says it.
  const scope = (card: SecurityCard, alerts: readonly SecurityAlert[]) =>
    card.kind !== 'dependabot' || alerts.length === 0
      ? 'unknown'
      : alerts.some((a) => a.scope === 'runtime')
        ? 'runtime'
        : alerts.every((a) => a.scope === 'development')
          ? 'development'
          : 'unknown'

  // bases are filters besides severity, each with which of a row's fix units it keeps, as
  // the tiles count alerts under every filter but severity: the card's keys, the row's, and
  // each fix unit's own.
  const bases: readonly { src: string; keeps: Keeps }[] = [
    { src: '', keeps: () => true },
    { src: 'kind:dependabot', keeps: (c) => c.kind === 'dependabot' },
    { src: 'kind:code-scanning', keeps: (c) => c.kind === 'code-scanning' },
    { src: 'package:lodash', keeps: (c) => c.package?.name === 'lodash' },
    { src: 'repo:example-web', keeps: (_c, r) => r.name === 'example-web' },
    { src: '-repo:example-web', keeps: (_c, r) => r.name !== 'example-web' },
    { src: 'is:secret', keeps: (c) => c.kind === 'secret-scanning' },
    { src: 'is:dev', keeps: (_c, _r, u) => u.dev },
    { src: '-is:dev', keeps: (_c, _r, u) => !u.dev },
    { src: 'scope:development', keeps: (c, _r, _u, a) => scope(c, a) === 'development' },
    { src: 'scope:runtime', keeps: (c, _r, _u, a) => scope(c, a) === 'runtime' },
    { src: 'state:todo', keeps: (_c, _r, u) => u.state === 'todo' },
    { src: 'state:fixing', keeps: (_c, _r, u) => u.state === 'fixing' },
    { src: 'is:todo', keeps: (_c, _r, u) => asksOf(u.state) },
    { src: '-is:todo', keeps: (_c, _r, u) => !asksOf(u.state) },
    {
      src: 'is:todo kind:dependabot -is:dev',
      keeps: (c, _r, u) => asksOf(u.state) && c.kind === 'dependabot' && !u.dev,
    },
  ]

  // tilesOf counts view's open alerts by severity, those of the fix units keeps keeps, from
  // the units' own counts, as the view's posture counts them.
  const tilesOf = (view: SecurityView, keeps: Keeps) => {
    const tiles = { critical: 0, high: 0, medium: 0, low: 0 }

    for (const card of view.open) {
      for (const row of card.rows) {
        for (const unit of row.units) {
          if (
            keeps(
              card,
              row,
              unit,
              row.alerts.filter((a) => unit.alerts.includes(a.number)),
            )
          ) {
            for (const s of severityOrder) {
              tiles[s] += unit.counts[s]
            }
          }
        }
      }
    }

    return tiles
  }

  // shownAlerts sums the alerts of a list's cards as a filter shows them, in a lens.
  const shownAlerts = (view: SecurityView, src: string) => {
    const sections = filterView(view, 'open', src)?.sections ?? sectionsOf(view, 'open')

    return sections.reduce(
      (n, s) =>
        n +
        (view.lens === 'repo' ? s.repos.reduce((m, r) => m + r.alerts, 0) : s.cards.reduce((m, c) => m + c.alerts, 0)),
      0,
    )
  }

  // differences are the queries, src with each set of severities, under which a lens shows
  // other than the alerts the tiles count of the units keeps keeps: none while both agree.
  const differences = (byFix: SecurityView, byRepo: SecurityView, src: string, keeps: Keeps): string[] => {
    const tiles = tilesOf(byFix, keeps)

    return combinations.flatMap((severities) => {
      const query = [src, severities.length === 0 ? '' : `severity:${severities.join(',')}`].join(' ').trim()
      const asked = severities.length === 0 ? severityOrder : severities
      const sum = asked.reduce((n, s) => n + tiles[s as keyof typeof tiles], 0)
      const fix = shownAlerts(byFix, query)
      const repo = shownAlerts(byRepo, query)

      return fix === sum && repo === sum
        ? []
        : [`${query}: tiles ${String(sum)}, by fix ${String(fix)}, by repository ${String(repo)}`]
    })
  }

  it('for every set of severities, under each key, a row of several fixes among them, and at scale', () => {
    const views = [mixedView(), securityViewOf(40)]

    expect(
      views.flatMap((byFix) => bases.flatMap((base) => differences(byFix, repoLensOf(byFix), base.src, base.keeps))),
    ).toEqual([])
    // lodash's development-only bump on example-api, and left-pad's.
    expect(tilesOf(mixedView(), (_c, _r, u) => u.dev)).toEqual({ critical: 0, high: 0, medium: 1, low: 1 })
  })

  it('for every set of severities under an advisory’s ID, which each lens finds on the same fixes', () => {
    // raises reports a unit whose alerts or clone rows raise the advisory id, by its GHSA or
    // CVE ID, as Go names a fix's advisories (UnitSummary.ids).
    const raises = (id: string, negated = false): Keeps => {
      const keeps: Keeps = (c, _r, u, alerts) =>
        (c.kind === 'dependabot' &&
          alerts.some(
            (a) => a.ghsa === id || (c.package?.advisories.find((v) => v.ghsa === a.ghsa)?.cves.includes(id) ?? false),
          )) ||
        u.clones.includes(id)

      return negated ? (c, r, u, a) => !keeps(c, r, u, a) : keeps
    }
    const byFix = mixedView()
    const byRepo = repoLensOf(byFix)
    const ids = ['GHSA-lodash-aaaa', 'GHSA-lodash-bbbb', 'CVE-2026-50002', 'GHSA-2c6m-9xrv-q8fj']

    expect([
      ...ids.flatMap((id) => [
        ...differences(byFix, byRepo, id, raises(id)),
        ...differences(byFix, byRepo, `-${id}`, raises(id, true)),
      ]),
      ...differences(byFix, byRepo, 'GHSA-lodash-bbbb is:dev', raises('GHSA-lodash-bbbb')),
      ...differences(byFix, byRepo, 'GHSA-lodash-aaaa is:dev', () => false),
    ]).toEqual([])
    // One of lodash's two bumps on example-api alone.
    expect(tilesOf(byFix, raises('CVE-2026-50002'))).toEqual({ critical: 0, high: 0, medium: 1, low: 0 })
  })

  it('in a view of hundreds of cards', () => {
    const byFix = securityViewOf(300)

    expect(differences(byFix, repoLensOf(byFix), '', () => true)).toEqual([])
  })
})

describe('words other than an ID', () => {
  it('find what a card by fix and its rows say, and only names in the repository lens', () => {
    const byFix = mixedView()
    const byRepo = repoLensOf(byFix)
    const cardsBy = (view: SecurityView, src: string) =>
      filterView(view, 'open', src)?.sections.flatMap((s) =>
        view.lens === 'repo'
          ? s.repos.map((r) => `${r.name} ${r.units.map((u) => u.label).join(',')}`)
          : s.cards.map((c) => `${c.title} ${c.rows.map((r) => r.name).join(',')}`),
      )

    // An advisory's summary: the fix lens finds the row whose alerts it raised.
    expect(cardsBy(byFix, 'GHSA-lodash-bbbb fixes')).toEqual(['lodash example-api'])
    expect(cardsBy(byRepo, 'GHSA-lodash-bbbb fixes')).toEqual([])
    // Names find the same fixes in either.
    expect(cardsBy(byFix, 'left-pad')).toEqual(['left-pad example-api'])
    expect(cardsBy(byRepo, 'left-pad')).toEqual(['example-api left-pad'])
  })
})

describe('filterView and suggestView', () => {
  it('filter and suggest in the view’s own lens', () => {
    const byFix = mixedView()
    const byRepo = repoLensOf(byFix)

    expect(filterView(byFix, 'open', 'repo:example-web')?.matches, 'cards by fix').toBe(2)
    expect(filterView(byRepo, 'open', 'repo:example-web')?.matches, 'repositories').toBe(1)
    expect(suggestView(byRepo, 'open', 'repo:', 5).options.map((o) => o.label)).toEqual([
      'acme-org/example-api',
      'acme-org/example-docs',
      'acme-org/example-web',
    ])
    expect(suggestView(byFix, 'open', 'package:', 8).options.map((o) => o.label)).toEqual(
      expect.arrayContaining(['lodash', 'go/sql-injection']),
    )
  })
})

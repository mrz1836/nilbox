import { describe, expect, it } from 'vitest'

import type { SecurityCard, SecuritySection } from '../platform'
import { blastRow, securityAlert, securityCard, securityRow, securitySection } from '../test/fixtures'
import { filterSecurity, securitySuggestions } from './securityFilter'

// cards are a list's cards: a critical advisory on two repositories, one to do and one with
// Dependabot's pull request; a low development-only advisory; a code scanning rule; and a
// leaked secret.
function cards(): SecurityCard[] {
  return [
    securityCard({
      key: 'secret-scanning:acme-org/web#1',
      kind: 'secret-scanning',
      title: 'GitHub Personal Access Token',
      severity: 'critical',
      secret: {
        type: 'github_personal_access_token',
        typeName: 'GitHub Personal Access Token',
        generic: false,
        provider: 'GitHub',
      },
      rows: [securityRow({ name: 'web', severity: 'critical' })],
    }),
    securityCard({
      key: 'dependabot:GHSA-net',
      severity: 'critical',
      title: 'Excessive memory growth',
      advisory: {
        ghsa: 'GHSA-net',
        cves: ['CVE-2026-40049'],
        summary: 'Excessive memory growth',
        url: '',
        package: 'golang.org/x/net',
        ecosystem: 'GO',
        vulnerableRange: '< 0.31.0',
        patchedVersion: '0.31.0',
      },
      rows: [
        securityRow({ name: 'web' }),
        securityRow({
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
        }),
      ],
    }),
    securityCard({
      key: 'dependabot:GHSA-dev',
      severity: 'low',
      developmentOnly: true,
      title: 'A low one',
      rows: [securityRow({ owner: 'octo-user', name: 'tools' }, [securityAlert({ scope: 'development' })])],
    }),
    securityCard({
      key: 'code-scanning:CodeQL/go/clear-text-logging',
      kind: 'code-scanning',
      severity: 'high',
      title: 'Clear-text logging',
      rule: { tool: 'CodeQL', id: 'go/clear-text-logging', name: 'Clear-text logging', description: '' },
      rows: [securityRow({ name: 'api' }, [securityAlert({ manifestPath: '', message: 'Logs the session token.' })])],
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
    expect(keys('kind:dependabot')).toEqual(['dependabot:GHSA-net web,api', 'dependabot:GHSA-dev tools'])
    expect(keys('kind:code')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('severity:critical')).toEqual(['secret-scanning:acme-org/web#1 web', 'dependabot:GHSA-net web,api'])
    expect(keys('package:golang.org/x/net')).toEqual(['dependabot:GHSA-net web,api'])
    expect(keys('package:go/clear-text-logging')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('is:secret')).toEqual(['secret-scanning:acme-org/web#1 web'])
    expect(keys('is:dev')).toEqual(['dependabot:GHSA-dev tools'])
    expect(keys('-is:secret severity:critical')).toEqual(['dependabot:GHSA-net web,api'])
  })

  it('keeps only the rows a row’s key names', () => {
    expect(keys('repo:api')).toEqual(['dependabot:GHSA-net api', 'code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('state:dependabot-open')).toEqual(['dependabot:GHSA-net api'])
    expect(keys('is:todo kind:dependabot')).toEqual(['dependabot:GHSA-net web', 'dependabot:GHSA-dev tools'])
    expect(keys('scope:development')).toEqual(['dependabot:GHSA-dev tools'])
  })

  it('matches words in what a card says, and counts what it keeps', () => {
    expect(keys('CVE-2026-40049')).toEqual(['dependabot:GHSA-net web,api'])
    expect(keys('session token')).toEqual(['code-scanning:CodeQL/go/clear-text-logging api'])
    expect(keys('nothing-like-it')).toEqual([])
    expect(filterSecurity(sections(), 'repo:web')?.matches).toBe(2)
  })

  it('recounts a card it narrows over the rows it keeps, so its line sums what it shows', () => {
    const card = filterSecurity(sections(), 'repo:api kind:dependabot')?.sections[0]?.cards[0]

    expect(card?.rows.map((r) => r.name)).toEqual(['api'])
    expect(card?.repos).toBe(1)
    expect(card?.alerts).toBe(1)
    expect(card?.states).toEqual([{ state: 'dependabot-open', count: 1 }])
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

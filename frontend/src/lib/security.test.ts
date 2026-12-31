import { describe, expect, it } from 'vitest'

import type { SecurityContext } from '../platform'
import {
  blastRow,
  securityAlert,
  securityCard,
  securityPackage,
  securityRepoView,
  securityRow,
  securityStatus,
  securityUnreadable,
  securityView,
} from '../test/fixtures'
import {
  adminOnlyRepos,
  alertsOnRepo,
  alertWhere,
  asks,
  blastLine,
  blastSentence,
  blastWhere,
  capabilityLine,
  cardBlastLines,
  cardEdge,
  cardLead,
  cardStory,
  cardTrack,
  checksWordsOf,
  contextLine,
  dependabotInboxWords,
  pullLine,
  pullWords,
  repoTriageName,
  requirementWords,
  rowAdminOnlyLine,
  secretFlags,
  secretSteps,
  setAsideOf,
  stateLabelOf,
  stateLabels,
  statesLine,
  unreadableLine,
  warningsLine,
  whatFixes,
} from './security'
import { badgeTitle, findCard, findCardByURL } from './securityTab'
import { cardLine, shieldWords } from './securityCard'

// context is a row's context in state, with overrides.
function context(state: SecurityContext['state'], overrides: Partial<SecurityContext> = {}): SecurityContext {
  return { state, pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '', ...overrides }
}

// pull is a related pull request, numbered number, related by by.
function pull(number: number, by: 'fix' | 'dependabot' | 'bump', overrides = {}) {
  return {
    repo: 'acme-org/example-repo',
    number,
    url: `https://github.com/acme-org/example-repo/pull/${String(number)}`,
    state: 'open' as const,
    by,
    mergedAt: '',
    itemId: 0,
    title: '',
    checks: '',
    checksState: 'none' as const,
    checksFailing: false,
    review: '',
    autoMergePending: false,
    mergeBot: '',
    bumpsTo: '',
    ...overrides,
  }
}

// advisoryCard is a package's card of one advisory on repos repositories, its rows in states.
function advisoryCard(...states: SecurityContext['state'][]) {
  return securityCard({
    repos: states.length,
    alerts: states.length,
    package: securityPackage({}, states.length),
    rows: states.map((state, i) => securityRow({ name: `repo-${String(i)}`, state, context: context(state) })),
    states: [...new Set(states)].map((state) => ({ state, count: states.filter((s) => s === state).length })),
  })
}

describe('the Security tab’s words', () => {
  it('sums a card up in one line, from its counts', () => {
    const card = advisoryCard('fixing', 'fixing', 'fixing', 'fix-open', 'dependabot-open', 'dependabot-open', 'todo')

    expect(statesLine(card)).toBe('3 fixing, 1 PR open, 2 Dependabot PRs, 1 to do')
    // Each state is counted with its row's own label, so two near ones read apart.
    expect(statesLine(advisoryCard('behind', 'maybe-fixed', 'maybe-fixed'))).toBe(
      '1 fixed on GitHub, 2 clones behind GitHub',
    )
    expect(cardLine(card)).toBe(
      'Go · 1 advisory · 7 alerts · 7 repositories: 3 fixing, 1 PR open, 2 Dependabot PRs, 1 to do',
    )
    // One repository: no counts, and never the repository its row names; never what a chip
    // says, the severity and development only.
    expect(cardLine(advisoryCard('todo'))).toBe('Go · 1 advisory · 1 alert')
    expect(cardLine({ ...advisoryCard('todo'), developmentOnly: true })).toBe('Go · 1 advisory · 1 alert')
    // The state the story leads with says its own count, so the line leaves it out.
    expect(cardLine(card, 'todo')).toBe(
      'Go · 1 advisory · 7 alerts · 7 repositories: 3 fixing, 1 PR open, 2 Dependabot PRs',
    )
    expect(cardLine(advisoryCard('todo', 'todo'), 'todo')).toBe('Go · 1 advisory · 2 alerts · 2 repositories')
  })

  it('tells the story of a card by the state its rows lead with, as an inbox card’s story', () => {
    const many = advisoryCard('fixing', 'dependabot-open', 'todo', 'todo')

    expect(cardLead(many)).toEqual({ state: 'todo', count: 2 })
    expect(cardStory(many, 'open')).toEqual({ text: '2 to do', detail: '', icon: 'dot', triage: false, state: '' })
    expect(cardStory(advisoryCard('todo'), 'open').text).toBe('To do')
    expect(cardStory(advisoryCard('fixing', 'fix-open'), 'open')).toMatchObject({ text: '1 fixing', icon: 'ping' })
    expect(cardStory(advisoryCard('resolve', 'todo'), 'open').text).toBe('1 to resolve on GitHub')
    expect(cardStory(advisoryCard('waiting'), 'open').text).toBe('Waiting for GitHub')
    // In the Snoozed and Dismissed lists, the inbox's triage story: its tag first, then where
    // it stands, never that it is set aside again.
    expect(cardStory(advisoryCard('todo'), 'snoozed')).toMatchObject({
      text: '',
      icon: 'clock',
      triage: true,
      state: 'To do',
    })
    expect(cardStory(advisoryCard('dismissed'), 'dismissed')).toMatchObject({
      icon: 'archive',
      triage: true,
      state: '',
    })
    expect(
      setAsideOf(
        securityCard({}, [
          securityAlert({ snoozedUntil: '2026-12-03T09:00:00Z' }),
          securityAlert({ key: 'b', snoozedUntil: '2026-12-01T09:00:00Z' }),
        ]),
      ),
    ).toEqual({ snoozedUntil: '2026-12-01T09:00:00Z', dismissedAt: '', setAsideBy: 0, repo: '' })
    // A card of one row its repository's own triage put there says it is set aside with it.
    expect(
      setAsideOf(securityCard({ rows: [securityRow({ owner: 'Acme-Org', dismissedAt: '2026-11-28T09:00:00Z' })] })),
    ).toEqual({ snoozedUntil: '', dismissedAt: '2026-11-28T09:00:00Z', setAsideBy: 0, repo: 'Acme-Org/example-repo' })
    expect(
      setAsideOf(
        securityCard({
          rows: [
            securityRow({ snoozedUntil: '2026-12-01T09:00:00Z' }, [
              securityAlert({ snoozedUntil: '2026-12-03T09:00:00Z' }),
            ]),
          ],
        }),
      ).repo,
      'an alert snoozed by its own triage says nothing of its repository',
    ).toBe('')
    expect(cardLead(securityCard({ rows: [], states: [] }))).toBeNull()
  })

  it('says a card’s 🛡 chip as a related pull request’s chip says it, with its severity', () => {
    expect(shieldWords(advisoryCard('todo'))).toEqual({
      words: 'GHSA-2c6m-9xrv-q8fj · high',
      label: 'Dependabot alert GHSA-2c6m-9xrv-q8fj, high',
      title: 'Excessive memory use in an HTTP/2 server\nClick to open the advisory on GitHub',
      url: 'https://github.com/advisories/GHSA-2c6m-9xrv-q8fj',
    })
    expect(
      shieldWords(
        securityCard({
          kind: 'code-scanning',
          severity: 'medium',
          rule: { tool: 'CodeQL', id: 'go/xss', name: 'XSS', description: '' },
        }),
      ),
    ).toMatchObject({
      words: 'CodeQL go/xss · medium',
      url: 'https://github.com/acme-org/example-repo/security/dependabot/7',
    })
    expect(shieldWords(securityCard({ kind: 'secret-scanning', severity: 'critical' })).words).toBe(
      'Leaked secret · critical',
    )
  })

  it('names a card by what fixes it', () => {
    expect(whatFixes(advisoryCard('todo'))).toBe('golang.org/x/net')
    expect(
      whatFixes(
        securityCard({ kind: 'code-scanning', rule: { tool: 'CodeQL', id: 'go/xss', name: 'XSS', description: '' } }),
      ),
    ).toBe('CodeQL go/xss')
    expect(
      whatFixes(
        securityCard({
          kind: 'secret-scanning',
          secret: { type: 'slack_api_token', typeName: 'Slack API Token', generic: false, provider: 'Slack' },
        }),
      ),
    ).toBe('Slack API Token')
    expect(
      cardLine(
        securityCard({ kind: 'secret-scanning' }, [
          securityAlert({
            manifestPath: '',
            location: { path: 'config/dev.env', startLine: 3, endLine: 3, commit: 'abc' },
          }),
        ]),
      ),
    ).toBe('config/dev.env:3')
    // A rule's tool and ID are its chip's: a card of one repository says where the alert is
    // instead, and one of many counts its repositories.
    const located = securityAlert({
      manifestPath: '',
      location: { path: 'internal/auth/session.go', startLine: 88, endLine: 88, commit: 'abc' },
    })
    const rule = { tool: 'CodeQL', id: 'go/clear-text-logging', name: '', description: '' }
    expect(cardLine(securityCard({ kind: 'code-scanning', rule }, [located]))).toBe('internal/auth/session.go:88')
    expect(
      cardLine(
        securityCard({
          kind: 'code-scanning',
          rule,
          repos: 2,
          states: [{ state: 'todo', count: 2 }],
          rows: [securityRow({ name: 'api' }, [located]), securityRow({ name: 'web' }, [located])],
        }),
        'todo',
      ),
    ).toBe('2 repositories')
  })

  it('colors the edge for whose move it is: the user’s, an agent’s, or someone else’s', () => {
    expect(cardEdge(advisoryCard('fixing', 'todo'), 'open')).toBe('yours')
    expect(cardEdge(advisoryCard('fixing', 'fix-open'), 'open')).toBe('agent')
    expect(cardEdge(advisoryCard('waiting', 'dependabot-open'), 'open')).toBe('waiting')
    expect(cardEdge(advisoryCard('resolve'), 'open')).toBe('yours')
    expect(cardEdge(advisoryCard('todo'), 'snoozed')).toBe('none')
    expect(asks('dependabot-failed')).toBe(true)
    expect(asks('waiting')).toBe(false)
  })

  it('draws where the fix stands, step by step, each look as the inbox’s key says it', () => {
    const looks = (card: ReturnType<typeof advisoryCard>) => cardTrack(card).map((s) => s.look)
    const sentences = (card: ReturnType<typeof advisoryCard>) => cardTrack(card).map((s) => s.sentence)
    const withPull = (state: SecurityContext['state'], overrides = {}) => {
      const card = advisoryCard(state)
      card.rows[0] = securityRow({ state, context: context(state, { pull: pull(77, 'fix', overrides) }) })

      return card
    }

    expect(looks(advisoryCard('todo'))).toEqual(['none', 'none', 'none'])
    expect(sentences(advisoryCard('todo'))).toEqual([
      'The fix: not started yet',
      'Its pull request: none yet',
      'Merged: not yet',
    ])
    // An agent at work is running; one waiting for the user's approval is held.
    expect(looks(advisoryCard('fixing', 'todo'))).toEqual(['running', 'none', 'none'])
    expect(sentences(advisoryCard('fixing', 'fixing'))[0]).toBe('The fix: agents on 2 repositories')
    const asking = advisoryCard('fixing')
    asking.rows[0] = securityRow({
      state: 'fixing',
      context: context('fixing'),
      sessions: [
        {
          id: 's1',
          agent: 'claude',
          active: true,
          needsYou: true,
          ended: false,
          since: '',
          canFocus: true,
          dir: '',
          prompt: '',
          launchedAt: '',
        },
      ],
    })
    expect(cardTrack(asking)[0]).toEqual({
      step: 'fix',
      look: 'held',
      sentence: 'The fix: an agent waits for your approval',
    })
    // A pull request's step is its checks': waiting while none said, running, failing, or fine.
    expect(looks(withPull('fix-open'))).toEqual(['ok', 'waiting', 'none'])
    expect(sentences(withPull('fix-open'))[1]).toBe('Its pull request: #77 open')
    expect(looks(withPull('fix-open', { checksState: 'running' }))[1]).toBe('running')
    expect(sentences(withPull('fix-open', { checksState: 'running' }))[1]).toBe(
      'Its pull request: #77 · checks running',
    )
    expect(looks(withPull('fix-open', { checksState: 'passing' }))[1]).toBe('ok')
    expect(looks(withPull('dependabot-open', { checksState: 'failing', checksFailing: true }))[1]).toBe('bad')
    // A fix's pull request known while its session still works shows on its step.
    const both = advisoryCard('fixing')
    both.rows[0] = securityRow({
      state: 'fixing',
      context: context('fixing'),
      pulls: [pull(77, 'fix', { checksState: 'running' })],
    })
    expect(looks(both)).toEqual(['running', 'running', 'none'])
    // Merged, the last step waits: for GitHub, its next analysis, or the user to resolve a secret.
    expect(looks(withPull('waiting', { state: 'merged' }))).toEqual(['ok', 'ok', 'waiting'])
    expect(sentences(withPull('waiting', { state: 'merged' }))).toEqual([
      'The fix: done',
      'Its pull request: #77 merged',
      'Merged: waiting for GitHub to close the alert',
    ])
    expect(cardTrack({ ...advisoryCard('waiting'), kind: 'code-scanning' })[2]?.sentence).toBe(
      'Merged: waiting for GitHub’s next analysis to close the alert',
    )
    expect(cardTrack({ ...advisoryCard('resolve'), kind: 'secret-scanning' })[2]).toEqual({
      step: 'merge',
      look: 'waiting',
      sentence: 'Merged: resolve the alert on GitHub, as a secret never closes on a merge',
    })
    // The worst look of the rows', and fine once a row passed the step.
    expect(looks(advisoryCard('fixing', 'waiting', 'todo'))).toEqual(['running', 'ok', 'waiting'])
  })

  it('says where a pull request’s checks and review stand, from Go’s word for them', () => {
    expect(checksWordsOf(pull(2, 'dependabot', { checksState: 'passing' }))).toBe('checks passing')
    expect(checksWordsOf(pull(2, 'dependabot', { checksState: 'failing' }))).toBe('checks failing')
    expect(checksWordsOf(pull(2, 'dependabot', { checksState: 'running' }))).toBe('checks running')
    expect(checksWordsOf(pull(2, 'dependabot', { checksState: 'none', checks: 'SUCCESS' }))).toBe('')
    expect(checksWordsOf(pull(2, 'dependabot', { checksFailing: true }))).toBe('checks failing')
    expect(pullLine(pull(77, 'fix', { checksState: 'running', review: 'REVIEW_REQUIRED' }))).toBe(
      '#77 · checks running · review required',
    )
    expect(pullLine(pull(77, 'fix'))).toBe('#77')
  })

  it('names a row’s state on its tag, a row the clones alone raise waiting for its clone', () => {
    expect(stateLabelOf(securityRow({ state: 'waiting' }))).toBe('Waiting for GitHub')
    expect(stateLabelOf(blastRow({ state: 'waiting' }))).toBe('Waiting for your clone')
    expect(stateLabelOf(securityRow({ state: 'todo' }))).toBe('To do')
  })

  it('words a fix’s session at work apart from a batch’s claim with none at work', () => {
    const session = {
      id: 's1',
      agent: 'claude' as const,
      active: true,
      needsYou: false,
      ended: false,
      since: '',
      canFocus: true,
      dir: '',
      prompt: '',
      launchedAt: '',
    }

    expect(contextLine(context('fixing', { session }), 'dependabot').text).toBe('An agent session is running')
    expect(
      contextLine(context('fixing', { session: { ...session, active: false, ended: true } }), 'dependabot').text,
    ).toBe('In its batch’s session')
    expect(contextLine(context('fixing'), 'dependabot')).toEqual({ text: 'In its batch’s session', detail: '' })
  })

  it('words what is happening about an alert there, never its state’s tag again', () => {
    expect(pullWords(context('dependabot-open', { pull: pull(12, 'dependabot') }))).toBe('Dependabot #12')
    expect(
      contextLine(context('fix-open', { pull: pull(123, 'fix', { checksState: 'passing' }) }), 'dependabot'),
    ).toEqual({
      text: '#123 · checks passing',
      detail: '',
    })
    expect(
      contextLine(
        context('fix-open', {
          pull: pull(123, 'fix', { review: 'CHANGES_REQUESTED', title: 'fix(deps): bump x/net' }),
        }),
        'dependabot',
      ),
    ).toEqual({ text: '#123 · changes requested', detail: 'fix(deps): bump x/net' })
    expect(contextLine(context('fix-open', { pull: pull(123, 'fix') }), 'dependabot').text).toBe('#123')
    expect(
      contextLine(
        context('dependabot-open', { pull: pull(12, 'dependabot', { checksFailing: true, autoMergePending: true }) }),
        'dependabot',
      ),
    ).toEqual({ text: '#12 · checks failing · auto-merge pending', detail: dependabotInboxWords })
    expect(
      contextLine(
        context('dependabot-open', { pull: pull(2, 'dependabot', { checksState: 'running', itemId: 9 }) }),
        'dependabot',
      ),
    ).toEqual({ text: '#2 · checks running', detail: '' })
    expect(contextLine(context('bumped', { pull: pull(45, 'bump', { bumpsTo: '0.31.0' }) }), 'dependabot').text).toBe(
      '#45 to 0.31.0',
    )
    expect(contextLine(context('waiting', { pull: pull(123, 'fix') }), 'dependabot')).toEqual({
      text: '#123 merged',
      detail: 'GitHub closes the alert on its own',
    })
    expect(contextLine(context('waiting', { pull: pull(123, 'fix') }), 'dependabot', true)).toEqual({
      text: '#123 merged',
      detail: 'GitHub still hasn’t closed the alert after a day',
    })
    expect(contextLine(context('waiting', { pull: pull(31, 'fix') }), 'code-scanning')).toEqual({
      text: '#31 merged',
      detail: 'GitHub closes the alert at its next analysis',
    })
    expect(contextLine(context('resolve', { pull: pull(58, 'fix') }), 'secret-scanning').text).toBe('#58 merged')
    expect(contextLine(context('session', { pull: pull(12, 'dependabot') }), 'dependabot').text).toBe('#12')
    expect(
      contextLine(
        context('dependabot-failed', { dependabotError: { type: 'x', title: 'The update isn’t possible' } }),
        'dependabot',
      ).text,
    ).toBe('The update isn’t possible')
    expect(contextLine(context('dependabot-failed'), 'dependabot').text).toBe('It opened no pull request')
    expect(
      contextLine(context('routine', { routine: { id: 1, name: 'Fix checks', next: 'when they fail' } }), 'dependabot'),
    ).toEqual({ text: '⚡ Fix checks', detail: 'when they fail' })
    expect(contextLine(context('dismissed'), 'dependabot')).toEqual({
      text: 'On this Mac',
      detail: 'GitHub still has it open',
    })
    expect(contextLine(context('snoozed'), 'dependabot').text).toBe('On this Mac')
    expect(contextLine(context('snoozed', { snoozedUntil: '2026-12-01T09:00:00Z' }), 'dependabot').text).toMatch(
      /^On this Mac, until /,
    )
  })

  it('words a row the clones alone raise as GitHub’s alerts and the clone’s commit have it', () => {
    const blast = blastRow().blast
    const first = blast?.requires[0]

    if (blast === null || first === undefined) {
      throw new Error('a row the clones raise has its blast')
    }

    expect(blastLine({ ...blast, alerts: 'enabled' })).toBe('No alert yet, but the clone requires 0.30.0')
    expect(blastLine(blast)).toBe('Dependabot alerts are off here, but the clone requires 0.30.0')
    expect(blastLine({ ...blast, current: false })).toBe(
      'Dependabot alerts are off here, but the clone requires 0.30.0 · clone behind GitHub',
    )
    expect(blastLine({ ...blast, alerts: 'unknown' })).toBe(
      'Dependabot alerts may be off here, but the clone requires 0.30.0',
    )
    expect(blastLine({ ...blast, requires: [] })).toBe(
      'Dependabot alerts are off here, but the clone requires a version it covers',
    )
    expect(blastWhere(blast)).toBe('go.mod requires 0.30.0')
    expect(
      blastWhere({
        ...blast,
        requires: [{ ...first, manifestPath: 'tools/go.mod', version: 'v0.29.0', indirect: true }, first],
      }),
    ).toBe('tools/go.mod requires 0.29.0 · indirect and 1 more go.mod')

    expect(stateLabels['maybe-fixed']).toBe('Clone behind GitHub')
    expect(contextLine(context('maybe-fixed'), 'dependabot').text).toBe(
      'GitHub shows no alert, so it may already be fixed',
    )
    expect(asks('maybe-fixed')).toBe(false)
    expect(blastSentence({ ...blast, alerts: 'enabled', current: false }, 'maybe-fixed')).toMatch(
      /^GitHub shows no alert here, and your clone/,
    )

    expect(stateLabels.behind).toBe('Fixed on GitHub')
    expect(contextLine(context('behind'), 'dependabot').text).toBe('Your clone is behind')
    expect(asks('behind')).toBe(false)
    expect(blastSentence(blast, 'behind')).toBe(
      'GitHub closed its alert here, but your clone still requires a version the advisory covers.',
    )
    expect(blastSentence({ ...blast, current: false }, 'todo')).toBe(
      'Dependabot alerts are off on this repository, so GitHub raises none here, but your clone requires a version the advisory covers. Your clone is behind GitHub’s default branch, whose newer commits may require another version.',
    )

    expect(contextLine(context('waiting', { pull: pull(41, 'fix') }), 'dependabot', false, true)).toEqual({
      text: '#41 merged',
      detail: 'It clears once your clone has fetched it',
    })
    expect(contextLine(context('waiting', { pull: pull(41, 'fix') }), 'dependabot', true, true)).toEqual({
      text: '#41 merged',
      detail: 'Your clone still requires it after a day',
    })
  })

  it('says what a Go advisory learned of the clones without an alert, and what it left out', () => {
    const none = {
      readAt: '2026-11-28T09:00:00Z',
      checked: 0,
      uncloned: [],
      archived: [],
      unread: [],
      rangeProblem: '',
      rangesPartial: false,
    }

    expect(cardBlastLines(none)).toEqual([])
    expect(cardBlastLines({ ...none, checked: 96 })).toEqual([
      'Checked 96 other clones at origin’s default branch, where GitHub shows no alert.',
    ])
    expect(
      cardBlastLines({
        ...none,
        checked: 2,
        uncloned: ['acme-org/infra'],
        archived: ['acme-org/old'],
        unread: ['acme-org/a', 'acme-org/b', 'acme-org/c', 'acme-org/d'],
        rangeProblem: '~> 1.2',
        rangesPartial: true,
      }).slice(1),
    ).toEqual([
      '1 repository has no clone, so it isn’t checked: acme-org/infra.',
      '1 archived repository is left out, as nothing can be fixed there: acme-org/old.',
      '4 repositories couldn’t be checked, as their clones or their Dependabot alerts weren’t read whole: acme-org/a, acme-org/b, acme-org/c and 1 more.',
      'The range “~> 1.2” can’t be read, so no clone is checked against it.',
      'GitHub’s list of the advisory’s versions couldn’t be read whole, so each clone is checked against its alerts’ own.',
    ])
    expect(cardBlastLines({ ...none, unread: ['acme-org/a'] })[1]).toBe(
      '1 repository couldn’t be checked, as its clone or its Dependabot alerts weren’t read whole: acme-org/a.',
    )
  })

  it('leaves a clone behind off the track, which follows the fixes', () => {
    const behind = securityRow({ name: 'site', state: 'behind', context: context('behind') })
    const maybe = securityRow({ name: 'notes', state: 'maybe-fixed', context: context('maybe-fixed') })
    const failed = securityRow({ state: 'dependabot-failed', context: context('dependabot-failed') })

    expect(cardTrack(securityCard({ rows: [failed, behind, maybe] })).map((s) => s.look)).toEqual([
      'none',
      'none',
      'none',
    ])
    expect(cardTrack(securityCard({ rows: [behind, maybe] })).map((s) => s.look)).toEqual(['ok', 'ok', 'ok'])
  })

  it('says a requirement as people read it: an exact version without GitHub’s =, a range as it is', () => {
    expect(requirementWords('= v0.3.7')).toBe('v0.3.7')
    expect(requirementWords('=1.5.0')).toBe('1.5.0')
    expect(requirementWords(' = 2.3.1 ')).toBe('2.3.1')
    expect(requirementWords('0.30.0')).toBe('0.30.0')
    expect(requirementWords('>= 1.0.0, < 1.2.3')).toBe('>= 1.0.0, < 1.2.3')
    expect(requirementWords('< 0.31.0')).toBe('< 0.31.0')
    expect(requirementWords('^4.1.0')).toBe('^4.1.0')
    expect(requirementWords('= 1.0.0, = 1.0.1')).toBe('= 1.0.0, = 1.0.1')
    expect(requirementWords('==1.0')).toBe('==1.0')
    expect(requirementWords('')).toBe('')
    expect(alertWhere(securityAlert({ requirements: '= v0.3.7' }))).toBe('go.mod requires v0.3.7')
    expect(alertWhere(securityAlert({ requirements: '>= 1.0.0, < 1.2.3' }))).toBe('go.mod requires >= 1.0.0, < 1.2.3')
  })

  it('says where an alert is, and never the secret', () => {
    expect(alertWhere(securityAlert())).toBe('go.mod requires 0.30.0')
    expect(alertWhere(securityAlert({ scope: 'development' }))).toBe('go.mod requires 0.30.0 · development')
    expect(
      alertWhere(
        securityAlert({
          manifestPath: '',
          moreLocations: true,
          location: { path: 'config.yml', startLine: 3, endLine: 3, commit: 'abc' },
        }),
      ),
    ).toBe('config.yml:3 and more places')
    expect(alertWhere(securityAlert({ manifestPath: '' }))).toBe('')
    expect(secretFlags(securityAlert({ publiclyLeaked: true, multiRepo: true, pushProtectionBypassed: true }))).toEqual(
      ['Leaked publicly', 'In other repositories', 'Push protection bypassed'],
    )
    expect(
      secretSteps(
        securityCard({ secret: { type: 'github_pat', typeName: 'GitHub PAT', generic: false, provider: 'GitHub' } }),
      ),
    ).toEqual([
      'Revoke it at GitHub',
      'Remove it from the code, never rewriting history',
      'Resolve the alert on GitHub',
    ])
    expect(secretSteps(securityCard())[0]).toBe('Revoke it where it was issued')
  })

  it('finds a card by its key or a page of it, the open list first', () => {
    const view = securityView()
    const net = { tab: 'open', key: 'dependabot:go/golang.org/x/net' }

    expect(findCard(view, 'dependabot:go/golang.org/x/net')).toEqual(net)
    expect(findCard(view, 'code-scanning:CodeQL/go/clear-text-logging')?.tab).toBe('snoozed')
    expect(findCard(view, 'nope')).toBeNull()
    expect(findCardByURL(view, 'https://github.com/acme-org/example-repo/security/dependabot/7')).toEqual(net)
    expect(findCardByURL(view, 'https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')).toEqual(net)
    expect(findCardByURL(view, '')).toBeNull()
    expect(findCardByURL(view, 'https://github.com/elsewhere')).toBeNull()
  })

  it('finds a card in the list asked first, as a card in Snoozed asks for its card by fix there', () => {
    const net = securityCard()
    const view = securityView({ open: [net], snoozed: [{ ...net, snoozedUntil: '2026-06-18T12:00:00Z' }] })

    expect(findCard(view, net.key)?.tab, 'the open list first').toBe('open')
    expect(findCard(view, net.key, 'snoozed')?.tab).toBe('snoozed')
    expect(findCard(view, net.key, 'dismissed')?.tab, 'none there: the open list first').toBe('open')
  })

  it('finds a repository’s card by its key', () => {
    expect(findCard(securityRepoView(), 'repo:acme-org/example-api')).toEqual({
      tab: 'open',
      key: 'repo:acme-org/example-api',
    })
  })

  it('finds the package card an advisory’s card from before is in now, as a banner delivered then names it', () => {
    const advisory = (ghsa: string) => ({
      ghsa,
      cves: [],
      severity: 'high' as const,
      summary: 'Prototype pollution',
      url: `https://github.com/advisories/${ghsa}`,
      patchedVersion: '4.17.21',
      alerts: 1,
    })
    const view = securityView({
      open: [
        securityCard({
          key: 'dependabot:npm/lodash',
          package: securityPackage({
            name: 'lodash',
            advisories: [advisory('GHSA-aaaa-bbbb-cccc'), advisory('GHSA-dddd-eeee-ffff')],
          }),
        }),
      ],
      snoozed: [],
      dismissed: [securityCard()],
    })

    expect(findCard(view, 'dependabot:GHSA-dddd-eeee-ffff')).toEqual({ tab: 'open', key: 'dependabot:npm/lodash' })
    expect(findCard(view, 'dependabot:GHSA-2c6m-9xrv-q8fj')).toEqual({
      tab: 'dismissed',
      key: 'dependabot:go/golang.org/x/net',
    })
    expect(findCard(view, 'dependabot:GHSA-gone-gone-gone')).toBeNull()
  })

  it('says what the sweep learned, and what it can’t read, never as clean', () => {
    expect(capabilityLine(securityStatus())).toMatch(/^Dependabot alerts on 3 of 3 repositories/)
    expect(capabilityLine(securityStatus({ summary: '', sweeping: true }))).toBe('Reading your repositories’ alerts…')
    expect(capabilityLine(securityStatus({ summary: '' }))).toBe('No sweep has read your repositories yet.')
    expect(capabilityLine(null)).toBe('')
    expect(unreadableLine(securityUnreadable({ problem: 'Not accessible' }))).toBe(
      'Code scanning can’t be read on octo-user/notes: Not accessible',
    )
    expect(unreadableLine(securityUnreadable({ list: 'secret-scanning', read: 'needs-scope' }))).toBe(
      'Secret scanning can’t be read on octo-user/notes',
    )
    expect(adminOnlyRepos(securityStatus())).toEqual([])
    expect(
      adminOnlyRepos(
        securityStatus({
          adminOnly: [
            securityUnreadable({ name: 'a', list: 'secret-scanning' }),
            securityUnreadable({ name: 'a', list: 'generic-secrets' }),
            securityUnreadable({ name: 'b', list: 'secret-scanning' }),
          ],
        }),
      ),
    ).toEqual(['octo-user/a', 'octo-user/b'])
    expect(warningsLine([securityUnreadable({ problem: 'Not accessible' })], [])).toBe(
      'Code scanning can’t be read on 1 repository',
    )
    expect(
      warningsLine(
        [
          securityUnreadable({ name: 'a' }),
          securityUnreadable({ name: 'a', list: 'secret-scanning' }),
          securityUnreadable({ name: 'b' }),
        ],
        [{ kind: 'secret-scanning' }],
      ),
    ).toBe('Code scanning and secret scanning can’t be read on 2 repositories · Secret scanning needs another scope')
    expect(rowAdminOnlyLine([])).toBe('')
    expect(rowAdminOnlyLine(['secret-scanning'])).toBe(
      'Secret scanning alerts are shown only to the repository’s admins, so what is open there isn’t known.',
    )
    expect(badgeTitle(0, 0)).toBe('Nothing open')
    expect(badgeTitle(4, 0)).toBe('4 repositories with open alerts')
    expect(badgeTitle(1, 1)).toBe('1 repository with open alerts · 1 needs you')
    expect(badgeTitle(3, 2)).toBe('3 repositories with open alerts · 2 need you')
  })
})

describe('a whole repository’s triage', () => {
  it('counts the alerts the cards hold on a repository, each once, and names them in its toast', () => {
    const shared = securityAlert({ key: 'dependabot:acme-org/example-repo#1' })
    const cards = [
      securityCard({}, [shared, securityAlert({ key: 'dependabot:acme-org/example-repo#2', number: 2 })]),
      securityCard({ key: 'code-scanning:CodeQL/go/a', kind: 'code-scanning' }, [
        securityAlert({ key: 'code-scanning:acme-org/example-repo#3', number: 3 }),
      ]),
      securityCard({ key: 'other', rows: [securityRow({ name: 'other-repo' })] }),
      // The Repo order shows a card's row once per repository: its alerts count once.
      securityCard({}, [shared]),
    ]

    expect(alertsOnRepo(cards, 'acme-org/example-repo')).toBe(3)
    expect(alertsOnRepo(cards, 'acme-org/other-repo')).toBe(1)
    expect(alertsOnRepo(cards, 'acme-org/unknown-repo')).toBe(0)
    expect(repoTriageName('acme-org/example-repo', 52)).toBe('52 alerts on acme-org/example-repo')
    expect(repoTriageName('acme-org/example-repo', 1)).toBe('1 alert on acme-org/example-repo')
    expect(repoTriageName('acme-org/example-repo', 0)).toBe('acme-org/example-repo')
  })
})

import { describe, expect, it } from 'vitest'

import type { Prompt, RepoTarget, SecurityCard, SecurityRow } from '../platform'
import {
  agents,
  alertDefaults,
  blastRow,
  codexAgent,
  prompt,
  repoTarget,
  securityAlert,
  securityCard,
  rowUnitsOf,
  securityPackage,
  securityPull,
  securityRow,
  securityView,
} from '../test/fixtures'
import {
  agentsLine,
  batchable,
  fixable,
  fixCard,
  fixName,
  fixPrompts,
  fixRows,
  openLabel,
  profilesLine,
  providerOf,
  readsSecret,
  revokedFor,
  revokeLabel,
  revokeWhy,
  rowBatch,
  stoppedReport,
} from './securityFix'

// advisoryAt is an advisory of a package's card, ghsa, first fixed in patched.
function advisoryAt(ghsa: string, patched: string) {
  return {
    ghsa,
    cves: [],
    severity: 'high' as const,
    summary: `A flaw ${ghsa} fixes`,
    url: `https://github.com/advisories/${ghsa}`,
    patchedVersion: patched,
    alerts: 1,
  }
}

// on is repo's target, its launch landing on profile from source, in agent.
function on(repo: string, profile: string, source: 'app' | 'org' | 'repo' | 'prompt', agent = 'claude'): RepoTarget {
  const target = repoTarget(repo)

  if (target.resolution === null) {
    return target
  }

  return {
    ...target,
    resolution: {
      ...target.resolution,
      agent: agent === 'codex' ? codexAgent() : target.resolution.agent,
      profile: { value: profile, source, inherited: profile, inheritedSource: source },
    },
  }
}

describe('fixRows', () => {
  it('puts the repository first named first, whatever its case, and keeps the rest in order', () => {
    const rows = [securityRow({ name: 'a' }), securityRow({ name: 'b' }), securityRow({ name: 'c' })]

    expect(fixRows(rows, 'Acme-Org/C').map((r) => r.repo)).toEqual(['acme-org/c', 'acme-org/a', 'acme-org/b'])
    expect(fixRows(rows, 'acme-org/missing').map((r) => r.repo)).toEqual(['acme-org/a', 'acme-org/b', 'acme-org/c'])
  })

  it('names the first, worst alert of each row as the one its launch fixes, and leaves out a row with none', () => {
    const rows = [securityRow({ name: 'a' }), securityRow({ name: 'empty' }, [])]

    expect(fixRows(rows, '').map((r) => r.key)).toEqual(['dependabot:acme-org/example-repo#7'])
    expect(fixRows(rows, '')[0]?.alert?.number).toBe(7)
  })

  it('names, on a package’s row of several advisories, the alert whose fix is the highest version', () => {
    const pkg = securityPackage({
      name: 'lodash',
      to: '4.17.21',
      advisories: [
        { ...advisoryAt('GHSA-aaaa-aaaa-aaaa', '4.17.12'), severity: 'critical' },
        advisoryAt('GHSA-bbbb-bbbb-bbbb', '4.17.21'),
        advisoryAt('GHSA-cccc-cccc-cccc', '4.17.9'),
      ],
    })
    const rows = [
      securityRow({ name: 'web' }, [
        securityAlert({
          key: 'dependabot:acme-org/web#1',
          number: 1,
          severity: 'critical',
          ghsa: 'GHSA-aaaa-aaaa-aaaa',
        }),
        securityAlert({ key: 'dependabot:acme-org/web#3', number: 3, ghsa: 'GHSA-cccc-cccc-cccc' }),
        securityAlert({ key: 'dependabot:acme-org/web#2', number: 2, ghsa: 'GHSA-bbbb-bbbb-bbbb' }),
      ]),
      securityRow({ name: 'tools' }, [
        securityAlert({ key: 'dependabot:acme-org/tools#5', number: 5, ghsa: 'GHSA-cccc-cccc-cccc' }),
        securityAlert({ key: 'dependabot:acme-org/tools#4', number: 4, ghsa: 'GHSA-aaaa-aaaa-aaaa' }),
      ]),
    ]

    expect(fixRows(rows, '', pkg).map((r) => r.key)).toEqual([
      'dependabot:acme-org/web#2',
      'dependabot:acme-org/tools#4',
    ])
    expect(
      fixRows(rows, '').map((r) => r.key),
      'without its package, the worst, as any other card’s row',
    ).toEqual(['dependabot:acme-org/web#1', 'dependabot:acme-org/tools#5'])
  })

  it('compares the fixes as versions, never as text, and falls back where they don’t compare', () => {
    const pkgOf = (...advisories: ReturnType<typeof advisoryAt>[]) =>
      securityPackage({ ecosystem: 'NPM', name: 'example-lib', to: '', advisories })
    const row = securityRow({ name: 'web' }, [
      securityAlert({ key: 'dependabot:acme-org/web#1', number: 1, severity: 'critical', ghsa: 'GHSA-aaaa-aaaa-aaaa' }),
      securityAlert({ key: 'dependabot:acme-org/web#2', number: 2, ghsa: 'GHSA-bbbb-bbbb-bbbb' }),
    ])
    const keyOf = (pkg: SecurityCard['package']) => fixRows([row], '', pkg)[0]?.key

    // As text, 2.0.0-rc.1 sorts past 2.0.0; as versions, the release is the later.
    expect(
      keyOf(pkgOf(advisoryAt('GHSA-aaaa-aaaa-aaaa', '2.0.0-rc.1'), advisoryAt('GHSA-bbbb-bbbb-bbbb', '2.0.0'))),
    ).toBe('dependabot:acme-org/web#2')
    expect(
      keyOf(pkgOf(advisoryAt('GHSA-aaaa-aaaa-aaaa', 'v2.0.0'), advisoryAt('GHSA-bbbb-bbbb-bbbb', '1.9.0'))),
      'a leading v aside',
    ).toBe('dependabot:acme-org/web#1')
    expect(
      keyOf(pkgOf(advisoryAt('GHSA-aaaa-aaaa-aaaa', '1.0.post1'), advisoryAt('GHSA-bbbb-bbbb-bbbb', '1.2.0'))),
      'where one doesn’t read as a version, the highest that does',
    ).toBe('dependabot:acme-org/web#2')
    expect(
      keyOf(pkgOf(advisoryAt('GHSA-aaaa-aaaa-aaaa', ''), advisoryAt('GHSA-bbbb-bbbb-bbbb', ''))),
      'with no fix at all, the worst',
    ).toBe('dependabot:acme-org/web#1')
  })

  it('names what a row’s clone raises beside its alerts when its fix is the furthest', () => {
    const pkg = securityPackage({
      to: '0.33.0',
      advisories: [
        advisoryAt('GHSA-2c6m-9xrv-q8fj', '0.31.0'),
        { ...advisoryAt('GHSA-r4d2-us00-xnet', '0.33.0'), alerts: 0 },
      ],
    })
    const raised = blastRow({ name: 'example-repo' }).blast
    const row = securityRow({
      raised:
        raised === null
          ? null
          : {
              ...raised,
              key: 'dependabot:acme-org/example-repo@GHSA-r4d2-us00-xnet',
              advisories: ['GHSA-r4d2-us00-xnet'],
              requires: raised.requires.map((q) => ({ ...q, vulnerableRange: '< 0.33.0', patchedVersion: '0.33.0' })),
            },
    })

    const [fix] = fixRows([row], '', pkg)
    expect(fix?.key, 'its launch bumps as far as the clone needs').toBe(
      'dependabot:acme-org/example-repo@GHSA-r4d2-us00-xnet',
    )
    expect(fix?.alert?.key, 'and the dialog still says it by its alert').toBe('dependabot:acme-org/example-repo#7')
    expect(fixRows([{ ...row, raised: null }], '', pkg)[0]?.key, 'without it, its alert').toBe(
      'dependabot:acme-org/example-repo#7',
    )
  })

  it('names a row the clones alone raise of two advisories by its own key, its furthest fix’s', () => {
    const two = blastRow({ name: 'quiet' })
    const blast = two.blast === null ? null : { ...two.blast, key: 'dependabot:acme-org/quiet@GHSA-r4d2-us00-xnet' }
    const row = {
      ...two,
      blast: blast === null ? null : { ...blast, advisories: ['GHSA-2c6m-9xrv-q8fj', 'GHSA-r4d2-us00-xnet'] },
    }
    const pkg = securityPackage({
      to: '0.33.0',
      advisories: [advisoryAt('GHSA-2c6m-9xrv-q8fj', '0.31.0'), advisoryAt('GHSA-r4d2-us00-xnet', '0.33.0')],
    })

    expect(fixRows([row], '', pkg).map((r) => [r.key, r.alert])).toEqual([
      ['dependabot:acme-org/quiet@GHSA-r4d2-us00-xnet', null],
    ])
  })

  it('names a row the clones alone raise by its own key, ticked to do, and holds one behind', () => {
    const behind = blastRow({
      name: 'site',
      state: 'behind',
      context: { state: 'behind', pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
    })
    const maybe = blastRow({
      name: 'notes',
      state: 'maybe-fixed',
      context: {
        state: 'maybe-fixed',
        pull: null,
        session: null,
        routine: null,
        dependabotError: null,
        snoozedUntil: '',
      },
    })
    const rows = fixRows([blastRow(), behind, maybe], '')

    expect(rows.map((r) => [r.key, r.alert, r.tickable, r.ticked])).toEqual([
      ['dependabot:acme-org/billing@GHSA-2c6m-9xrv-q8fj', null, true, true],
      ['dependabot:acme-org/site@GHSA-2c6m-9xrv-q8fj', null, false, false],
      ['dependabot:acme-org/notes@GHSA-2c6m-9xrv-q8fj', null, true, false],
    ])
    expect(rows[1]?.reason).toBe('Fixed on GitHub: fetch your clone, and the row clears')
    expect(rows[2]?.reason).toBe(
      'Your clone is behind GitHub, which shows no alert, so it may already be fixed: fetch it, or tick it to fix it anyway',
    )
    expect(fixRows([blastRow(), maybe], 'acme-org/notes')[0]).toMatchObject({ repo: 'acme-org/notes', ticked: true })
  })

  it('says a row the clones raise waits for its clone, not GitHub, once its fix merged', () => {
    const pull = securityPull({ state: 'merged', by: 'fix' })
    const waiting = (stillWaiting: boolean) =>
      fixRows(
        [
          blastRow({
            state: 'waiting',
            stillWaiting,
            context: { state: 'waiting', pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
          }),
        ],
        '',
      )[0]

    expect(waiting(false)?.reason).toBe('#123 merged: it clears once your clone has fetched it')
    expect(waiting(false)?.tickable).toBe(false)
    expect(waiting(true)?.reason).toBe(
      '#123 merged a day ago and your clone still requires it: fetch it, or tick it to fix it again',
    )
  })
})

describe('fixable', () => {
  it('holds only a row an agent or a routine is on now, Dependabot’s open, a merge closing, or a secret to resolve', () => {
    const at = (state: SecurityRow['state'], stillWaiting = false) =>
      fixable(
        securityRow({
          state,
          stillWaiting,
          context: { state, pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
        }),
      )

    const held = ['fixing', 'session', 'routine', 'dependabot-open', 'waiting', 'resolve'] as const
    const free = ['todo', 'dependabot-failed', 'fix-open', 'bumped', 'maybe-fixed', 'snoozed', 'dismissed'] as const

    expect(held.filter((state) => at(state))).toEqual([])
    expect(free.filter((state) => !at(state))).toEqual([])

    expect(at('waiting', true)).toBe(true)
  })
})

describe('stoppedReport', () => {
  it('sums up what started and what didn’t, and is quiet only when all of it started', () => {
    expect(stoppedReport([{ repo: 'acme-org/a', kind: 'started', message: '' }], [])).toEqual({
      text: 'Fix stopped when its dialog closed: 1 started.',
      detail: 'Started: acme-org/a.',
      tone: 'success',
    })
    expect(stoppedReport([], ['acme-org/a'])).toEqual({
      text: 'Fix stopped when its dialog closed: 1 not started.',
      detail: 'Not started, still to do: acme-org/a.',
      tone: 'warning',
    })
    expect(stoppedReport([{ repo: 'acme-org/a', kind: 'started', message: 'It couldn’t be recorded.' }], []).tone).toBe(
      'warning',
    )
    expect(stoppedReport([], []).text).toBe('Fix stopped when its dialog closed: nothing started.')
  })
})

describe('fixCard', () => {
  it('gathers a card’s repositories from every list, the open ones first, each once', () => {
    const open = securityCard({ rows: [securityRow({ name: 'api' })] })
    const snoozed = securityCard({
      rows: [securityRow({ name: 'api' }), securityRow({ name: 'web', state: 'snoozed' })],
    })
    const view = securityView({ open: [open], snoozed: [snoozed], dismissed: [] })

    expect(fixCard(view, open.key)?.rows.map((r) => `${r.name}:${r.state}`)).toEqual(['api:todo', 'web:snoozed'])
    expect(fixCard(view, 'dependabot:GHSA-gone')).toBeNull()
  })
})

describe('profilesLine', () => {
  it('sums up where each repository’s own defaults land it', () => {
    expect(
      profilesLine([
        on('acme-org/a', 'default', 'app'),
        on('acme-org/b', 'default', 'app'),
        on('acme-org/c', 'work', 'org'),
        on('acme-org/d', 'review', 'repo'),
        on('acme-org/e', 'night', 'prompt'),
        on('acme-org/f', 'personal', 'app'),
      ]),
    ).toBe(
      '2 on your default profile, 1 on acme-org’s work profile, 1 on acme-org/d’s review profile, ' +
        '1 on the prompt’s night profile, 1 on your default profile, personal',
    )
  })

  it('says one repository’s alone, and nothing for none', () => {
    expect(profilesLine([on('acme-org/a', 'work', 'org')])).toBe('On acme-org’s work profile')
    expect(profilesLine([])).toBe('')
    expect(profilesLine([{ ...repoTarget(), resolution: null, problem: 'No.' }])).toBe('')
  })
})

describe('agents and the button', () => {
  it('names the agent on the button when one launches them all, and sums them up otherwise', () => {
    const both = [on('acme-org/a', 'default', 'app'), on('acme-org/b', 'default', 'app', 'codex')]

    expect(agentsLine(both, agents())).toBe('1 in Claude, 1 in Codex')
    expect(agentsLine(both.slice(0, 1), agents())).toBe('')
    expect(openLabel(3, ['Claude'])).toBe('Open 3 in Claude')
    expect(openLabel(2, ['Claude', 'Codex'])).toBe('Open 2')
    expect(openLabel(0, [])).toBe('Open 0')
  })

  it('names the company whose models each agent runs, from the registry', () => {
    expect(providerOf(agents(), 'claude')).toBe('Anthropic')
    expect(providerOf(agents(), 'codex')).toBe('OpenAI')
    expect(readsSecret('OpenAI')).toBe(
      'The agent reads the file that holds the secret, so OpenAI will see it. Revoke it first.',
    )
    expect(readsSecret('')).toBe(
      'The agent reads the file that holds the secret, so the agent’s provider will see it. Revoke it first.',
    )
  })
})

describe('the leaked secret’s revoke box', () => {
  const card = securityCard({
    kind: 'secret-scanning',
    secret: { type: 'stripe_api_key', typeName: 'Stripe API Key', generic: false, provider: 'Stripe' },
  })

  it('is ticked for the user only once the provider says the secret no longer works', () => {
    expect(revokedFor('inactive')).toBe(true)
    expect(revokedFor('active')).toBe(false)
    expect(revokedFor('unknown')).toBe(false)
  })

  it('names the type and the provider, or its provider', () => {
    expect(revokeLabel(card)).toBe('I revoked this Stripe API Key at Stripe')
    expect(
      revokeLabel({ ...card, secret: { type: 'password', typeName: 'Password', generic: true, provider: '' } }),
    ).toBe('I revoked this Password at its provider')
  })

  it('says why it is as it starts', () => {
    expect(revokeWhy('inactive', card)).toBe('Stripe says it no longer works, so this is ticked for you.')
    expect(revokeWhy('active', card)).toBe('Stripe says it still works: revoke it there before an agent reads it.')
    expect(revokeWhy('unknown', { ...card, secret: null })).toBe(
      'Its provider can’t say whether it still works: revoke it to be sure.',
    )
  })
})

describe('fixName', () => {
  const alertPrompt = (id: number, nickname: string, kinds: Prompt['alertKinds']) =>
    prompt({ id, nickname, appliesTo: 'alert', alertKinds: kinds })
  const library = [
    prompt(),
    alertPrompt(7, 'Bump it', ['dependabot']),
    alertPrompt(8, 'Fix security alert', ['dependabot', 'code-scanning']),
    { ...alertPrompt(9, 'Thanks', ['dependabot']), purpose: 'reply' as const },
  ]

  it('names the kind’s default prompt, which the Fix dialog opens on', () => {
    expect(fixName(library, { kind: 'dependabot' }, alertDefaults({ dependabot: 8 }))).toBe('Fix security alert')
  })

  it('names the first prompt covering the kind when its default is not one, never a reply', () => {
    expect(fixName(library, { kind: 'dependabot' }, alertDefaults())).toBe('Bump it')
    expect(fixName(library, { kind: 'code-scanning' }, alertDefaults({ codeScanning: 7 }))).toBe('Fix security alert')
  })

  it('names nothing for a kind no prompt covers', () => {
    expect(fixName(library, { kind: 'secret-scanning' }, alertDefaults())).toBe('')
    expect(fixName([], { kind: 'dependabot' }, alertDefaults())).toBe('')
  })

  it('names a prompt that fixes every alert of a row at once first, the batch path, but for a leaked secret', () => {
    const batch = { ...alertPrompt(10, 'Fix repo alerts', ['dependabot', 'code-scanning']), batch: true }
    const secrets = { ...alertPrompt(11, 'Remove them all', ['secret-scanning']), batch: true }

    expect(fixName([...library, batch], { kind: 'dependabot' }, alertDefaults({ dependabot: 8 }))).toBe(
      'Fix repo alerts',
    )
    expect(fixName([batch], { kind: 'code-scanning' }, alertDefaults())).toBe('Fix repo alerts')
    expect(fixName([secrets], { kind: 'secret-scanning' }, alertDefaults())).toBe('')
  })
})

describe('fixPrompts', () => {
  it('offers the batch prompts first, then those for one alert, the kind’s default first', () => {
    const one = prompt({ id: 7, appliesTo: 'alert', alertKinds: ['dependabot'] })
    const preferred = prompt({ id: 8, appliesTo: 'alert', alertKinds: ['dependabot'] })
    const batch = prompt({ id: 10, appliesTo: 'alert', alertKinds: ['dependabot'], batch: true })

    expect(
      fixPrompts([one, preferred, batch], { kind: 'dependabot' }, alertDefaults({ dependabot: 8 })).map((p) => p.id),
    ).toEqual([10, 8, 7])
  })
})

describe('the batch path', () => {
  it('takes the rows to do, Dependabot couldn’t, or a clone that may be fixed, never one under way', () => {
    expect(['todo', 'dependabot-failed', 'maybe-fixed'].map((state) => batchable({ state } as never))).toEqual([
      true,
      true,
      true,
    ])
    expect(['fixing', 'fix-open', 'snoozed', 'waiting'].map((state) => batchable({ state } as never))).toEqual([
      false,
      false,
      false,
      false,
    ])
  })

  it('names every alert of a row’s units to do, or the row the clones alone raise by its own key', () => {
    const row = securityRow({}, [
      securityAlert({ key: 'dependabot:acme-org/example-repo#7' }),
      securityAlert({ key: 'dependabot:acme-org/example-repo#8', number: 8 }),
    ])

    expect(rowBatch(row, securityCard())).toEqual({
      keys: ['dependabot:acme-org/example-repo#7', 'dependabot:acme-org/example-repo#8'],
      leftOut: [],
    })
    expect(rowBatch(blastRow(), securityCard())).toEqual({
      keys: ['dependabot:acme-org/billing@GHSA-2c6m-9xrv-q8fj'],
      leftOut: [],
    })
  })

  // lodash is a package card whose advisory GHSA-lodash-0001 is fixed in 4.17.21 and whose
  // GHSA-lodash-0002 has no fix released yet, its web/ alert of the first, its tools/ alert of
  // the second, each its own fix unit, as Go makes one per package and manifest.
  const lodash = () => {
    const web = securityAlert({
      key: 'dependabot:acme-org/example-repo#1',
      number: 1,
      ghsa: 'GHSA-lodash-0001',
      manifestPath: 'web/package.json',
    })
    const tools = securityAlert({
      key: 'dependabot:acme-org/example-repo#2',
      number: 2,
      ghsa: 'GHSA-lodash-0002',
      manifestPath: 'tools/package.json',
    })
    const advisory = (ghsa: string, patchedVersion: string) => ({
      ghsa,
      cves: [],
      severity: 'high' as const,
      summary: 'Prototype pollution',
      url: `https://github.com/advisories/${ghsa}`,
      patchedVersion,
      alerts: 1,
    })
    const card = securityCard({
      key: 'dependabot:npm/lodash',
      title: 'lodash',
      package: securityPackage({
        ecosystem: 'npm',
        name: 'lodash',
        to: '4.17.21',
        advisories: [advisory('GHSA-lodash-0001', '4.17.21'), advisory('GHSA-lodash-0002', '')],
      }),
    })

    return { web, tools, card }
  }

  it('names a rule’s unit, which always has a fix, and a unit the clones alone raise beside the alerts by its key', () => {
    const rule = securityCard({ kind: 'code-scanning', title: 'Clear-text logging', package: null })
    const alert = securityAlert({ key: 'code-scanning:acme-org/example-repo#4', number: 4 })
    const raised = blastRow().blast

    expect(rowBatch(securityRow({}, [alert]), rule)).toEqual({
      keys: ['code-scanning:acme-org/example-repo#4'],
      leftOut: [],
    })

    const beside = securityRow(
      {
        raised: raised === null ? null : { ...raised, key: 'dependabot:acme-org/example-repo@GHSA-r' },
        units: [...rowUnitsOf([securityAlert()]), ...rowUnitsOf([], ['GHSA-r'])],
      },
      [securityAlert()],
    )

    expect(rowBatch(beside, securityCard()).keys).toEqual([
      'dependabot:acme-org/example-repo#7',
      'dependabot:acme-org/example-repo@GHSA-r',
    ])
  })

  it('takes a row whose units Go doesn’t name whole: its alerts, what its clone raises, or its own key', () => {
    const raised = blastRow().blast
    const row = securityRow(
      { raised: raised === null ? null : { ...raised, key: 'dependabot:acme-org/example-repo@GHSA-r' }, units: [] },
      [securityAlert({ key: 'dependabot:acme-org/example-repo#7' })],
    )

    expect(rowBatch(row, securityCard()).keys).toEqual([
      'dependabot:acme-org/example-repo#7',
      'dependabot:acme-org/example-repo@GHSA-r',
    ])
    expect(rowBatch({ ...blastRow(), units: [] }, securityCard()).keys).toEqual([
      'dependabot:acme-org/billing@GHSA-2c6m-9xrv-q8fj',
    ])
  })

  it('leaves out a unit with no fix released, and one already under way, saying why', () => {
    const { web, tools, card } = lodash()
    const row = securityRow({ units: [...rowUnitsOf([web]), ...rowUnitsOf([tools])] }, [web, tools])

    expect(rowBatch(row, card)).toEqual({
      keys: ['dependabot:acme-org/example-repo#1'],
      leftOut: ['No fix released yet for lodash in tools/package.json'],
    })

    const going = securityRow({ units: [...rowUnitsOf([web], [], 'fix-open'), ...rowUnitsOf([tools])] }, [web, tools])

    expect(rowBatch(going, card)).toEqual({
      keys: [],
      leftOut: [
        'lodash in web/package.json is already under way (PR open)',
        'No fix released yet for lodash in tools/package.json',
      ],
    })
  })
})

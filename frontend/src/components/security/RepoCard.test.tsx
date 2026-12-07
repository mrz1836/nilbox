import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityTab } from '../../lib/security'
import type { SecurityPull, SecurityRepoCard, SecurityUnit } from '../../platform'
import { renderAt } from '../../test/clock'
import { agents, securityPull, securityRepoCard, securityUnit } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { RepoCardView } from './RepoCard'
import type { SecurityActions } from './SecurityRow'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// actions are a card's actions, each a mock.
function actions(overrides: Partial<SecurityActions> = {}): SecurityActions {
  return {
    agents: agents(),
    snoozeDays: 3,
    onSnoozeSettings: vi.fn(),
    onCopyLink: vi.fn(),
    cloneWhere: '~/projects',
    samples: false,
    onSnooze: vi.fn(),
    onDismiss: vi.fn(),
    onRestore: vi.fn(),
    onOpenPull: vi.fn(),
    onClone: vi.fn(() => Promise.resolve('')),
    ...overrides,
  }
}

// showCard draws card in tab with act.
function showCard(card: SecurityRepoCard, act = actions(), tab: SecurityTab = 'open') {
  renderAt(
    <ul>
      <RepoCardView card={card} tab={tab} actions={act} />
    </ul>,
  )

  return act
}

// cardOf is the card drawn for owner/name.
function cardOf(name = 'acme-org/example-api'): HTMLElement {
  return screen.getByRole('listitem', { name })
}

// rule is a code scanning unit of CodeQL's rule id, raising counts, in state.
function rule(id: string, counts: Partial<SecurityUnit['counts']>, overrides: Partial<SecurityUnit> = {}) {
  const full = { critical: 0, high: 0, medium: 0, low: 0, ...counts }
  const alerts = full.critical + full.high + full.medium + full.low

  return securityUnit({
    key: `code-scanning:CodeQL:${id}`,
    kind: 'code-scanning',
    label: id,
    group: 'code-scanning:CodeQL',
    card: `code-scanning:CodeQL/${id}`,
    alsoIn: 0,
    ecosystem: '',
    package: '',
    manifest: '',
    manifests: [],
    scope: '',
    to: '',
    tool: 'CodeQL',
    rule: id,
    ruleName: 'Database query built from user-controlled sources',
    places: alerts,
    fileCount: 2,
    alertCount: alerts,
    counts: full,
    severity: full.critical > 0 ? 'critical' : full.high > 0 ? 'high' : full.medium > 0 ? 'medium' : 'low',
    ...overrides,
  })
}

// secret is a leaked secret's unit, critical, fixed alone.
function secret(): SecurityUnit {
  return securityUnit({
    key: 'secret:9',
    kind: 'secret-scanning',
    label: 'Generic API key',
    group: 'secret-scanning',
    card: 'secret-scanning:acme-org/example-api#9',
    alsoIn: 0,
    ecosystem: '',
    package: '',
    manifest: '',
    manifests: [],
    scope: '',
    to: '',
    secretType: 'generic_api_key',
    secretTypeName: 'Generic API key',
    where: { path: 'deploy/staging.env', startLine: 4, endLine: 4, commit: '' },
    alertCount: 1,
    counts: { critical: 1, high: 0, medium: 0, low: 0 },
    severity: 'critical',
    batchable: false,
  })
}

// pullOpen is a context whose pull request, the fix's, is open.
function pullOpen(pull: SecurityPull): SecurityUnit['context'] {
  return { state: 'fix-open', pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' }
}

describe('RepoCardView', () => {
  it('draws the inbox card’s anatomy: the edge, the mark, the story, the byline, the kinds, and the severity bar', () => {
    showCard(
      securityRepoCard({ oldestAt: '2026-05-26T12:00:00Z' }, [
        securityUnit(),
        securityUnit({ key: 'dependabot:npm:minimist:web/package.json', label: 'minimist', package: 'minimist' }),
        rule('go/sql-injection', { critical: 1, medium: 2 }),
      ]),
    )

    const card = cardOf()
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(card.querySelector('[data-edge]')).toHaveClass('bg-accent')
    expect(card.querySelector('[data-mark]')).toHaveTextContent('EA')
    expect(within(card).getByRole('button', { name: 'acme-org/example-api' })).toHaveAttribute('aria-expanded', 'false')
    expect(card).toHaveTextContent('3 fixes to do')
    expect(card.querySelector('[data-line]')).toHaveTextContent('7 alerts · worst critical · oldest 2w')
    expect(within(card).getByTitle('4 Dependabot alerts')).toHaveTextContent('4')
    expect(within(card).getByTitle('3 code scanning alerts')).toHaveTextContent('3')
    expect(within(card).getByRole('img', { name: '1 critical · 4 high · 2 medium' })).toBeInTheDocument()
    expect(card.querySelector('[data-severity]')).toHaveTextContent('142')
    expect(within(card).getByRole('button', { name: 'Show' })).toHaveAttribute('data-verb', 'show')
    // Nothing unusual, so no chip.
    expect(card.querySelector('[data-chips]')).toBeNull()
  })

  it('chips only what is unusual: a leaked secret and a repository not cloned', () => {
    showCard(securityRepoCard({ cloned: false, pinned: true }, [securityUnit(), secret()]))

    const chips = cardOf().querySelector<HTMLElement>('[data-chips]')
    expect(chips).toHaveTextContent('1 leaked secretNot cloned')
    expect(within(chips as HTMLElement).getByTitle('Not cloned: a fix clones it into ~/projects first')).toBeVisible()
    expect(within(cardOf()).getByTitle('Pinned')).toBeInTheDocument()
  })

  it('says an agent at work in the agent’s color, with what is still to do', () => {
    showCard(
      securityRepoCard({ edge: 'agent', fixing: 1, toDo: 1 }, [
        securityUnit({ state: 'fixing', batchable: false }),
        rule('go/sql-injection', { high: 1 }),
      ]),
    )

    const card = cardOf()
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'agent')
    expect(card).toHaveTextContent('1 fixing')
    expect(card.querySelector('[data-line]')).toHaveTextContent('1 to do · 3 alerts · worst high')
    expect(within(card).getByRole('button', { name: 'Show' })).not.toHaveClass('bg-accent')
  })

  it('opens the pull request a card waits on, in the review sheet while the inbox holds it', async () => {
    const pull = securityPull({ number: 88, itemId: 41, repo: 'acme-org/example-api' })
    const act = showCard(
      securityRepoCard({ edge: 'waiting', toDo: 0, asks: false, pulls: [88] }, [
        securityUnit({ state: 'fix-open', context: pullOpen(pull), batchable: false }),
      ]),
    )

    const card = cardOf()
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'waiting')
    expect(card).toHaveTextContent('PR #88 open')
    expect(card.querySelector('[data-line]')).toHaveTextContent('1 fix · 2 alerts · they close when it merges')
    // Nothing is left to batch, so the agent's slot is empty.
    expect(card.querySelector('[data-fix-split]')).toBeNull()

    await userEvent.click(within(card).getByRole('button', { name: 'Open #88' }))

    expect(act.onOpenPull).toHaveBeenCalledExactlyOnceWith(pull)
  })

  it('opens on GitHub a pull request no unit says more of', async () => {
    showCard(securityRepoCard({ edge: 'waiting', pulls: [91] }, [securityUnit({ state: 'waiting' })]))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Open #91 on GitHub' }))

    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/acme-org/example-api/pull/91')
  })

  it('says Waiting for GitHub while no pull request is open', () => {
    showCard(securityRepoCard({ edge: 'waiting', pulls: [] }, [securityUnit({ state: 'waiting' })]))

    expect(cardOf()).toHaveTextContent('Waiting for GitHub')
    expect(within(cardOf()).getByRole('button', { name: 'Show' })).toBeInTheDocument()
  })

  it('brings a repository its own triage set aside back from its primary, and says when it comes back', async () => {
    const act = showCard(securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' }), actions(), 'snoozed')

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'none')
    expect(cardOf()).toHaveTextContent('Back')
    expect(cardOf().querySelector('[data-line]')).toHaveTextContent('1 fix · 2 alerts · worst high')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Unsnooze' }))

    expect(act.onRestore).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'repo', key: 'acme-org/example-api' }],
      'acme-org/example-api',
      true,
    )
  })

  it('restores a repository dismissed whole, and shows one set aside alert by alert', async () => {
    const act = showCard(
      securityRepoCard({ edge: 'none', dismissedAt: '2026-06-10T09:00:00Z' }),
      actions(),
      'dismissed',
    )

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Restore' }))

    expect(act.onRestore).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'repo', key: 'acme-org/example-api' }],
      'acme-org/example-api',
      false,
    )
  })

  it('says Dismissed and offers Show for a repository its own triage didn’t set aside', () => {
    showCard(securityRepoCard({ edge: 'none' }), actions(), 'dismissed')

    expect(cardOf()).toHaveTextContent('Dismissed')
    expect(within(cardOf()).getByRole('button', { name: 'Show' })).toBeInTheDocument()
  })

  it('sets the whole repository aside from its quiet controls, naming its alerts', async () => {
    const act = showCard(securityRepoCard(), actions({ repoAlerts: () => 2 }))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Dismiss every alert on acme-org/example-api' }))

    expect(act.onDismiss).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'repo', key: 'acme-org/example-api' }],
      '2 alerts on acme-org/example-api',
    )
  })

  it('offers no fix until the tab hands one', () => {
    showCard(securityRepoCard())

    expect(cardOf().querySelector('[data-fix-split]')).toBeNull()
  })

  it('fixes every fix it may batch in one session, or a scope from its ▾, each counted, never the secret', async () => {
    const onFixRepo = vi.fn()
    const card = securityRepoCard({}, [
      securityUnit(),
      securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs', severity: 'medium' }),
      rule('go/sql-injection', { critical: 1 }),
      secret(),
    ])
    showCard(card, actions({ onFixRepo }))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Fix 3 in one session…' }))

    expect(onFixRepo).toHaveBeenCalledExactlyOnceWith(card, 'all')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Fix options' }))

    const menu = within(screen.getByRole('menu', { name: 'Fix options' }))
    expect(menu.getAllByRole('menuitem').map((i) => i.textContent)).toEqual([
      'Critical & high, 2 fixes',
      'Dependabot only, 2 fixes',
      'Code scanning only, 1 fix',
      'Choose…',
    ])

    await userEvent.click(menu.getByRole('menuitem', { name: /Code scanning only/ }))

    expect(onFixRepo).toHaveBeenLastCalledWith(card, 'code-scanning')
  })

  it('says a fix clones a repository not cloned first, and offers none on a card of secrets alone', () => {
    showCard(securityRepoCard({ cloned: false }), actions({ onFixRepo: vi.fn() }))

    expect(within(cardOf()).getByRole('button', { name: 'Fix 1 in one session…' })).toHaveAttribute(
      'title',
      'Fix 1 fix on acme-org/example-api in one session, cloning it first: one worktree, one pull request',
    )
  })

  it('offers no fix on a card whose fixes can’t be batched', () => {
    showCard(securityRepoCard({}, [secret()]), actions({ onFixRepo: vi.fn() }))

    expect(cardOf().querySelector('[data-fix-split]')).toBeNull()
  })

  it('marks the card asked for, and names its owner but under its owner’s heading', () => {
    renderAt(
      <ul>
        <RepoCardView card={securityRepoCard()} tab="open" actions={actions()} highlighted heading="acme-org" />
      </ul>,
    )

    expect(cardOf()).toHaveAttribute('data-highlighted', 'true')
    expect(within(cardOf()).getByRole('button', { name: 'example-api' })).toBeInTheDocument()
  })
})

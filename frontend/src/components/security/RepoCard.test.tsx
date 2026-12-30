import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityTab } from '../../lib/securityTab'
import { sessionsById } from '../../lib/securitySessions'
import type { AgentSession, SecurityBatch, SecurityPull, SecurityRepoCard, SecurityUnit } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  agents,
  agentSession,
  fixAlert,
  securityBatch,
  securityPull,
  securityRepoCard,
  securitySession,
  securityUnit,
} from '../../test/fixtures'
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
    const bar = within(card).getByRole('img', { name: '1 critical · 4 high · 2 medium' })
    // Its parts are the brand's severity ramp, the worst first.
    expect([...bar.children].map((part) => part.className.split(' ').at(-1))).toEqual([
      'bg-severity-critical',
      'bg-severity-high',
      'bg-severity-medium',
    ])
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

  it('opens the repository on GitHub from its title’s ↗ and ⌘ on its title, which a plain click leaves to its fixes', async () => {
    showCard(securityRepoCard({ url: 'https://github.com/acme-org/example-api/security' }))

    const title = within(cardOf()).getByRole('button', { name: 'acme-org/example-api' })
    expect(title).toHaveAttribute('title', 'acme-org/example-api\nShow its fixes; ⌘-click opens GitHub')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/acme-org/example-api/security')

    fireEvent.click(title, { metaKey: true })
    expect(platform.openExternal).toHaveBeenCalledTimes(2)
    expect(title).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(title)
    expect(title).toHaveAttribute('aria-expanded', 'true')
    expect(platform.openExternal).toHaveBeenCalledTimes(2)
  })

  it('offers no ↗ for a repository with no page on GitHub, and its title only unfolds it', () => {
    showCard(securityRepoCard({ url: '' }))

    expect(within(cardOf()).queryByRole('button', { name: 'Open on GitHub' })).not.toBeInTheDocument()
    const title = within(cardOf()).getByRole('button', { name: 'acme-org/example-api' })
    expect(title).toHaveAttribute('title', 'acme-org/example-api\nShow its fixes')

    fireEvent.click(title, { metaKey: true })
    expect(platform.openExternal).not.toHaveBeenCalled()
    expect(title).toHaveAttribute('aria-expanded', 'true')
  })

  it('opens the repository on GitHub or copies its link from its ⋯, and sets it all aside under Alert actions', async () => {
    const url = 'https://github.com/acme-org/example-api/security/dependabot'
    const onRepoRule = vi.fn()
    const act = showCard(
      securityRepoCard({ url }),
      actions({
        repoAlerts: () => 2,
        rules: { repoRules: { pinned: [], muted: [] }, onRepoRule, onRepoRuleSettings: vi.fn() },
      }),
    )
    const more = within(cardOf()).getByRole('button', { name: 'More actions' })
    const targets = [{ of: 'repo', key: 'acme-org/example-api' }]

    await userEvent.click(more)
    expect(screen.getAllByRole('menuitem').map((m) => m.textContent)).toEqual([
      'Open on GitHub',
      'Copy link',
      'Alert actions',
    ])
    await userEvent.click(screen.getByRole('menuitem', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(url)

    await userEvent.click(more)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Copy link' }))
    expect(act.onCopyLink).toHaveBeenCalledExactlyOnceWith(url)

    await userEvent.click(more)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Alert actions' }))
    const own = within(screen.getByRole('menu', { name: 'Alert actions' }))
    expect(own.getAllByRole('menuitem').map((m) => m.textContent)).toEqual([
      'Pin or mute repository',
      'Snooze all',
      'Dismiss all',
    ])
    await userEvent.click(own.getByRole('menuitem', { name: 'Dismiss all' }))
    expect(act.onDismiss).toHaveBeenCalledExactlyOnceWith(targets, '2 alerts on acme-org/example-api')

    await userEvent.click(more)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Alert actions' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Snooze all' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /^3 days/ }))
    expect(act.onSnooze).toHaveBeenCalledExactlyOnceWith(targets, '2 alerts on acme-org/example-api', 3)

    await userEvent.click(more)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Alert actions' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Pin acme-org/example-api' }))
    expect(onRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/example-api', 'pinned')
  })

  it('brings a repository set aside back from its ⋯, and offers no Alert actions where nothing would act', async () => {
    const act = showCard(securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' }), actions(), 'snoozed')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Alert actions' }))
    const own = within(screen.getByRole('menu', { name: 'Alert actions' }))
    expect(own.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Unsnooze'])
    await userEvent.click(own.getByRole('menuitem', { name: 'Unsnooze' }))
    expect(act.onRestore).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'repo', key: 'acme-org/example-api' }],
      'acme-org/example-api',
      true,
    )

    document.body.replaceChildren()
    showCard(securityRepoCard({ edge: 'none', url: '' }), actions(), 'dismissed')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'More actions' }))
    expect(screen.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Open on GitHub', 'Copy link'])
    expect(screen.getByRole('menuitem', { name: 'Open on GitHub' })).toBeDisabled()
    expect(screen.getByRole('menuitem', { name: 'Copy link' })).toBeDisabled()
  })

  it('reads the repository again from its Refresh, spinning and in sight while it reads, and once however often clicked', async () => {
    let settle: () => void = () => undefined
    const onRefresh = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          settle = resolve
        }),
    )
    showCard(securityRepoCard(), actions({ onRefresh }))

    const triage = cardOf().querySelector('[data-triage]') as HTMLElement
    const state = cardOf().querySelector('[data-state-column]') as HTMLElement
    const button = within(triage).getByRole('button', { name: 'Refresh from GitHub' })
    expect(button).toHaveAttribute('title', expect.stringContaining('on this repository alone'))
    expect(triage).toHaveClass('opacity-0')

    await userEvent.click(button)

    expect(onRefresh).toHaveBeenCalledExactlyOnceWith('repo:acme-org/example-api', 'acme-org/example-api')
    expect(button).toBeDisabled()
    expect(button.querySelector('svg')).toHaveClass('motion-safe:animate-spin')
    expect(triage).not.toHaveClass('opacity-0')
    // The severity bar gives way to the controls while it reads, as an inbox card's state does.
    expect(state).toHaveClass('opacity-0')

    await userEvent.click(within(triage).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Alert actions' }))
    expect(await screen.findByRole('menuitem', { name: 'Refresh from GitHub' })).toBeDisabled()
    expect(onRefresh).toHaveBeenCalledOnce()

    settle()

    await waitFor(() => {
      expect(button).toBeEnabled()
    })
    expect(triage).toHaveClass('opacity-0')
    expect(state).not.toHaveClass('opacity-0')
  })

  it('offers Refresh from GitHub in every list: first among an open repository’s actions, last on a set-aside one', async () => {
    const onRefresh = vi.fn(() => Promise.resolve())
    const rules = { repoRules: { pinned: [], muted: [] }, onRepoRule: vi.fn(), onRepoRuleSettings: vi.fn() }
    // alertActions opens the card's ⋯ → Alert actions and returns its menu.
    const alertActions = async () => {
      await userEvent.click(within(cardOf()).getByRole('button', { name: 'More actions' }))
      const item = screen.getByRole('menuitem', { name: 'Alert actions' })
      await userEvent.click(item)

      return { item, own: within(screen.getByRole('menu', { name: 'Alert actions' })) }
    }

    showCard(securityRepoCard(), actions({ onRefresh, rules }))
    let { item, own } = await alertActions()

    expect(item).toHaveAttribute(
      'title',
      'Snooze or dismiss every alert on it, or pin or mute it, or refresh it. These stay on this Mac.',
    )
    expect(own.getAllByRole('menuitem').map((m) => m.textContent)).toEqual([
      'Refresh from GitHub',
      'Pin or mute repository',
      'Snooze all',
      'Dismiss all',
    ])
    await userEvent.click(own.getByRole('menuitem', { name: 'Refresh from GitHub' }))
    expect(onRefresh).toHaveBeenCalledExactlyOnceWith('repo:acme-org/example-api', 'acme-org/example-api')

    document.body.replaceChildren()
    showCard(
      securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' }),
      actions({ onRefresh }),
      'snoozed',
    )
    expect(within(cardOf()).getByRole('button', { name: 'Refresh from GitHub' })).toBeInTheDocument()
    ;({ own } = await alertActions())

    expect(own.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Unsnooze', 'Refresh from GitHub'])

    // A repository nothing else acts on still offers Alert actions, for its Refresh.
    document.body.replaceChildren()
    showCard(securityRepoCard({ edge: 'none', url: '' }), actions({ onRefresh }), 'dismissed')
    ;({ item, own } = await alertActions())

    expect(item).toHaveAttribute(
      'title',
      'Bring every alert on it back, or pin or mute it, or refresh it. These stay on this Mac.',
    )
    expect(own.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Refresh from GitHub'])
  })

  it('offers no Refresh until the tab hands one', () => {
    showCard(securityRepoCard())

    expect(within(cardOf()).queryByRole('button', { name: 'Refresh from GitHub' })).not.toBeInTheDocument()
  })

  it('opens each fix’s alert on GitHub from its name, saying which, and leaves a fix with no page as text', async () => {
    showCard(
      securityRepoCard({}, [
        securityUnit({ url: 'https://github.com/acme-org/example-api/security/dependabot/3' }),
        rule(
          'go/sql-injection',
          { high: 1 },
          { url: 'https://github.com/acme-org/example-api/security/code-scanning/9' },
        ),
        securityUnit({
          key: 'dependabot:go:golang.org/x/net:go.mod',
          label: 'golang.org/x/net',
          package: 'golang.org/x/net',
          alertCount: 0,
          cloneCount: 1,
          url: 'https://github.com/advisories/GHSA-r4d1-us00-xnet',
        }),
        securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs', url: '' }),
      ]),
    )
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    const lodash = within(cardOf()).getByRole('button', { name: 'Open lodash on GitHub' })
    expect(lodash).toHaveTextContent(/^lodash$/)
    expect(lodash.getAttribute('title')).toMatch(/\nOpen the worst of its 2 alerts on GitHub$/)
    await userEvent.click(lodash)
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/example-api/security/dependabot/3',
    )

    const sql = within(cardOf()).getByRole('button', { name: 'Open go/sql-injection on GitHub' })
    expect(sql.getAttribute('title')).toMatch(/\nOpen its alert on GitHub$/)
    await userEvent.click(sql)
    expect(platform.openExternal).toHaveBeenLastCalledWith(
      'https://github.com/acme-org/example-api/security/code-scanning/9',
    )

    const net = within(cardOf()).getByRole('button', { name: 'Open golang.org/x/net on GitHub' })
    expect(net.getAttribute('title')).toMatch(/\nOpen its advisory on GitHub$/)

    expect(within(cardOf()).queryByRole('button', { name: 'Open qs on GitHub' })).not.toBeInTheDocument()
    expect(cardOf().querySelector('[data-unit="dependabot:npm:qs:web/package.json"]')).toHaveTextContent('qs')
    expect(cardOf().querySelectorAll('[data-unit-link]')).toHaveLength(3)
  })

  it('unfolds each fix’s alerts under its line from an always-shown toggle, reading them once, each opening its page', async () => {
    showCard(
      securityRepoCard({}, [
        securityUnit(),
        rule(
          'go/sql-injection',
          { high: 1 },
          { url: 'https://github.com/acme-org/example-api/security/code-scanning/9' },
        ),
      ]),
    )
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    // Every fix with alerts has its toggle, shown without the pointer on it, a fix of one too.
    const toggle = within(cardOf()).getByRole('button', { name: 'lodash’s 2 alerts' })
    expect(toggle).toHaveTextContent(/^2 alerts$/)
    expect(toggle).toHaveClass('text-xs', 'text-info')
    expect(toggle).not.toHaveClass('opacity-0')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(cardOf()).getByRole('button', { name: 'go/sql-injection’s 1 alert' })).toBeInTheDocument()
    expect(platform.securityUnitAlerts).not.toHaveBeenCalled()

    await userEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(platform.securityUnitAlerts).toHaveBeenCalledExactlyOnceWith(
      'acme-org/example-api',
      'open',
      'dependabot:npm:lodash:web/package.json',
    )

    const shown = must(document.getElementById(must(toggle.getAttribute('aria-controls'))))
    expect(shown).toHaveClass('col-span-full')
    expect(shown.closest('[data-unit]')).toHaveAttribute('data-unit', 'dependabot:npm:lodash:web/package.json')

    const alerts = within(await within(shown).findByRole('list', { name: 'lodash’s alerts' }))
    const items = alerts.getAllByRole('button')
    expect(items.map((b) => b.textContent)).toEqual([
      'HighPrototype pollution#1 · GHSA-fixa-0001-0001 · web/package.json',
      'HighPrototype pollution#2 · GHSA-fixa-0002-0001 · web/package.json',
    ])
    // The menu's raise over the cards after it is gone with the menu.
    expect(cardOf().querySelector('[data-units]')).not.toHaveClass('has-[[aria-expanded=true]]:z-30')

    await userEvent.click(must(items[1]))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/example-api/security/dependabot/2',
    )

    // Folded and unfolded again, it shows what it read, and reads nothing more.
    await userEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(cardOf()).queryByRole('list', { name: 'lodash’s alerts' })).not.toBeInTheDocument()
    await userEvent.click(toggle)
    expect(within(cardOf()).getByRole('list', { name: 'lodash’s alerts' })).toBeInTheDocument()
    expect(platform.securityUnitAlerts).toHaveBeenCalledOnce()
  })

  it('names a code scanning alert in a fix’s list by its tool’s words and its place, and reads it in the list the card is in', async () => {
    vi.mocked(platform.securityUnitAlerts).mockResolvedValueOnce([
      fixAlert(101, 'high', {
        ghsa: '',
        summary: '',
        message: 'Found by go/sql-injection',
        manifestPath: '',
        location: { path: 'internal/store/query.go', startLine: 88, endLine: 88, commit: '' },
      }),
      fixAlert(102, 'medium', { ghsa: '', summary: '', manifestPath: '', location: null, url: '' }),
    ])
    showCard(
      securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' }, [
        rule('go/sql-injection', { high: 1, medium: 1 }),
      ]),
      actions(),
      'snoozed',
    )
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'acme-org/example-api' }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'go/sql-injection’s 2 alerts' }))

    expect(platform.securityUnitAlerts).toHaveBeenCalledExactlyOnceWith(
      'acme-org/example-api',
      'snoozed',
      'code-scanning:CodeQL:go/sql-injection',
    )
    const alerts = within(await screen.findByRole('list', { name: 'go/sql-injection’s alerts' }))
    const [place, bare] = alerts.getAllByRole('button')

    expect(place).toHaveTextContent('HighFound by go/sql-injection#101 · internal/store/query.go:88')
    expect(bare).toHaveTextContent(/^Medium#102$/)
    // One with no page on GitHub opens nothing.
    expect(bare).toBeDisabled()
  })

  it('says why a fix’s list couldn’t read its alerts, offering the worst its name opens, or that none is left', async () => {
    // fail fails the read, which waits until then, so the list shows it reading first.
    let fail!: () => void
    vi.mocked(platform.securityUnitAlerts).mockReturnValueOnce(
      new Promise((_, reject) => {
        fail = () => {
          reject(new Error('The database is busy.'))
        }
      }),
    )
    showCard(
      securityRepoCard({}, [securityUnit({ url: 'https://github.com/acme-org/example-api/security/dependabot/1' })]),
    )
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))
    const toggle = within(cardOf()).getByRole('button', { name: 'lodash’s 2 alerts' })

    await userEvent.click(toggle)
    expect(within(cardOf()).getByRole('status')).toHaveTextContent('Reading its alerts…')

    fail()
    const failed = await within(cardOf()).findByRole('alert')
    expect(failed).toHaveTextContent('Couldn’t read its alerts')
    expect(failed).toHaveAttribute('title', 'The database is busy.')
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Open the worst on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/example-api/security/dependabot/1',
    )

    // A read that failed is read again as the list unfolds again.
    vi.mocked(platform.securityUnitAlerts).mockResolvedValueOnce([])
    await userEvent.click(toggle)
    await userEvent.click(toggle)
    expect(await within(cardOf()).findByText('None left in this list')).toHaveAttribute(
      'title',
      'GitHub closed them, or they were set aside',
    )
    expect(platform.securityUnitAlerts).toHaveBeenCalledTimes(2)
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

  it('counts what the dialog ticks, never a fix the user may tick there alone', async () => {
    showCard(
      securityRepoCard({}, [
        securityUnit(),
        securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs', state: 'maybe-fixed' }),
      ]),
      actions({ onFixRepo: vi.fn() }),
    )

    expect(within(cardOf()).getByRole('button', { name: 'Fix 1 in one session…' })).toBeInTheDocument()

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Fix options' }))

    expect(screen.getByRole('menuitem', { name: 'Choose…' })).toBeEnabled()
  })

  it('offers the next pass once a pass’s pull request merged, opening the dialog on it', async () => {
    const onFixRepo = vi.fn()
    const card = securityRepoCard(
      {
        next: {
          owner: 'acme-org',
          name: 'example-api',
          repoKey: 'acme-org/example-api',
          after: 'sec-example-api-20261201',
          pull: 215,
          units: ['dependabot:npm:lodash:web/package.json', 'dependabot:npm:qs:web/package.json'],
          left: 13,
        },
      },
      [securityUnit(), securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs' })],
    )
    showCard(card, actions({ onFixRepo }))

    const button = within(cardOf()).getByRole('button', { name: 'Fix the next 2 in one session…' })
    expect(button).toHaveAttribute(
      'title',
      'The pass after #215 merged: the next 2 fixes of 13 still to do on acme-org/example-api, the worst first, in one session',
    )

    await userEvent.click(button)

    expect(onFixRepo).toHaveBeenCalledExactlyOnceWith(card, 'next')
  })

  it('offers a leaked secret’s Fix alone… in the Open list, opening its own dialog', async () => {
    const onFixSecret = vi.fn()
    showCard(securityRepoCard({}, [securityUnit(), secret()]), actions({ onFixSecret }))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Fix alone…' }))

    expect(onFixSecret).toHaveBeenCalledExactlyOnceWith(
      'secret-scanning:acme-org/example-api#9',
      'acme-org/example-api',
    )
  })

  it('offers no Fix alone… on a set-aside list', async () => {
    showCard(
      securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' }, [secret()]),
      actions({ onFixSecret: vi.fn() }),
      'snoozed',
    )

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'acme-org/example-api' }))

    expect(cardOf().querySelector('[data-unit="secret:9"]')).toBeInTheDocument()
    expect(within(cardOf()).queryByRole('button', { name: 'Fix alone…' })).toBeNull()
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

describe('RepoCardView, unfolded', () => {
  // npm is a Dependabot unit of package in web/package.json, its alerts high.
  const npm = (name: string, overrides: Partial<SecurityUnit> = {}) =>
    securityUnit({ key: `dependabot:npm:${name}:web/package.json`, label: name, package: name, ...overrides })

  // big is example-api's card of three groups: five npm bumps in web/package.json, one in
  // tools/package.json (development only, no fix yet), two CodeQL rules, and a leaked secret.
  const big = () =>
    securityRepoCard({}, [
      npm('lodash', {
        counts: { critical: 0, high: 2, medium: 4, low: 0 },
        alertCount: 6,
        alsoIn: 3,
        card: 'dependabot:npm/lodash',
      }),
      npm('minimist', { alsoIn: 0 }),
      npm('qs'),
      npm('semver', { state: 'fix-open', context: pullOpen(securityPull({ number: 88 })), batchable: false }),
      npm('ws', {
        state: 'fixing',
        context: { ...securityUnit().context, state: 'fixing' },
        claimedBy: 'fix-security-example-api',
        batchable: false,
      }),
      npm('left-pad', {
        key: 'dependabot:npm:left-pad:tools/package.json',
        group: 'dependabot:npm:tools/package.json',
        manifest: 'tools/package.json',
        scope: 'development',
        to: '',
        noFix: true,
        batchable: false,
      }),
      rule('go/sql-injection', { critical: 1, high: 13 }, { places: 14, fileCount: 6 }),
      rule('go/path-injection', { medium: 2 }),
      secret(),
    ])

  // groupNamed is the group of the unfolded card headed name.
  const groupNamed = (name: string) => within(cardOf()).getByRole('region', { name })

  it('unfolds its fixes from Show and its name, grouped under the prompt library’s headings, each counted', async () => {
    showCard(big())

    expect(cardOf().querySelector('[data-units]')).toBeNull()

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    expect(within(cardOf()).getByRole('button', { name: 'Hide' })).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(cardOf())
        .getAllByRole('heading', { level: 4 })
        .map((h) => h.textContent),
    ).toEqual([
      'Dependabot · npm · web/package.json5 fixes · 14 alerts',
      'Dependabot · npm · tools/package.json1 fix · 2 alerts',
      'Code scanning · CodeQL2 fixes · 16 alerts',
      'Leaked secret1 fix · 1 alert',
    ])
    expect(within(cardOf()).getAllByRole('heading', { level: 4 })[0]).toHaveClass(
      'uppercase',
      'border-b',
      'border-border',
    )

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'acme-org/example-api' }))

    expect(cardOf().querySelector('[data-units]')).toBeNull()
  })

  it('shows each group’s first three fixes, how many more it holds, and every one after Show all', async () => {
    showCard(big())
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    const web = groupNamed('Dependabot · npm · web/package.json')
    expect(web.querySelectorAll('[data-unit]')).toHaveLength(3)
    expect(web).toHaveTextContent('and 2 more fixes here')

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show all 9' }))

    expect(groupNamed('Dependabot · npm · web/package.json').querySelectorAll('[data-unit]')).toHaveLength(5)
    expect(cardOf()).not.toHaveTextContent('more fixes here')
    expect(within(cardOf()).queryByRole('button', { name: /^Show all/ })).toBeNull()
  })

  it('says what each fix changes and clears, and where it stands', async () => {
    showCard(big())
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show all 9' }))

    const line = (key: string) => must(cardOf().querySelector<HTMLElement>(`[data-unit="${key}"]`))

    expect(line('dependabot:npm:lodash:web/package.json')).toHaveTextContent(
      'lodash → 4.17.21 · clears 6 alerts (2 high, 4 medium)6 alertsTo do',
    )
    expect(line('dependabot:npm:semver:web/package.json')).toHaveTextContent('PR #88 open')
    // A batch's claim reads Fixing, named by its batch, with no session at work there.
    expect(line('dependabot:npm:ws:web/package.json')).toHaveTextContent(
      'ws → 4.17.21 · clears 2 alerts (2 high) · In its batch’s session · batch fix-security-example-api2 alertsFixing',
    )
    expect(line('dependabot:npm:left-pad:tools/package.json')).toHaveTextContent(
      'left-pad No fix released yet · clears 2 alerts (2 high)dev2 alerts',
    )
    expect(line('code-scanning:CodeQL:go/sql-injection')).toHaveTextContent(
      'go/sql-injection · 14 places in 6 files · Database query built from user-controlled sources',
    )
    expect(line('secret:9')).toHaveTextContent('Generic API key · deploy/staging.env:4 · revoke, then fix alone')
  })

  it('shows the same fix by fix from Also in, where other repositories need it too', async () => {
    const onAlsoIn = vi.fn()
    showCard(big(), actions({ onAlsoIn }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    const lodash = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:lodash:web/package.json"]'))
    await userEvent.click(within(lodash).getByRole('button', { name: 'Also in 3 repositories' }))

    expect(onAlsoIn).toHaveBeenCalledExactlyOnceWith('dependabot:npm/lodash', 'open')
    // A fix needed nowhere else says nothing of it.
    const minimist = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:minimist:web/package.json"]'))
    expect(minimist).not.toHaveTextContent('Also in')
  })

  it('asks for the fix’s card in the list its card is in, as Go counts Also in within it', async () => {
    const onAlsoIn = vi.fn()
    showCard(big(), actions({ onAlsoIn }), 'snoozed')
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    const lodash = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:lodash:web/package.json"]'))
    await userEvent.click(within(lodash).getByRole('button', { name: 'Also in 3 repositories' }))

    expect(onAlsoIn).toHaveBeenCalledExactlyOnceWith('dependabot:npm/lodash', 'snoozed')
  })

  it('says where else a fix is needed as text while the tab can’t show it', async () => {
    showCard(big())
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    const lodash = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:lodash:web/package.json"]'))
    expect(lodash).toHaveTextContent('Also in 3 repositories')
    expect(within(lodash).queryByRole('button', { name: /Also in/ })).toBeNull()
  })
})

// Following a batch, each moment of the plan's Following it on example-api's card: a batch
// of seven fixes launched, ticking, waiting for approval, ended with its pull request open,
// ended with some given back, merged and waiting for GitHub, the next pass, and cleared.
describe('RepoCardView, following a batch', () => {
  const task = 'sec-example-api-20260615'
  const session = securitySession({ id: 'batch-1', prompt: 'Fix repository alerts' })
  // fixing is the context of a unit the batch holds: its Fixing, its session beside it.
  const fixing: SecurityUnit['context'] = { ...securityUnit().context, state: 'fixing', session }

  // unit is a lodash-like bump of package in web/package.json, two high alerts, to do.
  const unit = (name: string, overrides: Partial<SecurityUnit> = {}) =>
    securityUnit({ key: `dependabot:npm:${name}:web/package.json`, label: name, package: name, ...overrides })
  // held is a unit the batch claims, or did in its session (done).
  const held = (name: string, done = false, overrides: Partial<SecurityUnit> = {}) =>
    unit(name, {
      state: 'fixing',
      context: fixing,
      batchable: false,
      ...(done ? { doneIn: task } : { claimedBy: task }),
      ...overrides,
    })
  // units are the batch's seven, the first done of them done in its session, and one more
  // to do that it didn't take on.
  const units = (done: number) => [
    ...['lodash', 'minimist', 'qs', 'semver', 'ws', 'axios', 'tar'].map((name, i) => held(name, i < done)),
    unit('left-pad'),
  ]
  // following is example-api's card while the batch holds units, its edge Go's for them.
  const following = (cardUnits: SecurityUnit[], overrides: Partial<SecurityRepoCard> = {}) =>
    securityRepoCard(
      {
        edge: 'agent',
        sessions: [session],
        batch: { task, units: 7, done: 0, released: [] },
        ...overrides,
      },
      cardUnits,
    )

  // showFollowing draws card following batch, the window's sessions known.
  function showFollowing(
    card: SecurityRepoCard,
    batch: SecurityBatch,
    act = actions(),
    known: readonly AgentSession[] = [],
  ) {
    renderAt(
      <ul>
        <RepoCardView card={card} tab="open" actions={act} batch={batch} sessions={sessionsById(known)} />
      </ul>,
    )

    return act
  }

  // story is the card's story, the start of its second line.
  const story = () => must(cardOf().querySelector<HTMLElement>('[data-guide="story"]'))
  const line = () => must(cardOf().querySelector<HTMLElement>('[data-line]'))
  const ticks = () => must(cardOf().querySelector<HTMLElement>('[data-ticks]'))
  const tickMarks = () => [...ticks().querySelectorAll('[data-tick]')].map((t) => t.getAttribute('data-tick'))

  it('launched: an agent’s edge, its session working with none of its seven ticked, its fixes Fixing', async () => {
    showFollowing(following(units(0)), securityBatch({ done: 0, session }))

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'agent')
    expect(story()).toHaveTextContent('Claude working · 0 of 7')
    expect(within(cardOf()).getByRole('button', { name: /^Claude session: Working/i })).toBeInTheDocument()
    expect(ticks()).toHaveTextContent('0 of 7')
    expect(tickMarks()).toEqual(['', '', '', '', '', '', ''])

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show all 8' }))

    const tags = [...cardOf().querySelectorAll('[data-unit] [data-state]')].map((t) => t.textContent)
    expect(tags).toEqual([...Array<string>(7).fill('Fixing'), 'To do'])
  })

  it('working: the ticks fill from the checklist, those done reading Done in session', async () => {
    showFollowing(following(units(3), { toDo: 1 }), securityBatch({ session }))

    expect(story()).toHaveTextContent('Claude working · 3 of 7')
    expect(line()).toHaveTextContent('1 to do · 14 alerts claimed · started 15m ago')
    expect(ticks()).toHaveAccessibleName('3 of 7 fixes done in its session')
    expect(tickMarks()).toEqual(['on', 'on', 'on', '', '', '', ''])

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show all 8' }))

    const lodash = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:lodash:web/package.json"]'))
    expect(lodash).toHaveTextContent(`· batch ${task}2 alertsDone in session`)
    const ws = must(cardOf().querySelector<HTMLElement>('[data-unit="dependabot:npm:ws:web/package.json"]'))
    expect(ws).toHaveTextContent('Fixing')
  })

  it('draws the ticks of a batch past ten as one bar of runs, each as long as its count', () => {
    showFollowing(
      following(units(3)),
      securityBatch({
        units: 23,
        done: 12,
        released: [
          { key: 'a', tag: 22, reason: 'why' },
          { key: 'b', tag: 23, reason: 'why' },
        ],
      }),
    )

    expect(ticks()).toHaveTextContent('12 of 23')
    expect(tickMarks()).toEqual(['on', '', 'no'])
    expect(
      [...ticks().querySelectorAll<HTMLElement>('[data-tick]')].map((t) => t.style.flexGrow),
      'each run as long as its count',
    ).toEqual(['12', '9', '2'])
  })

  it('shows the batch’s own session as its pill, never another fix’s on the repository', () => {
    const other = securitySession({ id: 'other', launchedAt: '2026-06-15T11:55:00Z' })
    showFollowing(
      following(units(3), { sessions: [other, session] }),
      securityBatch({ stage: 'stopped', session }),
      actions(),
      [agentSession({ id: 'other', state: 'working' }), agentSession({ id: 'batch-1', state: 'idle', canFocus: true })],
    )

    expect(within(cardOf()).getByRole('button', { name: /Claude’s done/ })).toBeInTheDocument()
    expect(within(cardOf()).queryByRole('button', { name: /Claude session: Working/i })).toBeNull()
  })

  it('shows the session’s terminal from its pill, and says why it couldn’t under the card', async () => {
    platform.focusSession.mockRejectedValueOnce(new Error('The terminal tab is gone'))
    showFollowing(following(units(3)), securityBatch({ session }))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show in terminal' }))

    expect(platform.focusSession).toHaveBeenCalledExactlyOnceWith('batch-1')
    expect(await within(cardOf()).findByText(/The terminal tab is gone/)).toBeInTheDocument()
  })

  it('needs approval: amber and breathing, its primary showing the waiting session’s terminal', async () => {
    const asking = { ...session, needsYou: true }
    showFollowing(
      following(units(3), { sessions: [asking] }),
      securityBatch({ stage: 'needs-you', session: asking }),
      actions(),
      [agentSession({ id: 'batch-1', state: 'needs_approval', detail: 'to run go test ./...' })],
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'urgent')
    expect(story()).toHaveTextContent('Claude needs your approval')
    expect(line()).toHaveTextContent('to run go test ./... · 3 of 7 done')
    const terminal = within(cardOf()).getByRole('button', { name: 'Show terminal' })
    expect(terminal).toHaveClass('motion-safe:animate-breathe')
    // The slot holds the ticks alone, as an inbox card's holds its ▾ while its agent waits.
    expect(within(cardOf()).queryByRole('button', { name: /Claude session/ })).toBeNull()
    expect(ticks()).toHaveTextContent('3 of 7')

    await userEvent.click(terminal)

    expect(platform.focusSession).toHaveBeenCalledExactlyOnceWith('batch-1')
  })

  it('asks for an answer when the session waits for one', () => {
    showFollowing(following(units(3)), securityBatch({ stage: 'needs-you' }), actions(), [
      agentSession({ id: 'batch-1', state: 'needs_input' }),
    ])

    expect(story()).toHaveTextContent('Claude needs your answer')
  })

  it('ended with its pull request open: a grey edge, Open #215, and 7 of 7 ticked', async () => {
    const pull = securityPull({
      repo: 'acme-org/example-api',
      number: 215,
      checksState: 'running',
      title: 'Fix 14 security alerts',
    })
    const ended = { ...session, active: false, ended: true, since: '2026-06-15T11:58:00Z' }
    const open = (u: SecurityUnit): SecurityUnit => ({
      ...u,
      state: 'fix-open',
      context: { ...u.context, state: 'fix-open', pull },
      claimedBy: '',
      doneIn: task,
    })
    const act = showFollowing(
      following(units(7).slice(0, 7).map(open), { edge: 'waiting', pulls: [215], toDo: 0 }),
      securityBatch({ stage: 'pull-open', done: 7, session: ended, pull }),
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'waiting')
    expect(story()).toHaveTextContent('PR #215 open · checks running')
    expect(line()).toHaveTextContent('“Fix 14 security alerts” · 7 of 7 ticked')
    expect(tickMarks()).toEqual(Array<string>(7).fill('on'))

    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Open #215 on GitHub' }))

    expect(act.onOpenPull).toHaveBeenCalledExactlyOnceWith(pull)
  })

  it('ended with some unticked: the accent again, 5 fixed · 2 couldn’t, the two back to do with the agent’s reasons', () => {
    const pull = securityPull({ repo: 'acme-org/example-api', number: 215 })
    const back = (name: string, reason: string) =>
      unit(name, { releasedBy: task, reason, context: { ...securityUnit().context } })
    const card = following(
      [
        ...['lodash', 'minimist', 'qs', 'semver', 'ws'].map((name) =>
          held(name, true, { state: 'fix-open', context: { ...fixing, state: 'fix-open', pull } }),
        ),
        back('golang.org/x/crypto', 'needs go 1.23; the module is on 1.21'),
        back('tar', 'generated code; fix the generator'),
      ],
      { edge: 'yours', toDo: 2, pulls: [215] },
    )
    showFollowing(
      card,
      securityBatch({
        stage: 'pull-open',
        done: 5,
        released: [
          { key: 'dependabot:npm:golang.org/x/crypto:web/package.json', tag: 6, reason: 'needs go 1.23' },
          { key: 'dependabot:npm:tar:web/package.json', tag: 7, reason: 'generated code; fix the generator' },
        ],
        session: { ...session, active: false, ended: true },
        pull,
      }),
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(story()).toHaveTextContent('5 fixed · 2 couldn’t')
    expect(line()).toHaveTextContent('PR #215 open · 2 back to do')
    expect(tickMarks()).toEqual(['on', 'on', 'on', 'on', 'on', 'no', 'no'])
    // The two given back show under the card, to do, each with the agent's reason.
    const given = must(cardOf().querySelector<HTMLElement>('[data-given-back]'))
    expect([...given.querySelectorAll('[data-unit]')].map((u) => u.textContent)).toEqual([
      expect.stringContaining(
        'golang.org/x/crypto → 4.17.21 · clears 2 alerts (2 high) · “needs go 1.23; the module is on 1.21”2 alertsTo do',
      ),
      expect.stringContaining(
        'tar → 4.17.21 · clears 2 alerts (2 high) · “generated code; fix the generator”2 alertsTo do',
      ),
    ])
    expect(within(cardOf()).getByRole('button', { name: 'Open #215 on GitHub' })).toHaveClass('text-accent')
  })

  it('says a pull request closed without merging as closed, the user’s move, never the session holding the rest', () => {
    const closed = securityPull({ repo: 'acme-org/example-api', number: 9, state: 'closed' })
    showFollowing(
      following(units(7).slice(0, 7), { edge: 'agent', sessions: [] }),
      securityBatch({ stage: 'stopped', done: 7, session: null, pull: closed }),
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(story()).toHaveTextContent('PR #9 closed without merging')
    expect(line()).toHaveTextContent('7 of 7 done')
    expect(line()).not.toHaveTextContent('holds the rest')
    expect(within(cardOf()).getByRole('button', { name: 'Open #9 on GitHub' })).toHaveClass('text-accent')
  })

  it('merged: waiting for GitHub, saying which service closes what, and when', () => {
    const pull = securityPull({ repo: 'acme-org/example-api', number: 215, state: 'merged' })
    const waiting = (u: SecurityUnit): SecurityUnit => ({
      ...u,
      state: 'waiting',
      context: { ...u.context, state: 'waiting', pull },
      claimedBy: '',
      doneIn: task,
    })
    const card = following(
      [
        waiting(held('lodash', true)),
        waiting(held('qs', true)),
        waiting(rule('go/sql-injection', { high: 3 }, { doneIn: task })),
      ],
      { edge: 'waiting', toDo: 0 },
    )
    showFollowing(
      card,
      securityBatch({ stage: 'merged', units: 3, done: 3, session: { ...session, active: false, ended: true }, pull }),
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'waiting')
    expect(story()).toHaveTextContent('Merged #215 · waiting for GitHub')
    expect(line()).toHaveTextContent(
      'Dependabot closes 4 alerts within a minute or so · code scanning closes 3 alerts at its next analysis',
    )
  })

  it('offers the next pass once the last pass’s pull request merged, through the tab’s fix', async () => {
    const pull = securityPull({ repo: 'acme-org/example-api', number: 215, state: 'merged' })
    const next = {
      owner: 'acme-org',
      name: 'example-api',
      repoKey: 'acme-org/example-api',
      after: task,
      pull: 215,
      units: Array.from({ length: 10 }, (_, i) => `dependabot:npm:p${String(i)}:web/package.json`),
      left: 17,
    }
    const card = following(
      [{ ...held('lodash', true), state: 'waiting', context: { ...fixing, state: 'waiting', pull } }, unit('qs')],
      { edge: 'yours', next, sessions: [] },
    )
    const batch = securityBatch({ stage: 'merged', units: 1, done: 1, session: null, pull })
    const onFixRepo = vi.fn()
    showFollowing(card, batch, actions({ onFixRepo }))

    expect(line()).toHaveTextContent(
      'Dependabot closes 2 alerts within a minute or so · next pass: the 10 worst of 17 to do',
    )

    // The card's own ✦ Fix… is the pass, one path for it while the batch is followed too.
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Fix the next 10 in one session…' }))

    expect(onFixRepo).toHaveBeenCalledExactlyOnceWith(card, 'next')
  })

  it('says the next pass but offers no fix until the tab hands one', () => {
    const next = {
      owner: 'acme-org',
      name: 'example-api',
      repoKey: 'acme-org/example-api',
      after: task,
      pull: 215,
      units: ['dependabot:npm:qs:web/package.json'],
      left: 1,
    }
    showCard(securityRepoCard({ next }, [unit('qs')]))

    expect(line()).toHaveTextContent('2 alerts · worst high · next pass: the 1 worst of 1 to do')
    expect(cardOf().querySelector('[data-fix-split]')).toBeNull()
  })

  it('cleared: once GitHub closed what the batch fixed, the card reads as any other', () => {
    const pull = securityPull({ repo: 'acme-org/example-api', number: 215, state: 'merged' })
    showFollowing(
      following([unit('left-pad')], { edge: 'yours', sessions: [], toDo: 1 }),
      securityBatch({ stage: 'merged', units: 7, done: 7, session: null, pull }),
    )

    expect(cardOf().querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(story()).toHaveTextContent('1 fix to do')
    expect(cardOf().querySelector('[data-ticks]')).toBeNull()
    expect(within(cardOf()).getByRole('button', { name: 'Show' })).toBeInTheDocument()
  })

  it('follows no batch outside the Open list', () => {
    renderAt(
      <ul>
        <RepoCardView
          card={following(units(3), { edge: 'none', snoozedUntil: '2026-06-18T09:00:00Z' })}
          tab="snoozed"
          actions={actions()}
          batch={securityBatch()}
        />
      </ul>,
    )

    expect(cardOf()).toHaveTextContent('Back')
    expect(cardOf()).not.toHaveTextContent('Claude working')
    expect(cardOf().querySelector('[data-ticks]')).toBeNull()
  })
})

describe('RepoCardView, select mode', () => {
  // npm is a Dependabot unit of package in web/package.json, to do.
  const npm = (name: string, overrides: Partial<SecurityUnit> = {}) =>
    securityUnit({ key: `dependabot:npm:${name}:web/package.json`, label: name, package: name, ...overrides })

  // mixed is example-api's card of two fixes to do, one with a pull request open, one
  // claimed by a batch, and a leaked secret.
  const mixed = () =>
    securityRepoCard({}, [
      npm('lodash'),
      rule('go/sql-injection', { high: 2 }),
      npm('semver', { state: 'fix-open', context: pullOpen(securityPull({ number: 88 })), batchable: false }),
      npm('ws', { state: 'fixing', claimedBy: 'sec-example-api-20261201', batchable: false }),
      secret(),
    ])

  // selecting draws card in select mode, as the list's data-selecting turns it on, with
  // selected ticked.
  function selecting(card: SecurityRepoCard, act: SecurityActions, selected: ReadonlySet<string> = new Set()) {
    renderAt(
      <div data-selecting>
        <ul>
          <RepoCardView card={card} tab="open" actions={act} selected={selected} />
        </ul>
      </div>,
    )
  }

  const box = () => within(cardOf()).getByRole('checkbox', { name: 'Select acme-org/example-api' })
  const unitBox = (name: string) => within(cardOf()).getByRole('checkbox', { name: `Select ${name}` })

  it('ticks with its box every fix to do a batch may take, a shift-click a range', async () => {
    const onSelectCard = vi.fn()
    const card = mixed()
    selecting(card, actions({ onSelectCard, onSelectUnit: vi.fn() }))

    expect(box()).not.toBeChecked()
    expect(box()).not.toBePartiallyChecked()

    await userEvent.click(box())

    expect(onSelectCard).toHaveBeenLastCalledWith(card, true, false)

    // Shift held, as one user's keys are.
    const user = userEvent.setup()
    await user.keyboard('{Shift>}')
    await user.click(box())
    await user.keyboard('{/Shift}')

    expect(onSelectCard).toHaveBeenLastCalledWith(card, true, true)
  })

  it('is ticked once every fix its box ticks is, partly while some are, and unticks them', async () => {
    const onSelectCard = vi.fn()
    const card = mixed()
    const all = new Set(['dependabot:npm:lodash:web/package.json', 'code-scanning:CodeQL:go/sql-injection'])
    selecting(card, actions({ onSelectCard, onSelectUnit: vi.fn() }), all)

    expect(box()).toBeChecked()

    await userEvent.click(box())

    expect(onSelectCard).toHaveBeenLastCalledWith(card, false, false)
  })

  it('is partly ticked while some of its fixes are, and a click unticks them, whatever the browser toggled', async () => {
    const onSelectCard = vi.fn()
    const card = mixed()
    selecting(
      card,
      actions({ onSelectCard, onSelectUnit: vi.fn() }),
      new Set(['dependabot:npm:lodash:web/package.json']),
    )

    expect(box()).toBePartiallyChecked()

    await userEvent.click(box())

    expect(onSelectCard).toHaveBeenLastCalledWith(card, false, false)
    // The ticks didn't change here, so the box shows them as they are: partly ticked still.
    expect(box()).toBePartiallyChecked()
  })

  it('ticks a fix on its line, but never a secret or one already under way, saying why', async () => {
    const onSelectUnit = vi.fn()
    selecting(
      mixed(),
      actions({ onSelectCard: vi.fn(), onSelectUnit }),
      new Set(['dependabot:npm:lodash:web/package.json']),
    )
    await userEvent.click(within(cardOf()).getByRole('button', { name: 'Show' }))

    expect(unitBox('lodash')).toBeChecked()
    expect(unitBox('go/sql-injection')).not.toBeChecked()
    expect(unitBox('semver')).toBeDisabled()
    expect(unitBox('semver')).toHaveAttribute('title', 'Already under way')
    expect(unitBox('ws')).toHaveAttribute('title', 'In batch sec-example-api-20261201')
    expect(unitBox('Generic API key')).toBeDisabled()
    expect(unitBox('Generic API key')).toHaveAttribute('title', expect.stringMatching(/fixed alone/) as string)

    await userEvent.click(unitBox('go/sql-injection'))

    expect(onSelectUnit).toHaveBeenLastCalledWith(
      'repo:acme-org/example-api',
      'code-scanning:CodeQL:go/sql-injection',
      true,
    )

    await userEvent.click(unitBox('lodash'))

    expect(onSelectUnit).toHaveBeenLastCalledWith(
      'repo:acme-org/example-api',
      'dependabot:npm:lodash:web/package.json',
      false,
    )
  })

  it('offers no box on a card nothing of which a batch can take', () => {
    selecting(securityRepoCard({}, [secret()]), actions({ onSelectCard: vi.fn(), onSelectUnit: vi.fn() }))

    expect(box()).toBeDisabled()
  })

  it('draws no box in a set-aside list, nor while the tab offers no select mode', () => {
    renderAt(
      <ul>
        <RepoCardView
          card={mixed()}
          tab="snoozed"
          actions={actions({ onSelectCard: vi.fn(), onSelectUnit: vi.fn() })}
        />
        <RepoCardView card={mixed()} tab="open" actions={actions()} />
      </ul>,
    )

    expect(screen.queryByRole('checkbox')).toBeNull()
  })
})

// must is value, failing the test when there is none.
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) {
    throw new Error('the card lost what the test reads')
  }

  return value
}

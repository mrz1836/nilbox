import { act, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { dependabotInboxWords } from '../../lib/security'
import type { SecurityTab } from '../../lib/securityTab'
import { noSessionsById, sessionsById, type SessionsById } from '../../lib/securitySessions'
import type { SecurityCard, SecurityContext, SecurityPull, SecurityRow } from '../../platform'
import { isoAgo, renderAt } from '../../test/clock'
import {
  agents,
  agentSession,
  blastRow,
  securityAlert,
  securityCard,
  securityPackage,
  securityRow,
  securitySession,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import { openPullWith, SecurityCardView } from './SecurityCard'
import type { SecurityActions } from './SecurityRow'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// pull is a pull request related to an alert, numbered number, related by by.
function pull(number: number, by: SecurityPull['by'], overrides: Partial<SecurityPull> = {}): SecurityPull {
  return {
    repo: 'acme-org/example-repo',
    number,
    url: `https://github.com/acme-org/example-repo/pull/${String(number)}`,
    state: 'open',
    by,
    mergedAt: '',
    itemId: 0,
    title: '',
    checks: '',
    checksState: 'none',
    checksFailing: false,
    review: '',
    autoMergePending: false,
    mergeBot: '',
    bumpsTo: '',
    ...overrides,
  }
}

// ctx is a context in state.
function ctx(state: SecurityContext['state'], overrides: Partial<SecurityContext> = {}): SecurityContext {
  return { state, pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '', ...overrides }
}

// rowIn is a row on acme-org/name whose state is its context's.
function rowIn(name: string, context: SecurityContext, overrides: Partial<SecurityRow> = {}): SecurityRow {
  return securityRow({ name, state: context.state, context, ...overrides })
}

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

// showCard draws card in tab with act, and with the window's sessions it names.
function showCard(
  card: SecurityCard,
  act = actions(),
  tab: SecurityTab = 'open',
  perRepo = false,
  sessions: SessionsById = noSessionsById,
) {
  renderAt(
    <ul>
      <SecurityCardView card={card} tab={tab} actions={act} perRepo={perRepo} sessions={sessions} />
    </ul>,
  )

  return act
}

// openAlertActions opens a card's ⋯ and its Alert actions, as the inbox gathers its Inbox
// actions, and returns the submenu's queries.
async function openAlertActions(card: HTMLElement = document.body) {
  await userEvent.click(within(card).getByRole('button', { name: 'More actions' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Alert actions' }))

  return within(screen.getByRole('menu', { name: 'Alert actions' }))
}

describe('SecurityCardView', () => {
  it('draws the inbox card’s anatomy: the edge, the story, the byline, the chips, and the track', () => {
    showCard(securityCard({ developmentOnly: true }))

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(card.querySelector('[data-edge]')).toHaveClass('bg-accent')
    expect(card.querySelector('[data-guide="story"]')).toHaveTextContent('To do')
    expect(within(card).getByRole('button', { name: 'Dependabot alert GHSA-2c6m-9xrv-q8fj, high' })).toHaveTextContent(
      'GHSA-2c6m-9xrv-q8fj · high',
    )
    expect(within(card).getByText('Development only')).toBeInTheDocument()
    expect(within(card).getByRole('img', { name: 'The fix: not started yet' })).toBeInTheDocument()
    expect(within(card).getByRole('img', { name: 'Its pull request: none yet' })).toBeInTheDocument()
    expect(within(card).getByRole('img', { name: 'Merged: not yet' })).toBeInTheDocument()
    expect(card.querySelector('[data-card-title]')).toHaveTextContent(/^golang\.org\/x\/net$/)
    expect(card.querySelector('h3')).toHaveTextContent('golang.org/x/net → 0.31.0')
    expect(card.querySelector('[data-line]')).toHaveTextContent('Go · 1 advisory · 1 alert')
    expect(card.querySelector('[data-line]')).not.toHaveTextContent('acme-org/example-repo')
    expect(card.querySelector('[data-line]')).not.toHaveTextContent(/high|Development|Dependabot|To do/i)
    // Its primary is the inbox's word, and says GitHub in its name, as no mark does.
    const primary = card.querySelector('[data-primary-slot] button') as HTMLElement
    expect(primary).toHaveTextContent(/^Open$/)
    expect(primary).toHaveAccessibleName('Open on GitHub')
    expect(primary.querySelector('svg')).toBeNull()
  })

  it('names the card by its title and describes it by its chips, its severity and kind', () => {
    showCard(securityCard())

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card).toHaveAccessibleDescription(/high/)
    expect(card).toHaveAccessibleDescription(/Dependabot/)
  })

  it('gives each step of its track the inbox key’s look, with its sentence as its title and name', () => {
    showCard(
      securityCard({
        rows: [
          rowIn('api', ctx('fix-open', { pull: pull(77, 'fix', { checksState: 'running' }) })),
          rowIn('web', ctx('waiting', { pull: pull(21, 'fix', { state: 'merged' }) })),
        ],
        repos: 2,
        states: [
          { state: 'fix-open', count: 1 },
          { state: 'waiting', count: 1 },
        ],
        toDo: 0,
      }),
    )

    const steps = Array.from(document.querySelectorAll('[data-state-column] [data-step]'))
    expect(steps.map((s) => [s.getAttribute('data-step'), s.getAttribute('data-state')])).toEqual([
      ['fix', 'ok'],
      ['pull', 'running'],
      ['merge', 'waiting'],
    ])
    expect(steps[1]).toHaveAttribute('title', 'Its pull request: #77 · checks running, and 1 more: #21 merged')
    expect(steps[1]).toHaveAccessibleName('Its pull request: #77 · checks running, and 1 more: #21 merged')
    expect(steps[2]).toHaveAttribute('title', 'Merged: waiting for GitHub to close the alert')
    expect(steps[0]?.querySelector('svg')).not.toBeNull()
    expect(steps[1]?.querySelector('svg')).toBeNull()
  })

  it('draws the title’s focus ring whole: the heading never clips it', () => {
    showCard(securityCard())

    const title = document.querySelector('[data-card-title]')
    expect(title).toHaveClass('truncate')
    expect(title?.closest('h3')).not.toHaveClass('truncate')
    expect(title?.closest('h3')).not.toHaveClass('overflow-hidden')
  })

  it('keeps a package’s bump whole after its title, which truncates first', () => {
    showCard(securityCard({ title: 'example.com/a-very-long-module-path/that-goes-on/and-on' }))

    const bump = document.querySelector('[data-bump]')
    expect(bump).toHaveTextContent('→ 0.31.0')
    expect(bump?.closest('[data-card-title]')).toBeNull()
    expect(bump).toHaveClass('shrink-0', 'whitespace-nowrap')
    expect(bump?.closest('h3')).toBe(document.querySelector('[data-card-title]')?.closest('h3'))
  })

  it('says how many of a package’s advisories no version fixes yet', () => {
    const pkg = securityPackage({
      unpatched: 1,
      advisories: [
        ...securityPackage().advisories,
        {
          ghsa: 'GHSA-zzzz-zzzz-zzzz',
          cves: [],
          severity: 'medium',
          summary: 'Not fixed anywhere yet',
          url: 'https://github.com/advisories/GHSA-zzzz-zzzz-zzzz',
          patchedVersion: '',
          alerts: 1,
        },
      ],
    })
    showCard(securityCard({ package: pkg }))

    expect(document.querySelector('[data-line]')).toHaveTextContent('Go · 2 advisories · 1 with no fix yet · 1 alert')
  })

  it('leaves the count of advisories with no fix to its title when none has one', () => {
    showCard(securityCard({ package: securityPackage({ to: '', noFix: true, unpatched: 1 }) }))

    expect(document.querySelector('h3')).toHaveTextContent('no fixed version yet')
    expect(document.querySelector('[data-line]')).not.toHaveTextContent('no fix yet')
  })

  it('is blue, an agent’s move, while a fix runs, its session the inbox’s pill in the agent’s slot, which opens its panel', async () => {
    const running = ctx('fixing', { session: securitySession({ since: isoAgo({ m: 4 }) }) })
    showCard(securityCard({ rows: [rowIn('api', running)], states: [{ state: 'fixing', count: 1 }], toDo: 0 }))

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'agent')

    // A one-row card shows its session once, as the card's pill; its row doesn't say it again.
    const pills = within(card).getAllByRole('button', { name: /^Claude session/ })
    expect(pills).toHaveLength(1)
    expect(pills[0]).toHaveTextContent(/Claude working\s*4m/)
    expect(pills[0]).toHaveClass('border-run')
    expect(pills[0]).toHaveAttribute('title', 'Claude working')
    expect(pills[0]?.closest('[data-agent-slot]')).not.toBeNull()
    expect(within(card).getByRole('button', { name: 'Launch options' })).toBeInTheDocument()

    pills[0]?.focus()
    await userEvent.keyboard('{Enter}')
    const panel = await screen.findByRole('dialog', { name: 'Agent sessions' })
    expect(await within(panel).findByText('Fix security alert prompt')).toBeInTheDocument()

    await userEvent.click(within(panel).getByRole('button', { name: 'Show in terminal' }))
    expect(platform.focusSession).toHaveBeenCalledExactlyOnceWith('s1')
  })

  it('shows a session’s real state from the window’s list, in the inbox’s pill for it, while its row moves on', async () => {
    const idle = agentSession({
      id: 's1',
      itemId: 0,
      kind: '',
      number: 0,
      state: 'idle',
      detail: '',
      stateAt: isoAgo({ m: 2 }),
      lastMessage: 'Opened #215.',
    })
    const card = securityCard({
      rows: [
        rowIn('api', ctx('fix-open', { pull: pull(215, 'fix', { itemId: 9 }) }), {
          sessions: [securitySession({ active: false })],
        }),
      ],
      states: [{ state: 'fix-open', count: 1 }],
      toDo: 0,
      sessions: [securitySession({ active: false })],
    })
    const { unmount } = renderAt(
      <ul>
        <SecurityCardView card={card} tab="open" actions={actions()} sessions={sessionsById([idle])} />
      </ul>,
    )

    // Its turn done, the pill shows its terminal, as an inbox card's does.
    const done = screen.getByRole('button', { name: /Claude’s done/ })
    expect(done).toHaveClass('text-success')
    expect(done).toHaveTextContent(/Claude’s done\s*· 2m/)

    await userEvent.click(done)
    expect(platform.focusSession).toHaveBeenCalledExactlyOnceWith('s1')
    unmount()

    // Ended, its Findings open its panel, where what it last said is.
    const ended = { ...idle, state: 'ended' as const, endedAt: isoAgo({ m: 1 }), canFocus: false }
    renderAt(
      <ul>
        <SecurityCardView card={card} tab="open" actions={actions()} sessions={sessionsById([ended])} />
      </ul>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Claude session ended. Read what it found' }))
    const panel = await screen.findByRole('dialog', { name: 'Agent sessions' })
    expect(within(panel).getByText('Opened #215.')).toBeInTheDocument()
    expect(within(panel).getByText(/Review prompt/)).toBeInTheDocument()
  })

  it('says why Show in terminal failed, under the card', async () => {
    platform.focusSession.mockRejectedValue(new Error('That session’s tab is gone.'))
    const idle = agentSession({ id: 's1', itemId: 0, kind: '', number: 0, state: 'idle', stateAt: isoAgo({ m: 2 }) })
    showCard(
      securityCard({
        rows: [
          rowIn('api', ctx('fix-open', { pull: pull(215, 'fix') }), { sessions: [securitySession({ active: false })] }),
        ],
        states: [{ state: 'fix-open', count: 1 }],
        toDo: 0,
      }),
      actions(),
      'open',
      false,
      sessionsById([idle]),
    )

    await userEvent.click(screen.getByRole('button', { name: /Claude’s done/ }))
    expect(await screen.findByText('That session’s tab is gone.')).toBeInTheDocument()
  })

  it('shows a session waiting on the user as its pill, its primary keeping the card’s own move', () => {
    const asks = agentSession({
      id: 's1',
      itemId: 0,
      kind: '',
      number: 0,
      state: 'needs_approval',
      stateAt: isoAgo({ m: 1 }),
    })
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('fixing', { session: securitySession({ needsYou: true }) }))],
        states: [{ state: 'fixing', count: 1 }],
        toDo: 0,
      }),
      actions(),
      'open',
      false,
      sessionsById([asks]),
    )

    const pill = screen.getByRole('button', { name: /^Claude session: needs approval/ })
    expect(pill).toHaveClass('text-warning')
    expect(pill.closest('[data-agent-slot]')).not.toBeNull()
    expect(document.querySelector('[data-primary-slot]')).toHaveTextContent('Open')
  })

  it('offers ✦ Fix… in its agent’s slot, and its ▾ opens the same launch options, as an inbox card’s does', async () => {
    const onFix = vi.fn()
    const card = securityCard({ rows: [securityRow({ name: 'api' })] })
    showCard(card, actions({ onFix }))

    const slot = document.querySelector('[data-agent-slot]') as HTMLElement
    const pill = within(slot).getByRole('button', { name: /^Fix golang.*…$/ })
    expect(pill).toHaveTextContent('Fix…')
    expect(pill).toBeEnabled()
    expect(document.querySelector('[data-primary-slot]')).toHaveTextContent('Open')

    await userEvent.click(pill)
    expect(onFix).toHaveBeenLastCalledWith(card, 'acme-org/api')

    const options = within(slot).getByRole('button', { name: 'Launch options' })
    expect(options).toHaveAttribute('aria-haspopup', 'dialog')
    await userEvent.click(options)
    expect(onFix).toHaveBeenCalledTimes(2)
    expect(onFix).toHaveBeenLastCalledWith(card, 'acme-org/api')
  })

  it('names its ✦ launch for the prompt the Fix dialog opens on, as an inbox card’s is named', async () => {
    const onFix = vi.fn()
    const card = securityCard({ rows: [securityRow({ name: 'api' })] })
    showCard(card, actions({ onFix, fixName: () => 'Fix security alert' }))

    const slot = document.querySelector('[data-agent-slot]') as HTMLElement
    const launch = within(slot).getByRole('button', { name: /^Fix golang.*…$/ })
    expect(launch).toHaveTextContent('Fix security alert')
    expect(launch).toHaveAttribute('title', expect.stringMatching(/with “Fix security alert”$/))

    await userEvent.click(launch)
    expect(onFix).toHaveBeenLastCalledWith(card, 'acme-org/api')
  })

  it('keeps its ✦ Fix… off, saying why, while no repository can be ticked, and offers a leaked secret its own', () => {
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('dependabot-open', { pull: pull(2, 'dependabot') }))],
        states: [{ state: 'dependabot-open', count: 1 }],
        toDo: 0,
      }),
      actions({ onFix: vi.fn() }),
    )

    const off = screen.getByRole('button', { name: /^Fix golang.*…$/ })
    expect(off).toBeDisabled()
    expect(off).toHaveAttribute('title', expect.stringMatching(/^Nothing here to fix now/))
  })

  it('opens its fix’s pull request as its next move once it is known, its session still at work beside it', async () => {
    const handlers = actions()
    const fix = pull(215, 'fix', { itemId: 9, checksState: 'running', review: 'REVIEW_REQUIRED' })
    showCard(
      securityCard({
        rows: [
          rowIn('api', ctx('fixing', { session: securitySession() }), {
            lines: [ctx('fix-open', { pull: fix })],
            sessions: [securitySession()],
            pulls: [fix],
          }),
          rowIn('web', ctx('dependabot-open', { pull: pull(2, 'dependabot', { checksState: 'passing' }) })),
        ],
        repos: 2,
        states: [
          { state: 'fixing', count: 1 },
          { state: 'dependabot-open', count: 1 },
        ],
        toDo: 0,
        pulls: [fix],
      }),
      handlers,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Open #215' }))
    expect(handlers.onOpenPull).toHaveBeenCalledExactlyOnceWith(fix)

    // Its session is the card's pill: the row doesn't show it again.
    const api = document.querySelector('[data-row="acme-org/api"]') as HTMLElement
    expect(within(api).getByText('#215 · checks running · review required')).toBeInTheDocument()
    expect(within(api).queryByRole('button', { name: /^Claude session/ })).not.toBeInTheDocument()
    expect(document.querySelector('[data-agent-slot]')).toHaveTextContent(/Claude working/)

    // Its drawer names #215 once and never offers it again: the card's next move opens it.
    await userEvent.click(within(api).getByRole('button', { name: 'Unfold acme-org/api' }))
    const drawer = api.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).getByText('Fixing: An agent session is running')).toBeInTheDocument()
    expect(within(drawer).queryByText('#215 open')).not.toBeInTheDocument()
    expect(within(drawer).getByText('#215 · checks running · review required')).toBeInTheDocument()
    expect(within(drawer).queryByRole('button', { name: /^(Review|Open #)/ })).not.toBeInTheDocument()
  })

  it('links in a drawer’s other lines a pull request the card’s move doesn’t open, once', async () => {
    const handlers = actions()
    const fix = pull(215, 'fix', { itemId: 9 })
    const bot = pull(12, 'dependabot', { repo: 'acme-org/api', checksState: 'failing' })
    showCard(
      securityCard({
        rows: [
          rowIn('web', ctx('fix-open', { pull: fix })),
          rowIn('api', ctx('fixing', { session: securitySession() }), {
            lines: [ctx('dependabot-open', { pull: bot })],
            sessions: [securitySession()],
          }),
        ],
        repos: 2,
        states: [
          { state: 'fix-open', count: 1 },
          { state: 'fixing', count: 1 },
        ],
        toDo: 0,
        pulls: [fix],
      }),
      handlers,
    )

    const api = document.querySelector('[data-row="acme-org/api"]') as HTMLElement
    await userEvent.click(within(api).getByRole('button', { name: 'Unfold acme-org/api' }))
    const also = within(api.querySelector('[data-drawer]') as HTMLElement).getByRole('list', {
      name: 'What else is happening about it on acme-org/api',
    })

    await userEvent.click(within(also).getByRole('button', { name: 'Open on GitHub' }))
    expect(handlers.onOpenPull).toHaveBeenCalledExactlyOnceWith(bot)
  })

  it('pins or mutes each of a card’s repositories from its menu, one submenu each', async () => {
    const onRepoRule = vi.fn()
    showCard(
      securityCard({
        rows: [rowIn('web', ctx('todo')), rowIn('api', ctx('todo'))],
        repos: 2,
        states: [{ state: 'todo', count: 2 }],
        toDo: 2,
      }),
      actions({ rules: { repoRules: { pinned: [], muted: [] }, onRepoRule, onRepoRuleSettings: vi.fn() } }),
    )

    const menu = await openAlertActions()
    await userEvent.click(menu.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'acme-org/api' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Pin acme-org/api' }))

    expect(onRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/api', 'pinned')
  })

  it('says Dependabot’s pull request’s checks, opens it on GitHub, and says why it isn’t in the inbox', async () => {
    const handlers = actions()
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('dependabot-open', { pull: pull(2, 'dependabot', { checksState: 'passing' }) }))],
        states: [{ state: 'dependabot-open', count: 1 }],
        toDo: 0,
      }),
      handlers,
    )

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card.querySelector('[data-guide="story"]')).toHaveTextContent('Dependabot PR')
    expect(within(card).getByText('#2 · checks passing')).toBeInTheDocument()

    const next = within(card).getByRole('button', { name: 'Open #2 on GitHub' })
    expect(next).toHaveTextContent('Open #2')
    expect(next).toHaveAttribute('title', expect.stringContaining('only when they ask for your review'))
    await userEvent.click(next)
    expect(handlers.onOpenPull).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ number: 2 }))

    await userEvent.click(within(card).getByRole('button', { name: 'Unfold acme-org/api' }))
    expect(within(card).getByText(dependabotInboxWords)).toBeInTheDocument()
  })

  it('says Dependabot’s merged pull request waits for GitHub, never To do with Fix…', () => {
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('waiting', { pull: pull(2, 'dependabot', { state: 'merged' }) }))],
        states: [{ state: 'waiting', count: 1 }],
        toDo: 0,
        asks: false,
      }),
      actions({ onFix: vi.fn() }),
    )

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card.querySelector('[data-guide="story"]')).toHaveTextContent('Waiting for GitHub')
    expect(within(card).getByText('#2 merged')).toBeInTheDocument()
    expect(within(card).queryByText(/To do/)).not.toBeInTheDocument()
    expect(within(card).queryByRole('button', { name: 'Fix…' })).not.toBeInTheDocument()
  })

  it('says in each row’s drawer what is happening about its alerts there', async () => {
    const card = securityCard({
      rows: [
        rowIn('tools', ctx('dependabot-open', { pull: pull(12, 'dependabot', { checksFailing: true }) })),
        rowIn('notes', ctx('bumped', { pull: pull(45, 'bump', { bumpsTo: '0.31.0' }) })),
        rowIn('api', ctx('waiting', { pull: pull(21, 'dependabot', { state: 'merged' }) }), { stillWaiting: true }),
        rowIn('web', ctx('dependabot-failed', { dependabotError: { type: 'x', title: 'No update is possible' } })),
        rowIn(
          'ops',
          ctx('routine', { routine: { id: 2, name: 'Heal checks', next: 'Fix the checks' }, pull: pull(9, 'fix') }),
        ),
      ],
    })
    showCard(card)

    for (const name of ['tools', 'notes', 'api', 'web', 'ops']) {
      await userEvent.click(screen.getByRole('button', { name: `Unfold acme-org/${name}` }))
    }

    expect(screen.getAllByText('#12 · checks failing').length).toBeGreaterThan(0)
    expect(screen.queryByText(/Dependabot #/)).not.toBeInTheDocument()
    expect(screen.queryByText(/is open/)).not.toBeInTheDocument()
    expect(screen.getAllByText('#45 to 0.31.0').length).toBeGreaterThan(0)
    expect(screen.getAllByText('#21 merged').length).toBeGreaterThan(0)
    expect(screen.getAllByText('Still waiting after a day').length).toBeGreaterThan(0)
    expect(screen.getAllByText('GitHub still hasn’t closed the alert after a day').length).toBeGreaterThan(0)
    expect(screen.getAllByText('No update is possible').length).toBeGreaterThan(0)
    expect(screen.getAllByText('⚡ Heal checks').length).toBeGreaterThan(0)
  })

  it('opens a related pull request in the review sheet while the inbox holds it, else on GitHub', async () => {
    const handlers = showCard(
      securityCard({
        rows: [rowIn('api', ctx('fix-open', { pull: pull(123, 'fix', { itemId: 7 }) }))],
        states: [{ state: 'fix-open', count: 1 }],
        toDo: 0,
      }),
    )

    await userEvent.click(screen.getByRole('button', { name: 'Open #123' }))

    expect(handlers.onOpenPull).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ number: 123, itemId: 7 }))

    const onShowItem = vi.fn()
    openPullWith(onShowItem)(pull(123, 'fix', { itemId: 7 }))
    expect(onShowItem).toHaveBeenCalledExactlyOnceWith(7, 'https://github.com/acme-org/example-repo/pull/123')

    openPullWith(onShowItem)(pull(12, 'dependabot'))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/acme-org/example-repo/pull/12')
  })

  it('offers Resolve on GitHub once a secret’s fix merged', async () => {
    const alert = securityAlert({
      key: 'secret-scanning:acme-org/api#2',
      url: 'https://github.com/acme-org/api/security/secret-scanning/2',
      validity: 'inactive',
    })
    showCard(
      securityCard({
        kind: 'secret-scanning',
        title: 'Slack API Token',
        rows: [rowIn('api', ctx('resolve', { pull: pull(58, 'fix', { state: 'merged' }) }), { alerts: [alert] })],
        states: [{ state: 'resolve', count: 1 }],
      }),
    )

    expect(screen.getByText('Inactive')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Resolve on GitHub' }))

    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/api/security/secret-scanning/2',
    )
  })

  it('says a row whose list GitHub didn’t list can’t be read, and shows what it last listed', async () => {
    showCard(
      securityCard({ rows: [securityRow({ read: 'refused', problem: 'Resource not accessible', truncated: true })] }),
    )

    expect(screen.getByText('Can’t be read')).toHaveAttribute('title', 'Resource not accessible')

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))

    expect(screen.getByText(/Resource not accessible\. It shows those it last listed\./)).toBeInTheDocument()
    expect(screen.getByText(/GitHub counts more open here than it listed/)).toBeInTheDocument()
  })

  it('snoozes an alert alone for the Snooze button’s own length', async () => {
    const handlers = showCard(securityCard())

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Snooze #7 on acme-org/example-repo for 3 days' }))

    expect(handlers.onSnooze).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'alert', key: 'dependabot:acme-org/example-repo#7' }],
      '#7 on acme-org/example-repo',
      3,
    )
  })

  it('folds and unfolds its rows with the arrow keys', async () => {
    showCard(securityCard({ rows: [securityRow({ name: 'web' }), securityRow({ name: 'api' })] }))

    const web = screen.getByRole('button', { name: 'Unfold acme-org/web' })
    web.focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByRole('button', { name: 'Fold acme-org/web' })).toHaveAttribute('aria-expanded', 'true')

    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('button', { name: 'Unfold acme-org/api' })).toHaveFocus()

    await userEvent.keyboard('{ArrowUp}{ArrowLeft}')
    expect(screen.getByRole('button', { name: 'Unfold acme-org/web' })).toHaveAttribute('aria-expanded', 'false')
  })
})

describe('SecurityCardView’s rows', () => {
  it('opens the drawer’s pull request, each alert on GitHub, and Fix… on a row to do', async () => {
    const onFix = vi.fn()
    const handlers = actions({ onFix })
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('fix-open', { pull: pull(123, 'fix', { itemId: 7 }) })), securityRow({ name: 'web' })],
      }),
      handlers,
    )

    // The card's next move opens #123, so its drawer names it and never offers it again.
    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/api' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).getByText(/^PR open: #123/)).toBeInTheDocument()
    expect(within(drawer).queryByRole('button', { name: /#123/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Open #123' }))
    expect(handlers.onOpenPull).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ number: 123 }))

    await userEvent.click(screen.getByRole('button', { name: 'Open alert #7 on acme-org/api on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/example-repo/security/dependabot/7',
    )

    const web = screen
      .getByRole('listitem', { name: /golang/ })
      .querySelector('[data-row="acme-org/web"]') as HTMLElement
    await userEvent.click(within(web).getByRole('button', { name: 'Fix acme-org/web…' }))
    expect(onFix).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ key: 'dependabot:go/golang.org/x/net' }),
      'acme-org/web',
    )
  })

  it('offers the card’s ✦ Fix… where the dialog lets a row be ticked, though no row is to do, and no row’s own', async () => {
    const onFix = vi.fn()
    const handlers = actions({ onFix })
    showCard(
      securityCard({
        states: [{ state: 'fix-open', count: 1 }],
        toDo: 0,
        rows: [rowIn('api', ctx('fix-open', { pull: pull(123, 'fix') }))],
      }),
      handlers,
    )

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(within(card).getByRole('button', { name: 'Open #123 on GitHub' })).toBeInTheDocument()

    const api = card.querySelector('[data-row="acme-org/api"]') as HTMLElement
    expect(within(api).queryByRole('button', { name: /^Fix / })).not.toBeInTheDocument()

    await userEvent.click(within(card).getByRole('button', { name: /^Fix golang.*…$/ }))
    expect(onFix).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ key: 'dependabot:go/golang.org/x/net' }),
      'acme-org/api',
    )

    const menu = await openAlertActions(card)
    expect(menu.getByRole('menuitem', { name: 'Dismiss' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Fix…' })).not.toBeInTheDocument()
  })

  it('keeps its ✦ Fix… off, saying why, while every repository has an agent or a pull request on it', () => {
    showCard(
      securityCard({
        rows: [rowIn('tools', ctx('dependabot-open', { pull: pull(2, 'dependabot') }))],
        states: [{ state: 'dependabot-open', count: 1 }],
        toDo: 0,
      }),
      actions({ onFix: vi.fn() }),
    )

    const off = screen.getByRole('button', { name: /^Fix golang.*…$/ })
    expect(off).toBeDisabled()
    expect(off).toHaveAttribute('title', expect.stringMatching(/^Nothing here to fix now/))
  })

  it('offers a row’s own Fix… only on a row to do, never one bumped, fixing, or waiting', () => {
    const rows = [
      securityRow({ name: 'todo' }),
      rowIn('failed', ctx('dependabot-failed')),
      rowIn('bumped', ctx('bumped', { pull: pull(45, 'bump', { bumpsTo: '0.31.0' }) })),
      rowIn('open', ctx('fix-open', { pull: pull(12, 'fix') })),
      rowIn('waiting', ctx('waiting', { pull: pull(3, 'fix', { state: 'merged' }) })),
      rowIn('maybe', ctx('maybe-fixed')),
    ]
    showCard(securityCard({ repos: rows.length, rows, toDo: 2 }), actions({ onFix: vi.fn() }))

    const fixes = screen
      .getAllByRole('button', { name: /^Fix acme-org\/.*…$/ })
      .map((b) => b.getAttribute('aria-label'))
    expect(fixes).toEqual(['Fix acme-org/todo…', 'Fix acme-org/failed…'])
  })

  it('offers a row’s own Fix… only on a card of more than one row, where it means that repository first', async () => {
    const onFix = vi.fn()
    const two = securityCard({
      repos: 2,
      states: [{ state: 'todo', count: 2 }],
      toDo: 2,
      rows: [securityRow({ name: 'api' }), securityRow({ name: 'web' })],
    })
    const { unmount } = renderAt(
      <ul>
        <SecurityCardView card={two} tab="open" actions={actions({ onFix })} />
      </ul>,
    )

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(card.querySelector('[data-agent-slot]')).toHaveTextContent('Fix…')

    const web = card.querySelector('[data-row="acme-org/web"]') as HTMLElement
    await userEvent.click(within(web).getByRole('button', { name: 'Fix acme-org/web…' }))
    expect(onFix).toHaveBeenCalledExactlyOnceWith(two, 'acme-org/web')
    unmount()

    // A card of one row, as the Repo and Org orders show every card: the card's Fix… alone.
    for (const perRepo of [false, true]) {
      const { unmount: done } = renderAt(
        <ul>
          <SecurityCardView card={securityCard()} tab="open" actions={actions({ onFix })} perRepo={perRepo} />
        </ul>,
      )

      expect(screen.getAllByRole('button', { name: /^Fix .*…$/ })).toHaveLength(1)
      expect(document.querySelector('[data-row] [data-agent-slot] button[aria-label^="Fix "]')).toBeNull()
      done()
    }
  })

  it('offers no Fix… on a row an agent is on', async () => {
    const handlers = actions({ onFix: vi.fn() })
    showCard(
      securityCard({
        states: [{ state: 'fixing', count: 1 }],
        toDo: 0,
        rows: [rowIn('api', ctx('fixing', { session: securitySession({ since: isoAgo({ m: 4 }) }) }))],
      }),
      handlers,
    )

    const card = screen.getByRole('listitem', { name: /golang/ })
    expect(within(card).queryByRole('button', { name: 'Fix…' })).not.toBeInTheDocument()

    const menu = await openAlertActions(card)
    expect(menu.getByRole('menuitem', { name: 'Dismiss' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Fix…' })).not.toBeInTheDocument()
  })

  it('dismisses an alert alone, and brings a set-aside one back', async () => {
    const handlers = actions()
    showCard(securityCard(), handlers)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss #7 on acme-org/example-repo' }))
    expect(handlers.onDismiss).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'alert', key: 'dependabot:acme-org/example-repo#7' }],
      '#7 on acme-org/example-repo',
    )
  })

  it('brings an alert snoozed alone back, from its drawer, its card’s menu, or its primary, and opens the card on GitHub', async () => {
    const handlers = actions()
    const alone = securityAlert({ snoozedUntil: '2026-12-01T09:00:00Z' })
    showCard(securityCard({}, [alone]), handlers, 'snoozed')

    const target = [{ of: 'alert', key: 'dependabot:acme-org/example-repo#7' }]

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Unsnooze #7 on acme-org/example-repo' }))
    expect(handlers.onRestore).toHaveBeenCalledExactlyOnceWith(target, '#7 on acme-org/example-repo', true)

    await userEvent.click((await openAlertActions()).getByRole('menuitem', { name: 'Unsnooze' }))
    expect(handlers.onRestore).toHaveBeenLastCalledWith(target, '#7 on acme-org/example-repo', true)

    // In the Snoozed list, the card's primary brings it back, as an inbox card's does.
    const primary = document.querySelector('[data-verb="unsnooze"]') as HTMLElement
    expect(primary).toHaveTextContent('Unsnooze')
    await userEvent.click(primary)
    expect(handlers.onRestore).toHaveBeenCalledTimes(3)

    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')
  })

  it('says in a secret’s drawer how to resolve it, leaving Resolve on GitHub to its card', async () => {
    const alert = securityAlert({ url: 'https://github.com/acme-org/api/security/secret-scanning/2' })
    showCard(
      securityCard({
        kind: 'secret-scanning',
        rows: [rowIn('api', ctx('resolve', { pull: pull(58, 'fix', { state: 'merged' }) }), { alerts: [alert] })],
      }),
    )

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/api' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).getByText(/mark it revoked on GitHub/)).toBeInTheDocument()
    expect(within(drawer).queryByRole('button', { name: 'Resolve on GitHub' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Resolve on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/api/security/secret-scanning/2',
    )
  })

  it('lists a one-row card’s pull request in its drawer, leaving its opening to the card’s next move', async () => {
    const handlers = actions()
    showCard(
      securityCard({
        rows: [rowIn('api', ctx('fix-open', { pull: pull(123, 'fix', { itemId: 7 }) }))],
        states: [{ state: 'fix-open', count: 1 }],
        toDo: 0,
      }),
      handlers,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/api' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).getByText(/^PR open: #123/)).toBeInTheDocument()
    expect(within(drawer).queryByRole('button', { name: /^Review/ })).not.toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Open #123' })).toHaveLength(1)
  })

  it('sets a row’s whole repository aside from its drawer, naming how many alerts it holds', async () => {
    const handlers = actions({ repoAlerts: vi.fn(() => 52) })
    showCard(securityCard(), handlers)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    const target = [{ of: 'repo', key: 'acme-org/example-repo' }]

    await userEvent.click(within(drawer).getByRole('button', { name: 'Dismiss all on acme-org/example-repo' }))
    expect(handlers.repoAlerts).toHaveBeenCalledWith('acme-org/example-repo')
    expect(handlers.onDismiss).toHaveBeenCalledExactlyOnceWith(target, '52 alerts on acme-org/example-repo')

    await userEvent.click(
      within(drawer).getByRole('button', { name: 'Snooze every alert on acme-org/example-repo for…' }),
    )
    await userEvent.click(await screen.findByRole('menuitem', { name: /^1 week/ }))
    expect(handlers.onSnooze).toHaveBeenCalledExactlyOnceWith(target, '52 alerts on acme-org/example-repo', 7)
  })

  it('says, under a row’s alerts, what its clone alone raises beside them, never as an alert', async () => {
    const raised = blastRow({ name: 'example-repo' }).blast
    showCard(
      securityCard({
        rows: [
          securityRow({
            raised: raised === null ? null : { ...raised, advisories: ['GHSA-r4d2-us00-xnet'], alerts: 'enabled' },
          }),
        ],
      }),
    )

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    const block = drawer.querySelector('[data-raised]') as HTMLElement
    expect(block).toHaveTextContent('Raised by the clone, not an alert: GitHub shows none of GHSA-r4d2-us00-xnet here')
    expect(within(block).getByRole('list', { name: 'What acme-org/example-repo requires' })).toHaveTextContent(
      'requires golang.org/x/net 0.30.0',
    )
    expect(within(drawer).getByRole('list', { name: '1 alert on acme-org/example-repo' })).toBeInTheDocument()
  })

  it('offers no whole repository from a row the clones alone raise, which has no alert of its own', async () => {
    showCard(securityCard({ rows: [blastRow()] }))

    await userEvent.click(screen.getByRole('button', { name: /^Unfold / }))
    expect(screen.queryByRole('button', { name: /^Dismiss all on / })).not.toBeInTheDocument()
  })

  it('brings back a repository whose own triage put the card there, from its tag, drawer, menu, and primary', async () => {
    const handlers = actions()
    const card = securityCard({ rows: [securityRow({ dismissedAt: isoAgo({ h: 48 }) })] })
    showCard(card, handlers, 'dismissed')

    expect(screen.getByText(/^Dismissed with acme-org\/example-repo/)).toBeInTheDocument()

    const target = [{ of: 'repo', key: 'acme-org/example-repo' }]

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    await userEvent.click(within(drawer).getByRole('button', { name: 'Restore acme-org/example-repo' }))
    expect(handlers.onRestore).toHaveBeenCalledExactlyOnceWith(target, 'acme-org/example-repo', false)

    await userEvent.click((await openAlertActions()).getByRole('menuitem', { name: 'Restore' }))
    expect(handlers.onRestore).toHaveBeenLastCalledWith(target, 'every alert on acme-org/example-repo', false)

    await userEvent.click(document.querySelector('[data-verb="restore"]') as HTMLElement)
    expect(handlers.onRestore).toHaveBeenCalledTimes(3)
  })

  it('brings a card set aside whole back whole, its alerts offering no Bring back of their own', async () => {
    const handlers = actions()
    showCard(securityCard({ snoozedUntil: '2026-12-01T09:00:00Z' }), handlers, 'snoozed')

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).queryByRole('button', { name: /^Unsnooze/ })).not.toBeInTheDocument()

    await userEvent.click((await openAlertActions()).getByRole('menuitem', { name: 'Unsnooze' }))
    expect(handlers.onRestore).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'card', key: 'dependabot:go/golang.org/x/net' }],
      'golang.org/x/net',
      true,
    )
  })

  it('reads the card again from its Refresh, spinning and in sight while it reads, and once however often clicked', async () => {
    let settle: () => void = () => undefined
    const onRefresh = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          settle = resolve
        }),
    )
    const card = securityCard()
    showCard(card, actions({ onRefresh }))

    const triage = document.querySelector('[data-triage]') as HTMLElement
    const state = document.querySelector('[data-state-column]') as HTMLElement
    const button = within(triage).getByRole('button', { name: 'Refresh from GitHub' })
    expect(triage).toHaveClass('opacity-0')
    expect(state).not.toHaveClass('opacity-0')

    await userEvent.click(button)

    expect(onRefresh).toHaveBeenCalledExactlyOnceWith(card.key, card.title)
    expect(button).toBeDisabled()
    expect(button.querySelector('svg')).toHaveClass('motion-safe:animate-spin')
    expect(triage).not.toHaveClass('opacity-0')
    // The track gives way to the controls while it reads, as an inbox card's does.
    expect(state).toHaveClass('opacity-0')
    expect((await openAlertActions()).getByRole('menuitem', { name: 'Refresh from GitHub' })).toBeDisabled()
    expect(onRefresh).toHaveBeenCalledOnce()

    await act(async () => {
      settle()
      await Promise.resolve()
    })

    expect(button).toBeEnabled()
    expect(triage).toHaveClass('opacity-0')
    expect(state).not.toHaveClass('opacity-0')
  })

  it('offers Refresh from GitHub first among an open card’s actions, and last on a set-aside one', async () => {
    const onRefresh = vi.fn(() => Promise.resolve())
    const view = showCard(securityCard(), actions({ onRefresh }))
    let menu = await openAlertActions()

    expect(menu.getAllByRole('menuitem')[0]).toHaveAccessibleName('Refresh from GitHub')

    await userEvent.click(menu.getByRole('menuitem', { name: 'Refresh from GitHub' }))
    expect(view.onRefresh).toHaveBeenCalledOnce()

    document.body.replaceChildren()
    showCard(securityCard({ snoozedUntil: '2026-06-18T12:00:00Z' }), actions({ onRefresh }), 'snoozed')
    menu = await openAlertActions()

    expect(menu.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Unsnooze', 'Refresh from GitHub'])
  })

  it('offers no Restore on a card whose triage is gone', async () => {
    showCard(securityCard(), actions(), 'dismissed')

    expect(document.querySelector('[data-verb="restore"]')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    expect(screen.queryByRole('menuitem', { name: 'Alert actions' })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Restore' })).not.toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Open on GitHub' })).toBeInTheDocument()
  })

  it('sets one repository’s alerts aside, never the whole advisory, from a card of the Repo and Org orders', async () => {
    const handlers = actions()
    const two = [securityAlert(), securityAlert({ key: 'dependabot:acme-org/web#8', number: 8 })]
    showCard(securityCard({ rows: [securityRow({ name: 'web' }, two)] }), handlers, 'open', true)

    await userEvent.click((await openAlertActions()).getByRole('menuitem', { name: 'Dismiss' }))

    expect(handlers.onDismiss).toHaveBeenCalledExactlyOnceWith(
      [
        { of: 'alert', key: 'dependabot:acme-org/example-repo#7' },
        { of: 'alert', key: 'dependabot:acme-org/web#8' },
      ],
      'golang.org/x/net on acme-org/web',
    )
  })

  it('shows a row the clones alone raise: why GitHub shows no alert, what its clone requires, and Fix… to do', async () => {
    const onFix = vi.fn()
    const card = securityCard({
      repos: 2,
      states: [{ state: 'todo', count: 2 }],
      toDo: 2,
      rows: [securityRow(), blastRow()],
      blast: {
        readAt: '2026-11-28T09:00:00Z',
        checked: 3,
        uncloned: ['acme-org/infra'],
        archived: ['acme-org/old'],
        unread: [],
        rangeProblem: '',
        rangesPartial: false,
      },
    })
    showCard(card, actions({ onFix }))

    const row = document.querySelector('[data-row="acme-org/billing"]')

    if (!(row instanceof HTMLElement)) {
      throw new Error('the row the clones raise is drawn')
    }

    expect(within(row).queryByText('No alert')).not.toBeInTheDocument()
    expect(within(row).getByText('Dependabot alerts are off here, but the clone requires 0.30.0')).toBeInTheDocument()
    expect(screen.getByText(/^Checked 3 other clones at origin’s default branch/)).toBeInTheDocument()
    expect(screen.getByText('1 repository has no clone, so it isn’t checked: acme-org/infra.')).toBeInTheDocument()
    expect(
      screen.getByText('1 archived repository is left out, as nothing can be fixed there: acme-org/old.'),
    ).toBeInTheDocument()

    await userEvent.click(within(row).getByRole('button', { name: 'Fix acme-org/billing…' }))
    expect(onFix).toHaveBeenCalledExactlyOnceWith(card, 'acme-org/billing')

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/billing' }))
    const drawer = row.querySelector('[data-drawer]')

    if (!(drawer instanceof HTMLElement)) {
      throw new Error('the drawer says what the clone requires')
    }

    expect(
      within(drawer).getByText(
        'Dependabot alerts are off on this repository, so GitHub raises none here, but your clone requires a version the advisory covers.',
      ),
    ).toBeInTheDocument()
    expect(within(drawer).getByText('covered by < 0.31.0')).toBeInTheDocument()
    expect(within(row).queryByRole('list', { name: /alert/ })).not.toBeInTheDocument()

    await userEvent.click(within(drawer).getByRole('button', { name: 'Open the advisory' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')
  })

  it('says a clone behind an alert GitHub closed is behind, and offers no Fix… on it', () => {
    const behind = blastRow({ name: 'site', state: 'behind', context: ctx('behind'), read: 'listed' })
    showCard(
      securityCard({ rows: [behind], states: [{ state: 'behind', count: 1 }], toDo: 0, asks: false }),
      actions({ onFix: vi.fn() }),
    )

    const row = document.querySelector('[data-row="acme-org/site"]')

    if (!(row instanceof HTMLElement)) {
      throw new Error('the row is drawn')
    }

    expect(document.querySelector('[data-guide="story"]')).toHaveTextContent('Fixed on GitHub')
    expect(within(row).getByText('Your clone is behind')).toBeInTheDocument()
    expect(within(row).queryByText('No alert')).not.toBeInTheDocument()
    expect(within(row).queryByRole('button', { name: /^Fix / })).not.toBeInTheDocument()
  })

  it('words each row the clones alone raise as GitHub’s alerts and the clone’s commit have it', () => {
    const base = blastRow().blast

    if (base === null) {
      throw new Error('a row the clones raise has its blast')
    }

    const yet = blastRow({ name: 'yet', read: 'listed', blast: { ...base, alerts: 'enabled' } })
    const offBehind = blastRow({ name: 'off-behind', blast: { ...base, current: false } })
    const unknown = blastRow({ name: 'unknown', read: 'listed', blast: { ...base, alerts: 'unknown' } })
    const maybe = blastRow({
      name: 'maybe',
      read: 'listed',
      state: 'maybe-fixed',
      context: ctx('maybe-fixed'),
      blast: { ...base, alerts: 'enabled', current: false },
    })
    const fixing = blastRow({ name: 'fixing', state: 'fixing', context: ctx('fixing') })

    showCard(
      securityCard({ repos: 5, rows: [yet, offBehind, unknown, maybe, fixing], toDo: 3 }),
      actions({ onFix: vi.fn() }),
    )

    const rowOf = (name: string) => {
      const row = document.querySelector(`[data-row="acme-org/${name}"]`)

      if (!(row instanceof HTMLElement)) {
        throw new Error(`${name}'s row is drawn`)
      }

      return row
    }

    expect(within(rowOf('yet')).getByText('No alert yet, but the clone requires 0.30.0')).toBeInTheDocument()
    expect(
      within(rowOf('off-behind')).getByText(
        'Dependabot alerts are off here, but the clone requires 0.30.0 · clone behind GitHub',
      ),
    ).toBeInTheDocument()
    expect(
      within(rowOf('unknown')).getByText('Dependabot alerts may be off here, but the clone requires 0.30.0'),
    ).toBeInTheDocument()
    expect(within(rowOf('maybe')).getByText('Clone behind GitHub')).toBeInTheDocument()
    expect(within(rowOf('maybe')).getByText('GitHub shows no alert, so it may already be fixed')).toBeInTheDocument()
    expect(within(rowOf('maybe')).queryByRole('button', { name: 'Fix acme-org/maybe…' })).not.toBeInTheDocument()

    for (const name of ['yet', 'off-behind', 'unknown', 'maybe']) {
      expect(within(rowOf(name)).queryByText('No alert')).not.toBeInTheDocument()
    }

    expect(within(rowOf('fixing')).getByText('No alert')).toHaveAttribute(
      'title',
      expect.stringMatching(/Dependabot alerts are off here/),
    )
  })

  it('offers no triage of its own on a card of the Repo order for a row the clones alone raise', async () => {
    showCard(securityCard({ rows: [blastRow()] }), actions({ onFix: vi.fn() }), 'open', true)

    const triage = document.querySelector('[data-triage]') as HTMLElement
    expect(within(triage).queryByRole('button', { name: /^Snooze/ })).not.toBeInTheDocument()
    expect(within(triage).queryByRole('button', { name: 'Dismiss' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    expect(screen.queryByRole('menuitem', { name: 'Alert actions' })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: /^Snooze/ })).not.toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Open on GitHub' })).toBeInTheDocument()
  })

  it('unfolds every row’s drawer from its title, and folds them again', async () => {
    showCard(securityCard({ rows: [securityRow({ name: 'web' }), securityRow({ name: 'api' })], repos: 2 }))

    const title = screen.getByRole('button', { name: /^golang/ })
    expect(title).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(title)
    expect(title).toHaveAttribute('aria-expanded', 'true')
    expect(document.querySelectorAll('[data-drawer]')).toHaveLength(2)

    await userEvent.click(title)
    expect(document.querySelectorAll('[data-drawer]')).toHaveLength(0)

    title.focus()
    await userEvent.keyboard('{Enter}')
    expect(document.querySelectorAll('[data-drawer]')).toHaveLength(2)
    await userEvent.keyboard(' ')
    expect(title).toHaveAttribute('aria-expanded', 'false')
  })

  it('opens a package’s one advisory’s GHSA ID, and a rule’s ID, on GitHub', async () => {
    showCard(securityCard())

    await userEvent.click(screen.getByRole('button', { name: 'Dependabot alert GHSA-2c6m-9xrv-q8fj, high' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')
  })

  it('says a package’s bump, counts its advisories, alerts, and repositories, and lists each advisory in its details', async () => {
    const advisory = (
      ghsa: string,
      severity: 'critical' | 'medium',
      summary: string,
      patched: string,
      alerts: number,
    ) => ({
      ghsa,
      cves: [],
      severity,
      summary,
      url: `https://github.com/advisories/${ghsa}`,
      patchedVersion: patched,
      alerts,
    })
    const alert = (name: string, number: number, ghsa: string, severity: 'critical' | 'medium') =>
      securityAlert({ key: `dependabot:acme-org/${name}#${String(number)}`, number, ghsa, severity })

    showCard(
      securityCard({
        key: 'dependabot:npm/lodash',
        group: 'npm/lodash',
        title: 'lodash',
        severity: 'critical',
        repos: 2,
        alerts: 3,
        states: [{ state: 'todo', count: 2 }],
        toDo: 2,
        package: securityPackage({
          ecosystem: 'NPM',
          name: 'lodash',
          to: '4.17.21',
          advisories: [
            advisory('GHSA-aaaa-bbbb-cccc', 'critical', 'Prototype pollution', '4.17.21', 1),
            advisory('GHSA-dddd-eeee-ffff', 'medium', 'Regular expression denial of service', '4.17.12', 2),
          ],
        }),
        rows: [
          securityRow({ name: 'web', severity: 'critical' }, [
            alert('web', 1, 'GHSA-aaaa-bbbb-cccc', 'critical'),
            alert('web', 2, 'GHSA-dddd-eeee-ffff', 'medium'),
          ]),
          securityRow({ name: 'api', severity: 'medium' }, [alert('api', 3, 'GHSA-dddd-eeee-ffff', 'medium')]),
        ],
      }),
    )

    const card = screen.getByRole('listitem', { name: 'lodash' })
    expect(card.querySelector('h3')).toHaveTextContent('lodash → 4.17.21')
    expect(card.querySelector('[data-line]')).toHaveTextContent('npm · 2 advisories · 3 alerts · 2 repositories')
    expect(card.querySelector('[data-advisories]')).toBeNull()

    await userEvent.click(card.querySelector('[data-card-title]') as HTMLElement)

    const list = within(screen.getByRole('list', { name: 'Advisories of lodash' }))
    const items = list.getAllByRole('listitem')
    expect(items).toHaveLength(2)
    expect(items[0]).toHaveTextContent('GHSA-aaaa-bbbb-cccc')
    expect(items[0]).toHaveTextContent('Critical')
    expect(items[0]).toHaveTextContent('Prototype pollution · fixed in 4.17.21')
    expect(items[0]).toHaveTextContent('1 alert')
    expect(items[1]).toHaveTextContent('Regular expression denial of service · fixed in 4.17.12')
    expect(items[1]).toHaveTextContent('2 alerts')

    await userEvent.click(list.getByRole('button', { name: 'GHSA-dddd-eeee-ffff' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-dddd-eeee-ffff')

    // Each alert in a drawer names its own advisory.
    const web = document.querySelector('[data-row="acme-org/web"]') as HTMLElement
    expect(web.querySelector('[data-alert="dependabot:acme-org/web#2"] [data-alert-ghsa]')).toHaveTextContent(
      'GHSA-dddd-eeee-ffff',
    )
    expect(web.querySelector('[data-alert="dependabot:acme-org/web#2"] [data-alert-ghsa]')).toHaveAttribute(
      'title',
      'Regular expression denial of service',
    )
  })

  it('counts a package’s advisories on its chip, which opens the worst', async () => {
    const pkg = securityPackage({
      to: '0.33.0',
      advisories: [
        ...securityPackage().advisories.map((a) => ({ ...a, severity: 'critical' as const })),
        {
          ghsa: 'GHSA-7xq3-vh2m-r4wc',
          cves: [],
          severity: 'high',
          summary: 'A panic in the HTML tokenizer',
          url: 'https://github.com/advisories/GHSA-7xq3-vh2m-r4wc',
          patchedVersion: '0.33.0',
          alerts: 1,
        },
      ],
    })

    showCard(securityCard({ severity: 'critical', package: pkg }))

    const chip = screen.getByRole('button', { name: 'Dependabot alerts of 2 advisories, critical' })
    expect(chip).toHaveTextContent('2 advisories · critical')
    expect(chip).toHaveAttribute(
      'title',
      expect.stringContaining('GHSA-7xq3-vh2m-r4wc · high: A panic in the HTML tokenizer'),
    )

    await userEvent.click(chip)
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')
  })

  it('opens a code scanning rule’s ID on its alert’s page', async () => {
    const alert = securityAlert({
      key: 'code-scanning:acme-org/example-repo#4',
      number: 4,
      url: 'https://github.com/acme-org/example-repo/security/code-scanning/4',
    })
    showCard(
      securityCard(
        {
          key: 'code-scanning:CodeQL/go/clear-text-logging',
          kind: 'code-scanning',
          title: 'Clear-text logging',
          rule: { tool: 'CodeQL', id: 'go/clear-text-logging', name: '', description: '' },
        },
        [alert],
      ),
    )

    // Its line says where the alert is, never its chip's tool and rule again, and its row
    // leaves where to the line.
    expect(document.querySelector('[data-line]')).not.toHaveTextContent('clear-text-logging')
    await userEvent.click(
      screen.getByRole('button', { name: 'Code scanning alert CodeQL go/clear-text-logging, high' }),
    )
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(alert.url)
  })

  it('unfolds a row from a click anywhere on it, never from a control in it, nor a drag across its text', async () => {
    const handlers = actions({ onFix: vi.fn() })
    showCard(
      securityCard({
        repos: 2,
        rows: [securityRow({ name: 'web', cloned: false, pinned: true }), securityRow({ name: 'api' })],
      }),
      handlers,
    )

    const line = document.querySelector('[data-row="acme-org/web"] [data-row-line]')

    if (!(line instanceof HTMLElement)) {
      throw new Error('the row is drawn')
    }

    const toggle = screen.getByRole('button', { name: /fold acme-org\/web$/i })

    await userEvent.click(within(line).getByText('web'))
    expect(toggle).toHaveAttribute('aria-expanded', 'true')

    await userEvent.click(line)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(within(line).getByRole('button', { name: 'Fix acme-org/web…' }))
    expect(handlers.onFix).toHaveBeenCalledOnce()
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(within(line).getByRole('button', { name: 'Clone it' }))
    expect(handlers.onClone).toHaveBeenCalledOnce()
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    const selection = vi.spyOn(window, 'getSelection').mockReturnValue({ toString: () => 'web' } as Selection)
    await userEvent.click(line)
    expect(toggle, 'a drag across its text selects it').toHaveAttribute('aria-expanded', 'false')
    selection.mockRestore()

    toggle.focus()
    await userEvent.keyboard('{Enter}')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await userEvent.keyboard(' ')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
  })

  it('says in a row’s drawer when its secret scanning is shown to admins alone', async () => {
    showCard(securityCard({ rows: [securityRow({ adminOnly: ['secret-scanning'] })] }))

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    expect(
      screen.getByText(
        'Secret scanning alerts are shown only to the repository’s admins, so what is open there isn’t known.',
      ),
    ).toBeInTheDocument()
  })

  it('offers no Clone it on a sample repository', async () => {
    showCard(
      securityCard({ rows: [securityRow({ name: 'infra', cloned: false, pinned: true })] }),
      actions({ samples: true }),
    )

    expect(screen.queryByRole('button', { name: 'Clone it' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/infra' }))
    expect(screen.getByText('Not cloned: a sample repository, so nothing clones it')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clone it' })).not.toBeInTheDocument()
    expect(screen.getByTitle('A sample repository: nothing clones it')).toBeInTheDocument()
  })

  it('opens the card on GitHub from its primary, its title’s ↗, and ⌘ on its title, and shows its details from its empty space', async () => {
    showCard(securityCard(), actions({ onFix: vi.fn() }))

    await userEvent.click(document.querySelector('[data-verb="open"]') as HTMLElement)
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')

    // The ↗ by its title opens it too, as an inbox card's does, and ⌘ on its title.
    const title = document.querySelector('[data-card-title]') as HTMLElement
    await userEvent.click(within(title.closest('div') as HTMLElement).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledTimes(2)
    fireEvent.click(title, { metaKey: true })
    expect(platform.openExternal).toHaveBeenCalledTimes(3)
    expect(document.querySelector('[data-row][data-open]')).toBeNull()

    // A click on the card's empty space shows its details, as an inbox card's does.
    await userEvent.click(
      screen.getAllByRole('button', { name: 'Show details' }).find((b) => b.tabIndex === -1) as HTMLElement,
    )
    expect(document.querySelector('[data-row][data-open]')).not.toBeNull()
  })

  it('resolves a secret on GitHub from its row’s drawer on a card of many rows, and quiets a set-aside row', async () => {
    const resolveAlert = securityAlert({ url: 'https://github.com/acme-org/api/security/secret-scanning/2' })
    showCard(
      securityCard({
        kind: 'secret-scanning',
        repos: 2,
        rows: [
          rowIn('api', ctx('resolve', { pull: pull(58, 'fix', { state: 'merged' }) }), { alerts: [resolveAlert] }),
          rowIn('web', ctx('snoozed', { snoozedUntil: '2026-12-01T09:00:00Z' })),
        ],
      }),
      actions(),
      'snoozed',
    )

    const web = document.querySelector('[data-row="acme-org/web"] [data-row-line]') as HTMLElement
    expect(web).not.toHaveTextContent('On this Mac')
    expect(screen.getByText(/^Back /)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/api' }))
    await userEvent.click(screen.getByRole('button', { name: 'Resolve on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      'https://github.com/acme-org/api/security/secret-scanning/2',
    )
  })

  it('says what is happening on a row to do with no alert of its own', () => {
    showCard(securityCard({ rows: [securityRow({ name: 'api' }, [])] }))

    expect(document.querySelector('[data-row="acme-org/api"]')).toHaveTextContent('Nothing is happening about it yet')
  })

  it('fills its primary while it is the user’s move, as an inbox card’s always is beside an orange edge', () => {
    showCard(
      securityCard({
        repos: 2,
        states: [
          { state: 'todo', count: 1 },
          { state: 'fix-open', count: 1 },
        ],
        rows: [securityRow({ name: 'web' }), rowIn('api', ctx('fix-open', { pull: pull(77, 'fix') }))],
      }),
    )

    expect(document.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    const primary = screen.getByRole('button', { name: 'Open #77 on GitHub' })
    expect(primary).toHaveTextContent(/^Open #77$/)
    expect(primary).toHaveClass('border-accent/45', 'card-lit:bg-accent')
  })

  it('names a different session on a row of many, never the card’s pill’s again, in the inbox’s words', () => {
    const first = securitySession({ id: 's1', since: isoAgo({ m: 4 }) })
    const second = securitySession({ id: 's2', since: isoAgo({ m: 2 }), launchedAt: isoAgo({ m: 2 }) })
    showCard(
      securityCard({
        repos: 2,
        states: [{ state: 'fixing', count: 2 }],
        toDo: 0,
        rows: [
          rowIn('api', ctx('fixing', { session: first }), { sessions: [first] }),
          rowIn('web', ctx('fixing', { session: second }), { sessions: [second] }),
        ],
      }),
    )

    const tags = [...document.querySelectorAll('[data-row]')].map(
      (r) => within(r as HTMLElement).queryAllByRole('button', { name: /^Claude session/ }).length,
    )
    expect(tags.filter((n) => n > 0)).toHaveLength(1)
  })

  it('says a row’s age in the inbox’s short form, and its drawer’s alerts as Worktrees heads a column', async () => {
    showCard(
      securityCard({
        repos: 2,
        rows: [securityRow({ name: 'api', newestAt: isoAgo({ h: 3 }) }), securityRow({ name: 'web' })],
      }),
    )

    const api = document.querySelector('[data-row="acme-org/api"]') as HTMLElement
    expect(within(api).getByText('3h')).toBeInTheDocument()

    await userEvent.click(within(api).getByRole('button', { name: 'Unfold acme-org/api' }))
    expect(within(api).getByRole('heading', { name: /^Alerts\s*1$/ })).toBeInTheDocument()
  })

  it('names where its clone is in its drawer’s About, as a Worktrees drawer shows a path', async () => {
    showCard(
      securityCard({
        rows: [securityRow({ dir: '/Users/example/projects/example-repo', displayDir: '~/projects/example-repo' })],
      }),
    )

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    const drawer = document.querySelector('[data-drawer]') as HTMLElement
    expect(within(drawer).getByText('Path')).toBeInTheDocument()
    expect(within(drawer).getByText('~/projects/example-repo')).toBeInTheDocument()
    expect(within(drawer).getByRole('button', { name: 'Copy the path' })).toBeInTheDocument()
  })

  it('takes no action in How to read’s sample', async () => {
    const { inertActions: inertOf } = await import('./SecurityGuide')
    const inertActions = inertOf(agents())
    const target = [{ of: 'card' as const, key: 'k' }]

    inertActions.onSnooze(target, 'k', 3)
    inertActions.onDismiss(target, 'k')
    inertActions.onRestore(target, 'k')
    inertActions.onOpenPull(pull(1, 'fix'))
    inertActions.onFix?.(securityCard(), 'acme-org/x', 31)
    await expect(inertActions.onClone('acme-org/x')).resolves.toBe('')
    expect(platform.openExternal).not.toHaveBeenCalled()
  })
})

// Following a batch by fix, each moment of the plan's Following it on a row of a package's
// card: example-api's row, which the repository's batch holds, beside example-web's, to do.
describe('SecurityCardView, following a batch by fix', () => {
  const task = 'sec-example-api-20260615'
  const session = securitySession({ id: 'batch-1', prompt: 'Fix repository alerts' })
  const [base] = securityRow().units

  if (base === undefined) {
    throw new Error('the sample lost its fix')
  }

  // fix is one of the row's fixes (web/ or tools/ of the package), claimed by a batch, done
  // in one's session, or neither.
  const fix = (claimedBy: string, doneIn = ''): SecurityRow['units'][number] => ({ ...base, claimedBy, doneIn })
  // took is the row's two fixes the batch took on, done of them done in its session, and its
  // batch.
  const took = (done: number): Partial<SecurityRow> => ({
    units: [done > 0 ? fix('', task) : fix(task), done > 1 ? fix('', task) : fix(task)],
    batch: { task, units: 2, done, released: [] },
  })
  // cardOf is the package's card holding api, example-api's row, and example-web's to do.
  const cardOf = (api: SecurityRow) => securityCard({ rows: [api, rowIn('example-web', ctx('todo'))] })
  // rowLine is the line of the row on acme-org/name.
  const rowLine = (name: string) => {
    const line = document.querySelector<HTMLElement>(`[data-row="acme-org/${name}"] [data-row-line]`)

    if (line === null) {
      throw new Error(`no row on acme-org/${name}`)
    }

    return line
  }
  const tagOf = (name: string) => rowLine(name).querySelector('[data-state]')?.textContent

  it('launched: the row reads Fixing, in its repository’s session', () => {
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { ...took(0), sessions: [session] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).toHaveTextContent('in example-api’s session')
    expect(rowLine('example-api')).not.toHaveTextContent('of 2 done')
  })

  it('working: counts what its session ticked of what the batch took on there', () => {
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { ...took(1), sessions: [session] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).toHaveTextContent('in example-api’s session · 1 of 2 done')
  })

  it('reads Done in session once the session ticked every fix it took on there', () => {
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { ...took(2), sessions: [session] })))

    expect(tagOf('example-api')).toBe('Done in session')
    expect(rowLine('example-api')).toHaveTextContent('in example-api’s session')
  })

  it('never reads Done in session while another batch works on one of its fixes, and says two hold them', () => {
    // web/ claimed by the batch at work, tools/ done in a second batch's session.
    const units = [fix(task), fix('', `${task}-2`)]
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { units, sessions: [session] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).toHaveTextContent('in 2 of example-api’s sessions · 1 of 2 done')
  })

  it('names the batch’s session for its fixes alone, beside one a fix of its own is on', () => {
    // web/ claimed by the batch, tools/ fixed alone.
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { units: [fix(task), fix('')] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).toHaveTextContent('1 of 2 fixes in example-api’s session')
  })

  it('says Done in session in the story of a card of one row', () => {
    showCard(securityCard({ rows: [rowIn('example-api', ctx('fixing', { session }), took(2))] }))

    expect(document.querySelector('[data-guide="story"]')).toHaveTextContent('Done in session')
  })

  it('needs approval: the row’s state the same, its session waiting', () => {
    const asking = { ...session, needsYou: true }
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session: asking }), { ...took(1), sessions: [asking] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).toHaveTextContent('in example-api’s session · 1 of 2 done')
  })

  it('ended with its pull request open: the row reads PR #215 open', () => {
    const fixPull = pull(215, 'fix', { checksState: 'running' })
    showCard(cardOf(rowIn('example-api', ctx('fix-open', { pull: fixPull }), { ...took(2), pulls: [fixPull] })))

    expect(tagOf('example-api')).toBe('PR open')
    expect(rowLine('example-api')).toHaveTextContent('#215 · checks running')
  })

  it('ended with some unticked: the rows given back read To do again, with the agent’s reason', () => {
    const units = securityRow().units.map((u) => ({ ...u, releasedBy: task, reason: 'needs go 1.23' }))
    showCard(
      cardOf(
        rowIn('example-api', ctx('todo'), {
          units,
          batch: { task, units: 1, done: 0, released: [{ key: 'unit-0', tag: 1, reason: 'needs go 1.23' }] },
        }),
      ),
    )

    expect(tagOf('example-api')).toBe('To do')
    expect(rowLine('example-api')).toHaveTextContent('· “needs go 1.23”')
    expect(rowLine('example-web')).not.toHaveTextContent('“')
  })

  it('merged: the row waits for GitHub, as the repository’s card does', () => {
    const merged = pull(215, 'fix', { state: 'merged', mergedAt: '2026-06-15T11:00:00Z' })
    showCard(cardOf(rowIn('example-api', ctx('waiting', { pull: merged }), took(2))))

    expect(tagOf('example-api')).toBe('Waiting for GitHub')
    expect(rowLine('example-api')).toHaveTextContent('#215 merged')
  })

  it('cleared: once GitHub closed its alerts the row is gone, the card’s other rows as they were', () => {
    showCard(securityCard({ rows: [rowIn('example-web', ctx('todo')), rowIn('example-docs', ctx('todo'))] }))

    expect(document.querySelector('[data-row="acme-org/example-api"]')).toBeNull()
    expect(tagOf('example-web')).toBe('To do')
    expect(rowLine('example-web')).not.toHaveTextContent('session')
  })

  it('says nothing of a batch on a row a fix of its own is on', () => {
    showCard(cardOf(rowIn('example-api', ctx('fixing', { session }), { sessions: [session] })))

    expect(tagOf('example-api')).toBe('Fixing')
    expect(rowLine('example-api')).not.toHaveTextContent('session')
  })
})

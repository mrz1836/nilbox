import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityTab } from '../../lib/securityTab'
import type { SecurityState } from '../../lib/useSecurity'
import type {
  AgentInfo,
  AgentSession,
  RepoRules,
  Settings,
  SecurityCard,
  SecurityContext,
  SecurityProgress,
  SecurityPull,
  SecurityRow,
  SecurityStatus,
  SecurityUnit,
  SecurityView as View,
} from '../../platform'
import { renderAt } from '../../test/clock'
import {
  agentSession,
  agents as bothAgents,
  blastRow,
  alertDefaults,
  defaultPrompts,
  cloneTarget,
  fixAlert,
  fixPlan,
  fixUnit,
  launchResult,
  levelShown,
  mixedSecurityView,
  prompt,
  repoLensOf,
  securityAlert,
  securityBatch,
  securityCard,
  securityPackage,
  securityPull,
  securityPosture,
  securityProgress,
  securityRepoCard,
  securityRepoView,
  securityRow,
  securityScope,
  securitySection,
  securitySession,
  securityStatus,
  securityUnit,
  securityUnreadable,
  securityView,
  securityViewOf,
} from '../../test/fixtures'
import { deferred } from '../../test/async'
import { platform } from '../../test/platform'
import SecurityView, { type SecurityRequest } from './SecurityView'

// must is value, failing the test when there is none.
function must<T>(value: T | undefined): T {
  if (value === undefined) {
    throw new Error('the sample lost what the test reads')
  }

  return value
}

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// secretCard is a leaked secret's card, active, leaked publicly past push protection.
function secretCard(): SecurityCard {
  return securityCard(
    {
      key: 'secret-scanning:acme-org/web#1',
      kind: 'secret-scanning',
      group: 'github_personal_access_token',
      severity: 'critical',
      title: 'GitHub Personal Access Token',
      secret: {
        type: 'github_personal_access_token',
        typeName: 'GitHub Personal Access Token',
        generic: false,
        provider: 'GitHub',
      },
      rows: [securityRow({ name: 'web', severity: 'critical' })],
    },
    [],
  )
}

// dependabotOpen is a row whose Dependabot pull request, #12, the inbox holds as item 44,
// its checks failing or passing.
function dependabotOpen(failing: boolean) {
  const pull = {
    repo: 'acme-org/example-repo',
    number: 12,
    url: 'https://github.com/acme-org/example-repo/pull/12',
    state: 'open' as const,
    by: 'dependabot' as const,
    mergedAt: '',
    itemId: 44,
    title: 'Bump golang.org/x/net from 0.30.0 to 0.31.0',
    checks: failing ? 'FAILURE' : 'SUCCESS',
    checksState: 'none' as const,
    checksFailing: failing,
    review: '',
    autoMergePending: false,
    mergeBot: '',
    bumpsTo: '0.31.0',
  }

  return securityRow({
    state: 'dependabot-open',
    context: { state: 'dependabot-open', pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
  })
}

interface HostProps {
  initial: View | null
  status?: SecurityStatus | null
  // progress is how far the sweep running has got, as App's state hears it.
  progress?: SecurityProgress | null
  query?: string
  request?: SecurityRequest | null
  fixChecks?: (pull: SecurityPull) => ReactNode
  agents?: AgentInfo[]
  sessions?: AgentSession[]
  repoRules?: RepoRules
  onSettingsSaved?: (settings: Settings) => void
  onRepoRuleSettings?: () => void
  onShowItem?: (itemId: number, url: string) => void
  onClearQuery?: () => void
  onFilterBy?: (key: string, value: string) => void
  onSetFilter?: (key: string, value: string, negated?: boolean) => void
  onSnoozeSettings?: () => void
  // reload is what the tab asks to read its cards again with, as useSecurity's reload.
  reload?: () => void
  // endVisit is what the tab ends a visit to a lens with, as useSecurity's endVisit.
  endVisit?: () => void
}

// Host holds the tab's view and list as App does, taking each view a change answered with.
function Host({
  initial,
  status = securityStatus(),
  progress = null,
  query = '',
  request = null,
  fixChecks,
  agents = [],
  sessions = [],
  repoRules,
  onSettingsSaved,
  onRepoRuleSettings,
  onShowItem = vi.fn(),
  onClearQuery = vi.fn(),
  onFilterBy,
  onSetFilter,
  onSnoozeSettings,
  reload = vi.fn(),
  endVisit = vi.fn(),
}: HostProps) {
  const [view, setView] = useState(initial)
  const [shownStatus, setStatus] = useState(status)
  const [tab, setTab] = useState<SecurityTab>('open')
  const security: SecurityState = {
    view,
    status: shownStatus,
    sweeping: shownStatus?.sweeping === true || progress !== null,
    progress,
    error: '',
    setView: (next) => {
      setView(next)
    },
    visit: vi.fn(() => Promise.resolve(null)),
    endVisit,
    setStatus,
    reload,
  }

  return (
    <SecurityView
      security={security}
      tab={tab}
      onTab={setTab}
      query={query}
      onClearQuery={onClearQuery}
      onFilterBy={onFilterBy}
      onSetFilter={onSetFilter}
      onSnoozeSettings={onSnoozeSettings}
      repoRules={repoRules}
      onSettingsSaved={onSettingsSaved}
      onRepoRuleSettings={onRepoRuleSettings}
      request={request}
      agents={agents}
      sessions={sessions}
      snoozeDays={3}
      toastSeconds={12}
      cloneWhere="~/projects"
      onShowItem={onShowItem}
      fixChecks={fixChecks}
    />
  )
}

// Plain is the tab over view as given, on its Open list, so a test can hand it a refreshed
// view as App does after a sweep.
function Plain({ view, request }: { view: View; request: SecurityRequest | null }) {
  const security: SecurityState = {
    view,
    status: securityStatus(),
    sweeping: false,
    progress: null,
    error: '',
    setView: vi.fn(),
    visit: vi.fn(() => Promise.resolve(null)),
    endVisit: vi.fn(),
    setStatus: vi.fn(),
    reload: vi.fn(),
  }

  return (
    <SecurityView
      security={security}
      tab="open"
      onTab={vi.fn()}
      query=""
      onClearQuery={vi.fn()}
      request={request}
      agents={[]}
      sessions={[]}
      snoozeDays={3}
      toastSeconds={12}
      cloneWhere="~/projects"
      onShowItem={vi.fn()}
    />
  )
}

// openAlertActions opens a card's ⋯ and its Alert actions, as the inbox gathers its Inbox
// actions, and returns the submenu's queries.
async function openAlertActions(card: HTMLElement) {
  await userEvent.click(within(card).getByRole('button', { name: 'More actions' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Alert actions' }))

  return within(screen.getByRole('menu', { name: 'Alert actions' }))
}

// cardNamed is the card whose title is name.
function cardNamed(name: string | RegExp): HTMLElement {
  return screen.getByRole('listitem', { name })
}

describe('SecurityView', () => {
  it('shows each list’s cards with their counts, the sweep, and the order, as the inbox heads its lists', () => {
    renderAt(<Host initial={securityView()} />)

    expect(screen.getByRole('button', { name: 'Check now' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'How to read the Security tab' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveTextContent('1')
    expect(screen.getByRole('tab', { name: /Snoozed/ }).querySelector('svg')).not.toBeNull()
    // Each tab's tooltip names what its count counts: cards by fix here.
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveAttribute('title', '1 card by fix')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('title', 'Snoozed · 1 card by fix')
    expect(screen.getByRole('radiogroup', { name: 'Sort alerts by' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Level' })).toBeChecked()
    expect(cardNamed('golang.org/x/net')).toBeInTheDocument()
    expect(screen.getByText('10m ago').parentElement).toHaveTextContent('Read 10m ago')
  })

  it('sorts by the order chosen, which Go keeps and orders, under quiet headings', async () => {
    const byRepo = securityView({ order: 'repo' })
    platform.setSecuritySortOrder.mockResolvedValue({
      ...byRepo,
      shown: {
        ...byRepo.shown,
        open: [securitySection({ heading: 'acme-org/example-repo', pinned: true, cards: byRepo.open })],
      },
    })
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('radio', { name: 'Repo' }))

    expect(platform.setSecuritySortOrder).toHaveBeenCalledExactlyOnceWith('repo')
    expect(await screen.findByRole('heading', { name: /acme-org\/example-repo/ })).toHaveTextContent('pinned')
    expect(screen.getByRole('radio', { name: 'Repo' })).toBeChecked()
  })

  it('says why an order wasn’t kept', async () => {
    platform.setSecuritySortOrder.mockRejectedValue(new Error('Sort the Security tab by level, recent, repo, or org.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('radio', { name: 'Org' }))

    expect(await screen.findByText('Sort the Security tab by level, recent, repo, or org.')).toBeInTheDocument()
  })

  it('snoozes a card from its menu, says until when as the inbox does, and Undo brings it back', async () => {
    const until = '2026-11-28T09:00:00Z'
    const snoozed = securityView({ open: [], snoozed: [securityCard({ snoozedUntil: until })] })
    platform.snoozeSecurity.mockResolvedValue(snoozed)
    platform.restoreSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    const menu = await openAlertActions(cardNamed(/golang/))
    await userEvent.click(menu.getByRole('menuitem', { name: 'Snooze' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /^3 days/ }))

    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'card', key: 'dependabot:go/golang.org/x/net' }],
      3,
    )
    expect(await screen.findByText(/^Snoozed until /)).toBeInTheDocument()
    expect(screen.getByText('· golang.org/x/net')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'card', key: 'dependabot:go/golang.org/x/net' },
    ])
    expect(await screen.findByRole('listitem', { name: /golang.org\/x\/net/ })).toBeInTheDocument()
  })

  it('snoozes a card for the Snooze button’s own length, and opens the snooze settings from its picker', async () => {
    const onSnoozeSettings = vi.fn()
    platform.snoozeSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} onSnoozeSettings={onSnoozeSettings} />)

    const triage = cardNamed(/golang/).querySelector('[data-triage]') as HTMLElement
    await userEvent.click(within(triage).getByRole('button', { name: 'Snooze for 3 days' }))
    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'card', key: 'dependabot:go/golang.org/x/net' }],
      3,
    )

    await userEvent.click(within(triage).getByRole('button', { name: 'Snooze for…' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Snooze settings…' }))
    expect(onSnoozeSettings).toHaveBeenCalledOnce()
  })

  it('dismisses one alert from its row’s drawer, on this Mac alone', async () => {
    platform.dismissSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss #7 on acme-org/example-repo' }))

    expect(platform.dismissSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'alert', key: 'dependabot:acme-org/example-repo#7' },
    ])
    expect(await screen.findByText('· #7 on acme-org/example-repo')).toBeInTheDocument()
    expect(screen.getByText('· #7 on acme-org/example-repo').parentElement).toHaveTextContent(/^Dismissed/)
  })

  it('says a refusal in its toast', async () => {
    platform.dismissSecurity.mockRejectedValue(new Error('That card or alert isn’t open on the Security tab any more.'))
    renderAt(<Host initial={securityView()} />)

    const triage = cardNamed(/golang/).querySelector('[data-triage]') as HTMLElement
    await userEvent.click(within(triage).getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByText(/^Could not dismiss “golang.org\/x\/net/)).toBeInTheDocument()
    expect(screen.getByText('· That card or alert isn’t open on the Security tab any more.')).toBeInTheDocument()
  })

  it('brings a snoozed card back with its primary, as an inbox card’s Unsnooze', async () => {
    platform.restoreSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))
    await userEvent.click(within(cardNamed(/^Clear-text logging/)).getByRole('button', { name: 'Unsnooze' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'card', key: 'code-scanning:CodeQL/go/clear-text-logging' },
    ])
    expect(await screen.findByText('Unsnoozed')).toBeInTheDocument()
  })

  it('never says it brought back what Go says changed nothing', async () => {
    platform.restoreSecurity.mockRejectedValue(
      new Error('That isn’t set aside any more, so there is nothing to bring back.'),
    )
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))
    await userEvent.click(
      (await openAlertActions(cardNamed(/^Clear-text logging/))).getByRole('menuitem', { name: 'Unsnooze' }),
    )

    expect(
      await screen.findByText('· That isn’t set aside any more, so there is nothing to bring back.'),
    ).toBeInTheDocument()
    expect(screen.queryByText(/^Unsnoozed/)).not.toBeInTheDocument()
  })

  it('sets one repository’s alerts aside from a card of the Repo order, and says so', async () => {
    const view = securityView({ order: 'repo' })
    const shown = {
      ...view.shown,
      open: [securitySection({ heading: 'acme-org/example-repo', pinned: false, cards: view.open })],
    }
    platform.snoozeSecurity.mockResolvedValue(view)
    renderAt(<Host initial={{ ...view, shown }} />)

    const triage = cardNamed(/golang/).querySelector('[data-triage]') as HTMLElement
    await userEvent.click(within(triage).getByRole('button', { name: 'Snooze for 3 days' }))

    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'alert', key: 'dependabot:acme-org/example-repo#7' }],
      3,
    )
    expect(await screen.findByText(/ on acme-org\/example-repo$/)).toBeInTheDocument()
  })

  it('says Nothing open, as an inbox list’s empty tab, with what the sweep learned, and what it couldn’t read', async () => {
    const empty = securityView({ open: [], snoozed: [], badge: 0 })
    renderAt(
      <Host
        initial={empty}
        status={securityStatus({
          unreadable: [securityUnreadable({ problem: 'Not accessible' })],
          scopes: [securityScope()],
        })}
      />,
    )

    expect(
      screen.getByText(/^Nothing open that the sweep could read\. Dependabot alerts on 3 of 3/),
    ).toBeInTheDocument()
    expect(
      screen.getByText('Code scanning can’t be read on 1 repository · Secret scanning needs another scope'),
    ).toBeInTheDocument()
    expect(screen.queryByText('gh auth refresh -s security_events')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    expect(screen.getByText('Code scanning can’t be read on octo-user/notes: Not accessible')).toBeInTheDocument()
    expect(screen.getByText('gh auth refresh -s security_events')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    expect(screen.queryByText('gh auth refresh -s security_events')).not.toBeInTheDocument()
  })

  it('says one warning whole, with nothing to unfold', () => {
    renderAt(
      <Host
        initial={securityView()}
        status={securityStatus({ unreadable: [securityUnreadable({ problem: 'Not accessible' })] })}
      />,
    )

    expect(screen.getByText('Code scanning can’t be read on octo-user/notes: Not accessible')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show' })).not.toBeInTheDocument()
  })

  it('hides the warnings on this Mac with the banner’s close, until what they say changes', async () => {
    const warned = securityUnreadable({ problem: 'Not accessible' })
    const scope = securityScope()
    platform.setSecurityWarningsHidden.mockResolvedValueOnce(
      securityStatus({ unreadable: [{ ...warned, hidden: true }], scopes: [{ ...scope, hidden: true }], hidden: 2 }),
    )
    const { rerender } = renderAt(
      <Host initial={securityView()} status={securityStatus({ unreadable: [warned], scopes: [scope] })} />,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Hide these warnings' }))

    expect(platform.setSecurityWarningsHidden).toHaveBeenCalledExactlyOnceWith([warned.key, scope.key], true)
    expect(screen.queryByText(/can’t be read on/)).not.toBeInTheDocument()

    // A warning that wasn't hidden, as one raised since, brings the banner back whole.
    rerender(
      <Host
        key="changed"
        initial={securityView()}
        status={securityStatus({
          unreadable: [{ ...warned, hidden: true }, securityUnreadable({ name: 'web', key: 'unreadable:web' })],
          scopes: [{ ...scope, hidden: true }],
        })}
      />,
    )
    expect(
      screen.getByText('Code scanning can’t be read on 2 repositories · Secret scanning needs another scope'),
    ).toBeInTheDocument()
  })

  it('hides the warnings while sample alerts stand in until the window reloads, never on this Mac', async () => {
    const warned = securityUnreadable({ problem: 'Not accessible' })
    renderAt(<Host initial={securityView({ samples: true })} status={securityStatus({ unreadable: [warned] })} />)

    await userEvent.click(screen.getByRole('button', { name: 'Hide these warnings' }))

    expect(screen.queryByText('Code scanning can’t be read on octo-user/notes: Not accessible')).not.toBeInTheDocument()
    expect(platform.setSecurityWarningsHidden).not.toHaveBeenCalled()
  })

  it('says quietly, never as a warning, where secret scanning is shown to admins alone, in one line it can hide', async () => {
    const notes = securityUnreadable({ name: 'notes', list: 'secret-scanning', key: 'unreadable:notes' })
    const web = securityUnreadable({ name: 'web', list: 'secret-scanning', key: 'unreadable:web' })
    platform.setSecurityWarningsHidden.mockResolvedValueOnce(
      securityStatus({
        adminOnly: [
          { ...notes, hidden: true },
          { ...web, hidden: true },
        ],
      }),
    )
    renderAt(<Host initial={securityView()} status={securityStatus({ adminOnly: [notes, web] })} />)

    const quiet = document.querySelector('[data-admin-only]')?.closest('[data-tone]') as HTMLElement
    expect(quiet).toHaveAttribute('data-tone', 'muted')
    expect(quiet).toHaveTextContent('Secret scanning isn’t read on 2 repositories · shown only to admins · Show')
    expect(within(quiet).queryByText('octo-user/notes')).not.toBeInTheDocument()

    await userEvent.click(within(quiet).getByRole('button', { name: 'Show' }))
    expect(within(quiet).getByText('octo-user/notes')).toBeInTheDocument()
    expect(within(quiet).getByText('octo-user/web')).toBeInTheDocument()

    await userEvent.click(within(quiet).getByRole('button', { name: 'Hide this note' }))
    expect(platform.setSecurityWarningsHidden).toHaveBeenCalledExactlyOnceWith([notes.key, web.key], true)
    expect(document.querySelector('[data-admin-only]')).toBeNull()
  })

  it('never says Nothing open plainly while some repository’s secret scanning is its admins’ alone', () => {
    renderAt(
      <Host
        initial={securityView({ open: [], snoozed: [], badge: 0 })}
        status={securityStatus({ adminOnly: [securityUnreadable({ name: 'notes', list: 'secret-scanning' })] })}
      />,
    )

    expect(screen.getByText(/^Nothing open that the sweep could read\./)).toBeInTheDocument()
  })

  it('says Nothing open when every repository reads clean', () => {
    renderAt(<Host initial={securityView({ open: [], snoozed: [], badge: 0 })} />)

    expect(screen.getByText(/^Nothing open\. Dependabot alerts on 3 of 3/)).toBeInTheDocument()
  })

  it('says what is set aside, never the alerts open, after Nothing open', () => {
    const aside = securityView({ open: [], dismissed: [securityCard()], badge: 0 })
    renderAt(
      <Host
        initial={aside}
        status={securityStatus({
          open: 16,
          unreadable: [securityUnreadable()],
        })}
      />,
    )

    expect(
      screen.getByText(
        'Nothing open that the sweep could read. Dependabot alerts on 3 of 3 repositories, code scanning on 2, secret scanning on 2. 1 snoozed, 1 dismissed on this Mac.',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByText(/alerts open/)).not.toBeInTheDocument()
  })

  it('narrows the list by the toolbar’s filter, counting what matches', () => {
    const view = securityView({ open: [securityCard(), secretCard()] })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} query="is:secret" />)

    expect(cardNamed('GitHub Personal Access Token')).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: /golang/ })).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1 of 2')
  })

  it('bumps a package card the filter narrows to what the rows it keeps need', () => {
    const later = {
      ghsa: 'GHSA-r4d2-us00-xnet',
      cves: [],
      severity: 'medium' as const,
      summary: 'A panic in the HTML tokenizer',
      url: '',
      patchedVersion: '0.33.0',
      alerts: 1,
    }
    const card = securityCard({
      repos: 2,
      package: securityPackage({ to: '0.33.0', advisories: [...securityPackage().advisories, later] }),
      rows: [
        securityRow({ name: 'api' }),
        securityRow({ name: 'web' }, [
          securityAlert({ key: 'dependabot:acme-org/web#9', number: 9, ghsa: 'GHSA-r4d2-us00-xnet' }),
        ]),
      ],
    })
    const view = securityView({ open: [card] })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} query="repo:acme-org/api" />)

    expect(cardNamed(/golang/).querySelector('h3')).toHaveTextContent('golang.org/x/net → 0.31.0')
  })

  it('ends a list the filter hides some of with how many, and clears the filter from there', async () => {
    const onClearQuery = vi.fn()
    const view = securityView({ open: [securityCard(), secretCard(), { ...secretCard(), key: 'other' }] })
    renderAt(
      <Host initial={{ ...view, shown: levelShown(view) }} query="kind:dependabot" onClearQuery={onClearQuery} />,
    )

    expect(screen.getByText('2 more cards don’t match “kind:dependabot”')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear filter' }))
    expect(onClearQuery).toHaveBeenCalledOnce()
  })

  it('says nothing more under a list the filter hides none of', () => {
    renderAt(<Host initial={securityView()} query="golang" />)

    expect(cardNamed(/golang/)).toBeInTheDocument()
    expect(screen.queryByText(/match “golang”/)).not.toBeInTheDocument()
  })

  it('counts a card the Repo order shows on many repositories once, as the list counts it', () => {
    const card = securityCard({
      rows: [securityRow({ name: 'api' }), securityRow({ name: 'web' })],
    })
    const view = securityView({ open: [card, secretCard()], order: 'repo' })
    const narrowed = (name: string) => ({ ...card, rows: card.rows.filter((r) => r.name === name) })
    const shown = {
      ...view.shown,
      open: [
        securitySection({ heading: '', pinned: false, cards: [secretCard()] }),
        securitySection({ heading: 'acme-org/api', pinned: false, cards: [narrowed('api')] }),
        securitySection({
          heading: 'acme-org/web',
          pinned: false,
          cards: [narrowed('web'), { ...secretCard(), key: 'x' }],
        }),
      ],
    }
    renderAt(<Host initial={{ ...view, shown }} query="kind:dependabot" />)

    expect(screen.getAllByRole('listitem', { name: /golang/ })).toHaveLength(2)
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1 of 2')
  })

  it('says when the filter matches nothing, as the inbox does, and clears it', async () => {
    const onClearQuery = vi.fn()
    renderAt(<Host initial={securityView()} query="kind:secret-scanning" onClearQuery={onClearQuery} />)

    expect(screen.getByText('No items match “kind:secret-scanning”')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear filter' }))
    expect(onClearQuery).toHaveBeenCalledOnce()
  })

  it('hides the list when the filter matches nothing anywhere, as an inbox list with no match hides', () => {
    renderAt(<Host initial={securityView()} query="kind:secret-scanning" />)

    expect(document.querySelector('section[aria-label="Security alerts"]')).not.toBeVisible()
    expect(screen.getByText('No matches here')).not.toBeVisible()
  })

  it('refreshes one card from GitHub and shows the view Go answers with, saying when the card closed', async () => {
    platform.refreshSecurityCard.mockResolvedValue(securityView({ open: [] }))
    renderAt(<Host initial={securityView()} />)

    const card = cardNamed(/golang/)
    await userEvent.click(within(card).getByRole('button', { name: 'Refresh from GitHub' }))

    expect(platform.refreshSecurityCard).toHaveBeenCalledExactlyOnceWith(securityCard().key)
    expect(await screen.findByText('No longer open on GitHub')).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: /golang/ })).not.toBeInTheDocument()
  })

  it('says why a card’s refresh failed, leaving the card as it was', async () => {
    platform.refreshSecurityCard.mockRejectedValue(new Error('No GitHub token to read the alerts with.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(within(cardNamed(/golang/)).getByRole('button', { name: 'Refresh from GitHub' }))

    const title = await screen.findByText(/^Could not refresh “golang/)
    expect(title.closest('[role="status"]')).toHaveTextContent('No GitHub token to read the alerts with.')
    expect(cardNamed(/golang/)).toBeInTheDocument()
  })

  it('pins or mutes a card’s repository from its menu, as an inbox card’s does, and Undo puts the rule back', async () => {
    const onSettingsSaved = vi.fn()
    renderAt(<Host initial={securityView()} repoRules={{ pinned: [], muted: [] }} onSettingsSaved={onSettingsSaved} />)

    const menu = await openAlertActions(cardNamed(/golang/))
    await userEvent.click(menu.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Mute acme-org/example-repo' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/example-repo', 'muted')
    expect(await screen.findByText('Muted acme-org/example-repo')).toBeInTheDocument()
    expect(onSettingsSaved).toHaveBeenCalledOnce()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(platform.setRepoRule).toHaveBeenLastCalledWith('acme-org/example-repo', '')
  })

  it('opens every pinned and muted repository in Settings from a card’s menu', async () => {
    const onRepoRuleSettings = vi.fn()
    renderAt(
      <Host initial={securityView()} repoRules={{ pinned: [], muted: [] }} onRepoRuleSettings={onRepoRuleSettings} />,
    )

    const menu = await openAlertActions(cardNamed(/golang/))
    await userEvent.click(menu.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Pinned and muted…' }))

    expect(onRepoRuleSettings).toHaveBeenCalledOnce()
  })

  it('opens a related pull request the inbox holds in its sheet, from a card’s next move', async () => {
    const onShowItem = vi.fn()
    renderAt(
      <Host
        initial={securityView({ open: [securityCard({ rows: [dependabotOpen(false)] })] })}
        onShowItem={onShowItem}
      />,
    )

    await userEvent.click(within(cardNamed(/golang/)).getByRole('button', { name: /#12/ }))

    expect(onShowItem).toHaveBeenCalledExactlyOnceWith(44, 'https://github.com/acme-org/example-repo/pull/12')
  })

  it('unfolds each notice’s list on its own, with Show and Hide', async () => {
    renderAt(
      <Host
        initial={securityView()}
        status={securityStatus({
          unreadable: [securityUnreadable({ problem: 'Not accessible' })],
          scopes: [securityScope()],
          adminOnly: [securityUnreadable({ name: 'notes', list: 'secret-scanning', key: 'unreadable:notes' })],
        })}
      />,
    )

    const [warnings, admins] = screen.getAllByRole('button', { name: 'Show' })
    await userEvent.click(warnings as HTMLElement)
    await userEvent.click(admins as HTMLElement)

    expect(screen.getByText('gh auth refresh -s security_events')).toBeInTheDocument()
    expect(screen.getByText('octo-user/notes')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Hide' })).toHaveLength(2)
  })

  it('names under a repository’s heading no repository again on its cards’ rows', () => {
    const view = securityView({ order: 'repo' })
    const shown = {
      ...view.shown,
      open: [securitySection({ heading: 'acme-org/example-repo', pinned: false, cards: view.open })],
    }
    renderAt(<Host initial={{ ...view, shown }} />)

    const row = document.querySelector('[data-row="acme-org/example-repo"] [data-row-line]') as HTMLElement
    expect(row).not.toHaveTextContent('example-repo')
  })

  it('points to the lists that hold what the filter matches, as an inbox list does', async () => {
    renderAt(<Host initial={securityView()} query="clear-text" />)

    expect(screen.getByText('No matches here')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '1 in Snoozed' }))
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('aria-selected', 'true')
  })

  it('filters by a row’s repository, as an inbox card’s does', async () => {
    const onFilterBy = vi.fn()
    renderAt(<Host initial={securityView()} onFilterBy={onFilterBy} />)

    await userEvent.click(screen.getByRole('button', { name: 'Filter by repository acme-org/example-repo' }))
    expect(onFilterBy).toHaveBeenCalledExactlyOnceWith('repo', 'acme-org/example-repo')
    expect(document.querySelector('[data-row]')).not.toHaveAttribute('data-open')
  })

  it('closes its toast, and says a refusal of Undo', async () => {
    platform.dismissSecurity.mockResolvedValue(securityView())
    platform.restoreSecurity.mockRejectedValue(new Error('The alerts could not be brought back.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click((await openAlertActions(cardNamed(/golang/))).getByRole('menuitem', { name: 'Dismiss' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))

    expect(await screen.findByText('· The alerts could not be brought back.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => {
      expect(screen.queryByText('· The alerts could not be brought back.')).not.toBeInTheDocument()
    })
  })

  it('marks the card asked for, on the list that holds it', () => {
    renderAt(<Host initial={securityView()} request={{ key: 'dependabot:go/golang.org/x/net', seq: 1 }} />)

    expect(cardNamed('golang.org/x/net')).toHaveAttribute('data-highlighted')
  })

  it('scrolls to the card asked for once, never again as the list refreshes, and lets its mark fade', () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })

    try {
      const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
      const request = { key: 'dependabot:go/golang.org/x/net', seq: 1 }
      const { rerender } = renderAt(<Plain view={securityView()} request={request} />)

      expect(scroll).toHaveBeenCalledOnce()

      rerender(<Plain view={securityView({ badge: 2 })} request={request} />)
      rerender(<Plain view={securityView({ badge: 3 })} request={request} />)
      expect(scroll).toHaveBeenCalledOnce()
      expect(cardNamed(/golang/)).toHaveAttribute('data-highlighted')

      act(() => {
        vi.advanceTimersByTime(4000)
      })
      expect(cardNamed(/golang/)).not.toHaveAttribute('data-highlighted')

      rerender(<Plain view={securityView()} request={{ ...request, seq: 2 }} />)
      expect(scroll).toHaveBeenCalledTimes(2)
      expect(cardNamed(/golang/)).toHaveAttribute('data-highlighted')
    } finally {
      vi.useRealTimers()
    }
  })

  it('waits for the card asked for to show before scrolling to it', () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    const request = { key: 'dependabot:go/golang.org/x/net', seq: 1 }
    const { rerender } = renderAt(<Plain view={securityView({ open: [] })} request={request} />)

    expect(scroll).not.toHaveBeenCalled()

    rerender(<Plain view={securityView()} request={request} />)
    expect(scroll).toHaveBeenCalledOnce()
  })

  it('draws a long list’s first cards, and more as its end comes near or its button asks', async () => {
    renderAt(<Host initial={securityViewOf(100)} />)

    expect(document.querySelectorAll('[data-card]')).toHaveLength(40)
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('100')

    await userEvent.click(screen.getByRole('button', { name: 'Show 40 more of 60' }))
    expect(document.querySelectorAll('[data-card]')).toHaveLength(80)

    await userEvent.click(screen.getByRole('button', { name: 'Show 20 more of 20' }))
    expect(document.querySelectorAll('[data-card]')).toHaveLength(100)
    expect(screen.queryByRole('button', { name: /^Show \d+ more of/ })).not.toBeInTheDocument()
  })

  it('never leaves the cards last of their parent, as Show more and the filter’s note come and go', async () => {
    // The app's WebKit restyles every element inside one whose :last-child changes: every
    // card drawn, were the cards' <div> left last as Show more remounts or leaves.
    const { rerender } = renderAt(<Host initial={securityViewOf(50)} />)
    const cards = () => must(document.querySelector('[data-card]')?.closest('section')?.parentElement ?? undefined)
    const last = () => cards().parentElement?.lastElementChild

    expect(last()).not.toBe(cards())

    await userEvent.click(screen.getByRole('button', { name: 'Show 10 more of 10' }))
    expect(screen.queryByRole('button', { name: /^Show \d+ more of/ })).not.toBeInTheDocument()
    expect(last(), 'once every card is drawn').not.toBe(cards())

    rerender(<Host initial={securityViewOf(50)} query="kind:dependabot" />)
    expect(last(), 'while the filter’s note shows').not.toBe(cards())
  })

  it('draws a long list from its first cards again for another list, order, or filter', async () => {
    const { rerender } = renderAt(<Host initial={securityViewOf(100)} />)

    await userEvent.click(screen.getByRole('button', { name: 'Show 40 more of 60' }))
    expect(document.querySelectorAll('[data-card]')).toHaveLength(80)

    rerender(<Host initial={securityViewOf(100)} query="kind:dependabot" />)
    expect(document.querySelectorAll('[data-card]')).toHaveLength(40)
  })

  it('counts and sets aside a whole section under its heading, whatever of it is drawn', () => {
    const cards = securityViewOf(60).open.map((c) => ({
      ...c,
      rows: c.rows.map((r) => ({ ...r, owner: 'acme-org', name: 'api' })),
    }))
    const view = securityView({
      order: 'repo',
      open: cards,
      shown: {
        open: [securitySection({ heading: 'acme-org/api', repo: 'acme-org/api', cards })],
        snoozed: [],
        dismissed: [],
      },
    })

    renderAt(<Host initial={view} />)

    expect(document.querySelectorAll('[data-card]')).toHaveLength(40)
    expect(screen.getByRole('heading', { name: /acme-org\/api/ })).toHaveTextContent('60 cards')
  })

  it('draws the card asked for past the first cards, and scrolls to it', () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    const view = securityViewOf(100)
    const far = must(view.open[90]).key

    renderAt(<Plain view={view} request={{ key: far, seq: 1 }} />)

    expect(document.querySelectorAll('[data-card]')).toHaveLength(91)
    expect(scroll).toHaveBeenCalledOnce()
    expect(document.querySelector(`[data-card="${CSS.escape(far)}"]`)).toHaveAttribute('data-highlighted')
  })

  it('clones a pinned repository with no clone, on a click', async () => {
    const view = securityView({
      open: [securityCard({ rows: [securityRow({ name: 'infra', cloned: false, pinned: true })] })],
    })
    platform.cloneRepository.mockResolvedValue(cloneTarget({ repo: 'acme-org/infra', dir: '~/projects/infra' }))
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} />)

    expect(screen.getByText('Not cloned')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clone it' }))

    expect(platform.cloneRepository).toHaveBeenCalledExactlyOnceWith('acme-org/infra')
    expect(await screen.findByText('Cloned acme-org/infra into ~/projects/infra')).toBeInTheDocument()
  })

  it('says a repository cloned outside the app is already cloned', async () => {
    const view = securityView({ open: [securityCard({ rows: [securityRow({ name: 'infra', cloned: false })] })] })
    platform.cloneRepository.mockResolvedValue(cloneTarget({ repo: 'acme-org/infra', dir: '~/src/infra', found: true }))
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} />)

    await userEvent.click(screen.getByRole('button', { name: 'Clone it' }))

    expect(await screen.findByText('acme-org/infra is already cloned, in ~/src/infra')).toBeInTheDocument()
    expect(screen.queryByText(/^Cloned /)).not.toBeInTheDocument()
  })

  it('offers neither Clone it nor Fix checks on sample alerts, and its Fix dialog launches nothing', async () => {
    const failing = dependabotOpen(true)
    const view = securityView({
      samples: true,
      open: [
        securityCard({ rows: [securityRow({ name: 'infra', cloned: false, pinned: true })] }),
        securityCard({ key: 'dependabot:GHSA-other', title: 'Another advisory', rows: [failing] }),
      ],
    })
    const fixChecks = vi.fn(() => <button type="button">Fix checks on #12</button>)
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} fixChecks={fixChecks} />)

    expect(screen.getByText('Not cloned')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clone it' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Fix checks on #12' })).not.toBeInTheDocument()
    expect(fixChecks).not.toHaveBeenCalled()

    await userEvent.click(within(cardNamed(/golang/)).getByRole('button', { name: /^Fix golang.*…$/ }))

    const dialog = await screen.findByRole('dialog', { name: 'Fix the alert' })
    expect(within(dialog).getByText(/Sample alerts, on sample repositories/)).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: /^Open/ })).toBeDisabled()
  })

  it('says why a clone failed, beside its button', async () => {
    const view = securityView({ open: [securityCard({ rows: [securityRow({ name: 'infra', cloned: false })] })] })
    platform.cloneRepository.mockRejectedValue(
      new Error('clone acme-org/infra into ~/projects/infra: it already exists'),
    )
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} />)

    await userEvent.click(screen.getByRole('button', { name: 'Clone it' }))

    expect(await screen.findByText('clone acme-org/infra into ~/projects/infra: it already exists')).toBeInTheDocument()
  })

  it('opens How to read, a sample card with its parts numbered, the legend, and the key', async () => {
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'How to read the Security tab' }))

    const dialog = await screen.findByRole('dialog', { name: 'How to read the Security tab' })
    const sample = within(dialog).getByTestId('security-guide-sample')
    expect(sample).toHaveAttribute('inert')

    // One marker for each paragraph, each on the part of the sample its paragraph says.
    const legend = within(dialog).getByRole('list', { name: 'The parts of a Security card' })
    const parts = [...dialog.querySelectorAll('[data-marker]')].map((m) => m.getAttribute('data-marker'))
    expect(parts).toHaveLength(within(legend).getAllByRole('listitem').length)
    expect(parts).toEqual(['edge', 'avatar', 'title', 'story', 'byline', 'chips', 'track', 'actions', 'rows', 'blast'])

    expect(parts.filter((part) => sample.querySelector(`[data-guide="${String(part)}"]`) === null)).toEqual([])

    expect(within(legend).getByText('Whose move')).toBeInTheDocument()
    expect(within(dialog).getByText('Waiting for approval')).toBeInTheDocument()
    expect(within(dialog).getAllByText('How bad')).toHaveLength(2)

    await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('opens the Fix dialog on the card, its code loaded on the first Fix…', async () => {
    platform.listPrompts.mockResolvedValue([
      prompt({ id: 31, nickname: 'Fix security alert', appliesTo: 'alert', alertKinds: ['dependabot'] }),
    ])
    renderAt(<Host initial={securityView()} agents={bothAgents()} />)

    await userEvent.click(within(cardNamed(/golang/)).getByRole('button', { name: /^Fix golang.*…$/ }))

    const dialog = await screen.findByRole('dialog', { name: 'Fix the alert' })
    expect(within(dialog).getByRole('checkbox', { name: /acme-org\/example-repo/ })).toBeChecked()
    expect(await within(dialog).findByRole('button', { name: 'Open 1 in Claude' })).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('opens the whole card’s Fix dialog from a repository’s card in the Repo order, that repository first', async () => {
    const card = securityCard({
      repos: 2,
      rows: [securityRow({ name: 'api' }), securityRow({ name: 'web' })],
    })
    const narrowed = { ...card, repos: 1, rows: [securityRow({ name: 'web' })] }
    const view = securityView({
      open: [card],
      snoozed: [],
      order: 'repo',
      shown: {
        open: [
          securitySection({
            heading: 'acme-org/api',
            cards: [{ ...card, repos: 1, rows: [securityRow({ name: 'api' })] }],
          }),
          securitySection({ heading: 'acme-org/web', pinned: false, cards: [narrowed] }),
        ],
        snoozed: [],
        dismissed: [],
      },
    })
    renderAt(<Host initial={view} />)

    const web = screen.getByRole('region', { name: 'acme-org/web' })
    await userEvent.click(within(web).getByRole('button', { name: /^Fix golang.*…$/ }))

    const dialog = await screen.findByRole('dialog', { name: 'Fix the alert' })
    const boxes = within(dialog).getAllByRole('checkbox')
    expect(boxes).toHaveLength(2)
    expect(boxes[0]).toHaveAccessibleName(/acme-org\/web/)
    expect(boxes[1]).toHaveAccessibleName(/acme-org\/api/)
  })

  it('offers Fix checks on a Dependabot pull request whose checks fail, as the inbox launches it', () => {
    const view = securityView({
      open: [securityCard({ states: [{ state: 'dependabot-open', count: 1 }], rows: [dependabotOpen(true)] })],
    })
    const fixChecks = vi.fn((pull: SecurityPull) => (
      <button type="button">{`Fix checks on #${String(pull.number)}`}</button>
    ))
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} fixChecks={fixChecks} />)

    expect(screen.getByRole('button', { name: 'Fix checks on #12' })).toBeInTheDocument()
    expect(fixChecks).toHaveBeenCalledWith(expect.objectContaining({ number: 12, itemId: 44 }))
  })

  it('follows a fixed row through its fix: its session, its pull request, the merge, and gone', () => {
    const fixPull = (state: 'open' | 'merged') => ({
      repo: 'acme-org/example-repo',
      number: 123,
      url: 'https://github.com/acme-org/example-repo/pull/123',
      state,
      by: 'fix' as const,
      mergedAt: state === 'merged' ? '2026-06-15T10:00:00Z' : '',
      itemId: 0,
      title: '',
      checks: '',
      checksState: 'none' as const,
      checksFailing: false,
      review: '',
      autoMergePending: false,
      mergeBot: '',
      bumpsTo: '',
    })
    const at = (state: SecurityRow['state'], over: Partial<SecurityContext> = {}, stillWaiting = false) => {
      const context: SecurityContext = {
        state,
        pull: null,
        session: null,
        routine: null,
        dependabotError: null,
        snoozedUntil: '',
        ...over,
      }
      const card = securityCard({
        states: [{ state, count: 1 }],
        toDo: state === 'todo' ? 1 : 0,
        rows: [securityRow({ state, context, stillWaiting })],
      })
      const view = securityView({ open: [card], snoozed: [], badge: state === 'todo' ? 1 : 0 })

      return { ...view, shown: levelShown(view) }
    }
    const edge = () =>
      cardNamed(/golang/)
        .querySelector('[data-edge]')
        ?.getAttribute('data-edge')
    const { rerender } = renderAt(<Plain view={at('todo')} request={null} />)

    expect(edge()).toBe('yours')
    expect(within(cardNamed(/golang/)).getByRole('button', { name: /^Fix golang.*…$/ })).toBeEnabled()

    rerender(
      <Plain
        view={at('fixing', {
          session: securitySession({ id: 's-fix' }),
        })}
        request={null}
      />,
    )
    expect(edge()).toBe('agent')
    expect(within(cardNamed(/golang/)).queryByRole('button', { name: /^Fix golang.*…$/ })).not.toBeInTheDocument()
    expect(within(cardNamed(/golang/)).getByRole('button', { name: /^claude session: working/ })).toBeInTheDocument()
    expect(within(cardNamed(/golang/)).getAllByText('Fixing').length).toBeGreaterThan(0)

    rerender(<Plain view={at('fix-open', { pull: fixPull('open') })} request={null} />)
    expect(edge()).toBe('waiting')
    expect(within(cardNamed(/golang/)).getByRole('button', { name: 'Open #123 on GitHub' })).toBeInTheDocument()
    expect(within(cardNamed(/golang/)).getAllByText('#123').length).toBeGreaterThan(0)
    expect(within(cardNamed(/golang/)).queryByText(/is open/)).not.toBeInTheDocument()

    rerender(<Plain view={at('waiting', { pull: fixPull('merged') })} request={null} />)
    expect(within(cardNamed(/golang/)).getAllByText('#123 merged').length).toBe(1)
    expect(within(cardNamed(/golang/)).queryByText(/waiting for GitHub/)).not.toBeInTheDocument()

    rerender(<Plain view={at('waiting', { pull: fixPull('merged') }, true)} request={null} />)
    expect(within(cardNamed(/golang/)).getByText('Still waiting after a day')).toBeInTheDocument()

    const gone = securityView({ open: [], snoozed: [], badge: 0 })
    rerender(<Plain view={{ ...gone, shown: levelShown(gone) }} request={null} />)
    expect(screen.queryByRole('listitem', { name: /golang/ })).not.toBeInTheDocument()
    expect(screen.getByText(/^Nothing open\./)).toBeInTheDocument()
  })

  it('opens the Fix dialog at its launch options from the card’s ▾, the prompt chosen there', async () => {
    const library = [
      prompt({ id: 31, nickname: 'Fix security alert', appliesTo: 'alert', alertKinds: ['dependabot'] }),
      prompt({ id: 32, nickname: 'Bump it carefully', appliesTo: 'alert', alertKinds: ['dependabot'] }),
      prompt({ id: 33, nickname: 'Fix code scanning', appliesTo: 'alert', alertKinds: ['code-scanning'] }),
    ]
    platform.listPrompts.mockResolvedValue(library)
    platform.getDefaultPrompts.mockResolvedValue(defaultPrompts({ alerts: alertDefaults({ dependabot: 32 }) }))
    const view = securityView({ open: [securityCard()], snoozed: [] })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} agents={bothAgents()} />)

    await userEvent.click(within(cardNamed(/golang/)).getByRole('button', { name: 'Launch options' }))

    const dialog = await screen.findByRole('dialog', { name: 'Fix the alert' })
    const choice = await within(dialog).findByRole('combobox', { name: 'Prompt' })
    expect(choice).toHaveValue('32')
    expect([...choice.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
      'Bump it carefully',
      'Fix security alert',
    ])
  })

  it('shows each fix’s session from the window’s own list, by its ID, with the inbox’s tag', async () => {
    const card = securityCard({
      repos: 2,
      states: [
        { state: 'fixing', count: 1 },
        { state: 'todo', count: 1 },
      ],
      rows: [
        securityRow({
          name: 'api',
          state: 'fixing',
          context: {
            state: 'fixing',
            pull: null,
            session: securitySession({ id: 's-fix' }),
            routine: null,
            dependabotError: null,
            snoozedUntil: '',
          },
          sessions: [securitySession({ id: 's-fix' })],
        }),
        securityRow({ name: 'web' }),
      ],
      sessions: [securitySession({ id: 's-fix' })],
    })
    const view = securityView({ open: [card], snoozed: [] })
    const asks = agentSession({
      id: 's-fix',
      state: 'needs_approval',
      detail: 'Permission prompt',
      stateAt: '2026-06-15T11:59:00Z',
    })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} agents={bothAgents()} sessions={[asks]} />)

    // The card's pill, in the inbox's colors for a session waiting on the user; its row
    // doesn't show the same session again.
    const tags = within(cardNamed(/golang/)).getAllByRole('button', { name: /^Claude session: needs approval/ })
    expect(tags).toHaveLength(1)
    expect(tags[0]).toHaveTextContent(/Claude needs approval\s*1m/)
    expect(tags[0]).toHaveClass('text-warning')
    expect(tags[0]).toHaveAttribute('title', 'Claude needs approval: Permission prompt')
    expect(tags[0]?.closest('[data-agent-slot]')).not.toBeNull()

    await userEvent.click(tags[0] as HTMLElement)
    const panel = await screen.findByRole('dialog', { name: 'Agent sessions' })
    expect(within(panel).getByText('I need to run the test suite. May I?')).toBeInTheDocument()
  })

  it('follows a leaked secret’s merged fix to Resolve on GitHub', () => {
    const merged = {
      repo: 'acme-org/example-repo',
      number: 9,
      url: 'https://github.com/acme-org/web/pull/9',
      state: 'merged' as const,
      by: 'fix' as const,
      mergedAt: '2026-06-15T10:00:00Z',
      itemId: 0,
      title: '',
      checks: '',
      checksState: 'none' as const,
      checksFailing: false,
      review: '',
      autoMergePending: false,
      mergeBot: '',
      bumpsTo: '',
    }
    const card = {
      ...secretCard(),
      states: [{ state: 'resolve' as const, count: 1 }],
      rows: [
        securityRow({
          name: 'web',
          state: 'resolve',
          context: {
            state: 'resolve',
            pull: merged,
            session: null,
            routine: null,
            dependabotError: null,
            snoozedUntil: '',
          },
        }),
      ],
    }
    const view = securityView({ open: [card], snoozed: [] })
    renderAt(<Plain view={{ ...view, shown: levelShown(view) }} request={null} />)

    expect(
      within(cardNamed('GitHub Personal Access Token')).getByRole('button', { name: 'Resolve on GitHub' }),
    ).toBeInTheDocument()
    expect(
      within(cardNamed('GitHub Personal Access Token')).getByRole('button', {
        name: /^Fix GitHub Personal Access Token…$/,
      }),
    ).toBeDisabled()
  })

  it('offers no Fix checks while Dependabot’s checks pass', () => {
    const view = securityView({
      open: [securityCard({ states: [{ state: 'dependabot-open', count: 1 }], rows: [dependabotOpen(false)] })],
    })
    const fixChecks = vi.fn(() => <button type="button">Fix checks on #12</button>)
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} fixChecks={fixChecks} />)

    expect(screen.queryByRole('button', { name: 'Fix checks on #12' })).not.toBeInTheDocument()
    expect(fixChecks).not.toHaveBeenCalled()
  })

  it('reads the cards again once Check now is done, whatever it answered', async () => {
    const reload = vi.fn()
    platform.checkSecurityNow.mockResolvedValue(securityStatus())
    renderAt(<Host initial={securityView()} reload={reload} />)

    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    await waitFor(() => {
      expect(reload).toHaveBeenCalledOnce()
    })

    platform.checkSecurityNow.mockRejectedValue(new Error('A sweep is under way.'))
    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    await waitFor(() => {
      expect(reload).toHaveBeenCalledTimes(2)
    })
  })

  it('shows the status Check now answered as soon as it answers', async () => {
    platform.checkSecurityNow.mockResolvedValue(securityStatus({ error: 'Some lists couldn’t be read.' }))
    renderAt(<Host initial={securityView()} status={securityStatus({ error: '' })} reload={vi.fn()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))

    expect(await screen.findByText('Some lists couldn’t be read.'), 'before any read after it').toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check now' })).toBeEnabled()
  })

  it('sets a whole repository aside from its Repo-order heading, and Undo brings it back', async () => {
    const view = securityView({ order: 'repo' })
    const byRepo = {
      ...view,
      shown: {
        ...view.shown,
        open: [securitySection({ heading: 'acme-org/example-repo', repo: 'acme-org/example-repo', cards: view.open })],
      },
    }
    const target = [{ of: 'repo', key: 'acme-org/example-repo' }]
    platform.dismissSecurity.mockResolvedValue(securityView({ order: 'repo', open: [] }))
    platform.restoreSecurity.mockResolvedValue(byRepo)
    renderAt(<Host initial={byRepo} />)

    const heading = screen.getByRole('heading', { name: /acme-org\/example-repo/ }).parentElement as HTMLElement
    await userEvent.click(within(heading).getByRole('button', { name: 'Dismiss every alert on acme-org/example-repo' }))

    expect(platform.dismissSecurity).toHaveBeenCalledExactlyOnceWith(target)
    expect(await screen.findByText('· 1 alert on acme-org/example-repo')).toBeInTheDocument()
    expect(screen.getByText('· 1 alert on acme-org/example-repo').parentElement).toHaveTextContent(/^Dismissed/)

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith(target)
    expect(await screen.findByRole('heading', { name: /acme-org\/example-repo/ })).toBeInTheDocument()

    await userEvent.click(
      within(screen.getByRole('heading', { name: /acme-org\/example-repo/ }).parentElement as HTMLElement).getByRole(
        'button',
        { name: 'Snooze every alert on acme-org/example-repo for 3 days' },
      ),
    )
    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(target, 3)
  })

  it('restores a repository set aside whole from its heading, and offers nothing an owner’s heading can’t do', async () => {
    const dismissedAt = '2026-11-27T09:00:00Z'
    const card = securityCard({ rows: [securityRow({ dismissedAt })] })
    const view = securityView({ order: 'repo', open: [], snoozed: [], dismissed: [card] })
    const shown = {
      open: [],
      snoozed: [],
      dismissed: [
        securitySection({
          heading: 'acme-org/example-repo',
          repo: 'acme-org/example-repo',
          dismissedAt,
          cards: [card],
        }),
        securitySection({ heading: 'acme-org/other-repo', repo: 'acme-org/other-repo', cards: [card] }),
      ],
    }
    platform.restoreSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={{ ...view, shown }} />)

    await userEvent.click(screen.getByRole('tab', { name: /Dismissed/ }))

    const other = screen.getByRole('heading', { name: /acme-org\/other-repo/ }).parentElement as HTMLElement
    expect(within(other).queryByRole('button')).not.toBeInTheDocument()

    const heading = screen.getByRole('heading', { name: /acme-org\/example-repo/ }).parentElement as HTMLElement
    await userEvent.click(within(heading).getByRole('button', { name: 'Restore every alert on acme-org/example-repo' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith([{ of: 'repo', key: 'acme-org/example-repo' }])
    expect(await screen.findByText('Restored')).toBeInTheDocument()
  })

  it('sets no repository aside from an owner’s heading in the Org order', () => {
    const view = securityView({ order: 'org' })
    renderAt(
      <Host
        initial={{
          ...view,
          shown: { ...view.shown, open: [securitySection({ heading: 'acme-org', cards: view.open })] },
        }}
      />,
    )

    const heading = screen.getByRole('heading', { name: /acme-org/ }).parentElement as HTMLElement
    expect(within(heading).queryByRole('button')).not.toBeInTheDocument()
  })

  it('sets no repository aside whose heading holds only rows the clones raise', () => {
    const blast = securityCard({ alerts: 0, rows: [blastRow({ name: 'quiet-repo' })] })
    const view = securityView({ order: 'repo', open: [blast] })
    const section = securitySection({ heading: 'acme-org/quiet-repo', repo: 'acme-org/quiet-repo', cards: [blast] })
    renderAt(<Host initial={{ ...view, shown: { ...view.shown, open: [section] } }} />)

    const heading = screen.getByRole('heading', { name: /acme-org\/quiet-repo/ }).parentElement as HTMLElement
    expect(within(heading).queryByRole('button')).not.toBeInTheDocument()
  })

  it('says why Check now failed', async () => {
    platform.checkSecurityNow.mockRejectedValue(new Error('A sweep is under way.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))

    expect(await screen.findByText('A sweep is under way.')).toBeInTheDocument()
  })

  it('shows no notice before the status is read, and says why one couldn’t be hidden', async () => {
    const { unmount } = renderAt(<Host initial={securityView()} status={null} />)
    expect(document.querySelector('[data-tone]')).toBeNull()
    unmount()

    platform.setSecurityWarningsHidden.mockRejectedValue(new Error('That isn’t a warning of the Security tab.'))
    renderAt(<Host initial={securityView()} status={securityStatus({ unreadable: [securityUnreadable()] })} />)

    await userEvent.click(screen.getByRole('button', { name: 'Hide these warnings' }))
    expect(await screen.findByText('That isn’t a warning of the Security tab.')).toBeInTheDocument()
  })

  it('says what comes to an empty Snoozed or Dismissed, as an inbox list’s empty tab does', async () => {
    renderAt(<Host initial={securityView({ snoozed: [], dismissed: [] })} />)

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))
    expect(screen.getByText(/^Nothing snoozed\. A snoozed alert comes back to Open/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: /Dismissed/ }))
    expect(screen.getByText(/^Nothing dismissed\. A dismissed alert stays here/)).toBeInTheDocument()
  })

  it('says until when an alert snoozed alone comes back, as Go answered it', async () => {
    const alone = securityCard({}, [securityAlert({ snoozedUntil: '2026-12-01T09:00:00Z' })])
    platform.snoozeSecurity.mockResolvedValue(securityView({ open: [alone] }))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Snooze #7 on acme-org/example-repo for 3 days' }))

    expect(await screen.findByText(/^Snoozed until /)).toBeInTheDocument()
  })

  it('copies a card’s link from its menu, and says so', async () => {
    platform.copyText.mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('The clipboard refused it.'))
    renderAt(<Host initial={securityView()} />)

    const card = cardNamed(/golang/)
    await userEvent.click(within(card).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Copy link' }))
    expect(platform.copyText).toHaveBeenCalledExactlyOnceWith('https://github.com/advisories/GHSA-2c6m-9xrv-q8fj')
    expect(await screen.findByText('Link copied')).toBeInTheDocument()

    await userEvent.click(within(card).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Copy link' }))
    expect(await screen.findByText('Could not copy the link')).toBeInTheDocument()
  })

  it('offers the snooze settings from a picker even with no way to open them', async () => {
    renderAt(<Host initial={securityView()} />)

    const triage = cardNamed(/golang/).querySelector('[data-triage]') as HTMLElement
    await userEvent.click(within(triage).getByRole('button', { name: 'Snooze for…' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Snooze settings…' }))
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('checks now, and says it is checking', async () => {
    let finish: (st: SecurityStatus) => void = () => undefined
    platform.checkSecurityNow.mockReturnValue(
      new Promise((resolve) => {
        finish = resolve
      }),
    )
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))

    expect(screen.getByText('Checking…')).toBeInTheDocument()

    await act(async () => {
      finish(securityStatus())
      await Promise.resolve()
    })

    expect(screen.queryByText('Checking…')).not.toBeInTheDocument()
  })

  it('shows how far a sweep has got right of Check now, where it says when it last read, with the slow and the failed', () => {
    renderAt(
      <Host
        initial={securityView()}
        progress={securityProgress({
          done: 12,
          total: 40,
          reading: [
            { repo: 'acme-org/api', since: '2026-06-15T11:59:35Z', problem: '' },
            { repo: 'acme-org/web', since: '2026-06-15T11:59:58Z', problem: '' },
          ],
          failures: [{ repo: 'beta-org/tools', since: '2026-06-15T11:59:20Z', problem: 'Bad credentials' }],
          failed: 1,
        })}
      />,
    )

    const header = document.querySelector('[data-sweep]') as HTMLElement

    expect(screen.getByRole('button', { name: 'Checking…' })).toBeDisabled()
    expect(screen.getByTestId('security-loading-bar')).toBeInTheDocument()
    expect(within(header).getByRole('status')).toHaveTextContent(
      'Reading code scanning and secret scanning · 12 of 40 repositories',
    )
    expect(header).toHaveTextContent('1 min')
    expect(within(header).getByText('acme-org/api is slow')).toHaveClass('text-warning')
    expect(within(header).getByText('1 read failed')).toHaveAttribute('title', 'beta-org/tools: Bad credentials')
    expect(header).not.toHaveTextContent(/Read \d+m ago/)
    expect(screen.queryByRole('heading', { name: 'Security' })).not.toBeInTheDocument()
  })

  it('names the repository read the longest while none is slow', () => {
    renderAt(
      <Host
        initial={securityView()}
        progress={securityProgress({
          reading: [
            { repo: 'acme-org/api', since: '2026-06-15T11:59:58Z', problem: '' },
            { repo: 'acme-org/web', since: '2026-06-15T11:59:59Z', problem: '' },
          ],
        })}
      />,
    )

    const header = document.querySelector('[data-sweep]') as HTMLElement

    expect(within(header).getByText('acme-org/api')).toHaveClass('text-muted')
    expect(within(header).queryByText('acme-org/web')).not.toBeInTheDocument()
    expect(within(header).queryByText(/is slow|failed/)).not.toBeInTheDocument()
  })

  it('says only that it reads while the sweep hasn’t said how far it got', () => {
    renderAt(<Host initial={securityView()} status={securityStatus({ sweeping: true })} />)

    expect(within(document.querySelector('[data-sweep]') as HTMLElement).getByRole('status')).toHaveTextContent(
      'Reading your repositories’ alerts…',
    )
  })

  it('waits for the view while it loads', () => {
    renderAt(<Host initial={null} />)

    expect(screen.getByRole('status')).toHaveTextContent('Loading…')
  })

  it('shows a leaked secret first, with whether it still works and the steps, never the secret', async () => {
    const card = secretCard()
    card.rows = [
      securityRow({ name: 'web', severity: 'critical' }, [
        securityAlert({
          key: 'secret-scanning:acme-org/web#1',
          number: 1,
          severity: 'critical',
          manifestPath: '',
          requirements: '',
          validity: 'active',
          publiclyLeaked: true,
          pushProtectionBypassed: true,
          location: { path: 'deploy/release.sh', startLine: 14, endLine: 14, commit: 'abc' },
        }),
      ]),
    ]
    const view = securityView({ open: [card, securityCard()] })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} />)

    const shown = screen.getAllByRole('listitem').filter((li) => li.hasAttribute('data-card'))
    expect(shown[0]).toHaveAccessibleName('GitHub Personal Access Token')
    expect(within(shown[0] as HTMLElement).getByText('Active')).toBeInTheDocument()
    expect(within(shown[0] as HTMLElement).getAllByText('Leaked publicly').length).toBeGreaterThan(0)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/web' }))

    expect(screen.getByText('Revoke it at GitHub')).toBeInTheDocument()
    expect(screen.getByText('Resolve the alert on GitHub')).toBeInTheDocument()
    expect(screen.getAllByText('deploy/release.sh:14').length).toBeGreaterThan(0)
  })
})

describe('SecurityView, by repository or by fix', () => {
  // web is acme-org/example-web's card, a code scanning rule to do.
  const web = () =>
    securityRepoCard({ owner: 'acme-org', name: 'example-web' }, [
      securityUnit({
        key: 'code-scanning:CodeQL:go/sql-injection',
        kind: 'code-scanning',
        label: 'go/sql-injection',
        group: 'code-scanning:CodeQL',
        card: 'code-scanning:CodeQL/go/sql-injection',
        tool: 'CodeQL',
        rule: 'go/sql-injection',
        ruleName: 'Database query built from user-controlled sources',
        places: 3,
        fileCount: 2,
        counts: { critical: 1, high: 0, medium: 0, low: 0 },
        alertCount: 1,
        severity: 'critical',
      }),
    ])

  it('shows a card per repository in the lens Go keeps, and a card per fix on a click, which Go keeps', async () => {
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)

    const lens = screen.getByRole('radiogroup', { name: 'Show alerts by' })
    expect(within(lens).getByRole('radio', { name: 'Repositories' })).toBeChecked()
    expect(cardNamed('acme-org/example-web')).toBeInTheDocument()
    expect(cardNamed('acme-org/example-api')).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('2')
    // The orders say what they do to repositories' cards: the Repo order is theirs by name.
    expect(screen.getByRole('radio', { name: 'A–Z' })).toBeInTheDocument()

    await userEvent.click(within(lens).getByRole('radio', { name: 'Fixes' }))

    expect(platform.setSecurityLens).toHaveBeenCalledExactlyOnceWith('fix')
    expect(await screen.findByRole('listitem', { name: 'golang.org/x/net' })).toBeInTheDocument()
    expect(within(lens).getByRole('radio', { name: 'Fixes' })).toBeChecked()
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-web' })).toBeNull()
    expect(screen.getByRole('radio', { name: 'Repo' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1')
  })

  it('refreshes one repository from GitHub and shows the view Go answers with, saying when nothing on it is left open', async () => {
    platform.refreshSecurityCard.mockResolvedValue(securityRepoView([web()]))
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Refresh from GitHub' }),
    )

    expect(platform.refreshSecurityCard).toHaveBeenCalledExactlyOnceWith('repo:acme-org/example-api')
    expect(await screen.findByText('No alerts left open on GitHub')).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-api' })).not.toBeInTheDocument()
    expect(cardNamed('acme-org/example-web')).toBeInTheDocument()
  })

  it('says why a repository’s refresh failed, leaving its card as it was', async () => {
    platform.refreshSecurityCard.mockRejectedValue(new Error('No GitHub token to read the alerts with.'))
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Refresh from GitHub' }),
    )

    const title = await screen.findByText('Could not refresh “acme-org/example-api”')
    expect(title.closest('[role="status"]')).toHaveTextContent('No GitHub token to read the alerts with.')
    expect(cardNamed('acme-org/example-api')).toBeInTheDocument()
  })

  it('switches back to repositories, as Go answers', async () => {
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('radio', { name: 'Repositories' }))

    expect(platform.setSecurityLens).toHaveBeenCalledExactlyOnceWith('repo')
    expect(await screen.findByRole('listitem', { name: 'acme-org/example-api' })).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'golang.org/x/net' })).toBeNull()
  })

  it('goes back to the lens it left at once, while nothing has changed since, and takes Go’s answer', async () => {
    // Go keeps each lens as the user chooses it, answering slowly here, as a view of
    // megabytes is: the lens the tab left shows before Go answers, the lens it has never
    // shown only once Go does.
    const toFix = deferred<View>()
    const back = deferred<View>()
    platform.setSecurityLens.mockReturnValueOnce(toFix.promise).mockReturnValueOnce(back.promise)
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)
    const lens = screen.getByRole('radiogroup', { name: 'Show alerts by' })

    await user.click(within(lens).getByRole('radio', { name: 'Fixes' }))

    expect(cardNamed('acme-org/example-web')).toBeInTheDocument()

    await act(async () => {
      toFix.resolve(securityView())
      await toFix.promise
    })

    expect(screen.getByRole('listitem', { name: 'golang.org/x/net' })).toBeInTheDocument()

    await user.click(within(lens).getByRole('radio', { name: 'Repositories' }))

    expect(platform.setSecurityLens).toHaveBeenLastCalledWith('repo')
    expect(within(lens).getByRole('radio', { name: 'Repositories' })).toBeChecked()
    expect(cardNamed('acme-org/example-web')).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'golang.org/x/net' })).toBeNull()

    // Go's answer is taken as any read's: what changed since shows.
    const api = () => cardNamed('acme-org/example-api').querySelector('[data-edge]')

    expect(api()).toHaveAttribute('data-edge', 'yours')

    await act(async () => {
      back.resolve(securityRepoView([web(), securityRepoCard({ edge: 'waiting', asks: false })]))
      await back.promise
    })

    expect(cardNamed('acme-org/example-web')).toBeInTheDocument()
    expect(api()).toHaveAttribute('data-edge', 'waiting')
    expect(platform.setSecurityLens).toHaveBeenCalledTimes(2)
  })

  it('says why the lens it went back to wasn’t kept, and reads the view in the lens Go kept', async () => {
    platform.setSecurityLens
      .mockResolvedValueOnce(securityView())
      .mockRejectedValueOnce(new Error('Show the Security tab by repository or by fix.'))
    const reload = vi.fn()
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} reload={reload} />)
    const lens = screen.getByRole('radiogroup', { name: 'Show alerts by' })

    await user.click(within(lens).getByRole('radio', { name: 'Fixes' }))
    expect(await screen.findByRole('listitem', { name: 'golang.org/x/net' })).toBeInTheDocument()

    await user.click(within(lens).getByRole('radio', { name: 'Repositories' }))

    expect(await screen.findByText(/Show the Security tab by repository or by fix\./)).toBeInTheDocument()
    expect(reload).toHaveBeenCalledOnce()
  })

  it('draws a screenful of the other lens first, and the rest of its first page a frame later', async () => {
    // Every card of the other lens is new to draw: a screenful shows first.
    platform.setSecurityLens.mockResolvedValue(securityViewOf(60))
    renderAt(<Host initial={repoLensOf(securityViewOf(200))} />)

    expect(document.querySelectorAll('[data-card^="repo:"]')).toHaveLength(40)

    await userEvent.click(screen.getByRole('radio', { name: 'Fixes' }))
    await waitFor(() => {
      expect(document.querySelector('[data-card^="repo:"]')).toBeNull()
    })

    expect(document.querySelectorAll('[data-card]')).toHaveLength(16)

    await waitFor(() => {
      expect(document.querySelectorAll('[data-card]')).toHaveLength(40)
    })
    expect(screen.getByRole('button', { name: 'Show 20 more of 20' })).toBeInTheDocument()
  })

  it('waits for Go to go back to the lens it left once a view taken since has changed', async () => {
    // Go answers the switch to fixes, then never the one back.
    platform.setSecurityLens
      .mockResolvedValueOnce(securityView())
      .mockImplementation(() => new Promise(() => undefined))
    // A snooze answers with the view by fix changed: its card in Snoozed.
    platform.snoozeSecurity.mockResolvedValue(
      securityView({ open: [], snoozed: [securityCard({ snoozedUntil: '2026-11-28T09:00:00Z' })] }),
    )
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)
    const lens = screen.getByRole('radiogroup', { name: 'Show alerts by' })

    await user.click(within(lens).getByRole('radio', { name: 'Fixes' }))
    const triage = (await screen.findByRole('listitem', { name: 'golang.org/x/net' })).querySelector(
      '[data-triage]',
    ) as HTMLElement
    await user.click(within(triage).getByRole('button', { name: 'Snooze for 3 days' }))
    expect(await screen.findByText(/^Snoozed until /)).toBeInTheDocument()

    await user.click(within(lens).getByRole('radio', { name: 'Repositories' }))

    // What the repositories said before the snooze may have changed: the view by fix shows
    // until Go answers.
    expect(platform.setSecurityLens).toHaveBeenLastCalledWith('repo')
    expect(within(lens).getByRole('radio', { name: 'Fixes' })).toBeChecked()
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-web' })).toBeNull()
  })

  it('says why a lens wasn’t kept, and keeps the one shown', async () => {
    platform.setSecurityLens.mockRejectedValue(new Error('Show the Security tab by repository or by fix.'))
    renderAt(<Host initial={securityRepoView()} />)

    await userEvent.click(screen.getByRole('radio', { name: 'Fixes' }))

    expect(await screen.findByText(/Show the Security tab by repository or by fix\./)).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Repositories' })).toBeChecked()
    expect(cardNamed('acme-org/example-api')).toBeInTheDocument()
  })

  it('counts each list’s repositories, naming them and their alerts, and says what is set aside, in the repository lens', () => {
    const snoozed = securityRepoCard({ name: 'example-docs', edge: 'none', snoozedUntil: '2026-06-18T12:00:00Z' })
    const view = securityRepoView([web(), securityRepoCard()], {
      shown: {
        open: [securitySection({ repos: [web(), securityRepoCard()] })],
        snoozed: [securitySection({ repos: [snoozed] })],
        dismissed: [],
      },
    })
    renderAt(<Host initial={view} />)

    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('2')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveTextContent('1')
    // Each tab's tooltip names its unit: repositories, and the alerts they hold (web's one
    // and lodash's two).
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveAttribute('title', '2 repositories · 3 alerts')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('title', 'Snoozed · 1 repository · 2 alerts')
  })

  it('narrows the repositories by the filter, each to the fixes and alerts it keeps, counting them', async () => {
    const api = securityRepoCard({}, [
      securityUnit({ counts: { critical: 0, high: 1, medium: 3, low: 0 }, alertCount: 4 }),
      securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs' }),
    ])
    renderAt(<Host initial={securityRepoView([web(), api])} query="severity:medium" />)

    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1 of 2')
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-web' })).toBeNull()

    const card = cardNamed('acme-org/example-api')
    expect(within(card).getByRole('img', { name: '3 medium' })).toBeInTheDocument()

    await userEvent.click(within(card).getByRole('button', { name: 'Show' }))

    expect(card.querySelector('[data-unit="dependabot:npm:lodash:web/package.json"]')).toHaveTextContent(
      'clears 3 alerts (3 medium) · 1 more not in view',
    )
    expect(card.querySelector('[data-unit="dependabot:npm:qs:web/package.json"]')).toBeNull()
    expect(document.querySelector('[data-filter-hides]')).toHaveTextContent(
      '1 more repository doesn’t match “severity:medium”',
    )
  })

  it('heads the Org order’s repositories with their owner, counting them, never the owner again', () => {
    const view = securityRepoView([], {
      order: 'org',
      shown: {
        open: [securitySection({ heading: 'acme-org', repos: [web(), securityRepoCard()] })],
        snoozed: [],
        dismissed: [],
      },
    })
    renderAt(<Host initial={view} />)

    expect(screen.getByRole('heading', { name: /acme-org/ })).toHaveTextContent('acme-org· 2 repositories')
    expect(within(cardNamed('acme-org/example-web')).getByRole('button', { name: 'example-web' })).toBeInTheDocument()
  })

  it('opens a repository’s own Fix dialog from its ✦ Fix… and from each scope of its ▾', async () => {
    renderAt(<Host initial={securityRepoView([web(), securityRepoCard()])} />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Fix 1 in one session…' }),
    )

    const dialog = await screen.findByRole('dialog', { name: 'Fix acme-org/example-api' })
    expect(platform.repoFixPlan).toHaveBeenCalledExactlyOnceWith('acme-org/example-api')
    expect(await within(dialog).findByRole('button', { name: 'Everything: 1 fix' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )

    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog')).toBeNull()

    await userEvent.click(within(cardNamed('acme-org/example-web')).getByRole('button', { name: 'Fix options' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Choose…/ }))

    const chosen = await screen.findByRole('dialog', { name: 'Fix acme-org/example-web' })
    expect(within(chosen).getByRole('button', { name: /^Fixes/ })).toHaveAttribute('aria-expanded', 'true')
  })

  it('opens a card the filter narrows on the fixes it shows, so the dialog sends what the card counts', async () => {
    const rule = {
      key: 'code-scanning:CodeQL:go/sql-injection',
      kind: 'code-scanning' as const,
      label: 'go/sql-injection',
      ecosystem: '',
      package: '',
      manifest: '',
      manifests: [],
      scope: '' as const,
      to: '',
      tool: 'CodeQL',
      rule: 'go/sql-injection',
    }
    const card = securityRepoCard({}, [
      securityUnit(),
      securityUnit({ ...rule, group: 'code-scanning:CodeQL', card: 'code-scanning:CodeQL/go/sql-injection', ids: [] }),
    ])
    platform.repoFixPlan.mockResolvedValue(
      fixPlan([
        fixUnit(),
        fixUnit({ ...rule, alerts: [fixAlert(9, 'medium', { key: 'code-scanning:acme-org/example-api#9' })] }),
      ]),
    )
    renderAt(<Host initial={securityRepoView([card])} query="kind:code-scanning" />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Fix 1 in one session…' }),
    )

    const dialog = await screen.findByRole('dialog', { name: 'Fix acme-org/example-api' })
    expect(await within(dialog).findByRole('button', { name: 'In view: 1 fix' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(within(dialog).getByRole('button', { name: 'Everything: 2 fixes' })).toHaveAttribute('aria-pressed', 'false')
    // The launch names the card's one fix, whatever the library's prompts.
    expect(within(dialog).getByRole('button', { name: /^Open.* · 1 fix$/ })).toBeInTheDocument()
  })

  it('says so when a leaked secret asked for from its repository’s card is no longer open', async () => {
    const leaked = securityUnit({
      key: 'secret:1',
      kind: 'secret-scanning',
      label: 'GitHub Personal Access Token',
      group: 'secret-scanning',
      card: 'secret-scanning:acme-org/web#1',
      alsoIn: 0,
      secretTypeName: 'GitHub Personal Access Token',
      batchable: false,
    })
    renderAt(<Host initial={securityRepoView([securityRepoCard({ name: 'web' }, [leaked])])} />)

    const card = cardNamed('acme-org/web')
    await userEvent.click(within(card).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(card).getByRole('button', { name: 'Fix alone…' }))

    expect(await screen.findByText('That leaked secret is no longer open')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Fix the leaked secret' })).toBeNull()
  })

  it('opens the next pass a card offers on Next pass, its fixes ticked', async () => {
    const card = securityRepoCard({
      next: {
        owner: 'acme-org',
        name: 'example-api',
        repoKey: 'acme-org/example-api',
        after: 'sec-example-api-20261201',
        pull: 215,
        units: ['dependabot:npm:lodash:web/package.json'],
        left: 1,
      },
    })
    renderAt(<Host initial={securityRepoView([card])} />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Fix the next 1 in one session…' }),
    )

    const dialog = await screen.findByRole('dialog', { name: 'Fix acme-org/example-api' })
    expect(await within(dialog).findByRole('button', { name: 'Next pass: 1 fix' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
  })

  it('opens a card’s dialog as before while the filter shows every fix it has', async () => {
    renderAt(<Host initial={securityRepoView([securityRepoCard()])} query="kind:dependabot" />)

    await userEvent.click(
      within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Fix 1 in one session…' }),
    )

    const dialog = await screen.findByRole('dialog', { name: 'Fix acme-org/example-api' })
    expect(await within(dialog).findByRole('button', { name: 'Everything: 1 fix' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(within(dialog).getByRole('button', { name: /^Custom/ })).toBeInTheDocument()
  })

  it('opens a leaked secret’s own Fix dialog from its repository’s card, its card read by fix', async () => {
    const leaked = securityUnit({
      key: 'secret:1',
      kind: 'secret-scanning',
      label: 'GitHub Personal Access Token',
      group: 'secret-scanning',
      card: 'secret-scanning:acme-org/web#1',
      alsoIn: 0,
      secretTypeName: 'GitHub Personal Access Token',
      counts: { critical: 1, high: 0, medium: 0, low: 0 },
      alertCount: 1,
      severity: 'critical',
      batchable: false,
    })
    const byFix = securityView({ open: [secretCard()] })
    platform.securityCardsIn.mockImplementation((lens) =>
      Promise.resolve({ version: byFix.version, view: lens === 'fix' ? byFix : securityRepoView() }),
    )
    renderAt(<Host initial={securityRepoView([securityRepoCard({ name: 'web' }, [leaked])])} />)

    const card = cardNamed('acme-org/web')
    await userEvent.click(within(card).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(card).getByRole('button', { name: 'Fix alone…' }))

    expect(await screen.findByRole('dialog', { name: 'Fix the leaked secret' })).toBeInTheDocument()
    expect(platform.securityCardsIn).toHaveBeenCalledWith('fix', '')
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('follows on a repository’s card the batch Go follows there, its session from the window’s own list', () => {
    const task = 'sec-example-api-20260615'
    const session = securitySession({ id: 'batch-1' })
    const api = securityRepoCard(
      { edge: 'agent', sessions: [session], batch: { task, units: 7, done: 3, released: [] } },
      [securityUnit({ state: 'fixing', claimedBy: task, batchable: false })],
    )
    const view = securityRepoView([web(), api], {
      batches: [
        securityBatch({ session }),
        // Another repository's batch, which no card here follows.
        securityBatch({ repoKey: 'acme-org/example-docs', name: 'example-docs', task: 'sec-example-docs-20260615' }),
      ],
    })
    renderAt(
      <Host
        initial={view}
        agents={bothAgents()}
        sessions={[agentSession({ id: 'batch-1', state: 'idle', canFocus: true })]}
      />,
    )

    const card = cardNamed('acme-org/example-api')
    expect(card).toHaveTextContent('Claude working · 3 of 7')
    expect(card.querySelector('[data-ticks]')).toHaveAttribute('data-ticks', '3/7')
    // The pill is the session as the window's list has it: its turn is done.
    expect(within(card).getByRole('button', { name: /Claude’s done/ })).toBeInTheDocument()
    expect(cardNamed('acme-org/example-web').querySelector('[data-ticks]')).toBeNull()
  })

  it('follows a batch waiting for approval on a card the filter narrows to the fixes to do', async () => {
    const task = 'sec-example-api-20260615'
    const asking = securitySession({ id: 'batch-1', needsYou: true })
    const api = securityRepoCard(
      { edge: 'agent', fixing: 1, toDo: 1, sessions: [asking], batch: { task, units: 7, done: 3, released: [] } },
      [
        securityUnit({ state: 'fixing', claimedBy: task, batchable: false }),
        securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs' }),
      ],
    )
    renderAt(
      <Host
        initial={securityRepoView([api], { batches: [securityBatch({ stage: 'needs-you', session: asking })] })}
        query="is:todo"
        agents={bothAgents()}
        sessions={[agentSession({ id: 'batch-1', state: 'needs_approval', canFocus: true })]}
      />,
    )

    const card = cardNamed('acme-org/example-api')
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'urgent')
    expect(card).toHaveTextContent('Claude needs your approval')
    expect(within(card).getByRole('button', { name: 'Show terminal' })).toHaveClass('motion-safe:animate-breathe')
    expect(card.querySelector('[data-ticks]')).toHaveAttribute('data-ticks', '3/7')
    // While the session waits, the slot holds its ticks, never ✦ Fix… beside the terminal.
    expect(card.querySelector('[data-fix-split]')).toBeNull()

    // The filter still narrows the fixes shown to the one to do.
    await userEvent.click(within(card).getByRole('button', { name: 'acme-org/example-api' }))

    expect([...card.querySelectorAll('[data-unit]')].map((u) => u.getAttribute('data-unit'))).toEqual([
      'dependabot:npm:qs:web/package.json',
    ])
  })

  it('offers ✦ Fix… for what came back once the batch’s session no longer shows, its story the batch’s', async () => {
    const task = 'sec-example-api-20260615'
    const pull = securityPull({ repo: 'acme-org/example-api', number: 215 })
    const done = securityUnit({
      state: 'fix-open',
      context: { ...securityUnit().context, state: 'fix-open', pull },
      doneIn: task,
      batchable: false,
    })
    const back = securityUnit({
      key: 'dependabot:npm:qs:web/package.json',
      label: 'qs',
      package: 'qs',
      releasedBy: task,
      reason: 'needs go 1.23',
      ticked: true,
    })
    const api = securityRepoCard(
      { edge: 'yours', toDo: 1, pulls: [215], batch: { task, units: 2, done: 1, released: [] } },
      [done, back],
    )
    renderAt(
      <Host
        initial={securityRepoView([api], {
          batches: [
            securityBatch({
              stage: 'pull-open',
              units: 2,
              done: 1,
              released: [{ key: back.key, tag: 2, reason: 'needs go 1.23' }],
              session: null,
              pull,
            }),
          ],
        })}
        agents={bothAgents()}
      />,
    )

    const card = cardNamed('acme-org/example-api')
    expect(card.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(card).toHaveTextContent('1 fixed · 1 couldn’t')
    expect(within(card).getByRole('button', { name: 'Open #215 on GitHub' })).toHaveClass('text-accent')

    await userEvent.click(within(card).getByRole('button', { name: 'Fix 1 in one session…' }))

    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })
})

describe('SecurityView’s posture strip', () => {
  // strip is the posture strip, once its code has loaded.
  const strip = () => screen.findByRole('region', { name: 'Where the open alerts stand' })

  it('shows over the list, once its code loads, and writes the filter through the tab', async () => {
    const onSetFilter = vi.fn()
    renderAt(<Host initial={mixedSecurityView()} onSetFilter={onSetFilter} />)

    const shown = await strip()
    const list = screen.getByRole('region', { name: 'Security alerts' })

    expect(shown.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    await userEvent.click(within(shown).getByRole('button', { name: /^Medium:/ }))

    expect(onSetFilter).toHaveBeenCalledExactlyOnceWith('severity', 'medium')
  })

  it('stays while the filter matches nothing, so a tile can be let go of', async () => {
    renderAt(<Host initial={mixedSecurityView()} query="severity:high no-such-thing" onSetFilter={vi.fn()} />)

    const shown = await strip()

    expect(within(shown).getByRole('button', { name: /^High:/ })).toHaveAttribute('aria-pressed', 'true')
    expect(document.querySelector('section[aria-label="Security alerts"]')).not.toBeVisible()
  })

  it('shows neither while nothing is open nor without a way to write the filter', async () => {
    const { unmount } = renderAt(<Host initial={mixedSecurityView()} />)
    await act(() => import('./PostureStrip'))

    expect(screen.queryByRole('region', { name: 'Where the open alerts stand' })).toBeNull()
    unmount()

    renderAt(
      <Host
        initial={securityView({ open: [], posture: securityPosture({ alerts: 0, units: 0 }) })}
        onSetFilter={vi.fn()}
      />,
    )
    await act(() => import('./PostureStrip'))

    expect(screen.queryByRole('region', { name: 'Where the open alerts stand' })).toBeNull()
  })
})

describe('SecurityView, select mode', () => {
  // npm is a Dependabot unit bumping name in web/package.json, to do.
  const npm = (name: string, overrides: Partial<SecurityUnit> = {}) =>
    securityUnit({ key: `dependabot:npm:${name}:web/package.json`, label: name, package: name, ...overrides })

  // leaked is a leaked secret's unit, which no batch takes.
  const leaked = npm('token', { key: 'secret:1', kind: 'secret-scanning', batchable: false, alertCount: 1 })

  // repos are three repositories: example-api with two fixes to do and a leaked secret,
  // example-web with one, and example-docs with one.
  const repos = () => [
    securityRepoCard({}, [npm('lodash'), npm('qs', { alertCount: 3 }), leaked]),
    securityRepoCard({ name: 'example-web' }, [npm('lodash', { alertCount: 5 })]),
    securityRepoCard({ name: 'example-docs' }, [npm('marked')]),
  ]

  const list = () => screen.getByRole('region', { name: 'Security alerts' })
  const selectButton = () => screen.getByRole('button', { name: 'Select' })
  const boxOf = (name: string) =>
    within(cardNamed(`acme-org/${name}`)).getByRole('checkbox', { name: `Select acme-org/${name}` })

  it('offers Select in the Open list by repository alone, marking the list while it is on', async () => {
    renderAt(<Host initial={securityRepoView(repos())} />)

    expect(list()).not.toHaveAttribute('data-selecting')

    await userEvent.click(selectButton())

    expect(selectButton()).toHaveAttribute('aria-pressed', 'true')
    expect(list()).toHaveAttribute('data-selecting')

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))

    expect(screen.queryByRole('button', { name: 'Select' })).toBeNull()
    expect(list()).not.toHaveAttribute('data-selecting')
  })

  it('offers no Select by fix', () => {
    renderAt(<Host initial={securityView()} />)

    expect(screen.queryByRole('button', { name: 'Select' })).toBeNull()
  })

  it('ticks every fix to do with a card’s box but the secret, a range with shift, and unticks all leaving it', async () => {
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView(repos())} />)
    await user.click(selectButton())
    await user.click(boxOf('example-api'))

    expect(boxOf('example-api')).toBeChecked()

    await user.click(within(cardNamed('acme-org/example-api')).getByRole('button', { name: 'Show' }))
    const api = cardNamed('acme-org/example-api')

    expect(within(api).getByRole('checkbox', { name: 'Select lodash' })).toBeChecked()
    expect(within(api).getByRole('checkbox', { name: 'Select qs' })).toBeChecked()
    expect(within(api).getByRole('checkbox', { name: 'Select token' })).not.toBeChecked()
    expect(within(api).getByRole('checkbox', { name: 'Select token' })).toBeDisabled()

    // Unticking one of its fixes leaves the card partly ticked.
    await user.click(within(api).getByRole('checkbox', { name: 'Select qs' }))

    expect(boxOf('example-api')).toBePartiallyChecked()

    // Shift ticks every card from the last box clicked, in the order drawn.
    await user.click(boxOf('example-web'))
    await user.keyboard('{Shift>}')
    await user.click(boxOf('example-docs'))
    await user.keyboard('{/Shift}')

    expect(boxOf('example-web')).toBeChecked()
    expect(boxOf('example-docs')).toBeChecked()
    expect(boxOf('example-api')).toBePartiallyChecked()

    await user.click(boxOf('example-api'))
    await user.keyboard('{Shift>}')
    await user.click(boxOf('example-docs'))
    await user.keyboard('{/Shift}')

    expect(boxOf('example-api')).not.toBeChecked()
    expect(boxOf('example-web')).not.toBeChecked()
    expect(boxOf('example-docs')).not.toBeChecked()

    await user.click(boxOf('example-web'))
    await user.click(selectButton())
    await user.click(selectButton())

    expect(boxOf('example-web')).not.toBeChecked()
  })

  const bar = () => screen.getByRole('region', { name: 'Selection' })

  it('counts what is ticked in the bulk bar, and unticks it all with ✕', async () => {
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView(repos())} />)
    await user.click(selectButton())

    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()

    await user.click(boxOf('example-api'))
    await user.click(boxOf('example-web'))

    // example-api's lodash (2 alerts) and qs (3), and example-web's lodash (5).
    expect(bar()).toHaveTextContent('2 repositories · 3 fixes selected · 10 alerts')

    await user.click(within(bar()).getByRole('button', { name: 'Clear the selection' }))

    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()
    expect(boxOf('example-api')).not.toBeChecked()
    expect(selectButton()).toHaveAttribute('aria-pressed', 'true')
  })

  it('keeps the list’s frame’s children as they are while the bulk bar comes and goes', async () => {
    // The app's WebKit restyles every element inside one whose :last-child changes: every
    // card drawn, were the bar to turn the list's panel from last of the frame and back as a
    // tick shows it and leaving select mode hides it. And it holds a sticky element in a
    // layer of its own, whose making holds back the frame after it: the bar shows laid over
    // the sticky slot that was there before any tick, taking no room of the list's own but
    // the room kept for it at the list's end.
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView(repos())} />)
    const children = () => Array.from(list().children)
    const before = children()
    const slot = list().lastElementChild
    const room = slot?.previousElementSibling

    expect(slot).toHaveAttribute('data-bulk-slot')
    expect(slot).toHaveClass('sticky', 'h-0')
    expect(room).toHaveAttribute('data-bulk-room')
    expect(room?.className).toBe('')

    await user.click(selectButton())
    await user.click(boxOf('example-api'))

    expect(bar().parentElement?.parentElement).toBe(slot)
    expect(bar().parentElement).toHaveClass('absolute')
    expect(bar()).not.toHaveClass('sticky')
    // jsdom can't tell how near the list's end is: the room opens, a line of the bar tall.
    expect(room).toHaveClass('h-15')
    expect(children(), 'with the bar shown').toEqual(before)

    await user.click(selectButton())

    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()
    expect(children(), 'once select mode is left').toEqual(before)
  })

  it('snoozes and dismisses a repository ticked whole as one, its own triage, with Undo', async () => {
    const user = userEvent.setup()
    platform.snoozeSecurity.mockResolvedValue(securityRepoView(repos()))
    platform.dismissSecurity.mockResolvedValue(securityRepoView(repos()))
    platform.restoreSecurity.mockResolvedValue(securityRepoView(repos()))
    renderAt(<Host initial={securityRepoView(repos())} />)
    await user.click(selectButton())
    await user.click(boxOf('example-api'))
    await user.click(boxOf('example-web'))
    await user.click(within(bar()).getByRole('button', { name: /^Snooze 3 fixes on 2 repositories for 3/ }))

    // Every fix a batch may take is ticked on each (example-api's secret can't be).
    const snoozed = [
      { of: 'repo', key: 'acme-org/example-api' },
      { of: 'repo', key: 'acme-org/example-web' },
    ]
    await waitFor(() => {
      expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(snoozed, 3)
    })
    expect(platform.repoFixPlan).not.toHaveBeenCalled()
    expect(await screen.findByRole('group', { name: 'Notification' })).toHaveTextContent(
      /^Snoozed until .*3 fixes on 2 repositories/,
    )
    // What was ticked is unticked.
    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith(snoozed)

    await user.click(boxOf('example-web'))
    await user.click(within(bar()).getByRole('button', { name: 'Dismiss 1 fix on acme-org/example-web' }))

    await waitFor(() => {
      expect(platform.dismissSecurity).toHaveBeenCalledExactlyOnceWith([{ of: 'repo', key: 'acme-org/example-web' }])
    })
  })

  // partly is repository i's card ticked partly by its box: lodash to do, clearing 112
  // alerts, which the box ticks, and semver, whose clone may already be fixed, which it
  // doesn't.
  const partly = (i: number) =>
    securityRepoCard({ name: `example-${String(i)}` }, [
      npm('lodash', { alertCount: 112 }),
      npm('semver', { state: 'maybe-fixed' }),
    ])

  // planOf is repository repo's plan: lodash's 112 alerts there, or none (the clones alone
  // raise it).
  const planOf = (repo: string, alerts = 112) =>
    fixPlan([
      fixUnit({
        key: 'dependabot:npm:lodash:web/package.json',
        alerts: Array.from({ length: alerts }, (_, n) =>
          fixAlert(n + 1, 'high', { key: `dependabot:${repo}#${String(n + 1)}` }),
        ),
      }),
      fixUnit({ key: 'dependabot:npm:semver:web/package.json', state: 'maybe-fixed' }),
    ])

  it('sets partly ticked repositories aside by their alerts, at most 500 a call, keeping what a refused call held', async () => {
    const user = userEvent.setup()
    const cards = [1, 2, 3, 4, 5].map(partly)
    platform.repoFixPlan.mockImplementation((repo) => Promise.resolve(planOf(repo)))
    platform.snoozeSecurity
      .mockResolvedValueOnce(securityRepoView(cards))
      .mockRejectedValueOnce(new Error('The database is busy.'))
    platform.restoreSecurity.mockResolvedValue(securityRepoView(cards))
    renderAt(<Host initial={securityRepoView(cards)} />)
    await user.click(selectButton())

    for (const i of [1, 2, 3, 4, 5]) {
      await user.click(boxOf(`example-${String(i)}`))
    }

    expect(boxOf('example-1')).toBeChecked()

    await user.click(within(bar()).getByRole('button', { name: /^Snooze 5 fixes on 5 repositories for 3/ }))

    expect(await screen.findByRole('group', { name: 'Notification' })).toHaveTextContent(
      'Could not snooze “1 fix on acme-org/example-5” · The database is busy. Snoozed 4 fixes on 4 repositories.Undo',
    )
    // 560 alerts: four repositories' in the first call, the fifth's in the second.
    expect(platform.snoozeSecurity.mock.calls.map(([targets]) => targets?.length)).toEqual([448, 112])
    expect(platform.snoozeSecurity.mock.calls[0]?.[0]?.[0]).toEqual({
      of: 'alert',
      key: 'dependabot:acme-org/example-1#1',
    })
    // What the refused call held stays ticked; the rest is unticked.
    expect(bar()).toHaveTextContent('1 repository · 1 fix selected · 112 alerts')
    expect(boxOf('example-5')).toBeChecked()
    expect(boxOf('example-1')).not.toBeChecked()

    await user.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.restoreSecurity).toHaveBeenCalledOnce()
    expect(platform.restoreSecurity.mock.calls[0]?.[0]).toHaveLength(448)
  })

  it('says why the fixes ticked couldn’t be read, keeping them ticked', async () => {
    const user = userEvent.setup()
    platform.repoFixPlan.mockRejectedValue(new Error('That repository isn’t on the Security tab.'))
    renderAt(<Host initial={securityRepoView([partly(1)])} />)
    await user.click(selectButton())
    await user.click(boxOf('example-1'))
    await user.click(within(bar()).getByRole('button', { name: 'Dismiss 1 fix on acme-org/example-1' }))

    expect(await screen.findByText('Could not dismiss “1 fix on acme-org/example-1”')).toBeInTheDocument()
    expect(platform.dismissSecurity).not.toHaveBeenCalled()
    expect(bar()).toHaveTextContent('1 repository · 1 fix selected')
  })

  it('sets nothing aside of fixes the clones alone raise, and reads once while a read is under way', async () => {
    const user = userEvent.setup()
    const read = deferred<ReturnType<typeof fixPlan>>()
    platform.repoFixPlan.mockReturnValue(read.promise)
    renderAt(<Host initial={securityRepoView([partly(1)])} />)
    await user.click(selectButton())
    await user.click(boxOf('example-1'))
    await user.click(within(bar()).getByRole('button', { name: 'Dismiss 1 fix on acme-org/example-1' }))
    await user.click(within(bar()).getByRole('button', { name: /^Snooze 1 fix on acme-org\/example-1 for 3/ }))

    expect(platform.repoFixPlan).toHaveBeenCalledOnce()

    await act(async () => {
      read.resolve(planOf('acme-org/example-1', 0))
      await read.promise
    })

    expect(await screen.findByRole('group', { name: 'Notification' })).toHaveTextContent(
      'Nothing to dismiss · 1 fix on acme-org/example-1: the clones alone raise them, with no alert of GitHub’s',
    )
    expect(platform.dismissSecurity).not.toHaveBeenCalled()
    expect(platform.snoozeSecurity).not.toHaveBeenCalled()
  })

  it('unticks a card partly ticked on a click, then ticks it all', async () => {
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView([partly(1)])} />)
    await user.click(selectButton())
    await user.click(within(cardNamed('acme-org/example-1')).getByRole('button', { name: 'Show' }))
    const card = cardNamed('acme-org/example-1')

    // A fix whose clone may be fixed, ticked on its own line, which the box never ticks.
    await user.click(within(card).getByRole('checkbox', { name: 'Select semver' }))

    expect(boxOf('example-1')).toBePartiallyChecked()

    await user.click(boxOf('example-1'))

    expect(boxOf('example-1')).not.toBePartiallyChecked()
    expect(boxOf('example-1')).not.toBeChecked()
    expect(within(card).getByRole('checkbox', { name: 'Select semver' })).not.toBeChecked()
    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()

    await user.click(boxOf('example-1'))

    expect(boxOf('example-1')).toBeChecked()
    expect(within(card).getByRole('checkbox', { name: 'Select lodash' })).toBeChecked()
    expect(within(card).getByRole('checkbox', { name: 'Select semver' })).not.toBeChecked()
  })

  it('ticks a range of the cards drawn alone, and the card alone once the first isn’t drawn', async () => {
    const user = userEvent.setup()
    // Fifty repositories, A to Z; Recent draws them the other way round, the first page of 40.
    const cards = Array.from({ length: 50 }, (_, i) => securityRepoCard({ name: `repo-${String(i).padStart(2, '0')}` }))
    platform.setSecuritySortOrder.mockResolvedValue(securityRepoView([...cards].reverse(), { order: 'recent' }))
    renderAt(<Host initial={securityRepoView(cards, { order: 'repo' })} />)
    await user.click(selectButton())
    await user.click(boxOf('repo-03'))
    await user.click(screen.getByRole('radio', { name: 'Recent' }))

    expect(await screen.findByRole('listitem', { name: 'acme-org/repo-49' })).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: 'acme-org/repo-03' })).toBeNull()

    await user.keyboard('{Shift>}')
    await user.click(boxOf('repo-49'))
    await user.keyboard('{/Shift}')

    // repo-03, ticked before, and repo-49 alone: none of the cards not drawn between them.
    expect(bar()).toHaveTextContent('2 repositories · 2 fixes selected')

    await user.keyboard('{Shift>}')
    await user.click(boxOf('repo-47'))
    await user.keyboard('{/Shift}')

    // A range of the cards drawn: repo-49 to repo-47.
    expect(bar()).toHaveTextContent('4 repositories · 4 fixes selected')
  })

  it('drops a tick a launch claimed, so it never comes back ticked', async () => {
    const user = userEvent.setup()
    const card = securityRepoCard({}, [npm('lodash'), npm('qs')])
    const claimed = securityRepoCard({}, [
      npm('lodash', { state: 'fixing', claimedBy: 'sec-example-api-20261207', batchable: false }),
      npm('qs'),
    ])
    const view = renderAt(<Plain view={securityRepoView([card])} request={null} />)
    await user.click(selectButton())
    await user.click(boxOf('example-api'))

    expect(bar()).toHaveTextContent('1 repository · 2 fixes selected')

    view.rerender(<Plain view={securityRepoView([claimed])} request={null} />)

    expect(bar()).toHaveTextContent('1 repository · 1 fix selected')

    // The batch released lodash: it comes back to do, unticked.
    view.rerender(<Plain view={securityRepoView([card])} request={null} />)

    expect(bar()).toHaveTextContent('1 repository · 1 fix selected')
    expect(boxOf('example-api')).toBePartiallyChecked()
  })

  it('unticks a repository’s fixes once its session starts', async () => {
    const user = userEvent.setup()
    platform.listPrompts.mockResolvedValue([
      prompt({
        id: 50,
        nickname: 'Fix repo alerts',
        appliesTo: 'alert',
        alertKinds: ['dependabot', 'code-scanning'],
        batch: true,
      }),
    ])
    platform.repoFixPlan.mockImplementation((repo) =>
      Promise.resolve(
        fixPlan(
          repo === 'acme-org/example-api'
            ? [
                fixUnit({ key: 'dependabot:npm:lodash:web/package.json' }),
                fixUnit({ key: 'dependabot:npm:qs:web/package.json' }),
              ]
            : [fixUnit({ key: 'dependabot:npm:lodash:web/package.json' })],
        ),
      ),
    )
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    renderAt(<Host initial={securityRepoView(repos())} />)
    await user.click(selectButton())
    await user.click(boxOf('example-api'))
    await user.click(boxOf('example-web'))
    await user.click(within(bar()).getByRole('button', { name: 'Fix, one session each…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Fix 2 repositories' })
    await user.click(await within(dialog).findByRole('button', { name: /^Open 2 sessions/ }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    expect(platform.launchRepo).toHaveBeenCalledTimes(2)
    // The view hasn't changed yet, their fixes still to do: none is ticked any more.
    expect(screen.queryByRole('region', { name: 'Selection' })).toBeNull()
    expect(boxOf('example-api')).not.toBeChecked()
  })

  it('opens Fix, one session each, on the repositories ticked and their fixes', async () => {
    const user = userEvent.setup()
    renderAt(<Host initial={securityRepoView(repos())} />)
    await user.click(selectButton())
    await user.click(boxOf('example-api'))
    await user.click(boxOf('example-web'))
    await user.click(within(bar()).getByRole('button', { name: 'Fix, one session each…' }))

    const dialog = await screen.findByRole('dialog', { name: 'Fix 2 repositories' })
    expect(platform.repoFixPlan).toHaveBeenCalledWith('acme-org/example-api')
    expect(platform.repoFixPlan).toHaveBeenCalledWith('acme-org/example-web')

    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

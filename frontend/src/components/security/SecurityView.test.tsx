import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityTab } from '../../lib/security'
import type { SecurityState } from '../../lib/useSecurity'
import type { SecurityCard, SecurityStatus, SecurityView as View } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  cloneTarget,
  levelShown,
  securityAlert,
  securityCard,
  securityRow,
  securityStatus,
  securityView,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import SecurityView, { type SecurityRequest } from './SecurityView'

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

interface HostProps {
  initial: View | null
  status?: SecurityStatus | null
  query?: string
  request?: SecurityRequest | null
  onFix?: (card: SecurityCard, repo: string) => void
  onShowItem?: (itemId: number, url: string) => void
  onClearQuery?: () => void
}

// Host holds the tab's view and list as App does, taking each view a change answered with.
function Host({
  initial,
  status = securityStatus(),
  query = '',
  request = null,
  onFix,
  onShowItem = vi.fn(),
  onClearQuery = vi.fn(),
}: HostProps) {
  const [view, setView] = useState(initial)
  const [tab, setTab] = useState<SecurityTab>('open')
  const security: SecurityState = { view, status, error: '', setView, reload: vi.fn() }

  return (
    <SecurityView
      security={security}
      tab={tab}
      onTab={setTab}
      query={query}
      onClearQuery={onClearQuery}
      request={request}
      agents={[]}
      snoozeDays={3}
      toastSeconds={12}
      cloneWhere="~/projects"
      onShowItem={onShowItem}
      onFix={onFix}
    />
  )
}

// Plain is the tab over view as given, on its Open list, so a test can hand it a refreshed
// view as App does after a sweep.
function Plain({ view, request }: { view: View; request: SecurityRequest | null }) {
  const security: SecurityState = { view, status: securityStatus(), error: '', setView: vi.fn(), reload: vi.fn() }

  return (
    <SecurityView
      security={security}
      tab="open"
      onTab={vi.fn()}
      query=""
      onClearQuery={vi.fn()}
      request={request}
      agents={[]}
      snoozeDays={3}
      toastSeconds={12}
      cloneWhere="~/projects"
      onShowItem={vi.fn()}
    />
  )
}

// cardNamed is the card whose title is name.
function cardNamed(name: string | RegExp): HTMLElement {
  return screen.getByRole('listitem', { name })
}

describe('SecurityView', () => {
  it('shows each list’s cards with their counts, the sweep, and the order', () => {
    renderAt(<Host initial={securityView()} />)

    expect(screen.getByRole('heading', { name: /Security/ })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveTextContent('1')
    expect(screen.getByRole('radio', { name: 'Level' })).toBeChecked()
    expect(cardNamed('golang.org/x/net: excessive memory use in an HTTP/2 server')).toBeInTheDocument()
    expect(screen.getByText('10m ago').parentElement).toHaveTextContent('Read 10m ago')
  })

  it('sorts by the order chosen, which Go keeps and orders, under quiet headings', async () => {
    const byRepo = securityView({ order: 'repo' })
    platform.setSecuritySortOrder.mockResolvedValue({
      ...byRepo,
      shown: { ...byRepo.shown, open: [{ heading: 'acme-org/example-repo', pinned: true, cards: byRepo.open }] },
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

  it('snoozes a card from its menu, and Undo brings it back', async () => {
    const snoozed = securityView({ open: [], snoozed: [securityCard()] })
    platform.snoozeSecurity.mockResolvedValue(snoozed)
    platform.restoreSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: /^More for golang/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Snooze for 3 days/ }))

    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'card', key: 'dependabot:GHSA-2c6m-9xrv-q8fj' }],
      3,
    )
    expect(await screen.findByText(/^Snoozed .* for 3 days/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'card', key: 'dependabot:GHSA-2c6m-9xrv-q8fj' },
    ])
    expect(await screen.findByRole('listitem', { name: /golang.org\/x\/net/ })).toBeInTheDocument()
  })

  it('dismisses one alert from its row’s drawer, on this Mac alone', async () => {
    platform.dismissSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))

    expect(platform.dismissSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'alert', key: 'dependabot:acme-org/example-repo#7' },
    ])
    expect(await screen.findByText('Dismissed #7 on acme-org/example-repo on this Mac')).toBeInTheDocument()
  })

  it('says a refusal in its toast', async () => {
    platform.dismissSecurity.mockRejectedValue(new Error('That card or alert isn’t open on the Security tab any more.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: /^More for golang/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Dismiss on this Mac' }))

    expect(await screen.findByText('That card or alert isn’t open on the Security tab any more.')).toBeInTheDocument()
  })

  it('brings a snoozed card back', async () => {
    platform.restoreSecurity.mockResolvedValue(securityView())
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))
    await userEvent.click(screen.getByRole('button', { name: /^More for Clear-text logging/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Bring back' }))

    expect(platform.restoreSecurity).toHaveBeenCalledExactlyOnceWith([
      { of: 'card', key: 'code-scanning:CodeQL/go/clear-text-logging' },
    ])
    expect(await screen.findByText(/^Brought back /)).toBeInTheDocument()
  })

  it('never says it brought back what Go says changed nothing', async () => {
    platform.restoreSecurity.mockRejectedValue(
      new Error('That isn’t set aside any more, so there is nothing to bring back.'),
    )
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('tab', { name: /Snoozed/ }))
    await userEvent.click(screen.getByRole('button', { name: /^More for Clear-text logging/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Bring back' }))

    expect(
      await screen.findByText('That isn’t set aside any more, so there is nothing to bring back.'),
    ).toBeInTheDocument()
    expect(screen.queryByText(/^Brought back /)).not.toBeInTheDocument()
  })

  it('sets one repository’s alerts aside from a card of the Repo order, and says so', async () => {
    const view = securityView({ order: 'repo' })
    const shown = {
      ...view.shown,
      open: [{ heading: 'acme-org/example-repo', pinned: false, cards: view.open }],
    }
    platform.snoozeSecurity.mockResolvedValue(view)
    renderAt(<Host initial={{ ...view, shown }} />)

    await userEvent.click(screen.getByRole('button', { name: /^More for golang/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Snooze for 3 days/ }))

    expect(platform.snoozeSecurity).toHaveBeenCalledExactlyOnceWith(
      [{ of: 'alert', key: 'dependabot:acme-org/example-repo#7' }],
      3,
    )
    expect(await screen.findByText(/^Snoozed .* on acme-org\/example-repo for 3 days$/)).toBeInTheDocument()
  })

  it('says Nothing open with what the sweep learned, and what it couldn’t read', () => {
    const empty = securityView({ open: [], snoozed: [], badge: 0 })
    renderAt(
      <Host
        initial={empty}
        status={securityStatus({
          unreadable: [
            { owner: 'octo-user', name: 'notes', list: 'code-scanning', read: 'refused', problem: 'Not accessible' },
          ],
          scopes: [
            {
              kind: 'secret-scanning',
              scopes: ['repo', 'security_events'],
              command: 'gh auth refresh -s security_events',
              problem: '',
            },
          ],
        })}
      />,
    )

    expect(screen.getByText('Nothing open that the sweep could read')).toBeInTheDocument()
    expect(screen.getByText(/^Dependabot alerts on 3 of 3 repositories/)).toBeInTheDocument()
    expect(screen.getByText('Code scanning can’t be read on octo-user/notes: Not accessible')).toBeInTheDocument()
    expect(screen.getByText('gh auth refresh -s security_events')).toBeInTheDocument()
  })

  it('says Nothing open when every repository reads clean', () => {
    renderAt(<Host initial={securityView({ open: [], snoozed: [], badge: 0 })} />)

    expect(screen.getByText('Nothing open')).toBeInTheDocument()
    expect(document.querySelector('[data-icon="clean"]')).toBeInTheDocument()
  })

  it('says what is set aside, never the alerts open, below Nothing open, its shield warning while some can’t be read', () => {
    const aside = securityView({ open: [], dismissed: [securityCard()], badge: 0 })
    renderAt(
      <Host
        initial={aside}
        status={securityStatus({
          open: 16,
          unreadable: [{ owner: 'octo-user', name: 'notes', list: 'code-scanning', read: 'refused', problem: '' }],
        })}
      />,
    )

    expect(screen.getByText('Nothing open that the sweep could read')).toBeInTheDocument()
    expect(
      screen.getByText(
        'Dependabot alerts on 3 of 3 repositories, code scanning on 2, secret scanning on 2. 1 snoozed, 1 dismissed on this Mac.',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByText(/alerts open/)).not.toBeInTheDocument()
    expect(document.querySelector('[data-icon="warning"]')).toBeInTheDocument()
    expect(document.querySelector('[data-icon="clean"]')).not.toBeInTheDocument()
  })

  it('narrows the list by the toolbar’s filter, counting what matches', () => {
    const view = securityView({ open: [securityCard(), secretCard()] })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} query="is:secret" />)

    expect(cardNamed('GitHub Personal Access Token')).toBeInTheDocument()
    expect(screen.queryByRole('listitem', { name: /golang/ })).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1 of 2')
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
        { heading: '', pinned: false, cards: [secretCard()] },
        { heading: 'acme-org/api', pinned: false, cards: [narrowed('api')] },
        { heading: 'acme-org/web', pinned: false, cards: [narrowed('web'), { ...secretCard(), key: 'x' }] },
      ],
    }
    renderAt(<Host initial={{ ...view, shown }} query="kind:dependabot" />)

    expect(screen.getAllByRole('listitem', { name: /golang/ })).toHaveLength(2)
    expect(screen.getByRole('tab', { name: /Open/ })).toHaveTextContent('1 of 2')
  })

  it('says when the filter matches nothing, and clears it', async () => {
    const onClearQuery = vi.fn()
    renderAt(<Host initial={securityView()} query="kind:secret-scanning" onClearQuery={onClearQuery} />)

    expect(screen.getByText('No alert matches the filter.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear the filter' }))
    expect(onClearQuery).toHaveBeenCalledOnce()
  })

  it('closes its toast, and says a refusal of Undo', async () => {
    platform.dismissSecurity.mockResolvedValue(securityView())
    platform.restoreSecurity.mockRejectedValue(new Error('The alerts could not be brought back.'))
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: /^More for golang/ }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Dismiss on this Mac' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))

    expect(await screen.findByText('The alerts could not be brought back.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => {
      expect(screen.queryByText('The alerts could not be brought back.')).not.toBeInTheDocument()
    })
  })

  it('marks the card asked for, on the list that holds it', () => {
    renderAt(<Host initial={securityView()} request={{ key: 'dependabot:GHSA-2c6m-9xrv-q8fj', seq: 1 }} />)

    expect(cardNamed('golang.org/x/net: excessive memory use in an HTTP/2 server')).toHaveAttribute('data-highlighted')
  })

  it('scrolls to the card asked for once, never again as the list refreshes, and lets its mark fade', () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })

    try {
      const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
      const request = { key: 'dependabot:GHSA-2c6m-9xrv-q8fj', seq: 1 }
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
    const request = { key: 'dependabot:GHSA-2c6m-9xrv-q8fj', seq: 1 }
    const { rerender } = renderAt(<Plain view={securityView({ open: [] })} request={request} />)

    expect(scroll).not.toHaveBeenCalled()

    rerender(<Plain view={securityView()} request={request} />)
    expect(scroll).toHaveBeenCalledOnce()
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

  it('offers neither Clone it nor Fix… on sample alerts', () => {
    const view = securityView({
      samples: true,
      open: [securityCard({ rows: [securityRow({ name: 'infra', cloned: false, pinned: true })] })],
    })
    renderAt(<Host initial={{ ...view, shown: levelShown(view) }} onFix={vi.fn()} />)

    expect(screen.getByText('Not cloned')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clone it' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Fix…' })).not.toBeInTheDocument()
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

  it('opens How to read, a sample card and its legend', async () => {
    renderAt(<Host initial={securityView()} />)

    await userEvent.click(screen.getByRole('button', { name: 'How to read' }))

    const dialog = await screen.findByRole('dialog', { name: 'How to read the Security tab' })
    expect(within(dialog).getByTestId('security-guide-sample')).toHaveAttribute('inert')
    expect(within(dialog).getByText('The edge.')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('offers Fix… only once the Fix dialog can open, with the repository to tick first', async () => {
    const onFix = vi.fn()
    const { unmount } = renderAt(<Host initial={securityView()} />)

    expect(screen.queryByRole('button', { name: 'Fix…' })).not.toBeInTheDocument()
    unmount()

    renderAt(<Host initial={securityView()} onFix={onFix} />)

    await userEvent.click(within(cardNamed(/golang/)).getAllByRole('button', { name: 'Fix…' })[0] as HTMLElement)

    expect(onFix).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ key: 'dependabot:GHSA-2c6m-9xrv-q8fj' }),
      'acme-org/example-repo',
    )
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

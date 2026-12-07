import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { SecurityView } from './platform'
import { deferred } from './test/async'
import {
  autopilotTarget,
  details,
  item,
  list,
  mixedSecurityView,
  notification,
  repoLensOf,
  securityCard,
  securityRelated,
  securityRepoCard,
  securityRepoView,
  securityRow,
  securitySection,
  securityUnit,
  securityView,
  settings,
  snapshot,
} from './test/fixtures'
import { platform, renderApp, send } from './test/platform'

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// on is the settings with Security alerts (beta) on.
function on() {
  const s = settings()

  return { ...s, security: { ...s.security, enabled: true } }
}

// reveal sends what a click on a row of the menu bar's Security group, or a banner, sends.
function reveal(change: { url?: string; notificationId?: number; security?: string }) {
  send('inbox:reveal', {
    itemId: 0,
    url: change.url ?? '',
    runId: 0,
    runStarted: '',
    notificationId: change.notificationId ?? 0,
    autopilot: autopilotTarget(),
    security: change.security ?? '',
  })
}

beforeEach(() => {
  platform.getInboxSnapshot.mockResolvedValue(
    snapshot({ reviewRequested: list([item({ id: 1, kind: 'pr', details: details() })]) }),
  )
})

describe('App’s Security tab', () => {
  it('shows no tab, chip, or read while Security alerts (beta) is off', async () => {
    await renderApp()
    await screen.findByRole('region', { name: 'Review requested' })

    expect(screen.queryByRole('button', { name: 'Security' })).not.toBeInTheDocument()
    expect(platform.securityCards).not.toHaveBeenCalled()
    expect(platform.securityRelated).not.toHaveBeenCalled()
    expect(document.querySelector('[data-security-chip]')).toBeNull()

    // The Notifications page offers no Security type either.
    await userEvent.click(
      within(screen.getByRole('navigation', { name: 'Views' })).getByRole('button', { name: 'Notifications' }),
    )
    const type = await screen.findByRole('radiogroup', { name: 'Type' })
    expect(within(type).getByRole('radio', { name: 'Reviews' })).toBeInTheDocument()
    expect(within(type).queryByRole('radio', { name: 'Security' })).not.toBeInTheDocument()
  })

  it('shows the tab with its badge while on, and its cards on a click', async () => {
    platform.getSettings.mockResolvedValue(on())
    await renderApp()

    const tab = await screen.findByRole('button', { name: 'Security' })
    await waitFor(() => {
      expect(screen.getByTestId('security-count')).toHaveTextContent('1')
    })

    await userEvent.click(tab)

    expect(await screen.findByRole('listitem', { name: /golang.org\/x\/net/ })).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Filter alerts' })).toBeInTheDocument()
  })

  it('opens a card from a row of the menu bar’s Security group', async () => {
    platform.getSettings.mockResolvedValue(on())
    await renderApp()
    await screen.findByRole('button', { name: 'Security' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ security: 'code-scanning:CodeQL/go/clear-text-logging' })

    const shown = await screen.findByRole('listitem', { name: 'Clear-text logging' })
    expect(shown).toHaveAttribute('data-highlighted')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('aria-selected', 'true')
  })

  it('opens a card from a banner of one of its kinds, by the alert’s page, and marks it read', async () => {
    platform.getSettings.mockResolvedValue(on())
    const entry = notification({
      id: 21,
      kind: 'security_critical',
      itemId: 0,
      itemKind: '',
      url: 'https://github.com/acme-org/example-repo/security/dependabot/7',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ url: entry.url, notificationId: 21 })

    expect(await screen.findByRole('listitem', { name: /golang.org\/x\/net/ })).toHaveAttribute('data-highlighted')
    expect(platform.markNotificationsRead).toHaveBeenCalledExactlyOnceWith([21])
    expect(platform.openExternal).not.toHaveBeenCalled()
  })

  it('opens a banner’s alert on GitHub once the tab no longer holds it', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(securityView({ open: [], snoozed: [] }))
    const entry = notification({
      id: 22,
      kind: 'security_secret',
      itemId: 0,
      itemKind: '',
      url: 'https://github.com/acme-org/example-repo/security/secret-scanning/3',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ url: entry.url, notificationId: 22 })

    await waitFor(() => {
      expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(entry.url)
    })
  })

  it('puts a chip on a related pull request, which opens its card', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityRelated.mockResolvedValue(securityRelated(1))
    await renderApp()

    const chip = await screen.findByRole('button', { name: /^Security alert: GHSA-2c6m-9xrv-q8fj · high/ })

    await userEvent.click(chip)

    expect(await screen.findByRole('listitem', { name: /golang.org\/x\/net/ })).toHaveAttribute('data-highlighted')
    expect(
      within(screen.getByRole('navigation', { name: 'Views' })).getByRole('button', { name: 'Security' }),
    ).toHaveAttribute('aria-pressed', 'true')
  })

  it('opens a banner’s alert on GitHub while the tab is off', async () => {
    const entry = notification({
      id: 23,
      kind: 'security_critical',
      itemId: 0,
      itemKind: '',
      url: 'https://github.com/acme-org/example-repo/security/dependabot/7',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })

    reveal({ url: entry.url, notificationId: 23 })

    await waitFor(() => {
      expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(entry.url)
    })
    expect(screen.queryByRole('button', { name: 'Security' })).not.toBeInTheDocument()
  })

  it('opens a banner’s card by the card its notification names, never by the page', async () => {
    platform.getSettings.mockResolvedValue(on())
    const entry = notification({
      id: 24,
      kind: 'security_high',
      itemId: 0,
      itemKind: '',
      url: 'https://github.com/acme-org/example-repo/security/dependabot/7',
      securityCard: 'code-scanning:CodeQL/go/clear-text-logging',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ url: entry.url, notificationId: 24 })

    expect(await screen.findByRole('listitem', { name: 'Clear-text logging' })).toHaveAttribute('data-highlighted')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('aria-selected', 'true')
    expect(platform.markNotificationsRead).toHaveBeenCalledExactlyOnceWith([24])
  })

  it('opens the package card a banner from before names by its advisory’s old card', async () => {
    platform.getSettings.mockResolvedValue(on())
    const entry = notification({
      id: 25,
      kind: 'security_high',
      itemId: 0,
      itemKind: '',
      url: '',
      securityCard: 'dependabot:GHSA-2c6m-9xrv-q8fj',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ url: entry.url, notificationId: 25 })

    expect(await screen.findByRole('listitem', { name: 'golang.org/x/net' })).toHaveAttribute('data-highlighted')
    expect(platform.markNotificationsRead).toHaveBeenCalledExactlyOnceWith([25])
    expect(platform.openExternal).not.toHaveBeenCalled()
  })

  it('opens the tab itself for a banner that sums up many cards, naming none', async () => {
    platform.getSettings.mockResolvedValue(on())
    const entry = notification({ id: 25, kind: 'security_critical', itemId: 0, itemKind: '', url: '' })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ notificationId: 25 })

    await waitFor(() => {
      expect(
        within(screen.getByRole('navigation', { name: 'Views' })).getByRole('button', { name: 'Security' }),
      ).toHaveAttribute('aria-pressed', 'true')
    })
    expect(screen.queryByText('That alert isn’t on the Security tab any more.')).not.toBeInTheDocument()
    expect(platform.openExternal).not.toHaveBeenCalled()
    expect(document.querySelector('[data-highlighted]')).toBeNull()
  })

  it('holds a card asked for before the tab’s cards have loaded, and opens it on its list once they have', async () => {
    platform.getSettings.mockResolvedValue(on())
    const entry = notification({
      id: 26,
      kind: 'security_critical',
      itemId: 0,
      itemKind: '',
      url: 'https://github.com/acme-org/example-repo/security/code-scanning/4',
    })
    platform.listNotifications.mockResolvedValue({ items: [entry], unread: 1 })
    const cards = deferred<SecurityView>()
    platform.securityCards.mockReturnValue(cards.promise)
    await renderApp()
    await screen.findByRole('button', { name: '1 unread notifications' })

    reveal({ url: entry.url, notificationId: 26 })
    expect(screen.queryByText('That alert isn’t on the Security tab any more.')).not.toBeInTheDocument()

    await act(async () => {
      cards.resolve(securityView())
      await Promise.resolve()
    })

    expect(await screen.findByRole('listitem', { name: 'Clear-text logging' })).toHaveAttribute('data-highlighted')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('aria-selected', 'true')
    expect(platform.openExternal).not.toHaveBeenCalled()
  })

  it('never says the tab is off before the settings are known', async () => {
    const stored = deferred<ReturnType<typeof on>>()
    platform.getSettings.mockReturnValue(stored.promise)
    await renderApp()

    reveal({ security: 'code-scanning:CodeQL/go/clear-text-logging' })
    expect(
      screen.queryByText('Security alerts are off. Turn them on in Settings → Labs to see this.'),
    ).not.toBeInTheDocument()

    await act(async () => {
      stored.resolve(on())
      await Promise.resolve()
    })

    expect(await screen.findByRole('listitem', { name: 'Clear-text logging' })).toHaveAttribute('data-highlighted')
    expect(
      screen.queryByText('Security alerts are off. Turn them on in Settings → Labs to see this.'),
    ).not.toBeInTheDocument()
  })

  it('says where to turn the tab on for a row that names no page while it is off', async () => {
    await renderApp()
    await screen.findByRole('region', { name: 'Review requested' })

    reveal({ security: 'dependabot:GHSA-2c6m-9xrv-q8fj' })

    expect(
      await screen.findByText('Security alerts are off. Turn them on in Settings → Labs to see this.'),
    ).toBeInTheDocument()
  })

  it('reads the tab again each time Go says it changed', async () => {
    platform.getSettings.mockResolvedValue(on())
    await renderApp()
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalledOnce()
    })

    platform.securityCards.mockResolvedValue(securityView({ badge: 3 }))
    send('security:updated', { open: 3, cards: 3, badge: 3, new: 1, closed: 0 })

    await waitFor(() => {
      expect(screen.getByTestId('security-count')).toHaveTextContent('3')
    })
  })

  it('offers Fix checks on a Dependabot pull request the inbox holds, by its item, and none once it doesn’t', async () => {
    platform.getSettings.mockResolvedValue(on())
    const failing = (itemId: number) =>
      securityView({
        open: [
          securityCard({
            states: [{ state: 'dependabot-open', count: 1 }],
            rows: [
              securityRow({
                state: 'dependabot-open',
                context: {
                  state: 'dependabot-open',
                  pull: {
                    repo: 'acme-org/example-repo',
                    number: 12,
                    url: 'https://github.com/acme-org/example-repo/pull/12',
                    state: 'open',
                    by: 'dependabot',
                    mergedAt: '',
                    itemId,
                    title: 'Bump golang.org/x/net from 0.30.0 to 0.31.0',
                    checks: 'FAILURE',
                    checksState: 'none',
                    checksFailing: true,
                    review: '',
                    autoMergePending: false,
                    mergeBot: '',
                    bumpsTo: '0.31.0',
                  },
                  session: null,
                  routine: null,
                  dependabotError: null,
                  snoozedUntil: '',
                },
              }),
            ],
          }),
        ],
        snoozed: [],
      })
    platform.securityCards.mockResolvedValue(failing(1))
    await renderApp()

    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))

    const fixChecks = await screen.findByRole('button', { name: 'Fix checks on #12' })
    await userEvent.click(fixChecks)
    expect(await screen.findByRole('dialog', { name: 'Launch options' })).toBeInTheDocument()
    await waitFor(() => {
      expect(platform.resolveLaunch).toHaveBeenCalledWith(
        expect.objectContaining({ itemId: 1, situation: 'checks_failing' }),
      )
    })
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Launch options' })).getByRole('button', { name: 'Close' }),
    )

    platform.securityCards.mockResolvedValue(failing(99))
    send('security:updated', { open: 1, cards: 1, badge: 1, new: 0, closed: 0 })

    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Fix checks on #12' })).not.toBeInTheDocument()
    })
    expect(screen.getByRole('listitem', { name: /golang.org\/x\/net/ })).toBeInTheDocument()
  })
})

describe('App’s Security tab, by repository', () => {
  it('shows a card per repository by default, as Go keeps the lens, and asks for none', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(securityRepoView())
    await renderApp()

    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))

    expect(await screen.findByRole('listitem', { name: 'acme-org/example-api' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Repositories' })).toBeChecked()
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('counts the repositories the toolbar’s filter keeps, and suggests their names', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(
      securityRepoView([securityRepoCard(), securityRepoCard({ name: 'example-web' })]),
    )
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    await screen.findByRole('listitem', { name: 'acme-org/example-web' })

    const field = screen.getByRole('combobox', { name: 'Filter alerts' })
    await userEvent.type(field, 'repo:')

    expect(await screen.findByRole('option', { name: /acme-org\/example-web/ })).toBeInTheDocument()

    await userEvent.type(field, 'web ')

    const header = within(field.closest('header') as HTMLElement)
    await waitFor(() => {
      expect(header.getByRole('status')).toHaveTextContent('1 match')
    })
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-api' })).toBeNull()
  })

  it('opens a card by fix from the menu bar in the fix lens for that visit alone, never keeping it', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(securityRepoView())
    await renderApp()
    await screen.findByRole('button', { name: 'Security' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ security: 'dependabot:go/golang.org/x/net' })

    const shown = await screen.findByRole('listitem', { name: 'golang.org/x/net' })
    expect(shown).toHaveAttribute('data-highlighted')
    expect(platform.securityCardsIn).toHaveBeenCalledWith('fix', '')
    expect(platform.setSecurityLens, 'the lens kept stays').not.toHaveBeenCalled()
    expect(screen.getByRole('radio', { name: 'Fixes' })).toBeChecked()

    // An update while the visit lasts reads in its lens still.
    send('inbox:updated')
    await waitFor(() => {
      expect(platform.securityCardsIn).toHaveBeenLastCalledWith('fix', expect.any(String))
    })
    expect(screen.getByRole('listitem', { name: 'golang.org/x/net' })).toBeInTheDocument()

    // Left, the tab opens next in the lens kept.
    const views = within(screen.getByRole('navigation', { name: 'Views' }))
    const kept = platform.securityCards.mock.calls.length
    await userEvent.click(views.getByRole('button', { name: 'Inbox' }))
    await waitFor(() => {
      expect(platform.securityCards.mock.calls.length, 'the view in the lens kept, read again').toBeGreaterThan(kept)
    })
    await userEvent.click(views.getByRole('button', { name: 'Security' }))

    expect(await screen.findByRole('listitem', { name: 'acme-org/example-api' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Repositories' })).toBeChecked()
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('opens a repository’s card asked for by its key in the repository lens, for that visit alone', async () => {
    platform.getSettings.mockResolvedValue(on())
    await renderApp()
    await screen.findByRole('button', { name: 'Security' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ security: 'repo:acme-org/example-api' })

    expect(await screen.findByRole('listitem', { name: 'acme-org/example-api' })).toHaveAttribute('data-highlighted')
    expect(platform.securityCardsIn).toHaveBeenCalledWith('repo', '')
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('shows what a triage answers in the visit’s lens, though Go answers in the lens kept', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(securityRepoView())
    platform.snoozeSecurity.mockResolvedValue(securityRepoView())
    await renderApp()
    await screen.findByRole('button', { name: 'Security' })
    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })

    reveal({ security: 'dependabot:go/golang.org/x/net' })
    const card = await screen.findByRole('listitem', { name: 'golang.org/x/net' })
    const reads = platform.securityCardsIn.mock.calls.length

    await userEvent.click(within(card).getByRole('button', { name: 'Snooze for 3 days' }))

    await waitFor(() => {
      expect(platform.securityCardsIn.mock.calls.length).toBeGreaterThan(reads)
    })
    expect(platform.securityCardsIn).toHaveBeenLastCalledWith('fix', '')
    expect(screen.getByRole('radio', { name: 'Fixes' })).toBeChecked()
  })

  it('shows a repository’s fix by fix from Also in, marked, in the fix lens', async () => {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(
      securityRepoView([securityRepoCard({}, [securityUnit({ card: 'dependabot:go/golang.org/x/net', alsoIn: 2 })])]),
    )
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    const repo = await screen.findByRole('listitem', { name: 'acme-org/example-api' })

    await userEvent.click(within(repo).getByRole('button', { name: 'Show' }))
    await userEvent.click(within(repo).getByRole('button', { name: 'Also in 2 repositories' }))

    expect(await screen.findByRole('listitem', { name: 'golang.org/x/net' })).toHaveAttribute('data-highlighted')
    expect(platform.setSecurityLens).toHaveBeenCalledExactlyOnceWith('fix')
    expect(screen.queryByRole('listitem', { name: 'acme-org/example-api' })).toBeNull()
  })

  it('shows a fix of a repository snoozed by fix in Snoozed, from Also in there, not Open’s card', async () => {
    const net = securityCard()
    const snoozedRepo = securityRepoCard({ edge: 'none', snoozedUntil: '2026-06-18T12:00:00Z' }, [
      securityUnit({ card: net.key, alsoIn: 1 }),
    ])
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(
      securityRepoView([securityRepoCard()], {
        shown: {
          open: [securitySection({ repos: [securityRepoCard()] })],
          snoozed: [securitySection({ repos: [snoozedRepo] })],
          dismissed: [],
        },
      }),
    )
    platform.setSecurityLens.mockResolvedValue(
      securityView({ open: [net], snoozed: [{ ...net, snoozedUntil: '2026-06-18T12:00:00Z' }] }),
    )
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    await userEvent.click(await screen.findByRole('tab', { name: /Snoozed/ }))
    const repo = await screen.findByRole('listitem', { name: 'acme-org/example-api' })

    await userEvent.click(within(repo).getByRole('button', { name: 'acme-org/example-api' }))
    await userEvent.click(within(repo).getByRole('button', { name: 'Also in 1 repository' }))

    expect(await screen.findByRole('listitem', { name: 'golang.org/x/net' })).toHaveAttribute('data-highlighted')
    expect(screen.getByRole('tab', { name: /Snoozed/ })).toHaveAttribute('aria-selected', 'true')
  })
})

describe('App’s Security tab, its posture strip', () => {
  // showStrip opens the tab on the mixed sample, in lens, once its strip shows, and is the
  // toolbar's field.
  async function showStrip(lens: 'fix' | 'repo' = 'fix') {
    platform.getSettings.mockResolvedValue(on())
    platform.securityCards.mockResolvedValue(lens === 'fix' ? mixedSecurityView() : repoLensOf(mixedSecurityView()))
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    await screen.findByRole('group', { name: 'Filter by severity' })

    return screen.getByRole('combobox', { name: 'Filter alerts' })
  }

  // pressed are the severity tiles pressed, by their severity.
  function pressed(): (string | undefined)[] {
    return [...document.querySelectorAll<HTMLElement>('[data-tile][aria-pressed="true"]')].map((t) => t.dataset.tile)
  }

  // tile is the severity tile whose label starts with label.
  function tile(label: string): HTMLElement {
    return within(screen.getByRole('group', { name: 'Filter by severity' })).getByRole('button', {
      name: new RegExp(`^${label}:`),
    })
  }

  it('presses two tiles for severity:critical,high typed, and pressing them writes the same', async () => {
    const field = await showStrip()

    await userEvent.type(field, 'severity:critical,high')

    await waitFor(() => {
      expect(pressed()).toEqual(['critical', 'high'])
    })

    await userEvent.clear(field)
    await waitFor(() => {
      expect(pressed()).toEqual([])
    })

    await userEvent.click(tile('Critical'))
    await userEvent.click(tile('High'))

    expect(field).toHaveValue('severity:critical,high')
    await waitFor(() => {
      expect(pressed()).toEqual(['critical', 'high'])
    })

    // Pressed again, a tile takes its severity out, the other kept.
    await userEvent.click(tile('Critical'))

    expect(field).toHaveValue('severity:high')
  })

  it('writes Runtime only and a kind among the words typed, in either lens, and takes them out again', async () => {
    const field = await showStrip('repo')

    await userEvent.type(field, 'lodash')
    await userEvent.click(screen.getByRole('switch', { name: 'Runtime only' }))
    await userEvent.click(
      within(screen.getByRole('group', { name: 'Filter by kind' })).getByRole('button', { name: /^Dependabot/ }),
    )

    expect(field).toHaveValue('lodash -is:dev kind:dependabot')
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Runtime only' })).toBeChecked()
    })

    await userEvent.click(screen.getByRole('switch', { name: 'Runtime only' }))

    expect(field).toHaveValue('lodash kind:dependabot')
  })
})

import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { GitHubThreadsState } from '../lib/useGitHubThreads'
import type { GitHubThreadsSnapshot, Settings, ThreadRules } from '../platform'
import { renderAt } from '../test/clock'
import { bulkRunning, githubThread, githubThreads, settings } from '../test/fixtures'
import { mocks, platform } from '../test/platform'
import { GitHubThreadsMenu } from './GitHubThreadsMenu'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// state is the notifications the button shows, with spies for what it does.
function state(
  snapshot: GitHubThreadsSnapshot | null,
  overrides: Partial<GitHubThreadsState> = {},
): GitHubThreadsState {
  return {
    snapshot,
    error: '',
    reload: vi.fn(),
    checkNow: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    checking: false,
    checkError: '',
    markDone: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    markRead: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    finishing: new Set(),
    reading: new Set(),
    markError: '',
    dismissMarkError: vi.fn(),
    list: null,
    listError: '',
    keep: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    bulk: snapshot?.bulkDone ?? null,
    startBulk: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    stopBulk: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    dismissBulk: vi.fn(() => Promise.resolve({ ok: true as const, data: githubThreads() })),
    ...overrides,
  }
}

const onSettings = vi.fn()
const onSettingsSaved = vi.fn()

// rulesOf is the fixture's settings with the GitHub notification rules changed.
function rulesOf(change: Partial<ThreadRules>): Settings {
  return settings({ githubNotifications: { ...settings().githubNotifications, ...change } })
}

// menu is the button over threads, with automatic clearing as auto says (null: the
// settings haven't loaded), and reading as read says.
function menu(threads: GitHubThreadsState, auto: boolean | null = true, read = true) {
  return (
    <GitHubThreadsMenu
      threads={threads}
      settings={auto === null ? null : rulesOf({ auto, read })}
      onSettings={onSettings}
      onSettingsSaved={onSettingsSaved}
    />
  )
}

// renderMenu renders the menu.
function renderMenu(threads: GitHubThreadsState, auto: boolean | null = true, read = true) {
  return renderAt(menu(threads, auto, read))
}

// button is the toolbar's GitHub notifications button.
function button() {
  return screen.getByRole('button', { name: /^GitHub notifications/ })
}

// open clicks the button and returns the queries scoped to its panel.
async function open() {
  await userEvent.click(button())

  return within(screen.getByRole('dialog', { name: 'GitHub notifications' }))
}

// line is the pattern of a line's own button, the one that opens it, whose title holds
// title: its Done's name holds the title too.
function line(title: string): RegExp {
  return new RegExp(`^(?!Done: |Marking done: ).*${title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`)
}

// calledPlatform lists the platform calls made so far.
function calledPlatform(): string[] {
  return mocks()
    .filter(([, fn]) => fn.mock.calls.length > 0)
    .map(([name]) => name)
}

describe('GitHubThreadsMenu', () => {
  it('counts the GitHub inbox on its badge, read and unread, as the panel lists them', () => {
    renderMenu(state(githubThreads({ status: { count: 38, unread: 5 } })))

    expect(button()).toHaveAccessibleName('GitHub notifications, 38 in your inbox, 5 unread')

    const badge = screen.getByTestId('github-threads-count')
    expect(badge).toHaveTextContent('38')
    expect(badge).toHaveClass('bg-accent')
  })

  it('still counts the read ones in the inbox once none are unread: only Done takes one out', () => {
    renderMenu(state(githubThreads({ status: { count: 38 } })))

    expect(screen.getByTestId('github-threads-count')).toHaveTextContent('38')
    expect(button()).toHaveAccessibleName('GitHub notifications, 38 in your inbox')
  })

  it('caps the count at 99+', () => {
    renderMenu(state(githubThreads({ status: { count: 1000, unread: 140 } })))

    expect(screen.getByTestId('github-threads-count')).toHaveTextContent('99+')
  })

  it('hides the count at none', () => {
    renderMenu(state(githubThreads()))

    expect(button()).toHaveAccessibleName('GitHub notifications')
    expect(screen.queryByTestId('github-threads-count')).not.toBeInTheDocument()
  })

  it('goes as soon as the settings say reading is off, before the mirror does', () => {
    renderMenu(state(githubThreads({ status: { count: 3 } })), true, false)

    expect(screen.queryByRole('button', { name: /^GitHub notifications/ })).not.toBeInTheDocument()
  })

  it('closes its panel as it goes, so it doesn’t open again when it comes back', async () => {
    const threads = state(githubThreads({ status: { count: 3 } }))
    const { rerender } = renderMenu(threads)

    await open()
    rerender(menu(threads, true, false))
    expect(screen.queryByRole('button', { name: /^GitHub notifications/ })).not.toBeInTheDocument()

    rerender(menu(threads))
    expect(button()).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // The mirror saying reading is off hides it the same way.
    await open()
    rerender(menu(state(githubThreads({ status: { reading: false } }))))
    rerender(menu(threads))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('isn’t there while the app doesn’t read them, or before the mirror loads', () => {
    const { unmount } = renderMenu(state(githubThreads({ status: { reading: false } })))

    expect(screen.queryByRole('button', { name: /^GitHub notifications/ })).not.toBeInTheDocument()
    unmount()

    renderMenu(state(null))
    expect(screen.queryByRole('button', { name: /^GitHub notifications/ })).not.toBeInTheDocument()
  })

  it('marks the button with a warning dot while GitHub refuses the token, says why, and checks again', async () => {
    const threads = state(
      githubThreads({
        status: {
          access: 'refused',
          count: 12,
          unread: 3,
          lastError: 'Your GitHub token can’t read notifications.',
          askAgainAt: '2026-06-15T17:00:00Z',
        },
      }),
    )
    renderMenu(threads, false)

    expect(screen.getByTestId('github-threads-refused')).toHaveClass('bg-warning')
    expect(screen.queryByTestId('github-threads-count')).not.toBeInTheDocument()
    expect(button()).toHaveAccessibleName('GitHub notifications, can’t be read')

    const panel = await open()

    expect(panel.getByText('Your GitHub token can’t read notifications.')).toBeInTheDocument()
    expect(panel.getByText('Asks GitHub again in 5h.')).toBeInTheDocument()
    // Clearing can't help while nothing can be read.
    expect(panel.queryByRole('button', { name: 'Turn on automatic clearing' })).not.toBeInTheDocument()

    // The header's button is the one way to ask again now.
    expect(panel.queryByRole('button', { name: 'Check again' })).not.toBeInTheDocument()
    await userEvent.click(panel.getByRole('button', { name: 'Check GitHub now' }))
    expect(threads.checkNow).toHaveBeenCalledOnce()
  })

  it('reads the mirror again as it opens, and sends GitHub nothing and marks nothing read', async () => {
    const threads = state(
      githubThreads({ status: { count: 38, unread: 2 }, newest: [githubThread(), githubThread({ id: 2, number: 9 })] }),
    )
    renderMenu(threads, false)

    const panel = await open()

    expect(panel.getByRole('heading', { name: 'GitHub notifications' })).toBeInTheDocument()
    expect(panel.getByText(/^38 in your GitHub inbox · 2 unread · checked /)).toBeInTheDocument()
    expect(threads.reload).toHaveBeenCalledOnce()
    expect(threads.checkNow).not.toHaveBeenCalled()
    expect(threads.markRead).not.toHaveBeenCalled()
    expect(calledPlatform()).toEqual([])
    // The badge still counts what it counted.
    expect(screen.getByTestId('github-threads-count')).toHaveTextContent('38')
  })

  it('lists the newest in the inbox, read or unread, grouped by item, and opens a line on GitHub, marking it read', async () => {
    const threads = state(
      githubThreads({
        status: { count: 5, unread: 3 },
        newest: [
          githubThread({ id: 1, reason: 'mention', updatedAt: '2026-06-15T11:58:00Z' }),
          githubThread({ id: 2, kind: 'issue', number: 9, subjectType: 'Issue', title: 'Fix the parser' }),
          githubThread({ id: 3, reason: 'review_requested' }),
          githubThread({ id: 4, number: 11, title: 'Drop the old cache', unread: false }),
        ],
      }),
    )
    renderMenu(threads)

    const panel = await open()
    const lines = within(panel.getByRole('list', { name: 'In your GitHub inbox' })).getAllByRole('listitem')

    expect(lines).toHaveLength(3)
    expect(lines[0]).toHaveTextContent('Mentioned, Review requested · 2 unread')
    expect(lines[0]).toHaveTextContent('2m ago')
    expect(lines[0]).toHaveTextContent('Add the widget cache')
    expect(lines[0]).toHaveTextContent('example-repo #7')
    expect(lines[1]).toHaveTextContent('Review requested')
    expect(lines[1]).toHaveTextContent('example-repo #9')

    const parser = panel.getByRole('button', { name: line('Fix the parser') })
    expect(parser).toHaveAttribute('title', 'Open on GitHub · acme-org/example-repo')

    await userEvent.click(parser)

    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/acme-org/example-repo/issues/9')
    expect(threads.markRead).toHaveBeenCalledExactlyOnceWith([2])
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await userEvent.click(panel.getByRole('button', { name: line('Add the widget cache') }))
    expect(threads.markRead).toHaveBeenLastCalledWith([1, 3])

    // A read line tells it is read, and opening it marks nothing: it stays until Done.
    expect(lines[2]?.querySelector('[data-testid="thread-unread"]')).toBeNull()
    expect(lines[0]?.querySelector('[data-testid="thread-unread"]')).not.toBeNull()
    await userEvent.click(panel.getByRole('button', { name: line('Drop the old cache') }))
    expect(platform.openExternal).toHaveBeenLastCalledWith('https://github.com/acme-org/example-repo/pull/11')
    expect(threads.markRead).toHaveBeenCalledTimes(2)
  })

  it('opens a notification about no item on its repository’s page, and every title as text', async () => {
    const threads = state(
      githubThreads({
        status: { count: 3, unread: 3 },
        newest: [
          githubThread({ id: 5, kind: '', number: 0, subjectType: 'Release', title: 'v1.4.3', reason: 'subscribed' }),
          githubThread({
            id: 7,
            kind: '',
            number: 0,
            subjectType: 'CheckSuite',
            title: 'CI workflow run failed for master branch',
            reason: 'ci_activity',
          }),
          githubThread({ id: 6, title: '<img src=x onerror=alert(1)> Add the cache' }),
        ],
      }),
    )
    renderMenu(threads)

    const panel = await open()
    const release = panel.getByRole('button', { name: line('v1.4.3') })

    expect(release.closest('li')).toHaveTextContent('acme-org/example-repo · Release')
    expect(release.closest('li')).toHaveTextContent('Watching')

    await userEvent.click(release)
    expect(platform.openExternal).toHaveBeenLastCalledWith('https://github.com/acme-org/example-repo/releases')
    expect(threads.markRead).toHaveBeenLastCalledWith([5])

    await userEvent.click(panel.getByRole('button', { name: line('CI workflow run failed') }))
    expect(platform.openExternal).toHaveBeenLastCalledWith('https://github.com/acme-org/example-repo/actions')

    expect(panel.getByRole('button', { name: line('<img src=x onerror=alert(1)> Add the cache') })).toBeInTheDocument()
    expect(document.querySelector('img')).toBeNull()
  })

  it('marks a line done, all its notifications, from its Done', async () => {
    const threads = state(
      githubThreads({
        status: { count: 2, unread: 2 },
        newest: [githubThread({ id: 1 }), githubThread({ id: 3, reason: 'mention' })],
      }),
    )
    renderMenu(threads)

    const panel = await open()

    await userEvent.click(panel.getByRole('button', { name: 'Done: Add the widget cache' }))

    expect(threads.markDone).toHaveBeenCalledExactlyOnceWith([1, 3])
    expect(threads.markRead).not.toHaveBeenCalled()
    expect(platform.openExternal).not.toHaveBeenCalled()
  })

  it('shows a line on its way: dimmed, its Done turning while it goes done', async () => {
    renderMenu(
      state(
        githubThreads({
          status: { count: 2, unread: 2 },
          newest: [githubThread({ id: 1 }), githubThread({ id: 2, number: 9, title: 'Fix the parser' })],
        }),
        { finishing: new Set([1]), reading: new Set([2]) },
      ),
    )

    const panel = await open()
    const lines = within(panel.getByRole('list', { name: 'In your GitHub inbox' })).getAllByRole('listitem')
    const done = panel.getByRole('button', { name: 'Marking done: Add the widget cache' })

    expect(lines[0]).toHaveAttribute('aria-busy', 'true')
    expect(done).toBeDisabled()
    expect(done.querySelector('.motion-safe\\:animate-spin')).not.toBeNull()
    expect(panel.getByRole('button', { name: line('Add the widget cache') })).toBeDisabled()

    expect(lines[1]).toHaveAttribute('aria-busy', 'true')
    expect(panel.getByRole('button', { name: 'Done: Fix the parser' })).toBeDisabled()
  })

  it('says why a mark failed, until it is dismissed', async () => {
    const threads = state(githubThreads({ status: { count: 1, unread: 1 }, newest: [githubThread()] }), {
      markError: 'GitHub asked for a pause before the next change. Try again in a minute.',
    })
    renderMenu(threads)

    const panel = await open()

    expect(panel.getByRole('alert')).toHaveTextContent('GitHub asked for a pause before the next change.')

    await userEvent.click(panel.getByRole('button', { name: 'Dismiss' }))
    expect(threads.dismissMarkError).toHaveBeenCalledOnce()
  })

  it('checks GitHub now from its header, turning while it checks', async () => {
    const threads = state(githubThreads({ status: { count: 4 } }))
    const { rerender } = renderMenu(threads)

    await userEvent.click((await open()).getByRole('button', { name: 'Check GitHub now' }))
    expect(threads.checkNow).toHaveBeenCalledOnce()

    rerender(menu({ ...threads, checking: true }))

    const panel = within(screen.getByRole('dialog', { name: 'GitHub notifications' }))
    const checking = panel.getByRole('button', { name: 'Checking GitHub' })

    expect(checking).toBeDisabled()
    expect(checking.querySelector('svg')).toHaveClass('motion-safe:animate-spin')
    expect(panel.getByText(/· checking…$/)).toBeInTheDocument()
  })

  it('says when the GitHub inbox is empty', async () => {
    renderMenu(state(githubThreads()))

    const panel = await open()

    expect(panel.getByText('Your GitHub inbox is empty')).toBeInTheDocument()
    expect(panel.queryByRole('list')).not.toBeInTheDocument()
  })

  it('turns automatic clearing on, then checks GitHub', async () => {
    const threads = state(githubThreads({ status: { count: 4 } }))
    renderMenu(threads, false)

    const panel = await open()
    await userEvent.click(panel.getByRole('button', { name: 'Turn on automatic clearing' }))

    await waitFor(() => {
      expect(threads.checkNow).toHaveBeenCalledOnce()
    })
    expect(platform.setGitHubNotificationSwitch).toHaveBeenCalledExactlyOnceWith('auto', true)
    expect(onSettingsSaved).toHaveBeenCalledExactlyOnceWith(rulesOf({ auto: true }))
    expect(platform.setGitHubNotificationSwitch.mock.invocationCallOrder[0]).toBeLessThan(
      vi.mocked(threads.checkNow).mock.invocationCallOrder[0] ?? 0,
    )
  })

  it('says why automatic clearing could not be turned on, and checks nothing', async () => {
    platform.setGitHubNotificationSwitch.mockRejectedValueOnce(new Error('database is locked'))
    const threads = state(githubThreads())
    renderMenu(threads, false)

    const panel = await open()
    await userEvent.click(panel.getByRole('button', { name: 'Turn on automatic clearing' }))

    expect(await panel.findByRole('alert')).toHaveTextContent(
      'Could not turn on automatic clearing: database is locked',
    )
    expect(threads.checkNow).not.toHaveBeenCalled()
    expect(onSettingsSaved).not.toHaveBeenCalled()
  })

  it.each([
    ['on', true],
    ['loading', null],
  ] as const)('offers no automatic clearing while it is %s', async (_, auto) => {
    renderMenu(state(githubThreads()), auto)

    const panel = await open()

    expect(panel.queryByRole('button', { name: 'Turn on automatic clearing' })).not.toBeInTheDocument()
  })

  it('opens the GitHub inbox and the settings from its footer', async () => {
    renderMenu(state(githubThreads()))

    await userEvent.click((await open()).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith('https://github.com/notifications')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await userEvent.click((await open()).getByRole('button', { name: 'Settings' }))
    expect(onSettings).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'View all' })).not.toBeInTheDocument()
  })

  it('opens the Notifications page from its footer', async () => {
    const onViewAll = vi.fn()
    renderAt(
      <GitHubThreadsMenu
        threads={state(githubThreads())}
        settings={settings()}
        onSettings={onSettings}
        onSettingsSaved={onSettingsSaved}
        onViewAll={onViewAll}
      />,
    )

    await userEvent.click((await open()).getByRole('button', { name: 'View all' }))

    expect(onViewAll).toHaveBeenCalledOnce()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(calledPlatform()).toEqual([])
  })

  it('shows a check under way, and says why the last one failed', async () => {
    const threads = state(
      githubThreads({ status: { access: 'refused', lastError: 'Your GitHub token can’t read notifications.' } }),
      { checking: true, checkError: 'database is locked' },
    )
    renderMenu(threads)

    const panel = await open()

    expect(panel.getByRole('button', { name: 'Checking GitHub' })).toBeDisabled()
    expect(panel.getByRole('alert')).toHaveTextContent('Could not check GitHub: database is locked')

    // Clicking the button again closes the panel, reading nothing more.
    await userEvent.click(button())
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(threads.reload).toHaveBeenCalledOnce()
  })

  it('says why the last check failed, and checks again', async () => {
    const threads = state(githubThreads({ status: { count: 4, lastError: 'GitHub didn’t answer in time.' } }))
    renderMenu(threads)

    const panel = await open()

    expect(panel.getByText('GitHub didn’t answer in time.')).toBeInTheDocument()
    await userEvent.click(panel.getByRole('button', { name: 'Check GitHub now' }))
    expect(threads.checkNow).toHaveBeenCalledOnce()
  })

  it('says how a bulk mark that runs is going, at the top, from any page', async () => {
    const { unmount } = renderMenu(state(githubThreads({ status: { count: 4 }, bulkDone: bulkRunning() })))

    let panel = await open()

    expect(panel.getByRole('status')).toHaveTextContent('Marking done on GitHub: 412 of 1,180 · about 19 minutes left')
    unmount()

    // One that ended says so on the Notifications page alone.
    renderMenu(state(githubThreads({ status: { count: 4 }, bulkDone: bulkRunning({ running: false }) })))
    panel = await open()

    expect(panel.queryByRole('status')).not.toBeInTheDocument()
    expect(panel.queryByText(/Marked 412 done/)).not.toBeInTheDocument()
  })
})

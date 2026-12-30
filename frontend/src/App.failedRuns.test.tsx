import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  agentSession,
  details,
  failedRunThread,
  githubThreadList,
  githubThreads,
  item,
  list,
  prompt,
  prompts,
  sessionsSnapshot,
  snapshot,
} from './test/fixtures'
import { platform, renderApp } from './test/platform'

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// pull is a pull request of the inbox on the branch fix/pool, and the runs the notifications
// of CI failing on main, on no pull request's branch, and on fix/pool.
const pull = item({ id: 9, kind: 'pr', number: 14, title: 'Add the pool', branch: 'fix/pool', details: details() })
const onMain = failedRunThread()
const onPull = failedRunThread('fix/pool', { id: 2002 })

beforeEach(() => {
  const status = { count: 2, unread: 2 }

  platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([pull]) }))
  platform.githubThreadsSnapshot.mockResolvedValue(githubThreads({ newest: [onMain, onPull], status }))
  platform.githubThreadsList.mockResolvedValue(githubThreadList({ threads: [onMain, onPull], status }))
  platform.listPrompts.mockResolvedValue([
    ...prompts(),
    prompt({ id: 41, nickname: 'Fix failed run', appliesTo: 'repo', starterKey: 'fix-failed-run', failedRun: true }),
  ])
})

// openPanel opens the toolbar's GitHub notifications, whose lines are the newest.
async function openPanel() {
  await userEvent.click(await screen.findByRole('button', { name: /^GitHub notifications, / }))

  return within(screen.getByRole('dialog', { name: 'GitHub notifications' }))
}

// dialog is the dialog that fixes a failed run, once it has loaded.
async function dialog() {
  return within(await screen.findByRole('dialog', { name: 'Fix a failed run' }))
}

describe('App’s failed workflow runs', () => {
  it('fixes a run from the toolbar’s panel, asking GitHub nothing before', async () => {
    await renderApp()

    const panel = await openPanel()

    expect(platform.findFailedRun).not.toHaveBeenCalled()
    await userEvent.click(await panel.findByRole('button', { name: `Fix: ${onMain.title}` }))
    expect(screen.queryByRole('dialog', { name: 'GitHub notifications' })).not.toBeInTheDocument()

    const start = await (await dialog()).findByRole('button', { name: 'Fix in Claude' })

    await waitFor(() => {
      expect(start).toBeEnabled()
    })
    await userEvent.click(start)
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ promptId: 41, run: 'acme-org/example-repo/4' }),
    )
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Fix a failed run' })).not.toBeInTheDocument()
    })
  })

  it('names a run’s pull request on the page, and fixes it there', async () => {
    await renderApp()
    await userEvent.click((await openPanel()).getByRole('button', { name: 'View all' }))

    const page = within(await screen.findByRole('tabpanel', { name: /GitHub/ }))

    expect(await page.findByTitle('Pull request #14: Add the pool')).toBeInTheDocument()
    await userEvent.click(await page.findByRole('button', { name: `Fix: ${onPull.title}` }))

    const fix = await dialog()

    await userEvent.click(await fix.findByRole('button', { name: 'Fix checks on #14' }))
    expect(await screen.findByRole('dialog', { name: 'Launch options' })).toHaveTextContent('acme-org/example-repo#14')
  })

  it('opens the Prompts page from the dialog', async () => {
    await renderApp()

    const panel = await openPanel()

    await userEvent.click(await panel.findByRole('button', { name: `Fix: ${onMain.title}` }))
    await userEvent.click(await (await dialog()).findByRole('button', { name: 'Manage' }))

    expect(await screen.findByRole('region', { name: 'Prompt editor' })).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Fix a failed run' })).not.toBeInTheDocument()
  })

  it('brings the session fixing a run forward, saying why when it can’t', async () => {
    const session = agentSession({
      itemId: 0,
      kind: '',
      number: 0,
      title: 'CI failed on main',
      worktree: 'run-ci-main-20260615',
      launchedAt: '2026-06-15T11:50:00Z',
      state: 'working',
    })

    platform.listSessions.mockResolvedValue(sessionsSnapshot([session]))
    platform.focusSession.mockRejectedValue(new Error('That tab is closed.'))
    await renderApp()

    const panel = await openPanel()

    await userEvent.click(await panel.findByRole('button', { name: `Show the session fixing it: ${onMain.title}` }))
    expect(platform.focusSession).toHaveBeenCalledExactlyOnceWith(session.id)
    expect(await screen.findByText('That tab is closed.')).toBeInTheDocument()
  })
})

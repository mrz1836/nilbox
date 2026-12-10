import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import type { AgentSession } from './platform'
import { FIXED_NOW, isoAgo } from './test/clock'
import { agentSession, item, list, sessionsSnapshot, snapshot } from './test/fixtures'
import { endedTogetherPlatform as ended, platform, renderApp, send } from './test/platform'

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// The sessions panel and the dialog load apart from the first paint; they are imported once
// before the tests, so no test pays their cold import inside a findBy's wait.
beforeAll(async () => {
  const { preloadDialogs } = await import('./components/launchDialogs')

  await Promise.all([preloadDialogs(), import('./components/EndedTogether')])
})

beforeEach(() => {
  platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([item({ id: 1, kind: 'pr' })]) }))
})

// endedAt is a Claude session on example-repo #number that ended m minutes ago.
function endedAt(id: string, number: number, m: number): AgentSession {
  return agentSession({
    id,
    agentSessionId: id,
    itemId: number,
    number,
    state: 'ended',
    endedAt: isoAgo({ m }),
    canFocus: false,
    canResume: true,
  })
}

// dialog is the dialog that resumes the sessions that ended together.
function dialog() {
  return screen.findByRole('dialog', { name: 'Resume sessions that ended together' })
}

describe('App’s dialog of the sessions that ended together', () => {
  it('opens on the menu bar’s ask, even one sent as the window paints, and resumes nothing itself', async () => {
    ended.endedTogether.mockResolvedValue([endedAt('a', 1, 5), endedAt('b', 2, 6)])

    await renderApp()
    send('sessions:endedTogether')

    expect(await within(await dialog()).findByText('example-repo #1')).toBeInTheDocument()
    expect(ended.resumeMany).not.toHaveBeenCalled()

    await userEvent.click(within(await dialog()).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog', { name: /ended together/ })).not.toBeInTheDocument()
  })

  it('lets the menu bar’s ask go while the first-run setup holds the window', async () => {
    platform.getSetup.mockResolvedValue({ done: false, step: 'welcome' })

    await renderApp()
    await screen.findByRole('dialog', { name: /Welcome/ })

    send('sessions:endedTogether')
    await act(async () => {
      await vi.dynamicImportSettled()
    })

    expect(screen.queryByRole('dialog', { name: /ended together/ })).not.toBeInTheDocument()
    expect(ended.endedTogether).not.toHaveBeenCalled()
  })

  it('opens from a card’s sessions panel, whose line says when they ended', async () => {
    ended.endedTogether.mockResolvedValue([endedAt('a', 1, 5), endedAt('b', 2, 6)])
    platform.listSessions.mockResolvedValue(
      sessionsSnapshot([agentSession({ state: 'working', stateAt: FIXED_NOW.toISOString() })]),
    )

    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: /Claude session: working/ }))

    const panel = await screen.findByRole('dialog', { name: 'Agent sessions' })

    expect(await within(panel).findByText(/2 sessions ended together/)).toBeInTheDocument()
    await userEvent.click(within(panel).getByRole('button', { name: 'Resume…' }))

    expect(await within(await dialog()).findByText('example-repo #2')).toBeInTheDocument()
    expect(ended.resumeMany).not.toHaveBeenCalled()
  })
})

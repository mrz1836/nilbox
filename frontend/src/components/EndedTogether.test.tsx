import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { AgentSession, ResumeOutcome } from '../platform'
import { deferred } from '../test/async'
import { isoAgo, renderAt } from '../test/clock'
import { agentSession, agents, sessionsSnapshot } from '../test/fixtures'
import { endedTogetherPlatform as ended, platform, send } from '../test/platform'
import EndedTogether from './EndedTogether'
import { SessionPanel } from './SessionPanel'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// endedAt is a Claude session on example-repo's pull request number, in its own worktree, that
// ran in Pane and ended m minutes ago, ready to resume.
function endedAt(id: string, number: number, m: number): AgentSession {
  return agentSession({
    id,
    agentSessionId: id,
    itemId: number,
    number,
    url: `https://github.com/acme-org/example-repo/pull/${String(number)}`,
    worktree: `pr-${String(number)}`,
    terminal: 'pane',
    state: 'ended',
    endedAt: isoAgo({ m }),
    canFocus: false,
    canResume: true,
  })
}

// burst is three sessions that ended together, the last to end first, as Go lists them.
function burst(): AgentSession[] {
  return [endedAt('a', 7, 5), endedAt('b', 8, 6), { ...endedAt('c', 9, 6), prompt: '', agent: 'codex' }]
}

// outcome is how the session id came out.
function outcome(sessionId: string, state: ResumeOutcome['state'], message = ''): ResumeOutcome {
  return { sessionId, state, message, newSessionId: state === 'resumed' ? `${sessionId}-again` : '' }
}

// mountHost renders the window's home of the dialog, as App keeps it, and returns its
// onReveal.
function mountHost(held = false) {
  const onReveal = vi.fn<(itemId: number, url: string) => void>()

  renderAt(<EndedTogether held={held} onReveal={onReveal} />)

  return onReveal
}

// openDialog opens the dialog as the menu bar's line does, and returns it once it lists them.
async function openDialog(): Promise<HTMLElement> {
  send('sessions:endedTogether')

  const dialog = await screen.findByRole('dialog', { name: 'Resume sessions that ended together' })
  await within(dialog).findByText('example-repo #7')

  return dialog
}

describe('the sessions panel’s line of sessions that ended together', () => {
  it('shows with a burst and not without, read again as the sessions change', async () => {
    renderAt(<SessionPanel sessions={[]} agents={agents()} />)

    await waitFor(() => {
      expect(ended.endedTogether).toHaveBeenCalledTimes(1)
    })
    expect(screen.queryByText(/ended together/)).not.toBeInTheDocument()

    ended.endedTogether.mockResolvedValue(burst())
    send('sessions:updated')

    expect(await screen.findByText(/3 sessions ended together/)).toHaveTextContent(
      '3 sessions ended together 5m ago · Resume…',
    )

    ended.endedTogether.mockResolvedValue([])
    send('sessions:updated')

    await waitFor(() => {
      expect(screen.queryByText(/ended together/)).not.toBeInTheDocument()
    })
  })

  it('dismisses them with ×, by the newest end it showed', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())

    renderAt(<SessionPanel sessions={[]} agents={agents()} />)
    await user.click(await screen.findByRole('button', { name: 'Dismiss' }))

    expect(ended.dismissEndedTogether).toHaveBeenCalledExactlyOnceWith(isoAgo({ m: 5 }))
    expect(ended.resumeMany).not.toHaveBeenCalled()

    // The app tells the window once it has set them aside.
    ended.endedTogether.mockResolvedValue([])
    send('sessions:updated')

    await waitFor(() => {
      expect(screen.queryByText(/ended together/)).not.toBeInTheDocument()
    })
  })

  it('says why it couldn’t dismiss them', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())
    ended.dismissEndedTogether.mockRejectedValue(new Error('Something went wrong.'))

    renderAt(<SessionPanel sessions={[]} agents={agents()} />)
    await user.click(await screen.findByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong.')
  })

  it('opens the window’s dialog with Resume…, resuming nothing itself', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())

    mountHost()
    renderAt(<SessionPanel sessions={[]} agents={agents()} />)

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(await screen.findByRole('button', { name: 'Resume…' }))

    expect(await screen.findByRole('dialog', { name: 'Resume sessions that ended together' })).toBeInTheDocument()
    expect(ended.resumeMany).not.toHaveBeenCalled()
  })
})

describe('the dialog that resumes the sessions that ended together', () => {
  it('opens on the menu bar’s ask, and resumes nothing until its own click', async () => {
    ended.endedTogether.mockResolvedValue(burst())
    mountHost()

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await openDialog()
    expect(ended.resumeMany).not.toHaveBeenCalled()
  })

  it('lets the menu bar’s ask go while the first-run setup holds the window', async () => {
    ended.endedTogether.mockResolvedValue(burst())
    mountHost(true)

    send('sessions:endedTogether')
    await Promise.resolve()

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('lists each session ticked, and resumes the ones still ticked in one call', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())
    mountHost()

    const dialog = await openDialog()
    const boxes = within(dialog).getAllByRole('checkbox')

    expect(boxes).toHaveLength(3)
    for (const box of boxes) {
      expect(box).toBeChecked()
    }

    expect(dialog).toHaveTextContent('3 sessions ended together 5m ago.')
    expect(within(dialog).getByText('example-repo #8')).toBeInTheDocument()
    expect(within(dialog).getAllByText('Claude · Review · in Pane')).toHaveLength(2)
    expect(within(dialog).getByText('Codex · resumed · in Pane')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('checkbox', { name: /example-repo #8/ }))
    expect(within(dialog).getByRole('checkbox', { name: /example-repo #8/ })).not.toBeChecked()

    await user.click(within(dialog).getByRole('button', { name: 'Resume 2' }))

    expect(ended.resumeMany).toHaveBeenCalledExactlyOnceWith(['a', 'c'])
  })

  it('resumes nothing with every box unticked', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst().slice(0, 2))
    mountHost()

    const dialog = await openDialog()

    for (const box of within(dialog).getAllByRole('checkbox')) {
      await user.click(box)
    }

    expect(within(dialog).getByRole('button', { name: 'Resume 0' })).toBeDisabled()
  })

  it('shows how each came out, and links one that needs the user to its card', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())
    ended.resumeMany.mockResolvedValue([
      outcome(
        'a',
        'resumed',
        'Pane didn’t confirm the new tab. It may still open; if no tab appears in Pane, launch again.',
      ),
      outcome(
        'b',
        'needsYou',
        'A session is already running in pr-8. Resume this one from its card to start it beside that one, or go to it.',
      ),
      outcome('c', 'failed', 'The session’s folder, ~/projects/x, is gone, so it can’t be resumed.'),
    ])
    const onReveal = mountHost()

    const dialog = await openDialog()
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))

    const [a, b, c] = await within(dialog).findAllByRole('listitem')

    expect(a).toHaveTextContent('Resumed')
    expect(a).toHaveTextContent('Pane didn’t confirm the new tab.')
    expect(b).toHaveTextContent('Needs you')
    expect(b).toHaveTextContent('A session is already running in pr-8.')
    expect(c).toHaveTextContent('Not resumed')
    expect(c).toHaveTextContent('is gone, so it can’t be resumed.')
    expect(within(a ?? dialog).queryByRole('button', { name: 'Open its card' })).not.toBeInTheDocument()
    expect(within(c ?? dialog).queryByRole('button', { name: 'Open its card' })).not.toBeInTheDocument()
    expect(within(dialog).getAllByRole('checkbox')[0]).toBeDisabled()

    await user.click(within(b ?? dialog).getByRole('button', { name: 'Open its card' }))

    expect(onReveal).toHaveBeenCalledExactlyOnceWith(8, 'https://github.com/acme-org/example-repo/pull/8')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('closes with Done once each came out', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())
    mountHost()

    const dialog = await openDialog()
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))
    await user.click(await within(dialog).findByRole('button', { name: 'Done' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('stays usable while they resume: it marks each resumed, and Stop stops the rest and closes', async () => {
    const user = userEvent.setup()
    const call = deferred<ResumeOutcome[]>()
    const stopped = vi.fn()
    ended.endedTogether.mockResolvedValue(burst())
    ended.resumeMany.mockReturnValue(Object.assign(call.promise, { cancel: stopped }))
    mountHost()

    const dialog = await openDialog()
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))

    expect(within(dialog).getByRole('button', { name: 'Resuming…' })).toBeDisabled()
    expect(within(dialog).getByRole('status')).toHaveTextContent('Resuming them one at a time.')
    for (const box of within(dialog).getAllByRole('checkbox')) {
      expect(box).toBeDisabled()
    }

    // The app records the first as resumed: a session carries its conversation on again.
    platform.listSessions.mockResolvedValue(sessionsSnapshot([{ ...endedAt('a', 7, 5), carriedBy: 'a-again' }]))
    send('sessions:updated')

    const [a, b] = within(dialog).getAllByRole('listitem')
    await within(a ?? dialog).findByText('Resumed')
    expect(within(b ?? dialog).queryByText('Resumed')).not.toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Stop' }))

    expect(stopped).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('stops the rest on Escape too', async () => {
    const user = userEvent.setup()
    const call = deferred<ResumeOutcome[]>()
    const stopped = vi.fn()
    ended.endedTogether.mockResolvedValue(burst())
    ended.resumeMany.mockReturnValue(Object.assign(call.promise, { cancel: stopped }))
    mountHost()

    const dialog = await openDialog()
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))
    await user.keyboard('{Escape}')

    expect(stopped).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('says why they couldn’t be resumed, and lets the user try again', async () => {
    const user = userEvent.setup()
    ended.endedTogether.mockResolvedValue(burst())
    ended.resumeMany.mockRejectedValueOnce(new Error('Sessions are not followed.'))
    mountHost()

    const dialog = await openDialog()
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Sessions are not followed.')
    await user.click(within(dialog).getByRole('button', { name: 'Resume 3' }))

    expect(ended.resumeMany).toHaveBeenCalledTimes(2)
  })

  it('says when none ended together any more', async () => {
    mountHost()
    send('sessions:endedTogether')

    const dialog = await screen.findByRole('dialog', { name: 'Resume sessions that ended together' })

    expect(await within(dialog).findByText('No sessions ended together now.')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Resume 0' })).toBeDisabled()
  })
})

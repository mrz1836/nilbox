import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { renderAt } from '../../test/clock'
import { advisory } from '../../test/fixtures'
import { platform } from '../../test/platform'
import type { Advisory } from '../../platform'
import { AdvisoryPanel } from './AdvisoryPanel'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const { fork, ghsa, url } = advisory()

// show renders the panel once read has answered both reads.
async function show(read: Advisory = advisory(), confirmPosts = true) {
  platform.openAdvisory.mockResolvedValue(read)
  platform.refreshAdvisory.mockResolvedValue(read)
  platform.readAdvisoryAgain.mockResolvedValue(read)
  renderAt(<AdvisoryPanel fork={fork} ghsa={ghsa} url={url} confirmPosts={confirmPosts} />)
  await act(() => Promise.resolve())

  return screen.getByRole('region', { name: 'Security advisory' })
}

describe('AdvisoryPanel', () => {
  it('says what the advisory is, where it stands, and the step to do now', async () => {
    const panel = await show()

    expect(panel).toHaveTextContent('High')
    expect(panel).toHaveTextContent('Report, not accepted')
    expect(panel).toHaveTextContent('A short read panics')
    expect(within(panel).getByRole('list', { name: 'Affected packages' })).toHaveTextContent(
      'example.com/acme/widget <= 1.2.0 · no fixed version yet',
    )

    const steps = within(within(panel).getByRole('list', { name: 'Steps' })).getAllByRole('listitem')

    expect(steps).toHaveLength(6)
    expect(steps[0]).toHaveAttribute('aria-current', 'step')
    expect(steps[0]).toHaveTextContent('Accept the reportIt becomes a draft.')
    expect(steps[1]).not.toHaveTextContent('Run the checks.')
    expect(platform.refreshAdvisory).toHaveBeenCalledExactlyOnceWith(fork)
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()
  })

  it('accepts the report only once the user confirms it, pinned to what they saw', async () => {
    platform.actOnAdvisory.mockResolvedValue({
      message: 'Accepted it as a draft',
      advisory: advisory({ state: 'draft', offers: [], next: 'review' }),
    })
    await show()

    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft…' }))
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()

    const dialog = within(screen.getByRole('dialog', { name: `Accept ${ghsa}?` }))
    await userEvent.click(dialog.getByRole('button', { name: 'Accept as draft' }))

    expect(platform.actOnAdvisory).toHaveBeenCalledExactlyOnceWith({
      fork,
      action: 'accept',
      body: '',
      updatedAt: '2026-06-14T09:00:00Z',
    })
    expect(await screen.findByRole('status')).toHaveTextContent('Accepted it as a draft')
    expect(screen.getByText('Draft, private')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Accept as draft…' })).not.toBeInTheDocument()
  })

  it('sends nothing when the user cancels, and says why when GitHub refuses', async () => {
    platform.actOnAdvisory.mockRejectedValue(new Error('It changed since you opened it.'))
    await show()

    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft…' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft…' }))
    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('It changed since you opened it.')
    expect(screen.getByText('Report, not accepted')).toBeInTheDocument()
  })

  it('shows a comment exactly as it goes before posting it', async () => {
    await show()

    await userEvent.click(screen.getByRole('button', { name: 'Comment…' }))
    expect(screen.getByRole('button', { name: 'Comment' })).toBeDisabled()

    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on the advisory' }), 'Thanks, looking')
    await userEvent.click(screen.getByRole('button', { name: 'Comment' }))

    const dialog = within(screen.getByRole('dialog', { name: `Comment on ${ghsa}?` }))
    expect(dialog.getByRole('group', { name: 'What is posted' })).toHaveTextContent('Thanks, looking')
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()

    await userEvent.click(dialog.getByRole('button', { name: 'Comment' }))
    expect(platform.actOnAdvisory).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ action: 'comment', body: 'Thanks, looking' }),
    )
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('keeps the text of a comment that failed, and asks nothing with confirming off', async () => {
    platform.actOnAdvisory.mockRejectedValue(new Error('GitHub is limiting your account.'))
    await show(advisory(), false)

    await userEvent.click(screen.getByRole('button', { name: 'Comment…' }))
    await userEvent.type(screen.getByRole('textbox'), 'Thanks')
    await userEvent.click(screen.getByRole('button', { name: 'Comment' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(await screen.findByRole('alert')).toHaveTextContent('GitHub is limiting your account.')
    expect(screen.getByRole('textbox')).toHaveValue('Thanks')
  })

  it('opens the page to merge, cautions what goes with it, and reads again on the way back', async () => {
    const steps = advisory().steps.map((s) =>
      s.id === 'merge_on_github'
        ? { ...s, state: 'now' as const, caution: 'GitHub merges all 2 open pull requests together.' }
        : s,
    )

    await show(advisory({ state: 'draft', next: 'merge_on_github', steps }))
    expect(screen.getByText('GitHub merges all 2 open pull requests together.')).toBeInTheDocument()

    act(() => {
      window.dispatchEvent(new Event('focus'))
    })
    expect(platform.readAdvisoryAgain, 'coming back from anywhere else reads nothing').not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Merge on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(url)

    act(() => {
      window.dispatchEvent(new Event('focus'))
    })
    act(() => {
      window.dispatchEvent(new Event('focus'))
    })
    expect(platform.readAdvisoryAgain).toHaveBeenCalledExactlyOnceWith(fork)
    await act(() => Promise.resolve())
  })

  it('only links to GitHub when it doesn’t show the advisory', async () => {
    const panel = await show(
      advisory({
        known: false,
        problem: 'GitHub doesn’t show you this one.',
        steps: [],
        offers: [],
        packages: [],
        next: '',
      }),
    )

    expect(panel).toHaveTextContent('GitHub doesn’t show you this one.')
    expect(within(panel).queryByRole('list')).not.toBeInTheDocument()
    expect(within(panel).getByRole('button', { name: `Open ${ghsa} on GitHub` })).toBeInTheDocument()
    expect(within(panel).queryByRole('button', { name: /Accept|Comment/ })).not.toBeInTheDocument()
  })

  it('folds the comments under their count', async () => {
    await show(
      advisory({
        comments: [{ id: 7, author: 'octo-other', body: 'The fix is **pushed**', url: '', at: '2026-06-15T09:00:00Z' }],
      }),
    )

    expect(screen.getByText('1 comment on the advisory')).toBeInTheDocument()
    expect(screen.getByText('pushed').tagName).toBe('STRONG')
  })
})

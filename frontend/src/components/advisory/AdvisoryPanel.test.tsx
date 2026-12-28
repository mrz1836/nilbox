import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { deferred } from '../../test/async'
import { renderAt } from '../../test/clock'
import { advisory, forkClone } from '../../test/fixtures'
import { platform, send } from '../../test/platform'
import type { Advisory, AdvisoryResult } from '../../platform'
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
      packages: [],
      understood: false,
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

  // finishing is the advisory as a draft whose fix merged and is out in v1.2.1, at step next.
  const finishing = (next: 'versions' | 'publish', overrides: Partial<Advisory> = {}) =>
    advisory({
      state: 'draft',
      next,
      release: { tag: 'v1.2.1', url: '', at: '2026-06-15T10:00:00Z' },
      suggested: [{ ecosystem: 'go', name: 'example.com/acme/widget', range: '< 1.2.1', patched: '1.2.1' }],
      offers: [
        { action: 'versions', label: 'Set the versions', enabled: true, reason: '' },
        { action: 'publish', label: 'Publish', enabled: next === 'publish', reason: '' },
      ],
      ...overrides,
    })

  it('fills the versions in from the release, and sends them as the user left them', async () => {
    platform.actOnAdvisory.mockResolvedValue({ message: 'Set the versions', advisory: finishing('publish') })
    await show(finishing('versions'))
    expect(screen.queryByRole('button', { name: 'Publish…' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Set versions…' }))

    const form = within(screen.getByRole('form', { name: 'Versions' }))
    expect(screen.getByText(/^Filled in from v1\.2\.1/)).toBeInTheDocument()
    expect(form.getByRole('textbox', { name: 'Affected' })).toHaveValue('< 1.2.1')
    expect(form.getByRole('textbox', { name: 'Fixed in' })).toHaveValue('1.2.1')

    await userEvent.clear(form.getByRole('textbox', { name: 'Affected' }))
    expect(form.getByRole('button', { name: 'Set versions' })).toBeDisabled()
    await userEvent.type(form.getByRole('textbox', { name: 'Affected' }), '>= 1.0.0, < 1.2.1')
    await userEvent.click(form.getByRole('button', { name: 'Set versions' }))

    expect(platform.actOnAdvisory).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        action: 'versions',
        packages: [{ ecosystem: 'go', name: 'example.com/acme/widget', range: '>= 1.0.0, < 1.2.1', patched: '1.2.1' }],
        understood: false,
      }),
    )
    expect(screen.queryByRole('form')).not.toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Publish…' })).toBeInTheDocument()
  })

  it('keeps the versions typed when GitHub refuses them', async () => {
    platform.actOnAdvisory.mockRejectedValue(new Error('1.2.1 is in the affected range.'))
    await show(finishing('versions'))

    await userEvent.click(screen.getByRole('button', { name: 'Set versions…' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Fixed in' }), '0')
    await userEvent.click(screen.getByRole('button', { name: 'Set versions' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('1.2.1 is in the affected range.')
    expect(screen.getByRole('textbox', { name: 'Fixed in' })).toHaveValue('1.2.10')
  })

  it('shows all that becomes public, and publishes only once the user ticks that it can’t be undone', async () => {
    platform.actOnAdvisory.mockResolvedValue({
      message: 'Published it',
      advisory: finishing('publish', { state: 'published', next: '', offers: [] }),
    })
    await show(
      finishing('publish', {
        packages: [{ ecosystem: 'go', name: 'example.com/acme/widget', range: '< 1.2.1', patched: '1.2.1' }],
      }),
      // Asked even with Confirm before posting off.
      false,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Publish…' }))

    const dialog = within(screen.getByRole('dialog', { name: `Publish ${ghsa}?` }))
    const shown = dialog.getByRole('region', { name: 'What becomes public' })

    expect(shown).toHaveTextContent('A short read panics')
    expect(shown).toHaveTextContent('A crafted read of one byte panics.')
    expect(shown).toHaveTextContent('example.com/acme/widget < 1.2.1, fixed in 1.2.1')
    expect(dialog.getByText(fork)).toBeInTheDocument()

    const publish = dialog.getByRole('button', { name: 'Publish' })

    expect(publish).toBeDisabled()
    await userEvent.click(publish)
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()

    await userEvent.click(dialog.getByRole('checkbox', { name: /can’t be undone/ }))
    await userEvent.click(publish)

    expect(platform.actOnAdvisory).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ action: 'publish', understood: true, updatedAt: '2026-06-14T09:00:00Z' }),
    )
    expect(await screen.findByText('Published')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Publish…' })).not.toBeInTheDocument()
  })

  it('says it is publishing until GitHub answers, and lets nothing else happen meanwhile', async () => {
    const answer = deferred<AdvisoryResult>()
    platform.actOnAdvisory.mockReturnValue(answer.promise)
    await show(finishing('publish'))

    await userEvent.click(screen.getByRole('button', { name: 'Publish…' }))
    await userEvent.click(screen.getByRole('checkbox', { name: /can’t be undone/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }))

    const dialog = within(screen.getByRole('dialog', { name: `Publish ${ghsa}?` }))
    const button = dialog.getByRole('button', { name: 'Publishing…' })
    expect(button).toBeDisabled()
    expect(button).toHaveAttribute('aria-busy', 'true')
    expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled()
    expect(dialog.getByRole('checkbox', { name: /can’t be undone/ })).toBeDisabled()
    expect(dialog.getByRole('status')).toHaveTextContent('This takes a few seconds.')

    await userEvent.keyboard('{Escape}')
    expect(screen.getByRole('dialog', { name: `Publish ${ghsa}?` }), 'Escape stops nothing').toBeInTheDocument()

    await act(async () => {
      answer.resolve({
        message: `Published ${ghsa}`,
        advisory: finishing('publish', { state: 'published', offers: [] }),
      })
      await answer.promise
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(`Published ${ghsa}`)
    expect(platform.actOnAdvisory).toHaveBeenCalledOnce()
  })

  it('closes the dialog and says why when GitHub doesn’t publish it', async () => {
    platform.actOnAdvisory.mockRejectedValue(new Error('It changed since you opened it.'))
    await show(finishing('publish'))

    await userEvent.click(screen.getByRole('button', { name: 'Publish…' }))
    await userEvent.click(screen.getByRole('checkbox', { name: /can’t be undone/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('It changed since you opened it.')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Publish…' })).toBeEnabled()
  })

  it('says it is accepting the report until GitHub answers', async () => {
    platform.actOnAdvisory.mockReturnValue(deferred<AdvisoryResult>().promise)
    await show()

    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft…' }))
    await userEvent.click(screen.getByRole('button', { name: 'Accept as draft' }))

    expect(within(screen.getByRole('dialog')).getByRole('button', { name: 'Accepting…' })).toBeDisabled()
  })

  it('publishes nothing when the user cancels, and asks for the tick afresh', async () => {
    await show(finishing('publish'))

    await userEvent.click(screen.getByRole('button', { name: 'Publish…' }))
    await userEvent.click(screen.getByRole('checkbox', { name: /can’t be undone/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(platform.actOnAdvisory).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Publish…' }))
    expect(screen.getByRole('checkbox', { name: /can’t be undone/ })).not.toBeChecked()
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

  it('folds the whole text, and says what of it is changed on GitHub', async () => {
    const panel = await show(advisory({ state: 'draft' }))
    const fold = within(panel).getByText('Read the whole advisory').closest('details')

    expect(fold).not.toHaveAttribute('open')
    expect(fold).toHaveTextContent('A crafted read of one byte panics.')
    expect(panel).toHaveTextContent(
      'Change its title, text, severity, or credits, or request a CVE, on GitHub. Only its versions are set here.',
    )
  })

  it('offers nothing to change of an advisory that is over, or to read of one with no text', async () => {
    const panel = await show(advisory({ state: 'published', description: ' ', offers: [], next: '' }))

    expect(panel).not.toHaveTextContent('Change its title')
    expect(panel).not.toHaveTextContent('Read the whole advisory')
  })

  it('links to the commits a merge takes, which the advisory’s page leaves out', async () => {
    const pulls = advisory().pulls.map((p) => ({ ...p, url: `https://github.com/${fork}/pull/1` }))
    const merged = pulls.map((p) => ({ ...p, number: 2, url: `https://github.com/${fork}/pull/2`, open: false }))
    await show(advisory({ state: 'draft', next: 'merge_on_github', pulls: [...pulls, ...merged] }))

    expect(screen.getByRole('button', { name: 'Merge on GitHub' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Commits of #2' }), 'one already merged').not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Commits of #1' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(`https://github.com/${fork}/pull/1/commits`)
  })

  it('links to no commits before the merge is next', async () => {
    const pulls = advisory().pulls.map((p) => ({ ...p, url: `https://github.com/${fork}/pull/1` }))
    await show(advisory({ pulls }))

    expect(screen.queryByRole('button', { name: 'Commits of #1' })).not.toBeInTheDocument()
  })

  it('offers to remove the fork’s clone once the advisory is over', async () => {
    platform.foundForkClones.mockResolvedValueOnce([forkClone()]).mockResolvedValue([])
    platform.judgeForkClones.mockResolvedValue([forkClone()])
    await show(advisory({ state: 'published', offers: [], next: '' }))

    await userEvent.click(await screen.findByRole('button', { name: 'Remove its clone…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Move 1 clone to the Trash' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Done' }))

    await vi.waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Remove its clone…' })).not.toBeInTheDocument()
    })
  })

  it('shows what the app learned of it meanwhile, with no request', async () => {
    await show(advisory({ state: 'draft', next: 'release' }))
    const asked = platform.refreshAdvisory.mock.calls.length

    platform.openAdvisory.mockResolvedValue(advisory({ state: 'published', offers: [], next: '' }))
    send('advisories:updated')

    expect(await screen.findByText('Published')).toBeInTheDocument()
    expect(platform.refreshAdvisory).toHaveBeenCalledTimes(asked)
    expect(platform.readAdvisoryAgain).not.toHaveBeenCalled()
  })

  it('offers no clone of another fork', async () => {
    platform.foundForkClones.mockResolvedValue([forkClone({ fork: 'acme-org/another-ghsa-2c3f-4g5h-6j7m' })])
    await show(advisory({ state: 'published', offers: [], next: '' }))

    expect(platform.foundForkClones).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'Remove its clone…' })).not.toBeInTheDocument()
  })

  it('looks for no clone while the advisory is open', async () => {
    await show(advisory({ state: 'draft' }))

    expect(platform.foundForkClones).not.toHaveBeenCalled()
  })
})

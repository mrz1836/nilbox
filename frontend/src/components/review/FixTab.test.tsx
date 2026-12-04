import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { FixPass } from '../../platform'
import { agentSession, fixPass } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { FixBanner } from './FixBanner'
import { FixTab } from './FixTab'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const commentUrl = 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9'

// told is the fixture's pass once the author was told: the comment posted, the checklist in
// the description.
function told(overrides: Partial<FixPass> = {}): FixPass {
  return fixPass({ notice: { state: 'told', commentUrl, inBody: true, problem: '' }, canTell: false, ...overrides })
}

// banner renders the banner over pass, from another tab, and returns it.
function banner(pass: FixPass, working = false) {
  const onNotes = vi.fn<(text: string) => void>()
  const onShow = vi.fn()

  render(<FixBanner pass={pass} working={working} agent="Claude" onNotes={onNotes} onShow={onShow} showing={false} />)

  return { region: within(screen.getByRole('region', { name: 'Fix' })), onNotes, onShow }
}

describe('FixBanner', () => {
  it('says the author hasn’t heard yet, and tells them at a click', async () => {
    const { region } = banner(fixPass())

    expect(region.getByText(/Next: tell the author, who hasn’t heard from you yet/)).toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'Tell the author' }))

    expect(platform.tellFixAuthor).toHaveBeenCalledExactlyOnceWith(fixPass().sessionId)
  })

  it('once told, asks for the review, with the issues left for the author added at a click', async () => {
    const { region, onNotes } = banner(told())

    expect(region.getByText(/Fixed 1 of 3 and pushed\. 1 issue is left for the author/)).toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'View your comment' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(commentUrl)

    await userEvent.click(region.getByRole('button', { name: 'Add them to your review' }))
    expect(onNotes).toHaveBeenCalledExactlyOnceWith('One thing is left for you:\n\n- Rename the API: it breaks callers')
  })

  it('says approve when nothing is left for the author', () => {
    const { region } = banner(
      told({
        items: [{ text: 'Nil map write', done: true, commit: '1a2b3c4', forAuthor: false }],
        fixed: 1,
        total: 1,
        forAuthor: 0,
      }),
    )

    expect(region.getByText('Fixed 1 of 1 and pushed. Next: approve.')).toBeInTheDocument()
    expect(region.queryByRole('button', { name: /Tell the author|Add them/ })).not.toBeInTheDocument()
  })

  it('says the agent is at it while it works, and offers to tell the author it’s under way', () => {
    const { region } = banner(fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0, text: '' }), true)

    expect(region.getByText('Claude is reviewing this pull request, to fix what it finds.')).toBeInTheDocument()
    expect(region.getByRole('button', { name: 'Tell the author' })).toHaveAttribute(
      'title',
      'Comments that you’re reviewing',
    )
  })

  it('offers the checklist alone once the comment is posted, and says what each click does', () => {
    const { region } = banner(fixPass({ notice: { state: 'told', commentUrl, inBody: false, problem: '' } }))

    expect(region.getByText(/Next: add the checklist to the description/)).toBeInTheDocument()
    expect(region.getByRole('button', { name: 'Add the checklist' })).toHaveAttribute(
      'title',
      'Adds the checklist to the end of the description',
    )
  })

  it('says when the fixes aren’t on GitHub yet', () => {
    expect(banner(fixPass({ pushed: false, canTell: false })).region.getByText(/not on GitHub yet/)).toBeInTheDocument()
  })

  it('shows a failed write, with a way to try again', async () => {
    const problem = 'Your account can’t edit the description of acme-org/example-repo#7.'
    const { region } = banner(fixPass({ notice: { state: '', commentUrl: '', inBody: false, problem } }))

    expect(region.getByText(`Couldn’t tell the author: ${problem}`)).toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'Try again' }))
    expect(platform.tellFixAuthor).toHaveBeenCalledOnce()
  })

  it('shows a click GitHub refused', async () => {
    platform.tellFixAuthor.mockRejectedValue(new Error('GitHub could not be reached.'))
    const { region } = banner(fixPass())

    await userEvent.click(region.getByRole('button', { name: 'Tell the author' }))

    expect(await region.findByText('Couldn’t tell the author: GitHub could not be reached.')).toBeInTheDocument()
  })

  it('opens the Fix tab from another tab', async () => {
    const { region, onShow } = banner(told())

    await userEvent.click(region.getByRole('button', { name: 'Show the fix' }))
    expect(onShow).toHaveBeenCalledOnce()
  })
})

describe('FixTab', () => {
  it('lists what was fixed, what is left for the author, and what the agent said, read in full', async () => {
    platform.sessionLastWords.mockResolvedValue({
      text: `<!-- ${brand.slug}:fixes -->\n- [x] Nil map write (1a2b3c4)\n- [ ] Rename the API — for the author: it breaks callers\n\nFixed one, pushed it.`,
      partial: false,
    })
    const onUse = vi.fn<(text: string) => void>()
    const onNotes = vi.fn<(text: string) => void>()

    render(
      <FixTab pass={told()} session={agentSession({ state: 'idle' })} agent="Claude" onUse={onUse} onNotes={onNotes} />,
    )

    expect(screen.getByRole('heading', { name: 'Fixed 1 of 3' })).toBeInTheDocument()
    expect(screen.getByText(/Told the author · checklist in the description/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'View your comment' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(commentUrl)

    const fixed = within(screen.getByRole('region', { name: 'Fixed' }))
    expect(fixed.getByText(/Nil map write in/)).toBeInTheDocument()
    expect(fixed.getByText('1a2b3c4')).toBeInTheDocument()

    const left = within(screen.getByRole('region', { name: 'Left for the author' }))
    expect(left.getByText('Rename the API')).toBeInTheDocument()
    expect(left.getByText('it breaks callers')).toBeInTheDocument()

    expect(
      within(screen.getByRole('region', { name: 'Still to fix' })).getByText('No test for the empty key'),
    ).toBeInTheDocument()

    await waitFor(() => {
      expect(screen.getByText('Fixed one, pushed it.')).toBeInTheDocument()
    })
    expect(screen.queryByText('- [x] Nil map write (1a2b3c4)')).not.toBeInTheDocument()

    await userEvent.click(left.getByRole('button', { name: 'Add them to your review' }))
    expect(onNotes).toHaveBeenCalledExactlyOnceWith('One thing is left for you:\n\n- Rename the API: it breaks callers')

    await userEvent.click(screen.getByRole('button', { name: 'Use the checklist as your review' }))
    expect(onUse).toHaveBeenCalledExactlyOnceWith(fixPass().text)
  })

  it('says a pass that found nothing has nothing to list', () => {
    render(
      <FixTab
        pass={fixPass({ items: [], fixed: 0, total: 0, forAuthor: 0, nothing: true, text: 'Nothing to fix.\n' })}
        session={undefined}
        agent="Claude"
        onUse={vi.fn()}
        onNotes={vi.fn()}
      />,
    )

    expect(screen.getByText('Claude found nothing to fix.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Use the checklist as your review' })).not.toBeInTheDocument()
  })
})

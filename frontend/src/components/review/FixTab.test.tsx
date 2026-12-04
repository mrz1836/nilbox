import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { ReviewVerdict } from '../../lib/fixes'
import type { FixItem, FixPass, YourReview } from '../../platform'
import { agentSession, fixPass, ratedFixPass } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { FixBanner } from './FixBanner'
import { FixTab } from './FixTab'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const commentUrl = 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9'

// toldNotice is what the author was told once the comment posted and the checklist is in the
// description.
const toldNotice = { state: 'told' as const, commentUrl, inBody: true, problem: '' }

// told is the fixture's pass once the author was told.
function told(overrides: Partial<FixPass> = {}): FixPass {
  return fixPass({ notice: toldNotice, canTell: false, ...overrides })
}

// unrated is a pass done as a list from before the ratings leaves it: one issue fixed and
// pushed, one left for the author unrated.
function unrated(): FixPass {
  const items: FixItem[] = [
    { text: 'Nil map write in `cache.Put`', done: true, commit: '1a2b3c4', forAuthor: false, severity: '' },
    {
      text: 'Rename the API — for the author: it breaks callers',
      done: false,
      commit: '',
      forAuthor: true,
      severity: '',
    },
  ]

  return told({ items, fixed: 1, total: 2, forAuthor: 1 })
}

interface BannerOptions {
  working?: boolean
  reviewed?: YourReview['state']
  canReview?: boolean
}

// banner renders the banner over pass, from another tab, and returns it.
function banner(pass: FixPass, { working = false, reviewed = '', canReview = true }: BannerOptions = {}) {
  const onReview = vi.fn<(verdict: ReviewVerdict) => void>()
  const onShow = vi.fn()

  render(
    <FixBanner
      pass={pass}
      working={working}
      agent="Claude"
      reviewed={reviewed}
      onReview={onReview}
      canReview={() => canReview}
      onShow={onShow}
      showing={false}
    />,
  )

  return { region: within(screen.getByRole('region', { name: 'Fix' })), onReview, onShow }
}

describe('FixBanner', () => {
  it('leads with the review the agent recommends, and sets it up at a click', async () => {
    const { region, onReview } = banner(ratedFixPass('request_changes', { notice: toldNotice, canTell: false }))

    expect(region.getByText('Recommended: Request changes.')).toBeInTheDocument()
    expect(
      region.getByText('Fixed 2 of 4 and pushed. One issue left for the author blocks the merge.'),
    ).toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'View your comment' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(commentUrl)

    const button = region.getByRole('button', { name: 'Request changes…' })

    expect(button).toHaveAttribute(
      'title',
      expect.stringMatching(/listing what blocks the merge, to check before it’s sent/),
    )
    await userEvent.click(button)
    expect(onReview).toHaveBeenCalledExactlyOnceWith('request_changes')
    expect(region.queryByRole('button', { name: /Approve/ }), 'only the review recommended').not.toBeInTheDocument()
  })

  it('recommends an approval with notes when all the agent left is minor', async () => {
    const { region, onReview } = banner(ratedFixPass('approve_with_notes'))

    expect(region.getByText('Recommended: Approve with notes.')).toBeInTheDocument()
    expect(region.getByText('Fixed 2 of 3 and pushed. The issue left for the author is minor.')).toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'Approve with notes…' }))
    expect(onReview).toHaveBeenCalledExactlyOnceWith('approve_with_notes')
  })

  it('recommends an approval when nothing is left for the author', () => {
    const { region } = banner(ratedFixPass('approve'))

    expect(region.getByText('Recommended: Approve.')).toBeInTheDocument()
    expect(region.getByText('Fixed 2 of 2 and pushed.')).toBeInTheDocument()
    expect(region.getByRole('button', { name: 'Approve…' })).toBeInTheDocument()
    expect(
      region.queryByRole('button', { name: 'Tell the author' }),
      'the review tells the author now',
    ).not.toBeInTheDocument()
  })

  it('leaves what the agent didn’t rate to the user, with both reviews', async () => {
    const { region, onReview } = banner(unrated())

    expect(
      region.getByText(/1 issue is left for the author, unrated: approve and note it, or ask for changes/),
    ).toBeInTheDocument()
    expect(region.queryByText(/Recommended/)).not.toBeInTheDocument()

    await userEvent.click(region.getByRole('button', { name: 'Approve with notes…' }))
    await userEvent.click(region.getByRole('button', { name: 'Request changes…' }))
    expect(onReview.mock.calls).toEqual([['approve_with_notes'], ['request_changes']])
  })

  it('offers no review the sheet doesn’t', () => {
    const { region } = banner(ratedFixPass('approve'), { canReview: false })

    expect(region.getByText('Recommended: Approve.')).toBeInTheDocument()
    expect(region.queryByRole('button', { name: 'Approve…' })).not.toBeInTheDocument()
  })

  it('says so once the user reviewed after the fix', () => {
    const { region } = banner(ratedFixPass('approve'), { reviewed: 'APPROVED' })

    expect(region.getByText('You approved it after the fix: nothing more to do here.')).toBeInTheDocument()
    expect(region.queryByRole('button', { name: /…$/ })).not.toBeInTheDocument()
  })

  it('says the agent is at it while it works, and offers to tell the author it’s under way', async () => {
    const { region } = banner(fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0, text: '' }), {
      working: true,
    })

    expect(region.getByText('Claude is reviewing this pull request, to fix what it finds.')).toBeInTheDocument()

    const button = region.getByRole('button', { name: 'Tell the author' })

    expect(button).toHaveAttribute('title', 'Comments that you’re reviewing')
    await userEvent.click(button)
    expect(platform.tellFixAuthor).toHaveBeenCalledExactlyOnceWith(fixPass().sessionId)
  })

  it('says when the agent stopped with an issue still to fix, and offers to tell the author', async () => {
    const { region } = banner(fixPass())

    expect(region.getByText('Claude stopped with 1 issue still to fix: see its terminal.')).toBeInTheDocument()
    expect(region.getByRole('button', { name: 'Tell the author' })).toHaveAttribute(
      'title',
      'Comments that you’re reviewing, and adds the checklist to the end of the description',
    )

    await userEvent.click(region.getByRole('button', { name: 'Tell the author' }))
    expect(platform.tellFixAuthor).toHaveBeenCalledOnce()
  })

  it('offers the checklist alone once the comment is posted', () => {
    const { region } = banner(fixPass({ notice: { state: 'told', commentUrl, inBody: false, problem: '' } }))

    expect(region.getByRole('button', { name: 'Add the checklist' })).toHaveAttribute(
      'title',
      'Adds the checklist to the end of the description',
    )
  })

  it('says when the fixes aren’t on GitHub yet', () => {
    expect(banner(fixPass({ pushed: false, canTell: false })).region.getByText(/not on GitHub yet/)).toBeInTheDocument()
  })

  it('shows a failed write, with a way to try again that says what it writes', async () => {
    const problem = 'Your account can’t edit the description of acme-org/example-repo#7.'
    const { region } = banner(fixPass({ notice: { state: 'told', commentUrl, inBody: false, problem } }))

    expect(region.getByText(`Couldn’t tell the author: ${problem}`)).toBeInTheDocument()

    const retry = region.getByRole('button', { name: 'Try again' })

    expect(retry).toHaveAttribute('title', 'Adds the checklist to the end of the description')
    await userEvent.click(retry)
    expect(platform.tellFixAuthor).toHaveBeenCalledOnce()
  })

  it('shows a click GitHub refused', async () => {
    platform.tellFixAuthor.mockRejectedValue(new Error('GitHub could not be reached.'))
    const { region } = banner(fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0 }), {
      working: true,
    })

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
  it('lists what the agent left by its rating first, then what it fixed, and what it said, read in full', async () => {
    platform.sessionLastWords.mockResolvedValue({
      text: `<!-- ${brand.slug}:fixes -->\n- [x] Nil map write (1a2b3c4)\n\nFixed two, pushed them.\n\nRecommendation: request changes, since the API rename breaks callers.`,
      partial: false,
    })
    const onUse = vi.fn<(text: string) => void>()
    const pass = ratedFixPass('request_changes', { notice: toldNotice })

    render(<FixTab pass={pass} session={agentSession({ state: 'idle' })} agent="Claude" onUse={onUse} />)

    expect(screen.getByRole('heading', { name: 'Fixed 2 of 4' })).toBeInTheDocument()
    expect(screen.getByText(/Told the author · checklist in the description/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'View your comment' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(commentUrl)

    const blocking = within(screen.getByRole('region', { name: 'Blocks the merge' }))

    expect(blocking.getByText(/something goes wrong if it merges as it is/)).toBeInTheDocument()
    expect(blocking.getByText('Rename the API')).toBeInTheDocument()
    expect(blocking.getByText('it breaks callers').closest('.markdown'), 'why is an aside').toHaveClass('text-muted')

    const minor = within(screen.getByRole('region', { name: 'Not blocking' }))

    expect(minor.getByText(/follow-ups and small things/)).toBeInTheDocument()
    expect(minor.getByText('Split the cache file')).toBeInTheDocument()

    const fixed = within(screen.getByRole('region', { name: 'Fixed' }))

    expect(fixed.getByText('5e6f7a8')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Left for the author' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Add them/ })).not.toBeInTheDocument()

    const groups = screen.getAllByRole('region').map((region) => region.getAttribute('aria-label'))

    expect(groups).toEqual(['Blocks the merge', 'Not blocking', 'Fixed'])

    await waitFor(() => {
      expect(screen.getByText(/Recommendation: request changes/)).toBeInTheDocument()
    })
    expect(screen.queryByText('- [x] Nil map write (1a2b3c4)')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Use the checklist as your review' }))
    expect(onUse).toHaveBeenCalledExactlyOnceWith(pass.text)
  })

  it('lists what a list from before the ratings left, and what is still to fix', () => {
    render(<FixTab pass={told()} session={undefined} agent="Claude" onUse={vi.fn()} />)

    const left = within(screen.getByRole('region', { name: 'Left for the author' }))

    expect(left.getByText(/Not rated: whether each blocks the merge is your call/)).toBeInTheDocument()
    expect(left.getByText('Rename the API')).toBeInTheDocument()
    expect(
      within(screen.getByRole('region', { name: 'Still to fix' })).getByText('No test for the empty key'),
    ).toBeInTheDocument()
  })

  it('lists what the agent added to the description, and whether it is there yet', () => {
    const line = 'The bugs it lists are fixed by later commits.'
    const tab = (pass: FixPass) => <FixTab pass={pass} session={undefined} agent="Claude" onUse={vi.fn()} />
    const { rerender } = render(tab(fixPass({ amendments: [line] })))

    let amended = within(screen.getByRole('region', { name: 'Amended in the description' }))

    expect(amended.getByText(line)).toBeInTheDocument()
    expect(amended.getByText(/once the author is told/)).toBeInTheDocument()

    rerender(tab(fixPass({ amendments: [line], notice: toldNotice })))
    amended = within(screen.getByRole('region', { name: 'Amended in the description' }))
    expect(amended.getByText(/^Added at the end of the description/)).toBeInTheDocument()

    rerender(tab(fixPass()))
    expect(screen.queryByRole('region', { name: 'Amended in the description' })).not.toBeInTheDocument()
  })

  it('says a pass that found nothing has nothing to list', () => {
    render(
      <FixTab
        pass={fixPass({ items: [], fixed: 0, total: 0, forAuthor: 0, nothing: true, text: 'Nothing to fix.\n' })}
        session={undefined}
        agent="Claude"
        onUse={vi.fn()}
      />,
    )

    expect(screen.getByText('Claude found nothing to fix.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Use the checklist as your review' })).not.toBeInTheDocument()
  })
})

import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Activity, useState } from 'react'
import { describe, expect, it, vi } from 'vitest'

import type { Result } from '../../lib/call'
import type { LaunchOptions } from '../../lib/launch'
import { useReviewDrafts } from '../../lib/reviewDrafts'
import { approvalWait } from '../../lib/useReview'
import { isTopmost } from '../../lib/useModalDialog'
import type { InboxItem, Review, ReviewResult, Settings } from '../../platform'
import { deferred } from '../../test/async'
import { renderAt } from '../../test/clock'
import {
  advisory,
  agents,
  agentSession,
  approveRunsOffer,
  blockedOnGitHub,
  closeOffer,
  details,
  draftOffer,
  fixPass,
  heldOnGitHub,
  heldRun,
  issueComment,
  item,
  itemResolution,
  mergeOffer,
  offer,
  profile,
  prompts,
  ratedFixPass,
  readyOffer,
  replyList,
  rerequestOffer,
  review,
  reviewCommit,
  reviewFile,
  reviewResult,
  reviewTimeline,
  settings,
  updateBranchOffer,
  worktree,
  yourReview,
} from '../../test/fixtures'
import { emit, platform } from '../../test/platform'
import { itemFixes } from '../../lib/fixes'
import { FixesContext } from '../card/FixChip'
import { ReviewSheet, selectedAction, type ReviewSheetProps } from './ReviewSheet'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const launch: LaunchOptions = {
  agents: agents(),
  profiles: [profile()],
  prompts: prompts(),
  launchDefaults: [],
  onDefaultsSaved: () => Promise.resolve(),
  onManagePrompts: () => undefined,
  onSettingsSaved: () => undefined,
}

interface HarnessProps extends Partial<ReviewSheetProps> {
  onDone?: (result: ReviewResult) => void
}

// Harness is the sheet over drafts kept as the window keeps them, stepping through three
// pull requests.
function Harness({ onDone = vi.fn(), onClose = vi.fn(), ...props }: HarnessProps) {
  const drafts = useReviewDrafts()
  const [id, setId] = useState(props.id ?? 1)
  const siblings: InboxItem[] = [item({ id: 1 }), item({ id: 2, number: 8 }), item({ id: 3, number: 9 })]

  return (
    <ReviewSheet
      item={item({ id })}
      siblings={siblings}
      listTitle="Assigned"
      drafts={drafts}
      tab="files"
      onTab={vi.fn()}
      launch={null}
      resolution={null}
      sessions={undefined}
      onNavigate={setId}
      onClose={onClose}
      {...props}
      id={id}
      onDone={onDone}
    />
  )
}

// scrollLog records the scrolls the sheet makes, in order: each scrollIntoView, by the
// role (or tag) of what it shows, and each scrollTop set, by its value.
function scrollLog(): string[] {
  const log: string[] = []
  const tops = new WeakMap<Element, number>()

  vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element) {
    log.push(`intoView:${this.getAttribute('role') ?? this.tagName.toLowerCase()}`)
  })
  vi.spyOn(Element.prototype, 'scrollTop', 'get').mockImplementation(function (this: Element) {
    return tops.get(this) ?? 0
  })
  vi.spyOn(Element.prototype, 'scrollTop', 'set').mockImplementation(function (this: Element, value: number) {
    log.push(`scrollTop=${String(value)}`)
    tops.set(this, value)
  })

  return log
}

// loadingNote is the note the sheet shows over its dimmed body while it loads from GitHub,
// "Reading … from GitHub…" before any read and "Updating from GitHub…" after, or null.
function loadingNote() {
  return screen.queryByText(/from GitHub…/)?.closest('[role="status"]') ?? null
}

// sheet is the review sheet's dialog.
function sheet() {
  return screen.getByRole('dialog', { name: 'Add the widget cache' })
}

// actionButton is the sheet's main action button, labelled label.
async function actionButton(label: string) {
  return screen.findByRole('button', { name: new RegExp(`^${label}…?$`) })
}

// choose picks an action from the action button's menu.
async function choose(label: string) {
  await userEvent.click(await screen.findByRole('button', { name: 'More review actions' }))
  await userEvent.click(screen.getByRole('menuitem', { name: label }))
}

describe('ReviewSheet', () => {
  it('shows the pull request', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        body: 'Adds a **cache**.',
        reviews: [
          {
            author: 'octo-reviewer',
            state: 'APPROVED',
            url: '',
            requested: false,
            team: false,
            mine: false,
            bot: false,
            submittedAt: '',
            outdated: true,
          },
        ],
      }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('cache')).toBeInTheDocument()
    expect(sheet()).toHaveAttribute('open')
    expect(screen.getByText('Ready to merge')).toBeInTheDocument()
    expect(screen.getByText('1 of 3 in Assigned')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'cache/cache.go' })).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Reviewers' })).toHaveTextContent(
      'octo-reviewerapprovedan earlier commit',
    )
    expect(await actionButton('Approve & squash-merge')).toBeEnabled()
  })

  it('shows the advisory a private fork’s pull request fixes, and no other pull request one', async () => {
    const { fork, ghsa, repo, url } = advisory()

    platform.refreshReview.mockResolvedValue(review({ repo: fork, advisory: { ghsa, repo, url } }))

    const { unmount } = renderAt(<Harness />)

    const panel = await screen.findByRole('region', { name: 'Security advisory' })
    expect(await within(panel).findByText('A short read panics')).toBeInTheDocument()
    expect(platform.refreshAdvisory).toHaveBeenCalledWith(fork)
    unmount()

    platform.refreshReview.mockResolvedValue(review())
    platform.refreshAdvisory.mockClear()
    renderAt(<Harness />)

    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Security advisory' })).not.toBeInTheDocument()
    expect(platform.refreshAdvisory).not.toHaveBeenCalled()
  })

  it('scrolls the diff to a file picked in the list, and clips rather than scrolls the sheet around its header', async () => {
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView')
    renderAt(<Harness />)

    await userEvent.click(within(await screen.findByRole('navigation', { name: 'Files' })).getByTitle('cache/cache.go'))

    expect(scrolled).toHaveBeenCalledWith({ block: 'start' })
    // jsdom lays nothing out, so this pins what keeps the header in place: the sheet clips
    // what runs past it, which nothing can scroll, where hidden would leave it scrollable.
    expect(sheet()).toHaveClass('overflow-clip')
    expect(sheet()).not.toHaveClass('overflow-hidden')
  })

  it('says what it reads from GitHub while the pull request loads, and that it has no description', async () => {
    platform.openReview.mockReturnValue(new Promise(() => undefined))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    const { unmount } = renderAt(<Harness />)

    // Nothing to show yet: placeholders, dimmed under a note that names the pull request.
    expect(loadingNote()).toHaveTextContent('Reading acme-org/example-repo#7 from GitHub…')
    expect(document.querySelector('.skeleton')?.closest('.refresh-dim'), 'the placeholders dim').not.toBeNull()
    expect(screen.getByText('Checking GitHub…')).toBeInTheDocument()
    unmount()

    // The inbox's copy shows while the first read runs, under the note, and placeholders
    // where the files, the description, and the summary come.
    platform.openReview.mockResolvedValue(review({ body: '', fetchedAt: '', files: [] }))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    const { unmount: unmountStub } = renderAt(<Harness />)
    expect(await screen.findByRole('article', { name: 'Description' })).toBeInTheDocument()
    expect(loadingNote()).toHaveTextContent('Reading acme-org/example-repo#7 from GitHub…')
    // Its header names who opened it; its text is a placeholder until the read answers.
    expect(screen.getByRole('article', { name: 'Description' })).not.toHaveTextContent(/description|GitHub/)
    expect(screen.queryByRole('navigation', { name: 'Files' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Summary' })).not.toBeInTheDocument()
    unmountStub()

    // Once GitHub answers, the banner goes, and an empty description says so.
    platform.openReview.mockResolvedValue(review({ body: '', fetchedAt: '' }))
    platform.refreshReview.mockResolvedValue(review({ body: '' }))
    renderAt(<Harness />)
    expect(await screen.findByText('No description.')).toBeInTheDocument()
    expect(screen.queryByText(/from GitHub…/)).not.toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Files' })).toBeInTheDocument()
  })

  it('keeps one loading note, counting on, as the inbox’s copy arrives mid-read', async () => {
    const opened = deferred<ReturnType<typeof review>>()
    platform.openReview.mockReturnValue(opened.promise)
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    renderAt(<Harness />)

    const note = loadingNote()
    expect(note).not.toBeNull()

    act(() => {
      opened.resolve(review({ body: '', fetchedAt: '', files: [] }))
    })

    expect(await screen.findByRole('article', { name: 'Description' })).toBeInTheDocument()
    expect(loadingNote(), 'the same note, never shown afresh').toBe(note)
  })

  it('dims what the card shows of a pull request never read, naming it, until the first read answers', async () => {
    platform.openReview.mockResolvedValue(review({ body: '', fetchedAt: '', files: [] }))
    const answer = deferred<Review>()
    platform.refreshReview.mockReturnValueOnce(answer.promise)
    renderAt(<Harness />)

    const description = await screen.findByRole('article', { name: 'Description' })
    expect(loadingNote()).toHaveTextContent('Reading acme-org/example-repo#7 from GitHub…')
    expect(description.closest('.refresh-dim'), 'what the card shows dims').not.toBeNull()
    expect(description.closest('[aria-busy]')).toHaveAttribute('aria-busy', 'true')

    act(() => {
      answer.resolve(review({ body: 'Adds a **cache**.' }))
    })

    const read = await screen.findByText('cache')
    expect(loadingNote(), 'the read answered').toBeNull()
    expect(read.closest('.refresh-dim')).toBeNull()
  })

  it('shows placeholders while a read runs, even with the last pull request’s error showing', async () => {
    platform.openReview.mockRejectedValue(new Error('the database is busy'))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    renderAt(<Harness />)

    expect(await screen.findByRole('alert')).toHaveTextContent('the database is busy')
    expect(loadingNote()).toHaveTextContent('Reading acme-org/example-repo#7 from GitHub…')
  })

  it('says a pull request GitHub never answered for has not been read', async () => {
    platform.openReview.mockResolvedValue(review({ body: '', fetchedAt: '' }))
    platform.refreshReview.mockRejectedValue(new Error('GitHub is down'))
    renderAt(<Harness />)

    expect(await screen.findByText('Not read from GitHub yet.')).toBeInTheDocument()
    expect(screen.queryByText(/from GitHub…/)).not.toBeInTheDocument()
  })

  it('reads the pull request from GitHub again on request, turning while it reads', async () => {
    platform.refreshReview.mockResolvedValueOnce(review({ body: 'Adds a **cache**.' }))
    renderAt(<Harness />)
    expect(await screen.findByText('cache')).toBeInTheDocument()

    const answer = deferred<ReturnType<typeof review>>()
    platform.readReviewAgain.mockReturnValueOnce(answer.promise)
    const refresh = screen.getByRole('button', { name: 'Read it from GitHub again' })
    await userEvent.click(refresh)

    // The button's read reaches GitHub however recent the last one was. While it reads,
    // the button waits, keeping focus, and a second click asks nothing more.
    expect(platform.readReviewAgain).toHaveBeenCalledExactlyOnceWith(1)
    expect(platform.refreshReview).toHaveBeenCalledOnce()
    expect(refresh).toHaveAttribute('aria-disabled', 'true')
    expect(refresh).toHaveFocus()
    expect(screen.getByText('Checking GitHub…')).toBeInTheDocument()
    await userEvent.click(refresh)
    expect(platform.readReviewAgain).toHaveBeenCalledOnce()

    act(() => {
      answer.resolve(review({ body: 'Adds a **faster cache**.' }))
    })

    expect(await screen.findByText('faster cache')).toBeInTheDocument()
    expect(refresh).toHaveAttribute('aria-disabled', 'false')
  })

  it('approves with the default reply, and closes', async () => {
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    await choose('Approve')
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(
        'Reviewed and approved. Thanks, @octo-other!',
      )
    })
    await userEvent.click(await actionButton('Approve'))

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledWith(reviewResult(), expect.objectContaining({ id: 1 }))
    })
    expect(platform.actOnReview).toHaveBeenCalledWith({
      itemId: 1,
      action: 'approve',
      head: review().head,
      body: 'Reviewed and approved. Thanks, @octo-other!',
      comments: [],
      method: 'SQUASH',
      accept: false,
    })
  })

  it('shows each step while an action runs, and waits for it', async () => {
    const finish = deferred<ReviewResult>()
    platform.actOnReview.mockReturnValue(finish.promise)
    const onClose = vi.fn()
    const onDone = vi.fn()
    renderAt(<Harness onClose={onClose} onDone={onDone} />)

    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))

    const status = await screen.findByRole('status')
    const heading = within(status).getByRole('heading', { name: 'Approve acme-org/example-repo#7' })
    // The pull request is its own piece of the title, which wraps as a whole after the action.
    expect(within(heading).getByText('acme-org/example-repo#7')).toBeInTheDocument()
    expect(within(status).getByRole('listitem')).toHaveTextContent('Starting…')
    expect(within(status).getByText(/Waiting for GitHub/)).toBeInTheDocument()

    act(() => {
      emit('review:progress', { itemId: 1, step: 'Checking your account' })
      emit('review:progress', { itemId: 2, step: 'Another pull request' })
      emit('review:progress', { itemId: 1, step: 'Approving' })
      emit('review:progress', { itemId: 1, step: 'Approving' })
    })

    const steps = within(status).getAllByRole('listitem')
    expect(steps.map((step) => step.textContent)).toEqual(['Checking your account', 'Approving…'])
    expect(steps[1]).toHaveAttribute('aria-current', 'step')
    expect(steps[0]).not.toHaveAttribute('aria-current')

    // The sheet behind takes no input, and neither Escape nor the arrows leave it.
    expect(sheet().querySelector('[inert]')).toContainElement(
      screen.getByRole('button', { name: 'Close', hidden: true }),
    )
    await userEvent.keyboard('{Escape}')
    await userEvent.keyboard('{ArrowRight}')
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('heading', { name: 'Add the widget cache', hidden: true })).toBeInTheDocument()

    act(() => {
      finish.resolve(reviewResult())
    })

    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(sheet().querySelector('[inert]')).toBeNull()
  })

  it('asks before a merge, with the method and the warnings', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer({
            action: 'approve_merge',
            label: 'Approve & squash-merge',
            confirm: true,
            warnings: ['It changes sensitive files: Workflows.'],
          }),
          offer(),
        ],
      }),
    )
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    await userEvent.click(await actionButton('Approve & squash-merge'))

    const dialog = screen.getByRole('dialog', { name: 'Approve and merge #7 into main?' })
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()

    const confirm = within(dialog).getByRole('button', { name: 'Approve & squash-merge' })
    expect(confirm).toBeDisabled()

    await userEvent.click(within(dialog).getByRole('radio', { name: 'Create a merge commit' }))
    expect(within(dialog).getByRole('button', { name: 'Approve & merge-commit' })).toBeDisabled()

    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'I’ve looked, merge anyway' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Approve & merge-commit' }))

    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(platform.actOnReview).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'approve_merge', method: 'MERGE', accept: true }),
    )
  })

  it('sends the text with a merge, which posts it as a comment first, and says so', async () => {
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    // An approval carries the text itself.
    expect(await actionButton('Approve & squash-merge')).toBeEnabled()
    expect(screen.queryByText(/posted as a comment first/)).not.toBeInTheDocument()

    await choose('Squash-merge')
    expect(screen.getByText('Your text is posted as a comment first.')).toHaveClass('text-muted')

    await userEvent.click(await actionButton('Squash-merge'))
    const dialog = screen.getByRole('dialog', { name: 'Merge #7 into main?' })
    // The confirmation says it too.
    expect(within(dialog).getByText('Your text is posted as a comment first.')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Squash-merge' }))

    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(platform.actOnReview).toHaveBeenCalledWith({
      itemId: 1,
      action: 'merge_now',
      head: review().head,
      body: 'Reviewed and approved. Thanks, @octo-other!',
      comments: [],
      method: 'SQUASH',
      accept: false,
    })
  })

  it('merges with no comment once the text is cleared', async () => {
    renderAt(<Harness />)

    await choose('Squash-merge')

    const box = screen.getByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.clear(box)

    expect(screen.queryByText(/posted as a comment first/)).not.toBeInTheDocument()
    expect(await actionButton('Squash-merge')).toBeEnabled()

    await userEvent.click(await actionButton('Squash-merge'))
    expect(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).queryByText(/posted as a comment first/),
    ).not.toBeInTheDocument()
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).getByRole('button', { name: 'Squash-merge' }),
    )

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'merge_now', body: '', comments: [] }),
      )
    })
  })

  it('holds a merge back while GitHub can’t take its comment, until the text is cleared', async () => {
    const reason =
      'You have a review of this pull request started on GitHub. Submit or discard it there first. ' +
      'Or clear your text and line comments to merge without a comment.'
    platform.refreshReview.mockResolvedValue(
      review({
        mine: true,
        offers: [
          mergeOffer({ commentBlocked: reason }),
          offer({ action: 'comment', label: 'Comment', enabled: false }),
        ],
        primary: 'merge_now',
      }),
    )
    renderAt(<Harness />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })

    const button = await actionButton('Squash-merge')
    expect(button).toBeDisabled()
    expect(button).toHaveAttribute('title', reason)
    expect(screen.getByText(reason)).toHaveClass('text-warning')

    // ⌘↩ holds it back too.
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(screen.queryByRole('dialog', { name: 'Merge #7 into main?' })).not.toBeInTheDocument()

    await userEvent.clear(box)

    expect(screen.queryByText(reason)).not.toBeInTheDocument()
    expect(await actionButton('Squash-merge')).toBeEnabled()

    await userEvent.click(await actionButton('Squash-merge'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).getByRole('button', { name: 'Squash-merge' }),
    )

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'merge_now', body: '' }))
    })
  })

  it('drops the text a merge posted before it found a push, so it never posts twice', async () => {
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'pushed_since',
        message: 'Commented, but acme-org/example-repo#7 was pushed to since you opened it, so it wasn’t merged.',
        steps: ['Commented'],
        commented: true,
      }),
    )
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    await choose('Squash-merge')

    const box = screen.getByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.click(await actionButton('Squash-merge'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).getByRole('button', { name: 'Squash-merge' }),
    )

    expect(await screen.findByText(/Commented, but acme-org\/example-repo#7 was pushed to/)).toBeInTheDocument()
    expect(onDone).not.toHaveBeenCalled()
    expect(box).toHaveValue('')
    expect(screen.queryByText(/posted as a comment first/)).not.toBeInTheDocument()
    expect(await actionButton('Squash-merge')).toBeEnabled()
  })

  it('closes with your comment, asking first, and Cancel and Escape close nothing', async () => {
    const closed = reviewResult({
      outcome: 'closed',
      message: 'Closed acme-org/example-repo#7 with your comment',
      steps: ['Commented', 'Closed'],
      commented: true,
      leftInbox: true,
    })
    platform.actOnReview.mockResolvedValue(closed)
    const onDone = vi.fn()
    const onClose = vi.fn()
    renderAt(<Harness onDone={onDone} onClose={onClose} />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.clear(box)
    await userEvent.type(box, 'Superseded by #9.')

    // Picking it from the menu asks at once; Cancel sends nothing.
    await choose('Close pull request')
    let dialog = screen.getByRole('dialog', { name: 'Close #7 without merging it?' })
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog', { name: 'Close #7 without merging it?' })).not.toBeInTheDocument()

    // Nor does Escape, which closes the confirmation alone.
    await choose('Close pull request')
    expect(screen.getByRole('dialog', { name: 'Close #7 without merging it?' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Close #7 without merging it?' })).not.toBeInTheDocument()
    expect(sheet()).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
    expect(platform.actOnReview).not.toHaveBeenCalled()

    await choose('Close pull request')
    dialog = screen.getByRole('dialog', { name: 'Close #7 without merging it?' })
    expect(dialog).toHaveTextContent('acme-org/example-repo#7, “Add the widget cache”, closes unmerged.')
    expect(dialog).toHaveTextContent('You can reopen it on GitHub.')
    expect(within(dialog).getByText('Your text is posted as a comment first.')).toBeInTheDocument()
    expect(within(dialog).queryByRole('radio')).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Close pull request' }))

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledWith(closed, expect.objectContaining({ id: 1 }))
    })
    expect(platform.actOnReview).toHaveBeenCalledWith({
      itemId: 1,
      action: 'close',
      head: review().head,
      body: 'Superseded by #9.',
      comments: [],
      method: 'SQUASH',
      accept: false,
    })
  })

  it('closes with no comment while the text is the default reply the user never touched', async () => {
    renderAt(<Harness />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })

    // The approval's default reply never goes with a close.
    await choose('Close pull request')
    const dialog = screen.getByRole('dialog', { name: 'Close #7 without merging it?' })
    expect(within(dialog).queryByText(/posted as a comment first/)).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Close pull request' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'close', body: '', comments: [] }),
      )
    })
  })

  it('never makes Close the button, the chosen action, or what ⌘↩ runs', async () => {
    // Reopening keeps the drafts, as the window does, so the sheet opens again on what was
    // chosen before.
    function Reopening() {
      const kept = useReviewDrafts()
      const [open, setOpen] = useState(true)

      return open ? (
        <Harness
          drafts={kept}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : (
        <button
          type="button"
          onClick={() => {
            setOpen(true)
          }}
        >
          Open again
        </button>
      )
    }

    renderAt(<Reopening />)

    const button = await actionButton('Approve & squash-merge')
    expect(button).toHaveClass('rounded-r-none')

    await choose('Close pull request')
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Close #7 without merging it?' })).getByRole('button', {
        name: 'Cancel',
      }),
    )

    // The button is what it was, and ⌘↩ runs it, never the close.
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Close pull request/ })).not.toBeInTheDocument()
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(screen.getByRole('dialog', { name: 'Approve and merge #7 into main?' })).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Close #7 without merging it?' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    // Opened again, the sheet's button is still its own.
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Close' }))
    await userEvent.click(screen.getByRole('button', { name: 'Open again' }))
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    expect(platform.actOnReview).not.toHaveBeenCalled()
  })

  it('says there is nothing to do when only a close could run, and keeps the close in its menu', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer({
            action: 'approve',
            label: 'Approve',
            enabled: false,
            reason: 'You have a review started on GitHub.',
          }),
          closeOffer(),
        ],
        primary: '',
      }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('Nothing to do here now.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Choose an action' })).not.toBeInTheDocument()

    // ⌘↩ runs nothing.
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(screen.queryByRole('dialog', { name: 'Close #7 without merging it?' })).not.toBeInTheDocument()

    await choose('Close pull request')
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Close #7 without merging it?' })).getByRole('button', {
        name: 'Close pull request',
      }),
    )
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'close' }))
    })
  })

  it('stays open when GitHub didn’t close it, dropping the text the close posted so it never posts twice', async () => {
    const result = reviewResult({
      outcome: 'commented_not_closed',
      message: 'Commented on acme-org/example-repo#7, but it wasn’t closed: GitHub refused the change',
      reason: 'GitHub refused the change',
      steps: ['Commented'],
      commented: true,
    })
    platform.actOnReview.mockResolvedValue(result)
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.clear(box)
    await userEvent.type(box, 'Superseded by #9.')
    await choose('Close pull request')
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Close #7 without merging it?' })).getByRole('button', {
        name: 'Close pull request',
      }),
    )

    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith({ text: result.message, detail: 'Add the widget cache', tone: 'warning' })
    })
    expect(onDone).not.toHaveBeenCalled()
    expect(sheet()).toHaveAttribute('open')
    // The text went: the draft is back on the sheet's own button and reply.
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    // It reads the pull request again, to show where it stands now.
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })
  })

  it('stays open when GitHub took the approval but won’t merge yet, dropping the text the approval carried', async () => {
    const result = reviewResult({
      outcome: 'approved_not_merged',
      message: 'Approved, but GitHub won’t merge yet: Checks are still running',
      reason: 'Checks are still running',
    })
    platform.actOnReview.mockResolvedValue(result)
    // With no default reply, the box is empty once the draft lets the text go.
    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], default: 0, defaultBots: 0 }))
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })
    await userEvent.type(box, 'Nice work.')
    await userEvent.click(await actionButton('Approve & squash-merge'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Approve and merge #7 into main?' })).getByRole('button', {
        name: 'Approve & squash-merge',
      }),
    )

    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith({ text: result.message, detail: 'Add the widget cache', tone: 'warning' })
    })
    expect(onDone).not.toHaveBeenCalled()
    expect(platform.actOnReview).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'approve_merge', body: 'Nice work.' }),
    )
    expect(box, 'the approval carried it, so it never posts twice').toHaveValue('')
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })
  })

  it('goes on saying why GitHub didn’t merge it once the toast goes, until the next action', async () => {
    const result = reviewResult({
      outcome: 'approved_not_merged',
      message: 'Approved, but GitHub won’t merge yet: Not every check or workflow run is passing',
      reason: 'Not every check or workflow run is passing',
    })
    platform.actOnReview.mockResolvedValueOnce(result)
    platform.readReviewAgain.mockResolvedValue(review({ offers: [mergeOffer()], primary: 'merge_now' }))
    renderAt(<Harness />)

    await userEvent.click(await actionButton('Approve & squash-merge'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Approve and merge #7 into main?' })).getByRole('button', {
        name: 'Approve & squash-merge',
      }),
    )

    // The harness shows no toast, so what says it is the sheet's own notice.
    expect(await screen.findByRole('region', { name: 'What didn’t happen' })).toHaveTextContent(result.message)

    // It stays through the read after it, whose button is the merge that is left, until that
    // runs.
    await userEvent.click(await actionButton('Squash-merge'))
    expect(screen.getByRole('region', { name: 'What didn’t happen' })).toBeInTheDocument()

    platform.actOnReview.mockReturnValueOnce(new Promise(() => undefined))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).getByRole('button', { name: 'Squash-merge' }),
    )
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'What didn’t happen' })).not.toBeInTheDocument()
    })
  })

  it('closes once it merged, for the inbox’s toast to say so, reading nothing more', async () => {
    const merged = reviewResult({
      outcome: 'merged',
      message: 'Approved and merged acme-org/example-repo#7 (squash)',
      leftInbox: true,
      method: 'SQUASH',
    })
    platform.actOnReview.mockResolvedValue(merged)
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    await userEvent.click(await actionButton('Approve & squash-merge'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Approve and merge #7 into main?' })).getByRole('button', {
        name: 'Approve & squash-merge',
      }),
    )

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledWith(merged, expect.objectContaining({ id: 1 }))
    })
    expect(onToast).not.toHaveBeenCalled()
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
  })

  it('cancels a merge', async () => {
    renderAt(<Harness />)

    await userEvent.click(await actionButton('Approve & squash-merge'))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog', { name: /Approve and merge/ })).not.toBeInTheDocument()
    expect(platform.actOnReview).not.toHaveBeenCalled()
  })

  it('holds a request for changes back until it says something', async () => {
    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], default: 0, defaultBots: 0 }))
    renderAt(<Harness />)

    await choose('Request changes')
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Request changes' })).toBeDisabled()
    })

    await userEvent.type(screen.getByRole('textbox', { name: 'Your review' }), 'Please add a test.')
    await userEvent.click(screen.getByRole('button', { name: 'Request changes' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'request_changes', body: 'Please add a test.' }),
      )
    })
  })

  it('stays open, with the draft, when the pull request was pushed to', async () => {
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'pushed_since', message: 'acme-org/example-repo#7 was pushed to since you opened it.' }),
    )
    // With no default reply, the box is empty however late each action's replies come.
    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], default: 0, defaultBots: 0 }))
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    await choose('Comment')
    await userEvent.type(screen.getByRole('textbox', { name: 'Your review' }), 'Why?')
    await userEvent.click(await actionButton('Comment'))

    expect(await screen.findByText('acme-org/example-repo#7 was pushed to since you opened it.')).toBeInTheDocument()
    expect(onDone).not.toHaveBeenCalled()
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('Why?')

    // The push read it again at once, reaching GitHub.
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })

    // The header's refresh reads again but leaves the notice for its own Reload to answer.
    await userEvent.click(screen.getByRole('button', { name: 'Read it from GitHub again' }))
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledTimes(2)
    })
    expect(screen.getByText('acme-org/example-repo#7 was pushed to since you opened it.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Reload' }))
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledTimes(3)
    })
    expect(screen.queryByText('acme-org/example-repo#7 was pushed to since you opened it.')).not.toBeInTheDocument()
  })

  it('shows why an action failed', async () => {
    platform.actOnReview.mockRejectedValue(new Error('GitHub refused it.'))
    renderAt(<Harness />)

    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))

    expect(await screen.findByRole('alert')).toHaveTextContent('GitHub refused it.')
  })

  it('takes the user off its requested reviewers, from their own line or the menu', async () => {
    const asksYou = review({
      reviews: [
        {
          author: 'octo-user',
          state: '',
          url: '',
          requested: true,
          team: false,
          mine: true,
          bot: false,
          submittedAt: '',
          outdated: false,
        },
      ],
    })
    platform.openReview.mockResolvedValue(asksYou)
    platform.refreshReview.mockResolvedValue(asksYou)
    const card = item({ id: 1, reviewRequest: 'you' })
    const finish = deferred<string>()
    const onRemoveReview = vi
      .fn<(it: InboxItem) => Promise<string>>()
      .mockReturnValueOnce(finish.promise)
      .mockResolvedValueOnce('')
    renderAt(<Harness item={card} onRemoveReview={onRemoveReview} />)

    const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
    await userEvent.click(within(reviewers).getByRole('button', { name: 'Remove me as reviewer' }))

    expect(onRemoveReview).toHaveBeenCalledExactlyOnceWith(card)
    const status = await screen.findByRole('status')
    expect(
      within(status).getByRole('heading', { name: 'Remove me as reviewer acme-org/example-repo#7' }),
    ).toBeInTheDocument()
    expect(within(status).getByRole('listitem')).toHaveTextContent('Removing you as a reviewer on GitHub…')

    act(() => {
      finish.resolve('')
    })
    await waitFor(() => {
      expect(screen.queryByRole('status')).not.toBeInTheDocument()
    })

    await choose('Remove me as reviewer')
    expect(onRemoveReview).toHaveBeenCalledTimes(2)
    expect(onRemoveReview).toHaveBeenLastCalledWith(card)
  })

  it('says why it couldn’t take the user off, only while that pull request shows', async () => {
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id })))
    const onRemoveReview = vi.fn<(it: InboxItem) => Promise<string>>().mockResolvedValue('GitHub refused it.')
    renderAt(<Harness item={item({ id: 1, reviewRequest: 'you' })} onRemoveReview={onRemoveReview} />)

    await choose('Remove me as reviewer')

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t remove you as a reviewer: GitHub refused it.')

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('2 of 3 in Assigned')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    // Back on the pull request it was about, it shows again, until closed.
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('GitHub refused it.')
    await userEvent.click(within(alert).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('takes the user off its assignees from × beside their name, or the picker, and says why it couldn’t', async () => {
    const assigned = review({
      canEditAssignees: true,
      assignees: [
        { login: 'octo-user', mine: true },
        { login: 'octo-other', mine: false },
      ],
    })
    platform.openReview.mockResolvedValue(assigned)
    platform.refreshReview.mockResolvedValue(assigned)
    const card = item({ id: 1, assigned: true })
    const onUnassign = vi
      .fn<(it: InboxItem) => Promise<string>>()
      .mockResolvedValueOnce('')
      .mockResolvedValueOnce('GitHub refused it.')
    renderAt(<Harness item={card} onUnassign={onUnassign} />)

    const assignees = await screen.findByRole('region', { name: 'Assignees' })
    await userEvent.click(within(assignees).getByRole('button', { name: 'Unassign me' }))
    expect(onUnassign).toHaveBeenCalledExactlyOnceWith(card)
    await waitFor(() => {
      expect(screen.queryByRole('status')).not.toBeInTheDocument()
    })

    // From the picker, the rest of the edit goes first, then Unassign me.
    await userEvent.click(within(assignees).getByRole('button', { name: 'Edit assignees' }))
    const picker = within(await screen.findByRole('dialog', { name: 'Assignees' }))
    await userEvent.click(picker.getByRole('checkbox', { name: /^octo-user/ }))
    await userEvent.click(picker.getByRole('checkbox', { name: /^octo-other/ }))
    await userEvent.click(picker.getByRole('button', { name: 'Unassign 2' }))

    expect(platform.editAssignees).toHaveBeenCalledExactlyOnceWith({ itemId: 1, add: [], remove: ['octo-other'] })
    expect(onUnassign).toHaveBeenCalledTimes(2)
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t unassign you: GitHub refused it.')
    await userEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('offers no Unassign me for a pull request the card says isn’t assigned to the user', async () => {
    platform.refreshReview.mockResolvedValue(review({ assignees: [{ login: 'octo-user', mine: true }] }))
    renderAt(
      <Harness item={item({ id: 1, assigned: false })} onUnassign={vi.fn<(it: InboxItem) => Promise<string>>()} />,
    )

    const assignees = await screen.findByRole('region', { name: 'Assignees' })
    expect(within(assignees).queryByRole('button', { name: 'Unassign me' })).not.toBeInTheDocument()
  })

  it('offers no Remove me as reviewer unless GitHub asks the user by name', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        reviews: [
          {
            author: 'octo-user',
            state: '',
            url: '',
            requested: true,
            team: false,
            mine: true,
            bot: false,
            submittedAt: '',
            outdated: false,
          },
        ],
      }),
    )

    for (const reviewRequest of ['team', 'none'] as const) {
      const { unmount } = renderAt(
        <Harness item={item({ id: 1, reviewRequest })} onRemoveReview={vi.fn<(it: InboxItem) => Promise<string>>()} />,
      )

      const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
      expect(within(reviewers).queryByRole('button', { name: 'Remove me as reviewer' })).not.toBeInTheDocument()
      await userEvent.click(await screen.findByRole('button', { name: 'More review actions' }))
      expect(screen.queryByRole('menuitem', { name: 'Remove me as reviewer' })).not.toBeInTheDocument()
      unmount()
    }
  })

  it('says what an action met only of its own pull request, never of the next one stepped to', async () => {
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.actOnReview.mockResolvedValueOnce(
      reviewResult({ outcome: 'pushed_since', message: 'acme-org/example-repo#7 was pushed to since you opened it.' }),
    )
    platform.actOnReview.mockRejectedValueOnce(new Error('GitHub refused it.'))
    renderAt(<Harness />)

    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))
    expect(await screen.findByText('acme-org/example-repo#7 was pushed to since you opened it.')).toBeInTheDocument()

    await userEvent.click(await actionButton('Approve'))
    expect(await screen.findByRole('alert')).toHaveTextContent('GitHub refused it.')

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('2 of 3 in Assigned')).toBeInTheDocument()
    expect(screen.queryByText('acme-org/example-repo#7 was pushed to since you opened it.')).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    // Back on the pull request they were about, both show again.
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }))
    expect(await screen.findByText('acme-org/example-repo#7 was pushed to since you opened it.')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('GitHub refused it.')
  })

  it('steps through its list with the arrows, and runs the action with ⌘↩', async () => {
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id })))
    const onClose = vi.fn()
    renderAt(<Harness onClose={onClose} />)

    await actionButton('Approve & squash-merge')
    await userEvent.keyboard('{ArrowRight}')
    await waitFor(() => {
      expect(platform.openReview).toHaveBeenLastCalledWith(2)
    })
    expect(screen.getByText('2 of 3 in Assigned')).toBeInTheDocument()

    await userEvent.keyboard('{ArrowLeft}')
    await waitFor(() => {
      expect(platform.openReview).toHaveBeenLastCalledWith(1)
    })
    await userEvent.keyboard('{ArrowLeft}')
    expect(screen.getByText('1 of 3 in Assigned')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }))
    expect(screen.getByText('1 of 3 in Assigned')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByText('3 of 3 in Assigned')).toBeInTheDocument()

    await userEvent.type(screen.getByRole('textbox', { name: 'Your review' }), '{ArrowLeft}')
    expect(screen.getByText('3 of 3 in Assigned')).toBeInTheDocument()

    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(await screen.findByRole('dialog', { name: /Approve and merge/ })).toBeInTheDocument()

    await userEvent.keyboard('{Escape}')
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('opens the launch options over itself, which take its keys until Escape closes them alone', async () => {
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id })))
    const onClose = vi.fn()
    renderAt(<Harness onClose={onClose} launch={launch} resolution={itemResolution()} />)

    await actionButton('Approve & squash-merge')

    const arrow = screen.getByRole('button', { name: /^Launch options/ })
    await userEvent.click(arrow)

    const options = await screen.findByRole<HTMLDialogElement>('dialog', { name: 'Launch options' })
    expect(isTopmost(options)).toBe(true)
    expect(within(options).getByRole('heading', { name: 'Open in Claude' })).toBeInTheDocument()
    expect(within(options).getByRole('combobox', { name: 'Prompt' })).toHaveFocus()

    // Neither the arrows nor ⌘↩ reach the sheet behind the dialog.
    await userEvent.keyboard('{ArrowRight}')
    await userEvent.keyboard('{ArrowLeft}')
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(screen.getByText('1 of 3 in Assigned')).toBeInTheDocument()
    expect(platform.openReview).not.toHaveBeenCalledWith(2)
    expect(screen.queryByRole('dialog', { name: /Approve and merge/ })).not.toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Launch options' })).toBeInTheDocument()

    // Escape closes the launch options, and the sheet stays.
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Launch options' })).not.toBeInTheDocument()
    expect(sheet()).toHaveAttribute('open')
    expect(onClose).not.toHaveBeenCalled()
    expect(arrow).toHaveFocus()

    // The sheet's keys are its own again.
    await userEvent.keyboard('{ArrowRight}')
    await waitFor(() => {
      expect(platform.openReview).toHaveBeenLastCalledWith(2)
    })
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('stays open when the launch options over it get a close request', async () => {
    const onClose = vi.fn()
    renderAt(<Harness onClose={onClose} launch={launch} resolution={itemResolution()} />)

    await actionButton('Approve & squash-merge')
    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))

    // React hands a dialog's cancel event on to the dialogs around it, as if it bubbled.
    fireEvent(await screen.findByRole('dialog', { name: 'Launch options' }), new Event('cancel', { cancelable: true }))

    expect(screen.queryByRole('dialog', { name: 'Launch options' })).not.toBeInTheDocument()
    expect(sheet()).toHaveAttribute('open')
    expect(onClose).not.toHaveBeenCalled()
  })

  it('closes the launch options when its page hides, so the sheet alone is on top when it shows', async () => {
    const onClose = vi.fn()
    const page = (mode: 'visible' | 'hidden') => (
      <Activity mode={mode}>
        <Harness onClose={onClose} launch={launch} resolution={itemResolution()} />
      </Activity>
    )
    const { rerender } = renderAt(page('visible'))

    await actionButton('Approve & squash-merge')
    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))
    expect(await screen.findByRole('dialog', { name: 'Launch options' })).toBeInTheDocument()

    // Another view shows (⌘, opens Settings), then the inbox again.
    rerender(page('hidden'))
    // The launch options close a microtask after their page hides.
    await act(async () => {
      await Promise.resolve()
    })
    rerender(page('visible'))

    expect(document.querySelector('dialog[aria-label="Launch options"]')).toBeNull()
    expect(sheet()).toHaveAttribute('open')
    expect(isTopmost(sheet() as HTMLDialogElement)).toBe(true)

    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('starts each pull request’s launch from its own settings, not the last one’s choices', async () => {
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id })))
    renderAt(<Harness launch={launch} resolution={itemResolution()} />)

    await actionButton('Approve & squash-merge')
    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))

    const options = within(await screen.findByRole('dialog', { name: 'Launch options' }))
    await userEvent.selectOptions(options.getByRole('combobox', { name: 'Prompt' }), 'Quick look')
    await userEvent.click(options.getByRole('button', { name: 'Close' }))
    expect(screen.getByRole('button', { name: /^Launch options/ })).toHaveAccessibleName(
      'Launch options: Quick look · default, changed for this launch',
    )

    await userEvent.keyboard('{ArrowRight}')
    await waitFor(() => {
      expect(platform.openReview).toHaveBeenLastCalledWith(2)
    })

    expect(screen.getByRole('button', { name: /^Launch options/ })).toHaveAccessibleName(
      'Launch options: Review · default',
    )
  })

  it('writes line comments, with a suggested change, and sends them with the review', async () => {
    renderAt(<Harness />)

    const user = userEvent.setup()
    const diff = await screen.findByRole('table', { name: 'Diff of cache/cache.go' })
    await user.click(within(diff).getByRole('button', { name: 'Comment on line 3' }))
    await user.keyboard('{Shift>}')
    await user.click(within(diff).getByRole('button', { name: 'Comment on line 2' }))
    await user.keyboard('{/Shift}')

    expect(screen.getByText('Comment on lines 2–3')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Suggest a change' }))
    expect(screen.getByRole('textbox', { name: 'Comment on lines 2–3' })).toHaveValue(
      '```suggestion\nvar size = 2\nvar ttl = 3\n```\n',
    )

    await userEvent.click(screen.getByRole('button', { name: 'Add to review' }))
    expect(screen.getByText('1 line comment go with the review.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on lines 2–3' }), 'Try this.')
    await userEvent.click(screen.getByRole('button', { name: 'Save comment' }))

    await choose('Comment')
    await userEvent.click(await actionButton('Comment'))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({
          action: 'comment',
          comments: [
            {
              path: 'cache/cache.go',
              line: 3,
              side: 'RIGHT',
              startLine: 2,
              startSide: 'RIGHT',
              body: '```suggestion\nvar size = 2\nvar ttl = 3\n```Try this.',
            },
          ],
        }),
      )
    })
  })

  it('deletes and discards line comments, and comments on a removed line', async () => {
    renderAt(<Harness />)

    const diff = await screen.findByRole('table', { name: 'Diff of cache/cache.go' })
    await userEvent.click(within(diff).getByRole('button', { name: 'Comment on line 2' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('button', { name: 'Add to review' })).not.toBeInTheDocument()

    await userEvent.click(within(diff).getByRole('button', { name: 'Comment on old line 2' }))
    expect(screen.queryByRole('button', { name: 'Suggest a change' })).not.toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on old line 2' }), 'Why remove it?')
    await userEvent.click(screen.getByRole('button', { name: 'Add to review' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(screen.queryByText('Why remove it?')).not.toBeInTheDocument()

    await userEvent.click(within(diff).getByRole('button', { name: 'Comment on line 4' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on line 4' }), 'Hm.')
    await userEvent.click(screen.getByRole('button', { name: 'Add to review' }))
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    expect(screen.queryByText('Hm.')).not.toBeInTheDocument()
  })

  it('marks files viewed, and reads a large diff on demand', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        files: [
          reviewFile(),
          reviewFile({ path: 'big.go', patch: '', patchState: 'omitted', level: 'danger', category: 'Workflows' }),
          reviewFile({ path: 'logo.png', patch: '', patchState: 'no_content' }),
          reviewFile({ path: 'huge.go', patch: '', patchState: 'cache_cap' }),
        ],
        totalFiles: 5,
        filesComplete: false,
      }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('GitHub lists only the first 4 of 5 files.')).toBeInTheDocument()
    expect(screen.getByText('GitHub shows no diff for this file (binary or too large).')).toBeInTheDocument()
    expect(screen.getByText(/too large to keep here/)).toBeInTheDocument()

    await userEvent.click(
      within(screen.getByRole('region', { name: 'logo.png' })).getByRole('button', { name: 'Open on GitHub' }),
    )
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7/files')

    await userEvent.click(screen.getByRole('button', { name: 'Show the diff' }))
    await waitFor(() => {
      expect(platform.reviewPatches).toHaveBeenCalledWith(1, review().head, ['big.go'])
    })

    const file = screen.getByRole('region', { name: 'cache/cache.go' })
    await userEvent.click(within(file).getByRole('checkbox', { name: 'Viewed' }))
    expect(within(file).queryByRole('table')).not.toBeInTheDocument()
    expect(within(screen.getByRole('navigation', { name: 'Files' })).getByLabelText('viewed')).toBeInTheDocument()

    await userEvent.click(within(file).getByRole('checkbox', { name: 'Viewed' }))
    await userEvent.click(within(file).getByRole('button', { name: /cache\/cache.go/ }))
    expect(within(file).getByRole('table')).toBeInTheDocument()

    await userEvent.click(
      within(screen.getByRole('navigation', { name: 'Files' })).getByRole('button', { name: /big.go/ }),
    )
  })

  it('names the issues the pull request closes, and opens them on GitHub outside the inbox', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        closes: [
          {
            repo: 'acme-org/example-repo',
            number: 12,
            title: 'Cache misses after restart',
            url: 'https://github.com/acme-org/example-repo/issues/12',
            state: 'OPEN',
            stateReason: '',
          },
          {
            repo: 'acme-org/api',
            number: 3,
            title: 'Retry the upload',
            url: 'https://github.com/acme-org/api/issues/3',
            state: 'CLOSED',
            stateReason: 'NOT_PLANNED',
          },
        ],
        moreCloses: 2,
      }),
    )
    renderAt(<Harness />)

    const closes = await screen.findByRole('region', { name: 'Closes' })
    expect(closes).toHaveTextContent('and 2 more on GitHub')
    const [open, closed] = within(closes).getAllByRole('listitem')
    expect(open, 'an open issue says nothing more').toHaveTextContent(/^#12 Cache misses after restart$/)
    expect(closed).toHaveTextContent(/^acme-org\/api#3 Retry the upload closed as not planned$/)
    await userEvent.click(within(closes).getByRole('button', { name: '#12 Cache misses after restart' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/issues/12')
  })

  it('shows the latest agent session, and uses its words as the review', async () => {
    platform.sessionLastWords.mockResolvedValue({ text: 'The **whole** verdict.', partial: true })
    renderAt(<Harness sessions={[agentSession()]} launch={launch} />)

    expect(await screen.findByText('I need to run the test suite. May I?')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show all' }))
    expect(await screen.findByText('whole')).toBeInTheDocument()
    expect(screen.getByText('Only the start of the message could be read.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Use as review comment' }))
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('The **whole** verdict.')
    expect(await actionButton('Comment')).toBeEnabled()
  })

  it('shows the work on the pull request under what it needs, and opens its sessions', async () => {
    renderAt(<Harness sessions={[agentSession()]} worktree={worktree()} launch={launch} />)

    const pill = await screen.findByRole('button', { name: /Claude session: needs approval/ })
    expect(screen.getByText('worktree')).toBeInTheDocument()

    await userEvent.click(pill)
    expect(screen.getByRole('dialog', { name: 'Agent sessions' })).toBeInTheDocument()
  })

  it('shows no work line on a pull request with no worktree and no session', async () => {
    renderAt(<Harness sessions={[]} launch={launch} />)

    expect(await screen.findByText('Ready to merge')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /session:/ })).not.toBeInTheDocument()
    expect(screen.queryByText('worktree')).not.toBeInTheDocument()
  })

  it('offers the review replies, and opens them in Prompts', async () => {
    const onManageReplies = vi.fn()
    platform.fillReply.mockImplementation((_item, reply) => Promise.resolve(reply === 22 ? 'Update OK.' : 'LGTM!'))
    renderAt(<Harness onManageReplies={onManageReplies} />)

    await choose('Approve')
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Update OK' }))
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('Update OK.')
    })

    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'No reply' }))
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('')

    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Manage replies…' }))
    expect(onManageReplies).toHaveBeenCalledOnce()
  })

  it('reloads a pull request the inbox saw pushed', async () => {
    platform.refreshReview.mockResolvedValue(review({ stale: true }))
    renderAt(<Harness />)

    expect(await screen.findByText('This pull request changed since it was read.')).toBeInTheDocument()
  })

  it('runs an action that needs no review', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [offer({ action: 'update_branch', label: 'Update branch', reviews: false })],
        primary: 'update_branch',
      }),
    )
    platform.actOnReview.mockResolvedValue(reviewResult({ outcome: 'branch_updating', message: 'Updating' }))
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    await userEvent.click(await actionButton('Update branch'))
    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith(expect.objectContaining({ text: 'Updating', tone: 'success' }))
    })
    expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ body: '', comments: [] }))
    expect(onDone, 'a step along the way leaves the sheet open').not.toHaveBeenCalled()
  })

  it('asks Dependabot to rebase, and asks before updating its branch', async () => {
    const warning =
      'Dependabot stops rebasing a pull request once someone else changes its branch. Ask Dependabot to rebase instead to keep it managed.'
    const bot = review({
      author: 'dependabot',
      isBot: true,
      offers: [
        offer({ action: 'comment', label: 'Comment' }),
        offer({ action: 'rebase_bot', label: 'Ask Dependabot to rebase', reviews: false }),
        offer({
          action: 'update_branch',
          label: 'Update branch',
          reviews: false,
          confirm: true,
          warnings: [warning],
        }),
      ],
      primary: 'comment',
    })
    platform.refreshReview.mockResolvedValue(bot)
    // Asking Dependabot builds the sheet again from the card, asking GitHub nothing.
    platform.rebuildReview.mockResolvedValue(bot)
    platform.actOnReview
      .mockResolvedValueOnce(reviewResult({ outcome: 'asked_bot', message: 'Asked Dependabot to rebase' }))
      .mockResolvedValue(reviewResult({ outcome: 'branch_updating', message: 'Updating' }))
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    // Both wait in the menu while the pull request is neither behind nor in conflict.
    expect(await actionButton('Comment')).toBeInTheDocument()

    // Asking Dependabot is one click, after which the button is the sheet's own again.
    await choose('Ask Dependabot to rebase')
    await userEvent.click(await actionButton('Ask Dependabot to rebase'))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'rebase_bot', accept: false }),
      )
    })
    expect(await actionButton('Comment')).toBeInTheDocument()
    await waitFor(() => {
      expect(platform.rebuildReview).toHaveBeenCalledOnce()
    })
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
    platform.actOnReview.mockClear()

    await choose('Update branch')
    await userEvent.click(await actionButton('Update branch'))

    // Cancel sends nothing.
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Update the branch of #7 with main?' })).getByRole('button', {
        name: 'Cancel',
      }),
    )
    expect(screen.queryByRole('dialog', { name: 'Update the branch of #7 with main?' })).not.toBeInTheDocument()
    expect(platform.actOnReview).not.toHaveBeenCalled()

    await userEvent.click(await actionButton('Update branch'))
    const dialog = screen.getByRole('dialog', { name: 'Update the branch of #7 with main?' })
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()
    expect(within(dialog).getByText(warning)).toBeInTheDocument()
    expect(within(dialog).queryByRole('radio')).not.toBeInTheDocument()

    const confirm = within(dialog).getByRole('button', { name: 'Update branch' })
    expect(confirm).toBeDisabled()
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'I’ve looked, update anyway' }))
    await userEvent.click(confirm)

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'update_branch', accept: true, body: '', comments: [] }),
      )
    })
    expect(onDone).not.toHaveBeenCalled()
  })

  it('only opens the menu when the actions that can run are never the button on their own', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer({
            action: 'comment',
            label: 'Comment',
            enabled: false,
            reason: 'You have a review started on GitHub.',
          }),
          offer({ action: 'rebase_bot', label: 'Ask Dependabot to rebase', reviews: false }),
          offer({
            action: 'update_branch',
            label: 'Update branch',
            reviews: false,
            confirm: true,
            warnings: ['Careful.'],
          }),
        ],
        primary: '',
      }),
    )
    renderAt(<Harness />)

    const choose = await screen.findByRole('button', { name: 'Choose an action' })
    expect(screen.queryByText('Nothing to do here now.')).not.toBeInTheDocument()

    // ⌘↩ runs nothing: there is no action to run until the user picks one.
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(platform.actOnReview).not.toHaveBeenCalled()

    await userEvent.click(choose)
    expect(screen.getByRole('menuitem', { name: 'Comment' })).toBeDisabled()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Ask Dependabot to rebase' }))

    // Picked, it is the button, and runs on a click.
    await userEvent.click(await actionButton('Ask Dependabot to rebase'))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'rebase_bot' }))
    })
  })

  it('asks before any action with warnings, never with merge methods unless it merges', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer({
            action: 'rebase_bot',
            label: 'Ask Dependabot to rebase',
            reviews: false,
            confirm: true,
            warnings: ['It drops your commits.'],
          }),
        ],
        primary: 'rebase_bot',
      }),
    )
    platform.actOnReview.mockResolvedValue(reviewResult({ outcome: 'asked_bot', message: 'Asked' }))
    renderAt(<Harness />)

    await userEvent.click(await actionButton('Ask Dependabot to rebase'))

    const dialog = screen.getByRole('dialog', { name: 'Ask Dependabot to rebase on #7?' })
    expect(within(dialog).queryByRole('radio')).not.toBeInTheDocument()
    expect(within(dialog).queryByText('Merge method')).not.toBeInTheDocument()
    expect(within(dialog).getByText('It drops your commits.')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'I’ve looked, go ahead' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Ask Dependabot to rebase' }))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'rebase_bot', accept: true }))
    })
  })

  it('says when there is nothing to do', async () => {
    platform.refreshReview.mockResolvedValue(review({ offers: [], primary: '' }))
    renderAt(<Harness />)

    expect(await screen.findByText('Nothing to do here now.')).toBeInTheDocument()
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(platform.actOnReview).not.toHaveBeenCalled()
  })

  it('says there is nothing to do when no offer can run', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer({
            action: 'rebase_bot',
            label: 'Ask Dependabot to rebase',
            reviews: false,
            enabled: false,
            reason: 'Wait for it to load from GitHub.',
          }),
        ],
        primary: '',
      }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('Nothing to do here now.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Choose an action' })).not.toBeInTheDocument()
  })

  it('runs nothing before the pull request loads', async () => {
    platform.openReview.mockReturnValue(new Promise(() => undefined))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    renderAt(<Harness />)

    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')
    expect(platform.actOnReview).not.toHaveBeenCalled()
  })

  it('keeps the text when a reply can’t be filled in, and says why', async () => {
    renderAt(<Harness />)

    await choose('Approve')
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(
        'Reviewed and approved. Thanks, @octo-other!',
      )
    })
    platform.fillReply.mockRejectedValue(new Error('The reply is gone'))
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Update OK' }))

    expect(await screen.findByText('Couldn’t fill in the reply: The reply is gone')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(
      'Reviewed and approved. Thanks, @octo-other!',
    )
  })

  it('never lets a default reply that comes after you typed replace what you wrote', async () => {
    const fill = deferred<string>()
    platform.fillReply.mockReturnValue(fill.promise)
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    await choose('Approve')
    await waitFor(() => {
      expect(platform.fillReply).toHaveBeenCalledWith(1, 21)
    })
    const box = screen.getByRole('textbox', { name: 'Your review' })
    await userEvent.type(box, 'Still to say.')

    // The default reply answers only now, after the first keystroke made the text yours.
    await act(async () => {
      fill.resolve('Reviewed and approved. Thanks, @octo-other!')
      await Promise.resolve()
    })

    expect(box).toHaveValue('Still to say.')
    await userEvent.click(await actionButton('Approve'))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(platform.actOnReview).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'approve', body: 'Still to say.' }),
    )
  })
})

// held is #7 with two of its workflow runs held for a maintainer's approval, which the
// sheet may approve, offered in the menu as it is in the bar.
function held(offer = approveRunsOffer()) {
  return review({ unrun: [heldRun('GoFortress', 101), heldRun('CodeQL', 102)], offers: [...review().offers, offer] })
}

// runsBar is the bar that names the held workflow runs.
function runsBar() {
  return screen.findByRole('region', { name: 'Workflow runs awaiting approval' })
}

// queued is #7 once its approved runs started: none held, and their checks queued.
const queued = () =>
  review({
    checks: [{ name: 'lint', workflow: 'GoFortress', state: 'QUEUED', outcome: 'pending', url: '', required: false }],
  })

describe('ReviewSheet with workflow runs held for approval', () => {
  it('names them, approves them from its bar, and stays open, reading again until their checks start', async () => {
    // Fake time runs along with real time, so the queries' own waits still pass.
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    platform.refreshReview.mockResolvedValue(held())
    // GitHub hasn't made the runs' checks on the first read; the next finds them queued.
    platform.readReviewAgain.mockResolvedValueOnce(held()).mockResolvedValue(queued())
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'runs_approved',
        message: 'Approved 2 workflow runs on acme-org/example-repo#7',
        steps: ['Approved GoFortress', 'Approved CodeQL'],
        leftReview: false,
      }),
    )
    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], default: 0, defaultBots: 0 }))
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    const bar = await runsBar()
    expect(bar).toHaveTextContent('2 workflow runs are waiting for approval: GoFortress, CodeQL')
    expect(within(bar).getByRole('button', { name: 'GoFortress' })).toBeInTheDocument()

    await choose('Comment')
    await userEvent.type(screen.getByRole('textbox', { name: 'Your review' }), 'Why?')
    await userEvent.click(within(bar).getByRole('button', { name: 'Approve workflows to run' }))

    expect(platform.actOnReview).toHaveBeenCalledWith({
      itemId: 1,
      action: 'approve_runs',
      head: review().head,
      body: '',
      comments: [],
      method: 'SQUASH',
      accept: false,
    })
    expect(await within(bar).findByRole('status')).toHaveTextContent(
      'Approved 2 workflow runs on acme-org/example-repo#7. Waiting for their checks to start…',
    )
    expect(onDone).not.toHaveBeenCalled()
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('Why?')
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })
    // Between its reads, while it follows the runs, the sheet stays dimmed under the note.
    expect(loadingNote()).toHaveTextContent('Updating from GitHub…')

    act(() => {
      vi.advanceTimersByTime(approvalWait)
    })

    await waitFor(() => {
      expect(within(bar).getByRole('status')).toHaveTextContent(
        /^Approved 2 workflow runs on acme-org\/example-repo#7\.$/,
      )
    })
    expect(platform.readReviewAgain).toHaveBeenCalledTimes(2)
    expect(loadingNote(), 'their checks started, so the follow ended').toBeNull()
    expect(within(bar).queryByRole('button', { name: 'Approve workflows to run' })).not.toBeInTheDocument()

    act(() => {
      vi.advanceTimersByTime(10 * approvalWait)
    })
    expect(platform.readReviewAgain).toHaveBeenCalledTimes(2)
  })

  it('says the progress panel leaves the sheet open', async () => {
    const finish = deferred<ReviewResult>()
    platform.refreshReview.mockResolvedValue(held())
    platform.actOnReview.mockReturnValue(finish.promise)
    renderAt(<Harness />)

    await userEvent.click(within(await runsBar()).getByRole('button', { name: 'Approve workflows to run' }))

    const panel = await screen.findByRole('heading', { name: 'Approve workflows to run acme-org/example-repo#7' })
    expect(panel.closest('[role="status"]')).toHaveTextContent('the sheet stays open once it’s done')

    act(() => {
      finish.resolve(
        reviewResult({ outcome: 'runs_approved', message: 'Approved 2 workflow runs on acme-org/example-repo#7' }),
      )
    })
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: /^Approve workflows to run/ })).not.toBeInTheDocument()
    })
  })

  it('says why the user can’t approve them, in place of the button', async () => {
    platform.refreshReview.mockResolvedValue(
      held(
        approveRunsOffer({
          enabled: false,
          reason: 'Only people with write access to the repository can approve its workflow runs.',
        }),
      ),
    )
    renderAt(<Harness />)

    const bar = await runsBar()
    expect(bar).toHaveTextContent('Only people with write access to the repository can approve its workflow runs.')
    expect(within(bar).queryByRole('button', { name: 'Approve workflows to run' })).not.toBeInTheDocument()
  })

  it('asks first when the pull request changes its workflows', async () => {
    const warning = 'It changes workflow files, and these runs would use its versions of them.'
    platform.refreshReview.mockResolvedValue(held(approveRunsOffer({ confirm: true, warnings: [warning] })))
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'runs_approved', message: 'Approved 2 workflow runs on acme-org/example-repo#7' }),
    )
    renderAt(<Harness />)

    await userEvent.click(within(await runsBar()).getByRole('button', { name: 'Approve workflows to run' }))

    const dialog = screen.getByRole('dialog', { name: 'Approve 2 workflow runs on #7?' })
    expect(dialog).toHaveTextContent('GitHub runs GoFortress, CodeQL on commit aaaaaaa')
    expect(within(dialog).getByText(warning)).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Approve and run' })).toBeDisabled()

    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'I’ve looked, approve anyway' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Approve and run' }))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'approve_runs', accept: true }),
      )
    })
  })

  it('shows GitHub’s refusal in its bar, beside the runs to approve on GitHub', async () => {
    platform.refreshReview.mockResolvedValue(held())
    platform.actOnReview.mockRejectedValue(
      new Error(
        'GitHub wouldn’t approve workflow run 101 of acme-org/example-repo: Resource not accessible by integration.',
      ),
    )
    renderAt(<Harness />)

    const bar = await runsBar()
    await userEvent.click(within(bar).getByRole('button', { name: 'Approve workflows to run' }))

    expect(await within(bar).findByRole('alert')).toHaveTextContent('Resource not accessible by integration.')
    expect(screen.getAllByRole('alert')).toHaveLength(1)
    await userEvent.click(within(bar).getByRole('button', { name: 'CodeQL' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/actions/runs/102')
  })

  it('names the runs GitHub still holds after it approved only some', async () => {
    platform.refreshReview.mockResolvedValue(held())
    // GoFortress started; GitHub still holds CodeQL.
    platform.readReviewAgain.mockResolvedValue(
      review({
        unrun: [heldRun('CodeQL', 102)],
        checks: queued().checks,
        offers: [...review().offers, approveRunsOffer()],
      }),
    )
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'runs_approved',
        message:
          'Approved 1 of 2 workflow runs on acme-org/example-repo#7; GitHub refused the rest: GitHub wouldn’t approve it',
        reason: 'GitHub wouldn’t approve it',
      }),
    )
    renderAt(<Harness />)

    const bar = await runsBar()
    await userEvent.click(within(bar).getByRole('button', { name: 'Approve workflows to run' }))

    expect(
      await within(bar).findByText('1 workflow run is still waiting for approval:', { exact: false }),
    ).toHaveTextContent('1 workflow run is still waiting for approval: CodeQL')
    expect(within(bar).getByRole('status')).toHaveTextContent(
      'Approved 1 of 2 workflow runs on acme-org/example-repo#7; GitHub refused the rest: GitHub wouldn’t approve it.',
    )
  })

  it('offers the approval in the menu too, where it runs when picked and is never the button', async () => {
    platform.refreshReview.mockResolvedValue(held())
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'runs_approved', message: 'Approved 2 workflow runs on acme-org/example-repo#7' }),
    )
    renderAt(<Harness />)

    await runsBar()
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    await choose('Approve workflows to run')
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'approve_runs' }))
    })
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
  })

  it('lists the runs GitHub approves only on its site apart, with a link there and no button of their own', async () => {
    // GitHub reports the merge blocked, so the run held on GitHub counts, as its likely
    // blocker.
    platform.refreshReview.mockResolvedValue(
      review({
        unrun: [heldRun('GoFortress', 101), blockedOnGitHub('Auto-merge Trigger', 103)],
        offers: [...review().offers, approveRunsOffer()],
      }),
    )
    renderAt(<Harness />)

    const bar = await runsBar()
    expect(bar).toHaveTextContent('1 workflow run is waiting for approval: GoFortress')
    expect(bar).toHaveTextContent('1 workflow run is waiting for approval on GitHub: Auto-merge Trigger')
    expect(bar).toHaveTextContent('GitHub reports the merge blocked, so it may be what holds it back.')
    expect(within(bar).getAllByRole('button', { name: 'Approve workflows to run' })).toHaveLength(1)

    await userEvent.click(within(bar).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/actions/runs/103')
  })

  it('offers only the way to GitHub when every held run waits for approval there', async () => {
    // GitHub's API approves neither run, so the sheet offers no approval at all.
    platform.refreshReview.mockResolvedValue(
      review({ unrun: [blockedOnGitHub('Auto-merge Trigger', 103), blockedOnGitHub('PR Management', 104)] }),
    )
    renderAt(<Harness />)

    const bar = await runsBar()
    expect(bar).toHaveTextContent(
      '2 workflow runs are waiting for approval on GitHub: Auto-merge Trigger, PR Management',
    )
    expect(bar).toHaveTextContent('GitHub reports the merge blocked, so they may be what holds it back.')
    expect(bar).not.toHaveTextContent('waiting for approval:')
    expect(within(bar).queryByRole('button', { name: 'Approve workflows to run' })).not.toBeInTheDocument()

    await userEvent.click(within(bar).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7/checks')
  })

  it('says in a note when GitHub approves a run only on its site, and lists it there from then on', async () => {
    platform.refreshReview.mockResolvedValue(
      review({ unrun: [heldRun('Auto-merge Trigger', 103)], offers: [...review().offers, approveRunsOffer()] }),
    )
    // The sheet's service remembers the refusal, so the read after it lists the run as
    // waiting on GitHub, and offers nothing.
    platform.readReviewAgain.mockResolvedValue(review({ unrun: [heldOnGitHub('Auto-merge Trigger', 103)] }))
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'runs_on_github',
        message: 'Auto-merge Trigger can only be approved on GitHub',
        steps: ['Auto-merge Trigger can only be approved on GitHub'],
        leftReview: false,
      }),
    )
    const onDone = vi.fn()
    renderAt(<Harness onDone={onDone} />)

    const bar = await runsBar()
    await userEvent.click(within(bar).getByRole('button', { name: 'Approve workflows to run' }))

    expect(await within(bar).findByRole('status')).toHaveTextContent(
      /^Auto-merge Trigger can only be approved on GitHub\.$/,
    )
    // GitHub doesn't report the merge blocked, so the run no longer counts: the checks list
    // names it quietly.
    expect(await screen.findByRole('list', { name: 'Workflow runs that don’t count' })).toHaveTextContent(
      'Auto-merge Trigger · held on GitHub · Open on GitHub',
    )
    expect(bar).not.toHaveTextContent('waiting for approval on GitHub')
    expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    expect(within(bar).queryByRole('button', { name: 'Approve workflows to run' })).not.toBeInTheDocument()
    expect(within(bar).queryByRole('alert')).not.toBeInTheDocument()
    expect(onDone).not.toHaveBeenCalled()
  })

  it('shows no bar on a pull request no longer open', async () => {
    platform.openReview.mockResolvedValue(held())
    platform.refreshReview.mockResolvedValue({ ...held(), state: 'MERGED' })
    renderAt(<Harness />)

    expect(await screen.findByText('Adds a cache in front of the widget store.')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Workflow runs awaiting approval' })).not.toBeInTheDocument()
    })
  })
})

// IgnoringHarness is the sheet with the window's ignored workflows, kept as App keeps them:
// save stores a list, and the sheet sees it once stored.
function IgnoringHarness({
  initial = [],
  save,
  ...props
}: HarnessProps & { initial?: string[]; save: (names: string[]) => Promise<Result<Settings>> }) {
  const [names, setNames] = useState(initial)

  return (
    <Harness
      {...props}
      ignoring={{
        names,
        save: async (next) => {
          const result = await save(next)

          if (result.ok) {
            setNames(result.data.ignoredWorkflows)
          }

          return result
        },
      }}
    />
  )
}

// stores is a save of the ignored workflows the backend takes.
function stores() {
  return vi.fn((names: string[]) =>
    Promise.resolve<Result<Settings>>({ ok: true, data: settings({ ignoredWorkflows: names }) }),
  )
}

// quietRuns is the checks list's lines of the held runs that don't count.
function quietRuns() {
  return screen.findByRole('list', { name: 'Workflow runs that don’t count' })
}

describe('ReviewSheet with held runs that don’t count', () => {
  it('reads as ready to merge, with no bar, and names a run held on GitHub quietly under the checks', async () => {
    // The owner's case: 23 checks passed on a fork's pull request, and the run a review
    // started, which GitHub holds and approves only on its site.
    platform.refreshReview.mockResolvedValue(review({ unrun: [heldOnGitHub('Auto-merge Trigger', 103)] }))
    renderAt(<Harness />)

    const quiet = await quietRuns()
    expect(within(quiet).getByRole('listitem')).toHaveTextContent(
      /^Auto-merge Trigger · held on GitHub · Open on GitHub$/,
    )
    expect(within(sheet()).getByText('Ready to merge')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Workflow runs awaiting approval' })).not.toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Workflow runs with no check' })).not.toBeInTheDocument()

    await userEvent.click(within(quiet).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/actions/runs/103')
  })

  it('keeps the bar while GitHub reports the merge blocked', async () => {
    platform.refreshReview.mockResolvedValue(review({ unrun: [blockedOnGitHub('Auto-merge Trigger', 103)] }))
    renderAt(<IgnoringHarness save={stores()} />)

    const bar = await runsBar()
    expect(bar).toHaveTextContent('1 workflow run is waiting for approval on GitHub: Auto-merge Trigger')
    expect(bar).toHaveTextContent('GitHub reports the merge blocked, so it may be what holds it back.')
    expect(within(bar).getByRole('button', { name: 'Ignore this workflow' })).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Workflow runs that don’t count' })).not.toBeInTheDocument()
  })

  it('ignores a held run’s workflow, builds the sheet again from what it read, and undoes it', async () => {
    const save = stores()
    const onToast = vi.fn()
    const held = heldOnGitHub('Auto-merge Trigger', 103)

    platform.refreshReview.mockResolvedValue(review({ unrun: [held] }))
    platform.rebuildReview.mockResolvedValue(review({ unrun: [held] }))
    renderAt(<IgnoringHarness save={save} onToast={onToast} />)

    await userEvent.click(within(await quietRuns()).getByRole('button', { name: 'Ignore this workflow' }))

    expect(save).toHaveBeenCalledWith(['Auto-merge Trigger'])
    await waitFor(() => {
      expect(platform.rebuildReview).toHaveBeenCalledWith(1)
    })
    expect(within(await quietRuns()).getByRole('listitem')).toHaveTextContent(
      /^Auto-merge Trigger · held on GitHub · Open on GitHub · ignored$/,
    )
    expect(platform.readReviewAgain).not.toHaveBeenCalled()

    expect(onToast).toHaveBeenCalledWith(
      expect.objectContaining({
        text: 'Ignoring Auto-merge Trigger',
        detail: 'Its held runs no longer count. Settings → Reviewing lists it.',
        tone: 'success',
      }),
    )

    const [[toast]] = onToast.mock.calls as [[{ undo: () => void }]]

    act(() => {
      toast.undo()
    })
    expect(save).toHaveBeenLastCalledWith([])
    await waitFor(() => {
      expect(platform.rebuildReview).toHaveBeenCalledTimes(2)
    })
  })

  it('ignores a run the user could approve from the bar, which then names it quietly', async () => {
    const save = stores()
    const preview = heldRun('Deploy Preview', 101)

    platform.refreshReview.mockResolvedValue(
      review({
        unrun: [preview],
        offers: [...review().offers, approveRunsOffer()],
        readiness: { state: 'unstable', sentence: 'Ready to merge · 1 workflow run awaiting approval', needs: [] },
      }),
    )
    platform.rebuildReview.mockResolvedValue(review({ unrun: [{ ...preview, ignored: true }] }))
    renderAt(<IgnoringHarness save={save} />)

    const bar = await runsBar()
    await userEvent.click(within(bar).getByRole('button', { name: 'Ignore this workflow' }))

    expect(save).toHaveBeenCalledWith(['Deploy Preview'])
    expect(within(await quietRuns()).getByRole('listitem')).toHaveTextContent(
      /^Deploy Preview · held for approval · Open on GitHub · ignored$/,
    )
    expect(screen.queryByRole('region', { name: 'Workflow runs awaiting approval' })).not.toBeInTheDocument()
    expect(within(sheet()).getByText('Ready to merge')).toBeInTheDocument()
  })

  it('names each workflow to ignore when the bar holds several, leaving out those already ignored', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        unrun: [heldRun('Deploy Preview', 101), heldRun('Lint', 102), heldRun('Lint', 104)],
        offers: [...review().offers, approveRunsOffer()],
      }),
    )
    const { unmount } = renderAt(<IgnoringHarness save={stores()} />)

    const ignoreButtons = async () =>
      within(await runsBar())
        .getAllByRole('button', { name: /^Ignore/ })
        .map((b) => b.textContent)

    expect(await ignoreButtons()).toEqual(['Ignore Deploy Preview', 'Ignore Lint'])

    unmount()
    renderAt(<IgnoringHarness save={stores()} initial={['Lint']} />)

    expect(await ignoreButtons()).toEqual(['Ignore this workflow'])
  })

  it('says when the ignored workflows can’t be stored', async () => {
    const onToast = vi.fn()

    platform.refreshReview.mockResolvedValue(review({ unrun: [heldOnGitHub('Auto-merge Trigger', 103)] }))
    renderAt(
      <IgnoringHarness save={() => Promise.resolve({ ok: false, error: 'database is locked' })} onToast={onToast} />,
    )

    await userEvent.click(within(await quietRuns()).getByRole('button', { name: 'Ignore this workflow' }))

    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith({
        text: 'Couldn’t ignore Auto-merge Trigger',
        detail: 'database is locked',
        tone: 'error',
      })
    })
    expect(platform.rebuildReview).not.toHaveBeenCalled()
  })

  it('offers to ignore nothing outside the window', async () => {
    platform.refreshReview.mockResolvedValue(review({ unrun: [heldOnGitHub('Auto-merge Trigger', 103)] }))
    renderAt(<Harness />)

    expect(within(await quietRuns()).queryByRole('button', { name: /^Ignore/ })).not.toBeInTheDocument()
  })
})

describe('selectedAction', () => {
  it('keeps the chosen action while it is offered and enabled', () => {
    const r = review()

    expect(selectedAction(r, '')).toBe('approve_merge')
    expect(selectedAction(r, 'comment')).toBe('comment')
    expect(selectedAction(r, 'rebase_bot')).toBe('approve_merge')
    expect(selectedAction(review({ offers: [offer({ enabled: false })] }), 'approve')).toBe('approve_merge')
  })

  it('never keeps a close, which runs only from the menu, even one offered and enabled', () => {
    expect(selectedAction(review(), 'close')).toBe('approve_merge')
    expect(selectedAction(review({ offers: [closeOffer()], primary: 'close' }), 'close')).toBe('')
  })

  it('never keeps asking for your review again, which runs only from the menu or the strip', () => {
    const again = review({ offers: [offer(), rerequestOffer()], primary: 'approve' })

    expect(selectedAction(again, 'rerequest_review')).toBe('approve')
    expect(selectedAction(review({ offers: [rerequestOffer()], primary: '' }), 'rerequest_review')).toBe('')
  })

  it('never keeps approving held runs, which runs only from the menu or the bar', () => {
    expect(selectedAction(held(), 'approve_runs')).toBe('approve_merge')
    expect(selectedAction(review({ offers: [approveRunsOffer()], primary: '' }), 'approve_runs')).toBe('')
  })
})

describe('ReviewSheet reading again what it shows', () => {
  // updating is the note that the body is being read again, or null.
  const updating = () => screen.queryByText('Updating from GitHub…')?.closest('[role="status"]') ?? null

  it('dims the copy it read before while the opening read runs, saying when it was read', async () => {
    platform.openReview.mockResolvedValue(review({ body: 'Adds a **cache**.', fetchedAt: '2026-06-15T11:46:00Z' }))
    const answer = deferred<Review>()
    platform.refreshReview.mockReturnValueOnce(answer.promise)
    renderAt(<Harness />)

    const shown = await screen.findByText('cache')

    expect(updating()).toHaveTextContent('Updating from GitHub…showing what was read 14m ago')
    expect(shown.closest('[aria-busy]')).toHaveAttribute('aria-busy', 'true')
    expect(shown.closest('.refresh-dim'), 'what it shows dims').not.toBeNull()
    const title = screen.getByRole('heading', { name: 'Add the widget cache' })

    expect(title.closest('.refresh-dim'), 'the header never').toBeNull()

    act(() => {
      answer.resolve(review({ body: 'Adds a **faster cache**.' }))
    })

    const fresh = await screen.findByText('faster cache')

    expect(updating(), 'the read answered').toBeNull()
    expect(fresh.closest('[aria-busy]')).toHaveAttribute('aria-busy', 'false')
    expect(fresh.closest('.refresh-dim')).toBeNull()
  })

  it('dims it again for a read you ask for', async () => {
    platform.refreshReview.mockResolvedValueOnce(review({ body: 'Adds a **cache**.' }))
    renderAt(<Harness />)

    expect(await screen.findByText('cache')).toBeInTheDocument()
    expect(updating(), 'nothing is read now').toBeNull()

    const answer = deferred<Review>()
    platform.readReviewAgain.mockReturnValueOnce(answer.promise)
    await userEvent.click(screen.getByRole('button', { name: 'Read it from GitHub again' }))

    expect(updating()).toHaveTextContent('showing what was read 1m ago')

    act(() => {
      answer.resolve(review({ body: 'Adds a **faster cache**.' }))
    })

    expect(await screen.findByText('faster cache')).toBeInTheDocument()
    expect(updating()).toBeNull()
  })

  it('dims its placeholders too, before it has any copy, under a note that names the pull request', () => {
    platform.openReview.mockReturnValue(new Promise(() => undefined))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    renderAt(<Harness />)

    expect(loadingNote()).toHaveTextContent('Reading acme-org/example-repo#7 from GitHub…')
    expect(updating(), 'nothing was read to be updated').toBeNull()
    expect(document.querySelector('.skeleton')?.closest('.refresh-dim')).not.toBeNull()
    expect(screen.queryByRole('region', { name: 'Reading from GitHub' }), 'one loading look, never two').toBeNull()
  })
})

describe('ReviewSheet changing a draft', () => {
  // ownDraft is the user's own draft, whose button marks it ready for review.
  const ownDraft = () =>
    review({
      mine: true,
      draft: true,
      readiness: { state: 'draft', sentence: 'Draft', needs: [] },
      offers: [readyOffer(), offer({ action: 'comment', label: 'Comment' }), closeOffer()],
      primary: 'mark_ready',
    })

  it('makes Ready for review the button of your own draft, its text empty, asking first what it does', async () => {
    platform.refreshReview.mockResolvedValue(ownDraft())
    renderAt(<Harness confirmPosts />)

    const button = await actionButton('Ready for review')

    expect(screen.getByRole('textbox', { name: 'Your review' }), 'no default reply goes with it').toHaveValue('')
    await userEvent.click(button)

    const asked = within(await screen.findByRole('dialog', { name: 'Mark #7 ready for review?' }))

    expect(
      asked.getByText(
        'This marks acme-org/example-repo#7 ready for review on GitHub: it’s no longer a draft, and GitHub asks for the reviews its rules ask for.',
      ),
    ).toBeInTheDocument()
    expect(asked.queryByRole('group', { name: 'What is posted' }), 'no comment goes with it').toBeNull()

    await userEvent.click(asked.getByRole('button', { name: 'Ready for review' }))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'mark_ready', body: '' }))
    })
  })

  it('posts what you write as a comment first, and says so', async () => {
    platform.refreshReview.mockResolvedValue(ownDraft())
    renderAt(<Harness confirmPosts />)

    await userEvent.type(await screen.findByRole('textbox', { name: 'Your review' }), 'Ready for a look.')
    await userEvent.click(await actionButton('Ready for review'))

    const asked = within(await screen.findByRole('dialog', { name: 'Mark #7 ready for review?' }))

    expect(asked.getByText(/Your comment below goes first\.$/)).toBeInTheDocument()
    expect(asked.getByRole('group', { name: 'What is posted' })).toHaveTextContent('Ready for a look.')

    await userEvent.click(asked.getByRole('button', { name: 'Ready for review' }))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'mark_ready', body: 'Ready for a look.' }),
      )
    })
  })

  it('converts one back to a draft from the menu alone, never sending the default reply', async () => {
    const base = review()

    platform.refreshReview.mockResolvedValue(
      review({ offers: [...base.offers.slice(0, -1), draftOffer(), closeOffer()] }),
    )
    renderAt(<Harness confirmPosts />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })

    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    expect(await actionButton('Approve & squash-merge'), 'never the button').toBeInTheDocument()

    await choose('Convert to draft')

    const asked = within(await screen.findByRole('dialog', { name: 'Convert #7 to a draft?' }))

    expect(
      asked.getByText(
        'This turns acme-org/example-repo#7 back into a draft on GitHub: it can’t merge until it’s marked ready again.',
      ),
    ).toBeInTheDocument()
    expect(asked.queryByRole('group', { name: 'What is posted' }), 'the approval’s reply isn’t its words').toBeNull()

    await userEvent.click(asked.getByRole('button', { name: 'Convert to draft' }))
    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'convert_to_draft', body: '' }),
      )
    })
  })

  it('stays open once marked ready, reads it again, and moves the button on to the merge', async () => {
    platform.refreshReview.mockResolvedValue(ownDraft())
    // Marked ready, it reads as ready to merge.
    platform.readReviewAgain.mockResolvedValue(
      review({
        mine: true,
        offers: [mergeOffer(), offer({ action: 'comment', label: 'Comment' }), draftOffer(), closeOffer()],
        primary: 'merge_now',
      }),
    )
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'marked_ready',
        message: 'Marked acme-org/example-repo#7 ready for review',
        steps: ['Marked ready for review'],
        leftReview: false,
      }),
    )
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    const file = await screen.findByRole('region', { name: 'cache/cache.go' })
    await userEvent.click(within(file).getByRole('checkbox', { name: 'Viewed' }))
    await userEvent.click(await actionButton('Ready for review'))

    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith({
        text: 'Marked acme-org/example-repo#7 ready for review',
        detail: 'Add the widget cache',
        tone: 'success',
      })
    })
    expect(onDone, 'a step along the way leaves the sheet open').not.toHaveBeenCalled()
    expect(await actionButton('Squash-merge')).toBeInTheDocument()
    expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    expect(
      within(screen.getByRole('navigation', { name: 'Files' })).getByLabelText('viewed'),
      'the files marked as viewed stay so',
    ).toBeInTheDocument()
  })

  it('changes it at once without the setting', async () => {
    platform.refreshReview.mockResolvedValue(ownDraft())
    renderAt(<Harness />)

    await userEvent.click(await actionButton('Ready for review'))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'mark_ready' }))
    })
    expect(screen.queryByRole('dialog', { name: /ready for review\?$/ })).toBeNull()
  })
})

describe('ReviewSheet asking before posting', () => {
  it('asks before a review posts, showing the text it sends, and sends it only once confirmed', async () => {
    platform.refreshReview.mockResolvedValue(review())
    renderAt(<Harness confirmPosts />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })

    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))

    let asked = within(await screen.findByRole('dialog', { name: 'Approve on #7?' }))

    expect(asked.getByText(/This sends your review to acme-org\/example-repo#7 on GitHub/)).toBeInTheDocument()
    expect(asked.getByRole('group', { name: 'What is posted' })).toHaveTextContent(
      'Reviewed and approved. Thanks, @octo-other!',
    )

    await userEvent.click(asked.getByRole('button', { name: 'Cancel' }))
    expect(platform.actOnReview, 'Cancel posts nothing').not.toHaveBeenCalled()

    await userEvent.click(await actionButton('Approve'))
    asked = within(await screen.findByRole('dialog', { name: 'Approve on #7?' }))
    await userEvent.click(asked.getByRole('button', { name: 'Approve' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'approve', body: 'Reviewed and approved. Thanks, @octo-other!' }),
      )
    })
  })

  it('shows the text a merge posts in its own question', async () => {
    platform.refreshReview.mockResolvedValue(review())
    renderAt(<Harness confirmPosts />)

    const box = await screen.findByRole('textbox', { name: 'Your review' })

    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.click(await actionButton('Approve & squash-merge'))

    const merging = within(await screen.findByRole('dialog', { name: 'Approve and merge #7 into main?' }))

    expect(merging.getByRole('group', { name: 'What is posted' })).toHaveTextContent(
      'Reviewed and approved. Thanks, @octo-other!',
    )
    expect(screen.queryByRole('dialog', { name: /^Approve & squash-merge on/ }), 'one question, not two').toBeNull()
  })

  it('asks nothing more without the setting', async () => {
    platform.refreshReview.mockResolvedValue(review())
    renderAt(<Harness />)

    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'approve' }))
    })
  })
})

describe('ReviewSheet with a fix pass', () => {
  // told is what the author of pull request 7 was told: the comment, and the checklist in the
  // description.
  const told = {
    state: 'told' as const,
    commentUrl: 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9',
    inBody: true,
    problem: '',
  }

  it('recommends the review above the tabs, and the Fix tab lists the pass, never remembered as the tab', async () => {
    platform.refreshReview.mockResolvedValue(review())
    const onTab = vi.fn()

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve_with_notes', { notice: told, canTell: false })])}>
        <Harness onTab={onTab} />
      </FixesContext>,
    )

    const banner = within(await screen.findByRole('region', { name: 'Fix' }))
    expect(banner.getByText('Recommended: Approve with notes.')).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Fix 2/3' })).toHaveAttribute('aria-selected', 'false')

    await userEvent.click(banner.getByRole('button', { name: 'Show the fix' }))

    expect(screen.getByRole('tab', { name: 'Fix 2/3' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('heading', { name: 'Fixed 2 of 3' })).toBeInTheDocument()
    expect(banner.queryByRole('button', { name: 'Show the fix' })).not.toBeInTheDocument()
    expect(onTab).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('tab', { name: /^Files/ }))
    expect(onTab).toHaveBeenCalledExactlyOnceWith('files')
  })

  it('starts Your review on the approval with notes a pass recommends, the one button that sends it, asking first', async () => {
    platform.refreshReview.mockResolvedValue(review())
    const pass = ratedFixPass('approve_with_notes', { notice: told, canTell: false })

    renderAt(
      <FixesContext value={itemFixes([pass])}>
        <Harness />
      </FixesContext>,
    )

    const banner = within(await screen.findByRole('region', { name: 'Fix' }))
    const box = screen.getByRole('textbox', { name: 'Your review' })
    const text =
      'Reviewed and approved. Thanks, @octo-other!\n\nOne small thing for later, not blocking:\n\n- Split the cache file: a follow-up'

    await waitFor(() => {
      expect(box, 'the reply, with what the pass left as a note').toHaveValue(text)
    })
    expect(banner.getByText(/Your review approves, noting it\./)).toBeInTheDocument()
    expect(banner.queryByRole('button', { name: /Approve/ }), 'no second place to send it').not.toBeInTheDocument()

    await userEvent.click(await actionButton('Approve with notes'))

    // It asks every time, Confirm before posting or not, starting on Your review's text and
    // the approval alone.
    const asked = within(await screen.findByRole('dialog', { name: 'Approve #7?' }))
    expect(asked.getByRole('radio', { name: /^Your review/ })).toBeChecked()
    expect(asked.getByRole('radio', { name: /^Just approve/ })).toBeChecked()
    expect(asked.getByRole('group', { name: 'What is posted' })).toHaveTextContent('Split the cache file')
    expect(platform.actOnReview, 'nothing goes before the answer').not.toHaveBeenCalled()
    await userEvent.click(asked.getByRole('button', { name: 'Approve with notes' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith({
        itemId: 1,
        action: 'approve',
        head: review().head,
        body: text,
        comments: [],
        method: 'SQUASH',
        accept: false,
      })
    })
  })

  it('sends the fix’s checklist with the approval, and merges after it, when chosen', async () => {
    platform.refreshReview.mockResolvedValue(review())
    const pass = ratedFixPass('approve', {
      notice: told,
      canTell: false,
      text: '- [x] Nil map write in `cache.Put` (1a2b3c4)\n- [x] No test for the empty key (5e6f7a8)\n',
    })
    const sent =
      'Thanks for the work on this, @octo-other, it’s approved. I fixed 2 things here on the branch myself, listed below.\n\n' +
      '- [x] Nil map write in `cache.Put` (1a2b3c4)\n- [x] No test for the empty key (5e6f7a8)'

    renderAt(
      <FixesContext value={itemFixes([pass])}>
        <Harness />
      </FixesContext>,
    )

    await userEvent.click(await actionButton('Approve'))
    const asked = within(await screen.findByRole('dialog', { name: 'Approve #7?' }))

    // The choice previews the line that tells the author, above the checklist.
    await userEvent.click(asked.getByRole('radio', { name: /^The fix’s checklist.*@octo-other, it’s approved/ }))
    expect(asked.getByRole('group', { name: 'What is posted' })).toHaveTextContent('Nil map write in `cache.Put`')
    // The sheet offers a merge now (the fixture's default method, squash), never auto-merge,
    // which it doesn't offer here.
    expect(asked.queryByRole('radio', { name: /^Merge when ready/ })).not.toBeInTheDocument()
    await userEvent.click(asked.getByRole('radio', { name: /^Squash-merge now/ }))
    await userEvent.click(asked.getByRole('button', { name: 'Approve & squash-merge' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'approve_merge', body: sent, method: 'SQUASH', accept: false }),
      )
    })
  })

  it('holds a merge after the approval until its warnings are accepted, and offers auto-merge', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        offers: [
          offer(),
          offer({ action: 'approve_auto_merge', label: 'Approve & auto-merge', confirm: true }),
          offer({
            action: 'approve_merge',
            label: 'Approve & squash-merge',
            confirm: true,
            warnings: ['It changes sensitive files: Workflows.'],
          }),
          offer({ action: 'comment', label: 'Comment' }),
        ],
        primary: 'approve_merge',
      }),
    )

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    await userEvent.click(await actionButton('Approve'))
    const asked = within(await screen.findByRole('dialog', { name: 'Approve #7?' }))

    await userEvent.click(asked.getByRole('radio', { name: /^Squash-merge now/ }))
    expect(asked.getByRole('button', { name: 'Approve & squash-merge' })).toBeDisabled()
    await userEvent.click(asked.getByRole('radio', { name: /^Merge when ready/ }))
    await userEvent.click(asked.getByRole('button', { name: 'Approve & auto-merge' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'approve_auto_merge', accept: false }),
      )
    })
  })

  it('keeps the approval a pass recommends when its checklist becomes the text', async () => {
    platform.refreshReview.mockResolvedValue(review())
    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], default: 0, defaultBots: 0 }))
    const pass = ratedFixPass('approve', { notice: told, canTell: false })

    renderAt(
      <FixesContext value={itemFixes([pass])}>
        <Harness />
      </FixesContext>,
    )

    await userEvent.click(await screen.findByRole('tab', { name: /^Fix/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Use the checklist as your review' }))

    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(pass.text)
    expect(await actionButton('Approve'), 'never a comment in its place').toBeInTheDocument()
  })

  it('folds its notices into one line, and hides them for the pull request until they change', async () => {
    // Held runs, a branch behind its base, and the pass: three notices.
    const busy = (behindBy: number) =>
      review({
        behind: true,
        behindBy,
        unrun: [heldRun('GoFortress', 101)],
        offers: [...review().offers, updateBranchOffer(), approveRunsOffer()],
      })
    platform.refreshReview.mockResolvedValue(busy(2))
    platform.readReviewAgain.mockResolvedValue(busy(5))

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    // The pass first, the rest behind the toggle.
    const fold = await screen.findByRole('group', { name: 'Notices' })
    expect(within(fold).getByRole('region', { name: 'Fix' })).toBeInTheDocument()
    expect(within(fold).queryByRole('region', { name: 'Behind its base' })).not.toBeInTheDocument()
    await userEvent.click(within(fold).getByRole('button', { name: '2 more' }))
    expect(within(fold).getByRole('region', { name: 'Workflow runs awaiting approval' })).toBeInTheDocument()
    expect(within(fold).getByRole('region', { name: 'Behind its base' })).toBeInTheDocument()

    // Closed, they stay closed for the pull request, stepping away and back included, and
    // the row of tabs offers them again.
    await userEvent.click(within(fold).getByRole('button', { name: 'Hide these notices' }))
    expect(screen.queryByRole('group', { name: 'Notices' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /^Next/ }))
    await userEvent.click(screen.getByRole('button', { name: /^Previous/ }))
    expect(await screen.findByRole('button', { name: 'Show 3 notices' })).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Notices' })).not.toBeInTheDocument()

    // Once one says something else, they come back.
    await userEvent.click(screen.getByRole('button', { name: 'Read it from GitHub again' }))
    expect(await screen.findByRole('group', { name: 'Notices' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show 3 notices' })).not.toBeInTheDocument()

    // And the button brings closed ones back at once.
    await userEvent.click(screen.getByRole('button', { name: 'Hide these notices' }))
    await userEvent.click(screen.getByRole('button', { name: 'Show 3 notices' }))
    expect(screen.getByRole('group', { name: 'Notices' })).toBeInTheDocument()
  })

  it('lets the user choose another review, whose notes follow it, and keeps their own words', async () => {
    platform.refreshReview.mockResolvedValue(review())

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve_with_notes', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    const box = await screen.findByRole('textbox', { name: 'Your review' })

    await waitFor(() => {
      expect(box).toHaveDisplayValue(/One small thing for later, not blocking:/)
    })

    await choose('Comment')
    await waitFor(() => {
      expect(box, 'a comment carries no notes').toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    expect(
      within(screen.getByRole('region', { name: 'Fix' })).queryByText(/Your review approves/),
    ).not.toBeInTheDocument()

    await choose('Request changes')
    await waitFor(() => {
      expect(box).toHaveDisplayValue(/Not blocking:\n\n- Split the cache file: a follow-up/)
    })

    await userEvent.clear(box)
    await userEvent.type(box, 'My own words.')
    await choose('Approve with notes')
    expect(box, 'the user’s own words stay as they wrote them').toHaveValue('My own words.')
  })

  it('makes the checklist the review from the Fix tab', async () => {
    platform.refreshReview.mockResolvedValue(review())
    const pass = ratedFixPass('approve_with_notes', { notice: told, canTell: false })

    renderAt(
      <FixesContext value={itemFixes([pass])}>
        <Harness />
      </FixesContext>,
    )

    const banner = within(await screen.findByRole('region', { name: 'Fix' }))

    await userEvent.click(banner.getByRole('button', { name: 'Show the fix' }))
    await userEvent.click(screen.getByRole('button', { name: 'Use the checklist as your review' }))

    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(pass.text)
  })

  it('starts Your review on a request for changes from its own reply, with what blocks the merge', async () => {
    platform.refreshReview.mockResolvedValue(review())
    platform.reviewReplies.mockImplementation((action) =>
      Promise.resolve(
        action === 'request_changes'
          ? replyList({
              replies: [{ id: 31, name: 'Ask for changes', nickname: 'Needs changes', action }],
              default: 31,
            })
          : replyList(),
      ),
    )
    platform.fillReply.mockImplementation((_id, replyId) =>
      Promise.resolve(replyId === 31 ? 'Thanks, @octo-other. A few things need to change.' : 'Reviewed and approved.'),
    )

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('request_changes', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    const text = [
      'Thanks, @octo-other. A few things need to change.',
      '',
      'I fixed 2 things here on the branch myself, ticked at the end of the description.',
      '',
      'Blocking:',
      '',
      '- Rename the API: it breaks callers',
      '',
      'Not blocking:',
      '',
      '- Split the cache file: a follow-up',
    ].join('\n')

    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue(text)
    })

    await userEvent.click(await actionButton('Request changes'))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'request_changes', body: text, head: review().head }),
      )
    })
  })

  it('says the user is done once they approved after the fix, with no merge for them to make', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        yourReview: yourReview({ state: 'APPROVED', at: '2026-06-15T10:00:00Z', since: '', count: 0 }),
        offers: [
          mergeOffer({ enabled: false, reason: 'Your account can’t merge in this repository.' }),
          offer({ action: 'comment', label: 'Comment' }),
        ],
        primary: 'comment',
      }),
    )

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    const banner = within(await screen.findByRole('region', { name: 'Fix' }))

    expect(await banner.findByText('You approved it after the fix: nothing more to do here.')).toBeInTheDocument()
    expect(banner.queryByRole('button', { name: 'Approve…' })).not.toBeInTheDocument()
  })

  it('says it isn’t merged yet while the user approved it and can merge it', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        yourReview: yourReview({ state: 'APPROVED', at: '2026-06-15T10:00:00Z', since: '', count: 0 }),
        offers: [mergeOffer()],
        primary: 'merge_now',
      }),
    )

    renderAt(
      <FixesContext value={itemFixes([ratedFixPass('approve', { notice: told, canTell: false })])}>
        <Harness />
      </FixesContext>,
    )

    const banner = within(await screen.findByRole('region', { name: 'Fix' }))

    expect(await banner.findByText('You approved it after the fix, but it isn’t merged yet.')).toBeInTheDocument()
    expect(banner.queryByText(/nothing more to do here/)).not.toBeInTheDocument()
  })

  it('shows no Fix tab for a pull request with no pass', async () => {
    platform.refreshReview.mockResolvedValue(review())

    renderAt(
      <FixesContext value={itemFixes([fixPass({ number: 99 })])}>
        <Harness />
      </FixesContext>,
    )

    expect(await screen.findByRole('tab', { name: /^Files/ })).toBeInTheDocument()
    expect(screen.queryByRole('tab', { name: /^Fix/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Fix' })).not.toBeInTheDocument()
  })
})

describe('ReviewSheet tabs', () => {
  // tabOf is the sheet's tab named name.
  function tabOf(name: string) {
    return screen.getByRole('tab', { name: new RegExp(`^${name}`) })
  }

  // conversation is the review of pull request 7 with its conversation, in a file of the
  // review's line comment.
  function withConversation(overrides: Parameters<typeof review>[0] = {}) {
    return review({
      files: [reviewFile(), reviewFile({ path: 'cache/widget.go', additions: 500 })],
      totalFiles: 2,
      timeline: reviewTimeline(),
      reviews: [
        {
          author: 'octo-reviewer',
          state: 'CHANGES_REQUESTED',
          url: 'https://github.com/acme-org/example-repo/pull/7#pullrequestreview-1',
          requested: false,
          team: false,
          mine: false,
          bot: false,
          submittedAt: '',
          outdated: false,
        },
        {
          author: 'octo-third',
          state: 'APPROVED',
          url: 'https://github.com/acme-org/example-repo/pull/7#pullrequestreview-9',
          requested: false,
          team: false,
          mine: false,
          bot: false,
          submittedAt: '',
          outdated: false,
        },
      ],
      ...overrides,
    })
  }

  it('counts the files and what people wrote, and opens on the tab last chosen', async () => {
    platform.openReview.mockResolvedValue(withConversation({ fetchedAt: '' }))
    platform.refreshReview.mockReturnValue(new Promise(() => undefined))
    const { unmount } = renderAt(<Harness />)

    expect(await screen.findByRole('tab', { name: 'Files 2' })).toHaveAttribute('aria-selected', 'true')
    expect(tabOf('Comments'), 'blank until the first read').toHaveAccessibleName('Comments')
    unmount()

    platform.openReview.mockResolvedValue(withConversation())
    platform.refreshReview.mockResolvedValue(
      withConversation({ timeline: reviewTimeline({ total: 9, before: 'Y3Vyc29y' }) }),
    )
    renderAt(<Harness tab="comments" />)

    expect(await screen.findByRole('tab', { name: 'Comments 4+' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('region', { name: 'Conversation' })).toBeVisible()
    expect(screen.getByRole('region', { name: 'Conversation' })).not.toContainElement(
      screen.queryByRole('article', { name: 'Description' }),
    )
  })

  it('remembers each tab chosen, and moves between them with the arrows without stepping the list', async () => {
    const onTab = vi.fn()
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness onTab={onTab} />)

    await userEvent.click(await screen.findByRole('tab', { name: 'Comments 4' }))
    expect(onTab).toHaveBeenLastCalledWith('comments')
    expect(screen.getByRole('region', { name: 'Conversation' })).toBeVisible()
    expect(screen.getByRole('table', { name: 'Diff of cache/cache.go', hidden: true })).not.toBeVisible()

    tabOf('Comments').focus()
    await userEvent.keyboard('{ArrowLeft}')

    expect(tabOf('Files')).toHaveAttribute('aria-selected', 'true')
    expect(tabOf('Files')).toHaveFocus()
    expect(onTab).toHaveBeenLastCalledWith('files')
    expect(screen.getByText('1 of 3 in Assigned'), 'the arrow moved between the tabs alone').toBeInTheDocument()
    expect(platform.openReview).not.toHaveBeenCalledWith(3)
  })

  it('keeps a line comment being written while the conversation shows', async () => {
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness />)

    const diff = await screen.findByRole('table', { name: 'Diff of cache/cache.go' })
    await userEvent.click(within(diff).getByRole('button', { name: 'Comment on line 3' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on line 3' }), 'Why three?')

    await userEvent.click(tabOf('Comments'))
    await userEvent.click(tabOf('Files'))

    expect(screen.getByRole('textbox', { name: 'Comment on line 3' })).toHaveValue('Why three?')
  })

  it('shows the file a line comment is on, opening it if it is folded', async () => {
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView')
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness tab="comments" />)

    // A hidden tab's controls have no names, so the file's block is found by its anchor, once
    // React has rendered the hidden tab, which it does after the one shown.
    const conversation = await screen.findByRole('region', { name: 'Conversation' })
    const folded = () => document.getElementById('diff-cache_widget_go')?.querySelector('button[aria-expanded]')
    await waitFor(() => {
      expect(folded(), 'a long diff starts folded').toHaveAttribute('aria-expanded', 'false')
    })

    await userEvent.click(within(conversation).getByRole('button', { name: 'cache/widget.go:12' }))

    expect(tabOf('Files')).toHaveAttribute('aria-selected', 'true')
    expect(folded()).toHaveAttribute('aria-expanded', 'true')
    expect(scrolled.mock.contexts.at(-1)).toHaveAttribute('id', 'diff-cache_widget_go')
  })

  it('shows a reviewer’s review in the conversation, or on GitHub when the sheet has none of it', async () => {
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView')
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness />)

    const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
    await userEvent.click(within(reviewers).getByRole('button', { name: /octo-reviewer/ }))

    expect(tabOf('Comments')).toHaveAttribute('aria-selected', 'true')
    expect(scrolled.mock.contexts.at(-1)).toHaveAttribute('id', 'entry-PRR_1')

    await userEvent.click(within(reviewers).getByRole('button', { name: /octo-third/ }))
    expect(platform.openExternal).toHaveBeenCalledWith(
      'https://github.com/acme-org/example-repo/pull/7#pullrequestreview-9',
    )
  })

  it('changes the reviewers, then builds the sheet again from the card, asking GitHub nothing', async () => {
    const editable = review({
      canEditReviewers: true,
      reviews: [
        {
          author: 'octo-asked',
          state: '',
          url: '',
          requested: true,
          team: false,
          mine: false,
          bot: false,
          submittedAt: '',
          outdated: false,
        },
      ],
    })
    platform.openReview.mockResolvedValue(editable)
    platform.refreshReview.mockResolvedValue(editable)
    platform.rebuildReview.mockResolvedValue(
      review({
        canEditReviewers: true,
        reviews: [
          {
            author: 'octo-member',
            state: '',
            url: '',
            requested: true,
            team: false,
            mine: false,
            bot: false,
            submittedAt: '',
            outdated: false,
          },
        ],
      }),
    )
    platform.editReviewers.mockResolvedValue({ sent: 2, failed: '' })
    renderAt(<Harness />)

    const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
    await waitFor(() => {
      expect(platform.reviewerCandidates).toHaveBeenCalledWith(1)
    })

    await userEvent.click(within(reviewers).getByRole('button', { name: 'Edit reviewers' }))

    const picker = within(await screen.findByRole('dialog', { name: 'Reviewers' }))
    await userEvent.click(picker.getByRole('checkbox', { name: /octo-asked/ }))
    await userEvent.click(picker.getByRole('checkbox', { name: /octo-member/ }))
    await userEvent.click(picker.getByRole('checkbox', { name: /acme-org\/web/ }))

    const reads = platform.readReviewAgain.mock.calls.length + platform.refreshReview.mock.calls.length
    await userEvent.click(picker.getByRole('button', { name: 'Request 2 · Remove 1' }))

    expect(platform.editReviewers).toHaveBeenCalledExactlyOnceWith({
      itemId: 1,
      add: ['octo-member'],
      remove: ['octo-asked'],
      addTeams: ['web'],
      removeTeams: [],
    })
    expect(await within(reviewers).findByText('octo-member')).toBeInTheDocument()
    expect(platform.rebuildReview).toHaveBeenCalledWith(1)
    expect(platform.readReviewAgain.mock.calls.length + platform.refreshReview.mock.calls.length, 'no read').toBe(reads)
    await waitFor(() => {
      expect(platform.reviewerCandidates, 'the picker’s people again, as the edit ranked them').toHaveBeenCalledTimes(2)
    })
  })

  it('says why GitHub didn’t change the reviewers, and reads nothing again', async () => {
    const editable = review({ canEditReviewers: true })
    platform.openReview.mockResolvedValue(editable)
    platform.refreshReview.mockResolvedValue(editable)
    platform.editReviewers.mockRejectedValue(new Error('Your account can’t change this pull request’s reviewers.'))
    renderAt(<Harness />)

    const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
    const chips = within(await within(reviewers).findByRole('group', { name: 'Suggested reviewers' }))
    await userEvent.click(chips.getByRole('button', { name: 'Ask octo-member to review' }))

    expect(await within(reviewers).findByRole('alert')).toHaveTextContent(
      'Your account can’t change this pull request’s reviewers.',
    )
    expect(platform.rebuildReview).not.toHaveBeenCalled()
  })

  it('assigns and unassigns from the summary, then builds the sheet again with no read', async () => {
    const editable = review({ canEditAssignees: true, assignees: [{ login: 'octo-other', mine: false }] })
    platform.openReview.mockResolvedValue(editable)
    platform.refreshReview.mockResolvedValue(editable)
    platform.rebuildReview.mockResolvedValue(
      review({ canEditAssignees: true, assignees: [{ login: 'octo-member', mine: false }] }),
    )
    platform.editAssignees.mockResolvedValue({ sent: 2, failed: '' })
    renderAt(<Harness />)

    const assignees = await screen.findByRole('region', { name: 'Assignees' })
    await waitFor(() => {
      expect(platform.reviewAssigneeCandidates).toHaveBeenCalledWith(1)
    })

    await userEvent.click(within(assignees).getByRole('button', { name: 'Edit assignees' }))

    const picker = within(await screen.findByRole('dialog', { name: 'Assignees' }))
    await userEvent.click(picker.getByRole('checkbox', { name: /^octo-other/ }))
    await userEvent.click(picker.getByRole('checkbox', { name: /^octo-member/ }))

    const reads = platform.readReviewAgain.mock.calls.length + platform.refreshReview.mock.calls.length
    await userEvent.click(picker.getByRole('button', { name: 'Assign 1 · Unassign 1' }))

    expect(platform.editAssignees).toHaveBeenCalledExactlyOnceWith({
      itemId: 1,
      add: ['octo-member'],
      remove: ['octo-other'],
    })
    expect(await within(assignees).findByText('octo-member')).toBeInTheDocument()
    expect(platform.rebuildReview).toHaveBeenCalledWith(1)
    expect(platform.readReviewAgain.mock.calls.length + platform.refreshReview.mock.calls.length, 'no read').toBe(reads)
  })

  it('shows who a pull request is assigned to, with no edits, while the user can’t change them', async () => {
    const shown = review({ assignees: [{ login: 'octo-user', mine: true }] })
    platform.openReview.mockResolvedValue(shown)
    platform.refreshReview.mockResolvedValue(shown)
    renderAt(<Harness />)

    const assignees = await screen.findByRole('region', { name: 'Assignees' })
    expect(assignees).toHaveTextContent('octo-user (you)')
    expect(within(assignees).queryByRole('button', { name: 'Edit assignees' })).not.toBeInTheDocument()
    expect(platform.reviewAssigneeCandidates).not.toHaveBeenCalled()
  })

  it('quotes a comment into the review, as a comment, and focuses it', async () => {
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness tab="comments" />)

    const reply = await screen.findByRole('article', { name: 'octo-other’s comment' })
    await userEvent.click(within(reply).getByRole('button', { name: 'Quote reply' }))

    // The quote goes after the text the review shows, the default reply here.
    const box = screen.getByRole('textbox', { name: 'Your review' })
    expect(box).toHaveValue(
      'Reviewed and approved. Thanks, @octo-other!\n\n> Expiry comes in the next pull request.\n\n',
    )
    expect(box).toHaveFocus()
    expect(await actionButton('Comment')).toBeInTheDocument()
  })

  it('marks what is new since the last visit, and scrolls to it once the conversation shows', async () => {
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView')
    platform.openReview.mockResolvedValue(withConversation({ lastSeenAt: '2026-06-15T10:30:00Z' }))
    platform.refreshReview.mockResolvedValue(withConversation({ lastSeenAt: '2026-06-15T10:30:00Z' }))
    renderAt(<Harness />)

    expect(
      await screen.findByRole('separator', { name: 'New since your last visit', hidden: true }),
    ).toBeInTheDocument()
    expect(scrolled, 'nothing scrolls while the conversation is hidden').not.toHaveBeenCalled()

    await userEvent.click(tabOf('Comments'))

    const divider = screen.getByRole('separator', { name: 'New since your last visit' })
    expect(divider.nextElementSibling).toHaveTextContent('Two things before this merges.')
    expect(scrolled.mock.contexts).toContain(divider)
  })

  it('leaves the conversation where its scroll to what is new put it, the first time it shows', async () => {
    const scrolls = scrollLog()
    platform.openReview.mockResolvedValue(withConversation({ lastSeenAt: '2026-06-15T10:30:00Z' }))
    platform.refreshReview.mockResolvedValue(withConversation({ lastSeenAt: '2026-06-15T10:30:00Z' }))
    renderAt(<Harness />)

    await screen.findByRole('separator', { name: 'New since your last visit', hidden: true })
    await userEvent.click(tabOf('Comments'))

    // The tab has no place of its own yet, so nothing scrolls it back to the top after.
    expect(scrolls.at(-1)).toBe('intoView:separator')
    expect(scrolls).not.toContain('scrollTop=0')
  })

  it('puts a tab back where it was left, and starts the next pull request’s tabs afresh', async () => {
    const scrolls = scrollLog()
    platform.refreshReview.mockResolvedValue(withConversation())
    renderAt(<Harness />)

    const files = await screen.findByRole('main')

    files.scrollTop = 120
    await userEvent.click(tabOf('Comments'))
    await userEvent.click(tabOf('Files'))

    expect(scrolls.at(-1)).toBe('scrollTop=120')

    // On the next pull request, the conversation left on the last one has no place.
    await userEvent.click(tabOf('Comments'))
    await userEvent.click(tabOf('Files'))
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await screen.findByText('2 of 3 in Assigned')
    scrolls.length = 0
    await userEvent.click(tabOf('Comments'))

    expect(scrolls).toEqual([])
  })

  it('reads the entries before the ones shown', async () => {
    platform.refreshReview.mockResolvedValue(
      withConversation({ timeline: reviewTimeline({ total: 5, before: 'Y3Vyc29y' }) }),
    )
    platform.reviewEarlier.mockResolvedValue({
      items: [issueComment({ id: 'IC_0', body: 'The first word.' })],
      total: 5,
      before: '',
    })
    renderAt(<Harness tab="comments" />)

    await userEvent.click(await screen.findByRole('button', { name: 'Show 2 earlier entries' }))

    expect(platform.reviewEarlier).toHaveBeenCalledWith(1, 'Y3Vyc29y')
    expect(await screen.findByText('The first word.')).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Comments 5' })).toBeInTheDocument()
  })

  it('says a conversation with nothing in it holds no comments', async () => {
    renderAt(<Harness tab="comments" />)

    expect(await screen.findByText('No comments yet.')).toBeVisible()
    expect(screen.getByRole('tab', { name: 'Comments 0' })).toBeInTheDocument()
  })
})

describe('ReviewSheet commits', () => {
  const a = 'a'.repeat(40)
  const b = 'b'.repeat(40)
  const c = 'c'.repeat(40)

  // withCommits is pull request 7 with three commits, the user's request for changes on
  // the first.
  function withCommits(overrides: Parameters<typeof review>[0] = {}) {
    return review({
      commits: 3,
      commitList: [
        reviewCommit({ oid: a, headline: 'Add the cache' }),
        reviewCommit({ oid: b, headline: 'Address the review' }),
        reviewCommit({ oid: c, headline: 'Fix the tests' }),
      ],
      yourReview: yourReview({ commit: a, count: 2 }),
      ...overrides,
    })
  }

  it('lists the commits in a third tab, which the window remembers', async () => {
    const onTab = vi.fn()
    platform.refreshReview.mockResolvedValue(withCommits())
    renderAt(<Harness onTab={onTab} />)

    // The tabs draw before either read answers, so wait for their counts.
    await screen.findByRole('tab', { name: 'Commits 3' })
    const tabs = screen.getAllByRole('tab')
    expect(tabs.map((t) => t.textContent)).toEqual(['Files1', 'Comments0', 'Commits3'])

    await userEvent.click(screen.getByRole('tab', { name: 'Commits 3' }))

    expect(onTab).toHaveBeenLastCalledWith('commits')
    // The cached copy counts the commits without listing them: only GitHub's answer does.
    const list = await screen.findByRole('list', { name: 'Commits' })
    expect(list).toBeVisible()
    expect(within(list).getByRole('separator', { name: 'Since your review' })).toBeInTheDocument()
    expect(within(list).getByText('You requested changes')).toBeInTheDocument()
  })

  it('opens on the commits when they were the tab last chosen', async () => {
    platform.refreshReview.mockResolvedValue(withCommits())
    renderAt(<Harness tab="commits" />)

    expect(await screen.findByRole('tab', { name: 'Commits 3' })).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByRole('list', { name: 'Commits' })).toBeVisible()
  })

  it('says how many commits came since your review, and shows them', async () => {
    const onTab = vi.fn()
    platform.refreshReview.mockResolvedValue(withCommits())
    renderAt(<Harness onTab={onTab} />)

    expect(await screen.findByText('2 commits since you requested changes')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show commits' }))

    expect(screen.getByRole('tab', { name: 'Commits 3' })).toHaveAttribute('aria-selected', 'true')
    expect(onTab).toHaveBeenLastCalledWith('commits')
  })

  it('says the branch was rewritten', async () => {
    platform.refreshReview.mockResolvedValue(
      withCommits({ yourReview: yourReview({ commit: 'e'.repeat(40), since: 'rewritten', count: 0 }) }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('The branch was rewritten since you requested changes')).toBeInTheDocument()
  })

  it('asks for your review again from the strip, staying open with the draft, and is never the button', async () => {
    platform.refreshReview.mockResolvedValue(
      withCommits({
        reviewRequested: false,
        offers: [offer({ action: 'comment', label: 'Comment' }), rerequestOffer()],
        primary: 'comment',
      }),
    )
    // The inbox recorded GitHub's answer on the card, which the sheet builds itself again from.
    platform.rebuildReview.mockResolvedValue(
      withCommits({
        reviewRequested: true,
        offers: [
          offer({ action: 'comment', label: 'Comment' }),
          rerequestOffer({ enabled: false, reason: 'GitHub already asks you to review it again.' }),
        ],
        primary: 'comment',
      }),
    )
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'review_rerequested', message: 'Re-requested your review of acme-org/example-repo#7' }),
    )
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    expect(await screen.findByText('2 commits since you requested changes')).toBeInTheDocument()
    expect(await actionButton('Comment')).toBeInTheDocument()
    const box = screen.getByRole('textbox', { name: 'Your review' })
    // The default reply fills the untouched box when it comes; clearing the box before then
    // changes nothing, and the typing would follow the default.
    await waitFor(() => {
      expect(box).toHaveValue('Reviewed and approved. Thanks, @octo-other!')
    })
    await userEvent.clear(box)
    await userEvent.type(box, 'Still to say.')

    await userEvent.click(screen.getByRole('button', { name: 'Re-request my review' }))

    await waitFor(() => {
      expect(onToast).toHaveBeenCalledWith({
        text: 'Re-requested your review of acme-org/example-repo#7',
        detail: 'Add the widget cache',
        tone: 'success',
      })
    })
    expect(onDone, 'a step along the way leaves the sheet open').not.toHaveBeenCalled()
    expect(platform.actOnReview).toHaveBeenCalledTimes(1)
    expect(platform.actOnReview).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'rerequest_review', body: '', comments: [], accept: false }),
    )
    // It builds itself again from the card, asking GitHub nothing.
    expect(await screen.findByText('GitHub already asks you to review it again.')).toBeInTheDocument()
    expect(platform.rebuildReview).toHaveBeenCalledOnce()
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
    expect(screen.getByRole('textbox', { name: 'Your review' })).toHaveValue('Still to say.')
  })

  it('asks for your review again from your own line in Reviewers, always in view', async () => {
    const mine = {
      author: 'octo-user',
      state: 'CHANGES_REQUESTED',
      url: '',
      requested: false,
      team: false,
      mine: true,
      bot: false,
      submittedAt: '2026-06-15T10:00:00Z',
      outdated: false,
    }
    platform.refreshReview.mockResolvedValue(
      withCommits({
        reviews: [mine],
        offers: [offer({ action: 'comment', label: 'Comment' }), rerequestOffer()],
        primary: 'comment',
      }),
    )
    platform.rebuildReview.mockResolvedValue(
      withCommits({
        reviews: [{ ...mine, requested: true }],
        offers: [
          offer({ action: 'comment', label: 'Comment' }),
          rerequestOffer({ enabled: false, reason: 'GitHub already asks you to review it again.' }),
        ],
        primary: 'comment',
      }),
    )
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'review_rerequested', message: 'Re-requested your review of acme-org/example-repo#7' }),
    )
    renderAt(<Harness />)

    const reviewers = await screen.findByRole('region', { name: 'Reviewers' })
    await userEvent.click(within(reviewers).getByRole('button', { name: 'Re-request' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'rerequest_review' }))
    })
    await waitFor(() => {
      expect(within(reviewers).queryByRole('button', { name: 'Re-request' }), 'GitHub asks already').toBeNull()
    })
    expect(within(reviewers).getByText('awaiting review again')).toBeInTheDocument()
    expect(within(reviewers).getByText('1 earlier review')).toBeInTheDocument()
  })

  it('says why it can’t ask for your review again, in place of the button', async () => {
    platform.refreshReview.mockResolvedValue(
      withCommits({
        offers: [
          offer({ action: 'comment', label: 'Comment' }),
          rerequestOffer({ enabled: false, reason: 'GitHub already asks you to review it again.' }),
        ],
        primary: 'comment',
      }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('GitHub already asks you to review it again.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Re-request my review' })).not.toBeInTheDocument()
  })

  it('offers no re-request after an approval', async () => {
    platform.refreshReview.mockResolvedValue(
      withCommits({ yourReview: yourReview({ state: 'APPROVED', commit: a, count: 2 }) }),
    )
    renderAt(<Harness />)

    expect(await screen.findByText('2 commits since you approved')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Re-request my review' })).not.toBeInTheDocument()
  })

  it('says nothing of a review at the head, or once the pull request is closed', async () => {
    platform.refreshReview.mockResolvedValue(
      withCommits({ yourReview: yourReview({ commit: c, since: '', count: 0 }) }),
    )
    const { unmount } = renderAt(<Harness />)

    expect(await screen.findByRole('tab', { name: 'Commits 3' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show commits' })).not.toBeInTheDocument()
    unmount()

    platform.refreshReview.mockResolvedValue(withCommits({ state: 'MERGED' }))
    renderAt(<Harness />)

    expect(await screen.findByRole('tab', { name: 'Commits 3' })).toBeInTheDocument()
    expect(screen.queryByText('2 commits since you requested changes')).not.toBeInTheDocument()
  })
})

describe('ReviewSheet behind its base', () => {
  // strip is the sheet's strip that says the branch is behind its base.
  function strip() {
    return screen.findByRole('region', { name: 'Behind its base' })
  }

  it('counts the commits behind, and updates the branch from the strip, staying open until its push lands', async () => {
    // Fake time runs along with real time, so the queries' own waits still pass.
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    const behind = review({ behind: true, behindBy: 12, offers: [...review().offers, updateBranchOffer()] })
    platform.refreshReview.mockResolvedValue(behind)
    // The first read after the update finds GitHub still merging; the next finds its push.
    platform.readReviewAgain.mockResolvedValueOnce(behind).mockResolvedValue(review({ head: 'b'.repeat(40) }))
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'branch_updating', message: 'Updating the branch of acme-org/example-repo#7' }),
    )
    const onDone = vi.fn()
    const onToast = vi.fn()
    renderAt(<Harness onDone={onDone} onToast={onToast} />)

    const bar = await strip()
    expect(within(bar).getByText('12 commits behind main')).toBeInTheDocument()
    expect(bar.className, 'being behind holds nothing back here: it only says so').not.toContain('text-warning')
    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()

    await userEvent.click(within(bar).getByRole('button', { name: 'Update branch' }))

    // The strip says what the sheet started, in place of the button, and the composer holds
    // its own while GitHub merges.
    expect(await within(bar).findByRole('status')).toHaveTextContent('Updating the branch of acme-org/example-repo#7')
    expect(within(bar).queryByRole('button', { name: 'Update branch' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Working…' })).toBeDisabled()
    expect(platform.actOnReview).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'update_branch', body: '', comments: [], accept: false }),
    )
    expect(onToast).toHaveBeenCalledWith({
      text: 'Updating the branch of acme-org/example-repo#7',
      detail: 'Add the widget cache',
      tone: 'success',
    })
    expect(onDone).not.toHaveBeenCalled()
    // GitHub pushes the merge after it answers, so the sheet reads nothing yet, dimmed meanwhile.
    expect(loadingNote()).toHaveTextContent('Updating from GitHub…')
    expect(platform.readReviewAgain).not.toHaveBeenCalled()

    act(() => {
      vi.advanceTimersByTime(approvalWait)
    })
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })
    // The read answered, so the follow waits for the next.
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Read it from GitHub again' })).toHaveAttribute(
        'aria-disabled',
        'false',
      )
    })
    expect(within(bar).getByRole('status')).toHaveTextContent('Updating the branch of acme-org/example-repo#7')

    act(() => {
      vi.advanceTimersByTime(approvalWait)
    })
    // The push landed: the branch is up to date, so the strip goes, and the follow ends.
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Behind its base' })).not.toBeInTheDocument()
    })
    expect(platform.readReviewAgain).toHaveBeenCalledTimes(2)
    expect(loadingNote()).toBeNull()
    expect(await actionButton('Approve & squash-merge')).toBeEnabled()

    act(() => {
      vi.advanceTimersByTime(10 * approvalWait)
    })
    expect(platform.readReviewAgain).toHaveBeenCalledTimes(2)
  })

  it('clears its note once a read finds the push, even with the branch still behind', async () => {
    const behind = review({ behind: true, behindBy: 2, offers: [...review().offers, updateBranchOffer()] })
    platform.refreshReview.mockResolvedValue(behind)
    // Someone merged into the base again meanwhile: the push landed, and it is behind still.
    platform.readReviewAgain.mockResolvedValue({ ...behind, head: 'b'.repeat(40) })
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'branch_updating', message: 'Updating the branch of acme-org/example-repo#7' }),
    )
    renderAt(<Harness />)

    const bar = await strip()
    await userEvent.click(within(bar).getByRole('button', { name: 'Update branch' }))
    expect(await within(bar).findByRole('status')).toBeInTheDocument()

    // The header's Refresh reads at once, and ends the follow.
    await userEvent.click(screen.getByRole('button', { name: 'Read it from GitHub again' }))

    expect(await within(bar).findByRole('button', { name: 'Update branch' })).toBeEnabled()
    expect(within(bar).queryByRole('status')).not.toBeInTheDocument()
  })

  it('says it is behind without a count, in amber while the rules hold the merge back for it', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        behind: true,
        behindBy: 0,
        readiness: { state: 'behind', sentence: 'Behind main', needs: [] },
        offers: [offer({ action: 'comment', label: 'Comment' }), updateBranchOffer()],
        primary: 'update_branch',
      }),
    )
    renderAt(<Harness />)

    const bar = await strip()
    expect(within(bar).getByText('Behind main')).toBeInTheDocument()
    expect(bar.className).toContain('text-warning')
  })

  it('asks Dependabot to rebase its own pull request', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        author: 'dependabot',
        isBot: true,
        behind: true,
        behindBy: 3,
        offers: [
          offer({ action: 'comment', label: 'Comment' }),
          offer({ action: 'rebase_bot', label: 'Ask Dependabot to rebase', reviews: false }),
          updateBranchOffer({ confirm: true, warnings: ['Dependabot stops rebasing it.'] }),
        ],
        primary: 'comment',
      }),
    )
    platform.actOnReview.mockResolvedValue(reviewResult({ outcome: 'asked_bot', message: 'Asked Dependabot' }))
    renderAt(<Harness />)

    const bar = await strip()
    expect(within(bar).queryByRole('button', { name: /Update branch/ })).not.toBeInTheDocument()
    await userEvent.click(within(bar).getByRole('button', { name: 'Ask Dependabot to rebase' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(expect.objectContaining({ action: 'rebase_bot' }))
    })
  })

  it('asks first when the update has warnings to accept', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        behind: true,
        behindBy: 2,
        offers: [...review().offers, updateBranchOffer({ confirm: true, warnings: ['Careful.'] })],
      }),
    )
    renderAt(<Harness />)

    await userEvent.click(within(await strip()).getByRole('button', { name: 'Update branch…' }))

    const dialog = screen.getByRole('dialog', { name: 'Update the branch of #7 with main?' })
    expect(platform.actOnReview).not.toHaveBeenCalled()

    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'I’ve looked, update anyway' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Update branch' }))

    await waitFor(() => {
      expect(platform.actOnReview).toHaveBeenCalledWith(
        expect.objectContaining({ action: 'update_branch', accept: true }),
      )
    })
  })

  it('says why the user can’t update it, in place of the button', async () => {
    platform.refreshReview.mockResolvedValue(
      review({
        behind: true,
        behindBy: 5,
        offers: [
          ...review().offers,
          updateBranchOffer({ enabled: false, reason: 'Your account can’t update this branch.' }),
        ],
      }),
    )
    renderAt(<Harness />)

    const bar = await strip()
    expect(within(bar).getByText('Your account can’t update this branch.')).toBeInTheDocument()
    expect(within(bar).queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows nothing for a branch up to date, or once the pull request is closed', async () => {
    platform.refreshReview.mockResolvedValue(review())
    const { unmount } = renderAt(<Harness />)

    expect(await actionButton('Approve & squash-merge')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Behind its base' })).not.toBeInTheDocument()
    unmount()

    platform.refreshReview.mockResolvedValue(
      review({ state: 'MERGED', behind: false, behindBy: 4, offers: [updateBranchOffer()] }),
    )
    renderAt(<Harness />)

    expect(await screen.findByRole('tab', { name: 'Files 1' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Behind its base' })).not.toBeInTheDocument()
  })
})

describe('ReviewSheet conversation order', () => {
  it('moves between the orders with the arrows without stepping the list', async () => {
    const onOrder = vi.fn()
    platform.refreshReview.mockResolvedValue(review({ timeline: reviewTimeline() }))
    renderAt(<Harness tab="comments" onOrder={onOrder} />)

    const oldest = await screen.findByRole('radio', { name: 'Oldest first' })
    oldest.focus()
    fireEvent.keyDown(oldest, { key: 'ArrowRight' })

    expect(screen.getByText('1 of 3 in Assigned')).toBeInTheDocument()
    expect(platform.openReview).not.toHaveBeenCalledWith(2)
  })
})

describe('ReviewSheet of a pull request no longer open', () => {
  // merged is what the sheet hands on of #7, merged since the inbox read it.
  const merged = {
    id: 1,
    repo: 'acme-org/example-repo',
    number: 7,
    title: 'Add the widget cache',
    url: 'https://github.com/acme-org/example-repo/pull/7',
    state: 'merged',
  }

  // ended is #7 as a read finds it once it merged or closed.
  const ended = (state: 'MERGED' | 'CLOSED') =>
    review({ state, offers: [], primary: '', readiness: { state: 'closed', sentence: 'No longer open', needs: [] } })

  it('hands on a pull request a read finds merged or closed, once', async () => {
    platform.refreshReview.mockResolvedValue(ended('MERGED'))
    const onEnded = vi.fn()
    const { unmount } = renderAt(<Harness onEnded={onEnded} />)

    await waitFor(() => {
      expect(onEnded).toHaveBeenCalledExactlyOnceWith(merged)
    })
    unmount()

    platform.refreshReview.mockResolvedValue(ended('CLOSED'))
    renderAt(<Harness onEnded={onEnded} />)

    await waitFor(() => {
      expect(onEnded).toHaveBeenLastCalledWith({ ...merged, state: 'closed' })
    })
    expect(onEnded).toHaveBeenCalledTimes(2)
  })

  it('hands on a pull request the read its card’s moved checks asked for finds merged', async () => {
    platform.rebuildReview.mockResolvedValue(review({ counts: { ...review().counts, newer: true }, moved: true }))
    const onEnded = vi.fn()
    const { rerender } = renderAt(<Harness onEnded={onEnded} item={item({ id: 1, details: details() })} />)

    await waitFor(() => {
      expect(platform.refreshReview).toHaveBeenCalledOnce()
    })
    expect(onEnded).not.toHaveBeenCalled()

    platform.refreshReview.mockResolvedValue(ended('MERGED'))
    rerender(
      <Harness onEnded={onEnded} item={item({ id: 1, details: details({ fetchedAt: '2026-06-15T12:00:00Z' }) })} />,
    )

    await waitFor(() => {
      expect(onEnded).toHaveBeenCalledExactlyOnceWith(merged)
    })
    expect(platform.refreshReview).toHaveBeenCalledTimes(2)
  })

  it('hands on a pull request a routine merged while it was open, as its card leaves the list, with no read', async () => {
    const onEnded = vi.fn()
    const { rerender } = renderAt(<Harness onEnded={onEnded} item={item({ id: 1, details: details() })} />)

    await waitFor(() => {
      expect(platform.refreshReview).toHaveBeenCalledOnce()
    })

    // A routine merged it: the inbox recorded the merge and took the card out of its lists,
    // so the sheet is built again from what the inbox stored, which says merged.
    platform.rebuildReview.mockResolvedValue(ended('MERGED'))
    rerender(<Harness onEnded={onEnded} item={undefined} />)

    await waitFor(() => {
      expect(onEnded).toHaveBeenCalledExactlyOnceWith(merged)
    })
    expect(platform.rebuildReview).toHaveBeenCalledWith(1)
    expect(platform.refreshReview, 'no read of GitHub').toHaveBeenCalledOnce()
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
  })

  it('shows a read that failed on an open pull request as its error, and hands nothing on', async () => {
    platform.refreshReview.mockRejectedValue(new Error('GitHub is not answering.'))
    platform.openReview.mockResolvedValue(
      review({ files: [reviewFile(), reviewFile({ path: 'big.go', patch: '', patchState: 'omitted' })] }),
    )
    platform.reviewPatches.mockRejectedValue(
      new Error('This pull request changed since the sheet read it. Reload it to see the new diff.'),
    )
    const onEnded = vi.fn()
    renderAt(<Harness onEnded={onEnded} />)

    expect(await screen.findByText('GitHub is not answering.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Show the diff' }))
    expect(
      await screen.findByText('This pull request changed since the sheet read it. Reload it to see the new diff.'),
    ).toBeInTheDocument()
    expect(sheet()).toBeInTheDocument()
    expect(onEnded).not.toHaveBeenCalled()

    // A read that finds what the failure came from, a merge, hands it on.
    platform.readReviewAgain.mockResolvedValue(ended('MERGED'))
    await userEvent.click(screen.getByRole('button', { name: 'Read it from GitHub again' }))
    await waitFor(() => {
      expect(onEnded).toHaveBeenCalledExactlyOnceWith(merged)
    })
    expect(platform.readReviewAgain).toHaveBeenCalledOnce()
  })

  it('stays with what an action left, though a read since finds it merged', async () => {
    platform.actOnReview.mockResolvedValue(
      reviewResult({ outcome: 'pushed_since', message: 'acme-org/example-repo#7 was pushed to since you opened it.' }),
    )
    platform.readReviewAgain.mockResolvedValue(ended('MERGED'))
    const onEnded = vi.fn()
    renderAt(<Harness onEnded={onEnded} />)

    await choose('Approve')
    await userEvent.click(await actionButton('Approve'))

    expect(await screen.findByText('acme-org/example-repo#7 was pushed to since you opened it.')).toBeInTheDocument()
    await waitFor(() => {
      expect(platform.readReviewAgain).toHaveBeenCalledOnce()
    })
    expect(await screen.findByText('No longer open')).toBeInTheDocument()
    expect(onEnded).not.toHaveBeenCalled()

    // Once its notice is answered, the sheet hands it on.
    await userEvent.click(screen.getByRole('button', { name: 'Reload' }))
    await waitFor(() => {
      expect(onEnded).toHaveBeenCalledExactlyOnceWith(merged)
    })
  })
})

describe('ReviewSheet that stays current', () => {
  // running is #7's one check, still running as the sheet last read it.
  const running = { name: 'test', workflow: 'CI', state: 'IN_PROGRESS', outcome: 'pending', url: '', required: true }

  // card is #7's inbox card, its details read at fetchedAt.
  const card = (fetchedAt: string) => item({ id: 1, details: details({ fetchedAt }) })

  // passed is #7 as the sheet builds it once the inbox read its check passed since the
  // sheet listed it running, an hour ago.
  const passed = review({
    fetchedAt: '2026-06-15T11:00:00Z',
    checks: [running],
    counts: { state: 'SUCCESS', passed: 1, failed: 0, pending: 0, skipped: 0, at: '2026-06-15T12:00:00Z', newer: true },
    moved: true,
  })

  it('takes the inbox’s newer checks from the card’s change, then reads GitHub once', async () => {
    const answer = deferred<Review>()
    platform.refreshReview
      .mockResolvedValueOnce(
        review({ checks: [running], counts: { ...review().counts, state: 'PENDING', passed: 0, pending: 1 } }),
      )
      .mockReturnValueOnce(answer.promise)
    platform.rebuildReview.mockResolvedValue(passed)
    const { rerender } = renderAt(<Harness item={card('2026-06-15T11:59:00Z')} />)

    expect(await screen.findByText('1 check · 1 running')).toBeInTheDocument()
    expect(platform.rebuildReview).not.toHaveBeenCalled()

    rerender(<Harness item={card('2026-06-15T12:00:00Z')} />)

    // Built again from the card, with no request: its newer count, and the list it moved past
    // faded while the one read it asks for runs.
    expect(await screen.findByText(/^Reading checks…/)).toHaveTextContent('Reading checks… · read 1h ago')
    expect(screen.getByText('1 check').tagName).toBe('SUMMARY')
    expect(platform.rebuildReview).toHaveBeenCalledExactlyOnceWith(1)
    // The read starts in the effects of the render that says it runs, which can come after
    // the findBy above has returned.
    await waitFor(() => {
      expect(platform.refreshReview).toHaveBeenCalledTimes(2)
    })

    act(() => {
      answer.resolve(review())
    })

    await waitFor(() => {
      expect(screen.queryByText(/^Reading checks…/)).not.toBeInTheDocument()
    })
    expect(screen.getByText('1 check').tagName).toBe('SUMMARY')
    expect(platform.refreshReview).toHaveBeenCalledTimes(2)
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
  })

  it('takes a card change that moves no check with no request at all', async () => {
    platform.rebuildReview.mockResolvedValue(
      review({ title: 'Add the widget cache, retitled', counts: { ...review().counts, newer: true } }),
    )
    const { rerender } = renderAt(<Harness item={card('2026-06-15T11:59:00Z')} />)

    await waitFor(() => {
      expect(platform.refreshReview).toHaveBeenCalledOnce()
    })
    rerender(<Harness item={card('2026-06-15T12:00:00Z')} />)

    expect(await screen.findByText('Add the widget cache, retitled')).toBeInTheDocument()
    expect(platform.rebuildReview).toHaveBeenCalledOnce()
    expect(platform.refreshReview).toHaveBeenCalledOnce()
    expect(screen.queryByText(/as read|^Reading/)).not.toBeInTheDocument()
  })

  it('marks what an older copy holds as being read until GitHub answers', async () => {
    const answer = deferred<Review>()
    platform.openReview.mockResolvedValue({ ...passed, unrun: [heldRun('Deploy Preview', 101)] })
    platform.refreshReview.mockReturnValue(answer.promise)
    renderAt(<Harness />)

    expect(await screen.findByText(/^Reading checks…/)).toHaveTextContent('Reading checks… · read 1h ago')
    expect(screen.getByText('1 check').tagName).toBe('SUMMARY')
    expect(screen.getByRole('list', { name: 'Checks' }).closest('.opacity-60')).not.toBeNull()
    expect(screen.getByText(/^Reading held runs…/)).toHaveTextContent('Reading held runs… · read 1h ago')
    // The conversation shows in its tab, which React renders behind the one shown.
    expect(await screen.findByText(/^Reading the conversation…/)).toBeInTheDocument()

    act(() => {
      answer.resolve(review())
    })

    await waitFor(() => {
      expect(screen.queryByText(/as read|^Reading/)).not.toBeInTheDocument()
    })
    expect(screen.getByRole('list', { name: 'Checks' })).not.toHaveClass('opacity-60')
    expect(screen.getByRole('list', { name: 'Checks' }).parentElement).not.toHaveClass('opacity-60')
  })

  it('reads once when the window comes back five minutes after the last read', async () => {
    const answer = deferred<Review>()
    platform.refreshReview
      .mockResolvedValueOnce(review({ fetchedAt: '2026-06-15T11:50:00Z' }))
      .mockReturnValueOnce(answer.promise)
    renderAt(<Harness />)

    await waitFor(() => {
      expect(platform.refreshReview).toHaveBeenCalledOnce()
    })
    expect(await screen.findByRole('list', { name: 'Checks' })).toBeInTheDocument()
    expect(screen.queryByText(/^Reading checks…/)).not.toBeInTheDocument()

    act(() => {
      window.dispatchEvent(new Event('focus'))
    })

    expect(await screen.findByText(/^Reading checks…/)).toHaveTextContent('Reading checks… · read 10m ago')
    expect(platform.refreshReview).toHaveBeenCalledTimes(2)

    act(() => {
      answer.resolve(review())
    })

    await waitFor(() => {
      expect(screen.queryByText(/as read|^Reading/)).not.toBeInTheDocument()
    })
    expect(platform.refreshReview).toHaveBeenCalledTimes(2)
  })

  it('marks an older copy with its age beside a read that failed', async () => {
    platform.openReview.mockResolvedValue(review({ fetchedAt: '2026-06-15T11:00:00Z' }))
    platform.refreshReview.mockRejectedValue(new Error('GitHub is not answering.'))
    renderAt(<Harness />)

    expect(await screen.findByText('GitHub is not answering.')).toBeInTheDocument()
    expect(screen.getByText(/^Checks as read/)).toHaveTextContent('Checks as read 1h ago')
    expect(await screen.findByText(/^The conversation as read/)).toHaveTextContent('The conversation as read 1h ago')
  })
})

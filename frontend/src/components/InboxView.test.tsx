import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useState } from 'react'

import { CelebrationsContext } from '../lib/celebrations'
import { filterInbox } from '../lib/inboxFilter'
import type { LaunchOptions } from '../lib/launch'
import { earnedBurst } from '../lib/nil'
import { offersProjects } from '../lib/projects'
import { useCollapsedSections } from '../lib/useCollapsedSections'
import { useInbox } from '../lib/useInbox'
import { useInboxOrder } from '../lib/useInboxOrder'
import { useIssueDrafts } from '../lib/issueDrafts'
import { useReviewDrafts } from '../lib/reviewDrafts'
import { ClockContext } from '../lib/useNow'
import { useTriage } from '../lib/useTriage'
import type {
  AfterMerge,
  AgentSession,
  Celebrations,
  InboxItem,
  InboxSnapshot,
  Issue,
  ListKey,
  RepoRules,
  ReviewResult,
  Settings,
} from '../platform'
import { deferred } from '../test/async'
import { clockAt, FIXED_NOW, fixedNow, fromNow } from '../test/clock'
import {
  afterMerge,
  agentSession,
  agents,
  closingPull,
  contact,
  details,
  issue,
  issueRef,
  inboxOrder,
  issueResult,
  item,
  itemResolution,
  list,
  nilMoment,
  profile,
  project,
  prompts,
  replyList,
  review,
  reviewResult,
  reviewTimeline,
  settings,
  snapshot,
  advisory,
  forkClone,
  leftToFinish,
} from '../test/fixtures'
import { emit, listening, platform, send } from '../test/platform'
import { InboxView, type Reveal } from './InboxView'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

const launchOptions: LaunchOptions = {
  agents: agents(),
  profiles: [profile()],
  prompts: prompts(),
  launchDefaults: [],
  onDefaultsSaved: () => Promise.resolve(),
  onManagePrompts: () => undefined,
  onSettingsSaved: () => undefined,
}

const resolutions = new Map([[1, itemResolution()]])

const openSnoozeSettings = vi.fn()
const dismissProjects = vi.fn()
const filterBy = vi.fn<(key: string, value: string) => void>()
const clearFilter = vi.fn()
const manageReplies = vi.fn()
const release = vi.fn<(offer: AfterMerge) => void>()
const settingsSaved = vi.fn<(settings: Settings) => void>()
const repoRuleSettings = vi.fn()
const conversationOrdered = vi.fn()

interface HarnessProps {
  launch: LaunchOptions | null
  // clock reads the time the window's clock moves on to.
  clock: () => Date
  snoozeDays?: number
  reveal?: Reveal | null
  // onReveal shows a card a card's link asks for, as App does.
  onReveal?: (itemId: number) => void
  // query filters the inbox, as the toolbar's field does.
  query?: string
  // reviews turns the review sheet on, as App does, and releases the offer of a release
  // after a merge, on with it unless turned off.
  reviews?: boolean
  releases?: boolean
  // repoRules are the pinned and muted repositories the settings hold.
  repoRules?: RepoRules
  // showing is whether the page is on screen, as App keeps it while another page shows.
  showing?: boolean
  // celebrations is how the window celebrates, as App provides it.
  celebrations?: Celebrations
  // sessions are each item's agent sessions by itemKey, as App follows them.
  sessions?: ReadonlyMap<string, readonly AgentSession[]>
}

// Harness renders the view over the real inbox state, triage, and collapsed lists, the
// way App does, on a clock that reads its time from clock.
function Harness({ clock, celebrations = 'milestones', ...props }: HarnessProps) {
  const [shared] = useState(() => clockAt(clock))

  return (
    <CelebrationsContext value={celebrations}>
      <ClockContext value={shared}>
        <Inbox {...props} />
      </ClockContext>
    </CelebrationsContext>
  )
}

function Inbox({
  launch,
  snoozeDays = 3,
  reveal = null,
  onReveal,
  query = '',
  reviews = false,
  releases = true,
  repoRules = { pinned: [], muted: [] },
  showing = true,
  sessions,
}: Omit<HarnessProps, 'clock' | 'celebrations'>) {
  const inbox = useInbox()
  const drafts = useReviewDrafts()
  const issueDrafts = useIssueDrafts()
  const triaged = useTriage(inbox.snapshot)
  const filter = triaged === null ? null : filterInbox(triaged, query, inbox.snapshot?.account.login ?? '')
  const sections = useCollapsedSections()
  const inboxOrder = useInboxOrder()
  // tipDismissed stands in for the stored setting, as App keeps it.
  const [tipDismissed, setTipDismissed] = useState(false)

  return (
    <InboxView
      inbox={inbox}
      triaged={triaged}
      launch={launch}
      resolutions={resolutions}
      snoozeDays={snoozeDays}
      onSnoozeSettings={openSnoozeSettings}
      collapsed={sections.collapsed}
      onCollapse={sections.setCollapsed}
      reveal={reveal}
      {...(onReveal === undefined ? {} : { onReveal })}
      offerProjects={offersProjects(inbox.snapshot, settings({ projectsTipDismissed: tipDismissed }))}
      onDismissProjects={() => {
        dismissProjects()
        setTipDismissed(true)
      }}
      inboxOrder={inboxOrder}
      filter={filter}
      onFilterBy={filterBy}
      onClearFilter={clearFilter}
      {...(reviews ? { drafts: { review: drafts, issue: issueDrafts }, onManageReplies: manageReplies } : {})}
      {...(reviews && releases ? { onRelease: release } : {})}
      repoRules={repoRules}
      showing={showing}
      onSettingsSaved={settingsSaved}
      onRepoRuleSettings={repoRuleSettings}
      onConversationOrder={conversationOrdered}
      {...(sessions === undefined ? {} : { sessions })}
    />
  )
}

// storing answers a call that changes the stored inbox with after, which every later read
// of the inbox answers too, as the backend's store does: a seen mark reads the inbox back.
function storing(after: InboxSnapshot) {
  return () => {
    platform.getInboxSnapshot.mockResolvedValue(after)

    return Promise.resolve(after)
  }
}

// section waits for one inbox list and returns the queries scoped to it.
async function section(title: string) {
  return within(await screen.findByRole('region', { name: title }))
}

describe('InboxView', () => {
  it('links an issue and the pull request fixing it, each card showing the other', async () => {
    const fix = item({ id: 1, number: 8, title: 'Fix the flaky retry test', authored: true, details: details() })
    const flaky = item({
      id: 2,
      kind: 'issue',
      number: 5,
      title: 'The retry test is flaky',
      assigned: true,
      details: details({ closingPulls: [closingPull()] }),
    })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([fix, flaky]) }))
    const onReveal = vi.fn()

    render(<Harness launch={launchOptions} clock={fixedNow} onReveal={onReveal} />)

    const yours = await section('Yours')
    const issueCard = within(
      yours.getByRole('button', { name: 'The retry test is flaky' }).closest('li') ?? document.body,
    )
    expect(issueCard.getByText('Fix in progress')).toBeInTheDocument()
    await userEvent.click(issueCard.getByRole('button', { name: /^Fix in progress: #8 .*Show it in the inbox$/ }))
    expect(onReveal).toHaveBeenLastCalledWith(1)

    const pullCard = within(
      yours.getByRole('button', { name: 'Fix the flaky retry test' }).closest('li') ?? document.body,
    )
    await userEvent.click(pullCard.getByRole('button', { name: /^Closes #5 .*Show it in the inbox$/ }))
    expect(onReveal).toHaveBeenLastCalledWith(2)
  })

  it('renders the two lists from the snapshot', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([
          item({ id: 1, title: 'Add the widget cache', updatedAt: '2026-06-15T09:00:00Z', assigned: true }),
        ]),
        yours: list([
          item({
            id: 2,
            number: 12,
            title: 'Fix the parser',
            repo: 'acme-org/other-repo',
            isDraft: true,
            authored: true,
          }),
          item({
            id: 3,
            kind: 'issue',
            number: 31,
            title: 'Crash on start',
            author: 'dependabot[bot]',
            trusted: false,
            assigned: true,
          }),
        ]),
        lastRefreshedAt: '2026-06-15T11:55:00Z',
      }),
    )

    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    expect(review.getByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(review.getByRole('listitem')).toHaveTextContent(/acme-org\/example-repo #7 · octo-user · assigned · 3h/)
    expect(review.getByText('3h')).toHaveAttribute('dateTime', '2026-06-15T09:00:00Z')
    expect(review.getByRole('img', { name: 'Pull request' })).toBeInTheDocument()
    // A pull request asking for a review is in Review requested alone; its byline says it
    // is assigned too.

    const yours = await section('Yours')
    const mine = within(yours.getByRole('button', { name: 'Fix the parser' }).closest('li') ?? document.body)
    const byline = mine
      .getByRole('button', { name: 'Filter by repository acme-org/other-repo' })
      .closest('[data-guide="byline"]')
    expect(byline).toHaveTextContent(/acme-org\/other-repo #12 · you · \S+$/)
    // The card says "you" for the user's own login, and still filters by the login.
    expect(
      mine.getByRole('button', { name: 'Filter by author octo-user (you)' }).closest('[data-filter-text]'),
    ).toHaveTextContent(/^you$/)
    expect(mine.getByText('Draft')).toHaveClass('text-muted')
    expect(byline, 'opened, not assigned').not.toHaveTextContent('assigned')

    const crash = within(yours.getByRole('button', { name: 'Crash on start' }).closest('li') ?? document.body)
    expect(crash.getByRole('img', { name: 'Issue' })).toBeInTheDocument()
    expect(crash.getByText(/dependabot\[bot\]/)).toBeInTheDocument()
    expect(crash.getByText('Outside contributor')).toBeInTheDocument()
    expect(
      crash
        .getByRole('button', { name: 'Filter by repository acme-org/example-repo' })
        .closest('[data-guide="byline"]'),
    ).toHaveTextContent(/· assigned · /)

    expect(screen.getByText('5m ago')).toBeInTheDocument()
    // The account and the API budget live in the toolbar now, not beside the lists.
    expect(screen.queryByText(/Signed in as/)).not.toBeInTheDocument()
    expect(screen.queryByRole('meter')).not.toBeInTheDocument()
  })

  it('shows N of M', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([item({ id: 1 }), item({ id: 2, number: 8 })], 250) }),
    )

    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect((await section('Review requested')).getByText('2 of 250')).toBeInTheDocument()
    // A list with nothing in it hides.
    expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()
  })

  it('says when the inbox has not been refreshed yet', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByText('Not refreshed yet')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()
    })
    // Nothing is in any list yet, so none shows.
    expect(screen.queryByRole('region')).not.toBeInTheDocument()
  })

  it('shows launch controls only once the launch options are loaded', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([item()]) }))

    const { rerender } = render(<Harness launch={null} clock={fixedNow} />)

    expect(await screen.findByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Open in Claude' })).not.toBeInTheDocument()

    rerender(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(screen.getByRole('button', { name: 'Open in Claude' })).toBeInTheDocument()
  })

  it('opens an item in the browser', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([item()]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))

    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')
  })

  it('refreshes on click and shows the new snapshot', async () => {
    const refresh = deferred<InboxSnapshot>()
    platform.refreshInbox.mockReturnValue(refresh.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Refresh' }))
    expect(screen.getByRole('button', { name: 'Refreshing…' })).toBeDisabled()

    await act(async () => {
      refresh.resolve(
        snapshot({
          yours: list([item({ title: 'Fresh from GitHub' })]),
          lastRefreshedAt: FIXED_NOW.toISOString(),
        }),
      )
      await Promise.resolve()
    })

    expect(await screen.findByRole('button', { name: 'Fresh from GitHub' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeEnabled()
    expect(screen.getByText('just now')).toBeInTheDocument()
  })

  it('shows an actionable refresh error verbatim', async () => {
    const message =
      'borrow the GitHub token: gh not found: install the GitHub CLI from https://cli.github.com, then run gh auth login'
    platform.refreshInbox.mockRejectedValue(new Error(message))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Refresh' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
  })

  it('shows the stored refresh error and the scope warning', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastError: 'missing scopes read:org: run gh auth refresh -s repo,read:org',
        scopeWarning: 'the token reports no scopes, so they could not be verified',
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('alert')).toHaveTextContent('run gh auth refresh -s repo,read:org')
    expect(screen.getByText('the token reports no scopes, so they could not be verified')).toBeInTheDocument()
  })

  it('closes a refresh error, and shows it again when a refresh fails again', async () => {
    const message = 'read the item details: the GitHub API returned HTTP 502'
    platform.refreshInbox.mockRejectedValue(new Error(message))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Refresh' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(message)

    await userEvent.click(within(alert).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(message)
  })

  it('counts down to the next try of a refresh GitHub failed, in place of the banner', async () => {
    const message = 'Refresh the inbox: read the item details: the GitHub API returned HTTP 500.'
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastRefreshedAt: '2026-06-15T11:59:00Z',
        lastError: message,
        retry: { at: fromNow(12_000).toISOString(), failures: 1 },
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByTitle(/HTTP 500/)).toHaveTextContent('Couldn’t refresh · retrying in 12s')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByText('1m ago')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeEnabled()

    // The try runs as any refresh does, and says it is one.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastRefreshedAt: '2026-06-15T11:59:00Z',
        lastError: message,
        retry: { at: fromNow(12_000).toISOString(), failures: 1 },
        refreshing: true,
      }),
    )
    send('inbox:updated')
    expect(await screen.findByRole('button', { name: 'Retrying…' })).toBeDisabled()
    expect(screen.queryByTitle(/HTTP 500/)).not.toBeInTheDocument()

    // It succeeds: the countdown goes, and no banner ever showed.
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: FIXED_NOW.toISOString() }))
    send('inbox:updated')
    expect(await screen.findByRole('button', { name: 'Refresh' })).toBeEnabled()
    expect(screen.queryByTitle(/HTTP 500/)).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('counts down to the try a failed click planned, never showing the banner first', async () => {
    const message = 'Refresh the inbox: the GitHub API returned HTTP 502.'
    const refresh = deferred<InboxSnapshot>()
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z' }))
    platform.refreshInbox.mockReturnValue(refresh.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Refresh' }))

    // GitHub fails the refresh, which stored why and planned the next try before it said so.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastRefreshedAt: '2026-06-15T11:55:00Z',
        lastError: message,
        retry: { at: fromNow(15_000).toISOString(), failures: 1 },
      }),
    )
    await act(async () => {
      refresh.reject(new Error(message))
      await Promise.resolve()
    })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    expect(await screen.findByTitle(/HTTP 502/)).toHaveTextContent('retrying in 15s')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('shows the banner for a failed refresh the inbox does not try again', async () => {
    const message = 'Refresh the inbox: the GitHub API returned HTTP 401: Bad credentials (run gh auth login).'
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z', lastError: message }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.queryByText(/retrying/)).not.toBeInTheDocument()
  })

  it('keeps a closed stored error closed while a refresh runs, and shows it again once it clears and returns', async () => {
    const message = 'read the item details: the GitHub API returned HTTP 502'
    const refresh = deferred<InboxSnapshot>()
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z', lastError: message }),
    )
    platform.refreshInbox.mockReturnValue(refresh.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(within(await screen.findByRole('alert')).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    // A refresh the user starts doesn't bring the closed error back while it runs.
    await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    // It succeeds, the error clears, and a later background refresh fails the same way.
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z' }))
    act(() => {
      refresh.resolve(snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z' }))
      emit('inbox:updated')
    })
    await waitFor(() => {
      expect(platform.getInboxSnapshot).toHaveBeenCalledTimes(2)
    })

    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z', lastError: message }),
    )
    send('inbox:updated')
    expect(await screen.findByRole('alert')).toHaveTextContent(message)
  })

  it('offers no close on an inbox that could not be loaded, which has nothing else to show', async () => {
    platform.getInboxSnapshot.mockRejectedValue(new Error('open the database: locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('open the database: locked')
    expect(within(alert).queryByRole('button', { name: 'Close' })).not.toBeInTheDocument()
  })

  it('shows an inbox that could not be loaded', async () => {
    platform.getInboxSnapshot.mockRejectedValue(new Error('open the database: locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('alert')).toHaveTextContent('open the database: locked')
    expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()
  })

  it('reloads when the inbox updates and stops listening on unmount', async () => {
    platform.getInboxSnapshot
      .mockResolvedValueOnce(snapshot())
      .mockResolvedValueOnce(snapshot({ yours: list([item({ title: 'Updated in the background' })]) }))

    const { unmount } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    await waitFor(() => {
      expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()
    })
    expect(screen.queryByRole('region')).not.toBeInTheDocument()
    expect(listening('inbox:updated')).toBe(1)
    expect(listening('inbox:progress')).toBe(1)

    send('inbox:updated')

    expect(await screen.findByRole('button', { name: 'Updated in the background' })).toBeInTheDocument()
    expect(platform.getInboxSnapshot).toHaveBeenCalledTimes(2)

    expect(listening('inbox:updated')).toBe(1)
    unmount()
    expect(listening('inbox:updated')).toBe(0)
    expect(listening('inbox:progress')).toBe(0)
  })

  it('brings the ages up to date every minute', async () => {
    // Only the minute ticker is faked, so the loads and the queries' own waits still run.
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    let current = FIXED_NOW
    const ticking = () => current

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z' }))
    render(<Harness launch={launchOptions} clock={ticking} />)

    expect(await screen.findByText('5m ago')).toBeInTheDocument()

    // The clock starts its minute interval once something subscribes, in an effect that
    // can land after the text shows on a loaded machine; advancing before then would move
    // nothing. So the interval is waited for, and the tick's render after it.
    await vi.waitFor(() => {
      expect(vi.getTimerCount()).toBeGreaterThan(0)
    })

    current = fromNow(60_000)
    act(() => {
      vi.advanceTimersByTime(60_000)
    })

    expect(await screen.findByText('6m ago')).toBeInTheDocument()
  })
})

describe('InboxView collapsing', () => {
  // Both lists hold an item, so both show; Yours's are the ones the tests fold.
  const authored = snapshot({
    reviewRequested: list([item({ id: 3, number: 20, title: 'Add the widget cache' })]),
    yours: list([
      item({ id: 1, title: 'Fix the parser' }),
      item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' }),
      item({ id: 4, kind: 'issue', number: 31, title: 'Crash on start' }),
    ]),
  })

  beforeEach(() => {
    platform.getInboxSnapshot.mockResolvedValue(authored)
  })

  it('collapses a list from its header to just its tabs, and opens it again', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const list = await section('Yours')
    expect(list.getByRole('button', { name: 'Fix the parser' })).toBeInTheDocument()

    await userEvent.click(list.getByRole('button', { name: 'Collapse Yours' }))

    const toggle = list.getByRole('button', { name: 'Expand Yours' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(list.queryByRole('tabpanel')).not.toBeInTheDocument()
    expect(list.queryByRole('button', { name: 'Fix the parser' })).not.toBeInTheDocument()
    // The tabs and their counts stay.
    expect(list.getByRole('tab', { name: 'Yours 2' })).toBeInTheDocument()
    expect(list.getByRole('tab', { name: 'Snoozed 1' })).toBeInTheDocument()
    // The other list stays open.
    expect(
      (await section('Review requested')).getByRole('button', { name: 'Collapse Review requested' }),
    ).toHaveAttribute('aria-expanded', 'true')

    await userEvent.click(toggle)

    expect(list.getByRole('button', { name: 'Collapse Yours' })).toHaveAttribute('aria-expanded', 'true')
    expect(list.getByRole('button', { name: 'Fix the parser' })).toBeInTheDocument()
    expect(platform.setSectionCollapsed.mock.calls).toEqual([
      ['yours', true],
      ['yours', false],
    ])
  })

  it('opens with the lists collapsed the way they were left', async () => {
    platform.getCollapsedSections.mockResolvedValue(['yours'])
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const list = await section('Yours')
    expect(list.getByRole('button', { name: 'Expand Yours' })).toHaveAttribute('aria-expanded', 'false')
    expect(list.queryByRole('button', { name: 'Fix the parser' })).not.toBeInTheDocument()
    expect((await section('Review requested')).getByRole('tabpanel')).toBeVisible()
    expect(platform.setSectionCollapsed).not.toHaveBeenCalled()
  })

  it('waits for the collapsed lists before showing any, so none flashes open', async () => {
    const collapsed = deferred<ListKey[]>()
    platform.getCollapsedSections.mockReturnValue(collapsed.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await waitFor(() => {
      expect(platform.getInboxSnapshot).toHaveBeenCalled()
    })
    expect(screen.getByText('Loading the inbox…')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()

    act(() => {
      collapsed.resolve(['yours'])
    })

    const list = await section('Yours')
    expect(list.queryByRole('button', { name: 'Fix the parser' })).not.toBeInTheDocument()
  })

  it('opens a collapsed list when one of its tabs is chosen', async () => {
    platform.getCollapsedSections.mockResolvedValue(['yours'])
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const list = await section('Yours')
    await userEvent.click(list.getByRole('tab', { name: 'Snoozed 1' }))

    expect(list.getByRole('button', { name: 'Collapse Yours' })).toHaveAttribute('aria-expanded', 'true')
    expect(list.getByRole('tabpanel')).toHaveAccessibleName('Snoozed 1')
    expect(list.getByRole('button', { name: 'Bump the parser' })).toBeInTheDocument()
    expect(platform.setSectionCollapsed).toHaveBeenCalledExactlyOnceWith('yours', false)

    // Choosing a tab of an open list leaves it as it is.
    await userEvent.click(list.getByRole('tab', { name: 'Yours 2' }))
    expect(platform.setSectionCollapsed).toHaveBeenCalledExactlyOnceWith('yours', false)
  })
})

describe('InboxView triage', () => {
  // A review request that is in the inbox, one snoozed until Thursday, and one dismissed.
  const fresh = item({ id: 1, title: 'Add the widget cache' })
  const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
  const dismissed = item({ id: 3, number: 9, title: 'Rename the flag', dismissedAt: '2026-06-15T09:00:00Z' })

  // Each test starts from an inbox holding fresh alone, unless it answers otherwise.
  beforeEach(() => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh]) }))
  })

  it('sets a muted repository’s items apart in the Muted tab, out of the count', async () => {
    const quiet = item({ id: 4, number: 11, title: 'Quiet change', repo: 'acme-org/quiet', repoRule: 'muted' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh, quiet], 2) }))
    render(<Harness launch={launchOptions} clock={fixedNow} repoRules={{ pinned: [], muted: ['acme-org/quiet'] }} />)

    const review = await section('Review requested')
    expect(review.getByRole('tab', { name: 'Review requested 1' })).toHaveAttribute('aria-selected', 'true')
    expect(review.queryByRole('button', { name: 'Quiet change' })).not.toBeInTheDocument()

    await userEvent.click(review.getByRole('tab', { name: 'Muted 1' }))
    expect(review.getByRole('button', { name: 'Quiet change' })).toBeInTheDocument()

    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [], muted: [] } }))
    await userEvent.click(review.getByRole('button', { name: 'Unmute acme-org/quiet' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/quiet', '')
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Unmuted acme-org/quiet · Its items are back in the lists.',
    )
    expect(settingsSaved).toHaveBeenCalledWith(settings({ repoRules: { pinned: [], muted: [] } }))

    // The inbox shows the change once the backend has built it again under the new rules.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([fresh, { ...quiet, repoRule: '' }]) }),
    )
    send('inbox:updated')
    expect(await review.findByRole('tab', { name: 'Review requested 2' })).toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Muted' })).toBeInTheDocument()
  })

  it('mutes a card’s org from its menu, and undoes it from the toast', async () => {
    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [], muted: ['acme-org'] } }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Inbox actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Mute everything in acme-org' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org', 'muted')
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Muted acme-org · Its items wait in each list’s Muted tab.',
    )

    platform.setRepoRule.mockResolvedValue(settings())
    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.setRepoRule).toHaveBeenLastCalledWith('acme-org', '')
    await waitFor(() => {
      expect(settingsSaved).toHaveBeenLastCalledWith(settings())
    })
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
  })

  it('says why a rule could not be changed', async () => {
    platform.setRepoRule.mockRejectedValue(new Error('database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Inbox actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pin acme-org/example-repo' }))

    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not change the rule for acme-org/example-repo · database is locked',
    )
    expect(screen.queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument()
  })

  it('opens the pinned and muted repositories in Settings from a card’s menu', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Inbox actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pin or mute repository' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pinned and muted…' }))

    expect(repoRuleSettings).toHaveBeenCalledOnce()
  })

  it('shows each list as tabs, with what was set aside counted apart', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([fresh, snoozed, dismissed], 40),
        yours: list([item({ id: 9, number: 90, title: 'Tidy the docs' })]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    expect(review.getByRole('tab', { name: 'Review requested 1 of 38' })).toHaveAttribute('aria-selected', 'true')
    expect(review.getByRole('tab', { name: 'Snoozed 1' })).toHaveAttribute('aria-selected', 'false')
    expect(review.getByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()
    expect(review.getByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(review.queryByRole('button', { name: 'Bump the parser' })).not.toBeInTheDocument()
    expect(review.queryByRole('button', { name: 'Rename the flag' })).not.toBeInTheDocument()

    // Tabs with nothing in them show no count.
    const yours = await section('Yours')
    expect(yours.getByRole('tab', { name: 'Snoozed' })).toBeInTheDocument()
    expect(yours.getByRole('tab', { name: 'Dismissed' })).toBeInTheDocument()

    await userEvent.click(review.getByRole('tab', { name: 'Snoozed 1' }))
    expect(review.getByRole('tabpanel')).toHaveAccessibleName('Snoozed 1')
    expect(review.getByRole('button', { name: 'Bump the parser' })).toBeInTheDocument()
    expect(review.getByText(/Back Thu, 12:00\sPM/)).toHaveAttribute(
      'title',
      expect.stringMatching(/^Snoozed until Thursday, June 18, 2026/),
    )
    expect(review.getByRole('button', { name: 'Unsnooze' })).toBeInTheDocument()

    await userEvent.click(review.getByRole('tab', { name: 'Dismissed 1' }))
    expect(review.getByRole('button', { name: 'Rename the flag' })).toBeInTheDocument()
    expect(review.getByText('Dismissed 3h ago')).toBeInTheDocument()
    expect(review.getByRole('button', { name: 'Restore' })).toBeInTheDocument()
  })

  it('explains empty tabs', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)
    const review = await section('Review requested')

    await userEvent.click(review.getByRole('tab', { name: 'Snoozed' }))
    expect(review.getByText(/Nothing snoozed\. .* comes back to Review requested on its own/)).toBeInTheDocument()

    await userEvent.click(review.getByRole('tab', { name: 'Dismissed' }))
    expect(review.getByText(/Nothing dismissed\. .* stays here until you restore it/)).toBeInTheDocument()
  })

  it('moves between tabs with the arrow keys', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)
    const review = await section('Review requested')
    const inbox = review.getByRole('tab', { name: 'Review requested 1' })

    expect(inbox).toHaveAttribute('tabIndex', '0')
    expect(review.getByRole('tab', { name: 'Snoozed' })).toHaveAttribute('tabIndex', '-1')

    inbox.focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(review.getByRole('tab', { name: 'Snoozed' })).toHaveFocus()
    expect(review.getByRole('tab', { name: 'Snoozed' })).toHaveAttribute('aria-selected', 'true')

    await userEvent.keyboard('{End}')
    expect(review.getByRole('tab', { name: 'Muted' })).toHaveFocus()

    await userEvent.keyboard('{ArrowRight}')
    expect(inbox).toHaveFocus()

    await userEvent.keyboard('{ArrowLeft}')
    expect(review.getByRole('tab', { name: 'Muted' })).toHaveFocus()

    await userEvent.keyboard('{ArrowLeft}')
    expect(review.getByRole('tab', { name: 'Dismissed' })).toHaveFocus()

    await userEvent.keyboard('{Home}')
    expect(inbox).toHaveFocus()

    // Other keys are left alone.
    await userEvent.keyboard('{ArrowDown}')
    expect(inbox).toHaveFocus()
  })

  it('dismisses an item, and undoes it from the toast', async () => {
    platform.dismissItem.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, dismissedAt: FIXED_NOW.toISOString() }]) }),
    )
    platform.restoreItem.mockResolvedValue(snapshot({ reviewRequested: list([fresh]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    expect(platform.dismissItem).toHaveBeenCalledWith(1)
    expect(await screen.findByRole('status')).toHaveTextContent('Dismissed · Add the widget cache')
    expect(review.queryByRole('button', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(platform.restoreItem).toHaveBeenCalledWith(1)
    expect(await review.findByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
  })

  it('snoozes for the default length in one click', async () => {
    platform.snoozeItem.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, snoozedUntil: '2026-06-22T12:00:00Z' }]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} snoozeDays={7} />)

    const review = await section('Review requested')
    const button = review.getByRole('button', { name: 'Snooze for 1 week' })
    expect(button).toHaveTextContent('1w')
    // The tooltip works out when the snooze would end once the pointer reaches it.
    expect(button).toHaveAttribute('title', 'Snooze for 1 week')
    await userEvent.hover(button)
    expect(button).toHaveAttribute('title', expect.stringMatching(/^Snooze for 1 week: back Mon, Jun 22$/))

    await userEvent.click(button)

    expect(platform.snoozeItem).toHaveBeenCalledWith(1, 7)
    expect(await screen.findByRole('status')).toHaveTextContent('Snoozed until Mon, Jun 22 · Add the widget cache')
    expect(review.getByRole('tab', { name: 'Snoozed 1' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument()
  })

  it('snoozes for another length from the menu, or opens the default', async () => {
    platform.snoozeItem.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, snoozedUntil: '2026-06-16T12:00:00Z' }]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Snooze for…' }))

    const menu = screen.getByRole('menu', { name: 'Snooze for…' })
    const choices = within(menu).getAllByRole('menuitem')
    expect(choices.map((c) => c.textContent.replace(/\s/g, ' '))).toEqual([
      '1 day, Tomorrow, 12:00 PM',
      '2 days, Wed, 12:00 PM',
      '3 days, Thu, 12:00 PM, Default',
      '1 week, Mon, Jun 22',
      '2 weeks, Mon, Jun 29',
      '30 days, Wed, Jul 15',
      'Snooze settings…',
    ])
    expect(choices[0]).toHaveFocus()

    await userEvent.click(within(menu).getByRole('menuitem', { name: /^1 day/ }))

    expect(platform.snoozeItem).toHaveBeenCalledWith(1, 1)
    expect(await screen.findByRole('status')).toHaveTextContent(/Snoozed until tomorrow, 12:00\sPM/)

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh]) }))
    platform.restoreItem.mockResolvedValue(snapshot({ reviewRequested: list([fresh]) }))
    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await userEvent.click(await review.findByRole('button', { name: 'Snooze for…' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Snooze settings…' }))

    expect(openSnoozeSettings).toHaveBeenCalledOnce()
  })

  it('unsnoozes and restores from their tabs', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([snoozed, dismissed]) }))
    platform.restoreItem.mockResolvedValue(snapshot({ reviewRequested: list([{ ...snoozed, snoozedUntil: '' }]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('tab', { name: 'Snoozed 1' }))
    await userEvent.click(review.getByRole('button', { name: 'Unsnooze' }))

    expect(platform.restoreItem).toHaveBeenCalledWith(2)
    expect(await screen.findByRole('status')).toHaveTextContent('Unsnoozed · Bump the parser')
    expect(screen.queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument()
    expect(review.getByText(/Nothing snoozed/)).toBeInTheDocument()

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([dismissed]) }))
    platform.restoreItem.mockResolvedValue(snapshot({ reviewRequested: list([{ ...dismissed, dismissedAt: '' }]) }))
    send('inbox:updated')
    await userEvent.click(await review.findByRole('tab', { name: 'Dismissed 1' }))
    await userEvent.click(review.getByRole('button', { name: 'Restore' }))

    expect(platform.restoreItem).toHaveBeenLastCalledWith(3)
    expect(await screen.findByRole('status')).toHaveTextContent('Restored · Rename the flag')
  })

  it('pins an item into Pinned, marks it, and unpins it back to its list, saying where each went', async () => {
    const other = item({ id: 4, number: 10, title: 'Tidy the docs' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh, other]) }))
    platform.pinItem.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...other, pinnedAt: FIXED_NOW.toISOString() }, fresh]) }),
    )
    platform.unpinItem.mockResolvedValue(snapshot({ reviewRequested: list([fresh, other]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const titles = (scope: typeof review) =>
      scope.getAllByRole('listitem').map((row) => within(row).getAllByRole('button')[0]?.title)
    const pins = review.getAllByRole('button', { name: 'Pin to top' })
    expect(pins).toHaveLength(2)
    expect(pins[1]?.parentElement).toHaveClass('opacity-0')
    expect(screen.queryByRole('region', { name: 'Pinned' }), 'no group while nothing is pinned').not.toBeInTheDocument()

    await userEvent.click(pins[1] as HTMLElement)

    expect(platform.pinItem).toHaveBeenCalledWith(4)
    const pinned = await section('Pinned')
    expect(titles(pinned)).toEqual(['Tidy the docs'])
    expect(titles(review), 'it left its list').toEqual(['Add the widget cache'])
    expect(pinned.getByRole('tab', { name: 'Pinned 1' })).toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Review requested 1' })).toBeInTheDocument()
    // A pinned card is marked before its title, so its Unpin shows only on hover, in the
    // accent color.
    const unpin = pinned.getByRole('button', { name: 'Unpin' })
    const mark = pinned.getByRole('img', { name: 'Pinned by you' })
    expect(mark.closest('li')).toBe(unpin.closest('li'))
    expect(unpin.parentElement).toHaveClass('opacity-0', 'card-lit:opacity-100')
    expect(unpin).toHaveClass('text-accent')
    expect(unpin).not.toHaveClass('text-muted')
    expect(unpin).toHaveAttribute('title', 'Pinned: click to unpin it, back to its list')
    expect(await screen.findByRole('status')).toHaveTextContent('Moved to Pinned · Tidy the docs')

    await userEvent.click(unpin)

    expect(platform.unpinItem).toHaveBeenCalledWith(4)
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
    })
    // The unpin goes before the stored order lands, so the order is waited for too.
    await waitFor(() => {
      expect(titles(review)).toEqual(['Add the widget cache', 'Tidy the docs'])
    })
    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent('Back in Review requested · Tidy the docs')
    })
  })

  it('shows the pin of a pinned item set aside, and unpins it there', async () => {
    const pinned = { ...snoozed, pinnedAt: '2026-06-14T12:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([pinned, dismissed]) }))
    platform.unpinItem.mockResolvedValue(snapshot({ reviewRequested: list([snoozed, dismissed]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    expect(screen.queryByRole('region', { name: 'Pinned' }), 'a snoozed pin waits in Snoozed').not.toBeInTheDocument()
    await userEvent.click(review.getByRole('tab', { name: 'Snoozed 1' }))
    expect(review.getByRole('button', { name: 'Unsnooze' })).toBeInTheDocument()
    expect(review.getByRole('img', { name: 'Pinned by you' })).toBeInTheDocument()

    await userEvent.click(review.getByRole('button', { name: 'Unpin' }))

    expect(platform.unpinItem).toHaveBeenCalledWith(2)
    await waitFor(() => {
      expect(review.queryByRole('button', { name: 'Unpin' })).not.toBeInTheDocument()
    })
    expect(await screen.findByRole('status')).toHaveTextContent('Unpinned · Bump the parser')

    // An item set aside without a pin offers the card's Pin, on hover.
    await userEvent.click(review.getByRole('tab', { name: 'Dismissed 1' }))
    expect(review.getByRole('button', { name: 'Restore' })).toBeInTheDocument()
    expect(review.getByRole('button', { name: 'Pin to top' }).parentElement).toHaveClass('opacity-0')
  })

  it('says why a pin failed', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([fresh, { ...dismissed, id: 5, dismissedAt: '', pinnedAt: FIXED_NOW.toISOString() }]),
      }),
    )
    platform.pinItem.mockRejectedValue(new Error('database is locked'))
    platform.unpinItem.mockRejectedValue(new Error('database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const pinned = await section('Pinned')
    await userEvent.click(review.getByRole('button', { name: 'Pin to top' }))
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not pin “Add the widget cache” · database is locked',
    )

    // The refused pin goes, the card back in its list, leaving the pin the item already had.
    await waitFor(() => {
      expect(pinned.getAllByRole('button', { name: 'Unpin' })).toHaveLength(1)
    })
    expect(await review.findByRole('button', { name: 'Pin to top' })).toBeInTheDocument()
    await userEvent.click(pinned.getByRole('button', { name: 'Unpin' }))
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not unpin “Rename the flag” · database is locked',
    )
  })

  it('shows a pin at once, and puts the item back with the reason when it is refused', async () => {
    const pin = deferred<InboxSnapshot>()
    const other = item({ id: 4, number: 10, title: 'Tidy the docs', updatedAt: '2026-06-15T08:00:00Z' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh, other]) }))
    platform.pinItem.mockReturnValue(pin.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const titles = (scope: typeof review) =>
      scope.getAllByRole('listitem').map((row) => within(row).getAllByRole('button')[0]?.title)
    await userEvent.click(review.getAllByRole('button', { name: 'Pin to top' })[1] as HTMLElement)

    // Pinned before the backend answers: in the group, with its pin filled.
    const pinned = await section('Pinned')
    expect(pinned.getByRole('button', { name: 'Unpin' })).toBeInTheDocument()
    expect(titles(pinned)).toEqual(['Tidy the docs'])
    expect(titles(review)).toEqual(['Add the widget cache'])
    expect(screen.getByRole('status'), 'the toast waits for the backend').toBeEmptyDOMElement()

    await act(async () => {
      pin.reject(new Error('database is locked'))
      await Promise.resolve()
    })

    expect(await screen.findByRole('status')).toHaveTextContent('Could not pin “Tidy the docs” · database is locked')
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
    })
    // The pin goes before the stored order lands, so the order is waited for too.
    await waitFor(() => {
      expect(titles(review)).toEqual(['Add the widget cache', 'Tidy the docs'])
    })
  })

  it('sets a dismissed item aside at once, before the backend answers', async () => {
    const dismissal = deferred<InboxSnapshot>()
    const dismissedNow = snapshot({ reviewRequested: list([{ ...fresh, dismissedAt: FIXED_NOW.toISOString() }]) })
    platform.dismissItem.mockReturnValue(dismissal.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    expect(review.getByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()
    expect(review.queryByRole('button', { name: 'Add the widget cache' })).not.toBeInTheDocument()

    await act(async () => {
      dismissal.resolve(dismissedNow)
      await Promise.resolve()
    })

    expect(await screen.findByRole('status')).toHaveTextContent('Dismissed · Add the widget cache')
  })

  it('says why a triage action failed', async () => {
    platform.dismissItem.mockRejectedValue(new Error('item not found; refresh the inbox and try again'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Dismiss' }))

    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent(
      'Could not dismiss “Add the widget cache” · item not found; refresh the inbox and try again',
    )
    expect(within(status).getByText(/Could not dismiss/)).toHaveClass('text-danger')

    await userEvent.click(within(status).getByRole('button', { name: 'Close' }))
    expect(status).toBeEmptyDOMElement()
  })

  it('reports an undo that failed', async () => {
    platform.snoozeItem.mockRejectedValue(new Error('database is locked'))
    platform.dismissItem.mockResolvedValue(snapshot({ reviewRequested: list([{ ...fresh, dismissedAt: '' }]) }))
    platform.restoreItem.mockRejectedValue(new Error('database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Snooze for 3 days' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Could not snooze')

    // The refused snooze puts the item back in the list.
    await userEvent.click(await review.findByRole('button', { name: 'Dismiss' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))

    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not undo the change to “Add the widget cache” · database is locked',
    )
  })

  it('says a snooze without a stored end was snoozed', async () => {
    platform.snoozeItem.mockResolvedValue(snapshot())
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Snooze for 3 days' }))

    expect(await screen.findByRole('status')).toHaveTextContent(/^Snoozed · Add the widget cache/)
  })

  it('refreshes one item from GitHub in place', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh, snoozed]) }))
    platform.refreshItem.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, title: 'Add the widget cache, take two' }, snoozed]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const button = review.getByRole('button', { name: 'Refresh from GitHub' })
    expect(button).toHaveAttribute('title', 'Refresh this item from GitHub, without refreshing the rest of the inbox')

    await userEvent.click(button)

    expect(platform.refreshItem).toHaveBeenCalledWith(1)
    expect(platform.refreshInbox).not.toHaveBeenCalled()
    expect(await review.findByRole('button', { name: 'Add the widget cache, take two' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
  })

  it('says why a refreshed item left the inbox', async () => {
    platform.refreshItem.mockResolvedValue(snapshot())
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Refresh from GitHub' }))

    expect(await screen.findByRole('status')).toHaveTextContent('No longer open on GitHub · Add the widget cache')
    expect(review.queryByRole('button', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument()
  })

  it('holds the row controls while a refresh runs, and says why it failed', async () => {
    const refresh = deferred<InboxSnapshot>()
    platform.refreshItem.mockReturnValue(refresh.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const button = review.getByRole('button', { name: 'Refresh from GitHub' })
    const pin = review.getByRole('button', { name: 'Pin to top' })
    expect(button.parentElement).toHaveClass('opacity-0')
    expect(pin.parentElement).toHaveClass('opacity-0')

    await userEvent.click(button)

    expect(button).toBeDisabled()
    expect(button.parentElement).toHaveClass('opacity-100')
    expect(pin.parentElement).toHaveClass('opacity-100')
    expect(button.querySelector('svg')).toHaveClass('motion-safe:animate-spin')

    act(() => {
      refresh.reject(new Error('the GitHub GraphQL API returned errors: timeout'))
    })

    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not refresh “Add the widget cache” · the GitHub GraphQL API returned errors: timeout',
    )
    expect(button).toBeEnabled()
    expect(button.parentElement).toHaveClass('opacity-0')
    expect(button.querySelector('svg')).not.toHaveClass('motion-safe:animate-spin')
  })

  it('brings an item back when its snooze ends, marked as back', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    let current = FIXED_NOW
    const ticking = () => current

    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, details: details(), snoozedUntil: '2026-06-15T12:00:30Z' }]) }),
    )
    render(<Harness launch={launchOptions} clock={ticking} />)

    const review = await section('Review requested')
    expect(review.getByRole('tab', { name: 'Snoozed 1' })).toBeInTheDocument()

    current = fromNow(60_000)
    act(() => {
      vi.advanceTimersByTime(60_000)
    })

    // The tick re-renders the list; on a loaded machine that can land after the act, so
    // the item is waited for (only the interval is faked, so waiting uses real time).
    expect(await review.findByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(review.getByText(/· back from snooze$/)).toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Snoozed' })).toBeInTheDocument()
  })

  it('lists a pull request pushed to since you requested changes in Review requested, with its tag', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([
          {
            ...fresh,
            reviewRequest: 'pushed',
            details: details({ pushedSinceReview: true }),
          },
        ]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    expect(review.getByRole('listitem')).toHaveAttribute('data-rule', 'rereview')
    expect(review.getByText('Re-review', { selector: 'span' })).toHaveClass('text-accent')
    expect(review.getByRole('button', { name: 'Re-review' })).toBeInTheDocument()
  })

  it('says what new activity brought an item back early', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([
          {
            ...fresh,
            details: details(),
            snoozedUntil: '2026-06-15T11:00:00Z',
            wokeBy: { commits: 2, forcePushed: false, review: 'approved', comments: 0, ready: false },
          },
        ]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')

    expect(review.getByText(/· back early: approved, 2 new commits$/)).toBeInTheDocument()
    expect(review.queryByText(/back from snooze/)).not.toBeInTheDocument()
  })

  it('never lets an older answer replace a newer one', async () => {
    const dismissal = deferred<InboxSnapshot>()
    platform.dismissItem.mockReturnValue(dismissal.promise)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    // The shell's update after the dismissal is read first, and already has it.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([{ ...fresh, title: 'Read later', dismissedAt: FIXED_NOW.toISOString() }]) }),
    )
    send('inbox:updated')
    expect(await review.findByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()

    // The dismissal's own, older answer arrives last and is not shown.
    await act(async () => {
      dismissal.resolve(snapshot({ reviewRequested: list([fresh]) }))
      await Promise.resolve()
    })

    expect(review.getByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()
    expect(review.queryByRole('button', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    expect(await screen.findByRole('status')).toHaveTextContent('Dismissed · Add the widget cache')
  })
})

describe('InboxView at nil', () => {
  const refreshed = '2026-06-15T11:55:00Z'
  const last = item({ id: 1, title: 'Add the widget cache' })

  // party finds the party, when there is one, and terminal its terminal, which only the
  // full party shows.
  const party = () => screen.queryByRole('region', { name: 'inbox == nil' })
  const terminal = () => screen.queryByRole('figure', { name: 'Terminal' })
  const confetti = () => screen.queryAllByTestId('confetti').length

  // milestones stands in for the milestones as they keep their log: an earned nil unlocks
  // the first nil, and confetti flies for the first loud one only, as for the first in a
  // day.
  function milestones() {
    let flown = false

    platform.reachedNil.mockImplementation((reach) => {
      const confetti = reach.earned && reach.loud && !flown
      flown ||= confetti

      return Promise.resolve(
        nilMoment({
          earned: reach.earned,
          cleared: reach.cleared,
          count: reach.earned ? 1 : 0,
          unlocked: reach.earned ? [{ kind: 'first', n: 1 }] : [],
          confetti,
        }),
      )
    })
  }

  it('throws a party in place of the lists once a refresh finds every list empty', async () => {
    milestones()
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()
    // Opening the page at nil is finding it empty: it unlocks nothing, and throws nothing.
    expect(platform.reachedNil).toHaveBeenCalledExactlyOnceWith({ earned: false, cleared: 0, loud: true })
    expect(screen.queryByText(/Achievement unlocked/)).not.toBeInTheDocument()
    expect(confetti()).toBe(0)
    // With nothing set aside, no list shows, and the party fills the page.
    expect(terminal()).toBeInTheDocument()
    for (const title of ['Review requested', 'Yours']) {
      expect(screen.queryByRole('region', { name: title })).not.toBeInTheDocument()
    }
  })

  it('keeps a list that holds what was snoozed beside the party, as a strip above it', async () => {
    const snoozed = { ...last, snoozedUntil: '2026-06-18T12:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, yours: list([snoozed]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()
    expect((await section('Yours')).getByRole('tab', { name: 'Snoozed 1' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Review requested' })).not.toBeInTheDocument()
    // Arriving at nil leaves the page to the list: the party is a strip, without its terminal.
    expect(terminal()).not.toBeInTheDocument()

    // Its run brings the party in full, with a button to fold it again.
    await userEvent.click(screen.getByRole('button', { name: 'go run ./party' }))
    expect(terminal()).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Collapse the party' }))
    expect(terminal()).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'go run ./party --again' })).toBeInTheDocument()
  })

  it('is a strip when emptied above what was set aside, and folds once a list turns to it', async () => {
    milestones()
    const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]), yours: list([snoozed]) }),
    )
    platform.dismissItem.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
        yours: list([snoozed]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Dismiss' }))

    // Earned, the strip unlocks the achievement, and leaves the page to the list below it.
    expect(await screen.findByText(/Achievement unlocked/)).toBeInTheDocument()
    expect(terminal()).not.toBeInTheDocument()

    // Its run brings it in full; turning to what was set aside is getting back to work, and
    // it folds.
    await userEvent.click(screen.getByRole('button', { name: 'go run ./party' }))
    expect(terminal()).toBeInTheDocument()

    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('tab', { name: 'Snoozed 1' }))

    expect(terminal()).not.toBeInTheDocument()
    expect(party()).toHaveTextContent('Achievement unlocked')
    expect(yours.getByRole('button', { name: 'Bump the parser' })).toBeInTheDocument()

    // Turning back to the list's own tab leaves it folded, so nothing jumps.
    await userEvent.click(yours.getByRole('tab', { name: 'Yours 0' }))
    expect(terminal()).not.toBeInTheDocument()
  })

  it('stays folded for the visit, through a restore and a second dismissal', async () => {
    milestones()
    const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
    const dismissed = snapshot({
      lastRefreshedAt: refreshed,
      reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
      yours: list([snoozed]),
    })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]), yours: list([snoozed]) }),
    )
    platform.dismissItem.mockResolvedValue(dismissed)
    platform.restoreItem.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]), yours: list([snoozed]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))
    await userEvent.click(await screen.findByRole('button', { name: 'go run ./party' }))
    expect(terminal()).toBeInTheDocument()
    await userEvent.click(await review.findByRole('tab', { name: 'Dismissed 1' }))
    expect(terminal()).not.toBeInTheDocument()

    // Restoring the item ends the party; dismissing it again earns another, as a strip, so
    // the page doesn't jump while the user is still at work.
    await userEvent.click(review.getByRole('button', { name: 'Restore' }))
    await waitFor(() => {
      expect(party()).not.toBeInTheDocument()
    })
    await userEvent.click(review.getByRole('tab', { name: 'Review requested 1' }))
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toHaveTextContent('Achievement unlocked')
    expect(terminal()).not.toBeInTheDocument()
    // Each party reported once, each earned.
    expect(platform.reachedNil.mock.calls.map(([reach]) => reach.earned)).toEqual([true, true])
  })

  it('starts each visit as it comes', async () => {
    const snoozed = { ...last, snoozedUntil: '2026-06-18T12:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, yours: list([snoozed]) }))
    const { rerender } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'go run ./party' }))
    expect(terminal()).toBeInTheDocument()

    rerender(<Harness launch={launchOptions} clock={fixedNow} showing={false} />)
    rerender(<Harness launch={launchOptions} clock={fixedNow} showing />)

    expect(await screen.findByRole('button', { name: 'go run ./party' })).toBeInTheDocument()
    expect(terminal()).not.toBeInTheDocument()
  })

  it('keeps the list a tab was chosen in where it stood as the party folds', async () => {
    const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, yours: list([snoozed]) }))
    // The page scrolls in its own scroller, as App's main does.
    const scroller = document.body.appendChild(document.createElement('main'))
    scroller.style.overflowY = 'auto'
    render(<Harness launch={launchOptions} clock={fixedNow} />, { container: scroller })

    await userEvent.click(await screen.findByRole('button', { name: 'go run ./party' }))
    const yours = screen.getByRole('region', { name: 'Yours' })
    // The list stands lower in the window while the party fills the page above it.
    vi.spyOn(yours, 'getBoundingClientRect').mockImplementation(() =>
      DOMRect.fromRect({ y: terminal() === null ? 150 : 700, height: 200 }),
    )
    scroller.scrollTop = 900

    await userEvent.click(within(yours).getByRole('tab', { name: 'Snoozed 1' }))

    expect(terminal()).not.toBeInTheDocument()
    expect(scroller.scrollTop).toBe(350)
  })

  it('throws no party before the first refresh, after an error, or while anything is left', async () => {
    platform.getInboxSnapshot.mockResolvedValueOnce(snapshot())
    const { unmount } = render(<Harness launch={launchOptions} clock={fixedNow} />)
    expect(await screen.findByText('Not refreshed yet')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()
    })
    expect(party()).not.toBeInTheDocument()
    unmount()

    platform.getInboxSnapshot.mockResolvedValueOnce(snapshot({ lastRefreshedAt: refreshed, lastError: 'rate limited' }))
    const view = render(<Harness launch={launchOptions} clock={fixedNow} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('rate limited')
    expect(party()).not.toBeInTheDocument()
    view.unmount()

    platform.getInboxSnapshot.mockResolvedValueOnce(snapshot({ lastRefreshedAt: refreshed, yours: list([last]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)
    expect(await screen.findByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(party()).not.toBeInTheDocument()
    expect(platform.reachedNil).not.toHaveBeenCalled()
  })

  it('unlocks the achievement when the last item is dismissed, and leaves with an undo', async () => {
    milestones()
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    platform.dismissItem.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
      }),
    )
    platform.restoreItem.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    expect(party()).not.toBeInTheDocument()

    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByText(/Achievement unlocked/)).toHaveTextContent('Achievement unlocked · First nil')
    expect(platform.reachedNil).toHaveBeenCalledExactlyOnceWith({ earned: true, cleared: 1, loud: true })
    expect(party()).toHaveTextContent('Inbox zero is for amateurs. You hit nil.')
    expect(confetti()).toBe(earnedBurst)
    // The dismissed item still shows in its list's tab, so the party is a strip; its run
    // brings the terminal, which counts it.
    expect(terminal()).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'go run ./party' }))
    expect(within(screen.getByRole('figure', { name: 'Terminal' })).getByText('dismissed')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(await review.findByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(party()).not.toBeInTheDocument()
  })

  it('reports the most the inbox held on the way to nil as what was cleared', async () => {
    const other = item({ id: 2, number: 8, title: 'Bump the parser' })
    const dismissedAt = FIXED_NOW.toISOString()
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]), yours: list([other]) }),
    )
    platform.dismissItem
      .mockResolvedValueOnce(
        snapshot({
          lastRefreshedAt: refreshed,
          reviewRequested: list([{ ...last, dismissedAt }]),
          yours: list([other]),
        }),
      )
      .mockResolvedValueOnce(
        snapshot({
          lastRefreshedAt: refreshed,
          reviewRequested: list([{ ...last, dismissedAt }]),
          yours: list([{ ...other, dismissedAt }]),
        }),
      )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Dismiss' }))
    await userEvent.click((await section('Yours')).getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()
    expect(platform.reachedNil).toHaveBeenCalledExactlyOnceWith({ earned: true, cleared: 2, loud: true })
  })

  it('throws confetti on its own only when the milestones say so', async () => {
    milestones()
    const dismissed = snapshot({
      lastRefreshedAt: refreshed,
      reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
    })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    platform.dismissItem.mockResolvedValue(dismissed)
    platform.restoreItem.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    const { rerender } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByText(/Achievement unlocked/)).toBeInTheDocument()
    expect(confetti()).toBe(earnedBurst)

    // Leaving for another page and coming back finds the inbox at nil: a party of its own,
    // which unlocks nothing and throws nothing.
    rerender(<Harness launch={launchOptions} clock={fixedNow} showing={false} />)
    rerender(<Harness launch={launchOptions} clock={fixedNow} showing />)

    expect(await screen.findByRole('button', { name: 'go run ./party' })).toBeInTheDocument()
    expect(platform.reachedNil).toHaveBeenLastCalledWith({ earned: false, cleared: 0, loud: true })
    expect(confetti()).toBe(0)

    // Bringing the item back and emptying the inbox again earns the party, but the confetti
    // has flown today.
    const again = await section('Review requested')
    await userEvent.click(again.getByRole('tab', { name: 'Dismissed 1' }))
    await userEvent.click(again.getByRole('button', { name: 'Restore' }))
    await waitFor(() => {
      expect(party()).not.toBeInTheDocument()
    })
    await userEvent.click(again.getByRole('tab', { name: 'Review requested 1' }))
    await userEvent.click(again.getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByText(/Achievement unlocked/)).toBeInTheDocument()
    expect(platform.reachedNil).toHaveBeenCalledTimes(3)
    expect(confetti()).toBe(0)
  })

  it('counts a party shown again with nothing come back as found, not earned again', async () => {
    milestones()
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    platform.dismissItem.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
      }),
    )
    const { rerender } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Dismiss' }))
    expect(await screen.findByText(/Achievement unlocked/)).toBeInTheDocument()

    // A filter hides the party, and clearing it shows another.
    rerender(<Harness launch={launchOptions} clock={fixedNow} query="widget" />)
    await waitFor(() => {
      expect(party()).not.toBeInTheDocument()
    })
    rerender(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()
    expect(platform.reachedNil.mock.calls.map(([reach]) => reach.earned)).toEqual([true, false])
  })

  it('shows the party without a chip when the milestones cannot answer', async () => {
    platform.reachedNil.mockRejectedValue(new Error('database is locked'))
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()
    expect(screen.queryByTestId('nil-chip')).not.toBeInTheDocument()
    expect(confetti()).toBe(0)
  })

  it('plays another flourish at the next party', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed }))
    const { rerender } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect((await screen.findByRole('region', { name: 'inbox == nil' })).dataset.flourish).toBe('glint')

    rerender(<Harness launch={launchOptions} clock={fixedNow} showing={false} />)
    rerender(<Harness launch={launchOptions} clock={fixedNow} showing />)

    await waitFor(() => {
      expect(party()?.dataset.flourish).toBe('hop')
    })
  })

  it('reports a quiet nil with celebrations quiet, and throws no confetti of its own', async () => {
    platform.reachedNil.mockImplementation((reach) =>
      Promise.resolve(nilMoment({ earned: reach.earned, unlocked: [{ kind: 'first', n: 1 }], confetti: true })),
    )
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([last]) }))
    platform.dismissItem.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        reviewRequested: list([{ ...last, dismissedAt: FIXED_NOW.toISOString() }]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} celebrations="quiet" />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Dismiss' }))

    expect(await screen.findByText(/Achievement unlocked/)).toBeInTheDocument()
    expect(platform.reachedNil).toHaveBeenCalledExactlyOnceWith({ earned: true, cleared: 1, loud: false })
    expect(confetti()).toBe(0)
  })

  it('is a still strip with celebrations off, even with nothing set aside', async () => {
    milestones()
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed }))
    render(<Harness launch={launchOptions} clock={fixedNow} celebrations="off" />)

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toHaveClass('nil-still')
    expect(terminal()).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'go run ./party' })).not.toBeInTheDocument()
    // The log still keeps the streak.
    expect(platform.reachedNil).toHaveBeenCalledExactlyOnceWith({ earned: false, cleared: 0, loud: false })
  })
})

describe('InboxView empty lists', () => {
  const refreshed = '2026-06-15T11:55:00Z'
  const fresh = item({ id: 1, title: 'Add the widget cache' })
  const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
  const dismissed = item({ id: 3, number: 9, title: 'Rename the flag', dismissedAt: '2026-06-15T09:00:00Z' })
  const muted = item({ id: 4, number: 11, title: 'Quiet change', repo: 'acme-org/quiet', repoRule: 'muted' })

  it('hides a list with nothing in any tab, and shows the ones that hold something', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        yours: list([muted, item({ id: 5, kind: 'issue', number: 31, title: 'Crash on start' })]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const yours = await section('Yours')
    expect(yours.getByRole('tab', { name: 'Muted 1' })).toBeInTheDocument()
    expect(yours.getByRole('button', { name: 'Crash on start' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Review requested' })).not.toBeInTheDocument()
  })

  it('shows a list that holds only what was snoozed, dismissed, or muted', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        lastRefreshedAt: refreshed,
        reviewRequested: list([snoozed]),
        yours: list([dismissed, muted]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect((await section('Review requested')).getByRole('tab', { name: 'Snoozed 1' })).toBeInTheDocument()
    const yours = await section('Yours')
    expect(yours.getByRole('tab', { name: 'Dismissed 1' })).toBeInTheDocument()
    expect(yours.getByRole('tab', { name: 'Muted 1' })).toBeInTheDocument()
  })

  it('hides a list emptied on another tab, which comes back on its own tab once an item arrives', async () => {
    platform.getInboxSnapshot
      .mockResolvedValueOnce(snapshot({ lastRefreshedAt: refreshed, yours: list([dismissed]) }))
      .mockResolvedValueOnce(snapshot({ lastRefreshedAt: refreshed }))
      .mockResolvedValueOnce(snapshot({ lastRefreshedAt: refreshed, yours: list([fresh]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const authored = await section('Yours')
    await userEvent.click(authored.getByRole('tab', { name: 'Dismissed 1' }))
    expect(authored.getByRole('button', { name: 'Rename the flag' })).toBeInTheDocument()

    send('inbox:updated')

    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()
    })

    send('inbox:updated')

    const back = await section('Yours')
    expect(back.getByRole('tab', { name: 'Yours 1' })).toHaveAttribute('aria-selected', 'true')
    expect(back.getByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(back.queryByText(/Nothing dismissed/)).not.toBeInTheDocument()
  })

  it('keeps an empty list hidden while the inbox is filtered', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([fresh]) }),
    )
    const view = render(<Harness launch={launchOptions} clock={fixedNow} query="widget" />)

    expect(
      (await section('Review requested')).getByRole('button', { name: 'Add the widget cache' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()

    view.rerender(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('region', { name: 'Review requested' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()
  })
})

describe('InboxView reveal', () => {
  const fresh = item({ id: 1, title: 'Add the widget cache' })
  const snoozed = item({ id: 2, number: 8, title: 'Bump the parser', snoozedUntil: '2026-06-18T12:00:00Z' })
  const assigned = item({ id: 5, number: 21, title: 'Crash on start' })
  const scrolled = vi.fn()

  beforeEach(() => {
    // jsdom does not scroll; the row's call is what matters.
    Element.prototype.scrollIntoView = scrolled
  })

  afterEach(() => {
    delete (Element.prototype as Partial<Element>).scrollIntoView
  })

  // rowOf returns the row of the item titled title in a list.
  function rowOf(list: Awaited<ReturnType<typeof section>>, title: string): HTMLElement {
    const row = list.getByRole('button', { name: title }).closest('li')

    if (row === null) {
      throw new Error(`no row shows ${title}`)
    }

    return row
  }

  it('opens a collapsed list at the tab that holds the item, and highlights its row for a moment', async () => {
    platform.getCollapsedSections.mockResolvedValue(['reviewRequested'])
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh, snoozed]) }))
    // Fake time runs along with real time, so the queries' own waits still pass.
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })

    render(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 2, seq: 1 }} />)

    const review = await section('Review requested')
    await waitFor(() => {
      expect(review.getByRole('button', { name: 'Collapse Review requested' })).toHaveAttribute('aria-expanded', 'true')
    })
    expect(platform.setSectionCollapsed).toHaveBeenCalledWith('reviewRequested', false)
    expect(review.getByRole('tab', { name: 'Snoozed 1' })).toHaveAttribute('aria-selected', 'true')

    const row = rowOf(review, 'Bump the parser')
    expect(row).toHaveAttribute('data-highlighted', 'true')
    await waitFor(() => {
      expect(scrolled).toHaveBeenCalledWith(expect.objectContaining({ block: 'center' }))
    })

    act(() => {
      vi.advanceTimersByTime(2400)
    })

    expect(row).not.toHaveAttribute('data-highlighted')
  })

  it('shows an item in the list that holds it, and leaves a list collapsed afterwards alone', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh]), yours: list([assigned]) }))

    const { rerender } = render(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 5, seq: 1 }} />)

    const yours = await section('Yours')
    await waitFor(() => {
      expect(rowOf(yours, 'Crash on start')).toHaveAttribute('data-highlighted', 'true')
    })
    expect(rowOf(await section('Review requested'), 'Add the widget cache')).not.toHaveAttribute('data-highlighted')

    // Collapsing the list after the reveal keeps it collapsed.
    await userEvent.click(yours.getByRole('button', { name: 'Collapse Yours' }))
    rerender(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 5, seq: 1 }} />)
    expect(yours.getByRole('button', { name: 'Expand Yours' })).toBeInTheDocument()

    // Asking again opens it again.
    rerender(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 5, seq: 2 }} />)
    await waitFor(() => {
      expect(yours.getByRole('button', { name: 'Collapse Yours' })).toBeInTheDocument()
    })
  })

  it('ignores an item that is in no list', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([fresh]) }))

    render(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 99, seq: 1 }} />)

    const review = await section('Review requested')
    expect(rowOf(review, 'Add the widget cache')).not.toHaveAttribute('data-highlighted')
    expect(scrolled).not.toHaveBeenCalled()
  })
})

describe('InboxView’s projects tip', () => {
  // needsScope is an inbox with an issue whose token can't read projects.
  const needsScope = () =>
    snapshot({
      yours: list([item({ id: 2, kind: 'issue', title: 'Fix the login page', details: details() })]),
      projectAccess: 'needs_scope',
    })

  beforeEach(() => {
    platform.getInboxSnapshot.mockResolvedValue(needsScope())
  })

  it('offers to show issue projects while the token cannot read them', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(
      await screen.findByRole('region', { name: 'See where your issues stand in their projects' }),
    ).toBeInTheDocument()
    expect(screen.getByText('gh auth refresh -s read:project')).toBeInTheDocument()
  })

  it('offers nothing when the token reads projects', async () => {
    platform.getInboxSnapshot.mockResolvedValue({ ...needsScope(), projectAccess: 'on' })
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await section('Yours')
    expect(screen.queryByRole('region', { name: /projects/ })).not.toBeInTheDocument()
  })

  it('checks again with a refresh, then says the projects are on and shows them', async () => {
    platform.refreshInbox.mockResolvedValue(
      snapshot({
        yours: list([
          item({ id: 2, kind: 'issue', title: 'Fix the login page', details: details({ projects: [project()] }) }),
        ]),
        projectAccess: 'on',
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Check again' }))

    expect(platform.refreshInbox).toHaveBeenCalled()
    expect(await screen.findByRole('region', { name: 'Projects are on.' })).toBeInTheDocument()
    // The issue's status is its story, and its pill in the state column.
    expect((await section('Yours')).getAllByText('In progress')).toHaveLength(2)

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('region', { name: 'Projects are on.' })).not.toBeInTheDocument()
    expect(dismissProjects).not.toHaveBeenCalled()
  })

  it('puts the offer away for good', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Don’t show this again' }))

    expect(dismissProjects).toHaveBeenCalledOnce()
    expect(screen.queryByRole('region', { name: /projects/ })).not.toBeInTheDocument()
  })
})

describe('InboxView’s list sort', () => {
  // assigned is an inbox whose Assigned list holds issues in a project, newest first.
  const assigned = () =>
    snapshot({
      yours: list([
        item({
          id: 1,
          kind: 'issue',
          title: 'Deferred work',
          details: details({ projects: [project({ status: 'Deferred', statusColor: '#e16f24' })] }),
        }),
        item({ id: 2, kind: 'issue', title: 'Work with no project', details: details() }),
        item({
          id: 3,
          kind: 'issue',
          title: 'Ready work',
          details: details({ projects: [project({ status: 'Ready', statusColor: '#218bff' })] }),
        }),
        item({ id: 4, kind: 'issue', title: 'Work under way', details: details({ projects: [project()] }) }),
      ]),
    })

  // titles lists the titles of a list's rows, top first.
  const titles = (rows: Awaited<ReturnType<typeof section>>) =>
    rows
      .getAllByRole('listitem')
      .flatMap((row) => (row.dataset.itemId === undefined ? [] : [row.querySelector('button')?.textContent]))

  it('sorts a list by project status, and back to newest first', async () => {
    platform.getInboxSnapshot.mockResolvedValue(assigned())
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    expect(titles(shown)).toEqual(['Deferred work', 'Work with no project', 'Ready work', 'Work under way'])

    await userEvent.click(shown.getByRole('radio', { name: 'Status' }))

    expect(titles(shown)).toEqual(['Work under way', 'Ready work', 'Deferred work', 'Work with no project'])
    expect(platform.setListSort).toHaveBeenCalledWith('yours', 'status')

    await userEvent.click(shown.getByRole('radio', { name: 'Recent' }))
    expect(titles(shown)).toEqual(['Deferred work', 'Work with no project', 'Ready work', 'Work under way'])
    expect(platform.setListSort).toHaveBeenLastCalledWith('yours', 'recent')
  })

  it('sorts Review requested by repository and by author, without Status, its pinned card in Pinned', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        // Pinned first, then newest first, as the inbox lists them.
        reviewRequested: list([
          item({
            id: 4,
            number: 4,
            title: 'Pinned docs by Zed',
            repo: 'acme-org/zeta',
            author: 'zed',
            pinnedAt: '2026-06-15T10:00:00Z',
          }),
          item({ id: 1, number: 1, title: 'Web by Zoe', repo: 'acme-org/web', author: 'zoe' }),
          item({ id: 2, number: 2, title: 'API by Bo', repo: 'acme-org/api', author: 'bo' }),
          item({ id: 3, number: 3, title: 'Web by Ana', repo: 'acme-org/web', author: 'ana' }),
        ]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Review requested')
    const sort = within(shown.getByRole('radiogroup', { name: 'Sort Review requested by' }))
    expect(sort.getAllByRole('radio').map((radio) => radio.closest('label')?.textContent)).toEqual([
      'Recent',
      'Repo',
      'Author',
    ])
    expect(titles(shown)).toEqual(['Web by Zoe', 'API by Bo', 'Web by Ana'])
    expect(titles(await section('Pinned'))).toEqual(['Pinned docs by Zed'])

    await userEvent.click(sort.getByRole('radio', { name: 'Repo' }))
    expect(titles(shown)).toEqual(['API by Bo', 'Web by Zoe', 'Web by Ana'])
    expect(platform.setListSort).toHaveBeenCalledWith('reviewRequested', 'repo')

    await userEvent.click(sort.getByRole('radio', { name: 'Author' }))
    expect(titles(shown)).toEqual(['Web by Ana', 'API by Bo', 'Web by Zoe'])
    expect(platform.setListSort).toHaveBeenLastCalledWith('reviewRequested', 'author')
  })

  it('opens sorted by repository as it was left', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([
          item({ id: 1, number: 1, title: 'Web change', repo: 'acme-org/web' }),
          item({ id: 2, number: 2, title: 'API change', repo: 'acme-org/api' }),
        ]),
      }),
    )
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ sorts: { reviewRequested: 'repo' } }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Review requested')
    expect(shown.getByRole('radio', { name: 'Repo' })).toBeChecked()
    expect(titles(shown)).toEqual(['API change', 'Web change'])
  })

  it('opens sorted by status as it was left, in the user’s order', async () => {
    platform.getInboxSnapshot.mockResolvedValue(assigned())
    platform.getInboxOrder.mockResolvedValue(
      inboxOrder({ sorts: { yours: 'status' }, statusOrder: ['Deferred', 'In progress', 'Ready'] }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    expect(shown.getByRole('radio', { name: 'Status' })).toBeChecked()
    expect(titles(shown)).toEqual(['Deferred work', 'Work under way', 'Ready work', 'Work with no project'])
  })

  it('offers the sort whatever a list holds, and no Status without project statuses', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ yours: list([item({ id: 2, kind: 'issue', details: details() })]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const one = await section('Yours')
    expect(one.getByRole('radiogroup', { name: 'Sort Yours by' })).toBeInTheDocument()
    expect(one.queryByRole('radio', { name: 'Status' })).not.toBeInTheDocument()

    await userEvent.click(one.getByRole('button', { name: 'Collapse Yours' }))
    expect(
      one.queryByRole('radiogroup', { name: 'Sort Yours by' }),
      'a collapsed list has none',
    ).not.toBeInTheDocument()
  })

  it('shows the Snoozed, Dismissed, and Muted tabs as icons where the header is narrow', async () => {
    platform.getInboxSnapshot.mockResolvedValue(assigned())
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    for (const name of ['Snoozed', 'Dismissed', 'Muted']) {
      expect(shown.getByRole('tab', { name })).toHaveAttribute('title', name)
      expect(within(shown.getByRole('tab', { name })).getByText(name)).toHaveClass('@max-[60rem]:sr-only')
    }
    expect(within(shown.getByRole('tab', { name: /^Yours/ })).getByText('Yours')).not.toHaveClass(
      '@max-[60rem]:sr-only',
    )
  })

  it('sorts the Muted tab too, with the list’s one choice', async () => {
    const muted = (id: number, title: string, author: string) =>
      item({ id, number: id, title, author, repo: 'acme-org/muted-repo', repoRule: 'muted' })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([
          item({ id: 1, title: 'Not muted' }),
          muted(2, 'Muted by Zoe', 'zoe'),
          muted(3, 'Muted by Ana', 'ana'),
          muted(4, 'Muted by Bo', 'bo'),
        ]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Review requested')
    await userEvent.click(shown.getByRole('tab', { name: /^Muted/ }))
    expect(titles(shown)).toEqual(['Muted by Zoe', 'Muted by Ana', 'Muted by Bo'])
    expect(shown.getByRole('radio', { name: 'Recent' }).closest('label')).toHaveAttribute(
      'title',
      'Newest activity first',
    )

    await userEvent.click(shown.getByRole('radio', { name: 'Author' }))
    expect(titles(shown)).toEqual(['Muted by Ana', 'Muted by Bo', 'Muted by Zoe'])
    expect(platform.setListSort).toHaveBeenLastCalledWith('reviewRequested', 'author')

    await userEvent.click(shown.getByRole('tab', { name: /^Review requested/ }))
    expect(shown.getByRole('radio', { name: 'Author' }), 'one choice for every tab').toBeChecked()
  })
})

describe('InboxView’s kind switch', () => {
  // mixed is an inbox whose Assigned list holds a pull request between two issues.
  const mixed = () =>
    snapshot({
      yours: list([
        item({ id: 1, kind: 'issue', title: 'An issue', details: details() }),
        item({ id: 2, kind: 'pr', title: 'A pull request', details: details() }),
        item({ id: 3, kind: 'issue', title: 'Another issue', details: details() }),
      ]),
    })

  // titles lists the titles of a list's rows, top first.
  const titles = (rows: Awaited<ReturnType<typeof section>>) =>
    rows
      .getAllByRole('listitem')
      .flatMap((row) => (row.dataset.itemId === undefined ? [] : [row.querySelector('button')?.textContent]))

  it('shows only a list’s issues or pull requests, counting them against the whole list', async () => {
    platform.getInboxSnapshot.mockResolvedValue(mixed())
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    expect(shown.getByRole('radio', { name: 'All' })).toBeChecked()

    await userEvent.click(shown.getByRole('radio', { name: 'Issues' }))
    expect(titles(shown)).toEqual(['An issue', 'Another issue'])
    expect(shown.getByRole('tab', { name: /Yours/ })).toHaveTextContent('2 of 3')
    expect(platform.setListKind).toHaveBeenCalledWith('yours', 'issue')

    await userEvent.click(shown.getByRole('radio', { name: 'PRs' }))
    expect(titles(shown)).toEqual(['A pull request'])

    await userEvent.click(shown.getByRole('radio', { name: 'All' }))
    expect(titles(shown)).toEqual(['An issue', 'A pull request', 'Another issue'])
    expect(shown.getByRole('tab', { name: /Yours/ })).toHaveTextContent('3')
  })

  it('narrows the Snoozed tab too, offering the switch there while it holds both kinds', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        yours: list([
          item({ id: 1, kind: 'issue', title: 'An issue', details: details() }),
          item({ id: 4, kind: 'pr', title: 'A snoozed pull request', snoozedUntil: '2026-06-20T09:00:00Z' }),
          item({ id: 5, kind: 'issue', title: 'A snoozed issue', snoozedUntil: '2026-06-20T09:00:00Z' }),
        ]),
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    expect(shown.queryByRole('radiogroup', { name: 'Show in Yours' }), 'its own tab holds issues only').toBeNull()

    await userEvent.click(shown.getByRole('tab', { name: /Snoozed/ }))
    expect(titles(shown)).toEqual(['A snoozed pull request', 'A snoozed issue'])

    await userEvent.click(shown.getByRole('radio', { name: 'PRs' }))
    expect(titles(shown)).toEqual(['A snoozed pull request'])
    expect(shown.getByRole('tab', { name: /Snoozed/ })).toHaveTextContent('1')
    expect(platform.setListKind).toHaveBeenCalledWith('yours', 'pr')

    await userEvent.click(shown.getByRole('tab', { name: /Yours/ }))
    expect(shown.getByText('No pull requests here.'), 'the list2019s own tab is narrowed too').toBeInTheDocument()
  })

  it('opens showing the kind it was left on, and says when that kind has none', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ yours: list([item({ id: 1, kind: 'issue', title: 'An issue', details: details() })]) }),
    )
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ kinds: { yours: 'pr' } }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const shown = await section('Yours')
    expect(shown.getByRole('radio', { name: 'PRs' }), 'still offered, to turn it back').toBeChecked()
    expect(shown.getByText('No pull requests here.')).toBeInTheDocument()

    await userEvent.click(shown.getByRole('button', { name: 'Show all' }))
    expect(titles(shown)).toEqual(['An issue'])
    expect(platform.setListKind).toHaveBeenCalledWith('yours', 'all')
    expect(shown.queryByRole('radiogroup', { name: 'Show in Yours' }), 'one kind only').not.toBeInTheDocument()
  })

  it('shows every item again to reveal a card of the kind the list leaves out', async () => {
    platform.getInboxSnapshot.mockResolvedValue(mixed())
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ kinds: { yours: 'issue' } }))
    render(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 2, seq: 1 }} />)

    const shown = await section('Yours')
    await waitFor(() => {
      expect(titles(shown)).toContain('A pull request')
    })
    expect(shown.getByRole('radio', { name: 'All' })).toBeChecked()
    expect(platform.setListKind).toHaveBeenCalledWith('yours', 'all')
  })
})

describe('InboxView edits on GitHub', () => {
  const assignedIssue = item({ id: 5, kind: 'issue', number: 9, title: 'Fix the flaky test', assigned: true })
  const asked = item({ id: 6, number: 11, title: 'Tune the cache', reviewRequest: 'you', reviewTeams: ['backend'] })

  // choose opens the menu of the one row in a list and picks one of its items.
  async function choose(list: Awaited<ReturnType<typeof section>>, label: string) {
    await userEvent.click(list.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: label }))
  }

  it('unassigns the user on GitHub, and confirms once the item has left the list', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([assignedIssue]) }))
    platform.unassignItem.mockImplementation(storing(snapshot()))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const assigned = await section('Yours')
    await choose(assigned, 'Unassign me')

    expect(platform.unassignItem).toHaveBeenCalledWith(5)
    expect(await screen.findByRole('status')).toHaveTextContent('Unassigned you on GitHub · Fix the flaky test')
    expect(assigned.queryByRole('button', { name: 'Fix the flaky test' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument()
    // What the edit did on GitHub is the user's own, so it counts as seen.
    expect(platform.markItemsSeen).toHaveBeenCalledExactlyOnceWith([5])
  })

  it('nudges the author of a pull request waiting on them, and says so with the comment', async () => {
    const waiting = item({
      id: 7,
      number: 434,
      title: 'Add the widget cache',
      author: 'contributor-a',
      assigned: true,
      updatedAt: '2026-06-01T09:00:00Z',
      details: details({ viewerVerdict: 'changes' }),
    })
    const url = 'https://github.com/acme-org/example-repo/pull/434#issuecomment-1'
    const after = snapshot({ yours: list([{ ...waiting, nudgedAt: FIXED_NOW.toISOString() }]) })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([waiting]) }))
    platform.reviewReplies.mockResolvedValue(
      replyList({ replies: [{ id: 31, name: 'Nudge the author', nickname: 'Nudge', action: 'comment' }], nudge: 31 }),
    )
    platform.fillReply.mockResolvedValue('Hi @contributor-a, any news?')
    platform.nudgeAuthor.mockImplementation(() => {
      platform.getInboxSnapshot.mockResolvedValue(after)

      return Promise.resolve({ snapshot: after, url })
    })
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('button', { name: 'Nudge' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Nudge @contributor-a' }))
    await waitFor(() => {
      expect(dialog.getByRole('textbox', { name: 'Your comment' })).toHaveValue('Hi @contributor-a, any news?')
    })
    await userEvent.click(dialog.getByRole('button', { name: 'Post comment' }))

    expect(platform.nudgeAuthor).toHaveBeenCalledExactlyOnceWith({ itemId: 7, body: 'Hi @contributor-a, any news?' })
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Nudged @contributor-a on example-repo #434 · Add the widget cache',
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(yours.getByText(/you nudged them just now/)).toBeInTheDocument()
    expect(yours.queryByRole('button', { name: 'Nudge' }), 'not again until it is quiet again').not.toBeInTheDocument()
    // The comment is the user's own activity, so the item counts as seen.
    expect(platform.markItemsSeen).toHaveBeenCalledExactlyOnceWith([7])

    await userEvent.click(screen.getByRole('button', { name: 'View comment' }))
    expect(platform.openExternal).toHaveBeenCalledWith(url)
  })

  it('nudges a person from Waiting on people, on Slack, snoozing every pull request, with one Undo', async () => {
    const pull = (id: number, number: number, repo: string) =>
      item({
        id,
        number,
        repo,
        title: `Change ${String(number)}`,
        url: `https://github.com/${repo}/pull/${String(number)}`,
        author: 'contributor-a',
        assigned: true,
        updatedAt: '2026-06-01T09:00:00Z',
        details: details({ viewerVerdict: 'changes' }),
      })
    const first = pull(7, 434, 'acme-org/example-repo')
    const second = pull(8, 12, 'acme-org/other-repo')
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([first, second]) }))
    platform.snoozeItem.mockImplementation((id) =>
      Promise.resolve(
        snapshot({
          yours: list([first, second].map((i) => (i.id === id ? { ...i, snoozedUntil: '2026-06-18T12:00:00Z' } : i))),
        }),
      ),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Waiting on 1 person' }))
    const people = within(screen.getByRole('dialog', { name: 'Waiting on 1 person' }))
    await userEvent.click(people.getByRole('button', { name: 'Nudge @contributor-a' }))

    const dialog = within(await screen.findByRole('dialog', { name: 'Nudge @contributor-a' }))
    await waitFor(() => {
      expect(platform.lookupContact).toHaveBeenCalledWith('contributor-a')
    })
    await userEvent.click(dialog.getByRole('radio', { name: 'Slack' }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /Then snooze all 2/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Copy message' }))

    await waitFor(() => {
      expect(platform.snoozeItem).toHaveBeenCalledTimes(2)
    })
    expect(platform.copyText).toHaveBeenCalledExactlyOnceWith(expect.stringContaining('Hi, following up on these PRs'))
    expect(platform.noteNudges).toHaveBeenCalledExactlyOnceWith({ itemIds: [7, 8], via: 'slack' })
    expect(platform.snoozeItem.mock.calls.map(([id]) => id)).toEqual([7, 8])
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Copied your message for @contributor-a and snoozed 2 pull requests until',
    )
    expect(screen.getByRole('status')).toHaveTextContent('example-repo #434, other-repo #12')
    expect(await screen.findByRole('dialog', { name: 'Waiting on 1 person' }), 'back to the list').toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => {
      expect(platform.restoreItem).toHaveBeenCalledTimes(2)
    })
  })

  it('says which snooze after a nudge was refused', async () => {
    const waiting = item({
      id: 7,
      number: 434,
      title: 'Add the widget cache',
      author: 'contributor-a',
      assigned: true,
      updatedAt: '2026-06-01T09:00:00Z',
      details: details({ viewerVerdict: 'changes' }),
    })
    const other = { ...waiting, id: 8, number: 12, repo: 'acme-org/other-repo', title: 'Cache the tokens' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([waiting, other]) }))
    platform.lookupContact.mockResolvedValue(
      contact({ login: 'contributor-a', name: '', slack: '', email: 'ada@example.com', githubName: '' }),
    )
    platform.snoozeItem.mockRejectedValue(new Error('the database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Waiting on 1 person' }))
    await userEvent.click(screen.getByRole('button', { name: 'Nudge @contributor-a' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Nudge @contributor-a' }))
    await waitFor(() => {
      expect(dialog.getByRole('radio', { name: 'Email' })).toBeChecked()
    })
    await userEvent.click(dialog.getByRole('checkbox', { name: /Then snooze all 2/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Open email' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Could not snooze')
    expect(platform.snoozeItem, 'the first refusal stops the rest').toHaveBeenCalledOnce()
    expect(platform.openExternal).toHaveBeenCalledWith(expect.stringMatching(/^mailto:ada@example\.com\?/))
  })

  it('says why an edit failed, and leaves the item where it was', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([assignedIssue]) }))
    platform.unassignItem.mockRejectedValue(new Error('GitHub kept you assigned to acme-org/example-repo#9.'))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const assigned = await section('Yours')
    await choose(assigned, 'Unassign me')

    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not unassign you from “Fix the flaky test” · GitHub kept you assigned to acme-org/example-repo#9.',
    )
    expect(assigned.getByRole('button', { name: 'Fix the flaky test' })).toBeInTheDocument()
    expect(assigned.getByRole('button', { name: 'More actions' })).toHaveAttribute('title', 'More actions')
    expect(platform.markItemsSeen, 'GitHub made no change').not.toHaveBeenCalled()
  })

  it('takes the user off a pull request’s reviewers', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([asked]) }))
    platform.removeReviewRequest.mockImplementation(storing(snapshot()))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await choose(review, 'Remove me as reviewer')

    expect(platform.removeReviewRequest).toHaveBeenCalledWith(6)
    expect(await screen.findByRole('status')).toHaveTextContent('Removed you as a reviewer on GitHub · Tune the cache')
    expect(review.queryByRole('button', { name: 'Tune the cache' })).not.toBeInTheDocument()
    expect(platform.markItemsSeen).toHaveBeenCalledExactlyOnceWith([6])
  })

  it('says which team a pull request still asks once the user is off it', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([asked]) }))
    platform.removeReviewRequest.mockImplementation(
      storing(snapshot({ reviewRequested: list([{ ...asked, reviewRequest: 'team' }]) })),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await choose(review, 'Remove me as reviewer')

    expect(await screen.findByRole('status')).toHaveTextContent(
      'Removed you as a reviewer on GitHub · It still asks the @backend team',
    )
    expect(review.getByRole('button', { name: 'Tune the cache' })).toBeInTheDocument()

    await userEvent.click(review.getByRole('button', { name: 'More actions' }))
    expect(screen.getByRole('menuitem', { name: 'Remove me as reviewer' })).toBeDisabled()
  })

  it('copies an item’s link, or says why it could not', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([asked]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await choose(review, 'Copy link')

    expect(platform.copyText).toHaveBeenCalledWith(asked.url)
    expect(await screen.findByRole('status')).toHaveTextContent(`Link copied · ${asked.url}`)

    platform.copyText.mockRejectedValue(new Error('The clipboard is not available.'))
    await choose(review, 'Copy link')

    expect(await screen.findByText('Could not copy the link')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('The clipboard is not available.')
  })
})

describe('InboxView filtering', () => {
  const later = '2026-06-20T00:00:00Z'
  // entry is an item on no branch, so only the words a test gives it match.
  const entry = (overrides: Parameters<typeof item>[0]) => item({ branch: '', ...overrides })
  const inbox = () =>
    snapshot({
      reviewRequested: list([
        entry({ id: 1, title: 'Add the widget cache', details: details() }),
        entry({ id: 2, number: 12, title: 'Fix the parser' }),
        entry({ id: 3, number: 13, title: 'Snoozed widget', snoozedUntil: later }),
      ]),
      yours: list([
        entry({ id: 4, number: 14, title: 'Write the docs' }),
        entry({ id: 5, kind: 'issue', number: 31, title: 'Crash on start' }),
        entry({ id: 6, kind: 'issue', number: 32, title: 'Crash later', snoozedUntil: later }),
      ]),
      lastRefreshedAt: '2026-06-15T11:55:00Z',
    })

  beforeEach(() => {
    platform.getInboxSnapshot.mockResolvedValue(inbox())
  })

  it('shows only the matching items, counted in each tab, with the matches marked', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} query="widget" />)

    const review = await section('Review requested')

    expect(review.getByRole('tab', { name: 'Review requested 1 of 2 matching' })).toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Snoozed 1 matching' })).toBeInTheDocument()
    expect(review.queryByRole('button', { name: 'Fix the parser' })).not.toBeInTheDocument()

    const title = review.getByRole('button', { name: 'Add the widget cache' })

    expect(title.querySelector('mark')).toHaveTextContent('widget')
    expect(review.getByText('1 of 2')).toHaveAttribute('data-filtered', 'true')
  })

  it('ends a tab the filter hides some of with how many, and clears the filter from there', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} query=" widget " />)

    const review = await section('Review requested')

    expect(review.getByText('1 more item doesn’t match “widget”')).toBeInTheDocument()

    await userEvent.click(review.getByRole('button', { name: 'Clear filter' }))

    expect(clearFilter).toHaveBeenCalledOnce()

    await userEvent.click(review.getByRole('tab', { name: 'Snoozed 1 matching' }))

    expect(review.queryByText(/match “widget”/)).not.toBeInTheDocument()
  })

  it('never leaves a list’s rows last of their parent, as the filter’s note comes and goes', async () => {
    // The app's WebKit restyles every element inside one whose :last-child changes: every
    // row, were the rows' <ul> left last as the filter's note leaves.
    const view = render(<Harness launch={launchOptions} clock={fixedNow} />)
    const rows = async () => {
      const list = (await screen.findByRole('region', { name: 'Review requested' })).querySelector(
        'ul[class~="@container"]',
      )

      if (list === null) {
        throw new Error('the list shows no rows')
      }

      return list
    }

    let list = await rows()
    expect(list.parentElement?.lastElementChild).not.toBe(list)

    view.rerender(<Harness launch={launchOptions} clock={fixedNow} query=" widget " />)
    expect(await screen.findByText('1 more item doesn’t match “widget”')).toBeInTheDocument()
    list = await rows()
    expect(list.parentElement?.lastElementChild, 'while the note shows').not.toBe(list)

    view.rerender(<Harness launch={launchOptions} clock={fixedNow} />)
    await waitFor(() => {
      expect(screen.queryByText(/match “widget”/)).not.toBeInTheDocument()
    })
    list = await rows()
    expect(list.parentElement?.lastElementChild, 'once it leaves').not.toBe(list)
  })

  it('hides a list with no match, which comes back as it was left', async () => {
    const view = render(<Harness launch={launchOptions} clock={fixedNow} />)
    const yours = await section('Yours')

    await userEvent.click(yours.getByRole('tab', { name: 'Snoozed 1' }))
    view.rerender(<Harness launch={launchOptions} clock={fixedNow} query="widget" />)

    expect(await screen.findByRole('region', { name: 'Review requested' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()

    view.rerender(<Harness launch={launchOptions} clock={fixedNow} />)

    expect((await section('Yours')).getByRole('tab', { name: 'Snoozed 1' })).toHaveAttribute('aria-selected', 'true')
  })

  it('shows a collapsed list open while filtering, leaving it collapsed', async () => {
    const view = render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Collapse Yours' }))
    view.rerender(<Harness launch={launchOptions} clock={fixedNow} query="docs" />)

    const authored = await section('Yours')

    expect(authored.getByRole('button', { name: 'Write the docs' })).toBeInTheDocument()
    expect(authored.queryByRole('button', { name: /Expand|Collapse/ })).not.toBeInTheDocument()

    view.rerender(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByRole('button', { name: 'Expand Yours' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Write the docs' })).not.toBeInTheDocument()
  })

  it('points a tab with no match to the tab that has one', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} query="later" />)

    const assigned = await section('Yours')

    expect(assigned.getByText(/No matches here/)).toBeInTheDocument()
    expect(assigned.queryByText(/Nothing here/)).not.toBeInTheDocument()

    await userEvent.click(assigned.getByRole('button', { name: '1 in Snoozed' }))

    expect(assigned.getByRole('tab', { name: 'Snoozed 1 matching' })).toHaveAttribute('aria-selected', 'true')
    expect(assigned.getByRole('button', { name: 'Crash later' })).toBeInTheDocument()
    expect(assigned.queryByText(/No matches here/)).not.toBeInTheDocument()
  })

  it('points a set-aside tab with no match back to the list', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} query="start" />)

    const assigned = await section('Yours')

    await userEvent.click(assigned.getByRole('tab', { name: 'Snoozed' }))
    await userEvent.click(assigned.getByRole('button', { name: '1 in the list' }))

    expect(assigned.getByRole('button', { name: 'Crash on start' })).toBeInTheDocument()
  })

  it('says at the top when nothing matches, and offers to clear the filter', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} query="  zzz " />)

    expect(await screen.findByText('No items match “zzz”')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Review requested' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear filter' }))

    expect(clearFilter).toHaveBeenCalledOnce()
  })

  it('says nothing matches in place of the party at nil', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: '2026-06-15T11:55:00Z' }))
    render(<Harness launch={launchOptions} clock={fixedNow} query="cache" />)

    expect(await screen.findByText('No items match “cache”')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'inbox == nil' })).not.toBeInTheDocument()
  })

  it('filters by a card’s repository, author, or label when clicked', async () => {
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    const row = review.getByRole('button', { name: 'Add the widget cache' }).closest('li') as HTMLElement

    await userEvent.click(within(row).getByRole('button', { name: 'Filter by repository acme-org/example-repo' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Filter by author octo-user' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Filter by label enhancement' }))

    expect(filterBy.mock.calls).toEqual([
      ['repo', 'acme-org/example-repo'],
      ['author', 'octo-user'],
      ['label', 'enhancement'],
    ])
  })
})

describe('InboxView review sheet', () => {
  it('opens a pull request from its title, and reports what the action came to', async () => {
    const pr = item({ id: 1, title: 'Add the widget cache' })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ yours: list([pr, item({ id: 2, number: 8, title: 'Second' })]) }),
    )
    platform.actOnReview.mockResolvedValue(reviewResult())
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))

    const sheet = await screen.findByRole('dialog', { name: 'Add the widget cache' })
    expect(within(sheet).getByText('1 of 2 in Yours')).toBeInTheDocument()

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Approve' }))
    await userEvent.click(within(sheet).getByRole('button', { name: 'Approve' }))
    // The window asks before posting, as Settings → Reviewing's Confirm before posting does by default.
    await userEvent.click(
      within(await screen.findByRole('dialog', { name: 'Approve on #7?' })).getByRole('button', { name: 'Approve' }),
    )

    // The review went, so the user is done with it: the sheet closes, and the inbox's toast says so.
    expect(await screen.findByText('Approved acme-org/example-repo#7')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    // Only a merge asks whether to offer a release.
    expect(platform.offerReleaseAfterMerge).not.toHaveBeenCalled()
  })

  it('says a merge’s comment was posted when GitHub didn’t merge, as a warning, in the sheet it leaves open', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item()]) }))
    platform.actOnReview.mockResolvedValue(
      reviewResult({
        outcome: 'commented_not_merged',
        message: 'Commented on acme-org/example-repo#7, but it wasn’t merged: It has conflicts',
        reason: 'It has conflicts',
        steps: ['Commented'],
        commented: true,
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))

    const sheet = await screen.findByRole('dialog', { name: 'Add the widget cache' })

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Squash-merge' }))
    await userEvent.click(await within(sheet).findByRole('button', { name: 'Squash-merge…' }))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Merge #7 into main?' })).getByRole('button', { name: 'Squash-merge' }),
    )

    const toast = await within(sheet).findByRole('group', { name: 'Notification' })
    expect(
      within(toast).getByText('Commented on acme-org/example-repo#7, but it wasn’t merged: It has conflicts'),
    ).toBeInTheDocument()
    expect(toast.querySelector('.text-warning')).not.toBeNull()
    expect(screen.getByRole('dialog', { name: 'Add the widget cache' })).toBe(sheet)
    expect(platform.offerReleaseAfterMerge).not.toHaveBeenCalled()
  })

  it('takes the user off a pull request’s reviewers from its sheet, which closes, and says why it couldn’t', async () => {
    const asked = item({ id: 1, title: 'Add the widget cache', reviewRequest: 'you' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([asked]) }))
    platform.removeReviewRequest.mockRejectedValueOnce(new Error('GitHub refused it.'))
    platform.removeReviewRequest.mockImplementation(storing(snapshot()))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))
    const sheet = await screen.findByRole('dialog', { name: 'Add the widget cache' })

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove me as reviewer' }))
    expect(await within(sheet).findByText(/GitHub refused it\./)).toBeInTheDocument()

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove me as reviewer' }))

    const toast = await screen.findByRole('group', { name: 'Notification' })
    expect(within(toast).getByText('Removed you as a reviewer on GitHub')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    expect(platform.removeReviewRequest).toHaveBeenCalledTimes(2)
    expect(platform.removeReviewRequest).toHaveBeenLastCalledWith(1)
  })

  describe('after a close', () => {
    // close closes the inbox's pull request from the review sheet, with result, and returns
    // the toast that reports it.
    async function close(result: ReviewResult) {
      platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item()]) }))
      platform.actOnReview.mockResolvedValue(result)
      render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

      await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))

      const sheet = await screen.findByRole('dialog', { name: 'Add the widget cache' })

      await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
      await userEvent.click(screen.getByRole('menuitem', { name: 'Close pull request' }))
      await userEvent.click(
        within(screen.getByRole('dialog', { name: 'Close #7 without merging it?' })).getByRole('button', {
          name: 'Close pull request',
        }),
      )

      return screen.findByRole('group', { name: 'Notification' })
    }

    it('says it closed, and offers no release', async () => {
      const toast = await close(
        reviewResult({
          outcome: 'closed',
          message: 'Closed acme-org/example-repo#7',
          steps: ['Closed'],
          leftInbox: true,
        }),
      )

      expect(within(toast).getByText('Closed acme-org/example-repo#7')).toBeInTheDocument()
      expect(toast.querySelector('.text-warning')).toBeNull()
      expect(screen.queryByRole('dialog', { name: 'Add the widget cache' })).not.toBeInTheDocument()
      expect(platform.offerReleaseAfterMerge).not.toHaveBeenCalled()
    })

    it('says its comment was posted when GitHub didn’t close it, as a warning, and stays open', async () => {
      const toast = await close(
        reviewResult({
          outcome: 'commented_not_closed',
          message: 'Commented on acme-org/example-repo#7, but it wasn’t closed: GitHub refused the change',
          reason: 'GitHub refused the change',
          steps: ['Commented'],
          commented: true,
        }),
      )

      expect(
        within(toast).getByText(
          'Commented on acme-org/example-repo#7, but it wasn’t closed: GitHub refused the change',
        ),
      ).toBeInTheDocument()
      expect(toast.querySelector('.text-warning')).not.toBeNull()
      expect(screen.getByRole('dialog', { name: 'Add the widget cache' })).toContainElement(toast)
    })
  })

  describe('after a merge', () => {
    // merge merges the inbox's pull request from the review sheet, as Approve does when
    // GitHub merges it too, and returns the toast that says so.
    async function merge(releases = true) {
      platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item()]) }))
      platform.actOnReview.mockResolvedValue(
        reviewResult({ outcome: 'merged', message: 'Merged acme-org/example-repo#7' }),
      )
      render(<Harness launch={launchOptions} clock={fixedNow} reviews releases={releases} />)

      await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))

      const sheet = await screen.findByRole('dialog', { name: 'Add the widget cache' })

      await userEvent.click(await within(sheet).findByRole('button', { name: 'More review actions' }))
      await userEvent.click(screen.getByRole('menuitem', { name: 'Approve' }))
      await userEvent.click(within(sheet).getByRole('button', { name: 'Approve' }))
      // The window asks before posting, as Settings → Reviewing's Confirm before posting does by default.
      await userEvent.click(
        within(await screen.findByRole('dialog', { name: 'Approve on #7?' })).getByRole('button', { name: 'Approve' }),
      )

      return screen.findByRole('group', { name: 'Notification' })
    }

    it('offers to release the repository on the toast that says it merged, and opens its sheet', async () => {
      platform.offerReleaseAfterMerge.mockResolvedValue(
        afterMerge({ repo: 'acme-org/example-repo', dir: '~/projects/example-repo', branch: 'main' }),
      )

      const toast = within(await merge())

      expect(toast.getByText('Merged acme-org/example-repo#7')).toBeInTheDocument()
      expect(platform.offerReleaseAfterMerge).toHaveBeenCalledExactlyOnceWith('acme-org', 'example-repo', 'main')

      await userEvent.click(await toast.findByRole('button', { name: 'Release acme-org/example-repo…' }))

      expect(release).toHaveBeenCalledExactlyOnceWith(
        afterMerge({ repo: 'acme-org/example-repo', dir: '~/projects/example-repo', branch: 'main' }),
      )
      expect(screen.queryByRole('group', { name: 'Notification' })).not.toBeInTheDocument()
    })

    it('offers nothing when Release can’t release the repository', async () => {
      const toast = within(await merge())

      await waitFor(() => {
        expect(platform.offerReleaseAfterMerge).toHaveBeenCalledOnce()
      })
      expect(toast.queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
    })

    it('asks nothing where the window offers no release', async () => {
      platform.offerReleaseAfterMerge.mockResolvedValue(afterMerge())

      const toast = within(await merge(false))

      expect(platform.offerReleaseAfterMerge).not.toHaveBeenCalled()
      expect(toast.queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
    })

    it('writes a failure to ask to the console, and offers nothing', async () => {
      const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
      const failure = new Error('database is locked')

      platform.offerReleaseAfterMerge.mockRejectedValue(failure)

      const toast = within(await merge())

      await waitFor(() => {
        expect(logged).toHaveBeenCalledWith('could not ask whether the merge offers a release:', failure)
      })
      expect(toast.queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
    })

    it('adds nothing to a toast already gone when the answer comes', async () => {
      const offer = deferred<AfterMerge>()

      platform.offerReleaseAfterMerge.mockReturnValue(offer.promise)

      const toast = within(await merge())

      await userEvent.click(toast.getByRole('button', { name: 'Close' }))
      await act(async () => {
        offer.resolve(afterMerge())
        await Promise.resolve()
      })

      expect(screen.queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
    })
  })

  it('opens one from the menu, steps through its list, and closes', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([item({ id: 1 }), item({ id: 2, number: 8, title: 'Second' })]) }),
    )
    platform.openReview.mockImplementation((id) =>
      Promise.resolve(review({ id, title: id === 2 ? 'Second' : 'Add the widget cache' })),
    )
    platform.refreshReview.mockImplementation((id) =>
      Promise.resolve(review({ id, title: id === 2 ? 'Second' : 'Add the widget cache' })),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const row = (await screen.findAllByRole('listitem')).find((li) => li.textContent.includes('Add the widget cache'))
    await userEvent.click(within(row as HTMLElement).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Review…' }))

    expect(await screen.findByText('1 of 2 in Review requested')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('heading', { name: 'Second' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('marks a card read as its sheet opens on it, and again as the sheet steps away from it or closes', async () => {
    // The stored inbox, which the marks change, as the backend's store does.
    let cards = [
      item({ id: 1, unread: true }),
      item({ id: 2, number: 8, title: 'Second', unread: true }),
      item({ id: 3, number: 9, title: 'Third', unread: true }),
    ]
    platform.getInboxSnapshot.mockImplementation(() => Promise.resolve(snapshot({ reviewRequested: list(cards) })))
    platform.markItemsSeen.mockImplementation((ids) => {
      cards = cards.map((c) => (ids?.includes(c.id) === true ? { ...c, unread: false } : c))

      return Promise.resolve()
    })
    const titleOf = (id: number) => cards.find((c) => c.id === id)?.title ?? ''
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id, title: titleOf(id) })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id, title: titleOf(id) })))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const requested = await section('Review requested')
    expect(requested.getAllByTitle('New since you last opened it')).toHaveLength(3)

    await userEvent.click(requested.getByRole('button', { name: 'Add the widget cache' }))
    expect(await screen.findByText('1 of 3 in Review requested')).toBeInTheDocument()
    await waitFor(() => {
      expect(platform.markItemsSeen).toHaveBeenCalledExactlyOnceWith([1])
    })

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('heading', { name: 'Second' })).toBeInTheDocument()
    await waitFor(() => {
      expect(platform.markItemsSeen, 'the one left and the one opened').toHaveBeenLastCalledWith([1, 2])
    })

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => {
      expect(platform.markItemsSeen, 'the one it closed on').toHaveBeenLastCalledWith([2])
    })
    expect(platform.markItemsSeen).toHaveBeenCalledTimes(3)

    await waitFor(() => {
      expect(requested.getAllByTitle('New since you last opened it')).toHaveLength(1)
    })
    expect(within(requested.getAllByRole('listitem')[2] as HTMLElement).getByText('Unread')).toBeInTheDocument()
  })

  it('marks a card read and unread from its menu, and puts the dot back with why when it can’t', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 1, unread: true })]) }))
    platform.markItemsSeen.mockRejectedValueOnce(new Error('database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const yours = await section('Yours')
    const markFromMenu = async (label: string) => {
      await userEvent.click(yours.getByRole('button', { name: 'More actions' }))
      await userEvent.click(screen.getByRole('menuitem', { name: 'Inbox actions' }))
      await userEvent.click(screen.getByRole('menuitem', { name: label }))
    }

    await markFromMenu('Mark as read')
    expect(platform.markItemsSeen).toHaveBeenCalledExactlyOnceWith([1])
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not mark “Add the widget cache” read · database is locked',
    )
    expect(await yours.findByTitle('New since you last opened it'), 'the dot back').toBeInTheDocument()

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 1 })]) }))
    await markFromMenu('Mark as read')
    await waitFor(() => {
      expect(yours.queryByTitle('New since you last opened it')).not.toBeInTheDocument()
    })

    platform.markItemUnseen.mockRejectedValueOnce(new Error('database is locked'))
    await markFromMenu('Mark as unread')
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Could not mark “Add the widget cache” unread · database is locked',
    )
    await waitFor(() => {
      expect(yours.queryByTitle('New since you last opened it'), 'still read').not.toBeInTheDocument()
    })

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 1, unread: true })]) }))
    await markFromMenu('Mark as unread')
    expect(platform.markItemUnseen).toHaveBeenLastCalledWith(1)
    expect(await yours.findByTitle('New since you last opened it')).toBeInTheDocument()
  })

  it('writes a sheet’s failed mark to the console, and leaves the card as it was', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 1, unread: true })]) }))
    platform.markItemsSeen.mockRejectedValue(new Error('database is locked'))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('button', { name: 'Add the widget cache' }))
    await screen.findByRole('dialog', { name: 'Add the widget cache' })

    await waitFor(() => {
      expect(logged).toHaveBeenCalledWith('could not mark the items read:', 'database is locked')
    })
    // The card goes back as the mark's transition ends, which may be after the log.
    expect(await yours.findByTitle('New since you last opened it')).toBeInTheDocument()
  })

  it('steps through the cards as the list shows them, the filter’s matches alone', async () => {
    const cards = [
      item({ id: 1 }),
      item({ id: 2, number: 8, title: 'Fix the parser' }),
      item({ id: 3, number: 9, title: 'Add the widget docs' }),
    ]
    const titleOf = (id: number) => cards.find((c) => c.id === id)?.title ?? ''
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list(cards) }))
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id, title: titleOf(id) })))
    platform.refreshReview.mockImplementation((id) => Promise.resolve(review({ id, title: titleOf(id) })))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews query="Add" />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))
    expect(await screen.findByText('1 of 2 in Review requested')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Next' })).toHaveAttribute('title', 'Next: Add the widget docs (→)')

    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('heading', { name: 'Add the widget docs' })).toBeInTheDocument()
    expect(screen.getByText('2 of 2 in Review requested')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
  })

  it('opens GitHub when the sheet is off', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item()]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add the widget cache' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})

describe('InboxView issue sheet', () => {
  // crash is an issue in the Assigned list, beside a pull request.
  const crash = item({
    id: 2,
    kind: 'issue',
    number: 12,
    title: 'Parser drops the trailing newline',
    url: 'https://github.com/acme-org/example-repo/issues/12',
    assigned: true,
  })

  // The sheet reads crash, unless a test answers otherwise.
  beforeEach(() => {
    platform.openIssue.mockResolvedValue(issue({ id: 2 }))
    platform.refreshIssue.mockResolvedValue(issue({ id: 2 }))
  })

  it('opens an issue from its title, and reports what the action came to', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash]) }))
    platform.actOnIssue.mockResolvedValue(issueResult())
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))

    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    await userEvent.type(await within(sheet).findByRole('textbox', { name: 'Your comment' }), 'Done.')
    await userEvent.click(within(sheet).getByRole('button', { name: 'Comment' }))
    // The window asks before posting, as Settings → Reviewing's Confirm before posting does by default.
    await userEvent.click(
      within(await screen.findByRole('dialog', { name: /^Comment on #\d+\?$/ })).getByRole('button', {
        name: 'Comment',
      }),
    )

    const toast = await screen.findByRole('group', { name: 'Notification' })
    expect(within(toast).getByText('Commented on acme-org/example-repo#12')).toBeInTheDocument()
    expect(toast.querySelector('.text-warning')).toBeNull()
    expect(screen.queryByRole('dialog', { name: 'Parser drops the trailing newline' })).not.toBeInTheDocument()
  })

  it('steps from a pull request to an issue and back, switching sheets', async () => {
    const third = item({ id: 3, number: 9, title: 'Third' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 1 }), crash, third]) }))
    platform.openReview.mockImplementation((id) =>
      Promise.resolve(review({ id, title: id === 3 ? 'Third' : 'Add the widget cache' })),
    )
    platform.refreshReview.mockImplementation((id) =>
      Promise.resolve(review({ id, title: id === 3 ? 'Third' : 'Add the widget cache' })),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const opener = await screen.findByRole('button', { name: 'Add the widget cache' })
    await userEvent.click(opener)
    await screen.findByRole('dialog', { name: 'Add the widget cache' })

    await userEvent.keyboard('{ArrowRight}')
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    expect(within(sheet).getByText('2 of 3 in Yours')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Add the widget cache' })).not.toBeInTheDocument()

    // A step taken with the header's arrow keeps focus on that arrow in the other sheet.
    await userEvent.click(within(sheet).getByRole('button', { name: 'Next' }))
    const last = await screen.findByRole('dialog', { name: 'Third' })
    await waitFor(() => {
      expect(within(last).getByRole('button', { name: 'Previous' })).toBeInTheDocument()
    })
    await userEvent.click(within(last).getByRole('button', { name: 'Previous' }))
    const back = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    await waitFor(() => {
      expect(within(back).getByRole('button', { name: 'Previous' })).toHaveFocus()
    })

    await userEvent.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(opener, 'focus goes back to the card the first sheet was opened from').toHaveFocus()
  })

  it('lists both sheets’ conversations in the order chosen in either, and remembers it', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash, item({ id: 1 })]) }))
    platform.openReview.mockResolvedValue(review({ id: 1, timeline: reviewTimeline() }))
    platform.refreshReview.mockResolvedValue(review({ id: 1, timeline: reviewTimeline() }))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    await userEvent.click(within(sheet).getByRole('radio', { name: 'Newest first' }))

    expect(conversationOrdered).toHaveBeenCalledWith('newest')
    const issueEntries = within(within(sheet).getByRole('list', { name: 'Entries' })).getAllByRole('article')
    expect(issueEntries[0]).toHaveAccessibleName('octo-other’s comment')

    await userEvent.click(within(sheet).getByRole('button', { name: 'Next' }))
    const pull = await screen.findByRole('dialog', { name: 'Add the widget cache' })
    await userEvent.click(await within(pull).findByRole('tab', { name: /^Comments/ }))

    expect(within(pull).getByRole('radio', { name: 'Newest first' }), 'the other sheet lists it the same').toBeChecked()
  })

  it('opens an issue from its menu', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const row = (await screen.findAllByRole('listitem')).find((li) =>
      li.textContent.includes('Parser drops the trailing newline'),
    )
    await userEvent.click(within(row as HTMLElement).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'View issue…' }))

    expect(await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })).toBeInTheDocument()
  })

  it('takes the user off the issue from its sheet, which closes, and says why it couldn’t', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash]) }))
    platform.unassignItem.mockRejectedValueOnce(new Error('GitHub refused it.'))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More issue actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unassign me' }))
    expect(await within(sheet).findByText('GitHub refused it.')).toBeInTheDocument()

    await userEvent.click(await within(sheet).findByRole('button', { name: 'More issue actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unassign me' }))

    const toast = await screen.findByRole('group', { name: 'Notification' })
    expect(within(toast).getByText('Unassigned you on GitHub')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Parser drops the trailing newline' })).not.toBeInTheDocument()
    expect(platform.unassignItem).toHaveBeenLastCalledWith(2)
  })

  it('follows a link between the sheets, and steps back', async () => {
    const pull = item({ id: 1, number: 14, title: 'Keep the trailing newline' })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([pull]), yours: list([crash]) }))
    platform.openReview.mockResolvedValue(review({ id: 1, title: 'Keep the trailing newline', number: 14 }))
    platform.refreshReview.mockResolvedValue(
      review({
        id: 1,
        title: 'Keep the trailing newline',
        number: 14,
        closes: [
          {
            repo: 'acme-org/example-repo',
            number: 12,
            title: 'Parser drops the trailing newline',
            url: 'https://github.com/acme-org/example-repo/issues/12',
            state: 'OPEN',
            stateReason: '',
          },
        ],
      }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })

    // The mention by the pull request opens it in the review sheet, with a step back.
    const mention = await within(sheet).findByRole('region', { name: 'Development' })
    await userEvent.click(within(mention).getByRole('button', { name: '#14 Keep the trailing newline' }))

    const review14 = await screen.findByRole('dialog', { name: 'Keep the trailing newline' })
    expect(within(review14).getByText('1 of 1 in Review requested')).toBeInTheDocument()
    expect(within(review14).getByRole('button', { name: 'Back to acme-org/example-repo#12' })).toBeInTheDocument()

    // Its Closes row leads back to the issue, whose step back now returns to the pull request.
    const closes = await within(review14).findByRole('region', { name: 'Closes' })
    await userEvent.click(within(closes).getByRole('button', { name: '#12 Parser drops the trailing newline' }))

    const again = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    await userEvent.click(within(again).getByRole('button', { name: 'Back to acme-org/example-repo#14' }))

    const back = await screen.findByRole('dialog', { name: 'Keep the trailing newline' })
    expect(within(back).queryByRole('button', { name: /^Back to/ }), 'one step back, no more').not.toBeInTheDocument()
  })

  // parent is the issue crash is part of, in the Assigned list too.
  const parent = item({
    id: 5,
    kind: 'issue',
    number: 3,
    title: 'Parser bug',
    url: 'https://github.com/acme-org/example-repo/issues/3',
    assigned: true,
  })

  // readIssue answers a read of crash, which is part of parent, or of parent.
  const readIssue = (id: number) =>
    Promise.resolve(
      id === parent.id ? issue({ id: 5, number: 3, title: 'Parser bug' }) : issue({ id: 2, parent: issueRef() }),
    )

  it('keeps focus in the sheet as a link shows another issue in its place, and as it steps back', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash, parent]) }))
    platform.openIssue.mockImplementation(readIssue)
    platform.refreshIssue.mockImplementation(readIssue)
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    const partOf = await within(sheet).findByRole('region', { name: 'Part of' })
    await userEvent.click(within(partOf).getByRole('button', { name: '#3 Parser bug' }))

    expect(await screen.findByRole('dialog', { name: 'Parser bug' }), 'the same sheet, showing the other').toBe(sheet)
    expect(document.activeElement, 'the link went with what it showed').toBe(sheet.firstElementChild)

    await userEvent.click(within(sheet).getByRole('button', { name: 'Back to acme-org/example-repo#12' }))

    expect(await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })).toBe(sheet)
    expect(document.activeElement, 'so did the step back').toBe(sheet.firstElementChild)
  })

  it('offers no step back to a sheet whose card has left the inbox', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([crash, parent]) }))
    platform.openIssue.mockImplementation(readIssue)
    platform.refreshIssue.mockImplementation(readIssue)
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    expect(within(sheet).getByText('1 of 2 in Yours')).toBeInTheDocument()

    // Its card leaves the inbox while the sheet stays open, as when someone closes it.
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parent]) }))
    send('inbox:updated')
    await waitFor(() => {
      expect(within(sheet).queryByText('1 of 2 in Yours')).not.toBeInTheDocument()
    })

    await userEvent.click(within(sheet).getByRole('button', { name: '#3 Parser bug' }))

    expect(await screen.findByRole('dialog', { name: 'Parser bug' })).toBe(sheet)
    expect(within(sheet).queryByRole('button', { name: /^Back to/ })).not.toBeInTheDocument()
  })
})

describe('InboxView triage in the sheets', () => {
  // Two issues assigned to the user, and a pull request beside them.
  const parser = item({ id: 1, kind: 'issue', number: 12, title: 'Parser drops the trailing newline', assigned: true })
  const crash = item({ id: 2, kind: 'issue', number: 13, title: 'Crash on start', assigned: true })
  const pull = item({ id: 3, number: 14, title: 'Keep the trailing newline', assigned: true })

  // readsOf answers each read of an issue or a pull request with its card's name and title.
  function readsOf(cards: readonly InboxItem[]) {
    const card = (id: number) => cards.find((c) => c.id === id) ?? parser

    platform.openIssue.mockImplementation((id) => {
      const c = card(id)

      return Promise.resolve(issue({ id, repo: c.repo, number: c.number, title: c.title }))
    })
    platform.refreshIssue.mockImplementation((id) => {
      const c = card(id)

      return Promise.resolve(issue({ id, repo: c.repo, number: c.number, title: c.title }))
    })
    platform.openReview.mockImplementation((id) => {
      const c = card(id)

      return Promise.resolve(review({ id, repo: c.repo, number: c.number, title: c.title }))
    })
    platform.refreshReview.mockImplementation((id) => {
      const c = card(id)

      return Promise.resolve(review({ id, repo: c.repo, number: c.number, title: c.title }))
    })
  }

  it('snoozes the card from its sheet, moves on to the next, and keeps Undo in reach', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, crash]) }))
    platform.snoozeItem.mockImplementation(
      storing(snapshot({ yours: list([{ ...parser, snoozedUntil: '2026-06-18T12:00:00Z' }, crash]) })),
    )
    platform.restoreItem.mockImplementation(storing(snapshot({ yours: list([parser, crash]) })))
    readsOf([parser, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    expect(within(sheet).getByText('1 of 2 in Yours')).toBeInTheDocument()

    await userEvent.click(within(sheet).getByRole('button', { name: 'Snooze for 3 days' }))

    expect(platform.snoozeItem).toHaveBeenCalledWith(1, 3)
    expect(await screen.findByRole('dialog', { name: 'Crash on start' }), 'the next card, in the same sheet').toBe(
      sheet,
    )
    expect(await within(sheet).findByText('1 of 1 in Yours')).toBeInTheDocument()

    // The page behind the sheet is out of reach, so the toast shows in the sheet.
    const toast = await within(sheet).findByRole('group', { name: 'Notification' })
    expect(toast).toHaveTextContent(/^Snoozed until Thu, 12:00\sPM · Parser drops the trailing newline/)
    await userEvent.click(within(toast).getByRole('button', { name: 'Undo' }))

    expect(platform.restoreItem).toHaveBeenCalledWith(1)
    expect(within(sheet).queryByRole('group', { name: 'Notification' })).not.toBeInTheDocument()
  })

  it('dismisses a pull request from the review sheet, which gives way to the issue after it', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([pull, crash]) }))
    platform.dismissItem.mockResolvedValue(
      snapshot({ yours: list([{ ...pull, dismissedAt: FIXED_NOW.toISOString() }, crash]) }),
    )
    readsOf([pull, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Keep the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Keep the trailing newline' })
    await userEvent.click(within(sheet).getByRole('button', { name: 'Dismiss' }))

    expect(platform.dismissItem).toHaveBeenCalledWith(3)
    expect(await screen.findByRole('dialog', { name: 'Crash on start' })).toBeInTheDocument()
    expect(await within(screen.getByRole('dialog')).findByRole('group', { name: 'Notification' })).toHaveTextContent(
      'Dismissed · Keep the trailing newline',
    )
  })

  it('pins the card from its sheet, which stays on it', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, crash]) }))
    platform.pinItem.mockResolvedValue(
      snapshot({ yours: list([{ ...crash, pinnedAt: FIXED_NOW.toISOString() }, parser]) }),
    )
    readsOf([parser, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Crash on start' }))
    const sheet = await screen.findByRole('dialog', { name: 'Crash on start' })
    expect(within(sheet).getByText('2 of 2 in Yours')).toBeInTheDocument()

    await userEvent.click(within(sheet).getByRole('button', { name: 'Pin to top' }))

    expect(platform.pinItem).toHaveBeenCalledWith(2)
    expect(await within(sheet).findByText('1 of 1 in Pinned'), 'it steps through Pinned now').toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Crash on start' })).toBe(sheet)
    expect(within(sheet).getByRole('button', { name: 'Unpin' })).toBeInTheDocument()
    expect(await within(sheet).findByRole('group', { name: 'Notification' })).toHaveTextContent(
      'Moved to Pinned · Crash on start',
    )
  })

  it('restores a dismissed card from its sheet, which closes once the tab holds no other', async () => {
    const dismissed = { ...parser, dismissedAt: '2026-06-15T09:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([dismissed, crash]) }))
    platform.restoreItem.mockResolvedValue(snapshot({ yours: list([parser, crash]) }))
    readsOf([parser, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const assigned = await section('Yours')
    await userEvent.click(assigned.getByRole('tab', { name: 'Dismissed 1' }))
    await userEvent.click(assigned.getByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    expect(
      within(sheet).queryByRole('button', { name: 'Dismiss' }),
      'a dismissed card is brought back',
    ).not.toBeInTheDocument()

    await userEvent.click(within(sheet).getByRole('button', { name: 'Restore' }))

    expect(platform.restoreItem).toHaveBeenCalledWith(1)
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(await screen.findByRole('status')).toHaveTextContent('Restored · Parser drops the trailing newline')
  })

  it('unmutes from its sheet, moving past the cards the same rule mutes', async () => {
    const retry = item({ id: 5, kind: 'issue', number: 1, title: 'Retry the upload', repo: 'acme-org/api' })
    const log = item({ id: 6, kind: 'issue', number: 2, title: 'Log the retries', repo: 'acme-org/api' })
    const footer = item({ id: 7, kind: 'issue', number: 3, title: 'Fix the footer', repo: 'acme-org/web' })
    const muted = [retry, log, footer].map((c) => ({ ...c, assigned: true, repoRule: 'muted' as const }))
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list(muted) }))
    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [], muted: ['acme-org/web'] } }))
    readsOf(muted)
    render(
      <Harness
        launch={launchOptions}
        clock={fixedNow}
        reviews
        repoRules={{ pinned: [], muted: ['acme-org/api', 'acme-org/web'] }}
      />,
    )

    const assigned = await section('Yours')
    await userEvent.click(assigned.getByRole('tab', { name: 'Muted 3' }))
    await userEvent.click(assigned.getByRole('button', { name: 'Retry the upload' }))
    const sheet = await screen.findByRole('dialog', { name: 'Retry the upload' })

    await userEvent.click(within(sheet).getByRole('button', { name: 'Unmute acme-org/api' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/api', '')
    expect(await screen.findByRole('dialog', { name: 'Fix the footer' }), 'past the other api card').toBe(sheet)
  })

  it('goes back to the card when the backend refuses what the sheet asked', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, crash]) }))
    platform.dismissItem.mockRejectedValue(new Error('database is locked'))
    readsOf([parser, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    await userEvent.click(within(sheet).getByRole('button', { name: 'Dismiss' }))

    expect(await within(sheet).findByRole('group', { name: 'Notification' })).toHaveTextContent(
      'Could not dismiss “Parser drops the trailing newline” · database is locked',
    )
    expect(screen.getByRole('dialog', { name: 'Parser drops the trailing newline' })).toBe(sheet)
    // The inbox drops the dismissal it showed at once only as the refused triage's
    // transition ends, a moment after the toast, and the card is back in its place then.
    expect(await within(sheet).findByText('1 of 2 in Yours')).toBeInTheDocument()
  })

  it('stays on a card that left the tab by itself, which a snooze from the sheet brings back', async () => {
    const snoozed = { ...parser, snoozedUntil: '2026-06-18T12:00:00Z' }
    const other = { ...crash, snoozedUntil: '2026-06-19T12:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([snoozed, other]) }))
    platform.snoozeItem.mockResolvedValue(snapshot({ yours: list([snoozed, other]) }))
    readsOf([parser, crash])
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const assigned = await section('Yours')
    await userEvent.click(assigned.getByRole('tab', { name: 'Snoozed 2' }))
    await userEvent.click(assigned.getByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    expect(within(sheet).getByRole('button', { name: 'Unsnooze' })).toBeInTheDocument()

    // Its snooze ends while the sheet is open, so it is back in the list, and the sheet keeps it.
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, other]) }))
    send('inbox:updated')
    const snooze = await within(sheet).findByRole('button', { name: 'Snooze for 3 days' })

    await userEvent.click(snooze)

    expect(platform.snoozeItem).toHaveBeenCalledWith(1, 3)
    expect(await within(sheet).findByRole('button', { name: 'Unsnooze' }), 'snoozed again').toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Parser drops the trailing newline' })).toBe(sheet)
  })

  it('stays on a card another rule still mutes once its own is taken off', async () => {
    const retry = item({ id: 5, kind: 'issue', number: 1, title: 'Retry the upload', repo: 'acme-org/api' })
    const footer = item({ id: 7, kind: 'issue', number: 3, title: 'Fix the footer', repo: 'acme-org/web' })
    const muted = [retry, footer].map((c) => ({ ...c, assigned: true, repoRule: 'muted' as const }))
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list(muted) }))
    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [], muted: ['acme-org'] } }))
    readsOf(muted)
    render(
      <Harness
        launch={launchOptions}
        clock={fixedNow}
        reviews
        repoRules={{ pinned: [], muted: ['acme-org', 'acme-org/api'] }}
      />,
    )

    const assigned = await section('Yours')
    await userEvent.click(assigned.getByRole('tab', { name: 'Muted 2' }))
    await userEvent.click(assigned.getByRole('button', { name: 'Retry the upload' }))
    const sheet = await screen.findByRole('dialog', { name: 'Retry the upload' })

    await userEvent.click(within(sheet).getByRole('button', { name: 'Unmute acme-org/api' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/api', '')
    expect(await within(sheet).findByRole('group', { name: 'Notification' })).toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Retry the upload' }), 'the org still mutes it').toBe(sheet)
  })
})

describe('InboxView while a refresh runs', () => {
  const refreshed = '2026-06-15T11:55:00Z'

  it('shows a refresh it didn’t start, with how far it has got', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([item()]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByText('5m ago')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeEnabled()
    expect(screen.queryByTestId('inbox-loading-bar')).not.toBeInTheDocument()

    // The timer's refresh starts: its progress says so, and a read says it runs.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([item()]), refreshing: true }),
    )
    send('inbox:progress', { phase: 'search', done: 0, total: 0 })

    const button = screen.getByRole('button', { name: 'Refreshing…' })
    expect(button).toBeDisabled()
    expect(button.querySelector('svg')).toHaveClass('motion-safe:animate-spin')
    expect(screen.getByText('Asking GitHub…')).toBeInTheDocument()
    expect(screen.queryByText('5m ago'), 'the status takes the time’s place').not.toBeInTheDocument()
    expect(screen.getByTestId('inbox-loading-bar')).toHaveClass('loading-bar')
    // The lists stay as they were while it runs.
    expect(screen.getByRole('button', { name: 'Add the widget cache' })).toBeInTheDocument()

    send('inbox:progress', { phase: 'details', done: 3, total: 8 })

    const status = screen.getByText('Reading 3 of 8 new items…').closest('[role="status"]')
    expect(status?.querySelector('[style]')).toHaveStyle({ width: '38%' })

    send('inbox:progress', { phase: 'files', done: 2, total: 5 })
    expect(screen.getByText('Checking files: 2 of 5…')).toBeInTheDocument()

    // It ends: the update brings a snapshot that says so.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: FIXED_NOW.toISOString(), reviewRequested: list([item()]) }),
    )
    send('inbox:updated')

    expect(await screen.findByRole('button', { name: 'Refresh' })).toBeEnabled()
    expect(screen.getByText('just now')).toBeInTheDocument()
    expect(screen.queryByTestId('inbox-loading-bar')).not.toBeInTheDocument()
  })

  it('shows a refresh the window opened on, before it says how far it has got', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: refreshed, reviewRequested: list([item()]), refreshing: true }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByText('Refreshing from GitHub…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refreshing…' })).toBeDisabled()
  })

  it('fills the inbox the first time with a banner and the lists’ shells', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ refreshing: true }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const banner = await screen.findByRole('region', { name: 'Reading from GitHub' })
    expect(banner).toHaveTextContent('Filling your inbox from GitHub…')
    expect(within(banner).getByRole('list', { name: 'Coming from GitHub' })).toHaveTextContent(
      /Review requests.*Your pull requests.*Assignments.*Checks and reviews/,
    )

    const shells = screen.getByTestId('inbox-skeleton')
    expect(shells).toHaveTextContent(/Review requested.*Yours/)
    expect(shells.querySelectorAll('.skeleton').length).toBeGreaterThan(0)
    expect(screen.queryByText('Not refreshed yet')).not.toBeInTheDocument()
    expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()

    // The first refresh lands, and the real lists replace the shells.
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ lastRefreshedAt: FIXED_NOW.toISOString(), yours: list([item({ title: 'Fresh from GitHub' })]) }),
    )
    send('inbox:updated')

    expect(await screen.findByRole('button', { name: 'Fresh from GitHub' })).toBeInTheDocument()
    expect(screen.queryByTestId('inbox-skeleton')).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Reading from GitHub' })).not.toBeInTheDocument()
  })

  it('falls back to the error and “Not refreshed yet” when the first refresh fails', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ refreshing: true }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByTestId('inbox-skeleton')).toBeInTheDocument()

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastError: 'the network is down' }))
    send('inbox:updated')

    expect(await screen.findByRole('alert')).toHaveTextContent('the network is down')
    expect(screen.getByText('Not refreshed yet')).toBeInTheDocument()
    expect(screen.queryByTestId('inbox-skeleton')).not.toBeInTheDocument()
  })

  it('throws no party for a stored empty inbox until the refresh it opened on ends', async () => {
    const party = () => screen.queryByRole('region', { name: 'inbox == nil' })

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: refreshed, refreshing: true }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(await screen.findByText('Refreshing from GitHub…')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.queryByText('Loading the inbox…')).not.toBeInTheDocument()
    })
    expect(party()).not.toBeInTheDocument()

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ lastRefreshedAt: FIXED_NOW.toISOString() }))
    send('inbox:updated')

    expect(await screen.findByRole('region', { name: 'inbox == nil' })).toBeInTheDocument()

    // A later refresh leaves the party where it is.
    send('inbox:progress', { phase: 'search', done: 0, total: 0 })
    expect(party()).toBeInTheDocument()
  })
})

describe('InboxView sheets of items merged or closed since the last refresh', () => {
  // Three pull requests and an issue, all open as the last refresh read them.
  const cache = item({ id: 1, title: 'Add the widget cache' })
  const parser = item({
    id: 2,
    number: 8,
    title: 'Fix the parser',
    url: 'https://github.com/acme-org/example-repo/pull/8',
  })
  const docs = item({
    id: 3,
    number: 9,
    title: 'Add the widget docs',
    url: 'https://github.com/acme-org/example-repo/pull/9',
  })
  const newline = item({
    id: 4,
    kind: 'issue',
    number: 12,
    title: 'Parser drops the trailing newline',
    url: 'https://github.com/acme-org/example-repo/issues/12',
    assigned: true,
  })

  // backend answers as the backend does over the cards in Yours: Open from what the sheet
  // read before, which knows nothing newer, and a refresh, the sheet's one read of GitHub,
  // that finds the cards in ended merged or closed. As an item's own read does, that read
  // stores what it found, which takes the card out of the inbox, and tells the window so,
  // before it answers. links adds to an issue's reads the issues it links to.
  function backend(
    cards: readonly InboxItem[],
    ended: ReadonlyMap<number, 'MERGED' | 'CLOSED'>,
    links: (id: number) => Partial<Issue> = () => ({}),
  ) {
    let stored = cards

    platform.getInboxSnapshot.mockImplementation(() => Promise.resolve(snapshot({ yours: list([...stored]) })))

    const named = (id: number) => {
      const c = cards.find((card) => card.id === id) ?? cache

      return { id, repo: c.repo, number: c.number, title: c.title, url: c.url }
    }
    const read = (id: number) => {
      const state = ended.get(id)

      if (state === undefined) {
        return 'OPEN'
      }

      stored = stored.filter((c) => c.id !== id)
      emit('inbox:updated')

      return state
    }

    platform.openReview.mockImplementation((id) => Promise.resolve(review(named(id))))
    platform.refreshReview.mockImplementation((id) => {
      const state = read(id)

      return Promise.resolve(review({ ...named(id), state, ...(state === 'OPEN' ? {} : { offers: [], primary: '' }) }))
    })
    platform.openIssue.mockImplementation((id) => Promise.resolve(issue({ ...named(id), ...links(id) })))
    platform.refreshIssue.mockImplementation((id) =>
      Promise.resolve(issue({ ...named(id), ...links(id), state: read(id) })),
    )
  }

  // toast is the toast showing, in the sheet or over the inbox.
  function toast() {
    return screen.findByRole('group', { name: 'Notification' })
  }

  it('closes the sheet of a pull request merged since, says so, and the card leaves the list', async () => {
    backend([cache, parser], new Map([[1, 'MERGED']]))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('button', { name: 'Add the widget cache' }))

    const said = await toast()
    expect(said).toHaveTextContent('acme-org/example-repo#7 was merged · Add the widget cache')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await waitFor(() => {
      expect(yours.queryByRole('button', { name: 'Add the widget cache' })).not.toBeInTheDocument()
    })
    expect(yours.getByRole('button', { name: 'Fix the parser' })).toBeInTheDocument()

    // The sheet's one read said so, and stored it: nothing more is asked of GitHub.
    expect(platform.refreshReview).toHaveBeenCalledExactlyOnceWith(1)
    expect(platform.readReviewAgain).not.toHaveBeenCalled()
    expect(platform.refreshItem).not.toHaveBeenCalled()
    expect(platform.refreshInbox).not.toHaveBeenCalled()
    // Marked read as it opened and as the sheet left it, as any card a sheet shows.
    await waitFor(() => {
      expect(platform.markItemsSeen).toHaveBeenCalledTimes(2)
    })
    expect(platform.markItemsSeen).toHaveBeenLastCalledWith([1])

    await userEvent.click(within(said).getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')
    expect(screen.queryByRole('group', { name: 'Notification' })).not.toBeInTheDocument()

    // An open one opens as it always did.
    await userEvent.click(yours.getByRole('button', { name: 'Fix the parser' }))
    const sheet = await screen.findByRole('dialog', { name: 'Fix the parser' })
    expect(await within(sheet).findByText('1 of 1 in Yours')).toBeInTheDocument()
    expect(await within(sheet).findByRole('button', { name: /squash-merge/ })).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Notification' })).not.toBeInTheDocument()
  })

  it('closes the sheet of a pull request or an issue closed since, and says so', async () => {
    backend(
      [cache, newline],
      new Map([
        [1, 'CLOSED'],
        [4, 'CLOSED'],
      ]),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('button', { name: 'Add the widget cache' }))
    expect(await toast()).toHaveTextContent('acme-org/example-repo#7 was closed · Add the widget cache')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await userEvent.click(yours.getByRole('button', { name: 'Parser drops the trailing newline' }))
    await waitFor(async () => {
      expect(await toast()).toHaveTextContent('acme-org/example-repo#12 was closed · Parser drops the trailing newline')
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(platform.refreshIssue).toHaveBeenCalledExactlyOnceWith(4)
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Yours' })).not.toBeInTheDocument()
    })
  })

  it('steps past a card merged or closed since, the way it stepped, and says so', async () => {
    backend(
      [cache, parser, docs, newline],
      new Map([
        [2, 'MERGED'],
        [4, 'CLOSED'],
      ]),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Yours')).getByRole('button', { name: 'Add the widget docs' }))
    expect(await screen.findByText('3 of 4 in Yours')).toBeInTheDocument()

    // Back onto #8, merged: on past it, to the card before it.
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }))
    expect(await toast()).toHaveTextContent('acme-org/example-repo#8 was merged · Fix the parser')
    expect(await screen.findByRole('dialog', { name: 'Add the widget cache' })).toBeInTheDocument()
    expect(await screen.findByText('1 of 3 in Yours')).toBeInTheDocument()

    // On through #9 to #12, closed and the last: back the other way, to #9.
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('dialog', { name: 'Add the widget docs' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    await waitFor(async () => {
      expect(await toast()).toHaveTextContent('acme-org/example-repo#12 was closed · Parser drops the trailing newline')
    })
    expect(await screen.findByRole('dialog', { name: 'Add the widget docs' })).toBeInTheDocument()
    expect(await screen.findByText('2 of 2 in Yours')).toBeInTheDocument()
    expect(platform.refreshIssue).toHaveBeenCalledExactlyOnceWith(4)
  })

  it('steps back to the sheet a link to an issue closed since was followed from', async () => {
    const crash = { ...newline, id: 2 }
    const bug = item({
      id: 5,
      kind: 'issue',
      number: 3,
      title: 'Parser bug',
      url: 'https://github.com/acme-org/example-repo/issues/3',
      assigned: true,
    })
    backend([crash, bug], new Map([[5, 'CLOSED']]), (id) => (id === crash.id ? { parent: issueRef() } : {}))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click(await screen.findByRole('button', { name: 'Parser drops the trailing newline' }))
    const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
    const partOf = await within(sheet).findByRole('region', { name: 'Part of' })
    await userEvent.click(within(partOf).getByRole('button', { name: '#3 Parser bug' }))

    expect(await toast()).toHaveTextContent('acme-org/example-repo#3 was closed · Parser bug')
    expect(await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })).toBe(sheet)
    expect(within(sheet).queryByRole('button', { name: /^Back to/ })).not.toBeInTheDocument()
  })
})

describe('InboxView’s Pinned group', () => {
  // Two reviews asked of the user, a pull request of the user's own, and an issue assigned
  // to them, newest first, each with its details read.
  const asked = item({
    id: 1,
    number: 1,
    title: 'Review the cache',
    repo: 'acme-org/web',
    reviewRequest: 'you',
    updatedAt: '2026-06-15T11:00:00Z',
    details: details(),
  })
  const askedToo = item({
    id: 2,
    number: 2,
    title: 'Review the docs',
    reviewRequest: 'you',
    updatedAt: '2026-06-15T10:00:00Z',
    details: details(),
  })
  const mine = item({
    id: 3,
    number: 3,
    title: 'Fix the parser',
    repo: 'acme-org/api',
    authored: true,
    updatedAt: '2026-06-15T09:00:00Z',
    details: details(),
  })
  const bug = item({
    id: 4,
    kind: 'issue',
    number: 4,
    title: 'Crash on start',
    repo: 'acme-org/zeta',
    assigned: true,
    updatedAt: '2026-06-15T08:00:00Z',
    details: details(),
  })

  // pin pins a card itself, at a time this morning.
  const pin = (card: InboxItem, at: string): InboxItem => ({ ...card, pinnedAt: `2026-06-15T${at}:00Z` })

  // titles are a section's cards, in order.
  const titles = (scope: Awaited<ReturnType<typeof section>>) =>
    scope.getAllByRole('listitem').map((row) => within(row).getAllByRole('button')[0]?.title)

  it('gathers the pinned cards of both lists at the top of the inbox, out of their lists', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([pin(asked, '11:30'), askedToo]), yours: list([mine, pin(bug, '11:45')]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const pinned = await section('Pinned')
    const review = await section('Review requested')
    const yours = await section('Yours')
    expect(titles(pinned), 'the most recently pinned first, across both lists').toEqual([
      'Crash on start',
      'Review the cache',
    ])
    expect(titles(review)).toEqual(['Review the docs'])
    expect(titles(yours)).toEqual(['Fix the parser'])

    const regions = screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))
    expect(regions.slice(0, 3), 'the group first').toEqual(['Pinned', 'Review requested', 'Yours'])

    // The group and the lists hold the inbox's count between them.
    expect(pinned.getByRole('tab', { name: 'Pinned 2' })).toBeInTheDocument()
    expect(review.getByRole('tab', { name: 'Review requested 1' })).toBeInTheDocument()
    expect(yours.getByRole('tab', { name: 'Yours 1' })).toBeInTheDocument()
  })

  it('puts the items pinned with their repository after those pinned themselves', async () => {
    const ruled = (card: InboxItem): InboxItem => ({ ...card, repoRule: 'pinned' })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([ruled(asked)]), yours: list([ruled(mine), pin(bug, '06:00')]) }),
    )
    render(
      <Harness
        launch={launchOptions}
        clock={fixedNow}
        repoRules={{ pinned: ['acme-org/web', 'acme-org/api'], muted: [] }}
      />,
    )

    const pinned = await section('Pinned')
    expect(titles(pinned)).toEqual(['Crash on start', 'Review the cache', 'Fix the parser'])
    expect(pinned.getByRole('img', { name: 'Pinned with acme-org/web' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Review requested' }), 'its one card is pinned').toBeNull()
  })

  it('undoes a pin and an unpin from their toasts', async () => {
    const before = snapshot({ reviewRequested: list([asked, askedToo]) })
    const after = snapshot({ reviewRequested: list([{ ...asked, pinnedAt: FIXED_NOW.toISOString() }, askedToo]) })
    platform.getInboxSnapshot.mockResolvedValue(before)
    platform.pinItem.mockImplementation(storing(after))
    platform.unpinItem.mockImplementation(storing(before))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const review = await section('Review requested')
    await userEvent.click(review.getAllByRole('button', { name: 'Pin to top' })[0] as HTMLElement)
    expect(await screen.findByRole('status')).toHaveTextContent('Moved to Pinned · Review the cache')

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(platform.unpinItem).toHaveBeenCalledExactlyOnceWith(1)
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
    })

    await userEvent.click(review.getAllByRole('button', { name: 'Pin to top' })[0] as HTMLElement)
    const pinned = await section('Pinned')
    await userEvent.click(pinned.getByRole('button', { name: 'Unpin' }))
    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent('Back in Review requested · Review the cache')
    })

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(platform.pinItem).toHaveBeenCalledTimes(3)
    expect(await section('Pinned')).toBeTruthy()
  })

  it('says a card its repository still pins stays in Pinned once unpinned itself', async () => {
    const both = { ...pin(bug, '11:00'), repoRule: 'pinned' as const }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([both]) }))
    platform.unpinItem.mockImplementation(storing(snapshot({ yours: list([{ ...both, pinnedAt: '' }]) })))
    render(<Harness launch={launchOptions} clock={fixedNow} repoRules={{ pinned: ['acme-org'], muted: [] }} />)

    const pinned = await section('Pinned')
    await userEvent.click(pinned.getByRole('button', { name: 'Unpin' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Still pinned with acme-org · Crash on start')
    expect(await pinned.findByRole('img', { name: 'Pinned with acme-org' })).toBeInTheDocument()
    expect(titles(pinned)).toEqual(['Crash on start'])
  })

  it('sends a snoozed pin to its list’s Snoozed tab, and takes it back on Unsnooze', async () => {
    const pinnedBug = pin(bug, '11:00')
    const snoozedBug = { ...pinnedBug, snoozedUntil: '2026-06-18T12:00:00Z' }
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([mine, pinnedBug]) }))
    platform.snoozeItem.mockImplementation(storing(snapshot({ yours: list([mine, snoozedBug]) })))
    platform.restoreItem.mockImplementation(storing(snapshot({ yours: list([mine, pinnedBug]) })))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const pinned = await section('Pinned')
    await userEvent.click(pinned.getByRole('button', { name: 'Snooze for 3 days' }))

    expect(platform.snoozeItem).toHaveBeenCalledWith(4, 3)
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
    })
    const yours = await section('Yours')
    await userEvent.click(yours.getByRole('tab', { name: 'Snoozed 1' }))
    expect(yours.getByRole('img', { name: 'Pinned by you' }), 'it waits there pinned').toBeInTheDocument()

    await userEvent.click(yours.getByRole('button', { name: 'Unsnooze' }))

    expect(titles(await section('Pinned'))).toEqual(['Crash on start'])
    expect(await screen.findByRole('status')).toHaveTextContent('Unsnoozed · Crash on start')
  })

  it('sorts by kind, repository, and priority, storing each, each stable over its own order', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([pin(asked, '11:40')]),
        yours: list([pin(mine, '11:30'), pin(bug, '11:50')]),
      }),
    )
    // An agent waits on the user's approval on their own pull request, so it is urgent.
    const sessions = new Map([['acme-org/api#3', [agentSession({ itemId: 3, repo: 'acme-org/api', number: 3 })]]])
    render(<Harness launch={launchOptions} clock={fixedNow} sessions={sessions} />)

    const pinned = await section('Pinned')
    const sort = within(pinned.getByRole('radiogroup', { name: 'Sort Pinned by' }))
    expect(titles(pinned)).toEqual(['Crash on start', 'Review the cache', 'Fix the parser'])

    await userEvent.click(sort.getByRole('radio', { name: 'Kind' }))
    expect(titles(pinned), 'pull requests, then issues').toEqual([
      'Review the cache',
      'Fix the parser',
      'Crash on start',
    ])
    expect(platform.setPinnedSort).toHaveBeenLastCalledWith('kind')

    await userEvent.click(sort.getByRole('radio', { name: 'Repo' }))
    expect(titles(pinned)).toEqual(['Fix the parser', 'Review the cache', 'Crash on start'])
    expect(platform.setPinnedSort).toHaveBeenLastCalledWith('repo')

    await userEvent.click(sort.getByRole('radio', { name: 'Priority' }))
    expect(titles(pinned), 'the agent waiting on the user first, then the rest as pinned').toEqual([
      'Fix the parser',
      'Crash on start',
      'Review the cache',
    ])
    expect(platform.setPinnedSort).toHaveBeenLastCalledWith('priority')

    await userEvent.click(sort.getByRole('radio', { name: 'Recent' }))
    expect(titles(pinned)).toEqual(['Crash on start', 'Review the cache', 'Fix the parser'])
  })

  it('ranks priority by labels once chosen, the unlabelled last', async () => {
    const labelled = (card: InboxItem, name: string) => ({
      ...card,
      details: details({ labels: [{ name, color: '' }] }),
    })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({
        reviewRequested: list([pin(labelled(asked, 'priority: high'), '11:40')]),
        yours: list([pin(mine, '11:50'), pin(labelled(bug, 'P0'), '11:30')]),
      }),
    )
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ pinnedSort: 'priority' }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const pinned = await section('Pinned')
    await userEvent.click(pinned.getByRole('button', { name: 'Rank priority by' }))
    await userEvent.click(screen.getByRole('radio', { name: 'Priority labels' }))

    expect(platform.setPriorityBasis).toHaveBeenCalledExactlyOnceWith('labels')
    expect(titles(pinned)).toEqual(['Crash on start', 'Review the cache', 'Fix the parser'])
  })

  it('opens sorted as it was left', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([pin(asked, '11:40')]), yours: list([pin(bug, '11:50'), pin(mine, '11:30')]) }),
    )
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ pinnedSort: 'kind' }))
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const pinned = await section('Pinned')
    expect(pinned.getByRole('radio', { name: 'Kind' })).toBeChecked()
    expect(titles(pinned)).toEqual(['Review the cache', 'Fix the parser', 'Crash on start'])
    expect(platform.setPinnedSort).not.toHaveBeenCalled()
  })

  it('narrows with the filter, a pinned match showing once, in the group', async () => {
    const otherBug = item({ id: 5, kind: 'issue', number: 5, title: 'Leak on exit', assigned: true })
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ reviewRequested: list([pin(asked, '11:40')]), yours: list([pin(bug, '11:50'), otherBug]) }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} query="is:issue" />)

    const pinned = await section('Pinned')
    expect(titles(pinned)).toEqual(['Crash on start'])
    expect(pinned.getByRole('tab', { name: 'Pinned 1 of 2 matching' })).toBeInTheDocument()
    expect(titles(await section('Yours'))).toEqual(['Leak on exit'])
    expect(screen.getAllByRole('button', { name: 'Crash on start' })).toHaveLength(1)
    expect(screen.queryByRole('region', { name: 'Review requested' }), 'no match there').toBeNull()
  })

  it('collapses on its own, stored apart from the lists, and opens as it was left', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([pin(bug, '11:50'), mine]) }))
    const { unmount } = render(<Harness launch={launchOptions} clock={fixedNow} />)

    const pinned = await section('Pinned')
    await userEvent.click(pinned.getByRole('button', { name: 'Collapse Pinned' }))

    expect(pinned.queryByRole('button', { name: 'Crash on start' })).not.toBeInTheDocument()
    expect(pinned.getByRole('tab', { name: 'Pinned 1' })).toBeInTheDocument()
    expect((await section('Yours')).getByRole('button', { name: 'Fix the parser' })).toBeInTheDocument()
    expect(platform.setPinnedCollapsed).toHaveBeenCalledExactlyOnceWith(true)
    expect(platform.setSectionCollapsed).not.toHaveBeenCalled()
    unmount()

    platform.getPinnedCollapsed.mockResolvedValue(true)
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    const again = await section('Pinned')
    expect(again.getByRole('button', { name: 'Expand Pinned' })).toHaveAttribute('aria-expanded', 'false')
    expect(again.queryByRole('button', { name: 'Crash on start' })).not.toBeInTheDocument()
  })

  it('reveals a pinned card in the group, opening it when collapsed', async () => {
    platform.getPinnedCollapsed.mockResolvedValue(true)
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([pin(bug, '11:50'), mine]) }))
    Element.prototype.scrollIntoView = vi.fn()

    try {
      render(<Harness launch={launchOptions} clock={fixedNow} reveal={{ id: 4, seq: 1 }} />)

      const pinned = await section('Pinned')
      await waitFor(() => {
        expect(pinned.getByRole('button', { name: 'Collapse Pinned' })).toHaveAttribute('aria-expanded', 'true')
      })
      expect(platform.setPinnedCollapsed).toHaveBeenCalledExactlyOnceWith(false)
      expect(pinned.getByRole('button', { name: 'Crash on start' }).closest('li')).toHaveAttribute(
        'data-highlighted',
        'true',
      )
    } finally {
      delete (Element.prototype as Partial<Element>).scrollIntoView
    }
  })

  it('throws no party while the group holds anything', async () => {
    platform.getInboxSnapshot.mockResolvedValue(
      snapshot({ yours: list([pin(bug, '11:50')]), lastRefreshedAt: '2026-06-15T11:55:00Z' }),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} />)

    expect(titles(await section('Pinned'))).toEqual(['Crash on start'])
    expect(screen.queryByRole('region', { name: 'inbox == nil' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Yours' }), 'its one card is pinned').toBeNull()
    expect(platform.reachedNil).not.toHaveBeenCalled()
  })

  describe('a sheet opened from it', () => {
    const parser = pin(
      item({ id: 11, kind: 'issue', number: 12, title: 'Parser drops the trailing newline', assigned: true }),
      '11:50',
    )
    const crash = pin(item({ id: 12, kind: 'issue', number: 13, title: 'Crash on start', assigned: true }), '11:40')
    const flag = item({ id: 13, kind: 'issue', number: 14, title: 'Rename the flag', assigned: true })

    // readsOf answers each read of an issue with its card's name and title.
    function readsOf(cards: readonly InboxItem[]) {
      const read = (id: number) => {
        const c = cards.find((card) => card.id === id) ?? parser

        return Promise.resolve(issue({ id, repo: c.repo, number: c.number, title: c.title }))
      }

      platform.openIssue.mockImplementation(read)
      platform.refreshIssue.mockImplementation(read)
    }

    it('steps through the group, and stays on a card unpinned from it, now in its list', async () => {
      platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, crash, flag]) }))
      platform.unpinItem.mockImplementation(
        storing(snapshot({ yours: list([parser, flag, { ...crash, pinnedAt: '' }]) })),
      )
      readsOf([parser, crash, flag])
      render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

      await userEvent.click(
        (await section('Pinned')).getByRole('button', { name: 'Parser drops the trailing newline' }),
      )
      const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
      expect(within(sheet).getByText('1 of 2 in Pinned')).toBeInTheDocument()

      await userEvent.click(within(sheet).getByRole('button', { name: 'Next' }))
      const next = await screen.findByRole('dialog', { name: 'Crash on start' })
      expect(within(next).getByText('2 of 2 in Pinned')).toBeInTheDocument()
      expect(within(next).getByRole('button', { name: 'Next' }), 'the group ends there').toBeDisabled()

      await userEvent.click(within(next).getByRole('button', { name: 'Unpin' }))

      expect(platform.unpinItem).toHaveBeenCalledWith(12)
      expect(await within(next).findByText('2 of 2 in Yours'), 'back in its list, the sheet on it').toBeInTheDocument()
      expect(screen.getByRole('dialog', { name: 'Crash on start' })).toBe(next)
      expect(within(next).getByRole('button', { name: 'Pin to top' })).toBeInTheDocument()
      expect(await within(next).findByRole('group', { name: 'Notification' })).toHaveTextContent(
        'Back in Yours · Crash on start',
      )
    })

    it('moves on to the next pinned card once one is snoozed from it', async () => {
      platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([parser, crash, flag]) }))
      platform.snoozeItem.mockImplementation(
        storing(snapshot({ yours: list([{ ...parser, snoozedUntil: '2026-06-18T12:00:00Z' }, crash, flag]) })),
      )
      readsOf([parser, crash, flag])
      render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

      await userEvent.click(
        (await section('Pinned')).getByRole('button', { name: 'Parser drops the trailing newline' }),
      )
      const sheet = await screen.findByRole('dialog', { name: 'Parser drops the trailing newline' })
      await userEvent.click(within(sheet).getByRole('button', { name: 'Snooze for 3 days' }))

      expect(platform.snoozeItem).toHaveBeenCalledWith(11, 3)
      const next = await screen.findByRole('dialog', { name: 'Crash on start' })
      expect(within(next).getByText('1 of 1 in Pinned'), 'the next pinned card, not the list’s').toBeInTheDocument()
    })
  })
})

describe('InboxView, with a security advisory left to finish', () => {
  const card = leftToFinish('publish')
  const name = 'GHSA-2c3f-4g5h-6j7m in acme-org/example-repo'

  // showing answers every read of the advisory with it as overrides leave it.
  function showing(overrides: Parameters<typeof advisory>[0]) {
    const read = advisory({ state: 'draft', ...overrides })

    platform.openAdvisory.mockResolvedValue(read)
    platform.refreshAdvisory.mockResolvedValue(read)
    platform.readAdvisoryAgain.mockResolvedValue(read)
  }

  it('counts its card in Yours, and holds off the party at nil', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([card]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    const yours = await section('Yours')
    expect(yours.getByRole('tab', { name: /^Yours/ })).toHaveTextContent('1')
    expect(yours.getByRole('listitem')).toHaveTextContent('Publish the advisory')
    expect(platform.refreshAdvisory, 'the card alone asks GitHub nothing').not.toHaveBeenCalled()
    expect(screen.queryByText(/inbox nil/i)).not.toBeInTheDocument()
  })

  it('opens its panel from the card, and keeps it as publishing takes the card away', async () => {
    showing({
      next: 'publish',
      offers: [{ action: 'publish', label: 'Publish', enabled: true, reason: '' }],
    })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([card, item({ id: 2, title: 'Second' })]) }))
    platform.foundForkClones.mockResolvedValue([forkClone()])
    platform.actOnAdvisory.mockResolvedValue({
      message: 'Published it',
      advisory: advisory({ state: 'published', offers: [], next: '' }),
    })
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Yours')).getByRole('button', { name: 'Finish' }))

    const dialog = within(await screen.findByRole('dialog', { name }))
    await waitFor(() => {
      expect(platform.markItemsSeen, 'opening it reads it').toHaveBeenCalledWith([90])
    })
    await userEvent.click(await dialog.findByRole('button', { name: 'Publish…' }))
    await userEvent.click(screen.getByRole('checkbox', { name: /can’t be undone/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }))

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([item({ id: 2, title: 'Second' })]) }))
    send('inbox:updated')
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Finish' })).not.toBeInTheDocument()
    })
    expect(screen.getByRole('dialog', { name })).toHaveTextContent('Published it')
    expect(await dialog.findByRole('button', { name: 'Remove its clone…' })).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('takes the review sheet’s place once the fix it shows merges', async () => {
    const asked = item({
      id: 90,
      number: 1,
      title: 'Bound the read',
      repo: card.repo,
      advisory: card.advisory,
      advisoryRepo: card.advisoryRepo,
    })
    showing({ next: 'release', offers: [] })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([asked]) }))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Review requested')).getByRole('button', { name: 'Bound the read' }))
    expect(await screen.findByText('1 of 1 in Review requested')).toBeInTheDocument()

    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([leftToFinish('release')]) }))
    send('inbox:updated')

    expect(await screen.findByRole('dialog', { name })).toBeInTheDocument()
    expect(screen.queryByText('1 of 1 in Review requested')).not.toBeInTheDocument()
  })

  it('is stepped past by a review sheet, which can’t show it', async () => {
    const pulls = [item({ id: 1, authored: true }), card, item({ id: 3, number: 9, title: 'Third', authored: true })]
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list(pulls) }))
    platform.openReview.mockImplementation((id) => Promise.resolve(review({ id, title: id === 3 ? 'Third' : 'First' })))
    platform.refreshReview.mockImplementation((id) =>
      Promise.resolve(review({ id, title: id === 3 ? 'Third' : 'First' })),
    )
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Yours')).getByRole('button', { name: 'Add the widget cache' }))
    expect(await screen.findByText('1 of 2 in Yours')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('heading', { name: 'Third' })).toBeInTheDocument()
  })

  it('opens the app’s own release sheet for the fix, while it waits on a release', async () => {
    const offer = afterMerge({ offer: true, repo: 'acme-org/example-repo', dir: '~/projects/example-repo', branch: '' })
    showing({ next: 'release', offers: [] })
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([leftToFinish('release')]) }))
    platform.offerReleaseOf.mockResolvedValue(offer)
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Yours')).getByRole('button', { name: 'Finish' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Release example-repo…' }))

    expect(platform.offerReleaseOf).toHaveBeenCalledExactlyOnceWith('acme-org/example-repo')
    expect(release).toHaveBeenCalledExactlyOnceWith(offer)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('reads the advisory again from the card’s menu, not the pull request that merged', async () => {
    platform.getInboxSnapshot.mockResolvedValue(snapshot({ yours: list([card]) }))
    platform.readAdvisoryAgain.mockRejectedValue(new Error('GitHub can’t be reached.'))
    render(<Harness launch={launchOptions} clock={fixedNow} reviews />)

    await userEvent.click((await section('Yours')).getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Inbox actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Refresh from GitHub' }))

    expect(platform.readAdvisoryAgain).toHaveBeenCalledExactlyOnceWith(card.repo)
    expect(platform.refreshItem).not.toHaveBeenCalled()
    expect(await screen.findByText(/GitHub can’t be reached/)).toBeInTheDocument()
  })
})

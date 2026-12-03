import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { CardPrefsContext, defaultCardPrefs } from '../lib/cardPrefs'
import { filterInbox } from '../lib/inboxFilter'
import { itemKey } from '../lib/itemWorktrees'
import { edgeRanks } from '../lib/priority'
import type { Edge } from '../lib/nextStep'
import { triageInbox } from '../lib/triage'
import type { AgentSession, InboxItem, InboxOrder, InboxSnapshot } from '../platform'
import { FIXED_NOW, renderAt } from '../test/clock'
import { agentSession, details, inboxOrder, item, list, snapshot } from '../test/fixtures'
import { editActionsOf, triageActionsOf } from '../test/query'
import type { Reveal } from './ListSection'
import { PinnedSection } from './PinnedSection'
import { usePinnedGroup } from './usePinnedGroup'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

const onCollapse = vi.fn<(collapsed: boolean) => void>()
const onSortChange = vi.fn()
const onBasisChange = vi.fn()

interface GroupProps {
  inbox: InboxSnapshot
  order?: InboxOrder
  query?: string
  collapsed?: boolean
  reveal?: Reveal | null
  sessions?: ReadonlyMap<string, readonly AgentSession[]>
}

// Group renders the Pinned group of an inbox as the inbox view does: triaged at the fixed
// time, grouped and sorted (usePinnedGroup), and filtered by query.
function Group({ inbox, order = inboxOrder(), query = '', collapsed = false, reveal = null, sessions }: GroupProps) {
  const known = sessions ?? new Map<string, readonly AgentSession[]>()
  const triaged = triageInbox(inbox, FIXED_NOW)
  const filter = filterInbox(triaged, query, 'octo-user')
  const group = usePinnedGroup({ triaged, filter, order, sessions: known })

  return (
    <PinnedSection
      items={group.shown}
      total={group.all.length}
      launch={null}
      resolutions={new Map()}
      sessions={known}
      worktrees={new Map()}
      triage={triageActionsOf()}
      edits={editActionsOf()}
      collapsed={filter === null && collapsed}
      onCollapse={onCollapse}
      reveal={reveal}
      order={{ ...group.order, onSortChange, onBasisChange }}
      filtering={filter !== null}
      query={filter?.query}
      onClearFilter={vi.fn()}
      marks={filter?.marks ?? ''}
    />
  )
}

// pinned is an item pinned itself, minutes ago, the later pins first.
function pinned(id: number, overrides: Partial<InboxItem> = {}): InboxItem {
  return item({
    id,
    number: id,
    title: `Pinned ${String(id)}`,
    pinnedAt: new Date(FIXED_NOW.getTime() - id * 60_000).toISOString(),
    ...overrides,
  })
}

// rows are the group's rows, in order.
function rows(): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>('[aria-label="Pinned"] [data-item-id]')]
}

describe('PinnedSection', () => {
  it('counts the group in its one tab, and lists its cards in its own order', () => {
    renderAt(
      <Group inbox={snapshot({ reviewRequested: list([pinned(2)]), yours: list([pinned(1), item({ id: 9 })]) })} />,
    )

    const group = within(screen.getByRole('region', { name: 'Pinned' }))
    expect(group.getAllByRole('tab').map((t) => t.getAttribute('aria-label'))).toEqual(['Pinned 2'])
    expect(rows().map((r) => r.dataset.itemId)).toEqual(['1', '2'])
    expect(group.getAllByRole('img', { name: 'Pinned by you' })).toHaveLength(2)
  })

  it('is hidden, still mounted, while it holds nothing', () => {
    renderAt(<Group inbox={snapshot({ yours: list([item({ id: 9 })]) })} />)

    expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
    expect(document.querySelector('section[aria-label="Pinned"]')).toHaveAttribute('hidden')
  })

  it('counts its matches of y while the filter is on, and says how many more it hides', () => {
    const issue = pinned(3, { kind: 'issue', title: 'An issue' })
    renderAt(<Group inbox={snapshot({ yours: list([pinned(1), pinned(2), issue]) })} query="is:issue" />)

    const group = within(screen.getByRole('region', { name: 'Pinned' }))
    expect(group.getByRole('tab', { name: 'Pinned 1 of 3 matching' })).toBeInTheDocument()
    expect(rows().map((r) => r.dataset.itemId)).toEqual(['3'])
    expect(group.getByText(/2 more items don’t match “is:issue”/)).toBeInTheDocument()
    expect(group.queryByRole('button', { name: 'Collapse Pinned' }), 'a filtered group shows open').toBeNull()
  })

  it('hides while the filter matches none of it', () => {
    renderAt(<Group inbox={snapshot({ yours: list([pinned(1), item({ id: 9, kind: 'issue' })]) })} query="is:issue" />)

    expect(screen.queryByRole('region', { name: 'Pinned' })).not.toBeInTheDocument()
  })

  it('collapses to its header, rendering none of its rows, and opens again', async () => {
    const inbox = snapshot({ yours: list([pinned(1)]) })
    const { rerender } = renderAt(<Group inbox={inbox} />)

    await userEvent.click(screen.getByRole('button', { name: 'Collapse Pinned' }))
    expect(onCollapse).toHaveBeenLastCalledWith(true)

    rerender(<Group inbox={inbox} collapsed />)
    expect(rows()).toHaveLength(0)
    expect(screen.getByRole('tab', { name: 'Pinned 1' })).toBeInTheDocument()
    expect(screen.queryByRole('radiogroup', { name: 'Sort Pinned by' }), 'no sort while collapsed').toBeNull()

    await userEvent.click(screen.getByRole('tab', { name: 'Pinned 1' }))
    expect(onCollapse, 'its tab opens it, as a list’s does').toHaveBeenLastCalledWith(false)

    await userEvent.click(screen.getByRole('button', { name: 'Expand Pinned' }))
    expect(onCollapse).toHaveBeenLastCalledWith(false)
  })

  it('highlights a revealed card', () => {
    renderAt(<Group inbox={snapshot({ yours: list([pinned(1), pinned(2)]) })} reveal={{ id: 2, seq: 1 }} />)

    expect(document.querySelector('[data-item-id="2"]')).toHaveAttribute('data-highlighted')
    expect(document.querySelector('[data-item-id="1"]')).not.toHaveAttribute('data-highlighted')
  })

  it('shows compact cards when the cards are compact', () => {
    renderAt(
      <CardPrefsContext value={{ ...defaultCardPrefs, density: 'compact' }}>
        <Group inbox={snapshot({ yours: list([pinned(1), pinned(2)]) })} />
      </CardPrefsContext>,
    )

    expect(rows().map((r) => r.dataset.density)).toEqual(['compact', 'compact'])
  })

  it('sorted by priority, puts the cards in the order of the edges they show', () => {
    const blocked = pinned(1, {
      authored: true,
      details: details({
        checks: { state: 'FAILURE', passed: 3, failed: 2, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
      }),
    })
    const review = pinned(2, { reviewRequest: 'you', details: details() })
    const ready = pinned(3, { authored: true, details: details() })
    const waiting = pinned(4, {
      authored: true,
      details: details({
        reviews: { decision: 'REVIEW_REQUIRED', reviewers: 2, reviewed: 0, approvals: 0, changesRequested: 0 },
      }),
    })
    const urgent = pinned(5, { authored: true, details: details() })
    const sessions = new Map([[itemKey(urgent.repo, urgent.number), [agentSession({ itemId: 5, number: 5 })]]])
    const inbox = snapshot({ yours: list([ready, waiting, blocked, urgent, review]) })

    renderAt(<Group inbox={inbox} order={inboxOrder({ pinnedSort: 'priority' })} sessions={sessions} />)

    const shown = rows().map((r) => r.querySelector<HTMLElement>('[data-edge]')?.dataset.edge as Edge)
    expect(shown).toEqual(['urgent', 'blocked', 'yours', 'ready', 'waiting'])
    expect([...shown].sort((a, b) => edgeRanks[a] - edgeRanks[b])).toEqual(shown)
  })
})

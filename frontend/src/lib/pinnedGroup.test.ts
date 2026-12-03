import { describe, expect, it } from 'vitest'

import type { InboxItem, InboxSnapshot } from '../platform'
import { FIXED_NOW, fromNow } from '../test/clock'
import { inboxOrder, item, list, snapshot } from '../test/fixtures'
import { filterInbox } from './inboxFilter'
import type { Edge } from './nextStep'
import {
  groupInbox,
  groupMatches,
  pinnedFirst,
  pinnedOrder,
  sheetSource,
  sortPinned,
  type GroupedInbox,
} from './pinnedGroup'
import { applyTriage, triageInbox } from './triage'

// at returns the RFC 3339 time hours after now (before, when negative).
function at(hours: number): string {
  return fromNow(hours * 3_600_000).toISOString()
}

// ids are the items' IDs, in order.
function ids(items: readonly InboxItem[]): number[] {
  return items.map((i) => i.id)
}

// grouped triages a snapshot at the fixed time and groups it.
function grouped(s: InboxSnapshot): GroupedInbox {
  return groupInbox(triageInbox(s, FIXED_NOW))
}

// The cards: a review asked of the user and two of the user's own, each pinned or not.
const review = item({ id: 1, title: 'Review the cache', reviewRequest: 'you', updatedAt: at(-1) })
const own = item({ id: 2, title: 'Own the parser', authored: true, updatedAt: at(-2) })
const issue = item({ id: 3, kind: 'issue', title: 'Crash on start', assigned: true, updatedAt: at(-3) })

describe('groupInbox', () => {
  it('moves the pinned cards of both lists’ own tabs into the group, and out of their lists', () => {
    const pinnedReview = { ...review, pinnedAt: at(-5) }
    const pinnedOwn = { ...own, pinnedAt: at(-4) }
    const g = grouped(snapshot({ reviewRequested: list([pinnedReview]), yours: list([pinnedOwn, issue]) }))

    expect(ids(g.pinned)).toEqual([2, 1])
    expect(g.home).toEqual(
      new Map([
        [1, 'reviewRequested'],
        [2, 'yours'],
      ]),
    )
    expect(ids(g.lists.reviewRequested.inbox)).toEqual([])
    expect(ids(g.lists.yours.inbox)).toEqual([3])
  })

  it('takes the cards moved out of each list’s total, never below what its own tab holds', () => {
    const pinnedOwn = { ...own, pinnedAt: at(-4) }
    const g = grouped(snapshot({ yours: list([pinnedOwn, issue], 30) }))

    expect(g.lists.yours.total, 'GitHub matched 30, one of which moved').toBe(29)

    const clamped = grouped(snapshot({ yours: list([pinnedOwn, issue], 1) }))

    expect(clamped.lists.yours.total, 'a total below the tab is the tab').toBe(1)
  })

  it('leaves a snoozed, dismissed, or muted pin in that tab', () => {
    const snoozed = { ...review, pinnedAt: at(-5), snoozedUntil: at(24) }
    const dismissed = { ...own, pinnedAt: at(-4), dismissedAt: at(-1) }
    const muted = { ...issue, pinnedAt: at(-3), repoRule: 'muted' as const }
    const g = grouped(snapshot({ reviewRequested: list([snoozed]), yours: list([dismissed, muted]) }))

    expect(g.pinned).toEqual([])
    expect(ids(g.lists.reviewRequested.snoozed)).toEqual([1])
    expect(ids(g.lists.yours.dismissed)).toEqual([2])
    expect(ids(g.lists.yours.muted)).toEqual([3])
  })

  it('takes a snoozed pin back into the group once its snooze ends', () => {
    const snoozed = { ...review, pinnedAt: at(-5), snoozedUntil: at(1) }
    const s = snapshot({ reviewRequested: list([snoozed]) })

    expect(groupInbox(triageInbox(s, FIXED_NOW)).pinned).toEqual([])
    expect(ids(groupInbox(triageInbox(s, fromNow(2 * 3_600_000))).pinned)).toEqual([1])
  })

  it('keeps a list with no pinned card as the same object', () => {
    const triaged = triageInbox(snapshot({ reviewRequested: list([review]), yours: list([issue]) }), FIXED_NOW)
    const g = groupInbox(triaged)

    expect(g.lists.reviewRequested).toBe(triaged.lists.reviewRequested)
    expect(g.lists.yours).toBe(triaged.lists.yours)
  })

  it('splits the inbox so the group and the lists hold its count between them', () => {
    const triaged = triageInbox(
      snapshot({
        reviewRequested: list([{ ...review, pinnedAt: at(-5) }]),
        yours: list([own, { ...issue, repoRule: 'pinned' }]),
      }),
      FIXED_NOW,
    )
    const g = groupInbox(triaged)

    expect(g.pinned.length + g.lists.reviewRequested.inbox.length + g.lists.yours.inbox.length).toBe(triaged.count)
  })
})

describe('the group’s own order', () => {
  it('puts the items pinned themselves first, most recently pinned first, across both lists', () => {
    const a = { ...review, pinnedAt: at(-10) }
    const b = { ...own, pinnedAt: at(-1) }
    const c = { ...issue, pinnedAt: at(-5) }
    const g = grouped(snapshot({ reviewRequested: list([a]), yours: list([b, c]) }))

    expect(ids(g.pinned)).toEqual([2, 3, 1])
  })

  it('puts the items pinned with their repository or org after, by newest activity', () => {
    const ruled = (i: InboxItem) => ({ ...i, repoRule: 'pinned' as const })
    const itself = { ...issue, pinnedAt: at(-30) }
    const g = grouped(snapshot({ reviewRequested: list([ruled(review)]), yours: list([itself, ruled(own)]) }))

    expect(ids(g.pinned), 'pinned itself, then the rule pins newest first').toEqual([3, 1, 2])
  })

  it('breaks a tie of pins by newest activity, then by the higher ID, as the backend does', () => {
    const when = at(-5)
    const older = item({ id: 7, pinnedAt: when, updatedAt: at(-9) })
    const newer = item({ id: 4, pinnedAt: when, updatedAt: at(-1) })
    const twin = item({ id: 9, pinnedAt: when, updatedAt: at(-1) })

    expect(ids([older, newer, twin].sort(pinnedFirst))).toEqual([9, 4, 7])
  })

  it('puts a card pinned just now, as the window shows a pin at once, first', () => {
    const s = snapshot({
      reviewRequested: list([{ ...review, pinnedAt: at(-1) }]),
      yours: list([{ ...own, pinnedAt: at(-2) }, issue]),
    })
    const pinned = applyTriage(s, { id: 3, set: { pinnedAt: FIXED_NOW.toISOString(), pinnedBy: 0 } })

    expect(ids(grouped(pinned).pinned)).toEqual([3, 1, 2])

    const unpinned = applyTriage(pinned, { id: 1, set: { pinnedAt: '', pinnedBy: 0 } })

    expect(ids(grouped(unpinned).pinned)).toEqual([3, 2])
    expect(ids(grouped(unpinned).lists.reviewRequested.inbox), 'back in its list').toEqual([1])
  })
})

describe('groupMatches', () => {
  it('is null while no filter is on', () => {
    expect(groupMatches(grouped(snapshot()), null)).toBeNull()
  })

  it('shows a pinned match once, in the group, and the rest in their lists', () => {
    const triaged = triageInbox(
      snapshot({ reviewRequested: list([{ ...review, pinnedAt: at(-1) }]), yours: list([own, issue]) }),
      FIXED_NOW,
    )
    const g = groupInbox(triaged)
    const m = groupMatches(g, filterInbox(triaged, 'is:pr', 'octo-user'))

    expect(m).not.toBeNull()
    expect(ids(m?.pinned ?? [])).toEqual([1])
    expect(ids(m?.lists.reviewRequested.inbox ?? [])).toEqual([])
    expect(ids(m?.lists.yours.inbox ?? [])).toEqual([2])
  })

  it('keeps the group in its own order, and a list with no pinned match as the same object', () => {
    const triaged = triageInbox(
      snapshot({ yours: list([{ ...own, pinnedAt: at(-9) }, { ...issue, pinnedAt: at(-1) }, review]) }),
      FIXED_NOW,
    )
    const filter = filterInbox(triaged, 'is:open', 'octo-user')
    const m = groupMatches(groupInbox(triaged), filter)

    expect(ids(m?.pinned ?? [])).toEqual([3, 2])
    expect(m?.lists.reviewRequested).toBe(filter?.lists.reviewRequested)
  })
})

describe('sortPinned', () => {
  const a = item({ id: 1, kind: 'issue', repo: 'acme-org/web' })
  const b = item({ id: 2, kind: 'pr', repo: 'acme-org/api' })
  const c = item({ id: 3, kind: 'issue', repo: 'acme-org/api' })
  const d = item({ id: 4, kind: 'pr', repo: 'acme-org/web' })
  const group = [a, b, c, d]
  const edgeOf = (byId: Readonly<Record<number, Edge>>) => (i: InboxItem) => byId[i.id] ?? 'waiting'

  it('keeps the group’s own order for Recent', () => {
    expect(sortPinned(group, { sort: 'recent', basis: 'move' }, edgeOf({}))).toBe(group)
  })

  it('sorts by repository A–Z, each in the group’s own order', () => {
    expect(ids(sortPinned(group, { sort: 'repo', basis: 'move' }, edgeOf({})))).toEqual([2, 3, 1, 4])
  })

  it('puts the pull requests first, then the issues, each in the group’s own order', () => {
    expect(ids(sortPinned(group, { sort: 'kind', basis: 'move' }, edgeOf({})))).toEqual([2, 4, 1, 3])
  })

  it('sorts by priority on its basis, stable among cards alike', () => {
    const by = edgeOf({ 3: 'urgent', 4: 'blocked' })

    expect(ids(sortPinned(group, { sort: 'priority', basis: 'move' }, by))).toEqual([3, 4, 1, 2])
  })

  it('leaves the items it was given as they were', () => {
    sortPinned(group, { sort: 'kind', basis: 'move' }, edgeOf({}))

    expect(ids(group)).toEqual([1, 2, 3, 4])
  })
})

describe('pinnedOrder', () => {
  it('reads the stored sort and basis, and the group’s own order while the order loads', () => {
    expect(pinnedOrder(null)).toEqual({ sort: 'recent', basis: 'move' })
    expect(pinnedOrder(inboxOrder({ pinnedSort: 'priority', priorityBasis: 'labels' }))).toEqual({
      sort: 'priority',
      basis: 'labels',
    })
  })
})

describe('sheetSource', () => {
  const s = snapshot({
    reviewRequested: list([{ ...review, pinnedAt: at(-1) }]),
    yours: list([own, { ...issue, snoozedUntil: at(24), pinnedAt: at(-2) }]),
  })
  const g = grouped(s)

  it('steps through the group while the card is pinned in its list’s own tab', () => {
    expect(sheetSource({ id: 1, list: 'reviewRequested', tab: 'inbox', from: 'reviewRequested' }, g)).toBe('pinned')
  })

  it('steps through the card’s list once it is unpinned, and through a tab it is set aside in', () => {
    expect(sheetSource({ id: 2, list: 'yours', tab: 'inbox', from: 'pinned' }, g)).toBe('yours')
    expect(sheetSource({ id: 3, list: 'yours', tab: 'snoozed', from: 'yours' }, g), 'a snoozed pin').toBe('yours')
  })

  it('keeps the section it stepped through last for a card that left the inbox', () => {
    expect(sheetSource({ id: 99, list: 'yours', tab: 'inbox', from: 'pinned' }, g)).toBe('pinned')
    expect(sheetSource({ id: 99, list: 'yours', tab: 'inbox', from: 'yours' }, g)).toBe('yours')
  })
})

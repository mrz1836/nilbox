// The inbox's Pinned group: one container at the top of the inbox that holds every pinned
// item in either list's own tab, so the most important items are never buried below a long
// list. The snapshot keeps its two lists, which the menu bar and the counts read; the
// window groups the pinned cards after triage and after the filter, and only here.

import { cardRepo } from './finish'
import type { InboxItem, InboxOrder, ListKey, PinnedSort, PriorityBasis } from '../platform'
import type { FilteredList, InboxFilter } from './inboxFilter'
import { sortAtoZ } from './nameOrder'
import type { Edge } from './nextStep'
import { sortByPriority } from './priority'
import {
  byList,
  isPinned,
  isPinnedItself,
  listsNewer,
  pinRank,
  type TriagedInbox,
  type TriagedList,
  type TriageTab,
} from './triage'

// InboxSection is one of the inbox's sections, each collapsed on its own: a list, or the
// Pinned group.
export type InboxSection = ListKey | 'pinned'

// pinnedTitle names the Pinned group, as its section and the sheets opened from it show it.
export const pinnedTitle = 'Pinned'

// GroupedInbox is the triaged inbox with its pinned cards gathered into the Pinned group.
export interface GroupedInbox {
  // pinned are the pinned items of both lists' own tabs, in the group's own order
  // (pinnedFirst).
  pinned: readonly InboxItem[]
  // home is each pinned card's own list, by item ID.
  home: ReadonlyMap<number, ListKey>
  // lists are the lists with their pinned cards taken out of their own tab, each total less
  // the cards taken out (and never below what the tab holds). Their set-aside tabs, which
  // keep their pinned items, are as triage left them, and a list with no pinned card is
  // the same object.
  lists: Readonly<Record<ListKey, TriagedList>>
}

// pinnedAtOf reads when an item itself was pinned, in milliseconds, NaN when it can't.
function pinnedAtOf(item: InboxItem): number {
  return Date.parse(item.pinnedAt)
}

// pinnedFirst orders the Pinned group as the backend orders a list's pinned items, merged
// across both lists: the items pinned themselves first, the most recently pinned first,
// then those pinned with their repository or org, and each by newest activity after that,
// then the higher ID.
export function pinnedFirst(a: InboxItem, b: InboxItem): number {
  const rank = pinRank(a) - pinRank(b)

  if (rank !== 0) {
    return rank
  }

  if (isPinnedItself(a)) {
    const at = pinnedAtOf(a)
    const bt = pinnedAtOf(b)

    if (at !== bt && !Number.isNaN(at) && !Number.isNaN(bt)) {
      return bt - at
    }
  }

  return listsNewer(a, b) ? -1 : listsNewer(b, a) ? 1 : 0
}

// groupInbox gathers the pinned items of both lists' own tabs into the Pinned group, and
// takes them out of their lists. A snoozed, dismissed, or muted pinned item stays in that
// tab, and comes back to the group when it comes back to its list.
export function groupInbox(triaged: TriagedInbox): GroupedInbox {
  const pinned: InboxItem[] = []
  const home = new Map<number, ListKey>()

  const lists = byList((key): TriagedList => {
    const list = triaged.lists[key]

    if (!list.inbox.some(isPinned)) {
      return list
    }

    const inbox: InboxItem[] = []

    for (const item of list.inbox) {
      if (!isPinned(item)) {
        inbox.push(item)
      } else if (!home.has(item.id)) {
        home.set(item.id, key)
        pinned.push(item)
      }
    }

    const moved = list.inbox.length - inbox.length

    return { ...list, inbox, total: Math.max(list.total - moved, inbox.length) }
  })

  pinned.sort(pinnedFirst)

  return { pinned, home, lists }
}

// GroupedMatches is what the inbox's filter leaves of the grouped inbox: of each list, with
// its pinned cards taken out of its own tab, and of the Pinned group, in the group's order.
export interface GroupedMatches {
  pinned: readonly InboxItem[]
  lists: Readonly<Record<ListKey, FilteredList>>
}

// groupMatches splits the filter's matches as groupInbox splits the inbox, so a pinned card
// that matches shows once, in the group, or null while no filter is on. A list none of
// whose matches is pinned keeps its matches as the same object.
export function groupMatches(grouped: GroupedInbox, filter: InboxFilter | null): GroupedMatches | null {
  if (filter === null) {
    return null
  }

  const hits = new Set<number>()

  const lists = byList((key): FilteredList => {
    const matched = filter.lists[key]
    const inbox = matched.inbox.filter((item) => {
      const moved = grouped.home.has(item.id)

      if (moved) {
        hits.add(item.id)
      }

      return !moved
    })

    return inbox.length === matched.inbox.length ? matched : { ...matched, inbox }
  })

  return { pinned: grouped.pinned.filter((item) => hits.has(item.id)), lists }
}

// PinnedOrder is how the Pinned group is sorted: its own order (Recent), by priority on a
// basis, by repository A to Z, or by kind, pull requests first.
export interface PinnedOrder {
  sort: PinnedSort
  basis: PriorityBasis
}

// pinnedOrder is the Pinned group's order from the inbox order, or its own order while the
// stored order loads.
export function pinnedOrder(order: InboxOrder | null): PinnedOrder {
  return { sort: order?.pinnedSort ?? 'recent', basis: order?.priorityBasis ?? 'move' }
}

// sortPinned is the group's items in its sort, each sort stable over the order they were
// given in, the group's own: by priority on its basis (sortByPriority, edgeOf naming
// whose move each card is), by repository A to Z, by kind with the pull requests first, or
// as they were. The items it was given are left as they were.
export function sortPinned(
  items: readonly InboxItem[],
  order: PinnedOrder,
  edgeOf: (item: InboxItem) => Edge,
): readonly InboxItem[] {
  switch (order.sort) {
    case 'priority':
      return sortByPriority(items, order.basis, edgeOf)
    case 'repo':
      return sortAtoZ(items, cardRepo)
    case 'kind':
      return [...items.filter((item) => item.kind === 'pr'), ...items.filter((item) => item.kind !== 'pr')]
    default:
      return items
  }
}

// SheetPlace is where a sheet's card is: its own list and tab there, and the section the
// sheet stepped through last.
export interface SheetPlace {
  id: number
  list: ListKey
  tab: TriageTab
  from: InboxSection
}

// sheetSource is the section a sheet steps through, worked out afresh at each render, so a
// pin or an unpin, whether from the sheet, a routine, or a refresh, keeps the sheet on its
// card: the Pinned group while the card is pinned in its list's own tab, else its own
// list. A card in neither, as one merged or closed since, keeps the section the sheet
// stepped through last, so the sheet still moves on among its neighbours there.
export function sheetSource(place: SheetPlace, grouped: GroupedInbox): InboxSection {
  if (place.tab !== 'inbox') {
    return place.list
  }

  if (grouped.home.has(place.id)) {
    return 'pinned'
  }

  return grouped.lists[place.list].inbox.some((item) => item.id === place.id) ? place.list : place.from
}

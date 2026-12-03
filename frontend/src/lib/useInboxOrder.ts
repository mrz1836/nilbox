import { useState } from 'react'

import {
  getInboxOrder,
  setListKind,
  setListSort,
  setPinnedSort,
  setPriorityBasis,
  setStatusOrder,
  type InboxOrder,
  type ListKey,
  type ListKind,
  type ListSort,
  type PinnedSort,
  type PriorityBasis,
} from '../platform'
import { logFailure, serial } from './call'
import { useQuery } from './useQuery'

// InboxOrderState is how the inbox orders its lists, as the user last left it.
export interface InboxOrderState {
  // order is how each list is sorted, the user's order of the project statuses, which
  // lists show only one kind of item, and how the Pinned group is sorted. It is null until
  // the stored order loads, so a list never shows in one order and then jumps to another.
  order: InboxOrder | null
  // setListSort sorts a list by project status, repository, or author, or by newest
  // activity again.
  setListSort: (list: ListKey, sort: ListSort) => void
  // setListKind shows only a list's pull requests, or only its issues, or every item again.
  setListKind: (list: ListKey, kind: ListKind) => void
  // setStatusOrder stores the user's order of status names, first ranked highest; an
  // empty one puts every status back where its name places it.
  setStatusOrder: (order: readonly string[]) => void
  // setPinnedSort sorts the Pinned group by priority, repository, or kind, or in its own
  // order again, and setPriorityBasis picks what its Priority sort ranks by.
  setPinnedSort: (sort: PinnedSort) => void
  setPriorityBasis: (basis: PriorityBasis) => void
}

// newestFirst is every list by newest activity, and the Pinned group in its own order, as
// a stored order that cannot be read shows.
const newestFirst: InboxOrder = { sorts: {}, statusOrder: [], kinds: {}, pinnedSort: 'recent', priorityBasis: 'move' }

// useInboxOrder loads how the inbox orders its lists once, and stores each change. A
// change shows at once and is stored in the order it was made; one that cannot be stored
// still holds for this session, and the failure is only logged, since nothing else
// depends on it.
export function useInboxOrder(): InboxOrderState {
  const stored = useQuery(() => getInboxOrder(), [], { log: 'could not read how the inbox is ordered' })
  const [queue] = useState(serial)
  const loaded = stored.data !== undefined || stored.error !== ''

  const change = (next: (was: InboxOrder) => InboxOrder, write: () => PromiseLike<unknown>, what: string) => {
    stored.set((was) => next(was ?? newestFirst))
    logFailure(queue(write), `could not store ${what}`)
  }

  return {
    order: loaded ? (stored.data ?? newestFirst) : null,
    setListSort: (list, sort) => {
      change(
        (was) => {
          // Every other list keeps its sort; this one is left out for newest activity.
          const others = Object.entries(was.sorts).filter(([l]) => l !== list)

          return { ...was, sorts: Object.fromEntries(sort === 'recent' ? others : [...others, [list, sort]]) }
        },
        () => setListSort(list, sort),
        `how the ${list} list is sorted`,
      )
    },
    setListKind: (list, kind) => {
      change(
        (was) => {
          // Every other list keeps its kind; this one is left out for every item.
          const others = Object.entries(was.kinds).filter(([l]) => l !== list)

          return { ...was, kinds: Object.fromEntries(kind === 'all' ? others : [...others, [list, kind]]) }
        },
        () => setListKind(list, kind),
        `which items the ${list} list shows`,
      )
    },
    setStatusOrder: (order) => {
      change(
        (was) => ({ ...was, statusOrder: [...order] }),
        () => setStatusOrder([...order]),
        'the status order',
      )
    },
    setPinnedSort: (sort) => {
      change(
        (was) => ({ ...was, pinnedSort: sort }),
        () => setPinnedSort(sort),
        'how the Pinned group is sorted',
      )
    },
    setPriorityBasis: (basis) => {
      change(
        (was) => ({ ...was, priorityBasis: basis }),
        () => setPriorityBasis(basis),
        'what the Pinned group ranks priority by',
      )
    },
  }
}

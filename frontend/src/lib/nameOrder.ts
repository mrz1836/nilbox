// Sorting inbox items by a name they carry, the repository or the author: the groups A to
// Z, each newest first as the items were given (sortAtoZ), and in a list's tabs the pinned
// items first (sortByName).

import { cardRepo } from './finish'
import type { InboxItem } from '../platform'
import { isPinned } from './triage'

// byName compares two names as a reader would: ignoring case and accents, and the numbers
// in them by value, so "repo-2" comes before "repo-10".
const byName = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true })

// sortAtoZ is the items A to Z by nameOf. The sort is stable, so the items of one name keep
// the order they were given in. The items it was given are left as they were.
export function sortAtoZ(items: readonly InboxItem[], nameOf: (item: InboxItem) => string): InboxItem[] {
  return [...items].sort((a, b) => byName.compare(nameOf(a), nameOf(b)))
}

// sortByName is the items with the pinned ones first, as they were, then the rest A to Z
// by nameOf (sortAtoZ), the items of one name newest first as they were given. The items
// it was given are left as they were.
export function sortByName(items: readonly InboxItem[], nameOf: (item: InboxItem) => string): InboxItem[] {
  return [
    ...items.filter(isPinned),
    ...sortAtoZ(
      items.filter((item) => !isPinned(item)),
      nameOf,
    ),
  ]
}

// sortByRepo groups the items by repository, "owner/name", A to Z.
export function sortByRepo(items: readonly InboxItem[]): InboxItem[] {
  return sortByName(items, cardRepo)
}

// sortByAuthor groups the items by their author's login, A to Z.
export function sortByAuthor(items: readonly InboxItem[]): InboxItem[] {
  return sortByName(items, (item) => item.author)
}

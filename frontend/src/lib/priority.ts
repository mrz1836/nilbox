// How urgent an item is, as the inbox's Pinned group ranks it by priority: by whose move it
// is (the card's edge), by the item's priority labels, or by the Priority field of its
// GitHub projects and its organization's issue fields. It reads only what the cards
// already hold, so it costs no request.

import type { InboxItem, PriorityBasis } from '../platform'
import type { Edge } from './nextStep'
import { priorityFieldRule } from './projects'

// qualifiers say a label or a value names a priority, before or after its level:
// "priority: high", "high-priority", "prio/low".
const qualifiers: ReadonlySet<string> = new Set(['priority', 'prio', 'pri'])

// urgentWords rank 0 wherever they stand alone, qualified or not: "🔥 urgent", "critical".
const urgentWords: ReadonlySet<string> = new Set(['critical', 'urgent', 'blocker'])

// levelRanks are the levels that name a priority only once qualified ("priority: high"),
// or beside a P-level ("P1 - High"): a bare "high" or "low" label is too vague to rank.
const levelRanks: Readonly<Record<string, number>> = { high: 1, medium: 2, normal: 2, low: 3 }

// pLevel matches a P-level, P0 to P4, the most common way repositories label a priority.
const pLevel = /^p([0-4])$/

// digit matches a bare level, 0 to 4, which names a priority only once qualified
// ("priority-1").
const digit = /^[0-4]$/

// words are text's words, lowercased, with every run of anything but letters and digits
// (separators, punctuation, emoji) one space, and a "p" before a digit joined to it, so
// "P-1" reads as "p1".
function words(text: string): string[] {
  const plain = text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, ' ')
    .replace(/\bp ([0-9])\b/g, 'p$1')
    .trim()

  return plain === '' ? [] : plain.split(' ')
}

// priorityRank reads a label's or a field value's text as a priority, 0 the most urgent,
// or null when it names none. qualified says the text names a priority whatever its words,
// as a Priority field's value does; otherwise a leading or trailing "priority", "prio", or
// "pri" qualifies it. P0 to P4 rank 0 to 4, and critical, urgent, and blocker 0; high,
// medium or normal, low, and a bare digit rank 1, 2, 3, and their own value only when
// qualified or beside a P-level. Every word must be one of these, so "bug", "not urgent",
// "p5", and "help wanted" name none; beside a P-level, the P-level wins.
export function priorityRank(text: string, qualified = false): number | null {
  const all = words(text)
  let named = qualified

  if (all.length > 1 && qualifiers.has(all[0] ?? '')) {
    all.shift()
    named = true
  } else if (all.length > 1 && qualifiers.has(all[all.length - 1] ?? '')) {
    all.pop()
    named = true
  }

  let p: number | null = null
  let best: number | null = null

  for (const word of all) {
    const level = pLevel.exec(word)

    if (level !== null) {
      p = Math.min(p ?? 4, Number(level[1]))
    } else if (urgentWords.has(word)) {
      best = 0
    } else if (word in levelRanks || digit.test(word)) {
      // A level counts only once the text is qualified, or beside a P-level, checked once
      // every word is read.
      const rank = levelRanks[word] ?? Number(word)

      best = Math.min(best ?? rank, rank)
    } else {
      return null
    }
  }

  if (p !== null) {
    return p
  }

  const vague = all.every((word) => word in levelRanks || digit.test(word))

  return vague && !named ? null : best
}

// bestRank is the most urgent of ranks, or null when none ranks.
function bestRank(ranks: Iterable<number | null>): number | null {
  let best: number | null = null

  for (const rank of ranks) {
    if (rank !== null && (best === null || rank < best)) {
      best = rank
    }
  }

  return best
}

// labelPriority is the most urgent priority an item's labels name, the labels the cards
// hide included, or null when none names one.
export function labelPriority(item: InboxItem): number | null {
  return bestRank((item.details?.labels ?? []).map((label) => priorityRank(label.name)))
}

// fieldPriority is the most urgent value of an item's Priority fields, its organization's
// issue field and each of its projects' (priorityFieldRule), or null when it has none, as
// a pull request never does.
export function fieldPriority(item: InboxItem): number | null {
  const d = item.details

  if (d === null) {
    return null
  }

  const fields = [...d.issue.fields, ...d.projects.flatMap((project) => project.fields)]

  return bestRank(fields.filter((f) => priorityFieldRule.test(f.name)).map((f) => priorityRank(f.value, true)))
}

// edgeRanks order whose move a card is, most pressing first: something waits on the user
// now, it is stuck, it is theirs, it is ready to ship, an agent is on it, it waits on
// others. none is a set-aside tab's, which a sorted card never has.
export const edgeRanks: Readonly<Record<Edge, number>> = {
  urgent: 0,
  blocked: 1,
  yours: 2,
  ready: 3,
  agent: 4,
  waiting: 5,
  none: 6,
}

// unranked is where an item with no priority on the basis comes: after every one with one.
const unranked = Number.MAX_SAFE_INTEGER

// rankOf reads an item's priority on a basis; whose move it is ranks every item alike, so
// the edge alone orders them.
const rankOf: Readonly<Record<PriorityBasis, (item: InboxItem) => number | null>> = {
  move: () => null,
  labels: labelPriority,
  field: fieldPriority,
}

// sortByPriority is the items most urgent first on basis: by whose move each card is
// (edgeOf), or by its priority labels or Priority field, then by whose move, the items with
// no priority there last. The sort is stable, so items alike keep the order they were
// given in. The items it was given are left as they were.
export function sortByPriority(
  items: readonly InboxItem[],
  basis: PriorityBasis,
  edgeOf: (item: InboxItem) => Edge,
): InboxItem[] {
  const read = rankOf[basis]
  const keyed = items.map((item) => ({ item, rank: read(item) ?? unranked, edge: edgeRanks[edgeOf(item)] }))

  keyed.sort((a, b) => a.rank - b.rank || a.edge - b.edge)

  return keyed.map((k) => k.item)
}

import { use } from 'react'

import { rowAutopilot } from '../lib/autopilot'
import type { InboxFilter } from '../lib/inboxFilter'
import { cardEdgeAt, type Edge } from '../lib/nextStep'
import {
  groupInbox,
  groupMatches,
  pinnedOrder,
  sortPinned,
  type GroupedInbox,
  type GroupedMatches,
  type PinnedOrder,
} from '../lib/pinnedGroup'
import { sessionsOf } from '../lib/sessions'
import type { TriagedInbox } from '../lib/triage'
import { useNowAs } from '../lib/useNow'
import type { AgentSession, AutopilotMatch, InboxItem, InboxOrder } from '../platform'
import { AutopilotRowsContext } from './autopilot/AutopilotChip'

export interface PinnedGroupInput {
  // triaged is the inbox sorted into its tabs, or null until it has loaded.
  triaged: TriagedInbox | null
  // filter is the inbox as the toolbar's query narrows it, or null.
  filter: InboxFilter | null
  // order is the stored inbox order, or null while it loads.
  order: InboxOrder | null
  // sessions are each item's agent sessions by itemKey, which a card's edge reads.
  sessions: ReadonlyMap<string, readonly AgentSession[]>
}

// PinnedGroup is the inbox with its Pinned group, as the inbox view shows it and its sheets
// step through it.
export interface PinnedGroup {
  // grouped is the inbox split into the group and the lists (groupInbox), and matches what
  // the filter leaves of each (groupMatches); null until the inbox loads, and while no
  // filter is on.
  grouped: GroupedInbox | null
  matches: GroupedMatches | null
  // order is how the group is sorted.
  order: PinnedOrder
  // all is every card of the group in its sort, and shown those the filter leaves, in the
  // same order.
  all: readonly InboxItem[]
  shown: readonly InboxItem[]
}

// noItems is an empty group, shared so it stays the same object.
const noItems: readonly InboxItem[] = []

// edgeWords names whose move each item's card is at now, "<id>:<edge>" each, space
// separated: a plain string, so a tick that changes no card's edge changes nothing.
function edgeWords(
  items: readonly InboxItem[],
  sessions: ReadonlyMap<string, readonly AgentSession[]>,
  chips: ReadonlyMap<number, AutopilotMatch> | undefined,
  now: Date,
): string {
  return items
    .map(
      (item) =>
        `${String(item.id)}:${cardEdgeAt(item, sessionsOf(sessions, item), rowAutopilot(chips?.get(item.id)), now)}`,
    )
    .join(' ')
}

// edgesFrom reads edgeWords back, each item's edge by its ID.
function edgesFrom(words: string): ReadonlyMap<number, Edge> {
  const out = new Map<number, Edge>()

  for (const word of words === '' ? [] : words.split(' ')) {
    const at = word.indexOf(':')

    out.set(Number(word.slice(0, at)), word.slice(at + 1) as Edge)
  }

  return out
}

// usePinnedGroup gathers the inbox's pinned cards into its Pinned group and sorts it. While
// the group is sorted by priority, it reads whose move each card is, as its card shows it,
// as a plain string of the clock (useNowAs), so a tick renders nothing unless a card's
// edge changes, and the rows' Autopilot, which the edge reads; sorted any other way, it
// reads neither, and a tick or an Autopilot update renders nothing at all.
export function usePinnedGroup({ triaged, filter, order, sessions }: PinnedGroupInput): PinnedGroup {
  const pinned = pinnedOrder(order)
  const byPriority = pinned.sort === 'priority'
  const chips = byPriority ? use(AutopilotRowsContext)?.chips : undefined
  const grouped = triaged === null ? null : groupInbox(triaged)
  const items = grouped?.pinned ?? noItems
  const words = useNowAs((now) => (byPriority ? edgeWords(items, sessions, chips, now) : ''))
  const edges = edgesFrom(words)
  const all = sortPinned(items, pinned, (item) => edges.get(item.id) ?? 'waiting')
  const matches = grouped === null ? null : groupMatches(grouped, filter)
  const matched = matches === null ? null : new Set(matches.pinned.map((item) => item.id))
  const shown = matched === null ? all : all.filter((item) => matched.has(item.id))

  return { grouped, matches, order: pinned, all, shown }
}

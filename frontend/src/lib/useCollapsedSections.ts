import { useState } from 'react'

import { getCollapsedSections, getPinnedCollapsed, setPinnedCollapsed, setSectionCollapsed } from '../platform'
import { logFailure, serial } from './call'
import type { InboxSection } from './pinnedGroup'
import { useQuery } from './useQuery'

// CollapsedSections is which inbox sections are collapsed, as the inbox was last left: the
// lists, and the Pinned group.
export interface CollapsedSections {
  // collapsed holds the collapsed sections. It is null until the stored state loads, so a
  // collapsed section never shows open first.
  collapsed: ReadonlySet<InboxSection> | null
  // setCollapsed collapses or opens a section, and stores the change for the next launch.
  setCollapsed: (section: InboxSection, collapsed: boolean) => void
}

// noneCollapsed is every section open, as a stored state that cannot be read shows.
const noneCollapsed: ReadonlySet<InboxSection> = new Set()

// readCollapsed reads the collapsed lists and whether the Pinned group is collapsed, both
// at once, so neither shows open first while the other loads.
async function readCollapsed(): Promise<ReadonlySet<InboxSection>> {
  const [lists, pinned] = await Promise.all([getCollapsedSections(), getPinnedCollapsed()])
  const out = new Set<InboxSection>(lists)

  if (pinned) {
    out.add('pinned')
  }

  return out
}

// useCollapsedSections loads which inbox sections are collapsed once, and stores each
// change. A section that cannot be read or stored still collapses for this session; the
// failure is only logged, since nothing else depends on it.
export function useCollapsedSections(): CollapsedSections {
  const stored = useQuery(readCollapsed, [], { log: 'could not read the collapsed inbox sections' })
  // queue stores the changes one at a time, so they reach the database in the order they
  // were made and a quick collapse and reopen never ends stored the wrong way round.
  const [queue] = useState(serial)
  const loaded = stored.data !== undefined || stored.error !== ''

  const setCollapsed = (section: InboxSection, on: boolean) => {
    stored.set((was) => {
      const next = new Set(was ?? noneCollapsed)

      if (on) {
        next.add(section)
      } else {
        next.delete(section)
      }

      return next
    })

    logFailure(
      queue(() => (section === 'pinned' ? setPinnedCollapsed(on) : setSectionCollapsed(section, on))),
      `could not store whether the ${section} section is collapsed`,
    )
  }

  return { collapsed: loaded ? (stored.data ?? noneCollapsed) : null, setCollapsed }
}

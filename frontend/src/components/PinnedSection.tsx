import { use, useId } from 'react'

import { rowAutopilot } from '../lib/autopilot'
import { formatCount } from '../lib/format'
import { worktreeOf } from '../lib/itemWorktrees'
import type { LaunchOptions } from '../lib/launch'
import { pinnedTitle, type PinnedOrder } from '../lib/pinnedGroup'
import { sessionsOf } from '../lib/sessions'
import type { TriageTab } from '../lib/triage'
import type { AgentSession, InboxItem, ItemResolution, PinnedSort, PriorityBasis, Worktree } from '../platform'
import { AutopilotRowsContext } from './autopilot/AutopilotChip'
import { FixesContext, rowFix, rowFixApproves } from './card/FixChip'
import { iconButtonClass } from './controls'
import { ChevronDownIcon } from './icons'
import type { EditActions } from './ItemMenu'
import { ItemRow } from './ItemRow'
import { FilterHides, ListHeader, listFrameClass, useRevealHighlight, type Reveal } from './ListSection'
import { PinnedSortControl } from './PinnedSortControl'
import { TabPanel, tabPanelId } from './Tabs'
import type { TriageActions } from './TriageControls'

// PinnedSectionOrder is how the group is sorted, and the calls that change it.
export interface PinnedSectionOrder extends PinnedOrder {
  onSortChange: (sort: PinnedSort) => void
  onBasisChange: (basis: PriorityBasis) => void
}

export interface PinnedSectionProps {
  // items are the group's cards as it shows them: the filter's matches while one is on, in
  // the group's sort (usePinnedGroup).
  items: readonly InboxItem[]
  // total counts every card in the group, whatever the filter leaves of it.
  total: number
  launch: LaunchOptions | null
  // resolutions holds each item's resolved launch settings by item ID, as they load.
  resolutions: ReadonlyMap<number, ItemResolution>
  // sessions holds each item's agent sessions, newest first, by itemKey.
  sessions: ReadonlyMap<string, readonly AgentSession[]>
  // worktrees holds each item's worktree, by itemKey.
  worktrees: ReadonlyMap<string, Worktree>
  triage: TriageActions
  edits?: EditActions
  collapsed: boolean
  onCollapse: (collapsed: boolean) => void
  onFilesSettings?: (() => void) | undefined
  // reveal is a pinned item to show, or null.
  reveal: Reveal | null
  order: PinnedSectionOrder
  // filtering says the inbox's filter is on; query is its words, and onClearFilter clears
  // it, for the line that ends a group the filter hides some of (FilterHides).
  filtering: boolean
  query?: string | undefined
  onClearFilter?: (() => void) | undefined
  // marks is what each card highlights in its title (see Highlight).
  marks?: string
  onFilterBy?: ((key: string, value: string) => void) | undefined
  // onOpen opens a card of the group in its sheet, which steps through the group.
  onOpen?: ((item: InboxItem, tab: TriageTab) => void) | undefined
}

// PinnedSection is the inbox's Pinned group, at its top: every pinned item in either
// list's own tab, pinned by the user, by a routine, or with its repository or org, framed
// and headed as a list is. Its one tab counts the group ("x of y" while the filter is on);
// its sort, at the right of its header, orders it in its own order, by priority, by
// repository, or by kind (PinnedSortControl); and the toggle beside it collapses it to its
// header, its rows then not rendered at all. Its cards are those of a list's own tab, with
// the same triage, edits, launches, sessions, and Autopilot chips.
//
// The group is hidden while it holds nothing, or while the filter matches none of it, but
// stays mounted, so it comes back as it was.
export function PinnedSection({
  items,
  total,
  launch,
  resolutions,
  sessions,
  worktrees,
  triage,
  edits,
  collapsed,
  onCollapse,
  onFilesSettings,
  reveal,
  order,
  filtering,
  query = '',
  onClearFilter,
  marks = '',
  onFilterBy,
  onOpen,
}: PinnedSectionProps) {
  const id = useId()
  const rows = use(AutopilotRowsContext)
  const fixes = use(FixesContext)
  const { panelRef, highlight } = useRevealHighlight(reveal, collapsed)
  const count = filtering ? `${formatCount(items.length)} of ${formatCount(total)}` : formatCount(total)

  return (
    <section
      aria-label={pinnedTitle}
      hidden={total === 0 || (filtering && items.length === 0)}
      className={listFrameClass}
    >
      <ListHeader
        baseId={id}
        title={pinnedTitle}
        value="inbox"
        onChange={() => {
          if (collapsed) {
            onCollapse(false)
          }
        }}
        collapsed={collapsed}
        tabs={[{ value: 'inbox', label: pinnedTitle, count, strong: true, filtered: filtering }]}
      >
        {!collapsed && (
          <PinnedSortControl
            sort={order.sort}
            onSortChange={order.onSortChange}
            basis={order.basis}
            onBasisChange={order.onBasisChange}
          />
        )}
        {/* A filtered group shows open whatever its stored state, so it has nothing to
            toggle until the filter is off. */}
        {!filtering && (
          <button
            type="button"
            aria-expanded={!collapsed}
            aria-controls={tabPanelId(id)}
            aria-label={`${collapsed ? 'Expand' : 'Collapse'} ${pinnedTitle}`}
            title={collapsed ? 'Expand' : 'Collapse'}
            onClick={() => {
              onCollapse(!collapsed)
            }}
            className={`${iconButtonClass} mr-1`}
          >
            <ChevronDownIcon className={`size-4 transition-transform ${collapsed ? '-rotate-90' : ''}`} />
          </button>
        )}
      </ListHeader>
      <TabPanel ref={panelRef} baseId={id} value="inbox" hidden={collapsed}>
        {!collapsed && (
          <>
            <ul className="@container">
              {items.map((item) => (
                <ItemRow
                  key={item.id}
                  item={item}
                  launch={launch}
                  resolution={resolutions.get(item.id) ?? null}
                  worktree={worktreeOf(worktrees, item)}
                  sessions={sessionsOf(sessions, item)}
                  tab="inbox"
                  triage={triage}
                  edits={edits}
                  onFilesSettings={onFilesSettings}
                  highlighted={item.id === highlight}
                  marks={marks}
                  onFilterBy={onFilterBy}
                  onOpen={onOpen}
                  autopilot={rowAutopilot(rows?.chips.get(item.id))}
                  fix={item.kind === 'pr' ? rowFix(fixes, item.repo, item.number) : ''}
                  fixApproves={item.kind === 'pr' && rowFixApproves(fixes, item.repo, item.number)}
                />
              ))}
            </ul>
            {filtering && (
              <FilterHides
                hidden={total - items.length}
                noun={['item', 'items']}
                query={query}
                onClear={onClearFilter}
              />
            )}
          </>
        )}
      </TabPanel>
    </section>
  )
}

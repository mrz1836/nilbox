import { use, useEffect, useEffectEvent, useId, useRef, useState, type ReactNode, type RefObject } from 'react'

import { rowAutopilot } from '../lib/autopilot'
import { counted, formatCount } from '../lib/format'
import type { FilteredList } from '../lib/inboxFilter'
import type { LaunchOptions } from '../lib/launch'
import { ofKind, shownItems, statusRanking } from '../lib/listOrder'
import { prefersReducedMotion } from '../lib/motion'
import { statusesOf } from '../lib/statusOrder'
import { isEmptyList, tabOf, triageTabs, type TriagedList, type TriageTab } from '../lib/triage'
import { worktreeOf } from '../lib/itemWorktrees'
import { sessionsOf } from '../lib/sessions'
import type { AgentSession, InboxItem, ItemResolution, ListKind, ListSort, Worktree } from '../platform'
import { AutopilotRowsContext } from './autopilot/AutopilotChip'
import { FixesContext, rowFix, rowFixApproves } from './card/FixChip'
import { iconButtonClass, inkLinkClass, quietButtonClass, Segmented, smallButtonClass } from './controls'
import { ArchiveIcon, ChevronDownIcon, ClockIcon, MuteIcon } from './icons'
import type { EditActions } from './ItemMenu'
import { ItemRow } from './ItemRow'
import { ListSortControl } from './ListSortControl'
import { TabPanel, tabPanelId, Tabs, type TabItem } from './Tabs'
import type { TriageActions } from './TriageControls'

// Reveal asks the inbox to show an item: its list opens at the item's tab, and its row
// scrolls into view, highlighted for a moment. seq tells one request from the next, so
// asking for the same item again shows it again.
export interface Reveal {
  id: number
  seq: number
}

// highlightMs is how long a revealed row stays highlighted.
const highlightMs = 2400

// RevealHighlight is a section's part in a reveal: the panel its rows are in, the row it
// highlights, or null, and the last reveal request it handled.
export interface RevealHighlight {
  panelRef: RefObject<HTMLDivElement | null>
  highlight: number | null
  seq: number
}

// useRevealHighlight shows a section's revealed row: a new request highlights its row, and
// onReveal hears it first, as the request arrives, so the section can turn to the tab that
// holds it; the section itself is opened by the inbox view. Once the section is open, the
// row scrolls into view, and the highlight fades. A request withdrawn, as leaving the inbox
// withdraws it, ends its highlight, so coming back to the section, kept as it was left,
// shows nothing again. The inbox's lists and its Pinned group share it.
export function useRevealHighlight(
  reveal: Reveal | null,
  collapsed: boolean,
  onReveal?: (id: number) => void,
): RevealHighlight {
  const panelRef = useRef<HTMLDivElement>(null)
  // revealed is the last reveal request handled, and highlight the row it highlights.
  const [revealed, setRevealed] = useState(0)
  const [highlight, setHighlight] = useState<number | null>(null)

  if (reveal !== null && reveal.seq !== revealed) {
    setRevealed(reveal.seq)
    onReveal?.(reveal.id)
    setHighlight(reveal.id)
  } else if (reveal === null && highlight !== null) {
    setHighlight(null)
  }

  useEffect(() => {
    if (highlight === null || collapsed) {
      return undefined
    }

    const row = panelRef.current?.querySelector(`[data-item-id="${String(highlight)}"]`)

    if (row instanceof HTMLElement && 'scrollIntoView' in row) {
      row.scrollIntoView({ block: 'center', behavior: prefersReducedMotion() ? 'auto' : 'smooth' })
    }

    const timer = setTimeout(() => {
      setHighlight(null)
    }, highlightMs)

    return () => {
      clearTimeout(timer)
    }
  }, [highlight, revealed, collapsed])

  return { panelRef, highlight, seq: revealed }
}

// countText is a tab's size, as "N of M" when GitHub matched more than it returned.
function countText(shown: number, total: number): string {
  return total > shown ? `${String(shown)} of ${String(total)}` : String(shown)
}

// tabNames name the tabs in the hint that points to the matches in another.
const tabNames: Readonly<Record<TriageTab, string>> = {
  inbox: 'the list',
  snoozed: 'Snoozed',
  dismissed: 'Dismissed',
  muted: 'Muted',
}

// emptyText is what an empty tab says.
function emptyText(tab: TriageTab, title: string): string {
  switch (tab) {
    case 'snoozed':
      return `Nothing snoozed. A snoozed item comes back to ${title} on its own when its time is up.`
    case 'dismissed':
      return 'Nothing dismissed. A dismissed item stays here until you restore it.'
    case 'muted':
      return 'Nothing muted. Mute a repository or an org from a card’s menu, or in Settings → Repositories, and its items wait here.'
    default:
      return 'Nothing here.'
  }
}

// compactLabel hides the words of the Snoozed, Dismissed, and Muted tabs, leaving their
// icons and counts, while the list's header is too narrow for them beside the kind switch
// and the sort: Yours, with both, needs about 55rem, and the window's narrowest leaves the
// header about 47rem at every text size. The tabs keep their names for assistive tech and
// as their tooltips.
const compactLabel = '@max-[60rem]:sr-only'

// setAsideIcons are the marks of the tabs a list sets items aside in.
const setAsideIcons = {
  Snoozed: <ClockIcon className="size-3.5" />,
  Dismissed: <ArchiveIcon className="size-3.5" />,
  Muted: <MuteIcon className="size-3.5" />,
} as const

// setAsideTab is a tab a list sets items aside in, after the list's own: Snoozed (a
// clock), Dismissed, or Muted, its count while it holds something, written as the list's
// own tab writes its count (countText), its words hidden where the header is narrow
// (compactLabel), and its count drawn as a filter's while one is on. Its tooltip is its
// name, or title, which names it and what its count counts, as the Security tab's do.
export function setAsideTab<T extends string>(
  value: T,
  label: keyof typeof setAsideIcons,
  count: number,
  filtered: boolean,
  title: string = label,
): TabItem<T> {
  return {
    value,
    label,
    count: count > 0 ? String(count) : '',
    icon: setAsideIcons[label],
    labelClassName: compactLabel,
    title,
    filtered,
  }
}

// listFrameClass is a list's frame: its tabs over its cards, in one bordered surface.
export const listFrameClass = 'rounded-lg border border-border bg-surface'

export interface ListHeaderProps<T extends string> {
  // baseId ties the tabs to the list's TabPanel; title names them.
  baseId: string
  title: string
  tabs: readonly TabItem<T>[]
  value: T
  onChange: (tab: T) => void
  // collapsed leaves off the rule under the header, which the list then ends with.
  collapsed?: boolean
  // lead is a control before the tabs, at the header's left: the Security tab's lens.
  lead?: ReactNode
  // children are the header's controls at its right: the kind, the sort, the toggle.
  children?: ReactNode
}

// ListHeader is a list's header: its tabs, the list's own first, then the tabs it sets
// items aside in (setAsideTab), and its controls at the right. The inbox's lists and the
// Security tab's alerts are headed by it.
export function ListHeader<T extends string>({
  baseId,
  title,
  tabs,
  value,
  onChange,
  collapsed = false,
  lead,
  children,
}: ListHeaderProps<T>) {
  return (
    <div className={`@container flex items-center gap-1 px-1.5 ${collapsed ? '' : 'border-b border-border'}`}>
      {lead}
      <Tabs
        baseId={baseId}
        label={title}
        value={value}
        onChange={onChange}
        tabs={tabs}
        className="flex flex-1 items-center gap-1"
        tabClassName="pt-2.5"
      />
      {children}
    </div>
  )
}

// ListNote is what a list's tab says in place of its cards: that it is empty, and what
// comes there.
export function ListNote({ children }: { children: ReactNode }) {
  return <p className="px-4 py-3 text-sm text-muted">{children}</p>
}

// Elsewhere is another tab that holds matches of the filter, for a tab that holds none.
export interface Elsewhere<T extends string> {
  tab: T
  name: string
  count: number
}

// NoMatchesHere says a tab holds no match of the filter, and points to the tabs that do
// ("2 in Snoozed"), each a click away.
export function NoMatchesHere<T extends string>({
  elsewhere,
  onSelect,
}: {
  elsewhere: readonly Elsewhere<T>[]
  onSelect: (tab: T) => void
}) {
  return (
    <p className="flex flex-wrap items-center gap-x-1.5 px-4 py-3 text-sm text-muted">
      No matches here
      {elsewhere.map((t) => (
        <span key={t.tab} className="flex items-center gap-1.5">
          <span aria-hidden="true">·</span>
          <button
            type="button"
            onClick={() => {
              onSelect(t.tab)
            }}
            className={`${inkLinkClass} font-medium`}
          >
            {formatCount(t.count)} in {t.name}
          </button>
        </span>
      ))}
    </p>
  )
}

// FilterHides ends a filtered tab that still shows some of its cards with how many more the
// filter hides there, the filter's own words, and a way to clear it, so a tab's "1 of 2"
// never leaves the rest to be hunted for. noun names one card and many. It says nothing
// while the filter hides nothing in the tab.
export function FilterHides({
  hidden,
  noun,
  query,
  onClear,
}: {
  hidden: number
  noun: readonly [one: string, many: string]
  query: string
  onClear: (() => void) | undefined
}) {
  if (hidden <= 0) {
    return null
  }

  return (
    <p
      data-filter-hides
      className="flex flex-wrap items-center gap-x-1.5 border-t border-border px-4 py-2 text-xs text-muted"
    >
      {`${counted(hidden, `more ${noun[0]}`, `more ${noun[1]}`)} ${hidden === 1 ? 'doesn’t' : 'don’t'} match “${query.trim()}”`}
      {onClear !== undefined && (
        <>
          <span aria-hidden="true">·</span>
          <button type="button" onClick={onClear} className={`${inkLinkClass} font-medium`}>
            Clear filter
          </button>
        </>
      )}
    </p>
  )
}

// NoMatches says that nothing a page lists matches the query, what the filter looks at
// (children), and offers to clear it. It sits at the top, where the eye already is.
export function NoMatches({
  query,
  onClear,
  children,
}: {
  query: string
  onClear: (() => void) | undefined
  children: ReactNode
}) {
  return (
    <div className="flex items-start gap-4 rounded-lg border border-border bg-surface px-4 py-3">
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium">No items match “{query.trim()}”</p>
        <p className="mt-0.5 text-xs text-muted">{children}</p>
      </div>
      {onClear !== undefined && (
        <button type="button" onClick={onClear} className={`${smallButtonClass} shrink-0`}>
          Clear filter
        </button>
      )}
    </div>
  )
}

// kindWords name the items a list shows only one kind of, for its empty tab.
const kindWords: Readonly<Record<Exclude<ListKind, 'all'>, string>> = {
  pr: 'pull requests',
  issue: 'issues',
}

// ListOrder is how a list orders its own tab, by newest activity, by repository or
// author, or by project status in the user's order, and which kind of item it shows there,
// and the calls that change them.
export interface ListOrder {
  sort: ListSort
  // stored is the user's order of status names (see statusOrder).
  stored: readonly string[]
  // kind is every item ('all'), or only the list's pull requests or its issues.
  kind: ListKind
  onSortChange: (sort: ListSort) => void
  onOrderChange: (order: readonly string[]) => void
  onKindChange: (kind: ListKind) => void
}

export interface ListSectionProps {
  title: string
  // triaged is the list sorted into its tabs.
  triaged: TriagedList
  launch: LaunchOptions | null
  // resolutions holds each item's resolved launch settings by item ID, as they load.
  resolutions: ReadonlyMap<number, ItemResolution>
  // sessions holds each item's agent sessions, newest first, by itemKey (see
  // itemSessions).
  sessions: ReadonlyMap<string, readonly AgentSession[]>
  // worktrees holds each item's worktree, from the Worktrees view's latest listing (see
  // itemWorktrees).
  worktrees: ReadonlyMap<string, Worktree>
  triage: TriageActions
  // edits is what each row's menu does beyond triage (see ItemMenu).
  edits?: EditActions
  collapsed: boolean
  onCollapse: (collapsed: boolean) => void
  onFilesSettings?: (() => void) | undefined
  // reveal is an item in this list to show, or null.
  reveal: Reveal | null
  // order is how the list's own tab is ordered.
  order: ListOrder
  // matched is what the inbox's filter leaves of each tab, while one is on; the list then
  // shows only those items, and hides itself when no tab has any. triaged stays whole,
  // for the statuses the list sorts by and for finding a revealed item's tab.
  matched?: FilteredList | undefined
  // query is the filter's words, and onClearFilter clears it, for the line that ends a tab
  // the filter hides some of (FilterHides).
  query?: string | undefined
  onClearFilter?: (() => void) | undefined
  // marks is what each card highlights in its title (see Highlight).
  marks?: string
  // onFilterBy adds a filter to the inbox's query, or takes it away, as a card's
  // repository, author, and labels do when clicked.
  onFilterBy?: ((key: string, value: string) => void) | undefined
  // onOpen opens a card of this list in its sheet (see ItemRow).
  onOpen?: ((item: InboxItem, tab: TriageTab) => void) | undefined
  // onTabChange hears each tab the user turns the list to, with the list's own section, for
  // the page to keep it in place should the layout above it change.
  onTabChange?: ((tab: TriageTab, section: HTMLElement | null) => void) | undefined
}

// ListSection is one inbox list as tabs: the list itself, then what was snoozed, what was
// dismissed, and what is in a muted repository or org, each with its count. The toggle at the right of its header
// collapses it to just the tabs, which keep their counts; a collapsed list's rows are not
// rendered at all. An open list can sort whichever tab it shows by that tab's own order,
// repository, or author, and by project status while the tab's items are in GitHub
// projects (ListSortControl), left of the toggle; its one sort applies to every tab. A
// list that holds both pull requests and issues can show only one kind on its own tab,
// left of that, its count then reading "N of M". Where the header is too narrow for all of it, the Snoozed, Dismissed, and Muted
// tabs show only their icons and counts (compactLabel).
//
// A list with nothing in any of its tabs is hidden but stays mounted, and comes back on its
// own tab once something arrives.
//
// While the inbox is filtered, each tab shows only its matching items, in its own order,
// and counts them; a tab with none points to the tabs that have some, and a tab with some
// ends by saying how many more the filter hides there (FilterHides). A list with no match
// anywhere is hidden the same way, so it comes back as it was.
//
// The list is a container its cards narrow with (@container), and it reads where the
// routines stand on each item for its card (rowAutopilot), and what a fix pass on it says
// (rowFix) and whether it recommends approving (rowFixApproves), each as a plain value, so
// an Autopilot update, or a pass's, renders only the cards it changes.
export function ListSection({
  title,
  triaged,
  launch,
  resolutions,
  worktrees,
  sessions,
  triage,
  edits,
  collapsed,
  onCollapse,
  onFilesSettings,
  reveal,
  order,
  matched,
  query = '',
  onClearFilter,
  marks = '',
  onFilterBy,
  onOpen,
  onTabChange,
}: ListSectionProps) {
  const id = useId()
  const sectionRef = useRef<HTMLElement>(null)
  const rows = use(AutopilotRowsContext)
  const fixes = use(FixesContext)
  const [tab, setTab] = useState<TriageTab>('inbox')
  // A tab can sort by project status; the statuses are those of its items, and the order
  // the user's, with each status they haven't placed placed by its name.
  const statuses = statusesOf(triaged[tab])
  const ranked = statusRanking(triaged[tab], order.stored)
  const shown = matched ?? triaged
  // The sheets step through the cards in this same order (shownItems).
  const items = shownItems(triaged, tab, matched, order)
  const filtering = matched !== undefined
  // empty says the whole list holds nothing, whatever the filter leaves of it.
  const empty = isEmptyList(triaged)
  // elsewhere are the other tabs that hold matches, for a tab that holds none.
  const elsewhere = filtering ? triageTabs.filter((t) => t !== tab && matched[t].length > 0) : []
  // The sort shows on every tab of an open list, whatever it holds, so it never comes and
  // goes as items do.
  const sortable = !collapsed
  // The kind narrows every tab of the list, and its switch shows on any tab that holds both
  // kinds, or while it shows only one, so it can always be turned back; narrowed says it
  // shows only one.
  const narrowed = order.kind !== 'all'
  const bothKinds = triaged[tab].some((i) => i.kind === 'pr') && triaged[tab].some((i) => i.kind === 'issue')
  const kindable = !collapsed && (bothKinds || narrowed)
  // A new request to show an item turns to the tab that holds it.
  const { panelRef, highlight, seq } = useRevealHighlight(reveal, collapsed, (shownId) => {
    setTab(tabOf(triaged, shownId) ?? 'inbox')
  })

  // A list that empties goes back to its own tab, so what arrives later shows there rather
  // than behind an empty Dismissed or Snoozed.
  if (empty && tab !== 'inbox') {
    setTab('inbox')
  }

  // A card asked for that the list's kind leaves out, as one a notification opens, shows
  // every item again, so its row is there to see.
  const showRevealed = useEffectEvent((id: number) => {
    const card = triageTabs.flatMap((t) => triaged[t]).find((i) => i.id === id)

    if (card !== undefined && narrowed && card.kind !== order.kind) {
      order.onKindChange('all')
    }
  })

  useEffect(() => {
    if (highlight !== null) {
      showRevealed(highlight)
    }
  }, [highlight, seq])

  // select shows a tab; choosing a tab of a collapsed list opens the list to show it.
  const select = (t: TriageTab) => {
    onTabChange?.(t, sectionRef.current)
    setTab(t)

    if (collapsed) {
      onCollapse(false)
    }
  }

  const listCount =
    filtering || narrowed
      ? `${formatCount(ofKind(shown.inbox, order.kind).length)} of ${formatCount(triaged.inbox.length)}`
      : countText(triaged.inbox.length, triaged.total)

  return (
    <section
      ref={sectionRef}
      aria-label={title}
      hidden={empty || (filtering && triageTabs.every((t) => matched[t].length === 0))}
      className={listFrameClass}
    >
      <ListHeader
        baseId={id}
        title={title}
        value={tab}
        onChange={select}
        collapsed={collapsed}
        tabs={[
          { value: 'inbox', label: title, count: listCount, strong: true, filtered: filtering || narrowed },
          setAsideTab<TriageTab>('snoozed', 'Snoozed', ofKind(shown.snoozed, order.kind).length, filtering || narrowed),
          setAsideTab<TriageTab>(
            'dismissed',
            'Dismissed',
            ofKind(shown.dismissed, order.kind).length,
            filtering || narrowed,
          ),
          setAsideTab<TriageTab>('muted', 'Muted', ofKind(shown.muted, order.kind).length, filtering || narrowed),
        ]}
      >
        {kindable && (
          <Segmented<ListKind>
            label={`Show in ${title}`}
            size="sm"
            value={order.kind}
            options={[
              { value: 'all', label: 'All', title: 'Pull requests and issues' },
              { value: 'pr', label: 'PRs', title: 'Only pull requests' },
              { value: 'issue', label: 'Issues', title: 'Only issues' },
            ]}
            onChange={order.onKindChange}
          />
        )}
        {sortable && (
          <ListSortControl
            title={title}
            tab={tab}
            sort={order.sort}
            onSortChange={order.onSortChange}
            statuses={statuses}
            order={ranked}
            customized={order.stored.length > 0}
            onOrderChange={order.onOrderChange}
          />
        )}
        {/* A filtered list shows open whatever its stored state, so it has nothing to
            toggle until the filter is off. */}
        {!filtering && (
          <button
            type="button"
            aria-expanded={!collapsed}
            aria-controls={tabPanelId(id)}
            aria-label={`${collapsed ? 'Expand' : 'Collapse'} ${title}`}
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
      <TabPanel ref={panelRef} baseId={id} value={tab} hidden={collapsed}>
        {collapsed ? null : items.length === 0 && filtering ? (
          <NoMatchesHere
            elsewhere={elsewhere.map((t) => ({ tab: t, name: tabNames[t], count: matched[t].length }))}
            onSelect={select}
          />
        ) : items.length === 0 && order.kind !== 'all' && (tab === 'inbox' || shown[tab].length > 0) ? (
          <p className="flex flex-wrap items-center gap-x-1.5 px-4 py-3 text-sm text-muted">
            No {kindWords[order.kind]} here.
            <button
              type="button"
              onClick={() => {
                order.onKindChange('all')
              }}
              className={quietButtonClass}
            >
              Show all
            </button>
          </p>
        ) : items.length === 0 ? (
          <ListNote>{emptyText(tab, title)}</ListNote>
        ) : (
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
                  tab={tab}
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
            {/* The list's tail is always there, holding the filter's note as it comes and
                goes, so the rows' <ul> never turns last of its parent: the app's WebKit
                restyles every element inside one whose :last-child changes, every row
                (docs/performance/security-tab.md). */}
            <div>
              {filtering && (
                <FilterHides
                  hidden={triaged[tab].length - matched[tab].length}
                  noun={['item', 'items']}
                  query={query}
                  onClear={onClearFilter}
                />
              )}
            </div>
          </>
        )}
      </TabPanel>
    </section>
  )
}

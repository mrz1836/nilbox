import { cardRepo } from '../lib/finish'
import { useState } from 'react'

import { ruleFor } from '../lib/repoRules'
import type { RowWork, StartWork } from '../lib/rowWork'
import { capitalize, formatWhen } from '../lib/time'
import {
  isPinned,
  isPinnedItself,
  snoozeChoices,
  snoozeEnd,
  snoozeLength,
  snoozeShort,
  type TriageTab,
} from '../lib/triage'
import { useClock, useNowAs } from '../lib/useNow'
import { openExternal, type InboxItem, type RepoRule, type RepoRules } from '../platform'
import { ghostButtonClass } from './controls'
import {
  ArchiveIcon,
  ChevronDownIcon,
  ClockIcon,
  MuteIcon,
  PinIcon,
  RefreshIcon,
  ResetIcon,
  SlidersIcon,
} from './icons'
import { MenuButton, type MenuItem } from './Menu'

// TriageActions are what the rows' triage controls do; the inbox shares one set across
// every row.
export interface TriageActions {
  // snoozeDays is the Snooze button's length, from the settings.
  snoozeDays: number
  onDismiss: (item: InboxItem) => void
  onSnooze: (item: InboxItem, days: number) => void
  // onRestore brings back a snoozed or dismissed item.
  onRestore: (item: InboxItem) => void
  // onPin moves an item into the inbox's Pinned group, and onUnpin puts it back in its list.
  onPin: (item: InboxItem) => void
  onUnpin: (item: InboxItem) => void
  // onRefresh reads one item from GitHub again, and settles once the inbox shows it. It
  // reports its own failures, so it never rejects.
  onRefresh: (item: InboxItem) => Promise<void>
  // onChangeDefault opens the snooze settings: the Snooze button's length and what
  // wakes a snooze early.
  onChangeDefault: () => void
  // repoRules are the pinned and muted repositories and orgs, from the settings, and
  // onRepoRule sets the rule of a target ("owner" or "owner/name"), '' to take it off;
  // onRepoRuleSettings opens them in Settings → Repositories.
  repoRules: RepoRules
  onRepoRule: (target: string, rule: RepoRule) => void
  onRepoRuleSettings: () => void
  // onMarkRead marks an item read, as opening it on GitHub does too, and onMarkUnread
  // marks it unread, each on this Mac alone; each shows at once and reports its own
  // failure.
  onMarkRead: (item: InboxItem) => void
  onMarkUnread: (item: InboxItem) => void
}

// openOnGitHub opens an item on GitHub from its card, which counts as seeing it: the item
// is marked read, whatever Settings → Cards' Unread dots says.
export function openOnGitHub(item: InboxItem, triage: TriageActions | undefined): void {
  openExternal(item.url)
  triage?.onMarkRead(item)
}

// mutedTarget is the target whose rule mutes an item: its repository's own, or its org's,
// as the settings say, else the repository, when the settings haven't caught up with the
// inbox yet.
export function mutedTarget(item: InboxItem, rules: RepoRules): string {
  const applied = ruleFor(rules, cardRepo(item))

  return applied.rule === 'muted' ? applied.target : cardRepo(item)
}

// pinnedTarget is the target whose rule pins an item, as mutedTarget finds a mute's.
export function pinnedTarget(item: InboxItem, rules: RepoRules): string {
  const applied = ruleFor(rules, cardRepo(item))

  return applied.rule === 'pinned' ? applied.target : cardRepo(item)
}

export interface TriageControlsProps {
  item: InboxItem
  // tab is the list tab the row is in, which decides the controls it gets.
  tab: TriageTab
  actions: TriageActions
  // work is what the row is doing with GitHub, and start begins more (see rowWork); the
  // Refresh button shares them with the row's menu.
  work: RowWork
  start: StartWork
  // mode is where the controls sit: a row of today's inbox (row, the default), or the
  // triage group a Signal card shows over its state column while the pointer is on it
  // (card), whose primary button already brings a set-aside item back.
  mode?: 'row' | 'card'
}

// hoverClass shows a card's quiet controls while the card is lit (card-lit in index.css:
// the pointer on it, keyboard focus in it, or a menu or panel it opened open), and while it
// is busy with GitHub, so a refresh or an edit under way stays in sight. It sits on a
// wrapper, since the buttons' own transition is for color.
export function hoverClass(work: RowWork): string {
  return `flex items-center gap-0.5 transition-opacity card-lit:opacity-100 ${work === null ? 'opacity-0' : 'opacity-100'}`
}

// ghostShape is ghostButtonClass without its text color, for a pin in the accent color.
const ghostShape =
  'inline-flex h-7 items-center gap-1 rounded-md px-1.5 text-xs font-medium transition-colors hover:bg-raised aria-expanded:bg-raised'

// DefaultTag marks the Snooze button's own length in the menu.
function DefaultTag() {
  return (
    <>
      <span className="sr-only">, </span>
      <span className="rounded border border-border px-1 text-badge leading-4 font-medium tracking-wide uppercase">
        Default
      </span>
    </>
  )
}

// SnoozeEnd says when a snooze of days started now would end, kept current while the
// menu that shows it is open.
function SnoozeEnd({ days }: { days: number }) {
  return useNowAs((now) => capitalize(formatWhen(now, snoozeEnd(now, days))))
}

// SnoozeChoice is what a snooze offers, for an item or anything else set aside the same
// way (the Security tab's cards and alerts): the Snooze button's own length, what a
// snooze of days does, and the snooze settings.
export interface SnoozeChoice {
  snoozeDays: number
  onSnooze: (days: number) => void
  onChangeDefault: () => void
}

// snoozeMenu are the snooze lengths, each with when it would end and the Snooze button's
// own length marked, then the snooze settings. They are built only as a menu opens; each
// one's end follows the clock while it is open.
export function snoozeMenu({ snoozeDays, onSnooze, onChangeDefault }: SnoozeChoice): MenuItem[] {
  return [
    ...snoozeChoices.map((days) => ({
      label: snoozeLength(days),
      hint: (
        <>
          <SnoozeEnd days={days} />
          {days === snoozeDays && <DefaultTag />}
        </>
      ),
      onSelect: () => {
        onSnooze(days)
      },
    })),
    {
      label: 'Snooze settings…',
      icon: <SlidersIcon className="size-3.5 text-muted" />,
      divided: true,
      onSelect: onChangeDefault,
    },
  ]
}

// snoozeOf is an item's snooze choice, from the rows' triage actions.
function snoozeOf(item: InboxItem, actions: TriageActions): SnoozeChoice {
  return {
    snoozeDays: actions.snoozeDays,
    onSnooze: (days) => {
      actions.onSnooze(item, days)
    },
    onChangeDefault: actions.onChangeDefault,
  }
}

// snoozeItems are the snooze lengths an item can be snoozed for (snoozeMenu).
export function snoozeItems(item: InboxItem, actions: TriageActions): MenuItem[] {
  return snoozeMenu(snoozeOf(item, actions))
}

// PinButton pins an item into the inbox's Pinned group, or, on a pinned item, marks it in
// the accent color and unpins it, back to its list. An item pinned only with its repository or org gets a mark
// that says so instead: a row doesn't unpin a whole repository.
function PinButton({ item, actions }: { item: InboxItem; actions: TriageActions }) {
  const pinned = isPinnedItself(item)

  if (!pinned && isPinned(item)) {
    const label = `Pinned with ${pinnedTarget(item, actions.repoRules)}`

    return (
      <span
        role="img"
        aria-label={label}
        title={`${label}: unpin it from the card’s menu or in Settings → Repositories`}
        className={`${ghostShape} text-accent hover:bg-transparent`}
      >
        <PinIcon filled className="size-3.5" />
      </span>
    )
  }

  return (
    <button
      type="button"
      aria-label={pinned ? 'Unpin' : 'Pin to top'}
      title={pinned ? 'Pinned: click to unpin it, back to its list' : 'Pin it to Pinned, at the top of the inbox'}
      onClick={() => {
        if (pinned) {
          actions.onUnpin(item)
        } else {
          actions.onPin(item)
        }
      }}
      className={pinned ? `${ghostShape} text-accent` : ghostButtonClass}
    >
      <PinIcon filled={pinned} className="size-3.5" />
    </button>
  )
}

// SnoozeSplit is the Snooze split button: the Snooze button's own length in one click,
// with the arrow for another length (snoozeMenu). Each half draws its focus ring inside
// itself, so the ring follows that half's shape rather than crossing the other. what names
// what it snoozes, for a screen reader, where the button alone wouldn't say ("Snooze #3 for
// 3 days"); an inbox card's says nothing more.
export function SnoozeSplit({ snooze, what = '' }: { snooze: SnoozeChoice; what?: string }) {
  const clock = useClock()
  // pointedAt is when the pointer or focus last reached the Snooze button, whose tooltip
  // says when a snooze from then would end. It is worked out only then, so the rows
  // have nothing to render as the clock moves on.
  const [pointedAt, setPointedAt] = useState<Date | null>(null)
  const { snoozeDays } = snooze
  const length = snoozeLength(snoozeDays)
  const named = what === '' ? '' : ` ${what}`
  const snoozeTitle =
    pointedAt === null
      ? `Snooze for ${length}`
      : `Snooze for ${length}: back ${formatWhen(pointedAt, snoozeEnd(pointedAt, snoozeDays))}`

  const point = () => {
    setPointedAt(clock.getSnapshot())
  }

  return (
    <div className="flex items-center">
      <button
        type="button"
        aria-label={`Snooze${named} for ${length}`}
        title={snoozeTitle}
        onPointerEnter={point}
        onFocus={point}
        onClick={() => {
          snooze.onSnooze(snoozeDays)
        }}
        className={`${ghostButtonClass} rounded-r-none pr-1 focus-visible:-outline-offset-2`}
      >
        <ClockIcon className="size-3.5" />
        {snoozeShort(snoozeDays)}
      </button>
      <MenuButton
        label={`Snooze${named} for…`}
        title="Snooze for another length"
        heading="Snooze until"
        items={() => snoozeMenu(snooze)}
        className={`${ghostButtonClass} rounded-l-none px-1 focus-visible:-outline-offset-2`}
      >
        <ChevronDownIcon className="size-3" />
      </MenuButton>
    </div>
  )
}

// DismissButton hides what it dismisses until the user restores it: an item, or, with what
// and title, anything else set aside the same way.
export function DismissButton({
  onDismiss,
  what = '',
  title = 'Dismiss: hide it until you restore it',
}: {
  onDismiss: () => void
  what?: string
  title?: string
}) {
  return (
    <button
      type="button"
      aria-label={what === '' ? 'Dismiss' : `Dismiss ${what}`}
      title={title}
      onClick={onDismiss}
      className={ghostButtonClass}
    >
      <ArchiveIcon className="size-3.5" />
    </button>
  )
}

// BringBackAction is how a set-aside tab brings an item back: the button's words, its
// accessible name, its tooltip, and what it does.
export interface BringBackAction {
  label: string
  name: string
  title: string
  run: () => void
}

// bringBack is the action of the tab an item is set aside in: Unsnooze or Restore, which
// put it back in the list, or, in the Muted tab, Unmute, which unmutes the repository or
// org that mutes it.
export function bringBack(item: InboxItem, tab: Exclude<TriageTab, 'inbox'>, actions: TriageActions): BringBackAction {
  if (tab === 'muted') {
    const target = mutedTarget(item, actions.repoRules)

    return {
      label: 'Unmute',
      name: `Unmute ${target}`,
      title: `Unmute ${target}: its items go back to the lists`,
      run: () => {
        actions.onRepoRule(target, '')
      },
    }
  }

  const snoozed = tab === 'snoozed'
  const label = snoozed ? 'Unsnooze' : 'Restore'

  return {
    label,
    name: label,
    title: snoozed ? 'End the snooze and put it back in the list now' : 'Put it back in the list',
    run: () => {
      actions.onRestore(item)
    },
  }
}

// BringBackButton is the button that brings back what a set-aside tab holds: Unsnooze or
// Restore, with its accessible name where the words alone don't say what (an alert's), or
// Unmute with its mute's mark.
export function BringBackButton({
  label,
  name,
  title,
  muted = false,
  onClick,
}: {
  label: string
  name?: string | undefined
  title: string
  muted?: boolean
  onClick: () => void
}) {
  return (
    <button type="button" aria-label={name} title={title} onClick={onClick} className={ghostButtonClass}>
      {muted ? <MuteIcon className="size-3.5" /> : <ResetIcon className="size-3.5" />}
      {label}
    </button>
  )
}

// BringBack is the one button of the tabs an item is set aside in, always shown, since
// bringing items back is what those tabs are for (bringBack). A pinned item's pin sits
// beside it.
function BringBack({
  item,
  tab,
  actions,
}: {
  item: InboxItem
  tab: Exclude<TriageTab, 'inbox'>
  actions: TriageActions
}) {
  const action = bringBack(item, tab, actions)

  return (
    <div className="flex items-center gap-0.5 self-center">
      <BringBackButton
        label={action.label}
        name={tab === 'muted' ? action.name : undefined}
        title={action.title}
        muted={tab === 'muted'}
        onClick={action.run}
      />
      {isPinned(item) && <PinButton item={item} actions={actions} />}
    </div>
  )
}

// TriageControls are a row's quiet triage buttons. In a list's inbox tab they are
// Refresh (this item alone, from GitHub), the Snooze split button (the default length in
// one click, with the arrow for another), Dismiss, and Pin, shown while the card is lit
// (hoverClass), so the cards stay clean, and while a refresh runs. A pinned item's pin is
// always shown, filled, and unpins it. In the Snoozed, Dismissed, and Muted tabs they are
// the one button that brings it back (BringBack). In a card's mode every button shows only
// while the card is lit, a pinned item's pin too, since the card marks a pinned item
// before its title, and an item pinned only with its repository or org has no pin here at
// all: the card's mark says so, and a card doesn't unpin a repository. In the set-aside
// tabs the card's primary brings the item back, so its triage is Pin or Unpin alone.
export function TriageControls({ item, tab, actions, work, start, mode = 'row' }: TriageControlsProps) {
  const hover = hoverClass(work)
  const card = mode === 'card'
  // pin is the pin button, but none on a card for an item pinned only by a rule.
  const pin = card && isPinned(item) && !isPinnedItself(item) ? null : <PinButton item={item} actions={actions} />

  if (tab !== 'inbox') {
    return card ? (
      pin !== null && <div className={`${hover} self-center`}>{pin}</div>
    ) : (
      <BringBack item={item} tab={tab} actions={actions} />
    )
  }

  const refreshing = work === 'refresh'

  const refresh = () => {
    start('refresh', () => actions.onRefresh(item))
  }

  return (
    <div className="flex items-center gap-0.5 self-center">
      <div className={hover}>
        <button
          type="button"
          aria-label="Refresh from GitHub"
          title="Refresh this item from GitHub, without refreshing the rest of the inbox"
          disabled={work !== null}
          onClick={refresh}
          className={`${ghostButtonClass} disabled:cursor-default`}
        >
          <RefreshIcon className={`size-3.5 ${refreshing ? 'motion-safe:animate-spin' : ''}`} />
        </button>
        <SnoozeSplit snooze={snoozeOf(item, actions)} />
        <DismissButton
          onDismiss={() => {
            actions.onDismiss(item)
          }}
        />
      </div>
      {/* A pinned item's pin shows without hovering, to mark it and unpin it, except on a
          card, whose title line marks it. */}
      {pin !== null && <div className={isPinned(item) && !card ? 'flex' : hover}>{pin}</div>}
    </div>
  )
}

export interface SheetTriageProps {
  item: InboxItem
  // tab is the list tab the card is in now, which decides the buttons it gets.
  tab: TriageTab
  actions: TriageActions
}

// SheetTriage is the card's triage in a sheet's header, the row's buttons always shown: in
// the inbox tab the Snooze split button, Dismiss, and Pin, and in the tabs an item is set
// aside in, the one that brings it back. The sheet reads the card from GitHub itself, so it
// has no Refresh of the row's.
export function SheetTriage({ item, tab, actions }: SheetTriageProps) {
  if (tab !== 'inbox') {
    return <BringBack item={item} tab={tab} actions={actions} />
  }

  return (
    <div className="flex items-center gap-0.5">
      <SnoozeSplit snooze={snoozeOf(item, actions)} />
      <DismissButton
        onDismiss={() => {
          actions.onDismiss(item)
        }}
      />
      <PinButton item={item} actions={actions} />
    </div>
  )
}

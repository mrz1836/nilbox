import type { ReactNode } from 'react'

import type { Edge } from '../../lib/nextStep'
import type { Tone } from '../../lib/tone'
import { formatAgo, formatFull, formatWhen } from '../../lib/time'
import { isPinnedItself, type TriageTab } from '../../lib/triage'
import { useNowAs } from '../../lib/useNow'
import type { InboxItem, RepoRules } from '../../platform'
import { useMarkedBy, useRoutineName } from '../autopilot/AutopilotChip'
import { ArchiveIcon, AutopilotIcon, ClockIcon, PinIcon } from '../icons'
import { pinnedTarget } from '../TriageControls'

// The parts both of a card's densities share: the edge's color, the repository and author
// that filter the inbox, the pin and the unread dot beside the title, and the story of a
// set-aside card.

// tagClass is a status tag: weight and color mark it, with no pill around it.
export const tagClass = 'shrink-0 text-caption leading-4 font-medium'

export interface FilterTextProps {
  // filterKey and value are the filter the text adds, as in repo and its name; name
  // says what it is, as in "repository".
  filterKey: string
  value: string
  name: string
  onFilterBy: ((key: string, value: string) => void) | undefined
  // full is what the text stands for, in its tooltip, and children what the card says,
  // such as "you" for the user's own login; both default to value.
  full?: string
  children?: ReactNode
}

// FilterText is a card's repository or author: plain text, or plain text under a quiet
// button laid over it that filters the inbox by it. The text stays out of the button so a
// line that ends in an ellipsis can cut it like the rest of the line: a button is one box
// to its line, which the ellipsis never cuts, only hides whole, leaving a gap as wide as
// the text it held.
export function FilterText({ filterKey, value, name, onFilterBy, full = value, children = value }: FilterTextProps) {
  if (onFilterBy === undefined) {
    return full === value ? children : <span title={full}>{children}</span>
  }

  return (
    <span data-filter-text className="relative hover:text-text hover:underline">
      <span aria-hidden="true">{children}</span>
      <button
        type="button"
        aria-label={`Filter by ${name} ${full}`}
        title={`Filter by ${name} ${full}`}
        onClick={() => {
          onFilterBy(filterKey, value)
        }}
        className="absolute inset-0 rounded-sm"
      />
    </span>
  )
}

// ByRoutine names the Autopilot routine that set an item aside, after what it did: "by ⚡
// Snooze passing bot PRs".
function ByRoutine({ id }: { id: number }) {
  const name = useRoutineName(id)

  return (
    <>
      {' by '}
      <AutopilotIcon className="inline size-3 align-[-0.125rem]" />
      <span className="sr-only">the routine </span>
      <span className="inline-block max-w-48 truncate align-bottom">{name}</span>
    </>
  )
}

// toneChipTints are each tone's chip, spelled out in full so Tailwind finds them.
const toneChipTints: Readonly<Record<Tone, string>> = {
  accent: 'border-accent/45 bg-accent/10 text-accent',
  info: 'border-info/45 bg-info/10 text-info',
  success: 'border-success/45 bg-success/10 text-success',
  warning: 'border-warning/45 bg-warning/10 text-warning',
  caution: 'border-caution/45 bg-caution/10 text-caution',
  danger: 'border-danger/45 bg-danger/10 text-danger',
  muted: 'border-border bg-raised text-muted',
}

// ToneChip is a card's chip after its title's line, in a tone: a pill of small words, an
// icon before them when it has one, with its tooltip. The inbox card's auto-merge chip and
// the Security tab's chips (a secret's validity, where it leaked, development only, a
// severity) are drawn with it.
export function ToneChip({ tone, title, children }: { tone: Tone; title?: string | undefined; children: ReactNode }) {
  return (
    <span
      title={title}
      className={`inline-flex shrink-0 items-center gap-1 rounded-full border px-1.5 py-px text-caption leading-4 font-medium whitespace-nowrap ${toneChipTints[tone]}`}
    >
      {children}
    </span>
  )
}

// cardRowClass is a comfortable card's own box, the inbox's (ItemRow) and the Security tab's:
// the item-row the busy fade in index.css follows, the group its lit controls follow, and the
// grid of its edge, its picture, its two lines, its state column, and its action column,
// their widths the --card-state, --card-actions, and --card-primary properties, which the
// list's @container narrows.
export const cardRowClass =
  'item-row group relative grid grid-cols-[0.1875rem_1.875rem_minmax(0,1fr)_var(--card-state)_var(--card-actions)] items-center gap-x-3.5 border-b border-border py-3 pr-4 transition-colors [--card-actions:20.75rem] [--card-primary:5.625rem] [--card-state:8.25rem] last:border-b-0 hover:bg-raised/40 data-highlighted:bg-accent/10 @max-5xl:[--card-actions:16.875rem] @max-4xl:[--card-state:4.75rem] @max-3xl:[--card-actions:10.75rem] @max-3xl:[--card-primary:auto] @max-xl:grid-cols-[0.1875rem_1.875rem_minmax(0,1fr)_var(--card-actions)]'

// SetAside is what a card in the Snoozed or Dismissed tab says of its triage: when it comes
// back, when it was dismissed, and the routine that did it (0 for the user): an inbox
// item's, or a Security card's.
export type SetAside = Pick<InboxItem, 'snoozedUntil' | 'dismissedAt' | 'setAsideBy'>

// SnoozedTag says when a snoozed item comes back, and which routine snoozed it, when one did,
// or what it was snoozed with (withName, as a repository snoozed whole).
function SnoozedTag({ item, withName, className }: { item: SetAside; withName: string; className: string }) {
  const back = useNowAs((now) => formatWhen(now, new Date(item.snoozedUntil)))
  const by = useMarkedBy(item.setAsideBy)
  const name = useRoutineName(by)
  const until = formatFull(item.snoozedUntil)

  if (withName !== '') {
    return (
      <span title={`Snoozed with ${withName} until ${until}`} className={className}>
        <ClockIcon className="size-3 shrink-0" />
        <span className="truncate">
          With {withName} · back {back}
        </span>
      </span>
    )
  }

  if (by > 0) {
    return (
      <span title={`Snoozed by the routine ${name} until ${until}`} className={className}>
        <ClockIcon className="size-3 shrink-0" />
        <span className="truncate">
          Snoozed
          <ByRoutine id={by} /> · back {back}
        </span>
      </span>
    )
  }

  return (
    <span title={`Snoozed until ${until}`} className={className}>
      <ClockIcon className="size-3" />
      Back {back}
    </span>
  )
}

// DismissedTag says how long ago an item was dismissed, and by which routine, when one
// did, or what it was dismissed with (withName, as a repository dismissed whole).
function DismissedTag({ item, withName, className }: { item: SetAside; withName: string; className: string }) {
  const ago = useNowAs((now) => formatAgo(now, item.dismissedAt))
  const by = useMarkedBy(item.setAsideBy)
  const name = useRoutineName(by)
  const when = formatFull(item.dismissedAt)

  if (withName !== '') {
    return (
      <span title={`Dismissed with ${withName}, ${when}`} className={className}>
        <ArchiveIcon className="size-3 shrink-0" />
        <span className="truncate">
          Dismissed with {withName} · {ago}
        </span>
      </span>
    )
  }

  if (by > 0) {
    return (
      <span title={`Dismissed by the routine ${name}, ${when}`} className={className}>
        <ArchiveIcon className="size-3 shrink-0" />
        <span className="truncate">
          Dismissed
          <ByRoutine id={by} /> · {ago}
        </span>
      </span>
    )
  }

  return (
    <span title={`Dismissed ${when}`} className={className}>
      <ArchiveIcon className="size-3" />
      Dismissed {ago}
    </span>
  )
}

// TriageTag is the story of a card in the Snoozed or Dismissed tab: when the item comes
// back, or how long ago it was dismissed, and which routine did it, when one did, until
// the user changes it. Each tag reads the clock itself, so a tick renders a tag only when
// its words change. While Autopilot (beta) is off, no tag names a routine (useMarkedBy).
// withName names what the item was set aside with, as the Security tab's repository set
// aside whole, which the tag says in place of a routine; '' for none.
export function TriageTag({ item, tab, withName = '' }: { item: SetAside; tab: TriageTab; withName?: string }) {
  const quiet = `${tagClass} relative z-10 inline-flex min-w-0 items-center gap-1 text-muted`

  return tab === 'snoozed' ? (
    <SnoozedTag item={item} withName={withName} className={quiet} />
  ) : (
    <DismissedTag item={item} withName={withName} className={quiet} />
  )
}

// PinGlyph marks a pinned card before its title: pinned by the user, by a routine, or with
// its repository or org, which the card's menu or Settings unpins.
export function PinGlyph({ item, rules }: { item: InboxItem; rules: RepoRules | undefined }) {
  const by = useMarkedBy(item.pinnedBy)
  const name = useRoutineName(by)
  const itself = isPinnedItself(item)
  const label = !itself
    ? `Pinned with ${rules === undefined ? item.repo : pinnedTarget(item, rules)}`
    : by > 0
      ? `Pinned by the routine ${name}`
      : 'Pinned by you'
  const title = itself ? label : `${label}: unpin it from the card’s menu or in Settings → Repositories`

  return (
    <span role="img" aria-label={label} title={title} className="relative z-10 inline-flex shrink-0 text-accent">
      <PinIcon filled className="size-3.5" />
    </span>
  )
}

// UnreadDot marks a card with activity the user hasn't seen since they last opened it,
// while Settings → Cards' Unread dots is on.
export function UnreadDot() {
  return (
    <span data-unread title="New since you last opened it" className="relative z-10 inline-flex shrink-0">
      <span aria-hidden="true" className="block size-1.75 rounded-full bg-info ring-3 ring-info/22" />
      <span className="sr-only">Unread</span>
    </span>
  )
}

// edgeBar is each edge's color, the bar down a card's left side, spelled out in full so
// Tailwind finds them.
export const edgeBar: Readonly<Record<Edge, string>> = {
  urgent: 'bg-warning',
  blocked: 'bg-danger',
  yours: 'bg-accent',
  ready: 'bg-success',
  agent: 'bg-info',
  waiting: 'bg-muted/30',
  none: 'bg-transparent',
}

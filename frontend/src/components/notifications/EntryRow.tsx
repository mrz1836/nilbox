import type { ReactNode } from 'react'

import { entryHeading, entryTitle, entryWhere } from '../../lib/notifications'
import { rowSurfaceClass, rowToneBarClass, rowToneClasses, type RowTone } from '../../lib/rowTone'
import { formatAgo, formatFull } from '../../lib/time'
import type { AppNotification, NotificationKind } from '../../platform'
import {
  AssignIcon,
  AutopilotIcon,
  BellIcon,
  CheckIcon,
  CircleCheckIcon,
  ClockIcon,
  DotIcon,
  EyeIcon,
  PulseIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  TagIcon,
  UpdateIcon,
  XIcon,
} from '../icons'
import { GaugeIcon } from '../GaugeIcon'
import { RelativeTime } from '../RelativeTime'

// DrainingIcon is the API budget's dial, run low, for a budget draining fast.
function DrainingIcon({ className = 'size-4' }: { className?: string }) {
  return <GaugeIcon percent={20} known className={className} />
}

// kindIcons are each kind's icon in the history, Autopilot's all its bolt, and the
// Security tab's a shield. A kind this build does not know, as another build may have
// stored, shows the bell.
export const kindIcons: Readonly<Partial<Record<NotificationKind, (props: { className?: string }) => ReactNode>>> = {
  review_requested: EyeIcon,
  assigned: AssignIcon,
  woke: ClockIcon,
  release_done: TagIcon,
  release_published: CircleCheckIcon,
  release_failed: XIcon,
  run_failed: XIcon,
  service_status: PulseIcon,
  budget_draining: DrainingIcon,
  update_ready: UpdateIcon,
  autopilot_alert: AutopilotIcon,
  autopilot_needs_you: AutopilotIcon,
  autopilot_finished: AutopilotIcon,
  autopilot_checks: AutopilotIcon,
  autopilot_problem: AutopilotIcon,
  security_secret: ShieldAlertIcon,
  security_critical: ShieldAlertIcon,
  security_high: ShieldAlertIcon,
  security_fixed: ShieldCheckIcon,
}

// kindTones are the tones of the kinds that tell of something gone wrong (danger), as the
// Runs page marks a failed run, or of one that wants a look (warning): their rows stand out
// (rowToneClasses). Every other kind's row is plain, its icon muted.
export const kindTones: Readonly<Partial<Record<NotificationKind, RowTone>>> = {
  release_failed: 'danger',
  run_failed: 'danger',
  budget_draining: 'warning',
  autopilot_needs_you: 'warning',
  autopilot_problem: 'danger',
  security_secret: 'danger',
  security_critical: 'danger',
  security_high: 'warning',
}

// rowActionClass is a row's action button, which takes the time's place while the pointer
// or the focus is on the row.
export const rowActionClass =
  'flex size-7 items-center justify-center rounded-md text-muted transition hover:bg-surface hover:text-text focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none disabled:cursor-default'

// rowDoneClass is a row's Done: a labelled pill, the row's prominent action, beside its
// quieter icons.
export const rowDoneClass =
  'inline-flex h-7 items-center gap-1 rounded-full border border-border bg-surface pr-2.5 pl-2 text-xs font-medium text-text transition hover:border-accent/45 hover:bg-raised focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none disabled:cursor-default'

// rowActionsShownClass shows a row's actions only while the pointer or the focus is on it.
// They fade in, but go at once, as the time they cover comes back at once: fading out, they
// would lie over it.
export const rowActionsShownClass =
  'opacity-0 group-focus-within:opacity-100 group-focus-within:transition-opacity group-hover:opacity-100 group-hover:transition-opacity'

// rowActionsClass places a row's actions at its edge.
const rowActionsClass = `absolute top-1.5 right-2 flex items-center gap-0.5 ${rowActionsShownClass}`

export interface EntryRowProps {
  entry: AppNotification
  // onOpen opens the entry and marks it read; onDone marks it read, which takes it off the
  // bell and moves it to History; onUnread, on the page, marks a read entry unread, which
  // moves it back to New and the bell.
  onOpen: () => void
  onDone: () => void
  onUnread?: () => void
  // compact is the bell's row, which lists only the unread; the page's row tells read from
  // unread.
  compact?: boolean
}

// EntryRow is one notification of the app's own: what happened, to which item, and when.
// A click opens it, which marks it read. While the pointer or the focus is on it, its time
// gives way to ✓ Done, a labelled pill, which marks it read and moves it to History, or, on
// the page, for a read entry, Mark unread, which moves it back to New. An unread entry
// carries a dot, and on the page a bolder title.
export function EntryRow({ entry, onOpen, onDone, onUnread, compact = false }: EntryRowProps) {
  const Icon = kindIcons[entry.kind] ?? BellIcon
  const tone = kindTones[entry.kind] ?? null
  const where = entryWhere(entry)
  const unread = !entry.read
  const weight = compact ? 'font-medium' : unread ? 'font-semibold' : 'font-normal'

  return (
    <li data-tone={tone ?? undefined} className="group relative">
      {tone !== null && <span aria-hidden="true" className={rowToneBarClass(tone)} />}
      <button
        type="button"
        onClick={onOpen}
        title={entryTitle(entry)}
        className={`flex w-full items-start gap-3 py-2.5 text-left transition-colors focus-visible:outline-none ${rowSurfaceClass(tone)} ${compact ? 'px-4' : 'rounded-md px-3'}`}
      >
        <span className={`relative mt-0.5 shrink-0 ${tone === null ? 'text-muted' : rowToneClasses[tone].icon}`}>
          <Icon className="size-4" />
          {unread && (
            <span
              data-testid="notification-unread"
              aria-hidden="true"
              className="absolute -top-0.5 -right-0.5 size-1.5 rounded-full bg-accent ring-2 ring-surface"
            />
          )}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline justify-between gap-3">
            <span className="truncate text-xs font-medium text-muted">
              {unread && <span className="sr-only">Unread: </span>}
              {entryHeading(entry)}
            </span>
            <span title={formatFull(entry.createdAt)} className="shrink-0">
              <RelativeTime
                iso={entry.createdAt}
                show={formatAgo}
                className="text-caption text-muted tabular-nums group-focus-within:invisible group-hover:invisible"
              />
            </span>
          </span>
          <span className={`mt-0.5 block truncate text-sm ${weight}`}>{entry.title}</span>
          {where !== '' && <span className="block truncate text-xs text-muted">{where}</span>}
        </span>
      </button>
      <span className={rowActionsClass}>
        {unread ? (
          <button
            type="button"
            onClick={onDone}
            aria-label={`Done: ${entry.title}`}
            title="Done · moves it to History"
            className={rowDoneClass}
          >
            <CheckIcon className="size-3.5" />
            <span aria-hidden="true">Done</span>
          </button>
        ) : (
          onUnread !== undefined && (
            <button
              type="button"
              onClick={onUnread}
              aria-label={`Mark unread: ${entry.title}`}
              title="Mark unread · moves it back to New and the bell"
              className={rowActionClass}
            >
              <DotIcon className="size-4" />
            </button>
          )
        )}
      </span>
    </li>
  )
}

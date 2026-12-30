import { lazy, Suspense, type ReactNode } from 'react'

import type { RunRows } from '../../lib/failedRuns'
import { formatCount } from '../../lib/format'
import { failedRun, groupWhere, reasonsText, stateWords, threadTone, type ThreadGroup } from '../../lib/githubThreads'
import { rowSurfaceClass, rowToneBarClass, rowToneClasses } from '../../lib/rowTone'
import { formatAgo, formatFull } from '../../lib/time'
import {
  BellIcon,
  CheckIcon,
  CommentIcon,
  EyeIcon,
  InboxIcon,
  IssueIcon,
  PullRequestIcon,
  ShieldAlertIcon,
  TagIcon,
  XIcon,
} from '../icons'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { rowActionClass, rowActionsShownClass, rowDoneClass } from './EntryRow'

// What a failed run's line shows and does beyond any other's loads with the first such line,
// so the toolbar's panel, which the window draws at its first paint, never carries it.
const RunMarks = lazy(() => import('./FailedRunParts').then((m) => ({ default: m.RunMarks })))
const RunAction = lazy(() => import('./FailedRunParts').then((m) => ({ default: m.RunAction })))

type IconComponent = (props: { className?: string }) => ReactNode

// subjectIcons are the icons of the subjects a notification about no item can have; any
// other shows the bell.
const subjectIcons: Readonly<Record<string, IconComponent>> = {
  Release: TagIcon,
  Discussion: CommentIcon,
  RepositoryVulnerabilityAlert: ShieldAlertIcon,
  RepositoryDependabotAlertsThread: ShieldAlertIcon,
}

// GroupIcon is a line's icon: its item's kind, or what it is about, a workflow run that
// failed its ✕, as the Runs page marks one.
function GroupIcon({ group }: { group: ThreadGroup }) {
  const className = 'size-4'

  if (group.item !== null) {
    return group.item.kind === 'pr' ? <PullRequestIcon className={className} /> : <IssueIcon className={className} />
  }

  if (failedRun(group)) {
    return <XIcon className={className} />
  }

  const Subject =
    (Object.hasOwn(subjectIcons, group.subjectType) ? subjectIcons[group.subjectType] : undefined) ?? BellIcon

  return <Subject className={className} />
}

// stateTones color the chip of an item's state the way GitHub does: merged in the accent,
// closed muted.
const stateTones: Readonly<Record<string, string>> = {
  MERGED: 'border-accent/45 text-text',
  CLOSED: 'border-border text-muted',
}

export interface ThreadRowProps {
  group: ThreadGroup
  // finishing reports the line's Done on its way to GitHub, and reading its Mark read's, or
  // its opening's.
  finishing: boolean
  reading: boolean
  // onOpen opens the line on GitHub and marks it read; onDone marks it done. On the page,
  // onRead marks an unread line read, and onShowInInbox, given only while the inbox lists
  // its item, shows the item there.
  onOpen: () => void
  onDone: () => void
  onRead?: () => void
  onShowInInbox?: (() => void) | undefined
  // runs is what the list shows and does about failed runs; without it, a failed run's line
  // only opens and is marked done.
  runs?: RunRows | undefined
  // compact is the toolbar panel's line, which chips no state; both tell read from unread,
  // since both list every line still in the GitHub inbox.
  compact?: boolean
}

// ThreadRow is one line of a list of GitHub notifications: why GitHub notified the user,
// when, the title, and where. A workflow run that failed stands out in red, and a security
// alert in amber (threadTone). A click opens it on GitHub, as GitHub's own inbox does, which
// marks it read; it stays in the GitHub inbox, and in the list, until Done. Its actions,
// which take the time's place while the pointer or the focus is on the line, are ✓ Done, a
// labelled pill, which takes it out of the inbox, and on the page, quieter, Show in inbox and
// Mark read before it. A failed run's line also names the pull request or issue in the inbox it
// belongs to, or else the pull request that fixes it, and follows the session fixing it, and
// offers ✦ Fix… beside Done (RunAction). Done is always last, at the line's edge, however many come before it, so
// it stays under the pointer as lines are marked done one after another. A line on its way
// dims, and the action it waits on turns while it goes.
export function ThreadRow({
  group,
  finishing,
  reading,
  onOpen,
  onDone,
  onRead,
  onShowInInbox,
  runs,
  compact = false,
}: ThreadRowProps) {
  // failedRuns is runs on a line about a failed run whose workflow its title names.
  const failedRuns = group.threads[0]?.failedRun.workflow === '' ? undefined : runs
  const where = groupWhere(group)
  const reasons = reasonsText(group.reasons)
  const busy = finishing || reading
  const unread = group.unread > 0
  const state = compact ? '' : stateWords(group.state)
  const weight = unread ? (compact ? 'font-medium' : 'font-semibold') : 'font-normal'
  const tone = threadTone(group)

  return (
    <li
      aria-busy={busy || undefined}
      data-tone={tone ?? undefined}
      className={`group relative transition-opacity duration-200 ${busy ? 'opacity-60' : ''}`}
    >
      {tone !== null && <span aria-hidden="true" className={rowToneBarClass(tone)} />}
      <button
        type="button"
        disabled={busy}
        onClick={onOpen}
        title={group.repo === '' ? 'Open on GitHub' : `Open on GitHub · ${group.repo}`}
        className={`flex w-full items-start gap-3 py-2.5 text-left transition-colors focus-visible:outline-none disabled:cursor-default ${rowSurfaceClass(tone)} ${compact ? 'px-4' : 'rounded-md px-3'}`}
      >
        <span className={`relative mt-0.5 shrink-0 ${tone === null ? 'text-muted' : rowToneClasses[tone].icon}`}>
          <GroupIcon group={group} />
          {unread && (
            <span
              data-testid="thread-unread"
              aria-hidden="true"
              className="absolute -top-0.5 -right-0.5 size-1.5 rounded-full bg-accent ring-2 ring-surface"
            />
          )}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline justify-between gap-3">
            <span className="truncate text-xs font-medium text-muted">
              {unread && <span className="sr-only">Unread: </span>}
              {reasons}
              {group.unread > 1 && `${reasons === '' ? '' : ' · '}${formatCount(group.unread)} unread`}
            </span>
            <span title={formatFull(group.updatedAt)} className="shrink-0">
              <RelativeTime
                iso={group.updatedAt}
                show={formatAgo}
                className={`text-caption text-muted tabular-nums ${busy ? 'invisible' : 'group-focus-within:invisible group-hover:invisible'}`}
              />
            </span>
          </span>
          <span className="mt-0.5 flex min-w-0 items-center gap-2">
            <span className={`truncate text-sm ${weight}`}>{group.title}</span>
            {state !== '' && (
              <span
                className={`shrink-0 rounded-full border px-1.5 text-caption leading-4 font-medium ${stateTones[group.state] ?? ''}`}
              >
                {state}
              </span>
            )}
            {failedRuns !== undefined && (
              <Suspense fallback={null}>
                <RunMarks group={group} runs={failedRuns} />
              </Suspense>
            )}
          </span>
          {where !== '' && <span className="block truncate text-xs text-muted">{where}</span>}
        </span>
      </button>
      <span
        className={`absolute top-1.5 right-2 flex items-center gap-0.5 ${busy ? 'opacity-100' : rowActionsShownClass}`}
      >
        {onShowInInbox !== undefined && (
          <button
            type="button"
            disabled={busy}
            onClick={onShowInInbox}
            aria-label={`Show in inbox: ${group.title}`}
            title="Show in inbox"
            className={rowActionClass}
          >
            <InboxIcon className="size-4" />
          </button>
        )}
        {onRead !== undefined && unread && (
          <button
            type="button"
            disabled={busy}
            onClick={onRead}
            aria-label={reading ? `Marking read: ${group.title}` : `Mark read: ${group.title}`}
            title="Mark read on GitHub"
            className={rowActionClass}
          >
            {reading ? <Spinner className="size-4" /> : <EyeIcon className="size-4" />}
          </button>
        )}
        {failedRuns !== undefined && (
          <Suspense fallback={null}>
            <RunAction group={group} runs={failedRuns} busy={busy} />
          </Suspense>
        )}
        <button
          type="button"
          disabled={busy}
          onClick={onDone}
          aria-label={finishing ? `Marking done: ${group.title}` : `Done: ${group.title}`}
          title="Done: clears it from your GitHub inbox"
          className={rowDoneClass}
        >
          {finishing ? <Spinner className="size-3.5" /> : <CheckIcon className="size-3.5" />}
          <span aria-hidden="true">Done</span>
        </button>
      </span>
    </li>
  )
}

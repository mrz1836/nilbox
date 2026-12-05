import type { ReactNode } from 'react'

import { iconButtonClass } from './controls'
import { HelpIcon, RefreshIcon } from './icons'

export interface RefreshBarProps {
  // label is the button's words, and busyLabel its words while it reads, as in Refresh and
  // Refreshing….
  label: string
  busyLabel: string
  // busy reports a read under way: the button waits, its mark turns, and a bar runs under
  // the row.
  busy: boolean
  onRefresh: () => void
  // title is the button's tooltip, if any.
  title?: string
  // children follow the button: how the read under way stands, or when the last one read.
  children: ReactNode
  // end sits at the row's right end, before the How to read button, as the inbox's Waiting
  // on button; none without it.
  end?: ReactNode
  // guide is the How to read button's name, which opens the page's guide (onGuide); none
  // without it.
  guide?: { label: string; onOpen: () => void } | undefined
  // barTestId names the running bar for the tests.
  barTestId?: string
}

// RefreshBar is the row at the top of a page that reads GitHub: the bordered Refresh button,
// what the read under way says, or when the last read, beside it (children); at the row's
// right end, where they stay however long what the read says grows, what the page puts there
// (end) and the How to read button; and, while a read runs, a bar running under the row. The
// inbox's Refresh and the Security tab's Check now are drawn by it.
export function RefreshBar({
  label,
  busyLabel,
  busy,
  onRefresh,
  title,
  children,
  end,
  guide,
  barTestId = 'loading-bar',
}: RefreshBarProps) {
  return (
    <div className="relative flex items-center gap-3 text-sm">
      <button
        type="button"
        disabled={busy}
        title={title}
        onClick={onRefresh}
        className="flex items-center gap-1.5 rounded-md border border-border bg-surface px-3 py-1 font-medium hover:bg-raised disabled:opacity-disabled"
      >
        <RefreshIcon className={`size-3.5 ${busy ? 'motion-safe:animate-spin' : ''}`} />
        {busy ? busyLabel : label}
      </button>
      {children}
      {(end !== undefined || guide !== undefined) && (
        <div className="ml-auto flex shrink-0 items-center gap-3">
          {end}
          {guide !== undefined && (
            <button
              type="button"
              aria-label={guide.label}
              title={guide.label}
              onClick={guide.onOpen}
              className={`${iconButtonClass} border border-border`}
            >
              <HelpIcon className="size-3.5" />
            </button>
          )}
        </div>
      )}
      {busy && (
        <div aria-hidden="true" data-testid={barTestId} className="loading-bar absolute inset-x-0 -bottom-2.25" />
      )}
    </div>
  )
}

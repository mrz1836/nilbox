import type { ReactNode } from 'react'

import { linkClass, smallButtonClass } from '../controls'

// The small parts both tabs of the Notifications page share: the toolbar under the tabs,
// a note where a list would be, and what a filter that matches nothing says.

// Toolbar is the row under the page's tabs: the list's Show and Type on the left, the
// tab's actions on the right.
export function Toolbar({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2">{children}</div>
}

export interface PageNoteProps {
  title: string
  children?: ReactNode
}

// PageNote stands where a list would be: why it is empty, and what to do.
export function PageNote({ title, children }: PageNoteProps) {
  return (
    <div className="px-4 py-10 text-center">
      <p className="text-sm font-medium">{title}</p>
      {children !== undefined && <div className="mt-1 text-xs text-muted">{children}</div>}
    </div>
  )
}

// ElsewhereMatches is what a filter that matches nothing in the list shown matches in the
// tab's other list: how many, the other list's name ("2 in History"), and the way to show
// it.
export interface ElsewhereMatches {
  text: string
  label: string
  onShow: () => void
}

export interface NoMatchesProps {
  onClear: () => void
  // elsewhere, when given, says the filter matches entries in the tab's other list, and
  // offers to show them.
  elsewhere?: ElsewhereMatches | undefined
}

// NoMatches says the toolbar's filter matches nothing in the list, with a way to clear it,
// as the inbox does, and, when it matches entries in the tab's other list, says how many
// and offers to show them.
export function NoMatches({ onClear, elsewhere }: NoMatchesProps) {
  return (
    <div className="mx-2 mt-3 flex items-start gap-4 rounded-lg border border-border bg-surface px-4 py-3">
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium">No notifications match</p>
        <p className="mt-0.5 text-xs text-muted">
          The filter looks at what this list shows: titles, repositories, numbers, and what happened.
        </p>
        {elsewhere !== undefined && (
          <p className="mt-1.5 text-xs">
            {elsewhere.text}
            <span aria-hidden="true"> · </span>
            <button type="button" onClick={elsewhere.onShow} className={linkClass}>
              {elsewhere.label}
            </button>
          </p>
        )}
      </div>
      <button type="button" onClick={onClear} className={`${smallButtonClass} shrink-0`}>
        Clear the filter
      </button>
    </div>
  )
}

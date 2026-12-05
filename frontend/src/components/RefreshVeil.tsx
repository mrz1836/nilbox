import type { ReactNode } from 'react'

import { RefreshIcon } from './icons'

export interface RefreshVeilProps {
  // refreshing reports a read from GitHub under way that replaces the copy the sheet shows,
  // read before it: its opening read, or one the user asked for.
  refreshing: boolean
  // readAt says when that copy was read, as "14m ago", or '' when the sheet can't say.
  readAt: string
  children: ReactNode
}

// RefreshVeil holds a sheet's body, under its header: while a read from GitHub replaces the
// copy the sheet shows (refreshing), the body dims, under a note that says it is updating
// and when the copy shown was read, so nothing read before passes for current. Both come a
// beat after the read starts (the refresh-dim and refresh-note animations), so a quick
// answer never flickers. The body is busy for assistive technology meanwhile, the note its
// status, and stays usable: its own controls hold back what the copy can't vouch for.
export function RefreshVeil({ refreshing, readAt, children }: RefreshVeilProps) {
  return (
    <div aria-busy={refreshing} className="relative flex min-h-0 flex-1 flex-col">
      {refreshing && (
        <div className="refresh-note pointer-events-none absolute inset-x-0 top-3 z-20 flex justify-center">
          <p
            role="status"
            className="flex items-center gap-2 rounded-full border border-border bg-surface px-3 py-1 text-sm text-text shadow-lg"
          >
            <RefreshIcon className="size-3.5 shrink-0 text-accent motion-safe:animate-spin" />
            <span>Updating from GitHub…</span>
            {readAt !== '' && <span className="text-muted">showing what was read {readAt}</span>}
          </p>
        </div>
      )}
      <div className={`flex min-h-0 flex-1 flex-col ${refreshing ? 'refresh-dim' : ''}`}>{children}</div>
    </div>
  )
}

import type { ReactNode } from 'react'

import { ReadSeconds } from './GitHubReading'
import { RefreshIcon } from './icons'

export interface RefreshVeilProps {
  // refreshing reports the sheet loading from GitHub: a read under way, its first included,
  // or one it is about to make again of its own accord, between two of its reads.
  refreshing: boolean
  // readAt says when the copy the sheet shows was read from GitHub, as "14m ago", or is ''
  // while none of it was: the inbox's card shows then, or placeholders.
  readAt: string
  // target names what is read, as in "acme-org/api#212", or is '' while nothing names it,
  // and noun is what it is called then, as in "the pull request".
  target: string
  noun: string
  children: ReactNode
}

// RefreshVeil holds a sheet's body, under its header: whenever the sheet loads from GitHub
// (refreshing), the body dims under a note, so nothing shown passes for current meanwhile.
// The note says when the copy shown was read ("Updating from GitHub… showing what was read
// 14m ago"), or, before the sheet read anything, names what it reads ("Reading
// acme-org/api#212 from GitHub…"), and counts the seconds of a slow read (ReadSeconds). Both
// come a beat after the read starts (the refresh-dim and refresh-note animations), so a quick
// answer never flickers. The body is busy for assistive technology meanwhile, the note its
// status, and stays usable: its own controls hold back what the copy can't vouch for.
export function RefreshVeil({ refreshing, readAt, target, noun, children }: RefreshVeilProps) {
  return (
    <div aria-busy={refreshing} className="relative flex min-h-0 flex-1 flex-col">
      {refreshing && (
        <div className="refresh-note pointer-events-none absolute inset-x-0 top-3 z-20 flex justify-center">
          <p
            role="status"
            className="flex items-center gap-2 rounded-full border border-border bg-surface px-3 py-1 text-sm text-text shadow-lg"
          >
            <RefreshIcon className="size-3.5 shrink-0 text-accent motion-safe:animate-spin" />
            {readAt === '' ? (
              <span>Reading {target === '' ? noun : <span className="font-mono">{target}</span>} from GitHub…</span>
            ) : (
              <>
                <span>Updating from GitHub…</span>
                <span className="text-muted">showing what was read {readAt}</span>
              </>
            )}
            <ReadSeconds className="text-xs text-muted tabular-nums" />
          </p>
        </div>
      )}
      <div className={`flex min-h-0 flex-1 flex-col ${refreshing ? 'refresh-dim' : ''}`}>{children}</div>
    </div>
  )
}

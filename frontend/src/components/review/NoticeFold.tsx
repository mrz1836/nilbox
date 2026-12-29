import { useState, type ReactNode } from 'react'

import { quietButtonClass, smallIconButtonClass } from '../controls'
import { ChevronDownIcon, XIcon } from '../icons'

// FoldedNotice is one of the review sheet's notice strips: id tells it apart, says is what
// it says, in one line, and node is the strip itself.
export interface FoldedNotice {
  id: string
  says: string
  node: ReactNode
}

// noticesKey is what the strips say, together: what closing them remembers, so they stay
// closed until any of them says something else, or another shows.
export function noticesKey(notices: readonly FoldedNotice[]): string {
  return notices.map((n) => `${n.id}: ${n.says}`).join('\n')
}

export interface NoticeFoldProps {
  // notices are the strips that show, the one that matters most first.
  notices: readonly FoldedNotice[]
  // onClose closes them, remembering what they said (noticesKey).
  onClose: (key: string) => void
}

// NoticeFold holds the review sheet's notice strips (an action that fell short, the fix pass,
// held workflow runs, a branch behind its base, and what came since the user's review) in one
// line: the one that matters most, with the rest behind a toggle, so the sheet's body keeps
// its room. Closing it hides them all for the pull request until they say something else; the
// sheet offers them again from the row of its tabs.
export function NoticeFold({ notices, onClose }: NoticeFoldProps) {
  const [unfolded, setUnfolded] = useState(false)
  const [first] = notices

  if (first === undefined) {
    return null
  }

  const more = notices.length - 1
  const shown = unfolded ? notices : [first]

  return (
    <div role="group" aria-label="Notices" className="mt-2 flex items-start gap-1">
      <div className="min-w-0 flex-1 space-y-1.5">
        {shown.map((n) => (
          <div key={n.id}>{n.node}</div>
        ))}
      </div>
      <div className="flex shrink-0 items-center gap-0.5 pt-1">
        {more > 0 && (
          <button
            type="button"
            aria-expanded={unfolded}
            onClick={() => {
              setUnfolded((was) => !was)
            }}
            className={quietButtonClass}
          >
            {unfolded ? 'Fewer' : `${String(more)} more`}
            <ChevronDownIcon className={`size-3 ${unfolded ? 'rotate-180' : ''}`} />
          </button>
        )}
        <button
          type="button"
          aria-label={notices.length === 1 ? 'Hide this notice' : 'Hide these notices'}
          title="Hidden for this pull request until they change"
          onClick={() => {
            onClose(noticesKey(notices))
          }}
          className={smallIconButtonClass}
        >
          <XIcon className="size-3.5" />
        </button>
      </div>
    </div>
  )
}

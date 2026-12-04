import { useState } from 'react'

import { attempt } from '../../lib/call'
import { actionLabels, authorNotes, fixNext, type FixNext } from '../../lib/fixes'
import { openExternal, tellFixAuthor, type FixPass } from '../../platform'
import { buttonClass, linkClass, primaryButtonClass } from '../controls'
import { ChecklistIcon } from '../icons'

// toneClasses color the banner for its step, as the sheet's other banners are colored: the
// accent while there is something to do or under way, success once only the review is left,
// the warning for something wrong, and muted for nothing to act on.
const toneClasses: Readonly<Record<FixNext['tone'], string>> = {
  accent: 'border-accent/60 text-accent',
  success: 'border-success/60 text-success',
  warning: 'border-warning/60 text-warning',
  muted: 'border-border text-muted',
}

export interface FixBannerProps {
  // pass is the newest fix pass on the pull request, working its agent is at it, and agent
  // names it, as in "Claude".
  pass: FixPass
  working: boolean
  agent: string
  // onNotes adds the issues left for the author to the review's text.
  onNotes: (text: string) => void
  // onShow opens the Fix tab, and showing reports that it is open, so the banner offers it
  // only from another tab.
  onShow: () => void
  showing: boolean
}

// actionTitle says what the banner's button does, the list shown or not.
function actionTitle(action: FixNext['action'], listed: boolean): string {
  switch (action) {
    case 'notes':
      return 'Adds the issues the agent left for the author to your review, which you send below'
    case 'checklist':
      return 'Adds the checklist to the end of the description'
    default:
      return listed
        ? 'Comments that you’re reviewing, and adds the checklist to the end of the description'
        : 'Comments that you’re reviewing'
  }
}

// FixBanner says where a fix pass on the pull request stands and what to do next, above the
// sheet's tabs, as the sheet's other banners do: tell the author while the app may and
// hasn't, then approve, with what the agent left for the author added to the review, and
// a button for that step. Telling the author runs from here (tellFixAuthor), as does trying
// a failed write again; the pass comes back through the fix passes once the app reads them
// again. Show the fix opens the Fix tab, which lists every issue.
export function FixBanner({ pass, working, agent, onNotes, onShow, showing }: FixBannerProps) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const next = fixNext(pass, working, agent)
  const words = error === '' ? next.words : `Couldn’t tell the author: ${error}`
  const tone = error === '' ? next.tone : 'warning'

  const act = () => {
    if (next.action === 'notes') {
      onNotes(authorNotes(pass))

      return
    }

    setBusy(true)
    setError('')

    void attempt(tellFixAuthor(pass.sessionId)).then((result) => {
      setBusy(false)
      setError(result.ok ? '' : result.error)
    })
  }

  return (
    <div
      role="region"
      aria-label="Fix"
      className={`mt-2 flex items-center gap-3 rounded-md border px-3 py-2 text-sm ${toneClasses[tone]}`}
    >
      <ChecklistIcon className="size-4 shrink-0" />
      <span className="flex-1">
        {words}
        {pass.notice.commentUrl !== '' && (
          <>
            {' '}
            <button
              type="button"
              onClick={() => {
                openExternal(pass.notice.commentUrl)
              }}
              className={linkClass}
            >
              View your comment
            </button>
          </>
        )}
      </span>
      {next.action !== '' && (
        <button
          type="button"
          disabled={busy}
          onClick={act}
          title={actionTitle(next.action, pass.listed)}
          className={next.action === 'notes' ? buttonClass : primaryButtonClass}
        >
          {busy ? 'Telling the author…' : actionLabels[next.action]}
        </button>
      )}
      {!showing && (
        <button type="button" onClick={onShow} className={buttonClass}>
          Show the fix
        </button>
      )}
    </div>
  )
}

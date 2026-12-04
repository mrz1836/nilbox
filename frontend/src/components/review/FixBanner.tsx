import { useState } from 'react'

import { attempt } from '../../lib/call'
import { actionLabels, fixNext, reviewTitle, verdictLabels, type FixNext, type ReviewVerdict } from '../../lib/fixes'
import { openExternal, tellFixAuthor, type FixPass, type YourReview } from '../../platform'
import { buttonClass, linkClass, primaryButtonClass } from '../controls'
import { ChecklistIcon } from '../icons'

// toneClasses color the banner for its step, as the sheet's other banners are colored: the
// accent while there is something to do or under way, success once an approval is
// recommended or sent, the warning for something wrong or a request for changes
// recommended, and muted for nothing to act on.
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
  // reviewed is the user's standing review when they left it after the pass started
  // (reviewedSince), or ''.
  reviewed: YourReview['state']
  // onReview sets the review up as verdict says, for the user to read and send, and
  // canReview reports a review the sheet offers now.
  onReview: (verdict: ReviewVerdict) => void
  canReview: (verdict: ReviewVerdict) => boolean
  // onShow opens the Fix tab, and showing reports that it is open, so the banner offers it
  // only from another tab.
  onShow: () => void
  showing: boolean
}

// tellTitle says what telling the author writes now: the checklist alone once the comment is
// posted, else the comment, with the checklist once the agent listed what it found.
function tellTitle(pass: FixPass): string {
  if (pass.notice.commentUrl !== '') {
    return 'Adds the checklist to the end of the description'
  }

  return pass.listed
    ? 'Comments that you’re reviewing, and adds the checklist to the end of the description'
    : 'Comments that you’re reviewing'
}

// FixBanner says where a fix pass on the pull request stands and what to do next, above the
// sheet's tabs, as the sheet's other banners do. Once the agent is done, that is the review
// its ratings recommend, said first, with a button that sets the review up: the action, and
// what the agent left for the author added to the review's text, which the user reads and
// sends from Your review. What it left unrated is the user's call, between an approval with
// notes and a request for changes. While the agent works, the button tells the author when
// the app may and hasn't (tellFixAuthor), and after a failed write it tries again; the pass
// comes back through the fix passes once the app reads them again. Show the fix opens the
// Fix tab, which lists every issue.
export function FixBanner({ pass, working, agent, reviewed, onReview, canReview, onShow, showing }: FixBannerProps) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const next = fixNext(pass, working, agent, reviewed)
  const failed = error !== ''
  const reviews = next.reviews.filter(canReview)

  const tell = () => {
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
      className={`mt-2 flex items-center gap-3 rounded-md border px-3 py-2 text-sm ${toneClasses[failed ? 'warning' : next.tone]}`}
    >
      <ChecklistIcon className="size-4 shrink-0" />
      <span className="flex-1">
        {!failed && next.lead !== '' && <strong className="font-semibold">{next.lead} </strong>}
        {failed ? `Couldn’t tell the author: ${error}` : next.words}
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
        <button type="button" disabled={busy} onClick={tell} title={tellTitle(pass)} className={primaryButtonClass}>
          {busy ? 'Telling the author…' : actionLabels[next.action]}
        </button>
      )}
      {reviews.map((verdict, i) => (
        <button
          key={verdict}
          type="button"
          onClick={() => {
            onReview(verdict)
          }}
          title={reviewTitle(verdict)}
          className={i === 0 && next.lead !== '' ? primaryButtonClass : buttonClass}
        >
          {verdictLabels[verdict]}…
        </button>
      ))}
      {!showing && (
        <button type="button" onClick={onShow} className={buttonClass}>
          Show the fix
        </button>
      )}
    </div>
  )
}

import { useState } from 'react'

import { attempt } from '../../lib/call'
import { actionLabels, fixNext, type FixNext } from '../../lib/fixes'
import { fillReply, openExternal, reviewReplies, tellFixAuthor, type FixPass, type YourReview } from '../../platform'
import { linkClass, primaryButtonClass, smallButtonClass } from '../controls'
import { ChecklistIcon } from '../icons'
import { PostConfirmDialog } from '../PostConfirmDialog'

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
  // prepared reports that Your review starts on the review the pass recommends, its notes
  // in its text, so the banner says what it sends.
  prepared: boolean
  // canMerge reports that the sheet offers the user a merge now, which is what is left once
  // they approved.
  canMerge?: boolean
  // onShow opens the Fix tab, and showing reports that it is open, so the banner offers it
  // only from another tab.
  onShow: () => void
  showing: boolean
  // confirm is Settings → Reviewing's Confirm before posting to GitHub: telling the author
  // asks first, showing the comment it posts and what it adds to the description.
  confirm?: boolean
  // advisory is the GHSA ID of the security advisory the pull request fixes in its private
  // fork, whose author is told on the advisory; '' for any other.
  advisory?: string
}

// sectionWhat names what the app's section of the description holds once a click writes
// it: the checklist, once the agent listed something to fix, and what the description should
// add or correct, once it wrote any.
function sectionWhat(pass: FixPass): string {
  const checklist = pass.items.some((it) => !it.forAuthor)
  const amends = pass.amendments.length > 0

  if (checklist && amends) {
    return 'the checklist and what the description should add or correct'
  }

  return checklist ? 'the checklist' : 'what the description should add or correct'
}

// sectionDoes says what a click does to the section, after "adds" or "updates", or '' for
// nothing: added after the author's text, or written over the one there.
function sectionDoes(pass: FixPass, where: string): string {
  switch (pass.click.section) {
    case 'add':
      return `adds ${sectionWhat(pass)} to the end of ${where}`
    case 'update':
      return `updates ${sectionWhat(pass)} at the end of ${where}`
    default:
      return ''
  }
}

// tellTitle says what telling the author writes now, as the pass says a click does
// (FixPass.click): the comment, the section, both, or neither.
function tellTitle(pass: FixPass): string {
  const section = sectionDoes(pass, 'the description')

  if (pass.click.comment) {
    return section === '' ? 'Comments that you’re reviewing' : `Comments that you’re reviewing, and ${section}`
  }

  return section === ''
    ? 'Clears the failed try: nothing is left to write'
    : section.charAt(0).toUpperCase() + section.slice(1)
}

// fixStartedText is the comment telling the author posts on the pull request with itemId: the
// Fix started reply filled in for it, as the app fills it to post it, or '' with none chosen
// or when it can't be read.
async function fixStartedText(itemId: number): Promise<string> {
  const replies = await attempt(reviewReplies('comment'))

  if (!replies.ok || replies.data.fixStarted === 0) {
    return ''
  }

  const filled = await attempt(fillReply(itemId, replies.data.fixStarted))

  return filled.ok ? filled.data : ''
}

// tellDoes says what telling the author does on GitHub now, as the pass says a click does
// (FixPass.click): the comment it posts, text, or none when the user chose no Fix started
// reply, and what it does to the section, added under the author's own text or updated. The
// comment goes on advisory, the security advisory the pull request fixes in its private fork,
// where GitHub takes none on the pull request itself; '' for any other.
function tellDoes(pass: FixPass, text: string, advisory: string): string {
  const where = `${pass.repo}#${String(pass.number)}`
  const noReply = pass.click.comment && text.trim() === ''
  const under = pass.click.section === 'add' ? ', under the author’s own text' : ''

  if (pass.click.comment && !noReply) {
    const section = sectionDoes(pass, advisory === '' ? 'its description' : 'the pull request’s description')
    const says =
      advisory === ''
        ? `This posts the comment below on ${where}, saying you’re reviewing it`
        : `This posts the comment below on the security advisory ${advisory}, where everyone working on the fix reads it, since GitHub takes none on its private fork`

    return section === '' ? `${says}.` : `${says}, and ${section}${under}.`
  }

  const section = sectionDoes(pass, `the description of ${where}`)

  if (section === '') {
    return noReply
      ? `You chose no Fix started reply, so nothing is posted on ${where}.`
      : `Nothing is left to write on ${where}: this clears the failed try.`
  }

  return noReply
    ? `You chose no Fix started reply, so no comment is posted; this ${section}${under}.`
    : `This ${section}${under}.`
}

// FixBanner says where a fix pass on the pull request stands and what to do next, above the
// sheet's tabs, as the sheet's other banners do. Once the agent is done, that is the review
// its ratings recommend, said first, and what Your review sends for it: the review is
// written and sent there, in one place, its button starting on that review with what the
// agent left for the author in its text. While the agent works, the banner's button tells
// the author when the app may and hasn't (tellFixAuthor), and after a failed write it tries
// again; the pass comes back through the fix passes once the app reads them again. While
// Confirm before posting to GitHub is on (confirm), it asks first, showing the comment it
// posts (PostConfirmDialog). Show the fix opens the Fix tab, which lists every issue.
export function FixBanner({
  pass,
  working,
  agent,
  reviewed,
  prepared,
  canMerge = false,
  onShow,
  showing,
  confirm = false,
  advisory = '',
}: FixBannerProps) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // asking is the comment telling the author posts while the user is asked, '' for none,
  // and null while no one is asked.
  const [asking, setAsking] = useState<string | null>(null)
  const next = fixNext(pass, working, agent, reviewed, prepared, canMerge)
  const failed = error !== ''

  const tell = () => {
    setBusy(true)
    setError('')

    void attempt(tellFixAuthor(pass.sessionId)).then((result) => {
      setBusy(false)
      setError(result.ok ? '' : result.error)
    })
  }

  // ask tells the author, after asking the user first while confirm is on.
  const ask = () => {
    if (!confirm) {
      tell()

      return
    }

    void (async () => {
      setAsking(pass.click.comment ? await fixStartedText(pass.itemId) : '')
    })()
  }

  return (
    <>
      <div
        role="region"
        aria-label="Fix"
        className={`flex items-center gap-3 rounded-md border px-3 py-1.5 text-sm ${toneClasses[failed ? 'warning' : next.tone]}`}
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
          <button type="button" disabled={busy} onClick={ask} title={tellTitle(pass)} className={primaryButtonClass}>
            {busy ? 'Telling the author…' : actionLabels[next.action]}
          </button>
        )}
        {!showing && (
          <button type="button" onClick={onShow} className={smallButtonClass}>
            Show the fix
          </button>
        )}
      </div>
      {asking !== null && next.action !== '' && (
        <PostConfirmDialog
          title={
            next.action === 'retry'
              ? `Try telling the author of #${String(pass.number)} again?`
              : `${actionLabels[next.action]} on #${String(pass.number)}?`
          }
          confirmLabel={actionLabels[next.action]}
          does={tellDoes(pass, asking, advisory)}
          text={asking}
          onCancel={() => {
            setAsking(null)
          }}
          onConfirm={() => {
            setAsking(null)
            tell()
          }}
        />
      )}
    </>
  )
}

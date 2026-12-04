import { useState } from 'react'

import { counted } from '../../lib/format'
import type { ReviewVerdict } from '../../lib/fixes'
import type { Review, ReviewOffer } from '../../platform'
import { ConfirmDialog } from '../ConfirmDialog'
import { fieldClass } from '../controls'
import { WarningsToAccept } from './WarningsToAccept'

export interface FixReviewDialogProps {
  review: Review
  // verdict is the review a fix pass recommends, or the one the user chose, and offer the
  // action that sends it: a plain approval, or a request for changes.
  verdict: ReviewVerdict
  offer: ReviewOffer
  // text is the review's text to start from: the reply the action starts from, or the
  // user's own, with what the pass left for the author under it.
  text: string
  // comments counts the line comments that go with the review.
  comments: number
  onSend: (text: string) => void
  onCancel: () => void
}

// titles name each review the dialog confirms, on the pull request it names.
function title(verdict: ReviewVerdict, pull: string): string {
  switch (verdict) {
    case 'approve':
      return `Approve ${pull}?`
    case 'approve_with_notes':
      return `Approve ${pull} with notes?`
    case 'request_changes':
      return `Request changes on ${pull}?`
  }
}

// FixReviewDialog confirms the review a fix pass recommends before anything reaches GitHub:
// what it does, on which pull request, at which commit, and its whole text, which the user
// may edit, with the line comments that go with it and any warnings to accept. Its approval
// is a plain one: merging stays a step of its own, in Your review. Cancel, the safe choice it
// starts on, changes nothing; a request for changes waits for something to say.
export function FixReviewDialog({ review, verdict, offer, text, comments, onSend, onCancel }: FixReviewDialogProps) {
  const [body, setBody] = useState(text)
  const [accepted, setAccepted] = useState(false)
  const requesting = verdict === 'request_changes'
  const pull = `#${String(review.number)}`
  const confirm = requesting ? 'Request changes' : 'Approve'

  return (
    <ConfirmDialog
      title={title(verdict, pull)}
      confirmLabel={confirm}
      tone="primary"
      size="wide"
      confirmDisabled={(requesting && body.trim() === '' && comments === 0) || (offer.warnings.length > 0 && !accepted)}
      onConfirm={() => {
        onSend(body)
      }}
      onCancel={onCancel}
    >
      <p>
        {requesting ? 'This requests changes on' : 'This approves'} {pull} on GitHub, at commit{' '}
        <span className="font-mono text-text">{review.head.slice(0, 7)}</span>, with the review below. Nothing is sent
        until you click {confirm}.
      </p>
      <textarea
        aria-label="Review text"
        value={body}
        onChange={(e) => {
          setBody(e.target.value)
        }}
        rows={12}
        className={`${fieldClass} mt-3 w-full resize-y font-mono`}
      />
      {comments > 0 && <p className="mt-2">{counted(comments, 'line comment goes', 'line comments go')} with it.</p>}
      <WarningsToAccept
        warnings={offer.warnings}
        accept="I’ve looked, go ahead"
        accepted={accepted}
        onAccept={setAccepted}
      />
    </ConfirmDialog>
  )
}

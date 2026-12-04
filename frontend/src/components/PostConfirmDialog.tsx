import { useState, type ReactNode } from 'react'

import { counted } from '../lib/format'
import { ConfirmDialog } from './ConfirmDialog'
import { WarningsToAccept } from './review/WarningsToAccept'

export interface PostConfirmDialogProps {
  // title asks the question, as "Approve with notes on #7?", and confirmLabel names the
  // button that posts, as "Approve with notes".
  title: string
  confirmLabel: string
  // does says what confirming does on GitHub, and where: which pull request or issue, at
  // which commit.
  does: ReactNode
  // text is exactly what is posted, as it goes, or '' when nothing is written.
  text: string
  // comments counts the line comments that go with it.
  comments?: number
  // warnings are what the user accepts before it runs, as an offer's.
  warnings?: readonly string[]
  onConfirm: () => void
  onCancel: () => void
}

// noWarnings is a post with nothing to accept.
const noWarnings: readonly string[] = []

// PostConfirmDialog asks before a button posts to GitHub in the user's name, while Settings
// → Reviewing's Confirm before posting to GitHub is on: what it does and where, the exact
// text it posts (PostedText), the line comments that go with it, and any warnings to accept.
// Cancel, the safe choice it starts on, posts nothing.
export function PostConfirmDialog({
  title,
  confirmLabel,
  does,
  text,
  comments = 0,
  warnings = noWarnings,
  onConfirm,
  onCancel,
}: PostConfirmDialogProps) {
  const [accepted, setAccepted] = useState(false)

  return (
    <ConfirmDialog
      title={title}
      confirmLabel={confirmLabel}
      tone="primary"
      size="wide"
      confirmDisabled={warnings.length > 0 && !accepted}
      onConfirm={onConfirm}
      onCancel={onCancel}
    >
      <p>{does}</p>
      {text.trim() !== '' && <PostedText text={text} />}
      {comments > 0 && <p className="mt-2">{counted(comments, 'line comment goes', 'line comments go')} with it.</p>}
      <WarningsToAccept warnings={warnings} accept="I’ve looked, go ahead" accepted={accepted} onAccept={setAccepted} />
    </ConfirmDialog>
  )
}

// PostedText shows text exactly as a button posts it to GitHub, its lines as they are, in a
// box that scrolls past a dozen or so lines.
export function PostedText({ text }: { text: string }) {
  return (
    <div role="group" aria-label="What is posted" className="mt-3">
      <pre className="max-h-64 overflow-y-auto rounded-md border border-border bg-raised p-3 font-mono text-xs whitespace-pre-wrap text-text">
        {text}
      </pre>
    </div>
  )
}

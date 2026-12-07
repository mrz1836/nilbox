import { useId, useState } from 'react'

import { counted } from '../../lib/format'
import type { Review, ReviewAction, ReviewOffer } from '../../platform'
import { ConfirmDialog } from '../ConfirmDialog'
import { PostedText } from '../PostConfirmDialog'
import { mergeVerb } from './MergeConfirmDialog'
import { WarningsToAccept } from './WarningsToAccept'

// FixMessage is the text an approval after a fix pass sends: Your review's, or the pass's
// checklist.
export type FixMessage = 'review' | 'checklist'

// thenActions are what an approval after a fix pass can do next, in the order the dialog
// offers them: nothing more, auto-merge, or a merge now.
const thenActions = ['approve', 'approve_auto_merge', 'approve_merge'] as const

// approveThens are the approvals review offers now, enabled, in thenActions' order: the
// plain approval first, which the dialog starts on.
export function approveThens(review: Review): ReviewOffer[] {
  return thenActions.flatMap((action) => review.offers.filter((o) => o.action === action && o.enabled))
}

// thenWords name what an approval does next, and say how, with the pull request's own
// merge method.
function thenWords(action: ReviewAction, review: Review): { name: string; how: string } {
  const verb = mergeVerb(review.defaultMethod)

  switch (action) {
    case 'approve_auto_merge':
      return {
        name: 'Merge when ready',
        how: `Turns on auto-merge (${verb}): GitHub merges it once its required checks pass, the agent’s push’s included.`,
      }
    case 'approve_merge':
      return {
        name: `${verb.charAt(0).toUpperCase()}${verb.slice(1)} now`,
        how: `Merges it into ${review.baseRef === '' ? 'its base' : review.baseRef} as soon as GitHub can.`,
      }
    default:
      return { name: 'Just approve', how: 'Merging stays a step of its own.' }
  }
}

// firstLine is a text's first line that says something, for a choice's one-line preview.
function firstLine(text: string): string {
  return (
    text
      .split('\n')
      .map((line) => line.trim())
      .find((line) => line !== '') ?? ''
  )
}

export interface FixApproveDialogProps {
  review: Review
  // label names the plain approval, as Your review's button does ("Approve", or "Approve
  // with notes").
  label: string
  // text is what Your review sends with the approval, and checklist the fix pass's
  // checklist, '' when it has none to offer.
  text: string
  checklist: string
  // comments counts the line comments that go with it.
  comments: number
  onCancel: () => void
  // onConfirm sends the approval chosen, with body, accepting its warnings when it has any.
  onConfirm: (action: ReviewAction, body: string, accept: boolean) => void
}

// FixApproveDialog is the approval of a pull request a fix pass recommends approving, from
// Your review's button, asked every time whatever Confirm before posting says, since it
// holds the choices: the text it sends (Your review's, or the pass's checklist), and what
// comes next (just the approval, auto-merge, or a merge now), each only while the sheet
// offers it. It starts on Your review's text and the approval alone, shows exactly what is
// posted, and holds the merge back until its warnings are accepted, as a merge's own
// question does.
export function FixApproveDialog({
  review,
  label,
  text,
  checklist,
  comments,
  onCancel,
  onConfirm,
}: FixApproveDialogProps) {
  const id = useId()
  const [message, setMessage] = useState<FixMessage>('review')
  const thens = approveThens(review)
  const [then, setThen] = useState<ReviewAction>('approve')
  const [accepted, setAccepted] = useState(false)
  const chosen = thens.find((o) => o.action === then) ?? thens[0]
  const body = message === 'checklist' && checklist !== '' ? checklist : text
  const warnings = chosen?.warnings ?? []
  const where = `${review.repo}#${String(review.number)}`
  const messages: { value: FixMessage; name: string; text: string }[] = [
    { value: 'review', name: 'Your review', text },
    ...(checklist === '' ? [] : [{ value: 'checklist' as const, name: 'The fix’s checklist', text: checklist }]),
  ]

  return (
    <ConfirmDialog
      title={`Approve #${String(review.number)}?`}
      confirmLabel={chosen === undefined || chosen.action === 'approve' ? label : chosen.label}
      tone="primary"
      size="wide"
      confirmDisabled={chosen === undefined || (warnings.length > 0 && !accepted)}
      onConfirm={() => {
        if (chosen !== undefined) {
          onConfirm(chosen.action, body, warnings.length > 0)
        }
      }}
      onCancel={onCancel}
    >
      <p>
        This approves {where} on GitHub, at commit{' '}
        <span className="font-mono text-text">{review.head.slice(0, 7)}</span>, as you see it below.
      </p>
      {messages.length > 1 && (
        <fieldset className="mt-3 space-y-1.5">
          <legend className="mb-1 text-text">Message</legend>
          {messages.map((m) => (
            <label key={m.value} className="flex items-start gap-2 text-text">
              <input
                type="radio"
                name={`${id}-message`}
                className="radio mt-0.5"
                checked={message === m.value}
                onChange={() => {
                  setMessage(m.value)
                }}
              />
              <span className="min-w-0">
                {m.name}
                <span className="block truncate text-xs text-muted">
                  {firstLine(m.text) === '' ? 'No text' : firstLine(m.text)}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
      )}
      {body.trim() !== '' && <PostedText text={body} />}
      {comments > 0 && <p className="mt-2">{counted(comments, 'line comment goes', 'line comments go')} with it.</p>}
      {thens.length > 1 && (
        <fieldset className="mt-3 space-y-1.5">
          <legend className="mb-1 text-text">Then</legend>
          {thens.map((o) => {
            const words = thenWords(o.action, review)

            return (
              <label key={o.action} className="flex items-start gap-2 text-text">
                <input
                  type="radio"
                  name={`${id}-then`}
                  className="radio mt-0.5"
                  checked={chosen?.action === o.action}
                  onChange={() => {
                    setThen(o.action)
                    setAccepted(false)
                  }}
                />
                <span className="min-w-0">
                  {words.name}
                  <span className="block text-xs text-muted">{words.how}</span>
                </span>
              </label>
            )
          })}
        </fieldset>
      )}
      <WarningsToAccept warnings={warnings} accept="I’ve looked, go ahead" accepted={accepted} onAccept={setAccepted} />
    </ConfirmDialog>
  )
}

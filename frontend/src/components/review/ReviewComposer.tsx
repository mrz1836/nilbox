import type { RefObject } from 'react'

import { counted } from '../../lib/format'
import type { LaunchOptions } from '../../lib/launch'
import type { ReviewDraft } from '../../lib/reviewDrafts'
import { usePickReply } from '../../lib/usePickReply'
import { useQuery } from '../../lib/useQuery'
import {
  fillReply,
  reviewReplies,
  type AgentSession,
  type InboxItem,
  type ItemResolution,
  type ReplyAction,
  type Review,
  type ReviewAction,
  type ReviewOffer,
  type ReviewReplyList,
} from '../../platform'
import { quietButtonClass } from '../controls'
import { Composer } from '../conversation/Composer'
import type { MenuItem } from '../Menu'
import { ActionButton, menuOnly } from './ActionButton'

export interface ReviewComposerProps {
  review: Review
  item: InboxItem | undefined
  draft: ReviewDraft
  onDraft: (change: (draft: ReviewDraft) => ReviewDraft) => void
  // reply is the review's text and the replies to start it from (useReplyBody).
  reply: ReplyBody
  // selected is the action the button runs.
  selected: ReviewAction
  onRun: (action: ReviewAction) => void
  busy: boolean
  error: string
  launch: LaunchOptions | null
  resolution: ItemResolution | null
  sessions: readonly AgentSession[] | undefined
  onManageReplies?: (() => void) | undefined
  // onRemoveReview takes the user off the pull request's requested reviewers, from the
  // menu's foot, or is undefined while GitHub doesn't ask them by name.
  onRemoveReview?: (() => void) | undefined
  // textRef is the text box, which a quoted reply focuses.
  textRef?: RefObject<HTMLTextAreaElement | null>
  // actionLabel names an offer on the button and in its menu, as an approval that carries
  // a fix pass's notes reads "Approve with notes"; by default its own label.
  actionLabel?: (offer: ReviewOffer) => string
}

// ownLabel names an offer by its own label.
const ownLabel = (offer: ReviewOffer) => offer.label

// replyActionOf is the review an action's text goes with, which decides the replies the
// composer offers.
export function replyActionOf(action: ReviewAction): ReplyAction {
  switch (action) {
    case 'request_changes':
      return 'request_changes'
    case 'comment':
    case 'mark_ready':
    case 'convert_to_draft':
      return 'comment'
    case '':
    case 'approve':
    case 'approve_merge':
    case 'approve_auto_merge':
    case 'merge_now':
    case 'auto_merge':
    case 'merge_bypass':
    case 'approve_merge_bypass':
    case 'update_branch':
    case 'rebase_bot':
    case 'close':
    case 'approve_runs':
    case 'rerequest_review':
      return 'approve'
  }
}

// startsEmpty reports an action whose text starts empty rather than with the default reply:
// a change of the draft, whose comment, posted first, is only ever the user's own words or
// a reply they pick.
export function startsEmpty(action: ReviewAction): boolean {
  return action === 'mark_ready' || action === 'convert_to_draft'
}

// sentText is the text an action sends, from the composer's body: all of it, but for a
// close and a change of the draft, which send only what the user wrote or picked, never a
// default reply: a close and a conversion back to a draft are never the button, and so
// never the action the composer's default reply was filled in for, and marking a draft
// ready starts empty (startsEmpty).
export function sentText(action: ReviewAction, draft: ReviewDraft, body: string): string {
  return draft.edited || (action !== 'close' && !startsEmpty(action)) ? body : ''
}

// needsText says why an action is held back for want of text: a request for changes or a
// comment says something, in its text or in a line comment.
export function needsText(action: ReviewAction, body: string, comments: number): string {
  if ((action === 'request_changes' || action === 'comment') && body.trim() === '' && comments === 0) {
    return 'Write something, or add a line comment, first.'
  }

  return ''
}

// sendsText reports an offer whose action sends the text and line comments, as the backend
// marks it: one that submits a review of its own, or a merge or a close that posts them as
// a comment first.
export function sendsText(offer: ReviewOffer | undefined): boolean {
  return offer !== undefined && (offer.reviews || offer.commentsFirst)
}

// commentFirst says what a merge with no review of its own, or a close, posts as a comment
// first, as the backend marks its offer, or '' when it posts nothing: clearing the text,
// and the line comments, skips the comment. While GitHub can't take the comment, it says
// why instead, and how to go ahead without it, which holds the button back too (heldBack).
export function commentFirst(offer: ReviewOffer | undefined, body: string, comments: number): string {
  const text = body.trim() !== ''

  if (offer?.commentsFirst !== true || (!text && comments === 0)) {
    return ''
  }

  if (offer.commentBlocked !== '') {
    return offer.commentBlocked
  }

  return text ? 'Your text is posted as a comment first.' : 'Your line comments are posted as a comment first.'
}

// heldBack says why the window holds an offer's action back, or '': a request for changes
// or a comment with nothing to say, or a merge or a close whose comment GitHub can't take
// now.
export function heldBack(offer: ReviewOffer | undefined, body: string, comments: number): string {
  if (offer === undefined) {
    return ''
  }

  const reason = needsText(offer.action, body, comments)

  if (reason !== '' || offer.commentBlocked === '') {
    return reason
  }

  return commentFirst(offer, body, comments)
}

// ReplyBody is a review's text as the composer shows it, and the replies it offers.
export interface ReplyBody {
  // list is the replies for the review the selected action sends, with the defaults, or
  // undefined while they load.
  list: ReviewReplyList | undefined
  // fallback is the default reply for the pull request (fallbackOf), or 0.
  fallback: number
  // body is the text: the draft's once the user wrote any, else the default reply filled
  // in for the pull request.
  body: string
}

// fallbackOf is the reply a review of a pull request starts from, among list's: a bot's
// default on a bot's pull request, then, once a fix pass fixed the pull request and pushed
// its fixes (fixed), the default for pull requests you fixed, which only approvals have,
// then the default; 0 while the replies load.
export function fallbackOf(list: ReviewReplyList | undefined, isBot: boolean, fixed: boolean): number {
  if (list === undefined) {
    return 0
  }

  if (isBot) {
    return list.defaultBots
  }

  return fixed && list.defaultFixed !== 0 ? list.defaultFixed : list.default
}

// withNotes is text with notes added under it, a blank line between: the text as it is with
// no notes, and the notes alone with no text.
export function withNotes(text: string, notes: string): string {
  if (notes === '') {
    return text
  }

  const head = text.trim()

  return head === '' ? notes : `${head}\n\n${notes}`
}

// useReplyBody works out the review's text for the pull request with id, opened by a bot
// or not, and fixed by a fix pass or not, with the draft, for the action selected: the
// user's own once they wrote any, else the reply the action starts from, filled in, with
// notes under it, what a fix pass adds to the review that action sends (fixNotes). It is
// empty while the replies load.
export function useReplyBody(
  id: number,
  isBot: boolean,
  fixed: boolean,
  draft: ReviewDraft,
  action: ReviewAction,
  notes = '',
): ReplyBody {
  const replyAction = replyActionOf(action)
  const replies = useQuery(() => reviewReplies(replyAction), [replyAction])
  const list = replies.data
  const fallback = fallbackOf(list, isBot, fixed)
  const empty = startsEmpty(action)
  const filled = useQuery(() => fillReply(id, fallback), [id, fallback], {
    enabled: !draft.edited && fallback !== 0 && !empty,
  })
  const start = empty ? '' : list === undefined ? undefined : fallback === 0 ? '' : filled.data
  const body = draft.edited ? draft.body : start === undefined ? '' : withNotes(start, notes)

  return { list, fallback, body }
}

// ReviewComposer is where the review is written and sent: a reply from the library to start
// from (the default one for the review, and for a bot's or a person's pull request, fills
// the text until the user writes their own), the text, the line comments waiting to go,
// the action button, whose menu ends with Remove me as reviewer while GitHub asks the user
// by name, and a launch to ask a coding agent for its own review.
export function ReviewComposer({
  review,
  item,
  draft,
  onDraft,
  reply,
  selected,
  onRun,
  busy,
  error,
  launch,
  resolution,
  sessions,
  onManageReplies,
  onRemoveReview,
  textRef,
  actionLabel = ownLabel,
}: ReviewComposerProps) {
  const { list, fallback, body } = reply
  const offers = review.offers.map((o) => ({ ...o, label: actionLabel(o) }))
  const offerOf = (action: ReviewAction) => review.offers.find((o) => o.action === action)
  const offer = offerOf(selected)
  const firstNote = commentFirst(offer, body, draft.comments.length)
  // A note that says why the comment can't be posted holds the button back.
  const noteBlocks = firstNote !== '' && offer !== undefined && offer.commentBlocked !== ''
  const extra: MenuItem[] =
    onRemoveReview === undefined ? [] : [{ label: 'Remove me as reviewer', onSelect: onRemoveReview }]

  const picking = usePickReply(review.id, fillReply, (text, replyId) => {
    onDraft((d) => ({ ...d, body: text, edited: true, replyId }))
  })

  const replyItems = (): MenuItem[] => [
    ...(list?.replies ?? []).map((r) => ({
      label: r.nickname,
      hint: r.id === fallback ? 'default' : undefined,
      title: r.name,
      onSelect: () => {
        picking.pick(r.id)
      },
    })),
    {
      label: 'No reply',
      divided: true,
      onSelect: () => {
        picking.drop()
        onDraft((d) => ({ ...d, body: '', edited: true, replyId: 0 }))
      },
    },
    ...(onManageReplies === undefined ? [] : [{ label: 'Manage replies…', onSelect: onManageReplies }]),
  ]

  return (
    <Composer
      label="Your review"
      replies={replyItems}
      picking={picking}
      text={body}
      onText={(text) => {
        onDraft((d) => ({ ...d, body: text, edited: true }))
      }}
      textRef={textRef}
      lineComments={
        draft.comments.length > 0 && (
          <p className="flex items-center gap-2 text-xs text-muted">
            {counted(draft.comments.length, 'line comment', 'line comments')} go with the review.
            <button
              type="button"
              onClick={() => {
                onDraft((d) => ({ ...d, comments: [] }))
              }}
              className={quietButtonClass}
            >
              Discard
            </button>
          </p>
        )
      }
      error={error}
      actions={
        <ActionButton
          offers={offers}
          selected={selected}
          busy={busy}
          onSelect={(action) => {
            onDraft((d) => ({ ...d, action }))
          }}
          onRun={onRun}
          blocked={(action) => heldBack(offerOf(action), sentText(action, draft, body), draft.comments.length)}
          menuOnly={menuOnly}
          extra={extra}
        />
      }
      launch={launch}
      item={item}
      resolution={resolution}
      sessions={sessions}
      note={firstNote}
      noteBlocks={noteBlocks}
    />
  )
}

// What an action in the review sheet came to, as the sheet reads it: whether the sheet closes
// for it, and what of the draft stays when it doesn't. Only the sheet, loaded on demand, reads
// it; how its toast reads (reviewTone) is the inbox's too, so it lives apart, in the first
// paint.

import type { ReviewAction, ReviewResult } from '../platform'
import { emptyDraft, type ReviewDraft } from './reviewDrafts'

// closesSheet reports an outcome after which the user is done with the pull request, which
// closes the sheet: it merged, it closed, auto-merge is on, or their review went. Every step
// along the way, and an action whose merge, close, or change of the draft didn't happen,
// leaves the sheet open. Each outcome is named, so a new one has to be placed here.
export function closesSheet(result: ReviewResult): boolean {
  switch (result.outcome) {
    case 'merged':
    case 'closed':
    case 'auto_merge':
    case 'reviewed':
      return true
    case 'approved_not_merged':
    case 'commented_not_merged':
    case 'commented_not_closed':
    case 'commented_not_changed':
    case 'marked_ready':
    case 'converted_to_draft':
    case 'branch_updating':
    case 'asked_bot':
    case 'review_rerequested':
    case 'runs_approved':
    case 'runs_on_github':
    case 'pushed_since':
      return false
  }
}

// keptDraft is the draft once the sheet stays open after action came to result. When the
// action posted the text and line comments (a comment a merge, a close, or a change of the
// draft posted first, or an approval GitHub took whose merge it wouldn't make), only the
// files marked as viewed and the notices closed stay, so nothing posts twice. Otherwise all
// of it stays, with the chosen action back to the sheet's own when it was the one that ran,
// so the button moves on to what comes next, as the merge after Ready for review.
export function keptDraft(draft: ReviewDraft, result: ReviewResult, action: ReviewAction): ReviewDraft {
  if (result.commented || result.outcome === 'approved_not_merged') {
    return { ...emptyDraft, viewed: draft.viewed, closedNotices: draft.closedNotices }
  }

  return draft.action === action ? { ...draft, action: '' } : draft
}

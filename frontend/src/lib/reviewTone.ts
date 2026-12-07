// How an action in the review sheet reads in a toast, the inbox's after the sheet closes and the
// sheet's own while it stays open.

import type { ReviewResult } from '../platform'

// resultTone is how a review's outcome reads in the toast: a review GitHub took, an
// approval or the comment a merge, a close, or a change of the draft posted first, and a
// merge, a close, or a change it didn't make is a warning.
export function resultTone(result: ReviewResult): 'warning' | 'success' {
  return result.outcome === 'approved_not_merged' ||
    result.outcome === 'commented_not_merged' ||
    result.outcome === 'commented_not_closed' ||
    result.outcome === 'commented_not_changed'
    ? 'warning'
    : 'success'
}

import { describe, expect, it } from 'vitest'

import type { ReviewOutcome } from '../platform'
import { reviewResult } from '../test/fixtures'
import { emptyDraft, type ReviewDraft } from './reviewDrafts'
import { closesSheet, keptDraft } from './reviewResult'

// written is a draft with text, a line comment, a file marked as viewed, and the chosen
// action, Ready for review.
const written: ReviewDraft = {
  body: 'Ready for a look.',
  edited: true,
  replyId: 21,
  action: 'mark_ready',
  comments: [{ id: 1, path: 'cache/cache.go', side: 'RIGHT', line: 4, startLine: 0, body: 'Why?' }],
  viewed: ['cache/cache.go'],
  closedNotices: 'fix: Recommended: Approve.',
}

describe('closesSheet', () => {
  it('closes the sheet once the user is done with the pull request, and for nothing along the way', () => {
    const closes: Record<ReviewOutcome, boolean> = {
      merged: true,
      closed: true,
      auto_merge: true,
      reviewed: true,
      approved_not_merged: false,
      commented_not_merged: false,
      commented_not_closed: false,
      commented_not_changed: false,
      marked_ready: false,
      converted_to_draft: false,
      branch_updating: false,
      asked_bot: false,
      review_rerequested: false,
      runs_approved: false,
      runs_on_github: false,
      pushed_since: false,
    }

    const outcomes = Object.keys(closes) as ReviewOutcome[]

    expect(Object.fromEntries(outcomes.map((outcome) => [outcome, closesSheet(reviewResult({ outcome }))]))).toEqual(
      closes,
    )
  })
})

describe('keptDraft', () => {
  it('keeps only the files marked as viewed and the notices closed once the action posted the text', () => {
    const posted = { ...emptyDraft, viewed: ['cache/cache.go'], closedNotices: 'fix: Recommended: Approve.' }

    expect(
      keptDraft(written, reviewResult({ outcome: 'commented_not_changed', commented: true }), 'mark_ready'),
    ).toEqual(posted)
    expect(keptDraft(written, reviewResult({ outcome: 'marked_ready', commented: true }), 'mark_ready')).toEqual(posted)
    // An approval carries the text itself, whatever came of the merge.
    expect(keptDraft(written, reviewResult({ outcome: 'approved_not_merged' }), 'approve_merge')).toEqual(posted)
  })

  it('keeps the text and line comments when nothing posted them, the chosen action back to the sheet’s once it ran', () => {
    expect(keptDraft(written, reviewResult({ outcome: 'marked_ready' }), 'mark_ready')).toEqual({
      ...written,
      action: '',
    })
    // Another action than the one chosen leaves the choice alone, as Update branch from the
    // strip does.
    expect(keptDraft(written, reviewResult({ outcome: 'branch_updating' }), 'update_branch')).toBe(written)
  })
})

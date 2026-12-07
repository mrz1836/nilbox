import { describe, expect, it } from 'vitest'

import { reviewResult } from '../test/fixtures'
import { resultTone } from './reviewTone'

describe('resultTone', () => {
  it('warns of a comment GitHub took and a change of the draft it didn’t make', () => {
    expect(resultTone(reviewResult({ outcome: 'commented_not_changed' }))).toBe('warning')
    expect(resultTone(reviewResult({ outcome: 'approved_not_merged' }))).toBe('warning')
    expect(resultTone(reviewResult({ outcome: 'commented_not_merged' }))).toBe('warning')
    expect(resultTone(reviewResult({ outcome: 'commented_not_closed' }))).toBe('warning')
    expect(resultTone(reviewResult({ outcome: 'marked_ready' }))).toBe('success')
    expect(resultTone(reviewResult({ outcome: 'converted_to_draft' }))).toBe('success')
    expect(resultTone(reviewResult({ outcome: 'branch_updating' }))).toBe('success')
  })
})

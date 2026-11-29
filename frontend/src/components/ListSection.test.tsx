import { describe, expect, it } from 'vitest'

import { setAsideTab } from './ListSection'

describe('setAsideTab', () => {
  it('writes its count as the list’s own tab writes an unfiltered one, and none while empty', () => {
    expect(setAsideTab('snoozed', 'Snoozed', 1000, false).count).toBe('1000')
    expect(setAsideTab('muted', 'Muted', 3, true)).toMatchObject({ count: '3', filtered: true, title: 'Muted' })
    expect(setAsideTab('dismissed', 'Dismissed', 0, false).count).toBe('')
  })
})

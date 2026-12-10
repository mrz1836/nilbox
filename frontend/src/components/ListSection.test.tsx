import { describe, expect, it, vi } from 'vitest'

import { setAsideTab } from './ListSection'

// ListSection's module imports the platform; its fake stands in, so the test never loads the
// desktop runtime, whose timers outlive the test and fail the run once its window is gone.
vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

describe('setAsideTab', () => {
  it('writes its count as the list’s own tab writes an unfiltered one, and none while empty', () => {
    expect(setAsideTab('snoozed', 'Snoozed', 1000, false).count).toBe('1000')
    expect(setAsideTab('muted', 'Muted', 3, true)).toMatchObject({ count: '3', filtered: true, title: 'Muted' })
    expect(setAsideTab('dismissed', 'Dismissed', 0, false).count).toBe('')
  })
})

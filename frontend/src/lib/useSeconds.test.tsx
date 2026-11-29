import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { FIXED_NOW, withClock } from '../test/clock'
import { createClock } from './useNow'
import { useSeconds } from './useSeconds'

describe('useSeconds', () => {
  it('moves on every second while live, from the window’s clock until the first second', () => {
    vi.useFakeTimers({ now: FIXED_NOW })
    const clock = createClock(() => new Date(), 60_000)
    const { result } = renderHook(() => useSeconds(true), { wrapper: withClock(clock) })

    expect(result.current).toBe(FIXED_NOW.getTime())

    act(() => {
      vi.advanceTimersByTime(3000)
    })

    expect(result.current).toBe(FIXED_NOW.getTime() + 3000)
  })

  it('keeps to the window’s clock, with no timer of its own, while not live', () => {
    vi.useFakeTimers({ now: FIXED_NOW })
    const clock = createClock(() => new Date(), 60_000)
    const { result, rerender } = renderHook(({ live }) => useSeconds(live), {
      wrapper: withClock(clock),
      initialProps: { live: true },
    })

    rerender({ live: false })
    act(() => {
      vi.advanceTimersByTime(5000)
    })

    expect(result.current).toBe(FIXED_NOW.getTime())
    expect(vi.getTimerCount()).toBe(1)
  })
})

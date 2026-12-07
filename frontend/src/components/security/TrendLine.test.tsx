import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { createClock } from '../../lib/useNow'
import { renderAt, withClock } from '../../test/clock'
import { securityTrend } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { TrendLine } from './TrendLine'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// line is the drawing's line of a kind: its points, as x,y pairs.
function line(kind: 'opened' | 'closed'): [number, number][] {
  const points = document.querySelector(`polyline[data-line="${kind}"]`)?.getAttribute('points') ?? ''

  return points.split(' ').map((p) => p.split(',').map(Number) as [number, number])
}

// hover moves the pointer over the drawing at x, of a drawing 300 wide.
function hover(x: number) {
  const box = document.querySelector('[data-trend-line]') as HTMLElement

  vi.spyOn(box, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 300, 58))
  fireEvent.mouseMove(box, { clientX: x })
}

describe('TrendLine', () => {
  it('draws the alerts opened and closed over 30 days as running totals, with a legend', async () => {
    renderAt(<TrendLine version="v1" />)

    const drawing = await screen.findByRole('img', { name: /^Alerts opened and closed/ })

    expect(drawing).toHaveAccessibleName(
      'Alerts opened and closed over the last 30 days, running totals: 10 opened, 12 closed',
    )
    expect(screen.getByText(/^Opened/)).toHaveTextContent('Opened 10')
    expect(screen.getByText(/^Closed/)).toHaveTextContent('Closed 12')
    expect(drawing.closest('[title]')).toHaveAttribute(
      'title',
      'Every repository the sweep reads, whatever the filter shows',
    )

    const opened = line('opened')
    const closed = line('closed')

    expect(opened).toHaveLength(30)
    expect(opened[0]?.[0]).toBe(0)
    expect(opened[0]?.[1]).toBeCloseTo(55 - (1 / 12) * 50, 1)
    // The higher total reaches the top of the drawing, the other in proportion to it.
    expect(closed.at(-1)).toEqual([300, 5])
    expect(opened.at(-1)?.[1]).toBeCloseTo(55 - (10 / 12) * 50, 1)
    expect(closed.slice(0, 4).every(([, y]) => y === 55)).toBe(true)
    // Its colors are the theme's tokens.
    expect(document.querySelector('polyline[data-line="opened"]')).toHaveClass('stroke-accent')
    expect(document.querySelector('polyline[data-line="closed"]')).toHaveClass('stroke-info')
  })

  it('reads out the day under the pointer, and stops when it leaves', async () => {
    renderAt(<TrendLine version="v1" />)
    await screen.findByRole('img', { name: /^Alerts opened and closed/ })

    hover(300)
    expect(document.querySelector('[data-readout]')).toHaveTextContent('Today · 10 opened · 12 closed')

    hover(0)
    expect(document.querySelector('[data-readout]')).toHaveTextContent(/^May 17, 2026 · 1 opened · 0 closed$/)

    fireEvent.mouseLeave(document.querySelector('[data-trend-line]') as HTMLElement)
    expect(document.querySelector('[data-readout]')).toBeNull()
  })

  it('reads the trend again as the view changes, and says when it couldn’t', async () => {
    const { rerender } = renderAt(<TrendLine version="v1" />)
    await screen.findByRole('img', { name: /^Alerts opened and closed/ })

    platform.securityTrend.mockRejectedValue(new Error('the database is busy'))
    rerender(<TrendLine version="v2" />)

    await waitFor(() => {
      expect(platform.securityTrend).toHaveBeenCalledTimes(2)
    })
    // A failed read keeps the last days it read.
    expect(screen.getByRole('img', { name: /10 opened, 12 closed/ })).toBeInTheDocument()
  })

  it('reads the trend again once the user’s day turns over while it shows, the view unchanged', async () => {
    vi.useFakeTimers({ now: new Date('2026-06-15T23:59:30Z'), toFake: ['Date', 'setInterval', 'clearInterval'] })
    render(<TrendLine version="v1" />, { wrapper: withClock(createClock()) })
    await act(() => Promise.resolve())

    expect(platform.securityTrend).toHaveBeenCalledOnce()

    // The clock's next tick is past midnight: a new day, so the days are read again.
    act(() => {
      vi.advanceTimersByTime(60_000)
    })

    expect(platform.securityTrend).toHaveBeenCalledTimes(2)

    // A tick later the same day reads nothing more.
    act(() => {
      vi.advanceTimersByTime(60_000)
    })

    expect(platform.securityTrend).toHaveBeenCalledTimes(2)
  })

  it('says it couldn’t read the days when the first read fails, and nothing yet with no day', async () => {
    platform.securityTrend.mockRejectedValue(new Error('the database is busy'))
    const { unmount } = renderAt(<TrendLine version="v1" />)

    expect(await screen.findByText('Couldn’t read the last 30 days')).toBeInTheDocument()
    unmount()

    platform.securityTrend.mockResolvedValue(securityTrend({ days: [] }))
    renderAt(<TrendLine version="v1" />)

    expect(await screen.findByText('Nothing yet')).toBeInTheDocument()
  })
})

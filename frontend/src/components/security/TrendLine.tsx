import { useState, type MouseEvent } from 'react'

import { formatCount } from '../../lib/format'
import { formatDay } from '../../lib/time'
import { useNowAs } from '../../lib/useNow'
import { useQuery } from '../../lib/useQuery'
import { securityTrend, type SecurityTrendDay } from '../../platform'

// localDay is the user's own day at now, which the trend's days are counted in: it changes
// at their midnight.
function localDay(now: Date): string {
  return `${String(now.getFullYear())}-${String(now.getMonth() + 1)}-${String(now.getDate())}`
}

// width and height are the drawing's own box, which stretches to the part's width; base is
// where a line at none runs, and room how far above it the highest count reaches.
const width = 300
const height = 58
const base = height - 3
const room = height - 8

// runningTotals sums each day's count of one kind from the first day on.
function runningTotals(days: readonly SecurityTrendDay[], kind: 'opened' | 'closed'): number[] {
  let total = 0

  return days.map((d) => (total += d[kind]))
}

// xOf is where the ith of n days sits across the drawing.
function xOf(i: number, n: number): number {
  return n <= 1 ? 0 : (i / (n - 1)) * width
}

// pointsOf are a line's points through totals, top the highest count either line reaches.
function pointsOf(totals: readonly number[], top: number): string {
  return totals.map((v, i) => `${xOf(i, totals.length).toFixed(1)},${(base - (v / top) * room).toFixed(1)}`).join(' ')
}

// dayName names the ith of n days as the readout says it: "Today", or its date.
function dayName(days: readonly SecurityTrendDay[], i: number): string {
  const day = days[i]?.day ?? ''

  return i === days.length - 1 ? 'Today' : formatDay(`${day}T00:00:00Z`)
}

// TrendLine draws how many alerts opened and closed over the last 30 days, as two running
// totals in the theme's colors (opened in the accent, closed in info), with a legend and a
// readout of the day under the pointer. It reads the trend apart from the view, on every
// repository the sweep reads whatever the filter shows, and again each time the view changes
// (version), since an alert opened or closed changes both, and each time the user's day
// turns over while it shows (the window's clock, within its minute's tick), since a view
// that changed nothing keeps its version past midnight. Closed is GitHub's word: a fix and
// a dismissal on GitHub look the same from what the app reads.
export function TrendLine({ version }: { version: string }) {
  const day = useNowAs(localDay)
  const trend = useQuery(securityTrend, [version, day], { log: 'Could not read the Security tab’s trend' })
  const [at, setAt] = useState<number | null>(null)
  const days = trend.data?.days ?? []

  if (trend.data === undefined || days.length === 0) {
    return (
      <p className="flex h-14.5 items-center text-xs text-muted">
        {trend.error !== '' ? 'Couldn’t read the last 30 days' : trend.data === undefined ? '' : 'Nothing yet'}
      </p>
    )
  }

  const opened = runningTotals(days, 'opened')
  const closed = runningTotals(days, 'closed')
  const openedAll = opened.at(-1) ?? 0
  const closedAll = closed.at(-1) ?? 0
  const top = Math.max(1, openedAll, closedAll)
  const n = days.length

  const follow = (e: MouseEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect()

    if (box.width > 0) {
      setAt(Math.round(Math.min(1, Math.max(0, (e.clientX - box.left) / box.width)) * (n - 1)))
    }
  }

  return (
    <div title="Every repository the sweep reads, whatever the filter shows">
      {/* eslint-disable-next-line jsx-a11y/no-static-element-interactions -- the pointer only moves the readout; the drawing's name and the legend say its totals */}
      <div
        data-trend-line
        className="relative"
        onMouseMove={follow}
        onMouseLeave={() => {
          setAt(null)
        }}
      >
        <svg
          viewBox={`0 0 ${String(width)} ${String(height)}`}
          preserveAspectRatio="none"
          role="img"
          aria-label={`Alerts opened and closed over the last ${String(n)} days, running totals: ${formatCount(openedAll)} opened, ${formatCount(closedAll)} closed`}
          className="block h-14.5 w-full overflow-visible"
        >
          <line x1={0} x2={width} y1={base} y2={base} className="stroke-border" vectorEffect="non-scaling-stroke" />
          <polyline
            data-line="closed"
            points={pointsOf(closed, top)}
            strokeWidth={2}
            strokeLinecap="round"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
            className="fill-none stroke-info"
          />
          <polyline
            data-line="opened"
            points={pointsOf(opened, top)}
            strokeWidth={2}
            strokeLinecap="round"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
            className="fill-none stroke-accent"
          />
          {at !== null && (
            <line
              x1={xOf(at, n)}
              x2={xOf(at, n)}
              y1={0}
              y2={height}
              strokeDasharray="2 2"
              vectorEffect="non-scaling-stroke"
              className="stroke-muted"
            />
          )}
        </svg>
        {at !== null && (
          <span
            data-readout
            style={{ left: `${String(Math.min(80, Math.max(20, (at / Math.max(1, n - 1)) * 100)))}%` }}
            className="pointer-events-none absolute -top-1 -translate-x-1/2 -translate-y-full rounded-md border border-border bg-raised px-1.75 py-0.5 text-caption whitespace-nowrap text-muted shadow-float"
          >
            <b className="font-semibold text-text">{dayName(days, at)}</b> · {formatCount(opened[at] ?? 0)} opened ·{' '}
            {formatCount(closed[at] ?? 0)} closed
          </span>
        )}
      </div>
      <p className="mt-1.5 flex flex-wrap gap-x-3 gap-y-0.5 text-caption text-muted [&_b]:text-text [&_b]:tabular-nums">
        <span className="inline-flex items-center gap-1.25">
          <span aria-hidden="true" className="h-0.5 w-3 rounded-full bg-accent" />
          Opened <b>{formatCount(openedAll)}</b>
        </span>
        <span className="inline-flex items-center gap-1.25">
          <span aria-hidden="true" className="h-0.5 w-3 rounded-full bg-info" />
          Closed <b>{formatCount(closedAll)}</b>
        </span>
        <span>running totals</span>
      </p>
    </div>
  )
}

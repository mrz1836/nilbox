import { useEffect, useRef, useState, type ReactNode } from 'react'

import { scrollerOf } from '../../lib/scroll'
import { picksName, picksOf, picksWords, type Picked } from '../../lib/securitySelect'
import { ghostButtonClass, iconButtonClass, primaryButtonClass } from '../controls'
import { ArchiveIcon, SparkIcon, XIcon } from '../icons'
import { SnoozeSplit } from '../TriageControls'

// BulkFoot is where select mode's bar shows, at the foot of the list's frame, as its last two
// children, both always there: the room the bar takes at the list's end, and the slot that
// holds the bar at the window's foot as the list scrolls (sticky), the bar laid over it. So
// a tick that shows the bar, or leaving select mode, never makes the sticky element's layer
// (WebKit holds one in a layer of its own, and making it holds back the frame after it by
// two), never turns the list's panel last of the frame (which has WebKit restyle every card
// drawn), and moves nothing in the list while its end is far off: the room opens only while
// the bar shows and the list's end is within a screen of sight (an IntersectionObserver on
// the page's scroller, as LoadMore's), so the bar never covers the last card, and growing the
// list while its end is off screen, which holds back the frame after it too, waits until the
// end comes near. The room is as tall as the bar and the gap under it, wrapped or not.
export function BulkFoot({ children }: { children: ReactNode }) {
  const room = useRef<HTMLDivElement>(null)
  const bar = useRef<HTMLDivElement>(null)
  // near reports the list's end within a screen of sight; without an IntersectionObserver
  // (jsdom), always.
  const [near, setNear] = useState(true)
  // tall is the bar's height and the gap under it, once measured.
  const [tall, setTall] = useState(0)
  const shown = children !== null && children !== false && children !== undefined

  useEffect(() => {
    const el = room.current

    if (el === null || typeof IntersectionObserver === 'undefined') {
      return undefined
    }

    const seen = new IntersectionObserver(
      (entries) => {
        const last = entries.at(-1)

        if (last !== undefined) {
          setNear(last.isIntersecting)
        }
      },
      { root: scrollerOf(el), rootMargin: '0px 0px 100% 0px' },
    )

    seen.observe(el)

    return () => {
      seen.disconnect()
    }
  }, [])

  useEffect(() => {
    const el = bar.current

    if (!shown || el === null) {
      return undefined
    }

    const sizes = new ResizeObserver(() => {
      setTall(el.offsetHeight)
    })

    sizes.observe(el)

    return () => {
      sizes.disconnect()
    }
  }, [shown])

  // A bar not measured yet takes the room of one line of it and the gap under it.
  const open = shown && near

  return (
    <>
      <div
        ref={room}
        data-bulk-room
        aria-hidden="true"
        className={open && tall === 0 ? 'h-15' : undefined}
        style={open && tall > 0 ? { height: tall } : undefined}
      />
      <div data-bulk-slot className="sticky bottom-0 z-30 h-0">
        {shown && (
          <div ref={bar} className="absolute inset-x-3 bottom-0 pb-3">
            {children}
          </div>
        )}
      </div>
    </>
  )
}

export interface BulkBarProps {
  // picked are the repositories with fixes ticked, in Go's order.
  picked: readonly Picked[]
  snoozeDays: number
  // busy holds the bar's actions while one reads what it acts on (a snooze while busy does
  // nothing: the tab drops it).
  busy: boolean
  // onFix opens Fix, one session each; onSnooze and onDismiss set the fixes' alerts aside;
  // onSnoozeSettings opens the snooze settings, from the snooze's menu; onClear unticks
  // every fix.
  onFix: () => void
  onSnooze: (days: number) => void
  onDismiss: () => void
  onSnoozeSettings: () => void
  onClear: () => void
}

// BulkBar is select mode's bar, shown while anything is ticked in the slot the tab keeps held
// at the bottom of the list as the user scrolls (SecurityView's data-bulk-slot): what is ticked, "2 repositories · 26 fixes selected · 117 alerts",
// then ✦ Fix, one session each…, which opens the dialog that launches one session per
// repository, the inbox's Snooze split button and Dismiss for every alert of the fixes
// ticked (on this Mac: GitHub never hears), and ✕, which unticks them all.
export function BulkBar({
  picked,
  snoozeDays,
  busy,
  onFix,
  onSnooze,
  onDismiss,
  onSnoozeSettings,
  onClear,
}: BulkBarProps) {
  const picks = picksOf(picked)
  const words = picksWords(picks)
  const name = picksName(picked)

  return (
    <div
      data-bulk-bar
      role="region"
      aria-label="Selection"
      className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface py-2 pr-2 pl-3.5 text-body shadow-float"
    >
      <span className="min-w-0">
        <strong className="font-semibold text-text tabular-nums">{words.strong}</strong> selected
        <span className="text-muted tabular-nums"> · {words.alerts}</span>
      </span>
      <span className="grow" />
      <button
        type="button"
        aria-haspopup="dialog"
        title="Fix the fixes ticked: one session, one worktree, and one pull request for each repository"
        disabled={busy}
        onClick={onFix}
        className={`${primaryButtonClass} shrink-0`}
      >
        <SparkIcon className="size-3.5 shrink-0" />
        Fix, one session each…
      </button>
      <SnoozeSplit what={name} snooze={{ snoozeDays, onSnooze, onChangeDefault: onSnoozeSettings }} />
      <button
        type="button"
        aria-label={`Dismiss ${name}`}
        title="Dismiss every alert of the fixes ticked, until you restore them. GitHub never hears, so they stay open there"
        disabled={busy}
        onClick={onDismiss}
        className={`${ghostButtonClass} disabled:opacity-disabled`}
      >
        <ArchiveIcon className="size-3.5" />
        Dismiss
      </button>
      <button
        type="button"
        aria-label="Clear the selection"
        title="Clear the selection"
        onClick={onClear}
        className={iconButtonClass}
      >
        <XIcon className="size-4" />
      </button>
    </div>
  )
}

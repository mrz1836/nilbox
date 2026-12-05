import { useEffect, useEffectEvent, useRef } from 'react'

import { scrollerOf } from '../lib/scroll'
import { quietButtonClass } from './controls'

export interface LoadMoreProps {
  // more reports more of the list to show; without it, nothing shows and nothing is asked.
  more: boolean
  // loading reports more being read now, which holds the button, saying busyLabel.
  loading?: boolean
  onMore: () => void
  // label is the button's words, as "Show earlier days", and busyLabel its words while more
  // is read.
  label: string
  busyLabel?: string
  // ahead is how far before the list's end comes into sight more is asked for, as a margin
  // around the list's scroller ('100% 0px': a screen ahead); none, as the end comes into
  // sight.
  ahead?: string
}

// LoadMore asks for more of a list as the list's end comes near, and offers a button for
// it, which works wherever the end can't be seen coming: a screen reader's, or a test's
// (jsdom has no IntersectionObserver). It watches the end against the list's scroller
// (scrollerOf), ahead of it by ahead. It asks once each time the end comes near: a list
// that draws more of itself on each ask keys its LoadMore by how much it draws, so each
// growth watches afresh, and one whose end is still near asks again.
export function LoadMore({ more, loading = false, onMore, label, busyLabel = label, ahead }: LoadMoreProps) {
  const ref = useRef<HTMLDivElement>(null)
  const onSeen = useEffectEvent(() => {
    if (more && !loading) {
      onMore()
    }
  })

  useEffect(() => {
    const el = ref.current

    if (el === null || typeof IntersectionObserver === 'undefined') {
      return
    }

    const seen = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          onSeen()
        }
      },
      { root: scrollerOf(el), rootMargin: ahead ?? '0px' },
    )

    seen.observe(el)

    return () => {
      seen.disconnect()
    }
  }, [ahead])

  return (
    <div ref={ref} className="flex justify-center py-3">
      {more && (
        <button type="button" disabled={loading} onClick={onMore} className={quietButtonClass}>
          {loading ? busyLabel : label}
        </button>
      )}
    </div>
  )
}

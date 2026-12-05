import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { LoadMore } from './LoadMore'

// Watched is an IntersectionObserver as a test stands it in, jsdom having none: what it
// watches, against what, and whether it stopped.
interface Watched {
  targets: Element[]
  options: IntersectionObserverInit | undefined
  disconnected: boolean
  // see tells it its targets came into sight, or left it.
  see: (intersecting: boolean) => void
}

// observing stands an IntersectionObserver in for the test, and returns each one made.
function observing(): Watched[] {
  const made: Watched[] = []

  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
        const watched: Watched = {
          targets: [],
          options,
          disconnected: false,
          see: (intersecting) => {
            act(() => {
              callback(
                watched.targets.map(
                  (target) => ({ isIntersecting: intersecting, target }) as IntersectionObserverEntry,
                ),
                this as unknown as IntersectionObserver,
              )
            })
          },
        }

        made.push(watched)
        this.watched = watched
      }

      watched: Watched

      observe(el: Element) {
        this.watched.targets.push(el)
      }

      disconnect() {
        this.watched.disconnected = true
      }
    },
  )

  return made
}

describe('LoadMore', () => {
  it('offers its button where the list’s end can’t be seen coming, and says while more is read', async () => {
    const onMore = vi.fn()
    const { rerender } = render(<LoadMore more onMore={onMore} label="Show earlier days" busyLabel="Reading…" />)

    await userEvent.click(screen.getByRole('button', { name: 'Show earlier days' }))
    expect(onMore).toHaveBeenCalledOnce()

    rerender(<LoadMore more loading onMore={onMore} label="Show earlier days" busyLabel="Reading…" />)
    expect(screen.getByRole('button', { name: 'Reading…' })).toBeDisabled()

    rerender(<LoadMore more={false} onMore={onMore} label="Show earlier days" />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('asks for more as the list’s end comes near its scroller, ahead of it by ahead', () => {
    const made = observing()
    const onMore = vi.fn()
    const { unmount } = render(
      <div data-testid="scroller" style={{ overflowY: 'auto' }}>
        <LoadMore more onMore={onMore} label="Show more" ahead="100% 0px" />
      </div>,
    )
    const watched = made[0]

    if (watched === undefined) {
      throw new Error('nothing watched the end')
    }

    expect(watched.options).toEqual({ root: screen.getByTestId('scroller'), rootMargin: '100% 0px' })

    watched.see(false)
    expect(onMore).not.toHaveBeenCalled()

    watched.see(true)
    expect(onMore).toHaveBeenCalledOnce()

    unmount()
    expect(watched.disconnected).toBe(true)
  })

  it('asks for nothing while more is read, or there is no more', () => {
    const made = observing()
    const onMore = vi.fn()
    const { rerender } = render(<LoadMore more loading onMore={onMore} label="Show more" />)

    expect(made[0]?.options?.rootMargin).toBe('0px')
    made[0]?.see(true)

    rerender(<LoadMore more={false} onMore={onMore} label="Show more" />)
    made[0]?.see(true)
    expect(onMore).not.toHaveBeenCalled()
  })
})

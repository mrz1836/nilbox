import { act, render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { followResizes } from '../../test/stubs'
import { BulkFoot } from './BulkBar'

// Seen is the IntersectionObserver a test stands in, jsdom having none: what it watches,
// against what, and a way to tell it its target came into sight or left it.
interface Seen {
  targets: Element[]
  options: IntersectionObserverInit | undefined
  see: (intersecting: boolean) => void
}

// observing stands an IntersectionObserver in, and returns each one made.
function observing(): Seen[] {
  const made: Seen[] = []

  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
        const seen: Seen = {
          targets: [],
          options,
          see: (intersecting) => {
            act(() => {
              callback(
                seen.targets.map((target) => ({ isIntersecting: intersecting, target }) as IntersectionObserverEntry),
                this as unknown as IntersectionObserver,
              )
            })
          },
        }

        made.push(seen)
        this.seen = seen
      }

      seen: Seen

      observe(el: Element) {
        this.seen.targets.push(el)
      }

      disconnect() {
        // Nothing to stop.
      }
    },
  )

  return made
}

// Frame is a list's frame with its foot, the bar in it while shown.
function Frame({ shown }: { shown: boolean }) {
  return (
    <section aria-label="Security alerts">
      <div data-list />
      <BulkFoot>{shown && <div data-bulk-bar>2 repositories · 3 fixes selected</div>}</BulkFoot>
    </section>
  )
}

const frame = () => document.querySelector('section') as HTMLElement
const room = () => frame().querySelector('[data-bulk-room]') as HTMLElement
const slot = () => frame().querySelector('[data-bulk-slot]') as HTMLElement

describe('BulkFoot', () => {
  it('holds the room and the sticky slot always, the slot last, and lays the bar over the slot', () => {
    const { rerender } = render(<Frame shown={false} />)
    const before = Array.from(frame().children)

    expect(frame().lastElementChild).toBe(slot())
    expect(slot()).toHaveClass('sticky', 'h-0')
    expect(slot()).toBeEmptyDOMElement()
    expect(room()).toHaveAttribute('aria-hidden', 'true')
    expect(room().className).toBe('')

    rerender(<Frame shown />)

    const bar = frame().querySelector('[data-bulk-bar]')
    expect(bar?.parentElement?.parentElement).toBe(slot())
    expect(bar?.parentElement).toHaveClass('absolute', 'bottom-0', 'pb-3')
    expect(Array.from(frame().children), 'the same children with the bar shown').toEqual(before)

    rerender(<Frame shown={false} />)

    expect(slot()).toBeEmptyDOMElement()
    expect(Array.from(frame().children), 'the same children once it hides').toEqual(before)
  })

  it('opens the room only while the list’s end is within a screen of sight, as tall as the bar', () => {
    const made = observing()
    const resizes = followResizes()
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(70)
    const { rerender } = render(<Frame shown={false} />)
    const seen = made[0]

    // It watches the room from the start, a screen ahead of the end.
    expect(made).toHaveLength(1)
    expect(seen?.targets).toEqual([room()])
    expect(seen?.options?.rootMargin).toBe('0px 0px 100% 0px')

    // The end far off: a tick shows the bar and moves nothing in the list.
    seen?.see(false)
    rerender(<Frame shown />)

    expect(room().className).toBe('')
    expect(room().style.height).toBe('')

    // The end comes near: the room opens, a line of the bar tall until it is measured.
    seen?.see(true)

    expect(room()).toHaveClass('h-15')

    resizes.resize()

    expect(room().className).toBe('')
    expect(room().style.height).toBe('70px')

    // The bar hides: the room closes, wherever the end is.
    rerender(<Frame shown={false} />)

    expect(room().style.height).toBe('')
    expect(room().className).toBe('')
  })
})

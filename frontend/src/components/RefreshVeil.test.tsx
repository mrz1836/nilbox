import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { RefreshVeil } from './RefreshVeil'

beforeEach(() => {
  vi.useFakeTimers()
})

// note is the status that says the sheet loads, or null.
function note(): HTMLElement | null {
  return screen.queryByRole('status')
}

describe('RefreshVeil', () => {
  it('leaves the body as it is while nothing loads', () => {
    render(
      <RefreshVeil refreshing={false} readAt="14m ago" target="acme-org/api#212" noun="the pull request">
        <p>The body</p>
      </RefreshVeil>,
    )

    const body = screen.getByText('The body')
    expect(note()).toBeNull()
    expect(body.closest('[aria-busy]')).toHaveAttribute('aria-busy', 'false')
    expect(body.closest('.refresh-dim')).toBeNull()
  })

  it('dims the copy read before under a note of its age while it is read again', () => {
    render(
      <RefreshVeil refreshing readAt="14m ago" target="acme-org/api#212" noun="the pull request">
        <p>The body</p>
      </RefreshVeil>,
    )

    const body = screen.getByText('The body')
    expect(note()).toHaveTextContent('Updating from GitHub…showing what was read 14m ago')
    expect(body.closest('[aria-busy]')).toHaveAttribute('aria-busy', 'true')
    expect(body.closest('.refresh-dim')).not.toBeNull()
  })

  it('names what it reads while nothing was read yet, or calls it by its noun', () => {
    const { rerender } = render(
      <RefreshVeil refreshing readAt="" target="acme-org/api#212" noun="the pull request">
        <p>The placeholders</p>
      </RefreshVeil>,
    )

    expect(note()).toHaveTextContent('Reading acme-org/api#212 from GitHub…')
    expect(note()).not.toHaveTextContent('showing what was read')
    expect(screen.getByText('The placeholders').closest('.refresh-dim')).not.toBeNull()

    rerender(
      <RefreshVeil refreshing readAt="" target="" noun="the issue">
        <p>The placeholders</p>
      </RefreshVeil>,
    )
    expect(note()).toHaveTextContent('Reading the issue from GitHub…')
  })

  it('counts the seconds of a slow read, unannounced, afresh for each read', () => {
    const veil = (refreshing: boolean) => (
      <RefreshVeil refreshing={refreshing} readAt="1m ago" target="" noun="the pull request">
        <p>The body</p>
      </RefreshVeil>
    )
    const { rerender } = render(veil(true))

    act(() => {
      vi.advanceTimersByTime(2000)
    })
    expect(screen.queryByText('2s'), 'a quick read is never counted').not.toBeInTheDocument()

    act(() => {
      vi.advanceTimersByTime(2000)
    })
    expect(screen.getByText('4s')).toHaveAttribute('aria-hidden', 'true')

    rerender(veil(false))
    rerender(veil(true))
    expect(screen.queryByText(/\ds$/), 'the next read counts from nothing').not.toBeInTheDocument()
  })
})

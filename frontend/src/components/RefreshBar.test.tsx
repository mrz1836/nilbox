import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { RefreshBar } from './RefreshBar'

describe('RefreshBar', () => {
  it('keeps the page’s end and How to read together at the row’s right end, after what the read says', async () => {
    const onOpen = vi.fn()
    render(
      <RefreshBar
        label="Check now"
        busyLabel="Checking…"
        busy={false}
        onRefresh={vi.fn()}
        end={<button type="button">Waiting on 3 people</button>}
        guide={{ label: 'How to read the Security tab', onOpen }}
      >
        <span>Read just now</span>
      </RefreshBar>,
    )

    const guide = screen.getByRole('button', { name: 'How to read the Security tab' })
    const end = guide.parentElement as HTMLElement

    expect(end).toContainElement(screen.getByRole('button', { name: 'Waiting on 3 people' }))
    expect(end.className).toContain('ml-auto')
    expect(end.previousElementSibling).toHaveTextContent('Read just now')
    expect(end.lastElementChild).toBe(guide)

    await userEvent.click(guide)
    expect(onOpen).toHaveBeenCalledOnce()
  })

  it('leaves the right end empty with neither', () => {
    const { container } = render(
      <RefreshBar label="Refresh" busyLabel="Refreshing…" busy={false} onRefresh={vi.fn()}>
        <span>Last refreshed 2m ago</span>
      </RefreshBar>,
    )

    expect(container.querySelector('.ml-auto')).toBeNull()
  })
})

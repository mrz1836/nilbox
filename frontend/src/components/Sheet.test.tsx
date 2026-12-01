import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { MenuButton } from './Menu'
import { Sheet } from './Sheet'

// Body is a sheet's content: its title and a step arrow, disabled at the list's end.
function Body({ end = false }: { end?: boolean }) {
  return (
    <>
      <h2 id="title">Parser drops the trailing newline</h2>
      <button type="button" data-step="next" disabled={end}>
        Next
      </button>
    </>
  )
}

describe('Sheet', () => {
  it('starts focus on the sheet itself', () => {
    render(
      <Sheet labelledBy="title" onClose={vi.fn()}>
        <Body />
      </Sheet>,
    )

    expect(screen.getByRole('dialog', { name: 'Parser drops the trailing newline' })).toHaveAttribute('open')
    expect(document.activeElement).toBe(screen.getByRole('dialog').firstElementChild)
  })

  it('draws the sheet in its body, the dialog filling the window unseen at its corner', () => {
    render(
      <Sheet labelledBy="title" onClose={vi.fn()}>
        <Body />
      </Sheet>,
    )

    // The desktop's WebKit could draw a pane that scrolls inside the sheet shifted by the
    // dialog's own offset from the window's corner, so the dialog keeps none.
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveClass('m-0', 'size-full', 'bg-transparent', 'p-6', 'overflow-clip')
    expect(dialog).not.toHaveClass('m-auto', 'border', 'rounded-xl')
    expect(dialog.firstElementChild).toHaveClass('rounded-xl', 'border', 'bg-surface', 'overflow-clip')
  })

  it('starts focus on the control it is told to, while it can take focus', () => {
    const { unmount } = render(
      <Sheet labelledBy="title" onClose={vi.fn()} initialFocus='[data-step="next"]:not(:disabled)'>
        <Body />
      </Sheet>,
    )

    expect(screen.getByRole('button', { name: 'Next' })).toHaveFocus()
    unmount()

    const { unmount: unmountEnd } = render(
      <Sheet labelledBy="title" onClose={vi.fn()} initialFocus='[data-step="next"]:not(:disabled)'>
        <Body end />
      </Sheet>,
    )
    expect(document.activeElement).toBe(screen.getByRole('dialog').firstElementChild)
    unmountEnd()

    // A disabled control it picks can't take focus, which stays on the sheet.
    render(
      <Sheet labelledBy="title" onClose={vi.fn()} initialFocus='[data-step="next"]'>
        <Body end />
      </Sheet>,
    )
    expect(document.activeElement).toBe(screen.getByRole('dialog').firstElementChild)
  })

  it('moves focus in again when told to, as another item takes the place of the control that had it', () => {
    const { rerender } = render(
      <Sheet labelledBy="title" onClose={vi.fn()} refocus={0}>
        <Body />
        <button type="button">Open #14</button>
      </Sheet>,
    )
    const link = screen.getByRole('button', { name: 'Open #14' })
    link.focus()

    rerender(
      <Sheet labelledBy="title" onClose={vi.fn()} refocus={0}>
        <Body />
        <button type="button">Open #14</button>
      </Sheet>,
    )
    expect(link, 'focus stays where the user put it').toHaveFocus()

    rerender(
      <Sheet labelledBy="title" onClose={vi.fn()} refocus={1}>
        <Body />
      </Sheet>,
    )
    expect(document.activeElement).toBe(screen.getByRole('dialog').firstElementChild)
  })

  it('leaves Escape to a menu open in it, and closes on the next one', async () => {
    const onClose = vi.fn()
    render(
      <Sheet labelledBy="title" onClose={onClose}>
        <Body />
        <MenuButton label="Snooze for…" items={() => [{ label: '1 day', onSelect: vi.fn() }]}>
          More
        </MenuButton>
      </Sheet>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Snooze for…' }))
    await userEvent.keyboard('{Escape}')

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Snooze for…' }), 'focus goes back to the menu’s button').toHaveFocus()
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
  })
})

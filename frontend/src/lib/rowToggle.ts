// A row that unfolds into a drawer, as the Worktrees view's rows and the Security tab's
// rows do: its chevron is the disclosure, which the keyboard and a screen reader reach, and
// a pointer's click anywhere on the row is a shortcut for it.

import { useRef, type KeyboardEvent, type MouseEvent } from 'react'

// selectingText reports a click that ends a drag across text, which selects the words
// rather than acting on the row they're in.
function selectingText(): boolean {
  return (window.getSelection()?.toString() ?? '') !== ''
}

// rowControls are what a row's click leaves to themselves: its buttons and links, a menu, a
// dialog, and the cells marked as controls (data-row-controls).
const rowControls = 'button, a, input, label, select, textarea, dialog, [role="menu"], [data-row-controls]'

// onAControl reports a click on one of a row's controls, or on something rendered out of
// the row's place (a launch's dialog), whose clicks still bubble through React to the row.
function onAControl(e: MouseEvent<HTMLElement>): boolean {
  const target = e.target as Element

  return !e.currentTarget.contains(target) || target.closest(rowControls) !== null
}

// menuOpen reports a menu open anywhere in the window, which a press outside it closes: the
// click that press ends only closes the menu, as on the Mac, and never folds or unfolds the
// row it lands on.
function menuOpen(): boolean {
  return document.querySelector('[role="menu"]') !== null
}

// RowToggle is what a row that unfolds hands its parts: the row's own press and click, and
// its chevron's keys.
export interface RowToggle {
  row: {
    onMouseDown: () => void
    onClick: (e: MouseEvent<HTMLElement>) => void
  }
  onChevronKeyDown: (e: KeyboardEvent<HTMLButtonElement>) => void
}

// useRowToggle makes a row unfold into its drawer and fold again (onToggle), open as open
// says: a click anywhere on the row does, but on a control in it, after a drag across its
// text, or as it closes an open menu; its chevron, whose attribute chevron marks every row's
// on the page, takes → to unfold it and ← to fold it, and ↑ and ↓ move to the rows around
// it, across the whole page.
export function useRowToggle(open: boolean, onToggle: () => void, chevron: string): RowToggle {
  // pressedOverMenu records that the row was pressed while a menu was open, which the press
  // closes; the click it ends then leaves the row as it was.
  const pressedOverMenu = useRef(false)

  return {
    row: {
      onMouseDown: () => {
        pressedOverMenu.current = menuOpen()
      },
      onClick: (e) => {
        const closingMenu = pressedOverMenu.current

        pressedOverMenu.current = false

        if (!closingMenu && !selectingText() && !onAControl(e)) {
          onToggle()
        }
      },
    },
    onChevronKeyDown: (e) => {
      const unfold = e.key === 'ArrowRight' && !open
      const fold = e.key === 'ArrowLeft' && open

      if (unfold || fold) {
        e.preventDefault()
        onToggle()

        return
      }

      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        const toggles = Array.from(document.querySelectorAll<HTMLElement>(`[${chevron}]`))
        const next = toggles[toggles.indexOf(e.currentTarget) + (e.key === 'ArrowDown' ? 1 : -1)]

        if (next !== undefined) {
          e.preventDefault()
          next.focus()
        }
      }
    },
  }
}

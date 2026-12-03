import { useId } from 'react'

import { usePopover } from '../lib/usePopover'
import type { PinnedSort, PriorityBasis } from '../platform'
import type { SegmentOption } from './controls'
import { iconButtonClass } from './controls'
import { SortIcon } from './icons'
import { SortControl } from './ListSortControl'
import { PopoverPanel } from './PopoverPanel'

// pinnedSortOptions are the Pinned group's sorts, in the order the control shows them.
const pinnedSortOptions: readonly SegmentOption<PinnedSort>[] = [
  {
    value: 'recent',
    label: 'Recent',
    title: 'Pinned by you or a routine first, most recently pinned first, then pinned with a repository or org',
  },
  { value: 'priority', label: 'Priority', title: 'Most urgent first, by what the button beside it ranks priority by' },
  { value: 'repo', label: 'Repo', title: 'By repository, A–Z, in the group’s own order in each' },
  { value: 'kind', label: 'Kind', title: 'Pull requests, then issues, in the group’s own order in each' },
]

// PriorityChoice is one basis the Priority sort can rank by, with its one-line hint.
interface PriorityChoice {
  value: PriorityBasis
  label: string
  hint: string
}

// priorityChoices are what the Priority sort can rank by, in the order the panel offers
// them.
export const priorityChoices: readonly PriorityChoice[] = [
  {
    value: 'move',
    label: 'Whose move',
    hint: 'Each card’s edge: waiting on you now, blocked, yours, ready, an agent on it, then waiting on others.',
  },
  {
    value: 'labels',
    label: 'Priority labels',
    hint: 'P0 to P4, “priority: high”, critical, and the like. Whose move breaks ties; items without one come last.',
  },
  {
    value: 'field',
    label: 'Project Priority field',
    hint: 'An issue’s Priority field in its projects. Pull requests have no such field, so they come after.',
  },
]

export interface PinnedSortControlProps {
  sort: PinnedSort
  onSortChange: (sort: PinnedSort) => void
  // basis is what the Priority sort ranks by, which the button beside it chooses while the
  // group is sorted by priority.
  basis: PriorityBasis
  onBasisChange: (basis: PriorityBasis) => void
}

// PinnedSortControl is the Pinned group's choice of sort: its own order (Recent), by
// priority, by repository A to Z, or by kind. While sorted by priority, a button beside it
// opens what priority ranks by: whose move each card is, its priority labels, or its
// projects' Priority field. A choice is stored at once, and the panel stays open, so the
// arrow keys can try each one.
export function PinnedSortControl({ sort, onSortChange, basis, onBasisChange }: PinnedSortControlProps) {
  const id = useId()
  const popover = usePopover<HTMLButtonElement, HTMLDivElement>({
    focus: (panel) => panel.querySelector<HTMLInputElement>('input:checked'),
  })
  const { open, toggle, triggerRef } = popover
  const chosen = priorityChoices.find((c) => c.value === basis) ?? priorityChoices[0]

  return (
    <SortControl<PinnedSort> title="Pinned" sort={sort} options={pinnedSortOptions} onSortChange={onSortChange}>
      {sort === 'priority' && (
        <button
          ref={triggerRef}
          type="button"
          aria-label="Rank priority by"
          title={`Rank priority by: ${chosen?.label ?? ''}`}
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-controls={open ? id : undefined}
          onClick={toggle}
          className={`${iconButtonClass} aria-expanded:bg-raised aria-expanded:text-text`}
        >
          <SortIcon className="size-4" />
        </button>
      )}
      <PopoverPanel
        state={popover}
        align="right"
        id={id}
        role="dialog"
        aria-labelledby={`${id}-title`}
        className="layer-popover w-80 outline-none"
      >
        <h3 id={`${id}-title`} className="px-3 pt-3 text-sm font-semibold">
          Rank priority by
        </h3>
        <div role="radiogroup" aria-labelledby={`${id}-title`} className="p-1.5">
          {priorityChoices.map((choice) => {
            const controlId = `${id}-${choice.value}`

            return (
              <div key={choice.value} className="flex items-start gap-2.5 rounded-md px-1.5 py-2 hover:bg-raised">
                <input
                  id={controlId}
                  type="radio"
                  name={`${id}-basis`}
                  value={choice.value}
                  checked={basis === choice.value}
                  aria-describedby={`${controlId}-hint`}
                  onChange={() => {
                    onBasisChange(choice.value)
                  }}
                  className="radio mt-0.5"
                />
                <div className="min-w-0">
                  <label htmlFor={controlId} className="cursor-pointer text-sm font-medium">
                    {choice.label}
                  </label>
                  <p id={`${controlId}-hint`} className="mt-0.5 text-xs leading-relaxed text-muted">
                    {choice.hint}
                  </p>
                </div>
              </div>
            )
          })}
        </div>
      </PopoverPanel>
    </SortControl>
  )
}

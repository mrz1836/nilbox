import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'

import type { PinnedSort, PriorityBasis } from '../platform'
import { PinnedSortControl } from './PinnedSortControl'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// Stored keeps each choice, as the inbox order does, and tells the spies of each.
function Stored({
  sort: initialSort = 'recent',
  basis: initialBasis = 'move',
  onSort = vi.fn(),
  onBasis = vi.fn(),
}: {
  sort?: PinnedSort
  basis?: PriorityBasis
  onSort?: (sort: PinnedSort) => void
  onBasis?: (basis: PriorityBasis) => void
}) {
  const [sort, setSort] = useState(initialSort)
  const [basis, setBasis] = useState(initialBasis)

  return (
    <PinnedSortControl
      sort={sort}
      onSortChange={(next) => {
        onSort(next)
        setSort(next)
      }}
      basis={basis}
      onBasisChange={(next) => {
        onBasis(next)
        setBasis(next)
      }}
    />
  )
}

describe('PinnedSortControl', () => {
  it('offers the group’s own order, priority, repository, and kind', async () => {
    const onSort = vi.fn()
    render(<Stored onSort={onSort} />)

    const sort = within(screen.getByRole('radiogroup', { name: 'Sort Pinned by' }))
    expect(sort.getAllByRole('radio').map((radio) => radio.closest('label')?.textContent)).toEqual([
      'Recent',
      'Priority',
      'Repo',
      'Kind',
    ])
    expect(sort.getByRole('radio', { name: 'Recent' })).toBeChecked()
    expect(screen.queryByRole('button', { name: 'Rank priority by' }), 'only for priority').not.toBeInTheDocument()

    await userEvent.click(sort.getByRole('radio', { name: 'Kind' }))
    expect(onSort).toHaveBeenLastCalledWith('kind')
    await userEvent.click(sort.getByRole('radio', { name: 'Repo' }))
    expect(onSort).toHaveBeenLastCalledWith('repo')
    expect(screen.queryByRole('button', { name: 'Rank priority by' })).not.toBeInTheDocument()

    await userEvent.click(sort.getByRole('radio', { name: 'Priority' }))
    expect(onSort).toHaveBeenLastCalledWith('priority')
    expect(screen.getByRole('button', { name: 'Rank priority by' })).toHaveAttribute(
      'title',
      'Rank priority by: Whose move',
    )
  })

  it('opens what priority ranks by on the choice made, with a hint for each', async () => {
    render(<Stored sort="priority" basis="labels" />)

    await userEvent.click(screen.getByRole('button', { name: 'Rank priority by' }))

    const panel = screen.getByRole('dialog', { name: 'Rank priority by' })
    const choices = within(within(panel).getByRole('radiogroup', { name: 'Rank priority by' }))
    const radios = choices.getAllByRole('radio')
    expect(radios.map((r) => r.getAttribute('value'))).toEqual(['move', 'labels', 'field'])
    for (const radio of radios) {
      expect(radio).toHaveClass('radio')
    }
    expect(choices.getByRole('radio', { name: 'Priority labels' }), 'focus is on the choice made').toHaveFocus()
    expect(choices.getByRole('radio', { name: 'Priority labels' })).toBeChecked()
    expect(choices.getByRole('radio', { name: 'Project Priority field' })).toHaveAccessibleDescription(
      'An issue’s Priority field in its projects. Pull requests have no such field, so they come after.',
    )
  })

  it('stores each choice at once and stays open, so the arrow keys can try each', async () => {
    const onBasis = vi.fn()
    render(<Stored sort="priority" onBasis={onBasis} />)

    await userEvent.click(screen.getByRole('button', { name: 'Rank priority by' }))
    const panel = within(screen.getByRole('dialog', { name: 'Rank priority by' }))

    await userEvent.keyboard('{ArrowDown}')
    expect(onBasis).toHaveBeenLastCalledWith('labels')
    expect(panel.getByRole('radio', { name: 'Priority labels' })).toBeChecked()

    await userEvent.click(panel.getByRole('radio', { name: 'Project Priority field' }))
    expect(onBasis).toHaveBeenLastCalledWith('field')
    expect(screen.getByRole('dialog', { name: 'Rank priority by' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Rank priority by' })).toHaveAttribute(
      'title',
      'Rank priority by: Project Priority field',
    )
  })

  it('closes on Escape, back to its button', async () => {
    render(<Stored sort="priority" />)

    const button = screen.getByRole('button', { name: 'Rank priority by' })
    await userEvent.click(button)
    expect(button).toHaveAttribute('aria-expanded', 'true')

    await userEvent.keyboard('{Escape}')

    expect(screen.queryByRole('dialog', { name: 'Rank priority by' })).not.toBeInTheDocument()
    expect(button).toHaveAttribute('aria-expanded', 'false')
    expect(button).toHaveFocus()
  })
})

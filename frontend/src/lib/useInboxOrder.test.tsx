import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { inboxOrder, settings } from '../test/fixtures'
import { platform } from '../test/platform'
import { useInboxOrder } from './useInboxOrder'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// loaded renders the hook and waits for the stored order.
async function loaded() {
  const view = renderHook(() => useInboxOrder())

  await waitFor(() => {
    expect(view.result.current.order).not.toBeNull()
  })

  return view
}

describe('useInboxOrder', () => {
  it('is null until the stored order loads, then holds it', async () => {
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ sorts: { yours: 'status' }, statusOrder: ['In progress'] }))
    const { result } = renderHook(() => useInboxOrder())

    expect(result.current.order).toBeNull()

    await waitFor(() => {
      expect(result.current.order).toEqual(inboxOrder({ sorts: { yours: 'status' }, statusOrder: ['In progress'] }))
    })
  })

  it('sorts a list by status, repository, or author and back, storing each change in order', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setListSort('yours', 'status')
    })
    expect(result.current.order?.sorts).toEqual({ yours: 'status' })

    act(() => {
      result.current.setListSort('yours', 'repo')
    })
    expect(result.current.order?.sorts).toEqual({ yours: 'repo' })

    act(() => {
      result.current.setListSort('yours', 'author')
    })
    expect(result.current.order?.sorts).toEqual({ yours: 'author' })

    act(() => {
      result.current.setListSort('yours', 'recent')
    })
    expect(result.current.order?.sorts).toEqual({})

    await waitFor(() => {
      expect(platform.setListSort.mock.calls).toEqual([
        ['yours', 'status'],
        ['yours', 'repo'],
        ['yours', 'author'],
        ['yours', 'recent'],
      ])
    })
  })

  it('shows only one kind in a list and every item again, storing each change in order', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setListKind('yours', 'issue')
      result.current.setListKind('reviewRequested', 'pr')
    })
    expect(result.current.order?.kinds).toEqual({ yours: 'issue', reviewRequested: 'pr' })

    act(() => {
      result.current.setListKind('yours', 'all')
    })
    expect(result.current.order?.kinds).toEqual({ reviewRequested: 'pr' })

    await waitFor(() => {
      expect(platform.setListKind.mock.calls).toEqual([
        ['yours', 'issue'],
        ['reviewRequested', 'pr'],
        ['yours', 'all'],
      ])
    })
  })

  it('sorts a second list alongside the first, each its own way', async () => {
    platform.getInboxOrder.mockResolvedValue(inboxOrder({ sorts: { yours: 'status' } }))
    const { result } = await loaded()

    act(() => {
      result.current.setListSort('reviewRequested', 'repo')
    })

    expect(result.current.order?.sorts).toEqual({ yours: 'status', reviewRequested: 'repo' })
  })

  it('shows a new status order at once and stores it', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setStatusOrder(['Ready', 'In progress'])
    })

    expect(result.current.order?.statusOrder).toEqual(['Ready', 'In progress'])
    await waitFor(() => {
      expect(platform.setStatusOrder).toHaveBeenCalledWith(['Ready', 'In progress'])
    })
  })

  it('keeps a change it could not store for this session, and logs why', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.setListSort.mockRejectedValue(new Error('locked'))
    const { result } = await loaded()

    act(() => {
      result.current.setListSort('yours', 'author')
    })

    expect(result.current.order?.sorts).toEqual({ yours: 'author' })
    await waitFor(() => {
      expect(logged).toHaveBeenCalledWith('could not store how the yours list is sorted', expect.any(Error))
    })
  })

  it('orders every list by newest activity when the stored order cannot be read', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.getInboxOrder.mockRejectedValue(new Error('locked'))
    const { result } = await loaded()

    expect(result.current.order).toEqual(inboxOrder())
    expect(settings().inboxOrder).toEqual(result.current.order)

    act(() => {
      result.current.setStatusOrder(['Ready'])
    })
    expect(result.current.order).toEqual(inboxOrder({ statusOrder: ['Ready'] }))
  })

  it('sorts the Pinned group and picks what priority ranks by, keeping the lists’ order', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setListSort('yours', 'repo')
      result.current.setPinnedSort('priority')
    })
    expect(result.current.order).toEqual(inboxOrder({ sorts: { yours: 'repo' }, pinnedSort: 'priority' }))

    act(() => {
      result.current.setPriorityBasis('field')
    })
    expect(result.current.order?.priorityBasis).toBe('field')
    expect(result.current.order?.pinnedSort, 'the basis leaves the sort').toBe('priority')

    act(() => {
      result.current.setPinnedSort('recent')
    })
    expect(result.current.order?.priorityBasis, 'the basis is kept for the next time').toBe('field')

    await waitFor(() => {
      expect(platform.setPinnedSort.mock.calls).toEqual([['priority'], ['recent']])
    })
    expect(platform.setPriorityBasis).toHaveBeenCalledWith('field')
  })

  it('keeps a Pinned sort it could not store for this session, and logs why', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.setPinnedSort.mockRejectedValue(new Error('locked'))
    platform.setPriorityBasis.mockRejectedValue(new Error('locked'))
    const { result } = await loaded()

    act(() => {
      result.current.setPinnedSort('kind')
      result.current.setPriorityBasis('labels')
    })

    expect(result.current.order).toEqual(inboxOrder({ pinnedSort: 'kind', priorityBasis: 'labels' }))
    await waitFor(() => {
      expect(logged).toHaveBeenCalledWith('could not store how the Pinned group is sorted', expect.any(Error))
    })
    expect(logged).toHaveBeenCalledWith('could not store what the Pinned group ranks priority by', expect.any(Error))
  })
})

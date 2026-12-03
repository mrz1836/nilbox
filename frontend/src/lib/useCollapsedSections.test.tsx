import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import type { ListKey, Settings } from '../platform'
import { deferred, type Deferred } from '../test/async'
import { settings } from '../test/fixtures'
import { platform } from '../test/platform'
import { useCollapsedSections } from './useCollapsedSections'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// loaded renders the hook and waits for the stored state.
async function loaded() {
  const view = renderHook(() => useCollapsedSections())

  await waitFor(() => {
    expect(view.result.current.collapsed).not.toBeNull()
  })

  return view
}

describe('useCollapsedSections', () => {
  it('is null until the stored state loads, then holds it', async () => {
    platform.getCollapsedSections.mockResolvedValue(['reviewRequested', 'yours'])
    const { result } = renderHook(() => useCollapsedSections())

    expect(result.current.collapsed).toBeNull()

    await waitFor(() => {
      expect(result.current.collapsed).toEqual(new Set(['reviewRequested', 'yours']))
    })

    expect(platform.getCollapsedSections).toHaveBeenCalledOnce()
  })

  it('collapses and opens a section, storing each change', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setCollapsed('yours', true)
    })

    expect(result.current.collapsed).toEqual(new Set(['yours']))

    act(() => {
      result.current.setCollapsed('reviewRequested', true)
      result.current.setCollapsed('yours', false)
    })

    expect(result.current.collapsed).toEqual(new Set(['reviewRequested']))

    await waitFor(() => {
      expect(platform.setSectionCollapsed).toHaveBeenCalledTimes(3)
    })

    expect(platform.setSectionCollapsed.mock.calls).toEqual([
      ['yours', true],
      ['reviewRequested', true],
      ['yours', false],
    ])
  })

  it('stores changes one at a time, in the order they were made', async () => {
    const { result } = await loaded()
    const finish: Deferred<Settings>[] = []
    const started: [string, boolean][] = []

    platform.setSectionCollapsed.mockImplementation((section, on) => {
      started.push([section, on])

      const stored = deferred<Settings>()
      finish.push(stored)

      return stored.promise
    })

    act(() => {
      result.current.setCollapsed('yours', true)
      result.current.setCollapsed('yours', false)
    })

    await waitFor(() => {
      expect(started).toEqual([['yours', true]])
    })

    finish[0]?.resolve(settings())

    await waitFor(() => {
      expect(started).toEqual([
        ['yours', true],
        ['yours', false],
      ])
    })
  })

  it('keeps a change for the session when it cannot be stored, and stores the next one', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { result } = await loaded()

    platform.setSectionCollapsed.mockRejectedValueOnce(new Error('database is locked'))

    act(() => {
      result.current.setCollapsed('reviewRequested', true)
      result.current.setCollapsed('yours', true)
    })

    expect(result.current.collapsed).toEqual(new Set(['reviewRequested', 'yours']))

    await waitFor(() => {
      expect(platform.setSectionCollapsed).toHaveBeenCalledWith('yours', true)
    })

    expect(logged).toHaveBeenCalledWith(
      'could not store whether the reviewRequested section is collapsed',
      new Error('database is locked'),
    )
  })

  it('loads the Pinned group’s state with the lists’, and holds neither until both answer', async () => {
    const pinned = deferred<boolean>()
    platform.getCollapsedSections.mockResolvedValue(['yours'])
    platform.getPinnedCollapsed.mockReturnValue(pinned.promise)
    const { result } = renderHook(() => useCollapsedSections())

    await waitFor(() => {
      expect(platform.getPinnedCollapsed).toHaveBeenCalledOnce()
    })
    expect(result.current.collapsed, 'the lists alone are not enough').toBeNull()

    await act(async () => {
      pinned.resolve(true)
      await Promise.resolve()
    })

    await waitFor(() => {
      expect(result.current.collapsed).toEqual(new Set(['yours', 'pinned']))
    })
  })

  it('collapses and opens the Pinned group through its own setting, in order with the lists', async () => {
    const { result } = await loaded()

    act(() => {
      result.current.setCollapsed('pinned', true)
      result.current.setCollapsed('yours', true)
    })

    expect(result.current.collapsed).toEqual(new Set(['pinned', 'yours']))

    act(() => {
      result.current.setCollapsed('pinned', false)
    })

    expect(result.current.collapsed).toEqual(new Set(['yours']))

    await waitFor(() => {
      expect(platform.setPinnedCollapsed.mock.calls).toEqual([[true], [false]])
    })
    expect(platform.setSectionCollapsed.mock.calls, 'the group is no list').toEqual([['yours', true]])
  })

  it('opens every section when the Pinned group’s state cannot be read', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.getCollapsedSections.mockResolvedValue(['yours'])
    platform.getPinnedCollapsed.mockRejectedValue(new Error('database is locked'))

    const { result } = await loaded()

    expect(result.current.collapsed).toEqual(new Set())
    expect(logged).toHaveBeenCalledWith('could not read the collapsed inbox sections', new Error('database is locked'))
  })

  it('opens every section when the stored state cannot be read', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.getCollapsedSections.mockRejectedValue(new Error('database is locked'))

    const { result } = await loaded()

    expect(result.current.collapsed).toEqual(new Set())
    expect(logged).toHaveBeenCalledWith('could not read the collapsed inbox sections', new Error('database is locked'))
  })

  it('ignores a load that finishes after unmounting', async () => {
    const load = deferred<ListKey[]>()
    platform.getCollapsedSections.mockReturnValue(load.promise)

    const { result, unmount } = renderHook(() => useCollapsedSections())
    unmount()

    await act(async () => {
      load.resolve(['reviewRequested'])
      await Promise.resolve()
    })

    expect(result.current.collapsed).toBeNull()
  })

  it('ignores a failed load that finishes after unmounting', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const load = deferred<ListKey[]>()
    platform.getCollapsedSections.mockReturnValue(load.promise)

    const { result, unmount } = renderHook(() => useCollapsedSections())
    unmount()

    await act(async () => {
      load.reject(new Error('database is locked'))
      await Promise.resolve()
    })

    expect(result.current.collapsed).toBeNull()
  })
})

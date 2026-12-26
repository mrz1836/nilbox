import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { deferred } from '../test/async'
import { scriptRun } from '../test/fixtures'
import { platform, send } from '../test/platform'
import { usePulls } from './usePulls'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

const api = { dir: '~/projects/api', branch: 'main' }
const web = { dir: '~/projects/web', branch: 'master' }

describe('usePulls', () => {
  it('follows several clones’ pulls, each until its run ends', async () => {
    const { result } = renderHook(() => usePulls())
    const status = new Map([
      [1, 'running'],
      [2, 'running'],
    ])

    platform.pullCloneBranch.mockResolvedValueOnce(1).mockResolvedValueOnce(2)
    platform.getScriptRun.mockImplementation((id) =>
      Promise.resolve(
        scriptRun({ id, kind: 'gitPull', status: status.get(id) === 'running' ? 'running' : 'succeeded' }),
      ),
    )

    await act(async () => {
      await result.current.pull(api)
      await result.current.pull(web)
    })

    expect(platform.pullCloneBranch.mock.calls).toEqual([
      ['~/projects/api', 'main'],
      ['~/projects/web', 'master'],
    ])
    expect([...result.current.pulling]).toEqual([api.dir, web.dir])

    status.set(1, 'succeeded')
    send('scriptruns:updated', {})

    await waitFor(() => {
      expect([...result.current.pulling]).toEqual([web.dir])
    })

    status.set(2, 'succeeded')
    send('scriptruns:updated', {})

    await waitFor(() => {
      expect(result.current.pulling.size).toBe(0)
    })
    expect(result.current.error).toBe('')
  })

  it('says why a pull couldn’t start, until the next one', async () => {
    const { result } = renderHook(() => usePulls())
    const next = deferred<number>()

    platform.pullCloneBranch
      .mockRejectedValueOnce(new Error('A release is using acme-org/api right now.'))
      .mockImplementationOnce(() => next.promise)

    await act(() => result.current.pull(api))
    expect(result.current.error).toBe('A release is using acme-org/api right now.')
    expect(result.current.pulling.size).toBe(0)

    act(() => {
      void result.current.pull(api)
    })
    expect(result.current.error).toBe('')
    expect([...result.current.pulling]).toEqual([api.dir])
  })

  it('says how a pull failed, and lets go of one whose run can’t be read', async () => {
    const { result } = renderHook(() => usePulls())

    platform.getScriptRun.mockResolvedValueOnce(
      scriptRun({ kind: 'gitPull', status: 'failed', summary: 'Couldn’t pull main: no route.' }),
    )
    await act(() => result.current.pull(api))

    await waitFor(() => {
      expect(result.current.error).toBe('Couldn’t pull main: no route.')
    })

    platform.getScriptRun.mockRejectedValueOnce(new Error('gone'))
    await act(() => result.current.pull(web))

    await waitFor(() => {
      expect(result.current.pulling.size).toBe(0)
    })
  })
})

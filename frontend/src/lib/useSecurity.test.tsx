import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityStatus } from '../platform'
import { deferred } from '../test/async'
import { securityProgress, securityRelated, securityRepoView, securityStatus, securityView } from '../test/fixtures'
import { platform, send } from '../test/platform'
import { useSecurity, useSecurityChips } from './useSecurity'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

describe('useSecurity', () => {
  it('reads nothing and holds nothing while the Security tab is off', () => {
    const { result } = renderHook(() => useSecurity(false))

    expect(result.current.view).toBeNull()
    expect(result.current.status).toBeNull()
    expect(platform.securityCards).not.toHaveBeenCalled()
  })

  it('reads the view and the status while on, again as Go says the tab changed, and takes a view given', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })
    expect(result.current.status?.repos).toBe(3)

    platform.securityCards.mockResolvedValue(securityView({ badge: 4 }))
    platform.securityStatus.mockResolvedValue(securityStatus({ repos: 9 }))
    send('security:updated', { open: 4, cards: 4, badge: 4, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(4)
    })
    expect(result.current.status?.repos).toBe(9)

    act(() => {
      result.current.setView(securityView({ badge: 7 }))
    })
    expect(result.current.view?.badge).toBe(7)

    platform.securityCards.mockResolvedValue(securityView({ badge: 2 }))
    act(() => {
      result.current.reload()
    })
    await waitFor(() => {
      expect(result.current.view?.badge).toBe(2)
    })
  })

  it('keeps the view in the lens Go keeps, the repository lens by default, never asking for another', async () => {
    platform.securityCards.mockResolvedValue(securityRepoView())

    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.lens).toBe('repo')
    })
    expect(result.current.view?.shown.open[0]?.repos.map((r) => r.key)).toEqual(['repo:acme-org/example-api'])

    platform.securityCards.mockResolvedValue(securityView({ badge: 5 }))
    send('security:updated', { open: 4, cards: 4, badge: 4, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.view?.lens, 'a lens chosen since, as Go reads it').toBe('fix')
    })
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('shows a lens for a visit alone, reading in it until the visit ends, never keeping it', async () => {
    platform.securityCards.mockResolvedValue(securityRepoView())

    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.lens).toBe('repo')
    })

    let shown: Awaited<ReturnType<typeof result.current.visit>> = null

    await act(async () => {
      shown = await result.current.visit('fix')
    })

    expect(shown).not.toBeNull()
    expect(result.current.view?.lens).toBe('fix')
    expect(platform.securityCardsIn).toHaveBeenCalledExactlyOnceWith('fix', '')

    // An update reads in the visit's lens, only if it changed.
    send('inbox:updated')
    await waitFor(() => {
      expect(platform.securityCardsIn).toHaveBeenLastCalledWith('fix', result.current.view?.version)
    })

    // A triage's answer, in the lens kept, is read again in the visit's.
    const calls = platform.securityCardsIn.mock.calls.length

    act(() => {
      result.current.setView(securityRepoView([], { badge: 9 }))
    })
    await waitFor(() => {
      expect(platform.securityCardsIn.mock.calls.length).toBeGreaterThan(calls)
    })
    expect(platform.securityCardsIn).toHaveBeenLastCalledWith('fix', '')
    expect(result.current.view?.lens).toBe('fix')

    // Ending it reads the lens kept again.
    act(() => {
      result.current.endVisit()
    })
    await waitFor(() => {
      expect(result.current.view?.lens).toBe('repo')
    })
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('ends a visit as a lens is chosen, taking the view chosen as it is', async () => {
    platform.securityCards.mockResolvedValue(securityRepoView())

    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.lens).toBe('repo')
    })
    await act(async () => {
      await result.current.visit('fix')
    })

    act(() => {
      result.current.setView(securityRepoView([], { badge: 3 }), true)
    })

    expect(result.current.view?.badge).toBe(3)
    expect(result.current.view?.lens).toBe('repo')

    const reads = platform.securityCardsIfChanged.mock.calls.length

    send('inbox:updated')
    await waitFor(() => {
      expect(platform.securityCardsIfChanged.mock.calls.length, 'the lens kept, read again').toBeGreaterThan(reads)
    })
  })

  it('reads the cards again as the inbox, the sessions, and Autopilot change, as the menu bar does', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    const reads = platform.securityCards.mock.calls.length
    const statuses = platform.securityStatus.mock.calls.length

    for (const [i, name] of (['inbox:updated', 'sessions:updated', 'autopilot:updated'] as const).entries()) {
      platform.securityCards.mockResolvedValue(securityView({ badge: 10 + i }))
      send(name)

      await waitFor(() => {
        expect(result.current.view?.badge).toBe(10 + i)
      })
    }

    expect(platform.securityCards).toHaveBeenCalledTimes(reads + 3)
    expect(platform.securityStatus, 'the sweep is as it was').toHaveBeenCalledTimes(statuses)
  })

  it('asks for the cards again only if they changed since the view it holds, and keeps it when not', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    const held = result.current.view
    const version = held?.version ?? ''

    platform.securityCardsIfChanged.mockResolvedValue({ version, view: null })
    send('inbox:updated')

    await waitFor(() => {
      expect(platform.securityCardsIfChanged).toHaveBeenCalledExactlyOnceWith(version)
    })
    expect(result.current.view, 'nothing changed, so the view is the one it held').toBe(held)

    const changed = securityView({ badge: 5, version: 'fedcba9876543210' })
    platform.securityCardsIfChanged.mockResolvedValue({ version: changed.version, view: changed })
    send('sessions:updated')

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(5)
    })
    expect(platform.securityCardsIfChanged).toHaveBeenLastCalledWith(version)
  })

  it('reloads the status, and the cards only if they changed, as after Check now', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    const held = result.current.view
    const version = held?.version ?? ''
    const wholeReads = platform.securityCards.mock.calls.length
    const statusReads = platform.securityStatus.mock.calls.length

    platform.securityCardsIfChanged.mockResolvedValue({ version, view: null })
    act(() => {
      result.current.reload()
    })

    await waitFor(() => {
      expect(platform.securityStatus).toHaveBeenCalledTimes(statusReads + 1)
    })
    expect(platform.securityCardsIfChanged).toHaveBeenCalledExactlyOnceWith(version)
    expect(platform.securityCards, 'never the whole view, which runs to megabytes').toHaveBeenCalledTimes(wholeReads)
    expect(result.current.view, 'nothing changed, so the view is the one it held').toBe(held)

    const changed = securityView({ badge: 6, version: 'fedcba9876543210' })
    platform.securityCardsIfChanged.mockResolvedValue({ version: changed.version, view: changed })
    act(() => {
      result.current.reload()
    })

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(6)
    })
    expect(platform.securityCards).toHaveBeenCalledTimes(wholeReads)
  })

  it('reloads from a render before the view changed asking about the view held now', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    // Check now keeps the state of the render it was clicked in, and its sweep's own update
    // brings a new view before the call answers.
    const clicked = result.current
    const swept = securityView({ badge: 5, version: 'fedcba9876543210' })
    platform.securityCardsIfChanged.mockResolvedValue({ version: swept.version, view: swept })
    send('security:updated', { open: 5, cards: 5, badge: 5, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(5)
    })

    const shown = result.current.view
    platform.securityCardsIfChanged.mockClear()
    platform.securityCardsIfChanged.mockImplementation((version) =>
      Promise.resolve(
        version === swept.version
          ? { version: swept.version, view: null }
          : { version: swept.version, view: securityView({ badge: 5, version: swept.version }) },
      ),
    )

    act(() => {
      clicked.reload()
    })

    await waitFor(() => {
      expect(platform.securityCardsIfChanged).toHaveBeenCalledExactlyOnceWith(swept.version)
    })
    await act(async () => {
      await Promise.resolve()
    })
    expect(result.current.view, 'the view held now, never sent again').toBe(shown)
  })

  it('shows no answer a later read, or a view given since, replaced', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    const slow = deferred<{ version: string; view: ReturnType<typeof securityView> | null }>()
    platform.securityCardsIfChanged.mockReturnValueOnce(slow.promise)
    send('autopilot:updated')

    act(() => {
      result.current.setView(securityView({ badge: 7 }))
    })

    await act(async () => {
      slow.resolve({ version: 'old', view: securityView({ badge: 3 }) })
      await slow.promise
    })

    expect(result.current.view?.badge, 'the triage’s view stands').toBe(7)
  })

  it('reads the whole view again while the one it holds has no version', async () => {
    platform.securityCards.mockResolvedValue(securityView({ version: '' }))
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view).not.toBeNull()
    })

    const reads = platform.securityCards.mock.calls.length
    send('inbox:updated')

    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalledTimes(reads + 1)
    })
    expect(platform.securityCardsIfChanged).not.toHaveBeenCalled()
  })

  it('logs a read of the cards that failed, keeping the view it holds', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.view?.badge).toBe(1)
    })

    platform.securityCardsIfChanged.mockRejectedValue(new Error('the app quit'))
    send('inbox:updated')

    await waitFor(() => {
      expect(logged).toHaveBeenCalledWith('could not read the Security tab', expect.any(Error))
    })
    expect(result.current.view?.badge).toBe(1)
  })

  it('hears neither the inbox, the sessions, nor Autopilot while off', () => {
    renderHook(() => useSecurity(false))

    for (const name of ['inbox:updated', 'sessions:updated', 'autopilot:updated'] as const) {
      expect(() => {
        send(name)
      }).toThrow(`nothing listens for ${name}`)
    }

    expect(platform.securityCards).not.toHaveBeenCalled()
  })

  it('follows how far a sweep has got, from the status for a window opened meanwhile, until it ends', async () => {
    platform.securityStatus.mockResolvedValue(
      securityStatus({ sweeping: true, progress: securityProgress({ phase: 'dependabot', done: 0, total: 50 }) }),
    )
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.progress?.phase).toBe('dependabot')
    })
    expect(result.current.sweeping).toBe(true)

    send(
      'security:progress',
      securityProgress({
        done: 3,
        failures: [{ repo: 'acme-org/api', since: '2026-06-15T11:59:30Z', problem: 'Bad credentials' }],
        failed: 1,
      }),
    )
    expect(result.current.progress).toMatchObject({ phase: 'scanning', done: 3, failed: 1 })

    platform.securityStatus.mockResolvedValue(securityStatus({ sweptAt: '2026-06-15T12:00:00Z' }))
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.sweeping).toBe(false)
    })
    expect(result.current.progress).toBeNull()
  })

  it('says a timed sweep runs once it tells how far it has got, with no update first', async () => {
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.status).not.toBeNull()
    })
    expect(result.current.sweeping).toBe(false)

    send(
      'security:progress',
      securityProgress({ phase: 'repos', done: 0, total: 0, startedAt: '2026-06-15T11:59:59Z' }),
    )

    expect(result.current.sweeping).toBe(true)
    expect(result.current.progress?.phase).toBe('repos')
  })

  it('keeps where a sweep stands through an update during it, and drops it once the status says it ended', async () => {
    platform.securityStatus.mockResolvedValue(securityStatus({ sweeping: true, progress: securityProgress() }))
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(result.current.progress?.done).toBe(12)
    })

    send(
      'security:progress',
      securityProgress({
        phase: 'clones',
        done: 0,
        total: 0,
        failures: [{ repo: 'acme-org/api', since: '2026-06-15T11:59:30Z', problem: 'Bad credentials' }],
        failed: 3,
      }),
    )
    expect(result.current.progress).toMatchObject({ phase: 'clones', failed: 3 })

    // A triage or a change of the pinned repositories tells the tab it changed while the
    // sweep still reads: until the status answers, the progress stays as heard, then the
    // status's own, never the sweep's start.
    const mid = deferred<SecurityStatus>()
    platform.securityStatus.mockReturnValueOnce(mid.promise)
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    expect(result.current.sweeping).toBe(true)
    expect(result.current.progress).toMatchObject({ phase: 'clones', failed: 3 })

    await act(async () => {
      mid.resolve(securityStatus({ sweeping: true, progress: securityProgress({ phase: 'clones', failed: 3 }) }))
      await Promise.resolve()
    })
    expect(result.current.sweeping).toBe(true)
    expect(result.current.progress).toMatchObject({ phase: 'clones', failed: 3 })

    // The sweep ends: its progress ended first, so the status read on its update says so.
    platform.securityStatus.mockResolvedValue(securityStatus({ sweptAt: '2026-06-15T12:00:00Z' }))
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.sweeping).toBe(false)
    })
    expect(result.current.progress).toBeNull()

    // The next sweep, a timed one, starts with no update.
    send('security:progress', securityProgress({ phase: 'repos', done: 0, total: 0 }))
    expect(result.current.progress?.phase).toBe('repos')
  })

  it('says only that it reads while the sweep the switch asked for hasn’t begun', async () => {
    platform.securityStatus.mockResolvedValue(securityStatus({ sweptAt: '2026-06-15T12:00:00Z' }))
    const { result } = renderHook(() => useSecurity(true))

    send('security:progress', securityProgress({ phase: 'clones', failed: 2 }))
    await waitFor(() => {
      expect(result.current.status).not.toBeNull()
    })

    platform.securityStatus.mockResolvedValue(securityStatus({ sweeping: true, progress: null }))
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.status?.sweeping).toBe(true)
    })
    expect(result.current.sweeping).toBe(true)
    expect(result.current.progress, 'never the last sweep’s').toBeNull()
  })

  it('holds no view the switch says is off', async () => {
    platform.securityCards.mockResolvedValue(securityView({ enabled: false }))
    const { result } = renderHook(() => useSecurity(true))

    await waitFor(() => {
      expect(platform.securityCards).toHaveBeenCalled()
    })
    expect(result.current.view).toBeNull()
  })
})

describe('useSecurityChips', () => {
  it('reads the related pull requests while on, again as the tab or the inbox changes', async () => {
    platform.securityRelated.mockResolvedValue(securityRelated(5))
    const { result } = renderHook(() => useSecurityChips(true))

    await waitFor(() => {
      expect(result.current.get(5)?.[0]?.ghsa).toBe('GHSA-2c6m-9xrv-q8fj')
    })

    platform.securityRelated.mockResolvedValue(securityRelated(6))
    send('inbox:updated')

    await waitFor(() => {
      expect(result.current.has(6)).toBe(true)
    })

    platform.securityRelated.mockResolvedValue({ enabled: false, pulls: [] })
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    await waitFor(() => {
      expect(result.current.size).toBe(0)
    })
  })

  it('holds none while off', () => {
    const { result } = renderHook(() => useSecurityChips(false))

    expect(result.current.size).toBe(0)
    expect(platform.securityRelated).not.toHaveBeenCalled()
  })
})

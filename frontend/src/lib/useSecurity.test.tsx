import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { securityRelated, securityStatus, securityView } from '../test/fixtures'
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

  it('hears neither the inbox, the sessions, nor Autopilot while off', () => {
    renderHook(() => useSecurity(false))

    for (const name of ['inbox:updated', 'sessions:updated', 'autopilot:updated'] as const) {
      expect(() => {
        send(name)
      }).toThrow(`nothing listens for ${name}`)
    }

    expect(platform.securityCards).not.toHaveBeenCalled()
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

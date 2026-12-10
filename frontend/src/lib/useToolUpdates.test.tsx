import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import type { InstallResult, IntegrationTool, IntegrationTools, Settings } from '../platform'
import { deferred } from '../test/async'
import { at } from '../test/clock'
import { goPreCommitTool, installResult, integrationTools, settings, updateTool } from '../test/fixtures'
import { platform } from '../test/platform'
import type { IntegrationsState } from './useIntegrations'
import { useToolUpdates } from './useToolUpdates'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// integrationsOf is the window's integrations listing tools, replaced in place by replace.
function integrationsOf(tools: IntegrationTools, replace = vi.fn()): IntegrationsState {
  return {
    tools,
    error: '',
    checking: false,
    checkError: '',
    checkAgain: () => Promise.resolve(),
    reload: () => Promise.resolve(),
    replace,
  }
}

// listing is the tools listed: mage-x as given, and go-pre-commit as new as its release.
function listing(tool: IntegrationTool): IntegrationTools {
  return integrationTools({ tools: [tool, goPreCommitTool()] })
}

// selfUpdating is mage-x with 1.30.0 out, a copy that updates itself, its last update as
// given.
function selfUpdating(selfUpdate: Partial<IntegrationTool['selfUpdate']> = {}): IntegrationTool {
  return {
    ...updateTool({ foreign: true, updater: '~/.local/bin/magex update:install' }),
    selfUpdate: { run: 0, running: false, updated: false, failed: false, message: '', ...selfUpdate },
  }
}

// rendered renders the hook over tools, with the settings loaded, and returns it with a way
// to list the tools again.
function rendered(tools: IntegrationTools, stored: Settings | null = settings()) {
  const saved = vi.fn<(next: Settings) => void>()
  const view = renderHook(({ list }) => useToolUpdates(integrationsOf(list), stored, saved), {
    initialProps: { list: tools },
    wrapper: at(),
  })

  return {
    ...view,
    saved,
    list: (next: IntegrationTools) => {
      view.rerender({ list: next })
    },
  }
}

describe('useToolUpdates', () => {
  it('sends one update however often it is asked while it goes, and nothing for a tool not listed', async () => {
    const answer = deferred<InstallResult>()
    platform.updateIntegration.mockReturnValue(answer.promise)
    const { result } = rendered(listing(updateTool()))

    act(() => {
      result.current.update('mage-x')
    })
    act(() => {
      result.current.update('mage-x')
      result.current.update('scripts')
      result.current.hide('scripts')
      result.current.confirmed()
    })

    expect(platform.updateIntegration).toHaveBeenCalledOnce()
    expect(platform.hideToolUpdate).not.toHaveBeenCalled()
    expect(result.current.rows.map((r) => r.kind)).toEqual(['working'])

    await act(async () => {
      answer.resolve(installResult({ message: 'Updated magex to 1.30.0' }))
      await answer.promise
    })

    expect(result.current.toast?.text).toBe('Updated magex to 1.30.0')

    act(() => {
      result.current.closeToast()
    })

    expect(result.current.toast).toBeNull()
  })

  it('stops following a run of the tool’s own updater that a newer one took over', async () => {
    platform.updateIntegration.mockResolvedValue(
      installResult({ message: '', run: 7, tools: listing(selfUpdating({ run: 7, running: true })) }),
    )
    const { result, list } = rendered(listing(selfUpdating()))

    act(() => {
      result.current.update('mage-x')
    })

    await waitFor(() => {
      expect(result.current.rows.map((r) => r.kind)).toEqual(['working'])
    })

    // The settings card started another run since: the card follows that one.
    list(listing(selfUpdating({ run: 8, running: true })))

    expect(result.current.rows.map((r) => r.kind)).toEqual(['offer'])
    expect(result.current.toast).toBeNull()
  })

  it('shows nothing until the settings and the tools have loaded', () => {
    expect(rendered(listing(updateTool()), null).result.current.rows).toEqual([])

    const { result } = renderHook(
      () => useToolUpdates({ ...integrationsOf(listing(updateTool())), tools: null }, settings(), vi.fn()),
      {
        wrapper: at(),
      },
    )

    expect(result.current.rows).toEqual([])
  })

  it('says, plainly, that a tool’s own updater found it already up to date', async () => {
    platform.updateIntegration.mockResolvedValue(
      installResult({ message: '', run: 7, tools: listing(selfUpdating({ run: 7, running: true })) }),
    )
    const { result, list } = rendered(listing(selfUpdating()))

    act(() => {
      result.current.update('mage-x')
    })

    await waitFor(() => {
      expect(result.current.rows.map((r) => r.kind)).toEqual(['working'])
    })

    list(listing(selfUpdating({ run: 7, message: 'magex is already up to date (1.30.0)' })))

    expect(result.current.toast).toMatchObject({ text: 'magex is already up to date (1.30.0)', tone: 'normal' })
  })

  it('says nothing for an update that went with no words, the new tools showing what it did', async () => {
    const replace = vi.fn()
    platform.updateIntegration.mockResolvedValue(installResult({ message: '' }))
    const { result } = renderHook(
      () => useToolUpdates(integrationsOf(listing(updateTool()), replace), settings(), vi.fn()),
      {
        wrapper: at(),
      },
    )

    act(() => {
      result.current.update('mage-x')
    })

    await waitFor(() => {
      expect(replace).toHaveBeenCalledOnce()
    })
    expect(result.current.toast).toBeNull()
  })
})

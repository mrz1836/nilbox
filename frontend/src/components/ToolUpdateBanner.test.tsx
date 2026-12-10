import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../generated/brand'
import type { IntegrationsState } from '../lib/useIntegrations'
import { useToolUpdates } from '../lib/useToolUpdates'
import type { InstallResult, IntegrationTool, IntegrationTools, Settings, ToolUpdateHidden } from '../platform'
import { deferred } from '../test/async'
import { clockAt, FIXED_NOW, fromNow, withClock } from '../test/clock'
import {
  goPreCommitTool,
  installPlan,
  installResult,
  integrationsConfig,
  integrationTool,
  integrationTools,
  latest130,
  settings,
  updateTool,
} from '../test/fixtures'
import { platform } from '../test/platform'
import { Toast } from './Toast'
import { ToolUpdateBanner } from './ToolUpdateBanner'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

const hour = 3_600_000

// selfUpdating is mage-x from a GitHub release in ~/.local/bin, with 1.30.0 out, a copy
// the app didn't install that updates itself, its last update as given.
function selfUpdating(selfUpdate: Partial<IntegrationTool['selfUpdate']> = {}): IntegrationTool {
  return {
    ...updateTool({ foreign: true, updater: '~/.local/bin/magex update:install' }),
    copy: integrationTool().copy,
    selfUpdate: { run: 0, running: false, updated: false, failed: false, message: '', ...selfUpdate },
  }
}

// updated is mage-x once it is at 1.30.0: found, and as new as its latest release.
function updated(): IntegrationTool {
  return integrationTool({ latest: latest130 })
}

// listOf is the tools listed, mage-x as given and go-pre-commit as new as its release.
function listOf(tool: IntegrationTool): IntegrationTools {
  return integrationTools({ tools: [tool, goPreCommitTool()] })
}

// hiddenAs is the settings with mage-x's notice hidden as given.
function hiddenAs(hidden: ToolUpdateHidden): Settings {
  return settings({
    integrations: integrationsConfig({ updateHidden: { ...integrationsConfig().updateHidden, 'mage-x': hidden } }),
  })
}

interface HarnessProps {
  tools: IntegrationTools
  stored: Settings | null
  shown: boolean
  onSaved: (next: Settings) => void
  onDetails: () => void
}

// Harness is the window's part of the notice: the tools as useIntegrations lists them,
// read again as the tools prop changes and replaced as an update returns them; the
// settings, kept as saved; and the toast.
function Harness({ tools, stored, shown, onSaved, onDetails }: HarnessProps) {
  const [seen, setSeen] = useState(tools)
  const [list, setList] = useState(tools)
  const [current, setCurrent] = useState(stored)

  if (seen !== tools) {
    setSeen(tools)
    setList(tools)
  }

  const integrations: IntegrationsState = {
    tools: list,
    error: '',
    checking: false,
    checkError: '',
    checkAgain: () => Promise.resolve(),
    reload: () => Promise.resolve(),
    replace: setList,
  }
  const updates = useToolUpdates(integrations, current, (next) => {
    onSaved(next)
    setCurrent(next)
  })

  return (
    <>
      <ToolUpdateBanner updates={updates} shown={shown} onDetails={onDetails} />
      <Toast toast={updates.toast} seconds={30} onClose={updates.closeToast} />
    </>
  )
}

// renderNotice renders the notice over tools, on a clock that reads now(), and returns
// a way to list the tools again, and what it handed on.
function renderNotice(
  tool: IntegrationTool,
  {
    stored = settings(),
    shown = true,
    now = () => FIXED_NOW,
  }: { stored?: Settings | null; shown?: boolean; now?: () => Date } = {},
) {
  const onSaved = vi.fn<(next: Settings) => void>()
  const onDetails = vi.fn()
  const clock = clockAt(now)
  const harness = (tools: IntegrationTools, isShown: boolean) => (
    <Harness tools={tools} stored={stored} shown={isShown} onSaved={onSaved} onDetails={onDetails} />
  )
  const { rerender } = render(harness(listOf(tool), shown), { wrapper: withClock(clock) })

  return {
    onSaved,
    onDetails,
    clock,
    list: (next: IntegrationTool) => {
      rerender(harness(listOf(next), shown))
    },
    show: (isShown: boolean) => {
      rerender(harness(listOf(tool), isShown))
    },
  }
}

// notice is the notice's live region.
function notice() {
  return screen.getByRole('status', { name: 'Tool updates' })
}

// button is the notice's button named name.
function button(name: string) {
  return within(notice()).getByRole('button', { name })
}

// toast is the toast showing.
function toast() {
  return screen.getByRole('group', { name: 'Notification' })
}

describe('ToolUpdateBanner', () => {
  it('offers a newer release with Update, What’s new, and a way to hide it', async () => {
    renderNotice(updateTool())

    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available. You have 1.29.5.')
    expect(button('Update')).toBeEnabled()
    expect(button('Hide this for a day')).toHaveAttribute('title', 'Hide this for a day')

    await userEvent.click(button('What’s new'))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(latest130.url)
  })

  it('updates a copy the app installed in one click, says what it did, and goes', async () => {
    const answer = deferred<InstallResult>()
    platform.updateIntegration.mockReturnValue(answer.promise)
    renderNotice(updateTool())

    await userEvent.click(button('Update'))

    expect(platform.updateIntegration).toHaveBeenCalledExactlyOnceWith('mage-x')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(notice()).toHaveTextContent('Updating mage-x to 1.30.0…')
    expect(within(notice()).queryByRole('button')).not.toBeInTheDocument()

    await act(async () => {
      answer.resolve(installResult({ message: 'Updated magex to 1.30.0', tools: listOf(updated()) }))
      await answer.promise
    })

    expect(notice()).toBeEmptyDOMElement()
    expect(toast()).toHaveTextContent('Updated magex to 1.30.0')
  })

  it('shows how far the download has got while the update goes', async () => {
    const answer = deferred<InstallResult>()
    platform.updateIntegration.mockReturnValue(answer.promise)
    const { list } = renderNotice(updateTool())

    await userEvent.click(button('Update'))
    list({ ...updateTool(), progress: { step: 'downloading', done: 3_140_000, total: 9_400_000 } })

    expect(notice()).toHaveTextContent('Downloading… 3.1 of 9.4 MB')
    expect(within(notice()).getByRole('progressbar', { name: 'Download' })).toHaveAttribute('aria-valuenow', '33')
  })

  it('asks before replacing a copy the app didn’t install, and updates once the user says so', async () => {
    renderNotice(updateTool({ foreign: true }))

    await userEvent.click(button('Update'))

    const asked = screen.getByRole('dialog', { name: 'Update mage-x to 1.30.0?' })
    expect(asked).toHaveTextContent(`This copy wasn’t installed by ${brand.name}.`)
    expect(platform.updateIntegration).not.toHaveBeenCalled()

    await userEvent.click(within(asked).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(platform.updateIntegration).not.toHaveBeenCalled()

    await userEvent.click(button('Update'))
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Update mage-x to 1.30.0?' })).getByRole('button', { name: 'Replace' }),
    )

    expect(platform.updateIntegration).toHaveBeenCalledExactlyOnceWith('mage-x')
    await waitFor(() => {
      expect(toast()).toHaveTextContent('Updated magex to 1.30.0')
    })
  })

  it('follows a copy that updates itself, without asking, to what its run did', async () => {
    platform.updateIntegration.mockResolvedValue(
      installResult({
        message: '',
        run: 7,
        tools: listOf({
          ...selfUpdating({ run: 7, running: true }),
          progress: { step: 'updating', done: 0, total: 0 },
        }),
      }),
    )
    const { list } = renderNotice(selfUpdating())

    await userEvent.click(button('Update'))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await waitFor(() => {
      expect(notice()).toHaveTextContent('magex is updating itself…')
    })

    list({
      ...updated(),
      selfUpdate: { run: 7, running: false, updated: true, failed: false, message: 'Updated magex to 1.30.0' },
    })

    expect(notice()).toBeEmptyDOMElement()
    expect(toast()).toHaveTextContent('Updated magex to 1.30.0')
  })

  it('says why a tool’s own updater failed, with Try again', async () => {
    platform.updateIntegration.mockResolvedValue(
      installResult({ message: '', run: 7, tools: listOf(selfUpdating({ run: 7, running: true })) }),
    )
    const { list } = renderNotice(selfUpdating())

    await userEvent.click(button('Update'))
    await waitFor(() => {
      expect(notice()).toHaveTextContent('Updating mage-x to 1.30.0…')
    })

    list(selfUpdating({ run: 7, running: false, failed: true, message: 'the checksum didn’t match' }))

    expect(notice()).toHaveTextContent('mage-x didn’t update: the checksum didn’t match')
    expect(button('Try again')).toHaveFocus()
    expect(screen.queryByRole('group', { name: 'Notification' })).not.toBeInTheDocument()
  })

  it('says why an update failed, and tries again, or opens the details', async () => {
    platform.updateIntegration.mockRejectedValueOnce(new Error('A run uses magex now. Try again once it ends.'))
    const { onDetails } = renderNotice(updateTool())

    await userEvent.click(button('Update'))

    await waitFor(() => {
      expect(notice()).toHaveTextContent('mage-x didn’t update: A run uses magex now. Try again once it ends.')
    })

    await userEvent.click(button('Details'))
    expect(onDetails).toHaveBeenCalledOnce()

    await userEvent.click(button('Try again'))

    expect(platform.updateIntegration).toHaveBeenCalledTimes(2)
    await waitFor(() => {
      expect(toast()).toHaveTextContent('Updated magex to 1.30.0')
    })
  })

  it('offers no Update for a Homebrew copy, saying why with the command, and opens the details', async () => {
    const brewed = goPreCommitTool({
      state: 'update',
      latest: { ...goPreCommitTool().latest, version: '1.13.0' },
    })
    const onDetails = vi.fn()

    render(
      <Harness
        tools={integrationTools({ tools: [integrationTool(), brewed] })}
        stored={settings()}
        shown
        onSaved={vi.fn()}
        onDetails={onDetails}
      />,
      { wrapper: withClock(clockAt(FIXED_NOW)) },
    )

    expect(notice()).toHaveTextContent(
      'go-pre-commit 1.13.0 is available. Homebrew manages this copy. Update it with brew upgrade go-pre-commit.',
    )
    expect(within(notice()).getByText('brew upgrade go-pre-commit')).toHaveClass('font-mono')
    expect(within(notice()).queryByRole('button', { name: 'Update' })).not.toBeInTheDocument()

    await userEvent.click(button('Details'))
    expect(onDetails).toHaveBeenCalledOnce()
  })

  it('shows the command after a reason that doesn’t name it', () => {
    renderNotice({
      ...updateTool({ blocked: 'Homebrew manages this copy.', brewCommand: 'brew upgrade mage-x' }),
    })

    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available. Homebrew manages this copy. brew upgrade mage-x')
    expect(within(notice()).getByText('brew upgrade mage-x')).toHaveClass('font-mono')
  })

  it('says why a linked copy can’t update, with no command to run', () => {
    renderNotice({
      ...updateTool({ blocked: `~/.local/bin/magex is a link, so ${brand.name} won’t replace it.`, brewCommand: '' }),
    })

    expect(notice()).toHaveTextContent('is a link, so')
    expect(within(notice()).queryByRole('button', { name: 'Update' })).not.toBeInTheDocument()
    expect(notice().querySelector('code')).toBeNull()
  })

  it('holds Update while the tool is still being looked for', () => {
    renderNotice({ ...updateTool(), checking: true })

    expect(button('Update')).toBeDisabled()
    expect(button('Update')).toHaveAttribute('title', `${brand.name} is still looking for magex`)
  })

  it('hides the notice at once with ×, and stores that for a day for this version', async () => {
    const { onSaved } = renderNotice(updateTool())

    await userEvent.click(button('Hide this for a day'))

    expect(notice()).toBeEmptyDOMElement()
    expect(platform.hideToolUpdate).toHaveBeenCalledExactlyOnceWith('mage-x', '1.30.0')
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalledOnce()
    })
    expect(onSaved.mock.calls[0]?.[0].integrations.updateHidden['mage-x']).toEqual({
      version: '1.30.0',
      until: fromNow(24 * hour).toISOString(),
    })
  })

  it('keeps the notice hidden this session when storing that fails', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    platform.hideToolUpdate.mockRejectedValueOnce(new Error('database is locked'))
    renderNotice(updateTool())

    await userEvent.click(button('Hide this for a day'))

    await waitFor(() => {
      expect(logged).toHaveBeenCalledOnce()
    })
    expect(notice()).toBeEmptyDOMElement()
  })

  it('shows a newer release than the one hidden', () => {
    renderNotice(updateTool(), { stored: hiddenAs({ version: '1.29.9', until: fromNow(hour).toISOString() }) })

    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available.')
  })

  it('shows the notice again once the day it was hidden for is over', () => {
    let now = FIXED_NOW
    const { clock } = renderNotice(updateTool(), {
      stored: hiddenAs({ version: '1.30.0', until: fromNow(hour).toISOString() }),
      now: () => now,
    })

    expect(notice()).toBeEmptyDOMElement()

    now = fromNow(hour + 60_000)
    act(() => {
      clock.read()
    })

    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available.')
  })

  it('shows nothing while it is held, while the settings load, or for a tool that is off or current', () => {
    const { show } = renderNotice(updateTool(), { shown: false })

    expect(notice()).toBeEmptyDOMElement()

    show(true)
    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available.')

    render(<Harness tools={listOf(updateTool())} stored={null} shown onSaved={vi.fn()} onDetails={vi.fn()} />, {
      wrapper: withClock(clockAt(FIXED_NOW)),
    })
    expect(screen.getAllByRole('status', { name: 'Tool updates' })[1]).toBeEmptyDOMElement()
  })

  it('leaves out a tool that is off, and one whose copy is as new as its release', () => {
    render(
      <Harness
        tools={integrationTools({
          tools: [{ ...updateTool(), on: false }, goPreCommitTool({ install: installPlan({ blocked: '' }) })],
        })}
        stored={settings()}
        shown
        onSaved={vi.fn()}
        onDetails={vi.fn()}
      />,
      { wrapper: withClock(clockAt(FIXED_NOW)) },
    )

    expect(notice()).toBeEmptyDOMElement()
  })
})

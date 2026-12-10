import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Setup } from './platform'
import {
  goPreCommitTool,
  integrationTool,
  integrationTools,
  item,
  latest130,
  list,
  snapshot,
  updateTool,
} from './test/fixtures'
import { nextTask } from './test/async'
import { platform, renderApp, send } from './test/platform'

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// The notice, Settings, and the first-run setup load apart from the first paint; they are
// imported once before the tests, so no test pays their cold import inside a findBy's wait.
beforeAll(async () => {
  await Promise.all([
    import('./components/ToolUpdateBanner'),
    import('./components/SettingsView'),
    import('./components/setup/SetupView'),
  ])
})

beforeEach(() => {
  platform.getInboxSnapshot.mockResolvedValue(snapshot({ reviewRequested: list([item()]) }))
  platform.listIntegrations.mockResolvedValue(integrationTools({ tools: [updateTool(), goPreCommitTool()] }))
})

// brewed is go-pre-commit from Homebrew with 1.13.0 out, which the app can't update.
const brewed = () => goPreCommitTool({ state: 'update', latest: { ...goPreCommitTool().latest, version: '1.13.0' } })

// notice is the tools' update notice's live region.
function notice() {
  return screen.getByRole('status', { name: 'Tool updates' })
}

// offered waits for the notice to offer mage-x 1.30.0.
async function offered() {
  await waitFor(() => {
    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available.')
  })
}

describe('App’s tool update notice', () => {
  it('shows on the inbox under the toolbar, and stays out of Settings → Integrations, reached any way', async () => {
    await renderApp()
    await screen.findByRole('region', { name: 'Review requested' })
    await offered()

    await userEvent.click(within(notice()).getByRole('button', { name: 'What’s new' }))
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(latest130.url)

    // Settings opens at Account, where the notice still shows, then turns to Integrations.
    await userEvent.click(await screen.findByRole('button', { name: 'Account: octo-user' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Settings/ }))
    const sections = await screen.findByRole('navigation', { name: 'Settings sections' })
    expect(notice()).toHaveTextContent('mage-x 1.30.0 is available.')

    await userEvent.click(within(sections).getByRole('button', { name: 'Integrations' }))
    expect(await screen.findByRole('heading', { name: 'Integrations', level: 2 })).toBeInTheDocument()
    expect(notice()).toBeEmptyDOMElement()

    await userEvent.click(screen.getByRole('button', { name: 'Close settings' }))
    await offered()
  })

  it('opens Settings → Integrations from a copy it can’t update, and hides while it shows', async () => {
    platform.listIntegrations.mockResolvedValue(integrationTools({ tools: [integrationTool(), brewed()] }))
    await renderApp()

    await waitFor(() => {
      expect(notice()).toHaveTextContent('go-pre-commit 1.13.0 is available.')
    })
    await userEvent.click(within(notice()).getByRole('button', { name: 'Details' }))

    expect(await screen.findByRole('heading', { name: 'Integrations', level: 2 })).toBeInTheDocument()
    expect(notice()).toBeEmptyDOMElement()
  })

  it('goes once the tools list the copy as current', async () => {
    await renderApp()
    await offered()

    platform.listIntegrations.mockResolvedValue(
      integrationTools({ tools: [integrationTool({ latest: latest130 }), goPreCommitTool()] }),
    )
    send('tools:updated')

    await waitFor(() => {
      expect(notice()).toBeEmptyDOMElement()
    })
  })

  it('says what an update did in the window’s toast', async () => {
    await renderApp()
    await offered()

    await userEvent.click(within(notice()).getByRole('button', { name: 'Update' }))

    expect(platform.updateIntegration).toHaveBeenCalledExactlyOnceWith('mage-x')
    expect(await screen.findByRole('group', { name: 'Notification' })).toHaveTextContent('Updated magex to 1.30.0')
  })

  it('stays out of the first-run setup', async () => {
    const pending: Setup = { done: false, step: 'welcome' }
    platform.getSetup.mockResolvedValue(pending)
    await renderApp()

    await screen.findByRole('dialog', { name: /Welcome/ })
    await waitFor(() => {
      expect(platform.listIntegrations).toHaveBeenCalled()
    })
    // Every answer the window asked for has landed, the settings' and the tools' among them.
    await nextTask()
    expect(platform.getSettings).toHaveBeenCalled()
    expect(notice()).toBeEmptyDOMElement()
  })
})

import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { IntegrationTools, Settings } from '../../platform'
import { deferred } from '../../test/async'
import {
  goPreCommitTool,
  installPlan,
  installResult,
  integrationsConfig,
  integrationTool,
  integrationTools,
  settings,
} from '../../test/fixtures'
import { platform, send } from '../../test/platform'
import { IntegrationsSection } from './IntegrationsSection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const shellWarning =
  'Couldn’t read your shell’s environment, so runs use a basic PATH, and your ssh agent may be missing.'

function renderSection(stored: Settings | null = settings()) {
  const onSaved = vi.fn<(settings: Settings) => void>()

  render(<IntegrationsSection settings={stored} onSaved={onSaved} />)

  return { onSaved }
}

// cards lists the cards, by name, in the order the section shows them: each tool's, then
// Scripts'.
function cards(): string[] {
  return screen.getAllByRole('region').map((r) => within(r).getByRole('heading').textContent)
}

describe('IntegrationsSection', () => {
  it('says what the tools are, then shows a card for each, in order, then Scripts’', async () => {
    renderSection()

    expect(
      screen.getByText(
        `Each one is found on this Mac, or installed from its GitHub release. ${brand.name} never uses go install or sudo.`,
      ),
    ).toBeInTheDocument()
    expect(screen.getByText('Looking for the tools…')).toBeInTheDocument()

    await waitFor(() => {
      expect(cards()).toEqual(['mage-x', 'go-pre-commit', 'Scripts'])
    })
    expect(screen.queryByText('Looking for the tools…')).not.toBeInTheDocument()
    expect(screen.queryByText(shellWarning)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check again' })).toBeEnabled()
  })

  it('shows what the last run found while it looks again', async () => {
    platform.listIntegrations.mockResolvedValue(
      integrationTools({
        tools: [integrationTool({ checking: true }), goPreCommitTool({ checking: true, state: 'missing' })],
        shellChecked: false,
        shellRead: false,
      }),
    )
    renderSection()

    const mageX = within(await screen.findByRole('region', { name: 'mage-x' }))
    expect(mageX.getByText('magex 1.29.5 · ~/.local/bin/magex · GitHub release')).toBeInTheDocument()
    expect(mageX.getByText('Checking…')).toBeInTheDocument()
    expect(screen.getAllByText('Checking…')).toHaveLength(2)
    // The shell is still being read, so nothing is said about it yet.
    expect(screen.queryByText(shellWarning)).not.toBeInTheDocument()
  })

  it('reads the tools again when a look for them ends', async () => {
    renderSection()

    await screen.findByRole('region', { name: 'mage-x' })
    platform.listIntegrations.mockResolvedValue(integrationTools({ tools: [integrationTool({ state: 'missing' })] }))
    send('tools:updated')

    await waitFor(() => {
      expect(cards()).toEqual(['mage-x', 'Scripts'])
    })
    expect(screen.getByText('Not on this Mac')).toBeInTheDocument()
  })

  it('says why the tools could not be listed', async () => {
    platform.listIntegrations.mockRejectedValue(new Error('database is locked'))
    renderSection()

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t list the tools: database is locked')
    expect(screen.queryByText('Looking for the tools…')).not.toBeInTheDocument()
    expect(cards()).toEqual(['Scripts'])
  })

  it('checks again, busy until it is done, showing what it found', async () => {
    const checking = deferred<IntegrationTools>()
    platform.checkIntegrationsAgain.mockReturnValue(checking.promise)
    renderSection()

    await screen.findByRole('region', { name: 'mage-x' })
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }))

    expect(platform.checkIntegrationsAgain).toHaveBeenCalledOnce()
    expect(screen.getByRole('button', { name: 'Checking…' })).toBeDisabled()
    // Each card says it is checking, beside what it showed.
    expect(within(screen.getByRole('region', { name: 'go-pre-commit' })).getByText('Checking…')).toBeInTheDocument()

    act(() => {
      checking.resolve(integrationTools({ tools: [integrationTool({ state: 'update' })] }))
    })

    expect(await screen.findByRole('button', { name: 'Check again' })).toBeEnabled()
    expect(cards()).toEqual(['mage-x', 'Scripts'])
    expect(screen.queryByText('Checking…')).not.toBeInTheDocument()
  })

  it('says why checking again failed', async () => {
    platform.checkIntegrationsAgain.mockRejectedValue(new Error('the shell timed out'))
    renderSection()

    await screen.findByRole('region', { name: 'mage-x' })
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('the shell timed out')
    expect(cards()).toEqual(['mage-x', 'go-pre-commit', 'Scripts'])
  })

  it('says when the shell’s environment couldn’t be read, with a way to try again', async () => {
    platform.listIntegrations.mockResolvedValue(integrationTools({ shellChecked: true, shellRead: false }))
    platform.checkIntegrationsAgain.mockResolvedValue(integrationTools())
    renderSection()

    const warning = await screen.findByRole('note')
    expect(warning).toHaveTextContent(shellWarning)
    // The warning opens the section, before what the tools are.
    expect(warning.compareDocumentPosition(screen.getByText(/^Each one is found on this Mac/))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )

    await userEvent.click(within(warning).getByRole('button', { name: 'Check again' }))

    expect(platform.checkIntegrationsAgain).toHaveBeenCalledOnce()
    await waitFor(() => {
      expect(screen.queryByText(shellWarning)).not.toBeInTheDocument()
    })
  })

  it('flips a tool’s switch for good, and shows the tools as read again', async () => {
    const { onSaved } = renderSection()
    const toggle = await screen.findByRole('switch', { name: 'go-pre-commit' })

    platform.listIntegrations.mockResolvedValue(
      integrationTools({ tools: [integrationTool(), goPreCommitTool({ switch: 'off', on: false })] }),
    )
    await userEvent.click(toggle)

    expect(platform.setIntegrationEnabled).toHaveBeenCalledExactlyOnceWith('go-pre-commit', 'off')
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalledOnce()
    })
    expect(onSaved.mock.lastCall?.[0].integrations.switches['go-pre-commit']).toBe('off')
    await waitFor(() => {
      expect(toggle).toBeEnabled()
    })
    expect(toggle).not.toBeChecked()
    expect(within(screen.getByRole('region', { name: 'go-pre-commit' })).getByText('Off')).toBeInTheDocument()
    expect(platform.listIntegrations).toHaveBeenCalledTimes(2)
  })

  it('installs a tool, and shows the tools as the install left them', async () => {
    platform.listIntegrations.mockResolvedValue(
      integrationTools({
        tools: [
          integrationTool({
            state: 'missing',
            on: false,
            install: installPlan({
              action: 'install',
              version: '1.30.0',
              replaces: '',
              replacesPath: '',
              foreign: false,
            }),
          }),
        ],
      }),
    )
    platform.installIntegration.mockResolvedValue(
      installResult({ tools: integrationTools({ tools: [integrationTool()] }) }),
    )
    renderSection()

    const card = within(await screen.findByRole('region', { name: 'mage-x' }))
    await userEvent.click(card.getByRole('button', { name: 'Install mage-x 1.30.0' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Install' }))

    expect(await card.findByText('Installed mage-x 1.30.0 in ~/.local/bin')).toBeInTheDocument()
    // The note and the tools the install returned may render a moment apart under load.
    expect(await card.findByText('magex 1.29.5 · ~/.local/bin/magex · GitHub release')).toBeInTheDocument()
    expect(card.queryByRole('button', { name: /^install/i })).not.toBeInTheDocument()
    expect(platform.installIntegration).toHaveBeenCalledExactlyOnceWith('mage-x')
    // The install returned the tools, so the list is not read again.
    expect(platform.listIntegrations).toHaveBeenCalledOnce()
  })
})

describe('IntegrationsSection’s runs', () => {
  const terminalChoice = 'Terminal: iTerm2, as set in Launching'
  const note = `Runs in your terminal can ask for a passphrase. ${brand.name} follows both.`

  // runsIn is the choice of where runs go.
  function runsIn() {
    return within(screen.getByRole('radiogroup', { name: 'Runs in' }))
  }

  it('offers the app or the terminal chosen in Launching, with the stored one chosen', async () => {
    renderSection()

    expect(screen.getByRole('heading', { name: 'Runs' })).toBeInTheDocument()
    await runsIn().findByRole('radio', { name: terminalChoice })
    expect(
      runsIn()
        .getAllByRole('radio')
        .map((r) => r.getAttribute('value')),
    ).toEqual(['app', 'terminal'])
    expect(runsIn().getByRole('radio', { name: brand.name })).toBeChecked()
    expect(runsIn().getByRole('radio', { name: terminalChoice })).not.toBeChecked()
    expect(runsIn().getByRole('radio', { name: terminalChoice })).toHaveClass('radio')
    expect(screen.getByRole('radiogroup', { name: 'Runs in' })).toHaveAccessibleDescription(note)

    // The tools come after; the runs wait for nothing.
    await screen.findByRole('region', { name: 'mage-x' })
  })

  it('names the terminal Launching chooses', async () => {
    platform.runsTerminal.mockResolvedValue('terminal')
    renderSection(settings({ terminal: 'terminal', integrations: integrationsConfig({ runsIn: 'terminal' }) }))

    expect(await runsIn().findByRole('radio', { name: 'Terminal: Terminal, as set in Launching' })).toBeChecked()
    await screen.findByRole('region', { name: 'mage-x' })
  })

  it('names the launch terminal at once while it hosts no launches, before the backend answers', async () => {
    platform.runsTerminal.mockReturnValue(new Promise(() => {}))
    renderSection(settings({ terminal: 'warp', integrations: integrationsConfig({ runsIn: 'terminal' }) }))

    expect(runsIn().getByRole('radio', { name: 'Terminal: Warp, as set in Launching' })).toBeChecked()
    await screen.findByRole('region', { name: 'mage-x' })
  })

  it('names no terminal while the backend works out where runs go beside Pane', async () => {
    platform.runsTerminal.mockReturnValue(new Promise(() => {}))
    renderSection(settings({ terminal: 'pane', integrations: integrationsConfig({ runsIn: 'terminal' }) }))

    expect(runsIn().getByRole('radio', { name: 'Terminal: your terminal, as set in Launching' })).toBeChecked()
    await screen.findByRole('region', { name: 'mage-x' })
  })

  it('names the terminal runs open in, never Pane, which hosts the launches', async () => {
    platform.runsTerminal.mockResolvedValue('warp')
    renderSection(settings({ terminal: 'pane', integrations: integrationsConfig({ runsIn: 'terminal' }) }))

    expect(await runsIn().findByRole('radio', { name: 'Terminal: Warp, as set in Launching' })).toBeChecked()
    expect(runsIn().queryByRole('radio', { name: /Pane/ })).not.toBeInTheDocument()
    expect(platform.runsTerminal).toHaveBeenCalledOnce()
    await screen.findByRole('region', { name: 'mage-x' })
  })

  it('saves where runs go as soon as it is chosen', async () => {
    const { onSaved } = renderSection()

    await userEvent.click(await runsIn().findByRole('radio', { name: terminalChoice }))

    expect(platform.setRunsIn).toHaveBeenCalledExactlyOnceWith('terminal')
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalledWith(settings({ integrations: integrationsConfig({ runsIn: 'terminal' }) }))
    })
  })

  it('shows a choice the backend refused, and goes back to the stored one', async () => {
    platform.setRunsIn.mockRejectedValue(new Error('unknown place for runs'))
    renderSection()

    await userEvent.click(await runsIn().findByRole('radio', { name: terminalChoice }))

    expect(await screen.findByRole('alert')).toHaveTextContent('unknown place for runs')
    // The change shows at once and goes back as its save ends, which can be a render
    // after the refusal shows.
    await waitFor(() => {
      expect(runsIn().getByRole('radio', { name: brand.name })).toBeChecked()
    })
    expect(screen.getByRole('radiogroup', { name: 'Runs in' })).toHaveAccessibleDescription(
      `${note} unknown place for runs`,
    )
  })

  it('offers a release after a merge while mage-x can be used, and saves the switch at once', async () => {
    const { onSaved } = renderSection()
    const offer = screen.getByRole('switch', { name: 'Offer a release after you merge a pull request' })

    expect(offer).toBeChecked()
    await waitFor(() => {
      expect(offer).toBeEnabled()
    })
    expect(offer).toHaveAccessibleDescription(
      'The toast that says a pull request merged offers to release its repository. It never releases by itself.',
    )

    await userEvent.click(offer)

    expect(platform.setOfferAfterMerge).toHaveBeenCalledExactlyOnceWith(false)
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalledWith(settings({ integrations: integrationsConfig({ offerAfterMerge: false }) }))
    })
  })

  it('greys the offer out while mage-x can’t be used, saying it needs mage-x', async () => {
    platform.listIntegrations.mockResolvedValue(
      integrationTools({ tools: [integrationTool({ state: 'missing', on: false }), goPreCommitTool()] }),
    )
    renderSection()

    await screen.findByRole('region', { name: 'mage-x' })

    const offer = screen.getByRole('switch', { name: 'Offer a release after you merge a pull request' })

    expect(offer).toBeDisabled()
    expect(offer).toHaveAccessibleDescription('Needs mage-x: turn it on above, and make sure it can be used.')
  })

  it('shows an offer the backend refused beside the switch, not beside Runs in', async () => {
    platform.setOfferAfterMerge.mockRejectedValue(new Error('database is locked'))
    renderSection()

    const offer = screen.getByRole('switch', { name: 'Offer a release after you merge a pull request' })

    await waitFor(() => {
      expect(offer).toBeEnabled()
    })
    await userEvent.click(offer)

    expect(await screen.findByRole('alert')).toHaveTextContent('database is locked')
    // The change shows at once and goes back as its save ends, which can be a render
    // after the refusal shows.
    await waitFor(() => {
      expect(offer).toBeChecked()
    })
    expect(offer).toHaveAccessibleDescription(/database is locked$/)
    expect(screen.getByRole('radiogroup', { name: 'Runs in' })).toHaveAccessibleDescription(note)
  })

  it('waits for the settings to say where runs go', async () => {
    renderSection(null)

    await screen.findByRole('region', { name: 'mage-x' })
    expect(screen.queryByRole('radiogroup', { name: 'Runs in' })).not.toBeInTheDocument()
  })
})

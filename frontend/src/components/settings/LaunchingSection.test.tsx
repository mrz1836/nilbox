import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { DefaultPrompts, PaneStatus, Prompt, Settings } from '../../platform'
import { deferred } from '../../test/async'
import {
  agents,
  alertDefaults,
  defaultPrompts,
  paneStatus,
  profile,
  prompt,
  prompts,
  settings,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import { LaunchingSection } from './LaunchingSection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// alertLibrary is the small library with two prompts for security alerts: the Dependabot
// alert's fix, and one for every kind.
function alertLibrary(): Prompt[] {
  return [
    ...prompts(),
    prompt({ id: 41, nickname: 'Fix security alert', appliesTo: 'alert', alertKinds: ['dependabot'] }),
    prompt({
      id: 43,
      nickname: 'Fix any alert',
      appliesTo: 'alert',
      alertKinds: ['dependabot', 'code-scanning', 'secret-scanning'],
    }),
  ]
}

function renderSection(current: Settings, library: Prompt[], defaults: DefaultPrompts | null = defaultPrompts()) {
  const onSaved = vi.fn()
  const onLaunchChanged = vi.fn(() => Promise.resolve())

  const { unmount } = render(
    <LaunchingSection
      settings={current}
      agents={agents()}
      profiles={[profile()]}
      prompts={library}
      defaultPrompts={defaults}
      onSaved={onSaved}
      onLaunchChanged={onLaunchChanged}
    />,
  )

  return { onLaunchChanged, unmount }
}

// securityOn is the settings with the Security tab on.
function securityOn(): Settings {
  return settings({ security: { enabled: true, sweepInterval: 1800, genericSecrets: true } })
}

describe('LaunchingSection’s prompts for security alerts', () => {
  it('shows no row for them while the Security tab is off', () => {
    renderSection(settings(), alertLibrary())

    expect(screen.queryByRole('combobox', { name: 'Prompt for Dependabot alerts' })).not.toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Prompt for pull requests' })).toBeInTheDocument()
  })

  it('offers each kind of alert the prompts that cover it, and none for items', () => {
    renderSection(securityOn(), alertLibrary(), defaultPrompts({ alerts: alertDefaults({ dependabot: 43 }) }))

    const dependabot = screen.getByRole('combobox', { name: 'Prompt for Dependabot alerts' })
    expect(dependabot).toHaveValue('43')
    expect(
      within(dependabot)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Fix security alert', 'Fix any alert'])
    expect(dependabot).toHaveAccessibleDescription(
      'What the Fix dialog on the Security tab starts with for Dependabot alerts. Edit prompts on the Prompts tab.',
    )
    expect(
      within(screen.getByRole('combobox', { name: 'Prompt for leaked secrets' }))
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Fix any alert'])
    expect(
      within(screen.getByRole('combobox', { name: 'Prompt for pull requests' }))
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).not.toContain('Fix any alert')
  })

  it('makes a prompt the default for a kind of alert, then loads the prompts again', async () => {
    const { onLaunchChanged } = renderSection(securityOn(), alertLibrary())

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Prompt for code scanning alerts' }), '43')

    expect(platform.setAlertDefault).toHaveBeenCalledExactlyOnceWith('code-scanning', 43)
    await waitFor(() => {
      expect(onLaunchChanged).toHaveBeenCalledOnce()
    })
  })

  it('shows why a kind of alert’s default was refused, under its row', async () => {
    platform.setAlertDefault.mockRejectedValue(new Error('“Fix any alert” isn’t a prompt for leaked secrets.'))
    const { onLaunchChanged } = renderSection(securityOn(), alertLibrary())

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Prompt for leaked secrets' }), '43')

    expect(await screen.findByRole('alert')).toHaveTextContent('isn’t a prompt for leaked secrets')
    expect(onLaunchChanged).not.toHaveBeenCalled()
  })

  it('says so when no prompt covers a kind of alert', () => {
    renderSection(securityOn(), prompts())

    const secrets = screen.getByRole('combobox', { name: 'Prompt for leaked secrets' })
    expect(secrets).toBeDisabled()
    expect(secrets).toHaveAccessibleDescription(
      'No prompt covers leaked secrets yet. Make one for security alerts on the Prompts tab.',
    )
  })

  it('waits for the app’s default prompts before offering them', () => {
    renderSection(securityOn(), alertLibrary(), null)

    expect(screen.getByRole('combobox', { name: 'Prompt for Dependabot alerts' })).toBeDisabled()
  })
})

describe('LaunchingSection’s note for Pane', () => {
  it('says the app adds clones to Pane while Add clones to Pane is on', () => {
    renderSection(settings({ terminal: 'pane', paneAddsClones: true }), prompts())

    expect(screen.getByText(/Each item opens as a pane in Pane, and .* adds your clones to it\./)).toBeInTheDocument()
  })

  it('promises no clone added while the setting is off', () => {
    renderSection(settings({ terminal: 'pane', paneAddsClones: false }), prompts())

    expect(
      screen.getByText(/Each item opens as a pane in Pane, for the clones you have added to it\./),
    ).toBeInTheDocument()
    expect(screen.queryByText(/adds your clones/)).not.toBeInTheDocument()
  })
})

describe('LaunchingSection’s Pane block', () => {
  // renderPane renders the section with Pane the terminal, Pane reading as status says,
  // waits for that reading, and returns the section's unmount.
  async function renderPane(status: PaneStatus = paneStatus(), stored: Partial<Settings> = {}) {
    platform.paneStatus.mockResolvedValue(status)

    const { unmount } = renderSection(settings({ terminal: 'pane', ...stored }), prompts())

    await waitFor(() => {
      expect(screen.queryByText('Checking Pane…')).not.toBeInTheDocument()
    })

    return { unmount }
  }

  // row is the settings row labelled label.
  function row(label: string): HTMLElement {
    const found = document.querySelector<HTMLElement>(`[data-setting="${label}"]`)

    if (found === null) {
      throw new Error(`no row is labelled ${label}`)
    }

    return found
  }

  it('shows only while Pane is the terminal, and reads Pane only then', async () => {
    const { unmount } = renderSection(settings({ terminal: 'iterm2' }), prompts())

    expect(screen.queryByRole('combobox', { name: 'Runs open in' })).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Add clones to Pane' })).not.toBeInTheDocument()
    expect(screen.queryByText(/tells Pane repository names/)).not.toBeInTheDocument()
    expect(platform.paneStatus).not.toHaveBeenCalled()

    unmount()
    await renderPane()

    expect(screen.getByRole('combobox', { name: 'Runs open in' })).toBeInTheDocument()
    expect(platform.paneStatus).toHaveBeenCalledOnce()
  })

  it('says which Pane is installed, and whether it runs', async () => {
    await renderPane(paneStatus({ running: true }))

    expect(screen.getByText('Pane 2.4.269 is running.')).toHaveClass('text-muted')
  })

  it('says so when Pane is quit, or was never opened', async () => {
    await renderPane(paneStatus({ known: false }))

    expect(
      screen.getByText(
        'Pane 2.4.269 is installed, and not running. It hasn’t been opened yet, so its own settings show here once it has.',
      ),
    ).toBeInTheDocument()
    expect(within(row('Pane’s analytics')).queryByText('On')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Turn off/ })).not.toBeInTheDocument()
  })

  it('warns when Pane isn’t installed', async () => {
    await renderPane(paneStatus({ installed: false, version: '' }))

    expect(screen.getByText('Pane isn’t installed. Install it, or choose another terminal above.')).toHaveClass(
      'text-warning',
    )
  })

  it('warns when Pane is older than the oldest a launch opens in', async () => {
    await renderPane(paneStatus({ tooOld: true, version: '2.4.220' }))

    expect(
      screen.getByText(
        'Pane 2.4.220 is older than 2.4.221, the oldest that keeps its analytics off when asked. Update Pane, then launch again.',
      ),
    ).toHaveClass('text-warning')
  })

  it('warns of a login shell a launch doesn’t work in, and of none', async () => {
    await renderPane(paneStatus({ shell: '/opt/homebrew/bin/nu', shellSupported: false }))

    expect(
      screen.getByText(
        /^Pane runs your login shell, nu, and .*’s launches need zsh, bash, sh, ksh, dash, or fish there\. Choose another terminal above\.$/,
      ),
    ).toHaveClass('text-warning')
  })

  it('warns of no login shell found', async () => {
    await renderPane(paneStatus({ shell: '', shellSupported: false }))

    expect(screen.getByText(/^No login shell could be found for Pane/)).toHaveClass('text-warning')
  })

  it('says nothing of a login shell a launch works in', async () => {
    await renderPane()

    expect(screen.queryByText(/login shell/)).not.toBeInTheDocument()
  })

  it('shows why Pane couldn’t be read', async () => {
    platform.paneStatus.mockRejectedValue(new Error('Pane’s settings file, ~/.pane/config.json, can’t be read.'))
    renderSection(settings({ terminal: 'pane' }), prompts())

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Pane’s settings file, ~/.pane/config.json, can’t be read.',
    )
    expect(screen.queryByText('Checking Pane…')).not.toBeInTheDocument()
  })

  it('offers only the terminals that don’t host launches for runs, and Automatic', async () => {
    await renderPane()

    const runs = screen.getByRole('combobox', { name: 'Runs open in' })

    expect(
      within(runs)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Automatic', 'iTerm2', 'Warp', 'Terminal'])
    expect(runs).toHaveValue('')

    await userEvent.selectOptions(runs, 'warp')

    expect(platform.setRunsTerminal).toHaveBeenCalledExactlyOnceWith('warp')
  })

  it('stores Automatic as no terminal', async () => {
    await renderPane(paneStatus(), { runsTerminal: 'terminal' })

    const runs = screen.getByRole('combobox', { name: 'Runs open in' })

    expect(runs).toHaveValue('terminal')

    await userEvent.selectOptions(runs, '')

    expect(platform.setRunsTerminal).toHaveBeenCalledExactlyOnceWith(null)
  })

  it('switches Add clones to Pane and Show the item beside the agent', async () => {
    await renderPane(paneStatus(), { paneAddsClones: true, paneShowsItem: false })

    const clones = screen.getByRole('switch', { name: 'Add clones to Pane' })
    const page = screen.getByRole('switch', { name: 'Show the item beside the agent' })

    expect(clones).toBeChecked()
    expect(page).not.toBeChecked()

    await userEvent.click(clones)
    await userEvent.click(page)

    expect(platform.setPaneAddsClones).toHaveBeenCalledExactlyOnceWith(false)
    expect(platform.setPaneShowsItem).toHaveBeenCalledExactlyOnceWith(true)
  })

  it('says the app won’t add clones while Pane writes into repositories’ AGENTS.md files', async () => {
    const { unmount } = await renderPane()

    expect(screen.getByRole('switch', { name: 'Add clones to Pane' })).toHaveAccessibleDescription(
      /^A launch adds its clone to Pane when Pane doesn’t have it yet/,
    )

    unmount()
    await renderPane(paneStatus({ repoAgentsMd: true }))

    expect(screen.getByRole('switch', { name: 'Add clones to Pane' })).toHaveAccessibleDescription(
      /^Pane is set to write its instructions into your repositories’ AGENTS\.md files, so .* won’t add clones to it, or launch there, until “Publish Pane instructions to AGENTS\.md” is off in Pane’s settings\.$/,
    )
  })

  it('reads Pane’s own switches On or Off, with Turn off while on', async () => {
    await renderPane(paneStatus({ analytics: true, attribution: false, footer: false }))

    expect(within(row('Pane’s analytics')).getByText('On')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Turn off Pane’s analytics' })).toBeEnabled()
    expect(within(row('Pane’s commit attribution and footer')).getByText('Off')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Turn off Pane’s commit attribution and footer' })).toBeNull()
  })

  it('counts the footer alone as attribution still on', async () => {
    await renderPane(paneStatus({ attribution: false, footer: true }))

    expect(within(row('Pane’s commit attribution and footer')).getByText('On')).toBeInTheDocument()
  })

  it('turns a switch of Pane’s off, and shows what Pane reads after', async () => {
    await renderPane()

    await userEvent.click(screen.getByRole('button', { name: 'Turn off Pane’s commit attribution and footer' }))

    expect(platform.turnOffPaneAttribution).toHaveBeenCalledOnce()
    expect(platform.turnOffPaneAnalytics).not.toHaveBeenCalled()
    expect(await within(row('Pane’s commit attribution and footer')).findByText('Off')).toBeInTheDocument()
    expect(within(row('Pane’s analytics')).getByText('On')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Turn off Pane’s analytics' }))

    expect(platform.turnOffPaneAnalytics).toHaveBeenCalledOnce()
    expect(await within(row('Pane’s analytics')).findByText('Off')).toBeInTheDocument()
  })

  it('holds a Turn off while it runs, and only that one', async () => {
    const answer = deferred<PaneStatus>()
    platform.turnOffPaneAnalytics.mockReturnValue(answer.promise)
    await renderPane()

    await userEvent.click(screen.getByRole('button', { name: 'Turn off Pane’s analytics' }))

    expect(screen.getByRole('button', { name: 'Turn off Pane’s analytics' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Turn off Pane’s commit attribution and footer' })).toBeEnabled()

    answer.resolve(paneStatus({ analytics: false }))

    expect(await within(row('Pane’s analytics')).findByText('Off')).toBeInTheDocument()
  })

  it('shows why Pane refused a turn-off under its row', async () => {
    const quitFirst =
      'Quit Pane first: it rewrites its settings while it runs. Or turn this off in Pane → Settings → Privacy.'
    platform.turnOffPaneAnalytics.mockRejectedValue(new Error(quitFirst))
    await renderPane()

    const button = screen.getByRole('button', { name: 'Turn off Pane’s analytics' })

    await userEvent.click(button)

    expect(await within(row('Pane’s analytics')).findByRole('alert')).toHaveTextContent(quitFirst)
    expect(button).toHaveAccessibleDescription(quitFirst)
    expect(within(row('Pane’s analytics')).getByText('On')).toBeInTheDocument()
    expect(within(row('Pane’s commit attribution and footer')).queryByRole('alert')).toBeNull()
  })

  it('says what Notify does only while it is on', async () => {
    const notify = /^Pane’s Notify adds instructions to your global CLAUDE\.md and AGENTS\.md/

    const { unmount } = await renderPane(paneStatus({ notify: true }))
    expect(screen.getByText(notify)).toBeInTheDocument()

    unmount()
    await renderPane(paneStatus({ notify: false }))
    expect(screen.queryByText(notify)).not.toBeInTheDocument()
  })

  it('says Pane pauses idle panes, with its own hours, only while auto-pause is on', async () => {
    const { unmount } = await renderPane(paneStatus({ autoPause: true, autoPauseHours: 12 }))
    expect(
      screen.getByText(
        /^Pane pauses a pane nobody has used for 12 hours, which stops its agent\. Resume it from .*; Pane’s own resume only shows a note\.$/,
      ),
    ).toBeInTheDocument()

    unmount()
    await renderPane(paneStatus({ autoPause: false, autoPauseHours: 12 }))
    expect(screen.queryByText(/Pane pauses a pane/)).not.toBeInTheDocument()
  })

  it('says what the app tells Pane', async () => {
    await renderPane(paneStatus({ known: false }))

    expect(
      screen.getByText(
        /tells Pane repository names, item numbers, and folders only, and turns off Pane’s tracking for everything it starts\.$/,
      ),
    ).toBeInTheDocument()
  })
})

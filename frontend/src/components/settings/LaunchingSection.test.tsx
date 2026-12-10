import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { DefaultPrompts, Prompt, Settings } from '../../platform'
import type { PaneStatus } from '../../platform/pane'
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
import { panePlatform, platform } from '../../test/platform'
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
    panePlatform.paneStatus.mockResolvedValue(status)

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

  // state is the live region that says whether the Pane switch labelled label is on.
  function state(label: string): HTMLElement {
    return within(row(label)).getByRole('status', { name: label })
  }

  const analytics = 'Pane’s analytics'
  const attribution = 'Pane’s commit attribution and footer'

  it('shows only while Pane is the terminal, and reads Pane only then', async () => {
    const { unmount } = renderSection(settings({ terminal: 'iterm2' }), prompts())

    expect(screen.queryByRole('combobox', { name: 'Runs open in' })).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Add clones to Pane' })).not.toBeInTheDocument()
    expect(screen.queryByText(/tells Pane only repository names/)).not.toBeInTheDocument()
    expect(panePlatform.paneStatus).not.toHaveBeenCalled()

    unmount()
    await renderPane()

    expect(screen.getByRole('combobox', { name: 'Runs open in' })).toBeInTheDocument()
    expect(panePlatform.paneStatus).toHaveBeenCalledOnce()
  })

  it('says which Pane is installed, and whether it runs', async () => {
    await renderPane(paneStatus({ running: true }))

    expect(screen.getByText('Pane 2.4.269 is running.')).toHaveClass('text-muted')
  })

  it('says so when Pane runs but isn’t answering', async () => {
    await renderPane(paneStatus({ notAnswering: true }))

    expect(screen.getByText('Pane is running but isn’t answering. Quit and reopen it.')).toHaveClass('text-warning')
    expect(screen.queryByText(/not running/)).not.toBeInTheDocument()
  })

  it('says so when Pane was never opened, with what its first start applies', async () => {
    await renderPane(paneStatus({ known: false, notify: true, autoPause: true, autoPauseHours: 48 }))

    expect(
      screen.getByText(
        'Pane 2.4.269 is installed, and not running. It hasn’t been opened yet, so its own settings show here once it has.',
      ),
    ).toBeInTheDocument()
    expect(state(analytics)).toHaveTextContent('')
    expect(screen.queryByRole('button', { name: /^Turn off/ })).not.toBeInTheDocument()
    expect(screen.getByText(/^Pane’s Notify adds instructions/)).toBeInTheDocument()
    expect(screen.getByText(/^Pane pauses a pane nobody has used for 48 hours/)).toBeInTheDocument()
  })

  it('warns when Pane isn’t installed, and offers nothing of a config it left behind', async () => {
    await renderPane(paneStatus({ installed: false, version: '', known: true, analytics: true, attribution: true }))

    expect(
      screen.getByText('Pane isn’t installed. Install it from runpane.com, or choose another terminal above.'),
    ).toHaveClass('text-warning')
    expect(state(analytics)).toHaveTextContent('')
    expect(state(attribution)).toHaveTextContent('')
    expect(screen.queryByRole('button', { name: /^Turn off/ })).not.toBeInTheDocument()
    expect(screen.queryByText(/^Pane’s Notify/)).not.toBeInTheDocument()
    expect(screen.queryByText(/^Pane pauses/)).not.toBeInTheDocument()
  })

  it('warns when Pane is older than the oldest a launch opens in, and keeps its analytics as they are', async () => {
    await renderPane(paneStatus({ tooOld: true, version: '2.4.220', analytics: true, attribution: true }))

    expect(
      screen.getByText(
        'Pane 2.4.220 is older than 2.4.221, the oldest that keeps its analytics off when asked. Update Pane.',
      ),
    ).toHaveClass('text-warning')
    expect(state(analytics)).toHaveTextContent('On')
    expect(screen.queryByRole('button', { name: `Turn off ${analytics}` })).not.toBeInTheDocument()
    expect(within(row(analytics)).getByText(/Update Pane to turn it off here/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: `Turn off ${attribution}` })).toBeEnabled()
  })

  it('warns of a login shell a launch doesn’t work in', async () => {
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

  it('warns of a settings file Pane’s config can’t be read from, and still says the rest', async () => {
    const unreadable = 'Pane’s settings file, ~/.pane/config.json, can’t be read. Repair it while Pane is quit.'

    await renderPane(
      paneStatus({ known: false, configError: unreadable, analytics: false, notify: false, autoPause: false }),
    )

    expect(screen.getByText(unreadable)).toHaveClass('text-warning')
    expect(screen.getByText('Pane 2.4.269 is installed, and not running.')).toBeInTheDocument()
    expect(state(analytics)).toHaveTextContent('')
  })

  it('warns among the top lines while Pane writes into repositories’ AGENTS.md files', async () => {
    await renderPane(paneStatus({ repoAgentsMd: true }))

    expect(
      screen.getByText(
        'Pane is set to write its instructions into your repositories’ AGENTS.md files, which an agent could commit into a pull request. Turn off “Publish Pane instructions to AGENTS.md” in Pane’s settings, or choose another terminal above.',
      ),
    ).toHaveClass('text-warning')
  })

  it('shows why Pane couldn’t be read', async () => {
    panePlatform.paneStatus.mockRejectedValue(new Error('Pane’s version can’t be read from its Info.plist.'))
    renderSection(settings({ terminal: 'pane' }), prompts())

    expect(await screen.findByRole('alert')).toHaveTextContent('Pane’s version can’t be read from its Info.plist.')
    expect(screen.queryByText('Checking Pane…')).not.toBeInTheDocument()
  })

  it('reads Pane again when the window comes back to the front', async () => {
    await renderPane(paneStatus({ running: true }))

    panePlatform.paneStatus.mockResolvedValue(paneStatus({ running: false }))
    act(() => {
      window.dispatchEvent(new Event('focus'))
    })

    expect(await screen.findByText('Pane 2.4.269 is installed, and not running.')).toBeInTheDocument()
    expect(panePlatform.paneStatus).toHaveBeenCalledTimes(2)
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

  it('reads Pane’s own switches On or Off, with Turn off while on, described by its row', async () => {
    await renderPane(paneStatus({ analytics: true, attribution: false, footer: false }))

    expect(state(analytics)).toHaveTextContent('On')
    expect(screen.getByRole('button', { name: `Turn off ${analytics}` })).toHaveAccessibleDescription(
      'Pane’s own “Allow product analytics,” under Privacy in Pane’s settings.',
    )
    expect(state(attribution)).toHaveTextContent('Off')
    expect(screen.queryByRole('button', { name: `Turn off ${attribution}` })).toBeNull()
  })

  it('counts the footer alone as attribution still on', async () => {
    await renderPane(paneStatus({ attribution: false, footer: true }))

    expect(state(attribution)).toHaveTextContent('On')
  })

  it('turns Pane’s switches off one after the other, each row reading what Pane says after', async () => {
    await renderPane()

    await userEvent.click(screen.getByRole('button', { name: `Turn off ${attribution}` }))

    expect(panePlatform.turnOffPaneAttribution).toHaveBeenCalledOnce()
    expect(panePlatform.turnOffPaneAnalytics).not.toHaveBeenCalled()
    await waitFor(() => {
      expect(state(attribution)).toHaveTextContent('Off')
    })
    expect(state(analytics)).toHaveTextContent('On')

    await userEvent.click(screen.getByRole('button', { name: `Turn off ${analytics}` }))

    expect(panePlatform.turnOffPaneAnalytics).toHaveBeenCalledOnce()
    await waitFor(() => {
      expect(state(analytics)).toHaveTextContent('Off')
    })
    expect(state(attribution)).toHaveTextContent('Off')
  })

  it('moves the focus to the switch’s state once it is off, where it is announced', async () => {
    await renderPane()

    await userEvent.click(screen.getByRole('button', { name: `Turn off ${analytics}` }))

    await waitFor(() => {
      expect(state(analytics)).toHaveFocus()
    })
    expect(state(analytics)).toHaveTextContent('Off')
    expect(state(analytics)).toHaveAttribute('aria-live', 'polite')
    expect(state(analytics)).toHaveAccessibleDescription(
      'Pane’s own “Allow product analytics,” under Privacy in Pane’s settings.',
    )
  })

  it('holds a Turn off while it runs, and only that one', async () => {
    const answer = deferred<PaneStatus>()
    panePlatform.turnOffPaneAnalytics.mockReturnValue(answer.promise)
    await renderPane()

    await userEvent.click(screen.getByRole('button', { name: `Turn off ${analytics}` }))

    expect(screen.getByRole('button', { name: `Turn off ${analytics}` })).toBeDisabled()
    expect(screen.getByRole('button', { name: `Turn off ${attribution}` })).toBeEnabled()

    answer.resolve(paneStatus({ analytics: false }))

    await waitFor(() => {
      expect(state(analytics)).toHaveTextContent('Off')
    })
  })

  it('shows why Pane refused a turn-off under its row, and reads Pane again', async () => {
    const quitFirst =
      'Quit Pane first: it rewrites its settings while it runs. Or turn this off in Pane → Settings → Privacy.'
    panePlatform.turnOffPaneAnalytics.mockRejectedValue(new Error(quitFirst))
    await renderPane(paneStatus({ running: false }))

    panePlatform.paneStatus.mockResolvedValue(paneStatus({ running: true }))

    const button = screen.getByRole('button', { name: `Turn off ${analytics}` })

    await userEvent.click(button)

    expect(await within(row(analytics)).findByRole('alert')).toHaveTextContent(quitFirst)
    expect(button).toHaveAccessibleDescription(
      `Pane’s own “Allow product analytics,” under Privacy in Pane’s settings. ${quitFirst}`,
    )
    expect(state(analytics)).toHaveTextContent('On')
    expect(within(row(attribution)).queryByRole('alert')).toBeNull()
    expect(await screen.findByText('Pane 2.4.269 is running.')).toBeInTheDocument()
    expect(panePlatform.paneStatus).toHaveBeenCalledTimes(2)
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
        /tells Pane only repository names, item numbers, prompt names, folders, the launch script’s path, and pane and tab titles, and the item’s GitHub address while Show the item beside the agent is on\. It turns off Pane’s tracking for everything it starts\.$/,
      ),
    ).toBeInTheDocument()
  })
})

import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { DefaultPrompts, Prompt, Settings } from '../../platform'
import { agents, alertDefaults, defaultPrompts, profile, prompt, prompts, settings } from '../../test/fixtures'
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

  render(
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

  return { onLaunchChanged }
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

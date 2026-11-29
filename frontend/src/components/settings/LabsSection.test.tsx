import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { Settings } from '../../platform'
import { settings } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { renderSaving, type SavingProps } from '../../test/settings'
import { LabsSection } from './LabsSection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// on is the settings with Security alerts (beta) on.
function on(): Settings {
  const s = settings()

  return { ...s, security: { ...s.security, enabled: true } }
}

function renderLabs(current: Settings = settings(), onLaunchChanged = vi.fn(() => Promise.resolve())) {
  const view = renderSaving(
    (props: SavingProps) => <LabsSection {...props} onLaunchChanged={onLaunchChanged} />,
    current,
  )

  return { ...view, onLaunchChanged }
}

describe('LabsSection', () => {
  it('holds only Security alerts (beta) and its line while it is on, as for Autopilot', () => {
    renderLabs(on())

    expect(screen.getByRole('switch', { name: 'Security alerts (beta)' })).toBeChecked()
    expect(screen.getAllByRole('switch')).toHaveLength(2)
    expect(screen.queryByRole('switch', { name: 'Generic secrets' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Check now' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('security-sweep')).not.toBeInTheDocument()
    expect(platform.securityStatus).not.toHaveBeenCalled()
  })

  it('turns it on, which starts the sweep in Go, and reads the prompt library again, asking for no sweep itself', async () => {
    const { onSaved, onLaunchChanged } = renderLabs()

    expect(screen.getByRole('switch', { name: 'Security alerts (beta)' })).not.toBeChecked()
    await userEvent.click(screen.getByRole('switch', { name: 'Security alerts (beta)' }))

    expect(platform.setSecurityEnabled).toHaveBeenCalledExactlyOnceWith(true)
    await waitFor(() => {
      expect(onLaunchChanged).toHaveBeenCalledOnce()
    })
    expect(onSaved.mock.lastCall?.[0].security.enabled).toBe(true)
    expect(platform.checkSecurityNow).not.toHaveBeenCalled()
    expect(screen.queryByRole('switch', { name: 'Generic secrets' })).not.toBeInTheDocument()
  })

  it('turns the switch off with no sweep', async () => {
    renderLabs(on())

    await userEvent.click(screen.getByRole('switch', { name: 'Security alerts (beta)' }))
    expect(platform.setSecurityEnabled).toHaveBeenCalledExactlyOnceWith(false)
    expect(platform.checkSecurityNow).not.toHaveBeenCalled()
  })

  it('says why a switch wasn’t stored, beside it', async () => {
    platform.setSecurityEnabled.mockRejectedValue(new Error('The settings could not be saved.'))
    const { onLaunchChanged } = renderLabs()

    await userEvent.click(screen.getByRole('switch', { name: 'Security alerts (beta)' }))

    expect(await screen.findByText('The settings could not be saved.')).toBeInTheDocument()
    expect(onLaunchChanged).not.toHaveBeenCalled()
  })

  it('keeps Autopilot (beta) as it was', async () => {
    renderLabs()

    await userEvent.click(screen.getByRole('switch', { name: 'Autopilot (beta)' }))

    expect(platform.setAutopilotEnabled).toHaveBeenCalledExactlyOnceWith(!settings().autopilot.enabled)
  })
})

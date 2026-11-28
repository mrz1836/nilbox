import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { Settings } from '../../platform'
import { securityStatus, settings } from '../../test/fixtures'
import { platform, send } from '../../test/platform'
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
  it('starts Security alerts (beta) off, with no Generic secrets and no sweep', () => {
    renderLabs()

    expect(screen.getByRole('switch', { name: 'Security alerts (beta)' })).not.toBeChecked()
    expect(screen.queryByRole('switch', { name: 'Generic secrets' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('security-sweep')).not.toBeInTheDocument()
    expect(platform.securityStatus).not.toHaveBeenCalled()
  })

  it('turns it on, reads the prompt library again, and says the one sweep the switch starts until it ends', async () => {
    platform.securityStatus.mockResolvedValue(securityStatus({ sweptAt: '', summary: '', sweeping: true }))
    const { onSaved, onLaunchChanged } = renderLabs()

    await userEvent.click(screen.getByRole('switch', { name: 'Security alerts (beta)' }))

    expect(platform.setSecurityEnabled).toHaveBeenCalledExactlyOnceWith(true)
    await waitFor(() => {
      expect(onLaunchChanged).toHaveBeenCalledOnce()
    })
    expect(onSaved.mock.lastCall?.[0].security.enabled).toBe(true)
    expect(await screen.findByText('Reading your repositories’ alerts…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check now' })).toBeDisabled()

    platform.securityStatus.mockResolvedValue(
      securityStatus({ summary: 'Dependabot alerts on 94 of 99 repositories, code scanning on 79. Nothing open.' }),
    )
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })

    expect(
      await screen.findByText('Dependabot alerts on 94 of 99 repositories, code scanning on 79. Nothing open.'),
    ).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Generic secrets' })).toBeChecked()
    expect(platform.checkSecurityNow).not.toHaveBeenCalled()
  })

  it('shows the scope GitHub refused a kind for, with the command that grants it', async () => {
    platform.securityStatus.mockResolvedValue(
      securityStatus({
        scopes: [
          {
            kind: 'secret-scanning',
            scopes: ['security_events'],
            command: 'gh auth refresh -s security_events',
            problem: '',
          },
        ],
      }),
    )
    renderLabs(on())

    expect(
      await screen.findByText(/Secret scanning is off where GitHub refused it for want of a scope/),
    ).toBeInTheDocument()
    expect(screen.getByText('gh auth refresh -s security_events')).toBeInTheDocument()
  })

  it('reads the sweep again as the tab changes, and checks now', async () => {
    platform.securityStatus.mockResolvedValue(securityStatus({ summary: 'First.' }))
    renderLabs(on())

    expect(await screen.findByText('First.')).toBeInTheDocument()

    platform.securityStatus.mockResolvedValue(securityStatus({ summary: 'Second.' }))
    send('security:updated', { open: 0, cards: 0, badge: 0, new: 0, closed: 0 })
    expect(await screen.findByText('Second.')).toBeInTheDocument()

    platform.checkSecurityNow.mockResolvedValue(securityStatus({ summary: 'Third.' }))
    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    expect(await screen.findByText('Third.')).toBeInTheDocument()
  })

  it('turns Generic secrets off, and the switch off with no sweep', async () => {
    platform.setSecurityGenericSecrets.mockResolvedValue({
      ...on(),
      security: { ...on().security, genericSecrets: false },
    })
    renderLabs(on())

    await userEvent.click(screen.getByRole('switch', { name: 'Generic secrets' }))
    expect(platform.setSecurityGenericSecrets).toHaveBeenCalledExactlyOnceWith(false)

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

describe('LabsSection’s sweep', () => {
  it('says why Check now failed', async () => {
    platform.checkSecurityNow.mockRejectedValue(new Error('No GitHub token to read the alerts with.'))
    renderLabs(on())

    await userEvent.click(await screen.findByRole('button', { name: 'Check now' }))

    expect(await screen.findByText('No GitHub token to read the alerts with.')).toBeInTheDocument()
  })

  it('starts exactly one sweep as it turns on: the switch’s own, never a Check now beside it', async () => {
    platform.securityStatus.mockResolvedValue(securityStatus({ sweeping: true }))
    renderLabs()

    await userEvent.click(screen.getByRole('switch', { name: 'Security alerts (beta)' }))

    expect(await screen.findByText('Reading your repositories’ alerts…')).toBeInTheDocument()
    expect(platform.setSecurityEnabled).toHaveBeenCalledOnce()
    expect(platform.checkSecurityNow).not.toHaveBeenCalled()
  })
})

import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityState } from '../../lib/useSecurity'
import type { SecurityProgress, SecurityStatus, Settings } from '../../platform'
import { securityProgress, securityScope, securityStatus, securityUnreadable, settings } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { renderSaving, type SavingProps } from '../../test/settings'
import { SecuritySection } from './SecuritySection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// on is the settings with Security alerts (beta) on.
function on(): Settings {
  const s = settings()

  return { ...s, security: { ...s.security, enabled: true } }
}

// stateOf is the Security tab's state as App shares it, with status and the progress heard.
function stateOf(status: SecurityStatus | null, progress: SecurityProgress | null = null): SecurityState {
  return {
    view: null,
    status,
    sweeping: status?.sweeping === true || progress !== null,
    progress,
    error: '',
    setView: vi.fn(),
    visit: vi.fn(() => Promise.resolve(null)),
    endVisit: vi.fn(),
    setStatus: vi.fn(),
    reload: vi.fn(),
  }
}

function renderSection(security: SecurityState | null = stateOf(securityStatus()), current = on()) {
  const onOpenSetting = vi.fn()
  const view = renderSaving(
    (props: SavingProps) => <SecuritySection {...props} security={security} onOpenSetting={onOpenSetting} />,
    current,
  )

  return { ...view, onOpenSetting }
}

// sweep is the part that says what the last sweep read.
function sweep() {
  return within(screen.getByTestId('security-sweep'))
}

describe('SecuritySection', () => {
  it('sets how often the sweep reads, at the section’s top, the default marked, and stores the choice', async () => {
    const { onSaved } = renderSection()

    const every = screen.getByRole('combobox', { name: 'Check every' })
    expect(every).toHaveValue('1800')
    expect(
      within(every)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Every 10 minutes', 'Every 15 minutes', 'Every 30 minutes (default)', 'Every hour', 'Every 2 hours'])

    await userEvent.selectOptions(every, '600')

    expect(platform.setSecuritySweepInterval).toHaveBeenCalledExactlyOnceWith(600)
    await waitFor(() => {
      expect(onSaved.mock.lastCall?.[0].security.sweepInterval).toBe(600)
    })
  })

  it('turns Generic secrets off, and says why a change wasn’t stored', async () => {
    platform.setSecurityGenericSecrets.mockRejectedValueOnce(new Error('The settings could not be saved.'))
    renderSection()

    const generic = screen.getByRole('switch', { name: 'Generic secrets' })
    expect(generic).toBeChecked()

    await userEvent.click(generic)

    expect(platform.setSecurityGenericSecrets).toHaveBeenCalledExactlyOnceWith(false)
    expect(await screen.findByText('The settings could not be saved.')).toBeInTheDocument()
    expect(generic).toBeChecked()
  })

  it('says what the last sweep read and when', () => {
    renderSection(stateOf(securityStatus({ heldUntil: '2026-06-15T12:30:00Z', error: 'No GitHub token.' })))

    expect(sweep().getByText(/^Dependabot alerts on 3 of 3 repositories/)).toHaveTextContent(
      'Dependabot alerts on 3 of 3 repositories, code scanning on 2, secret scanning on 2. 2 alerts open. Read 10m ago.',
    )
    expect(sweep().getByText(/^REST reads wait for the budget/)).toHaveClass('text-warning')
    expect(sweep().getByText('No GitHub token.')).toHaveClass('text-warning')
  })

  it('waits for the status until the window has it', () => {
    renderSection(null)

    expect(sweep().getByText('Reading how the sweep stands…')).toBeInTheDocument()
    expect(screen.getByText('Nothing yet: no sweep has read your repositories.')).toBeInTheDocument()
  })

  it('checks now, shows the status it answers, and says why it failed', async () => {
    const security = stateOf(securityStatus())
    platform.checkSecurityNow.mockResolvedValueOnce(securityStatus({ summary: 'Read again.' }))
    renderSection(security)

    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    await waitFor(() => {
      expect(security.setStatus).toHaveBeenCalledWith(securityStatus({ summary: 'Read again.' }))
    })

    platform.checkSecurityNow.mockRejectedValueOnce(new Error('No GitHub token to read the alerts with.'))
    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    expect(await screen.findByText('No GitHub token to read the alerts with.')).toBeInTheDocument()
  })

  it('shows how far a sweep has got while it runs, each repository being read and each read that failed', () => {
    renderSection(
      stateOf(
        securityStatus({ sweeping: true }),
        securityProgress({
          reading: [
            { repo: 'acme-org/api', since: '2026-06-15T11:59:40Z', problem: '' },
            { repo: 'acme-org/web', since: '2026-06-15T11:59:57Z', problem: '' },
            { repo: 'beta-org/ops', since: '2026-06-15T11:59:59.6Z', problem: '' },
          ],
          failures: [{ repo: 'beta-org/tools', since: '2026-06-15T11:59:20Z', problem: 'Bad credentials' }],
          failed: 3,
        }),
      ),
    )

    expect(screen.getByRole('button', { name: 'Checking…' })).toBeDisabled()
    expect(sweep().getByRole('status')).toHaveTextContent(
      'Reading code scanning and secret scanning · 12 of 40 repositories',
    )
    expect(sweep().getByText('1 min')).toBeInTheDocument()
    expect(
      sweep()
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual([
      'acme-org/api · 20 s · slow',
      'acme-org/web · 3 s',
      'beta-org/ops',
      'beta-org/tools: Bad credentials',
      'and 2 more',
    ])
    expect(sweep().getByRole('list', { name: 'Reading now' }).firstElementChild).toHaveClass('text-warning')
    expect(sweep().getByText('3 reads failed:')).toBeInTheDocument()
    expect(sweep().queryByText(/^Dependabot alerts on/)).not.toBeInTheDocument()
  })

  it('always lists what the last sweep couldn’t read, by repository and why, those hidden on the tab included', () => {
    renderSection(
      stateOf(
        securityStatus({
          unreadable: [
            securityUnreadable({ owner: 'octo-user', name: 'notes', problem: 'Resource not accessible', hidden: true }),
            securityUnreadable({ owner: 'acme-org', name: 'api', list: 'dependabot', read: 'failed', key: 'u2' }),
          ],
          adminOnly: [
            securityUnreadable({
              owner: 'acme-org',
              name: 'web',
              list: 'secret-scanning',
              key: 'a1',
              hidden: true,
            }),
          ],
          scopes: [securityScope({ scopes: ['security_events'], hidden: true })],
          hidden: 2,
        }),
      ),
    )

    const list = screen.getByRole('list', { name: 'What the last sweep couldn’t read' })

    expect(
      within(list)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual([
      'Dependabot alerts can’t be read on acme-org/api',
      'Code scanning can’t be read on octo-user/notes: Resource not accessible · hidden on the tab',
      'Secret scanning isn’t read on acme-org/web · shown only to admins · hidden on the tab',
    ])
    expect(screen.getByText(/^Secret scanning is off where GitHub refused it for want of a scope/)).toHaveTextContent(
      'hidden on the tab',
    )
    expect(screen.getByText('gh auth refresh -s security_events')).toBeInTheDocument()
  })

  it('says when the last sweep read everything', () => {
    renderSection()

    expect(screen.getByText('Nothing: the last sweep read every list it asked for.')).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'What the last sweep couldn’t read' })).not.toBeInTheDocument()
  })

  it('links to its banners in Notifications and its default prompts in Launching', async () => {
    const { onOpenSetting } = renderSection()

    expect(screen.getByRole('button', { name: /^Open Notifications/ })).toHaveAccessibleDescription(
      'Whether a new leaked secret, a new critical or high alert, or a fix’s alert closed shows a banner.',
    )
    expect(screen.getByRole('button', { name: /^Open Launching/ })).toHaveAccessibleDescription(
      'The prompt the Fix dialog starts with for each kind of alert.',
    )
    expect(screen.queryByText(/is in Labs|every other banner/)).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: /^Open Notifications/ }))
    expect(onOpenSetting).toHaveBeenLastCalledWith('notifications', 'Security alerts')

    await userEvent.click(screen.getByRole('button', { name: /^Open Launching/ }))
    expect(onOpenSetting).toHaveBeenLastCalledWith('launching', 'Prompt for Dependabot alerts')
  })
})

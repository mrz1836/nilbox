import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { UnfinishedAdvisory } from '../../platform'
import { renderAt } from '../../test/clock'
import { platform, send } from '../../test/platform'
import { AdvisoryStrip } from './AdvisoryStrip'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const unfinished: UnfinishedAdvisory = {
  fork: 'acme-org/example-repo-ghsa-2c3f-4g5h-6j7m',
  repo: 'acme-org/example-repo',
  ghsa: 'GHSA-2c3f-4g5h-6j7m',
  next: 'release',
  says: 'needs a release',
  mergedAt: '2026-06-15T09:00:00Z',
}

describe('AdvisoryStrip', () => {
  it('is nothing while no advisory is left to finish', async () => {
    renderAt(<AdvisoryStrip confirmPosts />)
    await act(() => Promise.resolve())

    expect(screen.queryByRole('region')).not.toBeInTheDocument()
  })

  it('lists what is left, opens its panel, and follows a change', async () => {
    platform.unfinishedAdvisories.mockResolvedValueOnce([unfinished]).mockResolvedValue([])
    renderAt(<AdvisoryStrip confirmPosts />)

    const strip = await screen.findByRole('region', { name: 'Security advisories to finish' })
    expect(strip).toHaveTextContent('example-repo · fix merged · needs a release')
    expect(platform.refreshAdvisory, 'listing asks GitHub nothing').not.toHaveBeenCalled()

    await userEvent.click(within(strip).getByRole('button', { name: /example-repo/ }))

    const dialog = await screen.findByRole('dialog', { name: 'GHSA-2c3f-4g5h-6j7m in acme-org/example-repo' })
    expect(await within(dialog).findByText('A short read panics')).toBeInTheDocument()
    expect(platform.refreshAdvisory).toHaveBeenCalledExactlyOnceWith(unfinished.fork)

    await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    send('advisories:updated')
    await act(() => Promise.resolve())
    expect(screen.queryByRole('region')).not.toBeInTheDocument()
  })
})

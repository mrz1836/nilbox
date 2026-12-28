import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { ForkClone } from '../../platform'
import { forkClone } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { ForkClonesDialog } from './ForkClonesDialog'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// another is a clone of a second private fork, in the state overrides leave it.
function another(name: string, overrides: Partial<ForkClone> = {}): ForkClone {
  return forkClone({
    path: `/home/user/projects/${name}`,
    displayPath: `~/projects/${name}`,
    fork: `acme-org/${name}`,
    worktrees: 0,
    bytes: 0,
    ...overrides,
  })
}

const lossy = another('example-api-ghsa-2c3f-4g5h-6j7m', {
  state: 'closed',
  loses: ['1 uncommitted file in ~/projects/x', 'commits that never reached acme-org/example-api, on fix-read'],
})
const draft = another('example-web-ghsa-2c3f-4g5h-6j7m', {
  state: 'draft',
  over: false,
  blocked: 'Its advisory isn’t over yet: publish or close it first.',
})

// open shows the dialog once clones are judged, with what its onClose was told.
async function open(clones: ForkClone[], fork?: string) {
  const onClose = vi.fn()

  platform.judgeForkClones.mockResolvedValue(clones)
  render(<ForkClonesDialog fork={fork} onClose={onClose} />)

  const list = clones.length === 0 ? null : await screen.findByRole('list', { name: 'Clones' })

  return { onClose, rows: list === null ? [] : within(list).getAllByRole('listitem') }
}

describe('ForkClonesDialog', () => {
  it('ticks only what goes with nothing lost, and says why the rest stays or what it takes', async () => {
    const { rows } = await open([forkClone(), lossy, draft])

    expect(rows.map((row) => within(row).getByRole<HTMLInputElement>('checkbox').checked)).toEqual([true, false, false])
    expect(rows[0]).toHaveTextContent('example-repo-ghsa-2c3f-4g5h-6j7m 12.3 MB · 1 worktree')
    expect(rows[0]).toHaveTextContent('GHSA-2c3f-4g5h-6j7m in acme-org/example-repo · Published')
    expect(rows[1]).toHaveTextContent(
      'Would go with it: 1 uncommitted file in ~/projects/x and commits that never reached acme-org/example-api, on fix-read.',
    )
    expect(rows[1], 'one not measured says no size').not.toHaveTextContent('MB')
    expect(within(rows[2] as HTMLElement).getByRole('checkbox')).toBeDisabled()
    expect(rows[2]).toHaveTextContent('Its advisory isn’t over yet: publish or close it first.')
    expect(screen.getByRole('button', { name: 'Move 1 clone to the Trash' })).toBeEnabled()
    expect(platform.removeForkClones).not.toHaveBeenCalled()
  })

  it('sends what the user was shown would go, and says what became of each', async () => {
    const { onClose, rows } = await open([forkClone(), lossy])

    platform.removeForkClones.mockResolvedValue([
      { path: forkClone().path, displayPath: forkClone().displayPath, removed: true, reason: '' },
      { path: lossy.path, displayPath: lossy.displayPath, removed: false, reason: 'Something is running in it: node.' },
    ])
    await userEvent.click(within(rows[1] as HTMLElement).getByRole('checkbox'))
    await userEvent.click(screen.getByRole('button', { name: 'Move 2 clones to the Trash' }))

    expect(platform.removeForkClones).toHaveBeenCalledExactlyOnceWith([
      { path: forkClone().path, accepted: [] },
      { path: lossy.path, accepted: lossy.loses },
    ])

    const results = within(await screen.findByRole('list', { name: 'Results' })).getAllByRole('listitem')
    expect(results[0]).toHaveTextContent('example-repo-ghsa-2c3f-4g5h-6j7m is in the Trash.')
    expect(results[1]).toHaveTextContent('example-api-ghsa-2c3f-4g5h-6j7m stayed. Something is running in it: node.')
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(onClose).toHaveBeenCalledExactlyOnceWith(true)
  })

  it('lists one private fork’s clone alone, and says when none is left', async () => {
    const { onClose, rows } = await open([forkClone(), lossy], lossy.fork)

    expect(rows).toHaveLength(1)
    expect(rows[0]).toHaveTextContent('example-api-ghsa-2c3f-4g5h-6j7m')
    expect(screen.getByRole('button', { name: 'Move to the Trash' })).toBeDisabled()

    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalledExactlyOnceWith(false)
  })

  it('says when there is none', async () => {
    await open([])

    expect(await screen.findByText(/^No clone of a security advisory’s private fork/)).toBeInTheDocument()
  })

  it('says why the clones couldn’t be checked, or moved', async () => {
    platform.judgeForkClones.mockRejectedValueOnce(new Error('The folder is gone.'))
    const { unmount } = render(<ForkClonesDialog onClose={vi.fn()} />)

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t check the clones: The folder is gone.')
    unmount()

    platform.removeForkClones.mockRejectedValueOnce(new Error('The settings couldn’t be read.'))
    await open([forkClone()])
    await userEvent.click(screen.getByRole('button', { name: 'Move 1 clone to the Trash' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('The settings couldn’t be read.')
    expect(screen.getByRole('button', { name: 'Move 1 clone to the Trash' })).toBeEnabled()
  })
})

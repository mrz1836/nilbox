import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { renderAt } from '../test/clock'
import { contact, details, item } from '../test/fixtures'
import { platform } from '../test/platform'
import { WaitingDialog } from './WaitingDialog'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// pull is one of author's pull requests waiting on them, last active at updatedAt.
const pull = (id: number, author: string, updatedAt: string) =>
  item({ id, author, updatedAt, details: details({ viewerVerdict: 'changes' }) })

describe('WaitingDialog', () => {
  it('names each person as the user keeps them, else as GitHub does, with where the last nudge went', async () => {
    platform.listContacts.mockResolvedValue([
      contact({ login: 'octo-a', name: '', githubName: 'Ada Lovelace', slack: '', email: 'ada@example.com' }),
    ])
    const onNudge = vi.fn()
    renderAt(
      <WaitingDialog
        people={[
          {
            author: 'Octo-A',
            items: [pull(1, 'Octo-A', '2026-06-13T09:00:00Z')],
            last: { at: '2026-06-15T09:00:00Z', via: 'email' },
          },
          { author: 'octo-b', items: [pull(2, 'octo-b', '2026-06-14T09:00:00Z')], last: { at: '', via: '' } },
        ]}
        onNudge={onNudge}
        onClose={vi.fn()}
      />,
    )

    const rows = screen.getAllByRole('listitem')
    await waitFor(() => {
      expect(rows[0]).toHaveTextContent('Ada Lovelace@Octo-A1 pull request · you nudged them by email 3h ago')
    })
    expect(within(rows[0] as HTMLElement).getByText('Email')).toBeInTheDocument()
    expect(within(rows[0] as HTMLElement).queryByText('Slack')).not.toBeInTheDocument()
    expect(rows[1]).toHaveTextContent('@octo-b1 pull request · quiet for 1d')

    await userEvent.click(screen.getByRole('button', { name: 'Nudge @octo-b' }))
    expect(onNudge).toHaveBeenCalledExactlyOnceWith('octo-b')
  })

  it('says when no one is waited on, and why the contacts couldn’t be read', async () => {
    platform.listContacts.mockRejectedValue(new Error('the database is locked'))
    const onClose = vi.fn()
    renderAt(<WaitingDialog people={[]} onNudge={vi.fn()} onClose={onClose} />)

    expect(screen.getByRole('dialog', { name: 'Waiting on 0 people' })).toHaveTextContent('No one.')
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t read your contacts: the database is locked')

    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(onClose).toHaveBeenCalledOnce()
  })
})

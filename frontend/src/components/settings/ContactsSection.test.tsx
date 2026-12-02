import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { contact } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { ContactsSection } from './ContactsSection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

describe('ContactsSection', () => {
  it('lists the contacts, and saves one the user changed', async () => {
    const ada = contact({ login: 'octo-ada', name: 'Ada', slack: '@ada', email: 'ada@example.com' })
    platform.listContacts.mockResolvedValue([ada])
    platform.saveContact.mockResolvedValue([{ ...ada, slack: '@ada.l' }])
    render(<ContactsSection />)

    const slack = await screen.findByRole('textbox', { name: 'Slack name of @octo-ada' })
    expect(slack).toHaveValue('@ada')
    expect(screen.getByRole('textbox', { name: 'GitHub username of @octo-ada' })).toHaveAttribute('readonly')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()

    await userEvent.clear(slack)
    await userEvent.type(slack, '@ada.l')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.saveContact).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ login: 'octo-ada', name: 'Ada', slack: '@ada.l', email: 'ada@example.com' }),
    )
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    })
  })

  it('adds a contact from the last row, which empties after', async () => {
    platform.saveContact.mockResolvedValue([contact({ login: 'octo-new', name: 'New', slack: '', email: '' })])
    render(<ContactsSection />)

    const login = await screen.findByRole('textbox', { name: 'GitHub username of a new contact' })
    expect(screen.getByRole('button', { name: 'Add' })).toBeDisabled()

    await userEvent.type(login, 'octo-new')
    await userEvent.type(screen.getByRole('textbox', { name: 'Name of the new contact' }), 'New')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))

    expect(platform.saveContact).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ login: 'octo-new', name: 'New', slack: '', email: '' }),
    )
    expect(await screen.findByRole('textbox', { name: 'Name of @octo-new' })).toHaveValue('New')
    expect(screen.getByRole('textbox', { name: 'GitHub username of a new contact' })).toHaveValue('')
  })

  it('deletes one, and says why a save was refused', async () => {
    platform.listContacts.mockResolvedValue([contact({ login: 'octo-ada' })])
    platform.deleteContact.mockResolvedValue([])
    platform.saveContact.mockRejectedValueOnce(new Error('“nope” isn’t an email address.'))
    render(<ContactsSection />)

    const email = await screen.findByRole('textbox', { name: 'Email of @octo-ada' })
    await userEvent.clear(email)
    await userEvent.type(email, 'nope')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('“nope” isn’t an email address.')

    await userEvent.click(screen.getByRole('button', { name: 'Delete @octo-ada' }))
    expect(platform.deleteContact).toHaveBeenCalledExactlyOnceWith('octo-ada')
    await waitFor(() => {
      expect(screen.queryByRole('textbox', { name: 'Email of @octo-ada' })).not.toBeInTheDocument()
    })
  })

  it('says why the contacts couldn’t be read', async () => {
    platform.listContacts.mockRejectedValue(new Error('the database is locked'))
    render(<ContactsSection />)

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t read your contacts: the database is locked')
  })
})

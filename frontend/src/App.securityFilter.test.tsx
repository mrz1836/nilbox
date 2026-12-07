import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { details, item, list, mixedSecurityView, settings, snapshot } from './test/fixtures'
import { platform, renderApp } from './test/platform'

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// Every page's query stands at the first one it rendered with, as a page a keystroke behind
// its field stands while the window is busy (useDeferredValue), so what the strip writes
// shows whether it read the query as typed or as the page drew it.
vi.mock('react', async (importOriginal) => {
  const react = await importOriginal<typeof import('react')>()

  function useBehind<T>(value: T): T {
    return react.useRef(value).current
  }

  return { ...react, useDeferredValue: useBehind }
})

beforeEach(() => {
  platform.getInboxSnapshot.mockResolvedValue(
    snapshot({ reviewRequested: list([item({ id: 1, kind: 'pr', details: details() })]) }),
  )
})

describe('App’s Security tab while its page is behind the field', () => {
  it('writes a tile’s severity onto the query as typed, so no keystroke is lost', async () => {
    const s = settings()
    platform.getSettings.mockResolvedValue({ ...s, security: { ...s.security, enabled: true } })
    platform.securityCards.mockResolvedValue(mixedSecurityView())
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    const tiles = await screen.findByRole('group', { name: 'Filter by severity' })
    const field = screen.getByRole('combobox', { name: 'Filter alerts' })

    await userEvent.type(field, 'repo:example-web')
    // The page still draws the query from before the typing: every tile counts every
    // repository.
    expect(within(tiles).getByRole('button', { name: /^High:/ })).toHaveAccessibleName('High: 3 alerts in 2 fixes')

    await userEvent.click(within(tiles).getByRole('button', { name: /^Critical:/ }))

    expect(field).toHaveValue('repo:example-web severity:critical')
  })

  it('shows a tile pressed at once, as typed, and a second click takes out what the first wrote', async () => {
    const s = settings()
    platform.getSettings.mockResolvedValue({ ...s, security: { ...s.security, enabled: true } })
    platform.securityCards.mockResolvedValue(mixedSecurityView())
    await renderApp()
    await userEvent.click(await screen.findByRole('button', { name: 'Security' }))
    const tiles = await screen.findByRole('group', { name: 'Filter by severity' })
    const field = screen.getByRole('combobox', { name: 'Filter alerts' })
    const high = () => within(tiles).getByRole('button', { name: /^High:/ })

    await userEvent.click(high())

    // The page still draws the query from before the click, yet the tile shows it.
    expect(field).toHaveValue('severity:high')
    expect(high()).toHaveAttribute('aria-pressed', 'true')
    expect(within(tiles).getByRole('button', { name: /^Low:/ })).toHaveAttribute('aria-pressed', 'false')

    await userEvent.click(high())

    expect(field).toHaveValue('')
    expect(high()).toHaveAttribute('aria-pressed', 'false')

    // Typed, a severity shows pressed before the page catches up.
    await userEvent.type(field, 'severity:low')

    expect(within(tiles).getByRole('button', { name: /^Low:/ })).toHaveAttribute('aria-pressed', 'true')
  })
})

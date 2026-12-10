import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { allNotificationKinds, sessionKinds } from '../../lib/notifications'
import { at } from '../../test/clock'
import { notification } from '../../test/fixtures'
import { EntryRow, kindIcons, kindTones } from './EntryRow'

describe('EntryRow’s lists', () => {
  it('gives every kind the history keeps an icon of its own, the sessions’ none', () => {
    const iconless = allNotificationKinds.filter((kind) => kindIcons[kind] === undefined)

    expect(iconless).toEqual(sessionKinds.map((k) => k.kind))
  })

  it('tones what went wrong red, and what waits for you amber', () => {
    expect(kindTones).toEqual({
      release_failed: 'danger',
      run_failed: 'danger',
      budget_draining: 'warning',
      autopilot_needs_you: 'warning',
      autopilot_problem: 'danger',
      security_secret: 'danger',
      security_critical: 'danger',
      security_high: 'warning',
    })
  })
})

describe('EntryRow’s tone', () => {
  it('makes a failed run stand out in red, and leaves a review request plain', () => {
    const { rerender } = render(
      <ul>
        <EntryRow
          entry={notification({ kind: 'run_failed', title: 'magex lint failed' })}
          onOpen={vi.fn()}
          onDone={vi.fn()}
        />
      </ul>,
      { wrapper: at() },
    )

    expect(screen.getByRole('listitem')).toHaveAttribute('data-tone', 'danger')
    expect(screen.getByRole('listitem').querySelector('button')).toHaveClass('bg-danger/6')

    rerender(
      <ul>
        <EntryRow entry={notification()} onOpen={vi.fn()} onDone={vi.fn()} />
      </ul>,
    )

    expect(screen.getByRole('listitem')).not.toHaveAttribute('data-tone')
  })
})

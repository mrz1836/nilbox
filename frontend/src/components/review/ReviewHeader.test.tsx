import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { item, securityChip } from '../../test/fixtures'
import { SecurityChipsContext } from '../card/SecurityChip'
import { ReviewHeader } from './ReviewHeader'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

describe('ReviewHeader', () => {
  it('carries the chip of a security alert its pull request relates to, which opens its card', async () => {
    const onOpen = vi.fn()
    const chip = securityChip()

    render(
      <SecurityChipsContext value={{ chips: new Map([[1, [chip]]]), onOpen }}>
        <ReviewHeader
          titleId="title"
          review={null}
          item={item({ id: 1, kind: 'pr' })}
          position=""
          onPrev={null}
          onNext={null}
          onClose={vi.fn()}
          onRefresh={vi.fn()}
          checking={false}
        />
      </SecurityChipsContext>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Security alert: GHSA-2c6m-9xrv-q8fj · high' }))

    expect(onOpen).toHaveBeenCalledExactlyOnceWith(chip)
  })

  it('carries none while the Security tab is off', () => {
    render(
      <ReviewHeader
        titleId="title"
        review={null}
        item={item({ id: 1, kind: 'pr' })}
        position=""
        onPrev={null}
        onNext={null}
        onClose={vi.fn()}
        onRefresh={vi.fn()}
        checking={false}
      />,
    )

    expect(screen.queryByRole('button', { name: /Security alert/ })).not.toBeInTheDocument()
  })
})

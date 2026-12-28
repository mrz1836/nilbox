import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { item, review, securityChip } from '../../test/fixtures'
import type { InboxItem, Review } from '../../platform'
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

  it('marks a pull request on a security advisory’s private fork, from the sheet’s read or its card alone', () => {
    const header = (read: Review | null, card: InboxItem | undefined) => (
      <ReviewHeader
        titleId="title"
        review={read}
        item={card}
        position=""
        onPrev={null}
        onNext={null}
        onClose={vi.fn()}
        onRefresh={vi.fn()}
        checking={false}
      />
    )
    const read = review({
      advisory: {
        ghsa: 'GHSA-2c3f-4g5h-6j7m',
        repo: 'acme-org/example-repo',
        url: 'https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m',
      },
    })
    const { rerender } = render(header(read, undefined))

    expect(screen.getByText('private advisory')).toHaveAttribute(
      'title',
      'Fixes GHSA-2c3f-4g5h-6j7m, a security advisory of acme-org/example-repo that isn’t public yet, in its private fork. No checks run there, and GitHub merges it from the advisory.',
    )

    rerender(header(null, item({ advisory: 'GHSA-2c3f-4g5h-6j7m', advisoryRepo: 'acme-org/example-repo' })))
    expect(screen.getByText('private advisory')).toBeInTheDocument()

    rerender(header(review(), item()))
    expect(screen.queryByText('private advisory')).not.toBeInTheDocument()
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

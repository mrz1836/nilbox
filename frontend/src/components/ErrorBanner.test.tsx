import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { ErrorBanner } from './ErrorBanner'

describe('ErrorBanner', () => {
  it('reports a failure as an alert, closed by its Close', async () => {
    const onClose = vi.fn()
    render(<ErrorBanner onClose={onClose}>Could not read the inbox</ErrorBanner>)

    expect(screen.getByRole('alert')).toHaveTextContent('Could not read the inbox')
    expect(screen.getByRole('alert')).toHaveClass('border-danger', 'text-danger')

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('says a warning or a quiet note as a status, in its tone, its close named as asked', async () => {
    const onClose = vi.fn()
    const { rerender } = render(
      <ErrorBanner tone="warning" closeLabel="Hide these warnings" onClose={onClose}>
        Some alerts can’t be read
      </ErrorBanner>,
    )

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveAttribute('data-tone', 'warning')
    expect(screen.getByRole('status')).toHaveClass('border-warning', 'text-warning')

    await userEvent.click(screen.getByRole('button', { name: 'Hide these warnings' }))
    expect(onClose).toHaveBeenCalledOnce()

    rerender(<ErrorBanner tone="muted">Shown only to admins</ErrorBanner>)
    expect(screen.getByRole('status')).toHaveClass('border-border', 'text-muted')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

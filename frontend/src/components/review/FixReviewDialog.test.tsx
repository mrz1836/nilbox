import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { ReviewVerdict } from '../../lib/fixes'
import { offer, review } from '../../test/fixtures'
import { FixReviewDialog } from './FixReviewDialog'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// dialog renders the dialog confirming verdict with text and the line comments counted, and
// returns it with its send and cancel.
function dialog(verdict: ReviewVerdict, text: string, { comments = 0, sends = offer() } = {}) {
  const onSend = vi.fn<(text: string) => void>()
  const onCancel = vi.fn()

  render(
    <FixReviewDialog
      review={review()}
      verdict={verdict}
      offer={sends}
      text={text}
      comments={comments}
      onSend={onSend}
      onCancel={onCancel}
    />,
  )

  return { box: within(screen.getByRole('dialog')), onSend, onCancel }
}

describe('FixReviewDialog', () => {
  it('says what a plain approval does, where, and at which commit, before anything is sent', async () => {
    const { box, onSend } = dialog('approve', 'Reviewed and approved.')

    expect(screen.getByRole('dialog', { name: 'Approve #7?' })).toBeInTheDocument()
    expect(box.getByText(/This approves #7 on GitHub, at commit/)).toBeInTheDocument()
    expect(box.getByText(review().head.slice(0, 7))).toBeInTheDocument()

    await userEvent.click(box.getByRole('button', { name: 'Approve' }))
    expect(onSend).toHaveBeenCalledExactlyOnceWith('Reviewed and approved.')
  })

  it('holds a request for changes back until it has something to say, a line comment or words', async () => {
    const { box, onSend } = dialog('request_changes', '', { sends: offer({ action: 'request_changes' }) })
    const send = box.getByRole('button', { name: 'Request changes' })

    expect(send).toBeDisabled()

    await userEvent.type(box.getByRole('textbox', { name: 'Review text' }), 'Please rename it.')
    await userEvent.click(send)
    expect(onSend).toHaveBeenCalledExactlyOnceWith('Please rename it.')
  })

  it('says the line comments go with it, and sends a request for changes with them alone', () => {
    const { box } = dialog('request_changes', '', { comments: 2, sends: offer({ action: 'request_changes' }) })

    expect(box.getByText('2 line comments go with it.')).toBeInTheDocument()
    expect(box.getByRole('button', { name: 'Request changes' })).toBeEnabled()
  })

  it('waits for warnings to be accepted', async () => {
    const { box, onSend } = dialog('approve_with_notes', 'Approved.', {
      sends: offer({ warnings: ['It changes sensitive files: Workflows.'] }),
    })
    const send = box.getByRole('button', { name: 'Approve' })

    expect(box.getByText('It changes sensitive files: Workflows.')).toBeInTheDocument()
    expect(send).toBeDisabled()

    await userEvent.click(box.getByRole('checkbox', { name: 'I’ve looked, go ahead' }))
    await userEvent.click(send)
    expect(onSend).toHaveBeenCalledOnce()
  })

  it('cancels with nothing sent', async () => {
    const { box, onSend, onCancel } = dialog('approve', 'Approved.')

    await userEvent.click(box.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalledOnce()
    expect(onSend).not.toHaveBeenCalled()
  })
})

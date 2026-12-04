import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { PostConfirmDialog, type PostConfirmDialogProps } from './PostConfirmDialog'

// dialog renders the question with props over a plain approval's, and returns it with its
// answers.
function dialog(props: Partial<PostConfirmDialogProps> = {}) {
  const onConfirm = vi.fn()
  const onCancel = vi.fn()

  render(
    <PostConfirmDialog
      title="Approve on #7?"
      confirmLabel="Approve"
      does="This sends your review to acme-org/example-repo#7 on GitHub."
      text={'Looks good.\n\n- One small thing'}
      onConfirm={onConfirm}
      onCancel={onCancel}
      {...props}
    />,
  )

  return { box: within(screen.getByRole('dialog', { name: props.title ?? 'Approve on #7?' })), onConfirm, onCancel }
}

describe('PostConfirmDialog', () => {
  it('says what the button does and shows the exact text it posts, starting on Cancel', async () => {
    const { box, onConfirm, onCancel } = dialog()

    expect(box.getByText('This sends your review to acme-org/example-repo#7 on GitHub.')).toBeInTheDocument()
    expect(box.getByRole('group', { name: 'What is posted' }).textContent).toBe('Looks good.\n\n- One small thing')
    expect(box.getByRole('button', { name: 'Cancel' })).toHaveFocus()

    await userEvent.click(box.getByRole('button', { name: 'Approve' }))
    expect(onConfirm).toHaveBeenCalledOnce()
    expect(onCancel).not.toHaveBeenCalled()
  })

  it('shows no box for no text, and says the line comments that go with it', () => {
    const { box } = dialog({ text: '  ', comments: 2 })

    expect(box.queryByRole('group', { name: 'What is posted' })).not.toBeInTheDocument()
    expect(box.getByText('2 line comments go with it.')).toBeInTheDocument()
  })

  it('waits for warnings to be accepted', async () => {
    const { box, onConfirm } = dialog({ warnings: ['It changes sensitive files: Workflows.'] })
    const send = box.getByRole('button', { name: 'Approve' })

    expect(send).toBeDisabled()

    await userEvent.click(box.getByRole('checkbox', { name: 'I’ve looked, go ahead' }))
    await userEvent.click(send)
    expect(onConfirm).toHaveBeenCalledOnce()
  })

  it('cancels with nothing posted', async () => {
    const { box, onConfirm, onCancel } = dialog()

    await userEvent.click(box.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalledOnce()
    expect(onConfirm).not.toHaveBeenCalled()
  })
})

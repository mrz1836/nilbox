import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityChipInfo } from '../../platform'
import { securityChip } from '../../test/fixtures'
import { chipWords, SecurityChip, SecurityChipsContext, type SecurityChipRows } from './SecurityChip'

// renderChip renders item 1's chip under rows, as App provides them while the Security tab
// is on, or under none.
function renderChip(rows: SecurityChipRows | null, look: 'chip' | 'tag' = 'chip') {
  return render(
    <SecurityChipsContext value={rows}>
      <SecurityChip itemId={1} look={look} />
    </SecurityChipsContext>,
  )
}

// rowsOf are the chips of item 1, opening with onOpen.
function rowsOf(chips: SecurityChipInfo[], onOpen = vi.fn()): SecurityChipRows {
  return { chips: new Map([[1, chips]]), onOpen }
}

describe('SecurityChip', () => {
  it('says the advisory, the rule, or the secret, and when it was fixed', () => {
    expect(chipWords(securityChip())).toBe('GHSA-2c6m-9xrv-q8fj · high')
    expect(chipWords(securityChip({ kind: 'code-scanning', tool: 'CodeQL', ruleId: 'go/clear-text-logging' }))).toBe(
      'CodeQL go/clear-text-logging',
    )
    expect(chipWords(securityChip({ kind: 'secret-scanning', secretType: 'slack_api_token' }))).toBe('Leaked secret')
    expect(chipWords(securityChip({ fixed: true, cardKey: '' }))).toBe('GHSA-2c6m-9xrv-q8fj · high · fixed')
  })

  it('shows nothing while the Security tab is off, or the pull request relates to no alert', () => {
    const { unmount } = renderChip(null)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    unmount()

    renderChip({ chips: new Map(), onOpen: vi.fn() })
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('opens the card in the Security tab, its summary in its tooltip', async () => {
    const onOpen = vi.fn()
    const chip = securityChip()
    const other = securityChip({
      cardKey: 'code-scanning:CodeQL/go/x',
      kind: 'code-scanning',
      tool: 'CodeQL',
      ruleId: 'go/x',
      summary: 'Another one',
    })
    renderChip(rowsOf([chip, other], onOpen))

    const button = screen.getByRole('button', { name: 'Security alert: GHSA-2c6m-9xrv-q8fj · high, and 1 more' })
    expect(button).toHaveAttribute(
      'title',
      'GHSA-2c6m-9xrv-q8fj · high: golang.org/x/net: excessive memory use in an HTTP/2 server\n' +
        'CodeQL go/x: Another one\nClick to open it in the Security tab',
    )
    expect(button).toHaveTextContent('+1')

    await userEvent.click(button)

    expect(onOpen).toHaveBeenCalledExactlyOnceWith(chip)
  })

  it('says a fixed one opens on GitHub', () => {
    renderChip(rowsOf([securityChip({ cardKey: '', fixed: true })]), 'tag')

    expect(screen.getByRole('button')).toHaveAttribute('title', expect.stringContaining('Click to open it on GitHub'))
  })
})

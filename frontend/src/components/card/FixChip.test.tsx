import { render as renderPlain, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { CardPrefsContext, defaultCardPrefs } from '../../lib/cardPrefs'
import { itemFixes } from '../../lib/fixes'
import type { LaunchOptions } from '../../lib/launch'
import type { FixPass, InboxItem } from '../../platform'
import { at, renderAt } from '../../test/clock'
import { agents, agentSession, details, fixPass, item, itemResolution, profile, prompts } from '../../test/fixtures'
import { ItemRow } from '../ItemRow'
import { LaunchControls } from '../LaunchControls'
import { AgentVerdict } from '../review/AgentVerdict'
import { FixesContext, rowFix } from './FixChip'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

const launch: LaunchOptions = {
  agents: agents(),
  profiles: [profile()],
  prompts: prompts(),
  launchDefaults: [],
  onDefaultsSaved: () => Promise.resolve(),
  onManagePrompts: () => undefined,
  onSettingsSaved: () => undefined,
}

// asked is a teammate's pull request 7 that asks for the user's review, its details read.
function asked(overrides: Partial<InboxItem> = {}): InboxItem {
  return item({ reviewRequest: 'you', details: details(), ...overrides })
}

// withFixes wraps ui in the passes, as App provides them.
function withFixes(passes: FixPass[], ui: ReactElement): ReactElement {
  return <FixesContext value={itemFixes(passes)}>{ui}</FixesContext>
}

describe('FixChip', () => {
  it('counts what a fix pass fixed on the card, its issues in its title', () => {
    const fixes = itemFixes([fixPass()])
    const it = asked()

    renderAt(
      withFixes(
        [fixPass()],
        <ul>
          <ItemRow item={it} launch={launch} resolution={itemResolution()} fix={rowFix(fixes, it.repo, it.number)} />
        </ul>,
      ),
    )

    const chip = within(screen.getByRole('listitem')).getByText('Fixed 1 of 3').closest('span[title]')
    expect(chip).not.toBeNull()
    expect(chip?.getAttribute('title')).toMatch(/^Fixed 1 of 3\n✓ Nil map write in `cache.Put`\n○ No test/)
  })

  it('leaves a card with no pass, or one whose agent listed nothing yet, without a chip', () => {
    const fixes = itemFixes([fixPass({ listed: false, fixed: 0, total: 0, items: [] })])

    expect(rowFix(fixes, 'acme-org/example-repo', 7)).toBe('')
    expect(rowFix(fixes, 'acme-org/example-repo', 8)).toBe('')

    renderAt(
      withFixes(
        [],
        <ul>
          <ItemRow item={asked()} launch={launch} resolution={itemResolution()} />
        </ul>,
      ),
    )

    expect(within(screen.getByRole('listitem')).queryByText(/Fixed|issues/)).not.toBeInTheDocument()
  })

  it('marks a compact card with the count alone', () => {
    const Clock = at()

    renderPlain(
      <Clock>
        <CardPrefsContext value={{ ...defaultCardPrefs, density: 'compact' }}>
          {withFixes(
            [fixPass()],
            <ul>
              <ItemRow item={asked()} launch={launch} resolution={itemResolution()} />
            </ul>,
          )}
        </CardPrefsContext>
      </Clock>,
    )

    const mark = screen.getByRole('img', { name: 'Fixed 1 of 3' })
    expect(mark).toHaveTextContent('1/3')
    expect(mark.getAttribute('title')).toContain('Rename the API')
  })
})

describe('an ended fix pass’s pill', () => {
  it('says what it fixed in place of Findings', () => {
    const session = agentSession({ state: 'ended', endedAt: '2026-06-15T11:59:00Z', canFocus: false })

    renderAt(
      withFixes(
        [fixPass()],
        <div className="grid">
          <LaunchControls
            variant="card"
            item={asked()}
            resolution={itemResolution()}
            {...launch}
            running={session}
            sessions={[session]}
          />
        </div>,
      ),
    )

    expect(screen.getByRole('button', { name: 'Fixed 1 of 3 · 1m' })).toBeInTheDocument()
  })

  it('says Findings for a session that is no fix pass’s', () => {
    const session = agentSession({ id: 'another', state: 'ended', endedAt: '2026-06-15T11:59:00Z', canFocus: false })

    renderAt(
      withFixes(
        [fixPass()],
        <div className="grid">
          <LaunchControls
            variant="card"
            item={asked()}
            resolution={itemResolution()}
            {...launch}
            running={session}
            sessions={[session]}
          />
        </div>,
      ),
    )

    expect(screen.getByRole('button', { name: 'Findings · 1m' })).toBeInTheDocument()
  })
})

describe('AgentVerdict of a fix pass', () => {
  it('shows the checklist, and puts it into the sheet without the marker', async () => {
    const onUse = vi.fn()
    const session = agentSession({ state: 'ended', lastMessage: 'start of the message' })

    renderAt(withFixes([fixPass()], <AgentVerdict sessions={[session]} agents={agents()} onUse={onUse} />))

    const verdict = screen.getByRole('region', { name: 'Agent verdict' })
    expect(within(verdict).getByText('Fixed 1 of 3')).toBeInTheDocument()
    expect(within(verdict).getByText('· pushed', { exact: false })).toBeInTheDocument()
    expect(within(verdict).getAllByRole('checkbox')).toHaveLength(3)
    expect(within(verdict).queryByText('start of the message')).not.toBeInTheDocument()

    await userEvent.click(within(verdict).getByRole('button', { name: 'Use as review comment' }))
    expect(onUse).toHaveBeenCalledExactlyOnceWith(fixPass().text)
  })

  it('shows the last message of a session that is no fix pass’s', () => {
    const session = agentSession({ id: 'another', state: 'ended', lastMessage: 'The change looks good.' })

    renderAt(withFixes([fixPass()], <AgentVerdict sessions={[session]} agents={agents()} onUse={vi.fn()} />))

    expect(screen.getByText('The change looks good.')).toBeInTheDocument()
    expect(screen.queryByText('Fixed 1 of 3')).not.toBeInTheDocument()
  })
})

import { render as renderPlain, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { CardPrefsContext, defaultCardPrefs } from '../../lib/cardPrefs'
import { itemFixes } from '../../lib/fixes'
import type { LaunchOptions } from '../../lib/launch'
import type { FixPass, InboxItem } from '../../platform'
import { at, renderAt } from '../../test/clock'
import {
  agents,
  agentSession,
  details,
  fixPass,
  item,
  itemResolution,
  profile,
  prompt,
  prompts,
  ratedFixPass,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import { ItemRow } from '../ItemRow'
import { LaunchControls } from '../LaunchControls'
import { AgentVerdict } from '../review/AgentVerdict'
import { FixesContext, rowFix, rowFixApproves } from './FixChip'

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

  it('says Approve on a card that asks for the user’s review once its pass recommends approving it', async () => {
    const it = asked()
    const onOpen = vi.fn()
    const done = itemFixes([ratedFixPass('approve')])
    const changes = itemFixes([ratedFixPass('request_changes')])

    expect(rowFixApproves(done, it.repo, it.number)).toBe(true)
    expect(rowFixApproves(changes, it.repo, it.number), 'a request for changes keeps Review').toBe(false)
    expect(rowFixApproves(done, it.repo, 8), 'another pull request').toBe(false)

    renderAt(
      withFixes(
        [ratedFixPass('approve')],
        <ul>
          <ItemRow
            item={it}
            launch={launch}
            resolution={itemResolution()}
            fix={rowFix(done, it.repo, it.number)}
            fixApproves={rowFixApproves(done, it.repo, it.number)}
            onOpen={onOpen}
          />
        </ul>,
      ),
    )

    // It opens the review sheet, which starts on that approval.
    await userEvent.click(within(screen.getByRole('listitem')).getByRole('button', { name: 'Approve' }))
    expect(onOpen).toHaveBeenCalledWith(it, 'inbox')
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

describe('AgentVerdict beside a fix pass', () => {
  it('leaves a fix pass’s session to the sheet’s banner and Fix tab', () => {
    const session = agentSession({ state: 'ended', lastMessage: 'start of the message' })

    renderAt(withFixes([fixPass()], <AgentVerdict sessions={[session]} agents={agents()} onUse={vi.fn()} />))

    expect(screen.queryByRole('region', { name: 'Agent verdict' })).not.toBeInTheDocument()
  })

  it('shows the last message of a session that is no fix pass’s', () => {
    const session = agentSession({ id: 'another', state: 'ended', lastMessage: 'The change looks good.' })

    renderAt(withFixes([fixPass()], <AgentVerdict sessions={[session]} agents={agents()} onUse={vi.fn()} />))

    expect(screen.getByText('The change looks good.')).toBeInTheDocument()
    expect(screen.queryByText('Fixed 1 of 3')).not.toBeInTheDocument()
  })
})

describe('the launch options’ Tell the author', () => {
  // withFix is the prompt library with the Review & fix starter in it.
  const withFix = [
    ...prompts(),
    prompt({ id: 9, name: 'Review a pull request and fix what it needs', nickname: 'Review & fix', fixPass: true }),
  ]

  // options renders the launch controls of it with the library holding Review & fix, opens the
  // launch options, and chooses Review & fix.
  async function options(it: InboxItem) {
    renderPlain(
      <LaunchControls item={it} resolution={itemResolution({ trusted: it.trusted })} {...launch} prompts={withFix} />,
    )

    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))

    const menu = within(await screen.findByRole('dialog', { name: 'Launch options' }))
    const select = menu.getByRole('combobox', { name: 'Prompt' })
    await userEvent.selectOptions(select, within(select).getByRole('option', { name: /^Review & fix$/ }))

    return menu
  }

  it('starts from the settings on a teammate’s pull request, and sends the user’s choice', async () => {
    const menu = await options(asked())
    const tell = menu.getByRole('checkbox', { name: /^Tell the author on GitHub/ })

    expect(tell).toBeChecked()
    expect(tell.closest('label')).toHaveTextContent('Settings')

    await userEvent.click(tell)
    await userEvent.click(menu.getByRole('button', { name: 'Open in Claude' }))

    expect(platform.launch).toHaveBeenCalledWith(expect.objectContaining({ promptId: 9, tellAuthor: false }))
  })

  it('waits on the override for an outside contributor’s, and starts unticked', async () => {
    const menu = await options(asked({ trusted: false, trust: 'outside' }))
    const tell = menu.getByRole('checkbox', { name: /^Tell the author on GitHub/ })

    expect(tell).toBeDisabled()
    expect(tell).not.toBeChecked()

    await userEvent.click(menu.getByRole('checkbox', { name: 'Use profile permissions for this item' }))

    expect(tell).toBeEnabled()
    expect(tell).not.toBeChecked()

    await userEvent.click(tell)
    await userEvent.click(menu.getByRole('button', { name: 'Open in Claude' }))

    expect(platform.launch).toHaveBeenCalledWith(
      expect.objectContaining({ fullAccessOverride: true, tellAuthor: true }),
    )
  })

  it('isn’t offered for the user’s own pull request, a bot’s, or a prompt that fixes nothing', async () => {
    const own = await options(asked({ authored: true }))
    expect(own.queryByRole('checkbox', { name: /^Tell the author on GitHub/ })).not.toBeInTheDocument()
  })

  it('isn’t offered for a bot’s pull request', async () => {
    const bot = await options(asked({ trust: 'bot', authorIsBot: true }))
    expect(bot.queryByRole('checkbox', { name: /^Tell the author on GitHub/ })).not.toBeInTheDocument()
  })

  it('isn’t offered for a prompt that fixes nothing', async () => {
    const menu = await options(asked())
    const select = menu.getByRole('combobox', { name: 'Prompt' })

    await userEvent.selectOptions(select, within(select).getByRole('option', { name: /^Quick look/ }))

    expect(menu.queryByRole('checkbox', { name: /^Tell the author on GitHub/ })).not.toBeInTheDocument()
  })
})

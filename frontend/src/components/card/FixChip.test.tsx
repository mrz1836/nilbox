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
} from '../../test/fixtures'
import { platform } from '../../test/platform'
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

describe('AgentVerdict telling the author of a fix pass', () => {
  const session = agentSession({ state: 'ended', lastMessage: 'start of the message' })
  const verdict = (pass: FixPass) => {
    renderAt(withFixes([pass], <AgentVerdict sessions={[session]} agents={agents()} onUse={vi.fn()} />))

    return within(screen.getByRole('region', { name: 'Agent verdict' }))
  }

  it('offers to tell the author, and asks the app to', async () => {
    const shown = verdict(fixPass())

    await userEvent.click(shown.getByRole('button', { name: 'Tell the author' }))

    expect(platform.tellFixAuthor).toHaveBeenCalledExactlyOnceWith(fixPass().sessionId)
  })

  it('says it told the author, and links the comment', async () => {
    const url = 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9'
    const shown = verdict(
      fixPass({ notice: { state: 'told', commentUrl: url, inBody: true, problem: '' }, canTell: false }),
    )

    expect(shown.getByText('Told the author · checklist in the description')).toBeInTheDocument()
    expect(shown.queryByRole('button', { name: 'Tell the author' })).not.toBeInTheDocument()

    await userEvent.click(shown.getByRole('button', { name: 'View comment ↗' }))

    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(url)
  })

  it('says why its last write failed, with Retry', async () => {
    const problem = 'Your account can’t edit the description of acme-org/example-repo#7.'
    const shown = verdict(fixPass({ notice: { state: '', commentUrl: '', inBody: false, problem } }))

    expect(shown.getByRole('alert')).toHaveTextContent(problem)

    await userEvent.click(shown.getByRole('button', { name: 'Retry' }))

    expect(platform.tellFixAuthor).toHaveBeenCalledOnce()
  })

  it('shows a click GitHub refused', async () => {
    platform.tellFixAuthor.mockRejectedValue(new Error('GitHub could not be reached.'))
    const shown = verdict(fixPass())

    await userEvent.click(shown.getByRole('button', { name: 'Tell the author' }))

    expect(await shown.findByRole('alert')).toHaveTextContent('GitHub could not be reached.')
    expect(shown.getByRole('button', { name: 'Retry' })).toBeEnabled()
  })

  it('says it writes no more once the author took the checklist out, and offers nothing', () => {
    const shown = verdict(
      fixPass({ notice: { state: 'stopped', commentUrl: '', inBody: false, problem: '' }, canTell: false }),
    )

    expect(shown.getByText(/no longer updated/)).toBeInTheDocument()
    expect(shown.queryByRole('button', { name: /Tell the author|Retry/ })).not.toBeInTheDocument()
  })

  it('says the author was told as the review starts, before any checklist', async () => {
    const url = 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9'
    const shown = verdict(
      fixPass({
        listed: false,
        items: [],
        fixed: 0,
        total: 0,
        forAuthor: 0,
        text: '',
        notice: { state: 'told', commentUrl: url, inBody: false, problem: '' },
        canTell: false,
      }),
    )

    expect(shown.getByText('Told the author')).toBeInTheDocument()
    expect(shown.getByText('start of the message')).toBeInTheDocument()
    expect(shown.queryAllByRole('checkbox')).toHaveLength(0)

    await userEvent.click(shown.getByRole('button', { name: 'View comment ↗' }))

    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(url)
  })

  it('offers to tell the author before any checklist, when the launch didn’t', async () => {
    const shown = verdict(fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0, text: '' }))

    await userEvent.click(shown.getByRole('button', { name: 'Tell the author' }))

    expect(platform.tellFixAuthor).toHaveBeenCalledExactlyOnceWith(fixPass().sessionId)
  })

  it('says nothing for a pass that may not tell, as on a bot’s pull request', () => {
    const shown = verdict(fixPass({ tell: 'never', canTell: false }))

    expect(shown.queryByText(/Told the author/)).not.toBeInTheDocument()
    expect(shown.queryByRole('button', { name: 'Tell the author' })).not.toBeInTheDocument()
  })
})

describe('the launch options’ Tell the author', () => {
  // withFix is the prompt library with the Fix starter in it.
  const withFix = [
    ...prompts(),
    prompt({ id: 9, name: 'Review and fix a pull request', nickname: 'Fix', fixPass: true }),
  ]

  // options renders the launch controls of it with the library holding Fix, opens the
  // launch options, and chooses Fix.
  async function options(it: InboxItem) {
    renderPlain(
      <LaunchControls item={it} resolution={itemResolution({ trusted: it.trusted })} {...launch} prompts={withFix} />,
    )

    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))

    const menu = within(await screen.findByRole('dialog', { name: 'Launch options' }))
    const select = menu.getByRole('combobox', { name: 'Prompt' })
    await userEvent.selectOptions(select, within(select).getByRole('option', { name: /^Fix$/ }))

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

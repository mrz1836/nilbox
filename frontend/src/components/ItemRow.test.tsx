import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { CardPrefsContext, defaultCardPrefs } from '../lib/cardPrefs'
import { HiddenLabelsContext, labelMatcher } from '../lib/labels'
import type { LaunchOptions } from '../lib/launch'
import type { TriageTab } from '../lib/triage'
import type { InboxItem, ItemDetails, Worktree } from '../platform'
import { deferred } from '../test/async'
import { renderAt } from '../test/clock'
import {
  agents,
  agentSession,
  autopilotMatch,
  details,
  fileCheck,
  issueInfo,
  item,
  itemResolution,
  leftToFinish,
  profile,
  project,
  prompts,
  situationChoices,
  worktree,
} from '../test/fixtures'
import { clipper, shownAway } from '../test/cardLit'
import { platform } from '../test/platform'
import { editActionsOf, triageActionsOf } from '../test/query'
import { followResizes } from '../test/stubs'
import { AutopilotRowsContext, type AutopilotRows } from './autopilot/AutopilotChip'
import { CardChips, ItemRow, TrustTag, WorktreeTag, type ItemRowProps } from './ItemRow'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

const launch: LaunchOptions = {
  agents: agents(),
  profiles: [profile()],
  prompts: prompts(),
  launchDefaults: [],
  onDefaultsSaved: () => Promise.resolve(),
  onManagePrompts: () => undefined,
  onSettingsSaved: () => undefined,
}

interface Setup extends Partial<ItemRowProps> {
  // rows are the rows' Autopilot, if Autopilot is on.
  rows?: AutopilotRows
}

// mountCard renders an item's card in a list, with its launch settings resolved for item
// 1, and returns the row.
function mountCard(it: InboxItem, { rows, ...props }: Setup = {}): HTMLElement {
  const card = (
    <ul>
      <ItemRow item={it} launch={launch} resolution={it.id === 1 ? itemResolution() : null} {...props} />
    </ul>
  )
  const wrapped: ReactNode =
    rows === undefined ? card : <AutopilotRowsContext value={rows}>{card}</AutopilotRowsContext>

  renderAt(<>{wrapped}</>)

  return screen.getByRole('listitem')
}

// asked is a pull request that asks for the user's review, its details read.
function asked(overrides: Partial<InboxItem> = {}): InboxItem {
  return item({ reviewRequest: 'you', details: details(), ...overrides })
}

// toggles are the card's two Show details buttons: the stretched toggle over the whole
// card, and the ⌄ among its triage.
function toggles(row: HTMLElement): { stretched: HTMLElement; chevron: HTMLElement } {
  const [stretched, chevron] = within(row).getAllByRole('button', { name: 'Show details' })

  if (stretched === undefined || chevron === undefined) {
    throw new Error('the card has no Show details buttons')
  }

  return { stretched, chevron }
}

// peek returns the queries scoped to the card's open peek.
function peek() {
  return within(screen.getByRole('region', { name: 'Details' }))
}

// layOut gives an element the place and width jsdom, which lays nothing out, lacks, and
// the whole width of what it holds when that is more than it shows.
function layOut(el: HTMLElement, left: number, width: number, whole = width) {
  Object.defineProperty(el, 'getBoundingClientRect', {
    configurable: true,
    value: () => ({ left, right: left + width, width, top: 0, bottom: 20, height: 20, x: left, y: 0 }),
  })
  Object.defineProperty(el, 'scrollWidth', { configurable: true, value: whole })
}

// body is the card's body: its two lines.
function body(row: HTMLElement): HTMLElement {
  const title = within(row).getAllByRole('button')[0]
  const line = title?.parentElement?.parentElement

  if (line === null || line === undefined) {
    throw new Error('the card has no body')
  }

  return line
}

describe('ItemRow', () => {
  it('names its item and its rule for the inbox to find, and marks it when highlighted', () => {
    const { rerender } = renderAt(
      <ul>
        <ItemRow item={item({ id: 42 })} launch={launch} />
      </ul>,
    )

    const row = screen.getByRole('listitem')
    expect(row).toHaveAttribute('data-item-id', '42')
    expect(row).toHaveAttribute('data-rule', 'loading')
    expect(row).not.toHaveAttribute('data-highlighted')

    rerender(
      <ul>
        <ItemRow item={item({ id: 42 })} launch={launch} highlighted />
      </ul>,
    )
    expect(row).toHaveAttribute('data-highlighted', 'true')
  })

  it('shows a review request on two lines: the title, then its story and byline', () => {
    const row = mountCard(asked())

    expect(row).toHaveAttribute('data-rule', 'review')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-accent')
    expect(body(row).children).toHaveLength(2)

    const [first, second] = body(row).children
    expect(within(first as HTMLElement).getByRole('button', { name: 'Add the widget cache' })).toHaveClass(
      'font-semibold',
    )
    expect(second).toHaveTextContent(/^Your review·acme-org\/example-repo #7 · octo-user · 3h$/)
    expect(screen.getByText('3h')).toHaveAttribute('dateTime', '2026-06-15T09:00:00Z')
    // Without a filter to add to, the repository, author, and labels are plain text.
    expect(screen.queryByRole('button', { name: /^Filter by/ })).not.toBeInTheDocument()

    // The author's initials, with the kind at the corner.
    expect(screen.getByText('OU')).toHaveAttribute('data-avatar', 'initials')
    expect(screen.getByRole('img', { name: 'Pull request' })).toHaveClass('text-success')

    // The state column, then the human's move beside the agent's.
    expect(screen.getByText(/^Checks: 12 passed, 3 skipped\. Reviews:/)).toHaveClass('sr-only')
    expect(screen.getByText('Size M: 120 lines added and 30 removed across 6 files in 3 commits')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Review' })).toHaveAttribute('data-verb', 'review')
    expect(screen.getByRole('button', { name: 'Open in Claude' })).toBeInTheDocument()
  })

  it('makes the title the row’s first button, which opens GitHub without a sheet', async () => {
    const row = mountCard(asked())

    const first = within(row).getAllByRole('button')[0]
    expect(first).toHaveAccessibleName('Add the widget cache')
    expect(first).toHaveAttribute('title', 'Add the widget cache')

    await userEvent.click(screen.getByRole('button', { name: 'Add the widget cache' }))

    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')
  })

  it('prefixes a draft’s title and mutes its kind', () => {
    const row = mountCard(item({ isDraft: true, authored: true, details: details() }))

    expect(within(body(row).firstElementChild as HTMLElement).getByText('Draft')).toHaveClass('text-muted')
    expect(screen.getByRole('img', { name: 'Draft pull request' })).toHaveClass('text-muted')
    expect(screen.getByRole('listitem')).toHaveAttribute('data-rule', 'my_draft')
  })

  it('shows an issue’s state in the state column, with Read as its move', () => {
    mountCard(
      item({
        kind: 'issue',
        assigned: true,
        details: details({ projects: [project()], subIssues: { total: 8, completed: 6 } }),
      }),
    )

    expect(screen.getByRole('listitem')).toHaveAttribute('data-rule', 'issue')
    expect(screen.getByRole('img', { name: 'Issue' })).toBeInTheDocument()
    expect(screen.getByText('Sub-issues: 6 of 8 sub-issues done (75%)')).toBeInTheDocument()
    expect(screen.queryByText(/^Checks:/)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Read' })).toBeInTheDocument()
  })

  it('names the agent’s session or the resolved launch in its story', () => {
    mountCard(asked(), { sessions: [agentSession({ agent: 'codex' })] })

    expect(screen.getByRole('listitem')).toHaveAttribute('data-rule', 'session_needs_you')
    expect(screen.getByText('Codex needs approval')).toBeInTheDocument()
    expect(screen.getByRole('listitem').querySelector('[data-edge]')).toHaveClass('bg-warning')
  })

  it.each([
    [
      'the user’s pull request whose checks fail',
      item({ authored: true, details: details({ checks: { ...details().checks, passed: 10, failed: 2 } }) }),
      'checks_failing',
      'Open',
      'Fix checks',
    ],
    [
      'a pull request pushed to since the user’s review',
      asked({ details: details({ pushedSinceReview: true }) }),
      'rereview',
      'Re-review',
      'Re-review',
    ],
    ['a teammate’s review request', asked(), 'review', 'Review', 'Review & fix'],
    ['an outside contributor’s review request', asked({ trust: 'outside' }), 'review', 'Review', 'Claude'],
    [
      'a trusted bot’s review request',
      asked({ trust: 'bot', author: 'dependabot[bot]', authorIsBot: true }),
      'review',
      'Review',
      'Claude',
    ],
  ])('names the agent’s button for %s', (_, card, rule, primary, label) => {
    mountCard(card, {
      resolution: itemResolution({
        situations: situationChoices({
          checks_failing: { id: 3, nickname: 'Fix checks', inheritedId: 3 },
          review_requested: { id: 7, nickname: 'Review & fix', inheritedId: 7 },
          rereview: { id: 6, nickname: 'Re-review', inheritedId: 6 },
        }),
      }),
    })

    expect(screen.getByRole('listitem')).toHaveAttribute('data-rule', rule)
    expect(screen.getByRole('button', { name: primary })).toHaveAttribute('data-verb')
    expect(
      screen.getByRole('button', { name: label === 'Claude' ? 'Open in Claude' : `Open in Claude: ${label}` }),
    ).toHaveTextContent(new RegExp(`^${label}$`))
    expect(platform.resolveLaunch).not.toHaveBeenCalled()
  })
})

describe('ItemRow waiting on the author', () => {
  // theirs is someone else's pull request assigned to the user, who requested changes on
  // it; it conflicts with its base and fails its checks.
  function theirs(d: Partial<ItemDetails> = {}): InboxItem {
    return item({
      assigned: true,
      author: 'contributor-a',
      details: details({
        viewerVerdict: 'changes',
        mergeable: 'CONFLICTING',
        checks: { ...details().checks, passed: 10, failed: 2 },
        reviews: { decision: 'CHANGES_REQUESTED', reviewers: 1, reviewed: 1, approvals: 0, changesRequested: 1 },
        ...d,
      }),
    })
  }

  // resolution resolves every situation to its own prompt, so the agent's button names
  // the one the card asks for, if any.
  const resolution = itemResolution({
    situations: situationChoices({
      conflicts: { id: 2, nickname: 'Resolve conflicts', inheritedId: 2 },
      checks_failing: { id: 3, nickname: 'Fix checks', inheritedId: 3 },
      changes_requested: { id: 4, nickname: 'Address review', inheritedId: 4 },
      rereview: { id: 6, nickname: 'Re-review', inheritedId: 6 },
    }),
  })

  it('says a pull request waits on its author until the author pushes, with no prompt for the agent', () => {
    const row = mountCard(theirs(), { resolution })

    expect(row).toHaveAttribute('data-rule', 'awaiting_author')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-muted/30')
    expect(body(row).lastElementChild).toHaveTextContent(
      /^Waiting on the author · you requested changes, conflicts with its base·acme-org\/example-repo #7 · contributor-a · assigned · 3h$/,
    )
    expect(screen.getByRole('button', { name: 'Open' })).toHaveClass('border-border', 'text-text')
    expect(screen.getByRole('button', { name: 'Open in Claude' })).toHaveTextContent(/^Claude$/)
    expect(screen.queryByText(/Resolve conflicts|Address review|Fix checks/)).not.toBeInTheDocument()
  })

  it('offers to nudge the author once they have been quiet a day, where the card can', async () => {
    const edits = editActionsOf({ onNudge: vi.fn() })
    const quiet = { ...theirs(), updatedAt: '2026-06-13T12:00:00Z' }
    const row = mountCard(quiet, { resolution, edits })

    expect(row).toHaveAttribute('data-rule', 'awaiting_author')
    expect(row.querySelector('[data-edge]'), 'still waiting on the author').toHaveClass('bg-muted/30')
    expect(body(row).lastElementChild).toHaveTextContent(
      /^Waiting on the author · you requested changes, quiet for 2d, conflicts with its base·/,
    )
    const nudge = screen.getByRole('button', { name: 'Nudge' })
    expect(nudge).toHaveAttribute('data-verb', 'nudge')
    expect(nudge, 'the user’s move').toHaveClass('border-accent/45', 'text-accent')
    expect(screen.queryByRole('button', { name: 'Open' })).not.toBeInTheDocument()

    await userEvent.click(nudge)

    expect(edits.onNudge).toHaveBeenCalledExactlyOnceWith(quiet)
  })

  it('says when the user nudged the author, and waits again from then', () => {
    const edits = editActionsOf({ onNudge: vi.fn() })
    const row = mountCard(
      { ...theirs(), updatedAt: '2026-06-10T12:00:00Z', nudgedAt: '2026-06-15T09:00:00Z' },
      {
        resolution,
        edits,
      },
    )

    expect(body(row).lastElementChild).toHaveTextContent(
      /^Waiting on the author · you nudged them 3h ago, conflicts with its base·/,
    )
    expect(screen.getByRole('button', { name: 'Open' })).toHaveClass('border-border', 'text-text')
    expect(screen.queryByRole('button', { name: 'Nudge' })).not.toBeInTheDocument()
  })

  it('offers no nudge where the card can’t post one', () => {
    mountCard({ ...theirs(), updatedAt: '2026-06-01T12:00:00Z' }, { resolution })

    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Nudge' })).not.toBeInTheDocument()
  })

  it('offers no nudge while Offer a nudge after is Off', () => {
    renderAt(
      <CardPrefsContext value={{ ...defaultCardPrefs, nudgeAfterHours: 0 }}>
        <ul>
          <ItemRow
            item={{ ...theirs(), updatedAt: '2026-06-01T12:00:00Z' }}
            launch={launch}
            edits={editActionsOf({ onNudge: vi.fn() })}
          />
        </ul>
      </CardPrefsContext>,
    )

    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Nudge' })).not.toBeInTheDocument()
  })

  it('asks for a re-review once the author pushed', () => {
    const row = mountCard(theirs({ pushedSinceReview: true }), { resolution })

    expect(row).toHaveAttribute('data-rule', 'rereview')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-accent')
    expect(body(row).lastElementChild).toHaveTextContent(
      /^Re-review · conflicts with its base·acme-org\/example-repo #7 · contributor-a · assigned · 3h$/,
    )
    expect(screen.getByRole('button', { name: 'Re-review' })).toHaveAttribute('data-verb', 'rereview')
    expect(screen.getByRole('button', { name: 'Open in Claude: Re-review' })).toBeInTheDocument()
  })
})

describe('ItemRow approved by you', () => {
  // approved is someone else's pull request assigned to the user, who approved it.
  function approved(checks: Partial<ItemDetails['checks']>): InboxItem {
    return item({
      assigned: true,
      author: 'contributor-a',
      details: details({
        viewerVerdict: 'approved',
        checks: { ...details().checks, passed: 13, skipped: 0, ...checks },
      }),
    })
  }

  it('asks to approve a held workflow run, opening the pull request rather than reviewing it', () => {
    const row = mountCard(approved({ state: '', awaiting: 1 }))

    expect(row).toHaveAttribute('data-rule', 'runs_held')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-warning')
    expect(body(row).lastElementChild).toHaveTextContent(
      /^1 run awaits your approval · you approved·acme-org\/example-repo #7 · contributor-a · assigned · 3h$/,
    )
    expect(screen.getByRole('button', { name: 'Open' })).toHaveAttribute('data-verb', 'open')
    expect(screen.queryByRole('button', { name: 'Review' })).not.toBeInTheDocument()
  })

  it('says the user approved it while it isn’t ready to merge, with a quiet Open', () => {
    const row = mountCard(approved({ state: 'PENDING', pending: 1 }))

    expect(row).toHaveAttribute('data-rule', 'approved_by_you')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-muted/30')
    expect(body(row).lastElementChild).toHaveTextContent(
      /^Approved by you · 1 check still running·acme-org\/example-repo #7 · contributor-a · assigned · 3h$/,
    )
    expect(screen.getByRole('button', { name: 'Open' })).toHaveClass('border-border', 'text-text')
    expect(screen.queryByRole('button', { name: 'Review' })).not.toBeInTheDocument()
  })

  it('offers the merge once it is ready', () => {
    const row = mountCard(approved({}))

    expect(row).toHaveAttribute('data-rule', 'ready')
    expect(screen.getByRole('button', { name: 'Merge' })).toHaveAttribute('data-verb', 'merge')
  })
})

describe('ItemRow labels', () => {
  it('shows two labels after the title, colored, and folds the rest into a count', () => {
    const labels = ['one', 'two', 'three', 'four'].map((name) => ({ name, color: '#d73a4a' }))
    mountCard(asked({ details: details({ labels: [...labels, { name: 'plain', color: '' }] }) }))

    expect(screen.getByText('one')).toBeInTheDocument()
    expect(screen.getByText('two').previousElementSibling).toHaveStyle({ backgroundColor: '#d73a4a' })
    expect(screen.queryByText('three')).not.toBeInTheDocument()
    expect(screen.getByTitle('three, four, plain')).toHaveTextContent('+3')
    expect(screen.getByText('more: three, four, plain')).toHaveClass('sr-only')
    // A narrow list leaves the labels out, and the title gives way to them, so none is
    // ever cut off.
    expect(screen.getByText('Labels:').parentElement).toHaveClass('@max-4xl:hidden', 'shrink-0')
  })

  it('folds a label that would not show whole into the count, beside a long title', () => {
    const resizes = followResizes()

    const labels = [
      { name: 'bug-P3', color: '#d73a4a' },
      { name: 'enhancement', color: '#a2eeef' },
      { name: 'docs', color: '' },
    ]
    const row = mountCard(asked({ title: 'A title far too long for its line', details: details({ labels }) }))
    const strip = screen.getByText('Labels:').parentElement as HTMLElement
    const [first, second] = strip.querySelectorAll('[data-label-chip]')

    // A 600px line whose title, 900px whole, is cut short beside the labels at 408px:
    // a third of the line is room for the first label and "+2", not the second.
    layOut(strip.parentElement as HTMLElement, 0, 600)
    layOut(row.querySelector('[data-card-title]') as HTMLElement, 20, 380, 900)
    layOut(strip, 408, 232)
    layOut(first as HTMLElement, 408, 60)
    layOut(second as HTMLElement, 472, 150)
    layOut(strip.querySelector('[data-label-count]') as HTMLElement, 626, 14)
    resizes.resize()

    expect(first).not.toHaveAttribute('inert')
    expect(second, 'laid out unseen, to be measured').toHaveAttribute('inert')
    expect(second).toHaveClass('invisible', 'absolute')
    expect(screen.getByTitle('enhancement, docs')).toHaveTextContent('+2')
    expect(screen.getByText('more: enhancement, docs')).toHaveClass('sr-only')
  })

  it('leaves out the labels the user hid before taking the first two', () => {
    const labels = ['size/XL', 'one', 'wontfix', 'two', 'three'].map((name) => ({ name, color: '#d73a4a' }))
    renderAt(
      <HiddenLabelsContext value={labelMatcher(['size/*', 'wontfix'])}>
        <ul>
          <ItemRow item={asked({ details: details({ labels }) })} launch={null} />
        </ul>
      </HiddenLabelsContext>,
    )

    expect(screen.queryByText('size/XL')).not.toBeInTheDocument()
    expect(screen.getByText('two'), 'a hidden label takes no place').toBeInTheDocument()
    expect(screen.getByTitle('three')).toHaveTextContent('+1')
  })

  it('shows no labels when every one is hidden, or there are none', () => {
    renderAt(
      <HiddenLabelsContext value={labelMatcher(['size/*'])}>
        <ul>
          <ItemRow item={asked({ details: details({ labels: [{ name: 'size/M', color: '' }] }) })} launch={null} />
          <ItemRow item={asked({ id: 2, details: details({ labels: [] }) })} launch={null} />
        </ul>
      </HiddenLabelsContext>,
    )

    expect(screen.queryByText('Labels:')).not.toBeInTheDocument()
  })

  it('filters by a label, the repository, and the author when clicked', async () => {
    const onFilterBy = vi.fn()
    mountCard(asked(), { onFilterBy })

    await userEvent.click(screen.getByRole('button', { name: 'Filter by label enhancement' }))
    await userEvent.click(screen.getByRole('button', { name: 'Filter by repository acme-org/example-repo' }))
    await userEvent.click(screen.getByRole('button', { name: 'Filter by author octo-user' }))

    expect(onFilterBy.mock.calls).toEqual([
      ['label', 'enhancement'],
      ['repo', 'acme-org/example-repo'],
      ['author', 'octo-user'],
    ])
  })
})

describe('ItemRow byline', () => {
  it('says “you” for the user’s own item, and why it is theirs', () => {
    mountCard(item({ authored: true, assigned: true, details: details() }))

    const you = screen.getByTitle('octo-user (you)')
    expect(you).toHaveTextContent('you')
    expect(body(screen.getByRole('listitem')).lastElementChild).toHaveTextContent(
      /acme-org\/example-repo #7 · you · assigned · 3h/,
    )
  })

  it('names the teams a review is asked of', () => {
    mountCard(asked({ reviewRequest: 'team', reviewTeams: ['platform', 'security'] }))

    expect(body(screen.getByRole('listitem')).lastElementChild).toHaveTextContent(
      /octo-user · via @platform, @security · 3h/,
    )
  })

  it('says a team before GitHub names it', () => {
    mountCard(asked({ reviewRequest: 'team', reviewTeams: [] }))

    expect(body(screen.getByRole('listitem')).lastElementChild).toHaveTextContent(/octo-user · via a team · 3h/)
  })

  it('dims the org, which a narrow list leaves out', () => {
    mountCard(asked())

    expect(screen.getByText('acme-org/')).toHaveClass('opacity-60', '@max-xl:hidden')
  })

  // A button is one box to its line, which the line's ellipsis never cuts, only hides
  // whole, leaving a gap as wide as its text. So the repository and the author are plain
  // text the byline's ellipsis cuts like the rest of it, under buttons laid over them.
  it('keeps the repository and the author text its ellipsis can cut, under their buttons', async () => {
    const onFilterBy = vi.fn()
    mountCard(asked(), { onFilterBy })

    const byline = screen.getByRole('listitem').querySelector('[data-guide="byline"]')
    expect(byline).toHaveClass('min-w-0', 'truncate')

    const filters = [
      ['repository acme-org/example-repo', 'acme-org/example-repo'],
      ['author octo-user', 'octo-user'],
    ] as const
    for (const [name, text] of filters) {
      const button = screen.getByRole('button', { name: `Filter by ${name}` })
      const under = button.closest('[data-filter-text]')

      expect(button).toBeEmptyDOMElement()
      expect(button).toHaveClass('absolute', 'inset-0')
      expect(under).toHaveClass('relative')
      expect(under?.textContent).toBe(text)
      expect(under?.parentElement).toBe(byline)
    }

    await userEvent.click(screen.getByRole('button', { name: 'Filter by repository acme-org/example-repo' }))
    expect(onFilterBy).toHaveBeenCalledExactlyOnceWith('repo', 'acme-org/example-repo')
  })
})

describe('ItemRow chips', () => {
  it('shows one risk chip for an outside contributor’s sensitive files, which opens them', async () => {
    const onFilesSettings = vi.fn()
    mountCard(asked({ trusted: false, trust: 'outside', files: fileCheck() }), { onFilesSettings })

    const chip = screen.getByRole('button', { name: 'Outside · Agent config · Workflows' })
    await userEvent.click(chip)
    await userEvent.click(screen.getByRole('button', { name: 'What counts as sensitive' }))

    expect(onFilesSettings).toHaveBeenCalledOnce()
  })

  it('opens the risk chip’s panel whole, over the triage, which its second line doesn’t clip', async () => {
    const row = mountCard(asked({ trusted: false, trust: 'outside', files: fileCheck() }), {
      triage: triageActionsOf(),
      edits: editActionsOf(),
    })
    const chip = screen.getByRole('button', { name: 'Outside · Agent config · Workflows' })

    // Closed, the second line clips at the card's edge.
    expect(clipper(chip, row)).not.toBeNull()

    await userEvent.click(chip)

    const panel = screen.getByRole('dialog', { name: 'Sensitive files' })
    expect(clipper(panel, row)).toBeNull()
    expect(within(panel).getByRole('button', { name: 'Check now' })).toBeEnabled()
    // The chips rise over the triage (z-20) while the panel is open, and the panel itself
    // leaves the card rendered in full (index.css).
    expect(panel.closest('[class~="has-[[aria-expanded=true]]:z-30"]')).toHaveClass('relative', 'z-10')
    expect(row.querySelector('[data-triage]')).toHaveClass('z-20')
    expect(row.matches(':has([aria-expanded="true"])')).toBe(true)
  })

  it('gives an item whose files weren’t checked a chip with no panel to open', () => {
    mountCard(asked({ trusted: false, trust: 'outside', files: null }))

    const words = screen.getByText('Outside contributor')
    expect(words.closest('button')).toBeNull()
    expect(screen.queryByRole('button', { name: /^Outside/ })).not.toBeInTheDocument()
  })

  it('gives a trusted bot its square and no chip', () => {
    mountCard(asked({ author: 'dependabot', trust: 'bot', trusted: true, authorIsBot: true }))

    expect(screen.getByRole('listitem').querySelector('[data-avatar="bot"]')).toHaveClass('rounded-lg')
    expect(screen.queryByText(/Outside|Untrusted/)).not.toBeInTheDocument()
  })

  it('marks a worktree with changes or in use, and nothing else', () => {
    const shown = (wt: Worktree) => {
      const { unmount } = renderAt(
        <ul>
          <ItemRow item={asked()} launch={null} worktree={wt} />
        </ul>,
      )
      const chip = screen.queryByTitle('~/projects/example-repo/.claude/worktrees/pr-7')
      const words = chip?.textContent ?? null
      unmount()

      return words
    }

    expect(shown(worktree({ dirty: true, dirtyCount: 2 }))).toBe('2 changes')
    expect(
      shown(
        worktree({
          inUse: [{ pid: 4242, command: 'claude', agent: '', by: '', args: '', detached: false, canStop: false }],
        }),
      ),
    ).toBe('in use')
    expect(shown(worktree({ agent: 'codex', lastLaunchedAt: '2026-06-15T09:00:00Z' }))).toBeNull()
  })

  it('marks a pull request on a security advisory’s private fork, ahead of its risk', () => {
    const advisory = { advisory: 'GHSA-2c3f-4g5h-6j7m', advisoryRepo: 'acme-org/example-repo' }
    mountCard(asked({ ...advisory, trust: 'outside', trusted: false }))

    const chip = screen.getByTitle(/^Fixes GHSA-2c3f-4g5h-6j7m, a security advisory of acme-org\/example-repo/)
    expect(chip).toHaveTextContent('Private advisory')
    expect(chip).toHaveClass('text-info')
    expect(screen.getByText('Private advisory')).toHaveClass('@max-3xl:sr-only')
    expect(
      chip.compareDocumentPosition(screen.getByText('Outside contributor')) & Node.DOCUMENT_POSITION_FOLLOWING,
      'before the risk chip',
    ).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('marks no other pull request as a private advisory', () => {
    mountCard(asked())

    expect(screen.queryByText('Private advisory')).not.toBeInTheDocument()
  })

  it('marks a pull request a listed auto-merge bot approved, first among the chips, naming the bot', () => {
    const rows: AutopilotRows = { names: new Map(), chips: new Map([[1, autopilotMatch()]]) }
    const { unmount } = renderAt(
      <AutopilotRowsContext value={rows}>
        <ul>
          <ItemRow
            item={asked({ details: details({ mergeBot: 'acme-org-automerge' }) })}
            launch={null}
            worktree={worktree({ dirty: true, dirtyCount: 2 })}
          />
        </ul>
      </AutopilotRowsContext>,
    )

    const chip = screen.getByTitle('acme-org-automerge approved this pull request and merges it once its checks pass')
    expect(chip).toHaveTextContent('Auto-merge')
    expect(chip).toHaveClass('text-success')
    expect(screen.getByText('Auto-merge')).toHaveClass('@max-3xl:sr-only')
    const routine = screen.getByRole('button', { name: /^Autopilot: Snoozed/ })
    expect(chip.compareDocumentPosition(routine) & Node.DOCUMENT_POSITION_FOLLOWING, 'before the routine’s chip').toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )
    expect(screen.queryByText('2 changes'), 'the third chip folds').not.toBeInTheDocument()
    expect(screen.getByTitle('~/projects/example-repo/.claude/worktrees/pr-7')).toHaveTextContent('+1')
    unmount()

    mountCard(asked())

    expect(screen.queryByText('Auto-merge')).not.toBeInTheDocument()
    expect(screen.queryByTitle(/merges it once its checks pass/)).not.toBeInTheDocument()
  })

  it('shows a routine’s chip, except when the story already is the routine’s', () => {
    const rows: AutopilotRows = { names: new Map(), chips: new Map([[1, autopilotMatch()]]) }
    const { unmount } = renderAt(
      <AutopilotRowsContext value={rows}>
        <ul>
          <ItemRow item={asked()} launch={null} />
        </ul>
      </AutopilotRowsContext>,
    )

    expect(screen.getByRole('button', { name: /^Autopilot: Snoozed/ })).toBeInTheDocument()
    unmount()

    renderAt(
      <AutopilotRowsContext value={rows}>
        <ul>
          <ItemRow item={asked()} launch={null} autopilot="needs:Heal bot PRs" />
          <ItemRow item={asked({ id: 2 })} launch={null} autopilot="working:Fix checks" />
        </ul>
      </AutopilotRowsContext>,
    )

    expect(screen.getByText('Heal bot PRs wants your OK')).toBeInTheDocument()
    expect(screen.getByText('Fix checks is working')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Autopilot:/ })).not.toBeInTheDocument()
  })

  it('folds the chips past the second into a count that names them', () => {
    renderAt(
      <CardChips
        chips={[
          { key: 'a', words: 'First', node: <span>First</span> },
          { key: 'b', words: 'Second', node: <span>Second</span> },
          { key: 'c', words: 'Third', node: <span>Third</span> },
        ]}
      />,
    )

    expect(screen.getByText('Second')).toBeInTheDocument()
    expect(screen.queryByText('Third')).not.toBeInTheDocument()
    expect(screen.getByTitle('Third')).toHaveTextContent('+1')
  })
})

describe('ItemRow pin', () => {
  it('marks a pinned card before its title', () => {
    mountCard(asked({ pinnedAt: '2026-06-15T11:00:00Z' }), { triage: triageActionsOf() })

    expect(screen.getByRole('img', { name: 'Pinned by you' })).toBeInTheDocument()
  })

  it('names the rule that pins it, which the card doesn’t unpin', () => {
    mountCard(asked({ repoRule: 'pinned' }), {
      triage: triageActionsOf({ repoRules: { pinned: ['acme-org'], muted: [] } }),
    })

    const mark = screen.getByRole('img', { name: 'Pinned with acme-org' })
    expect(mark).toHaveAttribute('title', expect.stringContaining('Settings → Repositories'))
    expect(screen.queryByRole('button', { name: 'Unpin' })).not.toBeInTheDocument()
  })

  it('names its repository while the rules are unknown, and the routine that pinned it', () => {
    const rows: AutopilotRows = { names: new Map([[4, 'Pin outside PRs']]), chips: new Map() }
    renderAt(
      <AutopilotRowsContext value={rows}>
        <ul>
          <ItemRow item={asked({ repoRule: 'pinned' })} launch={null} />
          <ItemRow item={asked({ id: 2, pinnedAt: '2026-06-15T11:00:00Z', pinnedBy: 4 })} launch={null} />
        </ul>
      </AutopilotRowsContext>,
    )

    expect(screen.getByRole('img', { name: 'Pinned with acme-org/example-repo' })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Pinned by the routine Pin outside PRs' })).toBeInTheDocument()
  })
})

describe('ItemRow tabs', () => {
  // inTab renders an item's card in a tab, with the row's triage.
  function inTab(it: InboxItem, tab: TriageTab) {
    const triage = triageActionsOf({ repoRules: { pinned: [], muted: ['acme-org'] } })
    mountCard(it, { tab, triage })

    return triage
  }

  it('says when a snoozed item comes back, and brings it back', async () => {
    const it = item({ snoozedUntil: '2026-06-18T09:00:00Z', details: details() })
    const triage = inTab(it, 'snoozed')

    expect(screen.getByTitle(/^Snoozed until/)).toHaveTextContent(/^Back /)
    const unsnooze = screen.getByRole('button', { name: 'Unsnooze' })
    expect(unsnooze).toHaveClass('border-border', 'text-text')

    await userEvent.click(unsnooze)
    expect(triage.onRestore).toHaveBeenCalledWith(it)
  })

  it('says where a snoozed item stands after when it comes back, muted', () => {
    const row = mountCard(
      item({
        assigned: true,
        author: 'contributor-a',
        snoozedUntil: '2026-06-16T18:45:00Z',
        details: details({ viewerVerdict: 'changes', mergeable: 'CONFLICTING' }),
      }),
      { tab: 'snoozed', triage: triageActionsOf() },
    )

    expect(row).toHaveAttribute('data-rule', 'snoozed')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-transparent')
    const line = body(row).lastElementChild
    expect(line).toHaveTextContent(
      /^Back tomorrow, .+·Waiting on the author·acme-org\/example-repo #7 · contributor-a · assigned · 3h$/,
    )
    const state = line?.querySelector('[data-story-state]')
    expect(state?.previousElementSibling).toHaveAttribute('title', expect.stringMatching(/^Snoozed until/))
    expect(state).toHaveClass('text-muted')
    expect(screen.getByRole('button', { name: 'Unsnooze' })).toHaveClass('border-border', 'text-text')
  })

  it('says where a dismissed item stands after when it was dismissed', () => {
    const row = mountCard(
      item({
        authored: true,
        dismissedAt: '2026-06-15T10:00:00Z',
        details: details({ checks: { ...details().checks, passed: 10, failed: 2 } }),
      }),
      { tab: 'dismissed', triage: triageActionsOf() },
    )

    expect(row).toHaveAttribute('data-rule', 'dismissed')
    expect(body(row).lastElementChild).toHaveTextContent(/^Dismissed 2h ago·2 of 12 checks failing·/)
  })

  it('says when a dismissed item was dismissed, and restores it', async () => {
    const it = item({ dismissedAt: '2026-06-15T10:00:00Z' })
    const triage = inTab(it, 'dismissed')

    expect(screen.getByTitle(/^Dismissed /)).toHaveTextContent('Dismissed 2h ago')

    await userEvent.click(screen.getByRole('button', { name: 'Restore' }))
    expect(triage.onRestore).toHaveBeenCalledWith(it)
  })

  it('says what mutes a muted item, and unmutes it', async () => {
    const triage = inTab(item({ repoRule: 'muted', details: details() }), 'muted')

    expect(screen.getByText('Muted with acme-org')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Unmute acme-org' }))
    expect(triage.onRepoRule).toHaveBeenCalledWith('acme-org', '')
  })

  it('names the repository that mutes it while the row has no triage', () => {
    mountCard(item({ repoRule: 'muted' }), { tab: 'muted' })

    expect(screen.getByText('Muted with acme-org/example-repo')).toBeInTheDocument()
  })

  it('says an item is back from a snooze for a day, then no longer', () => {
    mountCard(item({ id: 2, snoozedUntil: '2026-06-15T11:00:00Z', details: details() }))
    expect(screen.getByText(/· back from snooze$/)).toBeInTheDocument()
    expect(screen.getByRole('listitem').querySelector('[data-icon="clock"]')).not.toBeNull()
  })

  it('stops saying so a day after it came back', () => {
    mountCard(item({ id: 2, snoozedUntil: '2026-06-13T12:00:00Z', details: details() }))
    expect(screen.queryByText(/back from snooze/)).not.toBeInTheDocument()
  })
})

describe('ItemRow agent', () => {
  it('has no agent slot until the launch options load, but its own move', () => {
    renderAt(
      <ul>
        <ItemRow item={asked()} launch={null} />
      </ul>,
    )

    expect(screen.queryByRole('button', { name: 'Open in Claude' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Review' })).toBeInTheDocument()
  })

  it('names the item’s resolved prompt and profile on its launch options', () => {
    mountCard(asked())

    expect(screen.getByRole('button', { name: 'Launch options: Review · default' })).toBeInTheDocument()
  })

  it('draws the focus ring of each half of its launch inside that half, within the control’s border', () => {
    mountCard(asked())

    const launch = screen.getByRole('button', { name: 'Open in Claude' })
    const options = screen.getByRole('button', { name: 'Launch options: Review · default' })
    expect(launch.parentElement).toBe(options.parentElement)
    expect(launch).toHaveClass('rounded-l-lg', 'border', 'focus-visible:-outline-offset-2')
    expect(options).toHaveClass('rounded-r-lg', 'border', 'border-l-0', 'focus-visible:-outline-offset-2')
  })

  it('keeps a done session’s pill on one line beside Review, its age cut first, the ▾ attached at the slot’s end', () => {
    const idle = agentSession({ state: 'idle', detail: '', stateAt: '2026-06-15T12:00:00Z' })
    const row = mountCard(asked(), { sessions: [idle] })

    expect(within(row).getByRole('button', { name: 'Review' })).toBeInTheDocument()
    const pill = within(row).getByRole('button', { name: 'Claude’s done · just now' })

    // One line that truncates at its end: nowrap, clipped, with an ellipsis, the age last.
    const words = pill.querySelector('[data-pill-label]') as HTMLElement
    expect(words).toHaveTextContent(/^Claude’s done · just now$/)
    expect(words).toHaveClass('min-w-0', 'truncate')
    expect(words.lastElementChild).toHaveTextContent('· just now')
    // The pill narrows within its border; its dot and the ▾ keep their width.
    expect(pill).toHaveClass('min-w-0', 'border')
    expect(pill.querySelector('span[aria-hidden="true"]')).toHaveClass('shrink-0')

    const options = within(row).getByRole('button', { name: /^Launch options/ })
    expect(options).toHaveClass('shrink-0', 'rounded-r-lg', 'border-l-0')
    expect(options.parentElement).toBe(pill.parentElement)
    expect(options.parentElement?.lastElementChild).toBe(options)
    expect(options.closest('[data-agent-slot]')).toHaveClass('justify-end')
  })

  it('starts every card’s primary, and ends every card’s ▾, at the same place', () => {
    const failed = agentSession({ state: 'failed', stateAt: '2026-06-15T11:00:00Z', detail: '' })
    const ended = agentSession({ state: 'ended', endedAt: '2026-06-15T11:59:00Z', canFocus: false })
    renderAt(
      <ul>
        <ItemRow item={asked()} launch={launch} resolution={itemResolution()} />
        <ItemRow item={asked({ id: 2 })} launch={launch} resolution={itemResolution()} sessions={[ended]} />
        <ItemRow item={asked({ id: 3 })} launch={launch} resolution={itemResolution()} sessions={[agentSession()]} />
        <ItemRow item={asked({ id: 4 })} launch={launch} resolution={itemResolution()} sessions={[failed]} />
        <ItemRow
          item={asked({ id: 5, snoozedUntil: '2026-06-20T12:00:00Z' })}
          launch={launch}
          resolution={itemResolution()}
          tab="snoozed"
          triage={triageActionsOf()}
        />
      </ul>,
    )

    const primaries = ['Review', 'Review', 'Show terminal', 'What happened', 'Unsnooze'] as const
    const rows = screen.getAllByRole('listitem')
    expect(rows).toHaveLength(primaries.length)

    rows.forEach((row, i) => {
      const name = primaries[i] ?? ''
      // The primary's slot is the first of the column's two, as wide as the longest
      // primary, the primary at its start.
      expect(row).toHaveClass('[--card-primary:5.625rem]', '@max-3xl:[--card-primary:auto]')
      const primary = within(row).getByRole('button', { name })
      const slot = primary.closest('[data-primary-slot]') as HTMLElement
      expect(slot).toHaveClass('justify-start')
      expect(slot.parentElement).toHaveClass('grid-cols-[minmax(var(--card-primary),max-content)_minmax(0,1fr)]')
      expect(slot.parentElement?.firstElementChild).toBe(slot)

      // The agent's slot is the rest, its control at its end, the ▾ last.
      const options = within(row).getByRole('button', { name: /^Launch options/ })
      const agent = options.closest('[data-agent-slot]') as HTMLElement
      expect(agent).toHaveClass('justify-end')
      expect(agent.parentElement?.lastElementChild).toBe(agent)
      expect(Array.from(agent.querySelectorAll('button')).at(-1)).toBe(options)
    })
  })

  it('fits the agent’s common pills whole beside a common primary at full width', () => {
    // Text widths, in px, of the system font WebKit draws system-ui with on macOS (SF Pro
    // Text) at the card's 0.8125rem: semibold for words, medium tabular figures for an age,
    // as AppKit's NSFont measured them in November 2026. "59m" is the widest age a card
    // shows before it turns to hours.
    const text: Readonly<Record<string, number>> = {
      'Claude’s done': 89.55,
      'Codex’s done': 85.49,
      'Claude working': 97.89,
      'Codex working': 93.83,
      Findings: 53.68,
      'Re-review': 63.75,
      ' ': 3.39,
      '· ': 7.59,
      '59m': 28.16,
      '23h': 24.41,
      Review: 44.85,
      Open: 33.7,
      Merge: 40.04,
      Read: 31.77,
      Decide: 43.84,
      Watch: 39.87,
      Unsnooze: 62.62,
      Restore: 48.76,
      Unmute: 49.77,
    }
    const words = (...parts: string[]) => parts.reduce((sum, part) => sum + (text[part] ?? Number.NaN), 0)
    // The chrome of each part, in px, from its classes: a pill's border, px-2.5, its mark
    // (a size-2 dot, or a size-3.5 spark), and gap-1.75; the launch's border, pl-2.25 and
    // pr-1.75, its spark, gap-1.5, and its size-3 lock; the terminal button's w-7.5; the ▾'s
    // px-1.75, size-3 chevron, and right border; a primary's border and px-2.75, and Merge's
    // size-3.5 icon and gap-1.5.
    const dotPill = 2 + 20 + 8 + 7
    const sparkPill = 2 + 20 + 14 + 7
    const options = 14 + 12 + 1
    const pills: Readonly<Record<string, number>> = {
      'Claude’s done · 59m': dotPill + words('Claude’s done', ' ', '· ', '59m') + options,
      'Codex’s done · 59m': dotPill + words('Codex’s done', ' ', '· ', '59m') + options,
      '✦ Findings · 23h': sparkPill + words('Findings', ' ', '· ', '23h') + options,
      'Claude working · 59m': dotPill + words('Claude working', ' ', '· ', '59m') + 30 + options,
      'Codex working · 59m': dotPill + words('Codex working', ' ', '· ', '59m') + 30 + options,
      '✦ Re-review 🔒': 2 + 9 + 7 + 14 + 6 + words('Re-review') + 6 + 12 + options,
    }
    const primaries = ['Review', 'Re-review', 'Open', 'Read', 'Decide', 'Watch', 'Unsnooze', 'Restore', 'Unmute']
      .map((verb) => [verb, 2 + 22 + words(verb)] as const)
      .concat([['Merge', 2 + 22 + 14 + 6 + words('Merge')]])

    const row = mountCard(asked())
    const rem = (prop: string) => {
      const found = [...row.classList].find((c) => c.startsWith(`[--card-${prop}:`))
      const value = /:([\d.]+)rem\]$/.exec(found ?? '')?.[1]

      return Number(value) * 16
    }
    const column = row.querySelector('[data-primary-slot]')?.parentElement
    expect(column).toHaveClass('gap-x-1.5')

    const primarySlot = rem('primary')
    const agentSlot = rem('actions') - primarySlot - 6

    // Each that doesn't fit is named.
    expect(primaries.filter(([, width]) => !(width <= primarySlot)).map(([verb]) => verb)).toEqual([])
    expect(
      Object.entries(pills)
        .filter(([, width]) => !(width <= agentSlot))
        .map(([pill]) => pill),
    ).toEqual([])

    // The column is no wider than its widest pill beside its widest common primary needs.
    expect(rem('actions')).toBeLessThanOrEqual(Math.max(...Object.values(pills)) + 6 + primarySlot + 8)
  })

  it('waits for an item’s launch settings to resolve', () => {
    mountCard(asked({ id: 99 }))

    // Until the settings resolve, the agent the button starts is not known, and its name
    // never matches the card's Open.
    const launch = screen.getByRole('button', { name: 'Open in the agent' })
    expect(launch).toBeDisabled()
    expect(launch).toHaveTextContent(/^Agent$/)
  })

  it('keeps the human’s move, quiet, beside a live session’s pill', () => {
    const working = agentSession({ state: 'working', detail: '', stateAt: '2026-06-15T11:59:00Z' })
    const row = mountCard(asked(), { sessions: [working] })

    expect(row).toHaveAttribute('data-rule', 'agent_working')
    expect(row.querySelector('[data-edge]')).toHaveClass('bg-info')
    expect(screen.getByText('Claude is on it')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Review' })).toHaveClass('border-border', 'text-text')

    const pill = screen.getByRole('button', { name: /^Claude session: working/ })
    expect(pill).toHaveClass('motion-safe:animate-border-run')
    expect(pill).toHaveTextContent('Claude working 1m')
    expect(screen.getByRole('button', { name: 'Show in terminal' })).toBeEnabled()
  })

  it('breathes its Show terminal while an agent waits on the user', async () => {
    mountCard(asked(), { sessions: [agentSession()] })

    const terminal = screen.getByRole('button', { name: 'Show terminal' })
    expect(terminal).toHaveClass('motion-safe:animate-breathe')

    await userEvent.click(terminal)
    expect(platform.focusSession).toHaveBeenCalledOnce()
  })

  it('offers what happened after a session failed today, and a fresh launch beside the item’s move after a day', () => {
    const failed = (at: string) => agentSession({ state: 'failed', stateAt: at, detail: '' })
    renderAt(
      <ul>
        <ItemRow
          item={asked()}
          launch={launch}
          resolution={itemResolution()}
          sessions={[failed('2026-06-15T11:00:00Z')]}
        />
        <ItemRow
          item={asked({ id: 2 })}
          launch={launch}
          resolution={itemResolution()}
          sessions={[failed('2026-06-13T11:00:00Z')]}
        />
      </ul>,
    )

    const [today, older] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement]
    expect(today).toHaveAttribute('data-rule', 'session_failed')
    expect(within(today).getByRole('button', { name: 'What happened' })).toBeInTheDocument()
    // The primary is the way in, so the slot has only the launch options.
    expect(within(today).queryByRole('button', { name: 'Open in Claude' })).not.toBeInTheDocument()
    expect(within(today).getByRole('button', { name: /^Launch options/ })).toBeInTheDocument()

    expect(older).toHaveAttribute('data-rule', 'review')
    expect(within(older).getByRole('button', { name: 'Review' })).toBeInTheDocument()
    expect(within(older).queryByRole('button', { name: 'What happened' })).not.toBeInTheDocument()
    expect(within(older).getByRole('button', { name: 'Open in Claude' })).toBeEnabled()
    expect(within(older).getByRole('button', { name: /^Launch options/ })).toBeInTheDocument()
  })

  it('opens what an ended session found in the item’s sheet', async () => {
    const onOpen = vi.fn()
    const it = asked()
    mountCard(it, {
      sessions: [agentSession({ state: 'ended', endedAt: '2026-06-15T11:59:00Z', canFocus: false })],
      onOpen,
      tab: 'inbox',
    })

    await userEvent.click(screen.getByRole('button', { name: 'Findings · 1m' }))

    expect(onOpen).toHaveBeenCalledExactlyOnceWith(it, 'inbox')
  })

  it('offers a fresh launch, not the last findings, once the author pushes and asks again', () => {
    const reviewed = 'abc1234def5678abc1234def5678abc1234def56'
    const session = agentSession({
      state: 'ended',
      endedAt: '2026-06-14T15:00:00Z',
      canFocus: false,
      githubEvent: 'changes_requested',
      githubEventCommit: reviewed,
      githubEventAt: '2026-06-14T14:50:00Z',
    })
    const resolution = itemResolution({
      situations: situationChoices({ rereview: { id: 6, nickname: 'Re-review', inheritedId: 6 } }),
    })

    renderAt(
      <ul>
        {/* Before the push, what the session found is the card's latest. */}
        <ItemRow
          item={asked({ details: details({ headOid: reviewed }) })}
          launch={launch}
          resolution={resolution}
          sessions={[session]}
        />
        <ItemRow
          item={asked({
            id: 2,
            reviewRequestedAt: '2026-06-15T11:00:00Z',
            details: details({
              headOid: 'fed4321cba8765fed4321cba8765fed4321cba87',
              pushedSinceReview: true,
              reviewRequestedAgain: true,
            }),
          })}
          launch={launch}
          resolution={resolution}
          sessions={[session]}
        />
      </ul>,
    )

    const [before, after] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement]
    expect(within(before).getByRole('button', { name: 'Findings · 21h' })).toBeInTheDocument()

    expect(after).toHaveAttribute('data-rule', 'rereview')
    expect(within(after).queryByRole('button', { name: /^Findings/ })).not.toBeInTheDocument()
    expect(within(after).getByRole('button', { name: 'Open in Claude: Re-review' })).toBeInTheDocument()
  })
})

describe('ItemRow peek', () => {
  it('opens and closes from the card’s empty space and from Show details', async () => {
    const row = mountCard(asked())
    const { stretched, chevron } = toggles(row)

    expect(stretched).toHaveAttribute('tabIndex', '-1')
    expect(stretched).toHaveClass('absolute', 'inset-0', 'z-0')
    expect(chevron).toHaveAttribute('title', 'Show details')
    for (const button of [stretched, chevron]) {
      expect(button).toHaveAttribute('aria-expanded', 'false')
      expect(button).not.toHaveAttribute('aria-controls')
    }
    expect(screen.queryByRole('region', { name: 'Details' })).not.toBeInTheDocument()

    await userEvent.click(stretched)

    const region = screen.getByRole('region', { name: 'Details' })
    for (const button of [stretched, chevron]) {
      expect(button).toHaveAttribute('aria-expanded', 'true')
      expect(button).toHaveAttribute('aria-controls', region.id)
    }

    await userEvent.click(chevron)

    expect(screen.queryByRole('region', { name: 'Details' })).not.toBeInTheDocument()
    expect(stretched).not.toHaveAttribute('aria-controls')
  })

  it('keeps every control and every titled element above the stretched toggle', async () => {
    const working = agentSession({ state: 'working', detail: '' })
    const row = mountCard(
      asked({
        trusted: false,
        trust: 'outside',
        files: fileCheck(),
        pinnedAt: '2026-06-15T11:00:00Z',
        isDraft: false,
        unread: true,
      }),
      {
        triage: triageActionsOf(),
        edits: editActionsOf(),
        onOpen: vi.fn(),
        onFilterBy: vi.fn(),
        sessions: [working],
        worktree: worktree({ dirty: true, dirtyCount: 1 }),
      },
    )
    expect(within(row).getByTitle('New since you last opened it')).toBeInTheDocument()
    const { stretched } = toggles(row)
    await userEvent.click(stretched)

    const controls = [...row.querySelectorAll('button, [title]')].filter((el) => el !== stretched)
    expect(controls.length).toBeGreaterThan(20)
    const below = controls.filter((el) => el.closest('.z-10, .z-20, .z-30') === null)
    expect(below.map((el) => el.getAttribute('aria-label') ?? el.getAttribute('title') ?? el.textContent)).toEqual([])
  })

  it('shows where a pull request stands, the change, and what is around it', async () => {
    const onFilterBy = vi.fn()
    const it = asked({
      isCrossRepository: true,
      files: fileCheck(),
      assigned: true,
      details: details({
        pushedSinceReview: true,
        reviews: { decision: 'REVIEW_REQUIRED', reviewers: 2, reviewed: 1, approvals: 0, changesRequested: 1 },
        checks: { state: 'FAILURE', passed: 10, failed: 1, pending: 1, skipped: 1, awaiting: 1, awaitingOnGitHub: 2 },
      }),
    })
    const row = mountCard(it, {
      onFilterBy,
      sessions: [agentSession({ state: 'working', detail: '', stateAt: '2026-06-15T11:59:00Z' })],
    })
    await userEvent.click(toggles(row).stretched)

    const stands = within(peek().getByRole('region', { name: 'Where it stands' }))
    expect(stands.getByText('Checks: 10 passed, 1 failing, 1 running, 1 skipped')).toBeInTheDocument()
    expect(
      [
        ...peek()
          .getByText(/^Checks: 10/)
          .querySelectorAll('[data-segment]'),
      ].map((s) => s.getAttribute('data-segment')),
    ).toEqual(['passed', 'failed', 'awaiting', 'pending', 'skipped'])
    expect(
      peek()
        .getByText(/^Checks: 10/)
        .querySelector('[data-segment="awaiting"]'),
    ).toHaveStyle({ flexGrow: '3' })
    expect(stands.getByText(/^You asked for changes, and the author pushed since/)).toHaveTextContent(
      'You asked for changes, and the author pushed since · 1 of 2 reviewers reviewed · approval required',
    )
    expect(stands.getByText('No conflicts')).toBeInTheDocument()

    const change = within(peek().getByRole('region', { name: 'The change' }))
    expect(change.getByText('Size M')).toBeInTheDocument()
    expect(change.getByText('+120').parentElement).toHaveTextContent('+120 −30 · 6 files · 3 commits')
    expect(change.getByText('widget-cache').parentElement).toHaveTextContent('widget-cache · from a fork')
    expect(change.getByText('Sensitive files · 2')).toHaveClass('text-danger')
    expect(change.getByRole('region', { name: 'Agent configuration' })).toBeInTheDocument()

    const around = within(peek().getByRole('region', { name: 'Around it' }))
    expect(around.getByText(/^Claude · working ·/)).toHaveTextContent('Claude · working · 1m')
    expect(around.getByText('full access · new worktree')).toBeInTheDocument()
    expect(around.getByText('Review requested from you · assigned to you · 4 comments')).toBeInTheDocument()

    await userEvent.click(around.getByRole('button', { name: 'Filter by label needs-docs' }))
    expect(onFilterBy).toHaveBeenCalledWith('label', 'needs-docs')
  })

  it('shows where an issue stands, and leaves out what it hasn’t', async () => {
    const roadmap = project({
      fields: [
        { name: 'Priority', value: 'High', color: '#fa4549' },
        { name: 'Pillar', value: '19 Web surfaces', color: '#2da44e' },
        { name: 'Estimate', value: '0.5', color: '' },
      ],
    })
    const it = item({
      kind: 'issue',
      authored: true,
      details: details({ comments: 0, labels: [], projects: [roadmap], subIssues: { total: 8, completed: 6 } }),
    })
    const row = mountCard(it)
    await userEvent.click(toggles(row).stretched)

    const stands = within(peek().getByRole('region', { name: 'Where it stands' }))
    expect(stands.getByText('6 of 8 done')).toBeInTheDocument()
    // Every field the project has a value in, by name, rather than the card's featured few.
    for (const [name, value] of [
      ['Priority', 'High'],
      ['Pillar', '19 Web surfaces'],
      ['Estimate', '0.5'],
    ] as const) {
      expect(stands.getByText(name).nextElementSibling).toHaveTextContent(value)
    }
    expect(stands.getByRole('button', { name: /^Project Roadmap/ })).not.toHaveTextContent('High')

    await userEvent.click(stands.getByRole('button', { name: /^Project Roadmap/ }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/orgs/acme-org/projects/1')
    expect(peek().queryByRole('region', { name: 'The change' })).not.toBeInTheDocument()
    // Planned in no way, it has no area for it.
    expect(peek().queryByRole('region', { name: 'The issue' })).not.toBeInTheDocument()
    expect(peek().getByText('You opened it')).toBeInTheDocument()
    expect(peek().queryByText('Labels')).not.toBeInTheDocument()
  })

  it('shows how an issue is planned, as GitHub’s sidebar does', async () => {
    const planned = issueInfo({
      type: 'Task',
      typeColor: '#bf8700',
      fields: [
        { name: 'Priority', value: 'Low', color: '#2da44e' },
        { name: 'Target', value: 'Jun 27, 2026', color: '' },
      ],
      milestone: {
        title: 'v1.2',
        url: 'https://github.com/acme-org/example-repo/milestone/3',
        dueOn: '2026-06-30',
        closed: false,
        progress: 42.5,
      },
      parent: {
        repo: 'acme-org/example-repo',
        number: 12,
        title: 'Ship the widget',
        url: 'https://github.com/acme-org/example-repo/issues/12',
      },
      blockedBy: 2,
      blocking: 1,
    })
    const row = mountCard(item({ kind: 'issue', details: details({ labels: [], issue: planned }) }))
    await userEvent.click(toggles(row).stretched)

    // It fills the column a pull request's change does.
    expect(
      peek()
        .getAllByRole('region')
        .map((r) => r.getAttribute('aria-label')),
    ).toEqual(['The issue', 'Around it'])

    const plan = within(peek().getByRole('region', { name: 'The issue' }))
    expect(plan.getByText('Type').nextElementSibling).toHaveTextContent('Task')
    expect(plan.getByText('Priority').nextElementSibling).toHaveTextContent('Low')
    expect(plan.getByText('Target').nextElementSibling).toHaveTextContent('Jun 27, 2026')
    expect(plan.getByText('Due Jun 30, 2026')).toBeInTheDocument()
    expect(plan.getByText('43% done')).toBeInTheDocument()
    expect(plan.getByText('Blocked by 2 open issues')).toHaveClass('text-warning')
    expect(plan.getByText('Blocking 1 open issue')).toBeInTheDocument()

    await userEvent.click(plan.getByRole('button', { name: 'v1.2' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/milestone/3')

    // A parent in the issue's own repository goes by its number alone.
    await userEvent.click(plan.getByRole('button', { name: '#12 Ship the widget' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/issues/12')
  })

  it('says when an issue’s milestone is overdue, closed, or in another repository’s parent', async () => {
    const milestone = { title: 'v1.0', url: 'https://github.com/acme-org/example-repo/milestone/1', progress: 100 }
    const overdue = issueInfo({
      milestone: { ...milestone, dueOn: '2026-06-01', closed: false },
      parent: { repo: 'acme-org/plans', number: 4, title: 'Q3', url: 'https://github.com/acme-org/plans/issues/4' },
    })
    const closed = issueInfo({ milestone: { ...milestone, dueOn: '2026-06-01', closed: true } })

    renderAt(
      <ul>
        <ItemRow item={item({ kind: 'issue', details: details({ issue: overdue }) })} launch={null} />
        <ItemRow item={item({ id: 2, kind: 'issue', details: details({ issue: closed }) })} launch={null} />
      </ul>,
    )
    const [late, done] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement]

    await userEvent.click(toggles(late).stretched)
    expect(peek().getByText('Overdue since Jun 1, 2026')).toHaveClass('text-warning')
    expect(peek().getByRole('button', { name: 'acme-org/plans#4 Q3' })).toBeInTheDocument()
    await userEvent.click(toggles(late).chevron)

    await userEvent.click(toggles(done).stretched)
    expect(peek().getByText('Closed')).toBeInTheDocument()
    expect(peek().queryByText(/Overdue/)).not.toBeInTheDocument()
  })

  it('leaves out where an item stands while it has nothing to say', async () => {
    renderAt(
      <ul>
        <ItemRow item={item({ kind: 'issue', details: details({ labels: [] }) })} launch={null} />
        <ItemRow item={item({ id: 2, title: 'Not read yet' })} launch={null} />
      </ul>,
    )
    const [issue, loading] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement]

    await userEvent.click(toggles(issue).stretched)
    expect(peek().queryByRole('region', { name: 'Where it stands' })).not.toBeInTheDocument()
    expect(peek().getByText('4 comments')).toBeInTheDocument()
    await userEvent.click(toggles(issue).chevron)

    await userEvent.click(toggles(loading).stretched)
    expect(
      peek()
        .getAllByRole('region')
        .map((r) => r.getAttribute('aria-label')),
    ).toEqual(['Around it'])
  })

  it('names the teams and the push that put a pull request here', async () => {
    renderAt(
      <ul>
        <ItemRow item={asked({ reviewRequest: 'team', reviewTeams: [] })} launch={null} />
        <ItemRow item={asked({ id: 2, reviewRequest: 'pushed', details: details({ comments: 0 }) })} launch={null} />
      </ul>,
    )
    const [team, pushed] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement]

    await userEvent.click(toggles(team).stretched)
    expect(peek().getByText('Review requested via a team · 4 comments')).toBeInTheDocument()
    await userEvent.click(toggles(team).chevron)

    await userEvent.click(toggles(pushed).stretched)
    expect(peek().getByText('The author pushed since you requested changes')).toBeInTheDocument()
  })

  it('says what the routines did with it', async () => {
    const rows: AutopilotRows = { names: new Map([[4, 'Pin outside PRs']]), chips: new Map([[1, autopilotMatch()]]) }
    const row = mountCard(asked({ pinnedAt: '2026-06-15T11:00:00Z', pinnedBy: 4 }), { rows })
    await userEvent.click(toggles(row).stretched)

    expect(peek().getByText(/Snooze passing bot PRs: Snoozed/)).toBeInTheDocument()
    expect(peek().getByText(/^Pinned by/)).toHaveTextContent('Pinned by Pin outside PRs')
  })

  it('acts from its action bar: the primary, the agent’s options, triage, and GitHub', async () => {
    const triage = triageActionsOf()
    const onOpen = vi.fn()
    const it = asked()
    const row = mountCard(it, { triage, onOpen })
    await userEvent.click(toggles(row).stretched)

    await userEvent.click(peek().getByRole('button', { name: 'Review' }))
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(it, 'inbox')
    // Review already opens it, so it has no second Review.
    expect(peek().getAllByRole('button', { name: 'Review' })).toHaveLength(1)

    await userEvent.click(peek().getByRole('button', { name: 'Snooze' }))
    expect(triage.onSnooze).toHaveBeenCalledWith(it, 3)
    await userEvent.click(peek().getByRole('button', { name: 'Dismiss' }))
    expect(triage.onDismiss).toHaveBeenCalledWith(it)
    await userEvent.click(peek().getByRole('button', { name: 'Pin' }))
    expect(triage.onPin).toHaveBeenCalledWith(it)
    await userEvent.click(peek().getByRole('button', { name: 'GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith(it.url)

    const options = peek().getByRole('button', { name: 'Claude…' })
    await userEvent.click(options)
    expect(await screen.findByRole('dialog', { name: 'Launch options' })).toBeInTheDocument()
    expect(options).toHaveAttribute('aria-expanded', 'true')
  })

  it('offers Review beside a primary that doesn’t open the item, and says when it fails', async () => {
    platform.focusSession.mockRejectedValueOnce(new Error('The terminal tab is gone.'))
    const onOpen = vi.fn()
    const it = asked({ pinnedAt: '2026-06-15T11:00:00Z' })
    const triage = triageActionsOf()
    const row = mountCard(it, { sessions: [agentSession()], onOpen, triage, tab: 'inbox' })
    await userEvent.click(toggles(row).stretched)

    await userEvent.click(peek().getByRole('button', { name: 'Review' }))
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(it, 'inbox')

    await userEvent.click(peek().getByRole('button', { name: 'Unpin' }))
    expect(triage.onUnpin).toHaveBeenCalledWith(it)

    await userEvent.click(peek().getByRole('button', { name: 'Show terminal' }))
    expect(await peek().findByRole('alert')).toHaveTextContent('The terminal tab is gone.')
  })

  it('reads an issue on GitHub without a sheet, and offers only its pin in a set-aside tab', async () => {
    const it = item({ kind: 'issue', details: details(), dismissedAt: '2026-06-15T10:00:00Z' })
    const triage = triageActionsOf()
    renderAt(
      <ul>
        <ItemRow item={it} launch={null} tab="dismissed" triage={triage} sessions={[agentSession()]} />
      </ul>,
    )
    await userEvent.click(toggles(screen.getByRole('listitem')).stretched)

    expect(peek().queryByRole('button', { name: 'Snooze' })).not.toBeInTheDocument()
    expect(peek().getByRole('button', { name: 'Pin' })).toBeInTheDocument()
    expect(peek().queryByRole('button', { name: /…$/ })).not.toBeInTheDocument()

    await userEvent.click(peek().getByRole('button', { name: 'Read' }))
    expect(platform.openExternal).toHaveBeenCalledWith(it.url)
  })
})

describe('ItemRow triage', () => {
  it('hides the triage until the card is lit, over the state column', () => {
    const row = mountCard(asked(), { triage: triageActionsOf(), edits: editActionsOf() })

    const triage = row.querySelector('[data-triage]')
    expect(triage).toHaveClass('opacity-0', 'card-lit:opacity-100')
    expect(triage).toHaveClass('col-[4/5]', 'row-[1/2]', '@max-xl:col-[3/4]')
    expect(within(triage as HTMLElement).getByRole('button', { name: 'More actions' })).toBeInTheDocument()
    expect(row.querySelector('[data-state-column]')).toHaveClass('card-lit:opacity-0', '@max-xl:hidden')
    expect(row.querySelector('[data-state-column]')).not.toHaveClass('opacity-0')
  })

  it('keeps the triage shown, and the state column faded, while the card works with GitHub', async () => {
    const refreshing = deferred()
    const onRefresh = vi.fn(() => refreshing.promise)
    const triage = triageActionsOf()
    triage.onRefresh = onRefresh
    const row = mountCard(asked(), { triage })

    await userEvent.click(screen.getByRole('button', { name: 'Refresh from GitHub' }))

    expect(onRefresh).toHaveBeenCalledOnce()
    expect(row.querySelector('[data-triage]')).toHaveClass('opacity-100')
    expect(row.querySelector('[data-state-column]')).toHaveClass('opacity-0')

    await act(async () => {
      refreshing.resolve()
      await Promise.resolve()
    })

    expect(row.querySelector('[data-triage]')).toHaveClass('opacity-0')
  })

  it('fades the card under a note while an edit will likely take it out of the list', async () => {
    const unassigning = deferred()
    const onUnassign = vi.fn(() => unassigning.promise)
    const edits = editActionsOf()
    edits.onUnassign = onUnassign
    const row = mountCard(item({ assigned: true, details: details() }), { triage: triageActionsOf(), edits })

    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unassign me' }))

    expect(onUnassign).toHaveBeenCalledOnce()
    expect(row).toHaveAttribute('aria-busy', 'true')
    const note = within(row).getByRole('status')
    expect(note).toHaveTextContent('Unassigning you on GitHub…')
    expect(note.closest('[data-row-status]')).toHaveClass('z-30')

    await act(async () => {
      unassigning.resolve()
      await Promise.resolve()
    })

    expect(row).not.toHaveAttribute('aria-busy')
  })

  it('fades an issue GitHub is closing under a note, its fix just merged', () => {
    const row = mountCard(item({ kind: 'issue', closing: true, details: details() }), {
      triage: triageActionsOf(),
      edits: editActionsOf(),
    })

    expect(row).toHaveAttribute('aria-busy', 'true')
    const note = within(row).getByRole('status')
    expect(note).toHaveTextContent('Fix merged · closing on GitHub…')
    expect(note.closest('[data-row-status]')).toHaveClass('z-30')
  })

  it('shows an issue no merge is closing as it is', () => {
    const row = mountCard(item({ kind: 'issue', details: details() }), {
      triage: triageActionsOf(),
      edits: editActionsOf(),
    })

    expect(row).not.toHaveAttribute('aria-busy')
    expect(within(row).queryByRole('status')).toBeNull()
  })
})

describe.each(['comfortable', 'compact'] as const)('ItemRow lit, %s', (density) => {
  // mountLit renders an item's card in the density, after a button the keyboard can start
  // from, and returns the row.
  function mountLit(it: InboxItem, props: Partial<ItemRowProps> = {}): HTMLElement {
    renderAt(
      <CardPrefsContext value={{ ...defaultCardPrefs, density }}>
        <button type="button">Before</button>
        <ul>
          <ItemRow item={it} launch={launch} resolution={itemResolution()} {...props} />
        </ul>
      </CardPrefsContext>,
    )

    return screen.getByRole('listitem')
  }

  it('lights only while the pointer is on the card, whatever a click focused in it', async () => {
    const user = userEvent.setup()
    const triage = triageActionsOf()
    const onOpen = vi.fn()
    const row = mountLit(asked(), { triage, edits: editActionsOf(), onOpen })
    const { stretched, chevron } = toggles(row)
    const title = within(row).getAllByRole('button')[0] as HTMLElement

    expect(row.querySelector('[class*="group-focus-within:"]')).toBeNull()

    // A click leaves focus on what it pressed, as WebKit does on the stretched toggle and
    // jsdom on any button, but none of it lights the card once the pointer moves on.
    for (const target of [
      stretched,
      stretched,
      chevron,
      chevron,
      title,
      within(row).getByRole('button', { name: 'Review' }),
      within(row).getByRole('button', { name: 'Dismiss' }),
      within(row).getByRole('button', { name: 'Pin to top' }),
    ]) {
      await user.click(target)
      await user.unhover(target)

      expect(target).toHaveFocus()
      expect(shownAway(row)).toBe(false)
    }

    expect(stretched).toHaveAttribute('aria-expanded', 'false')
    expect(onOpen).toHaveBeenCalledTimes(2)
    expect(triage.onDismiss).toHaveBeenCalledOnce()
  })

  it('lights as the keyboard moves focus into the card, through to Show details', async () => {
    const user = userEvent.setup()
    const row = mountLit(asked(), { triage: triageActionsOf(), edits: editActionsOf() })
    const { chevron } = toggles(row)

    // jsdom rings focus that Tab moved while the key is down, and remembers the last
    // ringed element, so each Tab is looked at before its key comes up.
    const tab = async () => {
      await user.keyboard('{Tab>}')
      const lit = shownAway(row)
      await user.keyboard('{/Tab}')

      return lit
    }

    await user.click(screen.getByRole('button', { name: 'Before' }))
    expect(await tab()).toBe(true)
    expect(row.contains(document.activeElement)).toBe(true)

    while (document.activeElement !== chevron) {
      expect(await tab()).toBe(true)
    }
  })

  it('gives the ▾ focus back unringed after a pointer closes the launch options, ringed after Escape', async () => {
    const user = userEvent.setup()
    const row = mountLit(asked(), { triage: triageActionsOf(), edits: editActionsOf() })
    const options = within(row).getByRole('button', { name: /^Launch options/ })

    await user.click(options)
    await screen.findByRole('dialog', { name: 'Launch options' })
    expect(shownAway(row)).toBe(true)
    await user.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog', { name: 'Launch options' })).not.toBeInTheDocument()
    expect(options).toHaveFocus()
    expect(options.matches(':focus-visible')).toBe(false)
    expect(shownAway(row)).toBe(false)

    await user.click(options)
    await user.keyboard('{Escape}')

    expect(screen.queryByRole('dialog', { name: 'Launch options' })).not.toBeInTheDocument()
    expect(options).toHaveFocus()
    expect(options.matches(':focus-visible')).toBe(true)
    expect(shownAway(row)).toBe(true)
  })

  it('gives a menu’s button focus back unringed after a pointer picks from it', async () => {
    const user = userEvent.setup()
    const triage = triageActionsOf()
    const edits = editActionsOf()
    const row = mountLit(asked(), { triage, edits })

    const snooze = within(row).getByRole('button', { name: 'Snooze for…' })
    await user.click(snooze)
    // The menu stays lit while it is open, wherever the pointer goes.
    expect(shownAway(row)).toBe(true)
    await user.click(screen.getByRole('menuitem', { name: /^1 week/ }))

    expect(triage.onSnooze).toHaveBeenCalledWith(expect.objectContaining({ id: 1 }), 7)
    expect(snooze).toHaveFocus()
    expect(snooze.matches(':focus-visible')).toBe(false)
    expect(shownAway(row)).toBe(false)

    const more = within(row).getByRole('button', { name: 'More actions' })
    await user.click(more)
    await user.click(screen.getByRole('menuitem', { name: 'Copy link' }))

    expect(edits.onCopyLink).toHaveBeenCalledOnce()
    expect(more).toHaveFocus()
    expect(more.matches(':focus-visible')).toBe(false)
    expect(shownAway(row)).toBe(false)
  })
})

describe('ItemRow unread dot', () => {
  it('marks an unread card first on its first line, before the pin and the title', () => {
    const row = mountCard(asked({ unread: true, pinnedAt: '2026-06-15T11:00:00Z' }), { triage: triageActionsOf() })

    const dot = within(row).getByTitle('New since you last opened it')
    expect(dot).toHaveTextContent('Unread')
    expect(dot.parentElement?.firstElementChild, 'first on the line').toBe(dot)
    expect(dot.nextElementSibling).toBe(within(row).getByRole('img', { name: 'Pinned by you' }))
  })

  it('shows no dot on a card read since its last activity', () => {
    const row = mountCard(asked())

    expect(within(row).queryByTitle('New since you last opened it')).not.toBeInTheDocument()
    expect(within(row).queryByText('Unread')).not.toBeInTheDocument()
  })

  it('shows no dot while the cards show no unread dots', () => {
    renderAt(
      <CardPrefsContext value={{ ...defaultCardPrefs, unread: false }}>
        <ul>
          <ItemRow item={asked({ unread: true })} launch={null} />
        </ul>
      </CardPrefsContext>,
    )

    expect(screen.queryByTitle('New since you last opened it')).not.toBeInTheDocument()
  })
})

describe('ItemRow open', () => {
  it('opens a pull request in the review sheet from its title, and GitHub otherwise', async () => {
    const onOpen = vi.fn()
    const user = userEvent.setup()
    const pull = item()
    const triage = triageActionsOf()
    renderAt(
      <ul>
        <ItemRow item={pull} launch={null} tab="dismissed" triage={triage} onOpen={onOpen} />
      </ul>,
    )

    const title = screen.getByRole('button', { name: 'Add the widget cache' })
    expect(title).toHaveAttribute('title', 'Add the widget cache\nReview it here; ⌘-click opens GitHub')

    await user.click(title)
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(pull, 'dismissed')
    expect(platform.openExternal).not.toHaveBeenCalled()
    expect(triage.onMarkRead, 'the sheet marks it').not.toHaveBeenCalled()

    // Opening it on GitHub sees it, by ⌘-click or by the mark beside the title.
    await user.keyboard('{Meta>}')
    await user.click(screen.getByRole('button', { name: 'Add the widget cache' }))
    await user.keyboard('{/Meta}')
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')
    expect(triage.onMarkRead).toHaveBeenCalledExactlyOnceWith(pull)

    await user.click(screen.getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledTimes(2)
    expect(triage.onMarkRead).toHaveBeenCalledTimes(2)
  })

  it('opens an issue in the issue sheet from its title', async () => {
    const onOpen = vi.fn()
    const crash = item({
      kind: 'issue',
      title: 'Crash on start',
      url: 'https://github.com/acme-org/example-repo/issues/8',
    })
    renderAt(
      <ul>
        <ItemRow item={crash} launch={null} onOpen={onOpen} />
      </ul>,
    )

    const title = screen.getByRole('button', { name: 'Crash on start' })
    expect(title).toHaveAttribute('title', 'Crash on start\nRead it here; ⌘-click opens GitHub')

    await userEvent.click(title)
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(crash, 'inbox')

    await userEvent.click(screen.getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/issues/8')
  })

  it('opens a card on GitHub when no sheet does', async () => {
    renderAt(
      <ul>
        <ItemRow item={item({ kind: 'issue', title: 'Crash on start' })} launch={null} />
      </ul>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Crash on start' }))
    expect(platform.openExternal).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'Open on GitHub' })).not.toBeInTheDocument()
  })
})

describe('TrustTag', () => {
  it('marks a trusted bot quietly, an untrusted bot or outside contributor as a warning, and no one else', () => {
    const tag = (it: InboxItem) => {
      const { container, unmount } = renderAt(<TrustTag item={it} />)
      const shown = container.firstElementChild
      const words = shown === null ? null : [shown.textContent, shown.className.includes('text-warning')]
      unmount()

      return words
    }

    expect(tag(item({ trust: 'bot', trusted: true, authorIsBot: true }))).toEqual(['bot', false])
    expect(tag(item({ trust: 'outside', trusted: false, authorIsBot: true }))).toEqual(['untrusted bot', true])
    expect(tag(item({ trust: 'outside', trusted: false }))).toEqual(['outside contributor', true])
    expect(tag(item())).toBeNull()
  })
})

describe('WorktreeTag', () => {
  // tag renders a worktree's tag and returns its words.
  function tag(overrides: Partial<Worktree>): string | null {
    const { container, unmount } = renderAt(<WorktreeTag wt={worktree(overrides)} agents={agents()} />)
    const words = container.textContent
    unmount()

    return words
  }

  it('says its changes, then the last session launched in it, or that one is running in it', () => {
    expect(tag({ dirtyCount: 2, agent: 'codex', lastLaunchedAt: '2026-06-15T09:00:00Z' })).toBe(
      'worktree · 2 changes · Codex 3h ago',
    )
    expect(
      tag({
        inUse: [{ pid: 1, command: 'claude', agent: '', by: '', args: '', detached: false, canStop: false }],
        agent: 'claude',
      }),
    ).toBe('worktree · in use')
    expect(tag({})).toBe('worktree')
  })
})

describe('ItemRow, for a security advisory left to finish', () => {
  // track is the card's three steps, each by its state.
  function track(row: HTMLElement): (string | null)[] {
    return [...row.querySelectorAll('[data-step]')].map(
      (step) => `${step.getAttribute('data-step') ?? ''} ${step.getAttribute('data-state') ?? ''}`,
    )
  }

  it('says what is left, of the public repository, and nothing of the pull request that merged', () => {
    const row = mountCard(
      leftToFinish('versions', { details: details({ checks: { ...details().checks, failed: 2, state: 'FAILURE' } }) }),
    )

    expect(row).toHaveAttribute('data-rule', 'finish')
    expect(row.querySelector('[data-edge]')).toHaveAttribute('data-edge', 'yours')
    expect(row).toHaveTextContent('Set the versions')
    expect(row).toHaveTextContent('Set the versions · fix is public')
    expect(within(row).getByRole('img', { name: 'Merged pull request' })).toBeInTheDocument()
    expect(row).toHaveTextContent('acme-org/example-repo GHSA-2c3f-4g5h-6j7m · octo-other')
    expect(row).not.toHaveTextContent('#1')
    expect(row).toHaveTextContent('Private advisory')
    expect(row, 'it merged: who wrote it warns of nothing now').not.toHaveTextContent('Outside contributor')
    expect(row).not.toHaveTextContent('checks')
    expect(track(row)).toEqual(['release ok', 'versions now', 'publish waiting'])
    expect(row).toHaveTextContent(
      'The advisory: Its fix is released. Its versions aren’t set yet. It isn’t published yet.',
    )
  })

  it('has one button, Finish, which opens it, and no agent’s', async () => {
    const onOpen = vi.fn()
    const card = leftToFinish('publish')
    const row = mountCard(card, { onOpen })

    expect(within(row).queryByRole('button', { name: /Claude/ })).not.toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Finish' }))
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(card, 'inbox')
    expect(within(row).getByRole('button', { name: 'Bound the read' })).toHaveAttribute(
      'title',
      'Bound the read\nFinish its advisory here; ⌘-click opens GitHub',
    )
  })

  it('waits on the report first when nobody accepted it, and says what is left in its details', async () => {
    const row = mountCard(leftToFinish('accept'))

    expect(track(row)).toEqual(['release waiting', 'versions waiting', 'publish waiting'])
    await userEvent.click(toggles(row).chevron)

    const left = within(row).getByRole('region', { name: 'What is left' })
    expect(left).toHaveTextContent('Accept the report')
    expect(left).toHaveTextContent('3h ago · public since, with nobody told to update yet')
    expect(left).toHaveTextContent('GHSA-2c3f-4g5h-6j7m in acme-org/example-repo')
    expect(within(row).queryByRole('region', { name: 'Where it stands' })).not.toBeInTheDocument()
    expect(within(row).queryByRole('region', { name: 'The change' })).not.toBeInTheDocument()
  })

  it('is one line in the compact density, with the same words', () => {
    renderAt(
      <CardPrefsContext value={{ ...defaultCardPrefs, density: 'compact' }}>
        <ul>
          <ItemRow item={leftToFinish('release')} launch={launch} />
        </ul>
      </CardPrefsContext>,
    )

    const row = screen.getByRole('listitem')
    expect(row).toHaveTextContent('acme-org/example-repo')
    expect(row).not.toHaveTextContent('#1')
    expect(row).toHaveTextContent('Release the fix')
    expect(track(row)).toEqual(['release now', 'versions waiting', 'publish waiting'])
    expect(within(row).getByRole('button', { name: 'Finish' })).toBeInTheDocument()
    expect(row.querySelector('[data-risk]')).toBeEmptyDOMElement()
  })

  it('says when it is back from a snooze', () => {
    const row = mountCard(leftToFinish('release', { snoozedUntil: '2026-06-15T11:00:00Z' }))

    expect(row).toHaveTextContent('Release the fix · back from snooze')
  })
})

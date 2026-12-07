import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Profiler, type ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import type { RepoCardViewProps } from './components/security/RepoCard'
import type { SecurityCardViewProps } from './components/security/SecurityCard'
import type { SecurityRowLineProps } from './components/security/SecurityRow'
import { repoName, sectionsOf } from './lib/security'
import { filterRepos, filterSecurity, securitySuggestions } from './lib/securityFilter'
import { repoCardsOf } from './lib/securityRepo'
import { noSelection, pickedIn, picksOf, withCard as tickCard } from './lib/securitySelect'
import { shareView } from './lib/securityShare'
import type {
  AgentSession,
  SecurityCard,
  SecurityRepoCard,
  SecuritySection,
  SecuritySession,
  SecurityView,
} from './platform'
import { nextTask } from './test/async'
import {
  agentSession,
  details,
  item,
  levelShown,
  list,
  repoLensOf,
  securityBatch,
  securityProgress,
  securityPull,
  securitySection,
  securityViewOf,
  sessionsSnapshot,
  settings,
  snapshot,
} from './test/fixtures'
import { platform, renderApp, send } from './test/platform'

// The Security tab's render profile: a tab of 500 open cards, and how many of them React
// renders for the updates it sees most: opening it; a re-read after a sweep that changed one
// card, and one that changed nothing (the inbox's update); a sessions update that changes
// one card's session; a snooze from a card, its toast, and closing the toast; a keystroke in
// the toolbar's filter, and clearing it; a change of order; and a sweep's progress. It
// drives the whole window, App, over the platform fake, so the reads and the events that
// start them (useSecurity), the sessions list, the toolbar's deferred filter, and the tab
// are all the real ones; so it sits beside App.renders.test.tsx, the inbox's profile, which
// it follows, rather than beside SecurityView. In the unit tests the components run as
// written; `pnpm test:renders` (vitest.renders.config.ts) runs it through the React
// Compiler, as the build ships, and prints what it measured.
//
// Through the compiler its bounds are tight: each step renders only the cards it changes or
// brings, and opening the tab draws its first page of cards alone (most, below).

// compiled reports a run through the React Compiler.
const compiled = import.meta.env.REACT_COMPILER === '1'

// counts are what the profile records: the cards by fix and their rows rendered and
// mounted, the repositories' cards, the commits, and the time React spent rendering.
const counts = vi.hoisted(() => ({
  cards: { renders: 0, mounts: 0 },
  rows: { renders: 0, mounts: 0 },
  repos: { renders: 0, mounts: 0 },
  commits: 0,
  ms: 0,
}))

// Real is how a counted component renders the real one: its body, called as a function, and
// whether the real one is memo's, with the comparison memo was given (undefined for memo's
// own).
interface Real {
  body: (props: object) => ReactNode
  memoized: boolean
  compare: ((before: object, after: object) => boolean) | undefined
}

// realOf takes apart a component as its module exports it: a function, or memo's object
// around one.
const realOf = vi.hoisted(() => (component: unknown): Real => {
  const memo = component as { $$typeof?: unknown; type?: unknown; compare?: unknown } | null

  if (memo?.$$typeof === Symbol.for('react.memo')) {
    return { body: memo.type as Real['body'], memoized: true, compare: (memo.compare ?? undefined) as Real['compare'] }
  }

  return { body: component as Real['body'], memoized: false, compare: undefined }
})

// Each card (SecurityCardView) and each of its rows (SecurityRowLine) is counted, every
// render of its body and its mount, by a counter its module exports in its place, as
// App.renders.test.tsx counts the inbox's rows. The counter calls the real component as a
// function, so the real one's hooks are the counter's, and a render its own state or the
// clock causes is counted too, not only one its list causes. A render React skips is never
// counted, today or once the tab learns to skip them: while the real export is a plain
// function, as both are today, the counter is a plain function too, which renders whenever
// its parent does; once it is memo's, the counter is wrapped in memo again, with the real
// one's comparison (realOf), so memo spares the counter every render it would spare the
// real component, and only the renders it lets through are counted. 'use no memo' keeps the
// React Compiler off the counter itself: compiled, it would keep the real component's
// output for the same props, so a render the card's own state causes would skip its body,
// hooks and all.
vi.mock('./components/security/SecurityCard', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./components/security/SecurityCard')>()
  const { memo, useState } = await import('react')
  const real = realOf(actual.SecurityCardView)

  // counted records a render of a card. The count is kept outside React on purpose: it is
  // how often React renders the card.
  const counted = () => {
    counts.cards.renders += 1
  }

  function CountedCard(props: SecurityCardViewProps) {
    'use no memo'
    useState(() => {
      counts.cards.mounts += 1
    })
    counted()

    return real.body(props)
  }

  return { ...actual, SecurityCardView: real.memoized ? memo(CountedCard, real.compare) : CountedCard }
})

vi.mock('./components/security/SecurityRow', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./components/security/SecurityRow')>()
  const { memo, useState } = await import('react')
  const real = realOf(actual.SecurityRowLine)

  // counted records a render of a row, as a card's is.
  const counted = () => {
    counts.rows.renders += 1
  }

  function CountedRow(props: SecurityRowLineProps) {
    'use no memo'
    useState(() => {
      counts.rows.mounts += 1
    })
    counted()

    return real.body(props)
  }

  return { ...actual, SecurityRowLine: real.memoized ? memo(CountedRow, real.compare) : CountedRow }
})

vi.mock('./components/security/RepoCard', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./components/security/RepoCard')>()
  const { memo, useState } = await import('react')
  const real = realOf(actual.RepoCardView)

  // counted records a render of a repository's card, as a card's by fix is.
  const counted = () => {
    counts.repos.renders += 1
  }

  function CountedRepo(props: RepoCardViewProps) {
    'use no memo'
    useState(() => {
      counts.repos.mounts += 1
    })
    counted()

    return real.body(props)
  }

  return { ...actual, RepoCardView: real.memoized ? memo(CountedRepo, real.compare) : CountedRepo }
})

vi.mock('./platform', () => import('./test/platform').then((fake) => fake.platform))

// cards is how many open cards the tab holds: a large account's alerts.
const cards = 500

// firstPage is how many cards the tab draws of a list at first, and how many more each
// time its end comes near (SecurityView's pageSize).
const firstPage = 40

// lensFirst is how many cards the tab draws of a list at first after a change of lens, the
// rest of its first page a frame later (SecurityView's lensFirst).
const lensFirst = 16

// Step is a step of the profile.
type Step =
  | 'open'
  | 'more'
  | 'changed'
  | 'unchanged'
  | 'sessions'
  | 'snooze'
  | 'toastClosed'
  | 'filter'
  | 'cleared'
  | 'sort'
  | 'lens'
  | 'unfold'
  | 'repoChanged'
  | 'tick'
  | 'select'
  | 'selectTick'
  | 'selectOff'
  | 'filterRepos'
  | 'progress'

// Bound is the most cards a step may render, through the compiler and as written.
interface Bound {
  compiled: number
  plain: number
}

// most are the most cards each step may render. Through the React Compiler, as the build
// ships, a step renders only the cards it changes or brings: the cards are memo's, their
// actions stay the same while what they show does, and each read keeps the objects of every
// card it didn't change (securityShare.ts); the list draws its first page of cards, and more
// as its end comes near. As written, without the compiler, nothing keeps the cards' props,
// so every card drawn renders again for each render of the tab; those bounds only keep the
// profile honest. Before the tab learned this, every step rendered every card, each read
// twice: 1,000 cards for a read that changed one, or none.
const most: Readonly<Record<Step, Bound>> = {
  open: { compiled: firstPage, plain: firstPage }, // the first page, each once
  more: { compiled: firstPage, plain: 2 * firstPage }, // the next page, each once
  changed: { compiled: 1, plain: 2 * cards }, // the one that changed
  unchanged: { compiled: 0, plain: 2 * cards }, // none
  sessions: { compiled: 1, plain: 2 * cards }, // the one whose session changed
  snooze: { compiled: 0, plain: 2 * cards }, // none, as the one snoozed leaves
  toastClosed: { compiled: 0, plain: 2 * cards }, // none
  // The first page of those that match stays: those of it the keystroke narrows to the rows
  // it matches, alone (narrowedFirst, which the step holds it to exactly).
  filter: { compiled: firstPage, plain: 2 * cards },
  cleared: { compiled: firstPage, plain: 2 * firstPage }, // the first page again, those it brings back
  sort: { compiled: firstPage, plain: 2 * firstPage }, // the first page of the new order, those not drawn
  lens: { compiled: 0, plain: 0 }, // none: the cards by fix leave
  unfold: { compiled: 0, plain: 0 }, // none
  repoChanged: { compiled: 0, plain: 0 }, // none
  tick: { compiled: 0, plain: 0 }, // none
  select: { compiled: 0, plain: 0 }, // none
  selectTick: { compiled: 0, plain: 0 }, // none
  selectOff: { compiled: 0, plain: 0 }, // none
  filterRepos: { compiled: 0, plain: 0 }, // none
  progress: { compiled: 0, plain: 2 * firstPage }, // none
}

// mostRepos are the most repositories' cards each step may render: none before the lens
// shows them; the switch, the repositories' first page, each once, and none by fix (most);
// unfolding the biggest repository, that card alone, its other cards keeping their props;
// a batch's tick, the card that follows it alone; entering select mode, none (the list's
// data-selecting shows the boxes); ticking a card's box, that card alone, and leaving select
// mode, the card ticked alone; and a keystroke in the filter by repository, the first page of
// those that match, each once.
const mostRepos: Readonly<Record<Step, Bound>> = {
  open: { compiled: 0, plain: 0 },
  more: { compiled: 0, plain: 0 },
  changed: { compiled: 0, plain: 0 },
  unchanged: { compiled: 0, plain: 0 },
  sessions: { compiled: 0, plain: 0 },
  snooze: { compiled: 0, plain: 0 },
  toastClosed: { compiled: 0, plain: 0 },
  filter: { compiled: 0, plain: 0 },
  cleared: { compiled: 0, plain: 0 },
  sort: { compiled: 0, plain: 0 },
  lens: { compiled: firstPage, plain: 2 * firstPage },
  unfold: { compiled: 1, plain: 2 * firstPage },
  repoChanged: { compiled: 1, plain: 2 * firstPage }, // the one that changed
  tick: { compiled: 1, plain: 2 * firstPage }, // the one whose batch ticked
  select: { compiled: 0, plain: 2 * firstPage }, // none
  selectTick: { compiled: 1, plain: 2 * firstPage }, // the one ticked
  selectOff: { compiled: 1, plain: 2 * firstPage }, // the one ticked, unticked
  filterRepos: { compiled: firstPage, plain: 2 * firstPage }, // the first page of those that match
  progress: { compiled: 0, plain: 2 * firstPage },
}

// keystroke is the key the filter's step types into the empty field: the first letter of a
// repository's name (billing), which narrows the list to the cards with a b anywhere in
// what they say, about two in five of them.
const keystroke = 'b'

// later is when a step's change happened, a minute before the tests' clock's time.
const later = '2026-06-15T11:59:00Z'

// wait is how long a step may take: rendering hundreds of cards is slow in jsdom.
const wait = { timeout: 15_000 }

// Measure is what a step rendered, mounted, and committed, and the time React spent
// rendering it.
interface Measure {
  cards: number
  cardMounts: number
  rows: number
  rowMounts: number
  repos: number
  repoMounts: number
  commits: number
  ms: number
}

// settle lets every answer, and every render it causes, finish.
async function settle() {
  for (let i = 0; i < 5; i++) {
    await nextTask()
  }
}

// measure counts what run renders, mounts, and commits.
async function measure(run: () => Promise<void> | void): Promise<Measure> {
  counts.cards.renders = 0
  counts.cards.mounts = 0
  counts.rows.renders = 0
  counts.rows.mounts = 0
  counts.repos.renders = 0
  counts.repos.mounts = 0
  counts.commits = 0
  counts.ms = 0
  await run()
  await settle()

  return {
    cards: counts.cards.renders,
    cardMounts: counts.cards.mounts,
    rows: counts.rows.renders,
    rowMounts: counts.rows.mounts,
    repos: counts.repos.renders,
    repoMounts: counts.repos.mounts,
    commits: counts.commits,
    ms: Math.round(counts.ms),
  }
}

// Profiled records each commit of the window, and the time React spent rendering it.
function Profiled({ children }: { children: ReactNode }) {
  return (
    <Profiler
      id="app"
      onRender={(_id, _phase, duration) => {
        counts.commits += 1
        counts.ms += duration
      }}
    >
      {children}
    </Profiler>
  )
}

// must is value, failing the test when there is none.
function must<T>(value: T | null | undefined, what: string): T {
  if (value === null || value === undefined) {
    throw new Error(`no ${what}`)
  }

  return value
}

// The steps find things by attribute rather than by role: working out the accessibility
// tree of hundreds of cards takes longer than everything measured.

// found is the element selector finds in root.
function found(selector: string, root: ParentNode = document): HTMLElement {
  return must(root.querySelector<HTMLElement>(selector), selector)
}

// shownKeys are the keys of the cards the tab shows, in order.
function shownKeys(): (string | null)[] {
  return Array.from(document.querySelectorAll('[data-card]'), (card) => card.getAttribute('data-card'))
}

// cardText is what the card keyed key says, and slotText what its agent's slot says.
function cardText(key: string): string {
  return found(`[data-card="${key}"]`).textContent
}

function slotText(key: string): string {
  return found(`[data-card="${key}"] [data-agent-slot]`).textContent
}

// moreButton is the list's button that draws more of it, "Show 40 more of 460".
function moreButton(): HTMLElement {
  const buttons = Array.from(document.querySelectorAll<HTMLElement>('button'))

  return must(
    buttons.find((b) => /^Show \d+ more of \d+$/.test(b.textContent)),
    'Show more',
  )
}

// toastText is what the toast showing says, '' for none.
function toastText(): string {
  return document.querySelector('[role="group"][aria-label="Notification"]')?.textContent ?? ''
}

// rowsOf counts the rows of cards.
function rowsOf(list: readonly SecurityCard[]): number {
  return list.reduce((n, card) => n + card.rows.length, 0)
}

// decoded is value as a bound call answers it, freshly decoded JSON: no object of it is one
// an earlier answer held, nor shared within it, as Go writes a view's Level list and the
// section that shows it apart (structuredClone would keep them one array, as the fixture
// builds them).
function decoded<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

// withCard is view with change made to the card keyed key, in its list and its sections, and
// its badge's mark counted again.
function withCard(view: SecurityView, key: string, change: (card: SecurityCard) => SecurityCard): SecurityView {
  const swap = (card: SecurityCard) => (card.key === key ? change(card) : card)
  const shown = (sections: SecuritySection[]) => sections.map((s) => ({ ...s, cards: s.cards.map(swap) }))
  const open = view.open.map(swap)

  return {
    ...view,
    open,
    asking: open.filter((c) => c.asks).length,
    shown: { open: shown(view.shown.open), snoozed: shown(view.shown.snoozed), dismissed: shown(view.shown.dismissed) },
  }
}

// withRepo is a view in the repository lens with change made to the repository's card keyed
// key, in every list's sections.
function withRepo(view: SecurityView, key: string, change: (card: SecurityRepoCard) => SecurityRepoCard): SecurityView {
  const shown = (sections: SecuritySection[]) =>
    sections.map((s) => ({ ...s, repos: s.repos.map((r) => (r.key === key ? change(r) : r)) }))

  return {
    ...view,
    shown: { open: shown(view.shown.open), snoozed: shown(view.shown.snoozed), dismissed: shown(view.shown.dismissed) },
  }
}

// ticked is a view in the repository lens once the repository's card keyed key follows a
// batch of seven fixes whose session ticked done of them: its first fix claimed by the batch,
// its card's batch, and the view's batches, as Go reads them after each tick.
function ticked(view: SecurityView, key: string, done: number): SecurityView {
  const card = must(
    view.shown.open.flatMap((s) => s.repos).find((r) => r.key === key),
    'the repository whose batch ticks',
  )
  const task = `sec-${card.name}-20260615`
  const batch = securityBatch({ owner: card.owner, name: card.name, repoKey: card.repoKey, task, done })

  return {
    ...withRepo(view, key, (r) => ({
      ...r,
      units: r.units.map((u, i) => (i === 0 ? { ...u, state: 'fixing', claimedBy: task, batchable: false } : u)),
      batch: { task, units: batch.units, done, released: [] },
    })),
    batches: [batch],
  }
}

// pullOpened is a card of one repository once Dependabot opened its pull request there, as
// the sweep after it reads it.
function pullOpened(card: SecurityCard): SecurityCard {
  const row = must(card.rows[0], 'row')
  const repo = repoName(row)
  const pull = securityPull({
    repo,
    number: 4242,
    url: `https://github.com/${repo}/pull/4242`,
    by: 'dependabot',
    checksState: 'running',
    title: `Bump ${card.package?.name ?? ''}`,
  })

  return {
    ...card,
    states: [{ state: 'dependabot-open', count: 1 }],
    toDo: 0,
    asks: false,
    pulls: [pull],
    rows: [
      { ...row, state: 'dependabot-open', context: { ...row.context, state: 'dependabot-open', pull }, pulls: [pull] },
    ],
  }
}

// asksApproval is card once the fix session id on its rows waits for the user's approval, as
// Go reads it from the session's ledger.
function asksApproval(card: SecurityCard, id: string): SecurityCard {
  const asks = (s: SecuritySession) => (s.id === id ? { ...s, needsYou: true, since: later } : s)

  return {
    ...card,
    sessions: card.sessions.map(asks),
    rows: card.rows.map((row) => ({
      ...row,
      sessions: row.sessions.map(asks),
      context: { ...row.context, session: row.context.session === null ? null : asks(row.context.session) },
    })),
  }
}

// snoozedIn is view once the card keyed key is snoozed whole, until until, as Go answers a
// snooze in the Level order: out of Open, and first in Snoozed.
function snoozedIn(view: SecurityView, key: string, until: string): SecurityView {
  const card = view.open.find((c) => c.key === key)
  const lists = {
    open: view.open.filter((c) => c.key !== key),
    snoozed: card === undefined ? view.snoozed : [{ ...card, snoozedUntil: until }, ...view.snoozed],
    dismissed: view.dismissed,
  }

  return {
    ...view,
    ...lists,
    badge: lists.open.length,
    asking: lists.open.filter((c) => c.asks).length,
    shown: levelShown(lists),
  }
}

// recentIn is view in the Recent order: each list's leaked secrets first, then the newest
// alert first.
function recentIn(view: SecurityView): SecurityView {
  const newest = (a: SecurityCard, b: SecurityCard) =>
    Number(b.kind === 'secret-scanning') - Number(a.kind === 'secret-scanning') || b.newestAt.localeCompare(a.newestAt)
  const one = (list: SecurityCard[]) => (list.length === 0 ? [] : [securitySection({ cards: [...list].sort(newest) })])

  return {
    ...view,
    order: 'recent',
    shown: { open: one(view.open), snoozed: one(view.snoozed), dismissed: one(view.dismissed) },
  }
}

// sessionsIn are the window's agent sessions for view: each fix's session its rows name, at
// work, as the sessions list holds them.
function sessionsIn(view: SecurityView): AgentSession[] {
  return view.open.flatMap((card) =>
    card.rows.flatMap((row) =>
      row.sessions.map((s) =>
        agentSession({
          id: s.id,
          agentSessionId: s.id,
          prompt: s.prompt,
          itemId: 0,
          repo: repoName(row),
          kind: '',
          number: 0,
          title: '',
          url: '',
          state: 'working',
          detail: '',
          stateAt: s.since,
          lastMessage: '',
          launchedAt: s.launchedAt,
        }),
      ),
    ),
  )
}

// on is the settings with Security alerts (beta) on, and toasts that show for a minute, so
// none closes on its own while a step is measured.
function on() {
  const s = settings({ toastSeconds: 60 })

  return { ...s, security: { ...s.security, enabled: true } }
}

// setUp answers the window's reads with the Security tab on and holding the bulk view, and
// its fixes' sessions at work, a snooze and a change of order with the view they leave, and
// the inbox with one item; and returns what the reads answer from, which a step changes.
// Each answer is a fresh copy, as a bound call returns freshly decoded JSON.
function setUp() {
  const view = securityViewOf(cards)
  const state = { view, sessions: sessionsIn(view) }

  platform.getSettings.mockResolvedValue(on())
  platform.getInboxSnapshot.mockImplementation(() =>
    Promise.resolve(snapshot({ reviewRequested: list([item({ id: 1, kind: 'pr', details: details() })]) })),
  )
  // answer is the view as a call answers it, which the window then holds; held is that
  // view's JSON, so a read only if the view changed answers as Go does: with no view while
  // the window holds the view as it is.
  let held = ''
  const answer = () => {
    held = JSON.stringify(state.view)

    return Promise.resolve(decoded(state.view))
  }

  platform.securityCards.mockImplementation(answer)
  platform.securityCardsIfChanged.mockImplementation((version) =>
    JSON.stringify(state.view) === held
      ? Promise.resolve({ version, view: null })
      : answer().then((view) => ({ version: view.version, view })),
  )
  platform.listSessions.mockImplementation(() => Promise.resolve(decoded(sessionsSnapshot(state.sessions))))
  platform.snoozeSecurity.mockImplementation((targets) => {
    for (const target of targets ?? []) {
      state.view = snoozedIn(state.view, target.key, '2026-06-18T09:00:00Z')
    }

    return answer()
  })
  platform.setSecuritySortOrder.mockImplementation(() => {
    state.view = recentIn(state.view)

    return answer()
  })
  platform.setSecurityLens.mockImplementation(() => {
    state.view = repoLensOf(state.view)

    return answer()
  })

  return state
}

describe('App rendering, the Security tab', () => {
  it('profiles the cards a large Security tab renders for each common update', { timeout: 120_000 }, async () => {
    const state = setUp()
    const rows = rowsOf(state.view.open)

    await renderApp({ wrapper: Profiled })
    const tab = within(await screen.findByLabelText('Views', {}, wait)).getByLabelText('Security')
    await waitFor(() => {
      expect(screen.getByTestId('security-count')).toHaveTextContent(String(cards))
    }, wait)

    // Opening the tab mounts its first page of cards and their rows, once its chunk has
    // loaded, and offers the rest.
    const open = await measure(async () => {
      await userEvent.click(tab)
      await waitFor(() => {
        expect(shownKeys()).toHaveLength(firstPage)
      }, wait)
    })

    expect(open.cardMounts).toBe(firstPage)
    expect(open.rowMounts).toBe(rowsOf(state.view.open.slice(0, firstPage)))

    // Its next page, as its end comes near or its button asks, mounts that page alone.
    const more = await measure(async () => {
      await userEvent.click(moreButton())
      await waitFor(() => {
        expect(shownKeys()).toHaveLength(2 * firstPage)
      }, wait)
    })

    expect(more.cardMounts).toBe(firstPage)

    // The rest of the list, drawn so the steps that follow measure every card.
    while (shownKeys().length < cards) {
      const drawn = shownKeys().length

      await userEvent.click(moreButton())
      await waitFor(() => {
        expect(shownKeys().length).toBeGreaterThan(drawn)
      }, wait)
    }

    expect(rowsOf(state.view.open)).toBe(rows)

    // A sweep that changed one card, by Dependabot opening its pull request on the card's
    // one repository: Go says the tab changed, and the window reads the cards again.
    const target = must(
      state.view.open.find(
        (c, i) => i >= cards / 5 && c.kind === 'dependabot' && c.rows.length === 1 && c.rows[0]?.state === 'todo',
      ),
      'a card to do on one repository',
    ).key
    const was = cardText(target)
    state.view = withCard(state.view, target, pullOpened)
    const changed = await measure(async () => {
      send('security:updated', { open: cards, cards, badge: cards, new: 0, closed: 0 })
      await waitFor(() => {
        expect(cardText(target)).not.toBe(was)
      }, wait)
    })

    expect(changed.cardMounts).toBe(0)

    // A re-read that changed nothing: the inbox's update reads the cards again, only if they
    // changed, and Go answers that they didn't.
    const reads = platform.securityCardsIfChanged.mock.calls.length
    const unchanged = await measure(async () => {
      send('inbox:updated')
      await waitFor(() => {
        expect(platform.securityCardsIfChanged.mock.calls.length).toBeGreaterThan(reads)
      }, wait)
    })

    expect(unchanged.cardMounts).toBe(0)

    // A sessions update that changes one card's: its fix's session now waits for the user's
    // approval, in the window's list of the sessions and in what Go reads of it.
    const fixing = must(
      state.view.open.find((c) => c.rows[0]?.state === 'fixing'),
      'a card with a fix at work',
    )
    const session = must(fixing.rows[0]?.sessions[0], 'a fix’s session').id
    const slot = slotText(fixing.key)
    state.sessions = state.sessions.map((s): AgentSession =>
      s.id === session ? { ...s, state: 'needs_approval', detail: 'Permission prompt', stateAt: later } : s,
    )
    state.view = withCard(state.view, fixing.key, (card) => asksApproval(card, session))
    const sessions = await measure(async () => {
      send('sessions:updated')
      await waitFor(() => {
        expect(slotText(fixing.key)).not.toBe(slot)
      }, wait)
    })

    expect(sessions.cardMounts).toBe(0)

    // A snooze from a card's own Snooze button, which Go answers with the whole view, the
    // card in Snoozed, and the toast that says so.
    const snoozed = must(state.view.open[cards / 2], 'a card in the middle').key
    const snooze = await measure(async () => {
      await userEvent.click(found(`[data-card="${snoozed}"] [data-triage] button[aria-label="Snooze for 3 days"]`))
      await waitFor(() => {
        expect(toastText()).toMatch(/^Snoozed until /)
      }, wait)
    })

    const listed = state.view.open.length
    expect(listed).toBe(cards - 1)
    expect(shownKeys()).toHaveLength(listed)
    expect(snooze.cardMounts).toBe(0)

    // Closing the toast, which changes nothing a card shows.
    const toastClosed = await measure(async () => {
      await userEvent.click(found('[role="group"][aria-label="Notification"] button[aria-label="Close"]'))
      await waitFor(() => {
        expect(toastText()).toBe('')
      }, wait)
    })

    expect(toastClosed.cardMounts).toBe(0)

    // A keystroke in the toolbar's filter, typed into the empty field: the filter's deferred
    // query catches up, the list it leaves drawn from its first page again, and the cards
    // that don't match leave it.
    await userEvent.click(found('input[aria-label="Filter alerts"]'))
    const matched = must(filterSecurity(sectionsOf(state.view, 'open'), keystroke), 'a filter')
    const matches = matched.matches
    const filter = await measure(async () => {
      await userEvent.keyboard(keystroke)
      await waitFor(() => {
        expect(shownKeys()).toHaveLength(Math.min(matches, firstPage))
      }, wait)
    })

    expect(matches).toBeGreaterThan(firstPage)
    expect(matches).toBeLessThan(listed)
    expect(filter.cardMounts).toBe(0)

    // Words match row by row, so a card of the first page the keystroke keeps but narrows to
    // its rows that match renders, and no other.
    const whole = new Set(state.view.open)
    const narrowedFirst = matched.sections
      .flatMap((s) => s.cards)
      .slice(0, firstPage)
      .filter((c) => !whole.has(c)).length

    expect(filter.cards).toBeLessThanOrEqual(compiled ? narrowedFirst : most.filter.plain)

    // Clearing the filter brings back the list's first page, mounting those of it the
    // filter hid.
    const firstKeys = state.view.shown.open.flatMap((s) => s.cards.map((c) => c.key)).slice(0, firstPage)
    const kept = new Set(matched.sections.flatMap((s) => s.cards.map((c) => c.key)).slice(0, firstPage))
    const cleared = await measure(async () => {
      await userEvent.click(found('button[aria-label="Clear the search"]'))
      await waitFor(() => {
        expect(shownKeys()).toEqual(firstKeys)
      }, wait)
    })

    expect(cleared.cardMounts).toBe(firstKeys.filter((k) => !kept.has(k)).length)

    // A change of order, Level to Recent, which Go answers with the view in its new order:
    // the list is drawn from its new first page, mounting those of it not drawn before, and
    // no card changes.
    const recent = recentIn(state.view)
      .shown.open.flatMap((s) => s.cards.map((c) => c.key))
      .slice(0, firstPage)
    const sort = await measure(async () => {
      await userEvent.click(within(found('[role="radiogroup"][aria-label="Sort alerts by"]')).getByLabelText('Recent'))
      await waitFor(() => {
        expect(shownKeys()).toEqual(recent)
      }, wait)
    })

    expect(platform.setSecuritySortOrder).toHaveBeenCalledExactlyOnceWith('recent')
    expect(sort.cardMounts).toBe(recent.filter((k) => !firstKeys.includes(k)).length)

    // A change of lens, to the repositories, which Go answers with the view in it: a
    // screenful of the repositories mounts first, then the rest of their first page, and no
    // card by fix renders as they leave.
    let firstShown = 0
    const lens = await measure(async () => {
      await userEvent.click(
        within(found('[role="radiogroup"][aria-label="Show alerts by"]')).getByLabelText('Repositories'),
      )
      await waitFor(() => {
        expect(shownKeys().every((k) => k?.startsWith('repo:') === true)).toBe(true)
      }, wait)
      firstShown = shownKeys().length
      await waitFor(() => {
        expect(shownKeys()).toHaveLength(Math.min(state.view.shown.open.flatMap((s) => s.repos).length, firstPage))
      }, wait)
    })

    const repos = state.view.shown.open.flatMap((s) => s.repos)
    expect(firstShown, 'a screenful of the repositories shows first').toBe(lensFirst)
    expect(platform.setSecurityLens).toHaveBeenCalledExactlyOnceWith('repo')
    expect(lens.repoMounts).toBe(Math.min(repos.length, firstPage))
    expect(shownKeys()).toHaveLength(Math.min(repos.length, firstPage))

    // Unfolding the biggest repository drawn, its groups' first fixes: that card alone
    // renders.
    const drawnRepos = new Set(shownKeys())
    const biggest = must(
      [...repos].filter((r) => drawnRepos.has(r.key)).sort((a, b) => b.units.length - a.units.length)[0],
      'a repository drawn',
    )
    const unfold = await measure(async () => {
      await userEvent.click(found(`[data-card="${biggest.key}"] button[data-card-title]`))
      await waitFor(() => {
        expect(found(`[data-card="${biggest.key}"] [data-units]`)).toBeInTheDocument()
      }, wait)
    })

    expect(unfold.repoMounts).toBe(0)

    // A read after a sweep that changed one repository drawn, its edge now waiting: that
    // card alone renders, every other keeping its object.
    const other = must(
      repos.find((r) => drawnRepos.has(r.key) && r.key !== biggest.key && r.edge !== 'waiting'),
      'another repository drawn',
    )
    state.view = withRepo(state.view, other.key, (r) => ({ ...r, edge: 'waiting', toDo: 0, asks: false }))
    const repoChanged = await measure(async () => {
      send('security:updated', { open: cards, cards, badge: cards, new: 0, closed: 0 })
      await waitFor(() => {
        expect(found(`[data-card="${other.key}"] [data-edge]`)).toHaveAttribute('data-edge', 'waiting')
      }, wait)
    })

    expect(repoChanged.repoMounts).toBe(0)

    // A batch's session ticking one more fix off its checklist, on a third repository drawn,
    // which follows the batch from a read before (not measured): the read after the tick
    // renders that card alone, every other card and batch keeping its object.
    const ticking = must(
      repos.find((r) => drawnRepos.has(r.key) && r.key !== biggest.key && r.key !== other.key),
      'a third repository drawn',
    ).key
    state.view = ticked(state.view, ticking, 2)
    send('security:updated', { open: cards, cards, badge: cards, new: 0, closed: 0 })
    await waitFor(() => {
      expect(found(`[data-card="${ticking}"] [data-ticks]`)).toHaveAttribute('data-ticks', '2/7')
    }, wait)
    state.view = ticked(state.view, ticking, 3)
    const tick = await measure(async () => {
      send('security:updated', { open: cards, cards, badge: cards, new: 0, closed: 0 })
      await waitFor(() => {
        expect(found(`[data-card="${ticking}"] [data-ticks]`)).toHaveAttribute('data-ticks', '3/7')
      }, wait)
    })

    expect(tick.repoMounts).toBe(0)

    // Entering select mode: the list's root is marked, which shows each card's box by style
    // alone, so no card renders.
    const select = await measure(async () => {
      await userEvent.click(found('button[data-select]'))
      await waitFor(() => {
        expect(found('section[aria-label="Security alerts"]')).toHaveAttribute('data-selecting')
      }, wait)
    })

    expect(select.repoMounts).toBe(0)

    // Ticking one card's box: that card alone renders, and the bulk bar shows.
    const chosen = must(
      repos.find((r) => drawnRepos.has(r.key) && r.key !== ticking && r.units.some((u) => u.ticked)),
      'a repository drawn with a fix to tick',
    )
    const selectTick = await measure(async () => {
      await userEvent.click(found(`[data-card="${chosen.key}"] input[data-select-card]`))
      await waitFor(() => {
        expect(found(`[data-card="${chosen.key}"] input[data-select-card]`)).toBeChecked()
        expect(found('[data-bulk-bar]')).toBeInTheDocument()
      }, wait)
    })

    expect(selectTick.repoMounts).toBe(0)

    // Leaving select mode: the list's root loses its mark, the bulk bar goes, and the card
    // ticked, unticked, renders alone.
    const selectOff = await measure(async () => {
      await userEvent.click(found('button[data-select]'))
      await waitFor(() => {
        expect(found('section[aria-label="Security alerts"]')).not.toHaveAttribute('data-selecting')
        expect(document.querySelector('[data-bulk-bar]')).toBeNull()
      }, wait)
    })

    expect(selectOff.repoMounts).toBe(0)

    // A keystroke in the toolbar's filter, by repository: the list it leaves drawn from its
    // first page again, each repository that matches narrowed to its fixes that do.
    const byRepo = must(filterRepos(sectionsOf(state.view, 'open'), keystroke), 'a filter by repository').matches
    const filterRepoStep = await measure(async () => {
      await userEvent.click(found('input[aria-label="Filter alerts"]'))
      await userEvent.keyboard(keystroke)
      await waitFor(() => {
        expect(shownKeys()).toHaveLength(Math.min(byRepo, firstPage))
      }, wait)
    })

    expect(byRepo).toBeGreaterThan(0)
    expect(byRepo).toBeLessThan(repos.length)
    await userEvent.click(found('button[aria-label="Clear the search"]'))
    await waitFor(() => {
      expect(shownKeys()).toHaveLength(Math.min(repos.length, firstPage))
    }, wait)

    // A sweep's progress as it reads on, measured last: from the first progress heard, the
    // sweep's line counts its time every second, which would add its renders to every step
    // after it. The first starts the line, and the next is measured.
    send('security:progress', securityProgress({ done: 12, total: 80 }))
    await waitFor(() => {
      expect(found('[data-sweep-progress]')).toHaveTextContent('12 of 80 repositories')
    }, wait)
    const progress = await measure(async () => {
      send('security:progress', securityProgress({ done: 13, total: 80 }))
      await waitFor(() => {
        expect(found('[data-sweep-progress]')).toHaveTextContent('13 of 80 repositories')
      }, wait)
    })

    expect(progress.cardMounts).toBe(0)

    const steps: Record<Step, Measure> = {
      open,
      more,
      changed,
      unchanged,
      sessions,
      snooze,
      toastClosed,
      filter,
      cleared,
      sort,
      lens,
      unfold,
      repoChanged,
      tick,
      select,
      selectTick,
      selectOff,
      filterRepos: filterRepoStep,
      progress,
    }

    if (compiled) {
      console.warn(
        [
          `Security render profile, ${String(cards)} cards on ${String(rows)} rows, ${String(repos.length)} repositories (cards rendered / cards mounted / rows rendered / rows mounted / repositories rendered / repositories mounted / commits / ms rendering):`,
          ...Object.entries(steps).map(
            ([step, m]) =>
              `  ${step}: ${String(m.cards)} / ${String(m.cardMounts)} / ${String(m.rows)} / ${String(m.rowMounts)} / ${String(m.repos)} / ${String(m.repoMounts)} / ${String(m.commits)} / ${String(m.ms)}`,
          ),
        ].join('\n'),
      )
    }

    // No step renders more cards of either lens than its lines of most and mostRepos allow;
    // a failure names each that did.
    const column = compiled ? 'compiled' : 'plain'
    const over = (Object.keys(steps) as Step[]).flatMap((step) => [
      ...(steps[step].cards > most[step][column]
        ? [`${step}: ${String(steps[step].cards)} cards, at most ${String(most[step][column])}`]
        : []),
      ...(steps[step].repos > mostRepos[step][column]
        ? [`${step}: ${String(steps[step].repos)} repositories, at most ${String(mostRepos[step][column])}`]
        : []),
    ])

    expect(over).toEqual([])
  })

  // The tab's own work on its data, apart from rendering, at four times the cards a large
  // account has: decoding the view a read answers (the runtime's JSON.parse of the bound
  // call's answer), keeping what didn't change of the view before (shareView), the
  // toolbar's filter over the list, its suggestions for a key, and select mode ticking every
  // repository and the bulk bar counting them. Each is what a web worker
  // could take off the main thread, and each takes a few milliseconds, against a copy of the
  // whole view to and from a worker each time (docs/performance/security-tab.md records the
  // numbers and the decision). The bounds only catch a step grown out of all proportion.
  it('times the tab’s own work on 2,000 cards', () => {
    const large = securityViewOf(2000)
    const text = JSON.stringify(large)
    const time = (run: () => unknown) => {
      const start = performance.now()

      run()

      return performance.now() - start
    }

    const parse = time(() => JSON.parse(text))
    const before = JSON.parse(text) as SecurityView
    const after = JSON.parse(text) as SecurityView
    const share = time(() => shareView(before, after))
    const filter = time(() => filterSecurity(sectionsOf(large, 'open'), 'severity:critical'))
    const suggest = time(() => securitySuggestions(large.open, 'repo:', 5))
    // The same alerts by repository: their filter, alert by alert.
    const byRepo = repoLensOf(large)
    const repoFilter = time(() => filterRepos(sectionsOf(byRepo, 'open'), 'severity:critical'))
    // Select mode at its largest: every repository's box ticked, and the bulk bar counting
    // them, which it does on each render of the tab while anything is ticked.
    const repos = repoCardsOf(sectionsOf(byRepo, 'open'))
    let selection = noSelection
    const tickAll = time(() => {
      selection = repos.reduce((s, card) => tickCard(s, card, true), noSelection)
    })
    const count = time(() => picksOf(pickedIn(repos, selection)))

    if (compiled) {
      console.warn(
        `Security tab's own work, 2,000 cards, ${(text.length / 1e6).toFixed(1)} MB of JSON (ms): parse ${parse.toFixed(1)}, ` +
          `share ${share.toFixed(1)}, filter ${filter.toFixed(1)}, suggest ${suggest.toFixed(1)}, ` +
          `filter by repository ${repoFilter.toFixed(1)}, tick all ${String(repos.length)} repositories ` +
          `${tickAll.toFixed(1)}, count them ${count.toFixed(1)}`,
      )
    }

    expect(picksOf(pickedIn(repos, selection)).repos).toBe(repos.filter((r) => r.units.some((u) => u.ticked)).length)

    for (const ms of [parse, share, filter, suggest, repoFilter, tickAll, count]) {
      expect(ms).toBeLessThan(2000)
    }
  })
})

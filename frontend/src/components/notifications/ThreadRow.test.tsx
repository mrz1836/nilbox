import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { RunRow } from '../../lib/failedRuns'
import { threadGroups } from '../../lib/githubThreads'
import { itemSessions } from '../../lib/sessions'
import type { AgentSession, FailedRun, GitHubThread, InboxItem } from '../../platform'
import { at } from '../../test/clock'
import { agents, agentSession, failedRunThread, githubThread, item, list, snapshot } from '../../test/fixtures'
import { ThreadRow } from './ThreadRow'

// Shown is what a failed run's line is shown with.
interface Shown {
  items?: InboxItem[]
  sessions?: AgentSession[]
  compact?: boolean
  branch?: string
  // madeIn is the item whose worktree the branch was made in, as Go reads it from its name.
  madeIn?: Pick<FailedRun, 'kind' | 'number'>
}

// workflowRun is a notification about a workflow run of example-repo, about no item.
function workflowRun(title: string): GitHubThread {
  return githubThread({ kind: '', number: 0, subjectType: 'CheckSuite', reason: 'ci_activity', title, state: '' })
}

// shownRow renders the one line thread makes, and returns it.
function shownRow(thread: GitHubThread) {
  const [group] = threadGroups([thread])

  if (group === undefined) {
    throw new Error('no line')
  }

  render(
    <ul>
      <ThreadRow group={group} finishing={false} reading={false} onOpen={vi.fn()} onDone={vi.fn()} />
    </ul>,
    { wrapper: at() },
  )

  return screen.getByRole('listitem')
}

describe('ThreadRow', () => {
  it('makes a workflow run that failed stand out in red', () => {
    const row = shownRow(workflowRun('CI workflow run failed for main branch'))

    expect(row).toHaveAttribute('data-tone', 'danger')
    expect(row.querySelector('.bg-danger')).not.toBeNull()
    expect(row.querySelector('button')).toHaveClass('bg-danger/6')
  })

  it('makes a security alert stand out in amber', () => {
    const row = shownRow(
      githubThread({ kind: '', number: 0, subjectType: 'RepositoryVulnerabilityAlert', title: 'A vulnerable lib' }),
    )

    expect(row).toHaveAttribute('data-tone', 'warning')
  })

  it('leaves a run that went, and a pull request, plain', () => {
    expect(shownRow(workflowRun('CI workflow run succeeded for main branch'))).not.toHaveAttribute('data-tone')
  })

  it('leaves a review request plain', () => {
    const row = shownRow(githubThread())

    expect(row).not.toHaveAttribute('data-tone')
    expect(row.querySelector('button')).toHaveClass('hover:bg-raised')
  })
})

describe('ThreadRow’s actions', () => {
  it.each([
    {
      line: 'an unread line the inbox lists',
      unread: true,
      listed: true,
      before: ['Show in inbox: Add the widget cache', 'Mark read: Add the widget cache'],
    },
    { line: 'an unread line', unread: true, listed: false, before: ['Mark read: Add the widget cache'] },
    { line: 'a read line', unread: false, listed: false, before: [] },
  ])('keeps a labelled Done last, at the edge, on $line', ({ unread, listed, before }) => {
    const [group] = threadGroups([githubThread({ unread })])

    if (group === undefined) {
      throw new Error('no line')
    }

    render(
      <ul>
        <ThreadRow
          group={group}
          finishing={false}
          reading={false}
          onOpen={vi.fn()}
          onDone={vi.fn()}
          onRead={vi.fn()}
          onShowInInbox={listed ? vi.fn() : undefined}
        />
      </ul>,
      { wrapper: at() },
    )

    const done = screen.getByRole('button', { name: 'Done: Add the widget cache' })
    const actions = done.parentElement as HTMLElement

    expect(done).toHaveTextContent('Done')
    expect(done).toHaveClass('rounded-full')
    expect(actions).toHaveClass('right-2')
    expect([...actions.querySelectorAll('button')].map((b) => b.getAttribute('aria-label'))).toEqual([
      ...before,
      'Done: Add the widget cache',
    ])
  })

  it('tells a read line from an unread one in the toolbar panel too, which lists both', () => {
    const [group] = threadGroups([githubThread({ unread: false })])

    if (group === undefined) {
      throw new Error('no line')
    }

    render(
      <ul>
        <ThreadRow group={group} compact finishing={false} reading={false} onOpen={vi.fn()} onDone={vi.fn()} />
      </ul>,
      { wrapper: at() },
    )

    expect(screen.queryByTestId('thread-unread')).not.toBeInTheDocument()
    expect(screen.getByText('Add the widget cache')).toHaveClass('font-normal')
  })
})

describe('ThreadRow on a workflow run that failed', () => {
  const title = 'CI workflow run failed for main branch'

  // fixing is a session launched to fix the run since it failed.
  const fixing = (overrides: Partial<AgentSession> = {}) =>
    agentSession({
      itemId: 0,
      kind: '',
      number: 0,
      title: 'CI failed on main',
      worktree: 'run-ci-main-20260615',
      launchedAt: '2026-06-15T11:50:00Z',
      ...overrides,
    })

  // showRun renders the failed run's line in an inbox that lists items, with sessions, and
  // returns what its actions call.
  function showRun({ items = [], sessions = [], compact = false, branch = 'main', madeIn }: Shown = {}) {
    const thread = failedRunThread(branch)
    const [group] = threadGroups([{ ...thread, failedRun: { ...thread.failedRun, ...madeIn } }])

    if (group === undefined) {
      throw new Error('no line')
    }

    const onFix = vi.fn<(row: RunRow) => void>()
    const onShowSession = vi.fn<(id: string) => void>()
    const onDone = vi.fn()

    render(
      <ul>
        <ThreadRow
          group={group}
          compact={compact}
          finishing={false}
          reading={false}
          onOpen={vi.fn()}
          onDone={onDone}
          runs={{
            snapshot: snapshot({ yours: list(items) }),
            sessions: itemSessions({ following: true, sessions }),
            agents: agents(),
            onFix,
            onShowSession,
          }}
        />
      </ul>,
      { wrapper: at() },
    )

    return { thread: group.threads[0], onFix, onShowSession, onDone }
  }

  it.each([false, true])('offers Fix before Done (in the toolbar panel: %s)', async (compact) => {
    const { thread, onFix, onDone } = showRun({ compact })
    const fix = await screen.findByRole('button', { name: `Fix: ${title}` })

    expect(fix.nextElementSibling).toBe(screen.getByRole('button', { name: `Done: ${title}` }))
    await userEvent.click(fix)
    expect(onFix).toHaveBeenCalledExactlyOnceWith({ thread, owner: null, fix: null, sessions: [] })
    expect(onDone).not.toHaveBeenCalled()
  })

  it('names the pull request the run belongs to', async () => {
    showRun({
      branch: 'fix/pool',
      items: [item({ kind: 'pr', number: 14, title: 'Add the pool', branch: 'fix/pool', isDraft: true })],
    })

    expect(await screen.findByTitle('Pull request #14: Add the pool')).toHaveTextContent('Pull request #14')
  })

  it('names the issue whose worktree its branch was made in', async () => {
    showRun({
      branch: 'worktree-issue-12',
      items: [item({ kind: 'issue', number: 12, title: 'Crash on start', branch: '' })],
      madeIn: { kind: 'issue', number: 12 },
    })

    expect(await screen.findByTitle('Issue #12: Crash on start')).toHaveTextContent('Issue #12')
  })

  it('names the pull request that fixes it, and follows the session that opened it', async () => {
    const fix = item({ kind: 'pr', number: 15, title: 'Fix the lint', branch: 'worktree-run-ci-main-20260615' })

    showRun({ items: [fix], sessions: [fixing({ state: 'working' })] })

    expect(await screen.findByTitle('Its fix, pull request #15: Fix the lint')).toBeInTheDocument()
    expect(screen.getByText(/Claude · working/)).toBeInTheDocument()
  })

  it('shows the session at it in place of a second fix', async () => {
    const session = fixing({ state: 'needs_input' })
    const { onShowSession } = showRun({ sessions: [session] })

    await userEvent.click(await screen.findByRole('button', { name: `Show the session fixing it: ${title}` }))
    expect(onShowSession).toHaveBeenCalledExactlyOnceWith(session.id)
    expect(screen.queryByRole('button', { name: `Fix: ${title}` })).not.toBeInTheDocument()
  })

  it('offers the fix again once its session ended', async () => {
    showRun({ sessions: [fixing({ state: 'ended', endedAt: '2026-06-15T11:58:00Z' })] })

    expect(await screen.findByRole('button', { name: `Fix: ${title}` })).toBeEnabled()
    expect(screen.getByText(/Claude · ended/)).toBeInTheDocument()
  })

  it('offers no fix where the list knows nothing of failed runs', () => {
    shownRow(failedRunThread())

    expect(screen.queryByRole('button', { name: `Fix: ${title}` })).not.toBeInTheDocument()
  })
})

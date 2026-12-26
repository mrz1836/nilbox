import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { threadGroups } from '../../lib/githubThreads'
import type { GitHubThread } from '../../platform'
import { at } from '../../test/clock'
import { githubThread } from '../../test/fixtures'
import { ThreadRow } from './ThreadRow'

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

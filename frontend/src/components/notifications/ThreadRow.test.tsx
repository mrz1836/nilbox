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

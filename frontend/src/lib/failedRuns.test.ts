import { describe, expect, it } from 'vitest'

import type { AgentSession, InboxItem } from '../platform'
import { agentSession, failedRunThread, githubThread, item, list, prompt, snapshot } from '../test/fixtures'
import { moreJobsText, pullsText, runPrompts, runRow } from './failedRuns'
import { threadGroups } from './githubThreads'
import { itemSessions } from './sessions'

// rowFor is what the line of thread shows, in an inbox that lists items, with sessions.
function rowFor(thread = failedRunThread(), items: InboxItem[] = [], sessions: AgentSession[] = []) {
  const [group] = threadGroups([thread])

  if (group === undefined) {
    throw new Error('no line')
  }

  return runRow(group, {
    snapshot: snapshot({ yours: list(items) }),
    sessions: itemSessions({ following: true, sessions }),
  })
}

// fixing is a session launched to fix CI's failure on main after its notification came.
function fixing(overrides: Partial<AgentSession> = {}): AgentSession {
  return agentSession({
    itemId: 0,
    kind: '',
    number: 0,
    title: 'CI failed on main',
    worktree: 'run-ci-main-20260615',
    launchedAt: '2026-06-15T11:50:00Z',
    ...overrides,
  })
}

describe('runRow', () => {
  it('relates a run to the pull request on its branch', () => {
    const pull = item({ id: 9, kind: 'pr', number: 14, branch: 'fix/pool' })

    expect(rowFor(failedRunThread('fix/pool'), [pull])?.owner).toEqual(pull)
    expect(rowFor(failedRunThread('fix/pool', { owner: 'Acme-Org' }), [pull])?.owner).toEqual(pull)
  })

  it('relates a run to the issue whose worktree its branch was made in', () => {
    const issue = item({ id: 9, kind: 'issue', number: 12, branch: '' })
    const thread = failedRunThread('worktree-issue-12')
    const run = { ...thread.failedRun, kind: 'issue' as const, number: 12 }

    expect(rowFor({ ...thread, failedRun: run }, [issue])?.owner).toEqual(issue)

    // The pull request opened from that branch comes first: it is where the run is.
    const pull = item({ id: 10, kind: 'pr', number: 14, branch: 'worktree-issue-12' })

    expect(rowFor({ ...thread, failedRun: run }, [issue, pull])?.owner).toEqual(pull)
  })

  it.each([
    ['another branch', { branch: 'fix/pools' }],
    ['the branch in another case', { branch: 'Fix/Pool' }],
    ['another repository', { branch: 'fix/pool', repo: 'acme-org/other-repo' }],
    ['a fork’s branch of the same name', { branch: 'fix/pool', isCrossRepository: true }],
  ])('relates it to no pull request on %s', (_, overrides) => {
    expect(rowFor(failedRunThread('fix/pool'), [item({ kind: 'pr', number: 14, ...overrides })])?.owner).toBeNull()
  })

  it('finds the session fixing it, and the pull request that session opened', () => {
    const session = fixing()
    const pull = item({ id: 9, kind: 'pr', number: 15, branch: 'worktree-run-ci-main-20260615' })
    const row = rowFor(failedRunThread(), [pull], [session])

    expect(row?.sessions).toEqual([session])
    expect(row?.fix).toEqual(pull)
    expect(row?.owner).toBeNull()
  })

  it.each([
    ['an earlier failure’s', { launchedAt: '2026-06-15T10:00:00Z' }],
    ['another failure’s', { title: 'Release failed on v1.4.3' }],
    ['another repository’s', { repo: 'acme-org/other-repo' }],
    ['a pull request’s', { kind: 'pr' as const, number: 7 }],
  ])('leaves out a session that is %s', (_, overrides) => {
    expect(rowFor(failedRunThread(), [], [fixing(overrides)])?.sessions).toEqual([])
  })

  it('shows nothing of a line about anything else', () => {
    expect(rowFor(githubThread())).toBeNull()
  })

  it('relates a run to nothing before the inbox loads', () => {
    const [group] = threadGroups([failedRunThread()])

    expect(group && runRow(group, { snapshot: null, sessions: new Map() })).toMatchObject({ owner: null, fix: null })
  })
})

describe('runPrompts', () => {
  it('lists the prompts for failed runs alone, the starter first', () => {
    const mine = prompt({ id: 2, nickname: 'A fix of mine', appliesTo: 'repo', failedRun: true })
    const starter = prompt({ id: 3, nickname: 'Fix failed run', starterKey: 'fix-failed-run', failedRun: true })
    const upgrade = prompt({ id: 4, nickname: 'Upgrade deps', appliesTo: 'repo' })

    expect(runPrompts([upgrade, mine, starter]).map((p) => p.id)).toEqual([3, 2])
  })
})

describe('the words', () => {
  it('counts the jobs left out, and names pull requests', () => {
    expect(moreJobsText(5, 5)).toBe('')
    expect(moreJobsText(6, 5)).toBe('and 1 more job')
    expect(moreJobsText(9, 5)).toBe('and 4 more jobs')
    expect(pullsText([14, 15])).toBe('#14 and #15')
  })
})

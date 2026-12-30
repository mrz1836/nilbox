// The failed workflow runs GitHub notifies of: which pull request or issue in the inbox a
// run belongs to, and the sessions launched to fix it. Everything here is worked out from what
// the window already holds, so a list of failed runs asks GitHub nothing; only the dialog that
// fixes one looks the run up.

import type { AgentInfo, AgentSession, FailedRun, GitHubThread, InboxItem, InboxSnapshot, Prompt } from '../platform'
import { counted, joinList } from './format'
import type { ThreadGroup } from './githubThreads'
import { itemKey } from './itemWorktrees'
import { weakCache } from './query'
import { inboxLists } from './triage'

// fixRunStarter is the starter prompt that fixes a failed run, by its key.
const fixRunStarter = 'fix-failed-run'

// worktreePrefix starts the branch every worktree the app makes is on, before its name.
const worktreePrefix = 'worktree-'

// RunRow is what a failed run's line shows beyond its notification.
export interface RunRow {
  thread: GitHubThread
  // owner is the pull request or the issue in the inbox the run belongs to, where it is
  // fixed, or null; and fix the pull request a session that fixes it opened, or null.
  owner: InboxItem | null
  fix: InboxItem | null
  // sessions are the sessions launched to fix it since it failed, newest first.
  sessions: readonly AgentSession[]
}

// RunRows is what the lists of notifications know and do about failed runs.
export interface RunRows {
  // snapshot is the inbox, or null until it loads, and sessions its agent sessions by
  // itemKey, a repository's own under number 0 (itemSessions).
  snapshot: InboxSnapshot | null
  sessions: ReadonlyMap<string, readonly AgentSession[]>
  agents: readonly AgentInfo[]
  // onFix opens the dialog that fixes a run, and onShowSession brings the terminal tab of a
  // session that fixes one forward.
  onFix: (row: RunRow) => void
  onShowSession: (sessionId: string) => void
}

// RunIndex finds the inbox's items a branch belongs to: each by its itemKey, and each pull
// request by the branch of its own repository it is on (branchKey).
interface RunIndex {
  items: ReadonlyMap<string, InboxItem>
  branches: ReadonlyMap<string, InboxItem>
}

// branchKey identifies a repository's branch: the repository ignoring case, the branch not.
function branchKey(repo: string, branch: string): string {
  return `${repo.toLowerCase()}\u0000${branch}`
}

// indexOf indexes the inbox for the failed runs' lines, once for each snapshot of it. A fork's
// pull request is on a branch of the fork, whose name says nothing about the repository's own.
const indexOf = weakCache((snapshot: InboxSnapshot): RunIndex => {
  const items = new Map<string, InboxItem>()
  const branches = new Map<string, InboxItem>()

  for (const list of inboxLists) {
    for (const item of snapshot[list].items) {
      items.set(itemKey(item.repo, item.number), item)

      if (item.kind === 'pr' && item.branch !== '' && !item.isCrossRepository) {
        branches.set(branchKey(item.repo, item.branch), item)
      }
    }
  }

  return { items, branches }
})

// noItems is the index before the inbox loads.
const noItems: RunIndex = { items: new Map(), branches: new Map() }

// runOwner is the inbox's item a failed run on repo belongs to: the pull request on the
// branch it ran on, else the pull request or issue whose worktree the branch was made in,
// else null.
function runOwner(index: RunIndex, repo: string, run: FailedRun): InboxItem | null {
  const pull = index.branches.get(branchKey(repo, run.branch))

  if (pull !== undefined) {
    return pull
  }

  return run.number > 0 ? (index.items.get(itemKey(repo, run.number)) ?? null) : null
}

// runSessions are the sessions launched to fix a failed run, newest first: a repository's own,
// titled with what failed, launched since its notification came, so an earlier failure's
// says nothing of this one.
function runSessions(
  byItem: ReadonlyMap<string, readonly AgentSession[]>,
  thread: GitHubThread,
): readonly AgentSession[] {
  const failedAt = Date.parse(thread.updatedAt)

  return (byItem.get(itemKey(`${thread.owner}/${thread.name}`, 0)) ?? []).filter(
    (s) => s.title === thread.failedRun.title && Date.parse(s.launchedAt) >= failedAt,
  )
}

// runRow is what a line shows of the failed run it is about, or null for a line about
// anything else. The pull request a fix opened is found, once the inbox holds it, by the
// branch of the worktree its session was launched in.
export function runRow(group: ThreadGroup, runs: Pick<RunRows, 'snapshot' | 'sessions'>): RunRow | null {
  const [thread] = group.threads

  if (thread === undefined || thread.failedRun.workflow === '' || group.repo === '') {
    return null
  }

  const index = runs.snapshot === null ? noItems : indexOf(runs.snapshot)
  const sessions = runSessions(runs.sessions, thread)
  const fixes = sessions.map((s) => index.branches.get(branchKey(group.repo, `${worktreePrefix}${s.worktree}`)))

  return {
    thread,
    owner: runOwner(index, group.repo, thread.failedRun),
    fix: fixes.find((f) => f !== undefined) ?? null,
    sessions,
  }
}

// runPrompts are the library's prompts for failed runs, the app's own starter first, then the
// user's by nickname.
export function runPrompts(library: readonly Prompt[]): Prompt[] {
  const rank = (p: Prompt) => (p.starterKey === fixRunStarter ? 0 : 1)

  return library.filter((p) => p.failedRun).sort((a, b) => rank(a) - rank(b) || a.nickname.localeCompare(b.nickname))
}

// moreJobsText counts the failed jobs a run's list leaves out, '' for none.
export function moreJobsText(total: number, shown: number): string {
  return total > shown ? `and ${counted(total - shown, 'more job', 'more jobs')}` : ''
}

// pullsText names the pull requests a run is for, as in "#14 and #15".
export function pullsText(pulls: readonly number[]): string {
  return joinList(pulls.map((n) => `#${String(n)}`))
}

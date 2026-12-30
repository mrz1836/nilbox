// What a worktree's own fields say of it: what runs in it, what holds it, and what removing it
// would lose. The first paint loads these for the menu bar's counts and the toolbar's filter,
// so the page's words and marks (lib/worktreeParts) load with the Worktrees page.

import type { Worktree, WorktreeSession } from '../platform'
import { joinList } from './format'

// running reports a worktree something runs in: a process, or a live agent session that
// holds it by its lock.
export function running(wt: Worktree): boolean {
  return wt.inUse.length > 0 || wt.stage === 'in-use'
}

// leftovers are the processes left behind in a worktree that Stop it ends: detached ones the
// backend says it can stop (canStop).
export function leftovers(wt: Worktree): readonly WorktreeSession[] {
  return wt.inUse.filter((s) => s.canStop)
}

// leftoverNames names them, each with its pid: "bash (pid 75083) and node (pid 75090)".
export function leftoverNames(wt: Worktree): string {
  return joinList(leftovers(wt).map((s) => `${s.command} (pid ${String(s.pid)})`))
}

// byHand reports a worktree someone locked by hand, which the app never unlocks.
export function byHand(wt: Worktree): boolean {
  return wt.locked && !wt.agentLock
}

// onlyMissing reports a worktree whose only uncommitted changes are files missing from its
// folder that its last commit has as they were (git's " D"), as a removal that stopped
// partway leaves them: removing it loses none of them, so it counts as clean, and Remove…,
// Clean up, and the automatic cleanup take it (the backend's canRemove and stage say so).
export function onlyMissing(wt: Worktree): boolean {
  return wt.dirtyCount > 0 && wt.missingCount === wt.dirtyCount
}

// uncommitted is how many of a worktree's files removing it would discard: its uncommitted
// files, counting untracked ones, but none when they're only missing from its folder.
export function uncommitted(wt: Worktree): number {
  return onlyMissing(wt) ? 0 : wt.dirtyCount
}

// unpushedKnown is how many commits on a worktree aren't on GitHub, or 0 when every one is
// (by its commit ID, at its pull request's head, or as an identical copy: onGitHub), or
// when they couldn't be counted.
export function unpushedKnown(wt: Worktree): number {
  return wt.unpushed > 0 && !wt.onGitHub ? wt.unpushed : 0
}

// unpushedUnknown reports a linked worktree whose commits couldn't be checked against
// GitHub, which is never counted as on GitHub.
export function unpushedUnknown(wt: Worktree): boolean {
  return !wt.main && !wt.prunable && wt.unpushed < 0 && !wt.onGitHub
}

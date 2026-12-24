import { useEffect, useEffectEvent, useReducer, useRef, useState, type RefObject } from 'react'

import {
  cleanUpFinishedWorktrees,
  cleanUpWorktree,
  clearCleanups,
  deleteBranches,
  forceRemoveWorktree,
  listWorktrees,
  pruneWorktrees,
  recentCleanups,
  removeAllCleanWorktrees,
  removeWorktree,
  stopDetached,
  unlockWorktree,
  type BranchPick,
  type BranchResult,
  type RemoveResult,
  type Worktree,
  type WorktreePick,
  type WorktreeCleanup,
  type WorktreeRepo,
  type WorktreesProgress,
  type WorktreesSnapshot,
} from '../platform'
import { counted } from './format'
import { sentence } from './update'
import { useMutation } from './useMutation'
import { useOn } from './useOn'
import { useQuery } from './useQuery'
import { leftoverNames, leftovers } from './worktreeParts'
import { branchSummary, bulkSummary, failedSummary, shortName, singleSummary, type Summary } from './worktreeSummary'

export interface WorktreesOptions {
  // clock returns the current time for the last-commit ages. Keep it stable across renders.
  clock?: () => Date
  // reloadKey lists again whenever it changes, such as after an automatic cleanup.
  reloadKey?: number
  // onSnapshot is told about each listing, so the window can count what needs a look.
  onSnapshot?: (snapshot: WorktreesSnapshot) => void
  // focusHistory scrolls to the recently cleaned-up list once it loads, as when a
  // cleanup toast's View opens the view. Each time it is set again, the list is scrolled
  // to again.
  focusHistory?: boolean
  // onSummary is told what each change did, or why it failed, as it finishes, so the
  // window can confirm it where the user will see it.
  onSummary?: (summary: Summary) => void
}

// Target is a worktree a bulk action offers to take, in its repository.
export interface Target {
  repoPath: string
  worktree: Worktree
}

// Confirmation is the destructive action waiting for the user's yes: removing, force
// removing, or cleaning up one worktree; removing every clean one or cleaning up every
// finished one, from the targets listed; or deleting the clones' merged branches, which
// the dialog looks up itself.
export type Confirmation =
  | { kind: 'remove' | 'force' | 'cleanUp'; repoPath: string; worktree: Worktree }
  | { kind: 'all' | 'finished'; targets: Target[] }
  | { kind: 'merged' }

// Choice is what the user ticked in a confirmation: the branches to delete with one
// worktree, the worktrees a bulk action takes (each with its branches), or the merged
// branches to delete.
export interface Choice {
  branches?: string[]
  picks?: WorktreePick[]
  branchPicks?: BranchPick[]
}

// Bulk is the outcome of a bulk action, with the words to report it in.
export interface Bulk {
  results: RemoveResult[]
  // noun names what the action worked on, such as "clean worktree".
  noun: string
  // verb is what was done to them, such as "Removed".
  verb: string
}

// WorkKind is a change the view makes: to one worktree, to one repository, or in bulk.
export type WorkKind = 'remove' | 'force' | 'cleanUp' | 'unlock' | 'stop' | 'prune' | 'all' | 'finished' | 'merged'

// Working is a change under way, as the view shows it until the listing after it lands:
// what it is, what it says it is doing, the worktrees or the repository it works on, and
// how far it has got.
export interface Working {
  kind: WorkKind
  // text says what the change is doing, as in "Removing example-repo/pr-7…".
  text: string
  // doing and done are what each worktree it takes shows while it runs ("Removing…") and
  // once it is done, while the list is read again ("Removed").
  doing: string
  done: string
  // paths are the worktrees it takes, and repo the repository it works on, for a prune.
  paths: readonly string[]
  repo: string
  // listing reports the change done, and the list being read again to show it.
  listing: boolean
  // left are the worktrees a bulk action took and left in place, by path, each with why,
  // as it reported it ('' when it gave no reason).
  left: ReadonlyMap<string, string>
}

// RowWork is what a worktree shows of a change taking it: under way, done, or left in
// place by a bulk action, with the words to say so, and for one left in place, the
// sentence that says why, or ''.
export interface RowWork {
  state: 'doing' | 'done' | 'left'
  text: string
  reason: string
}

// WorktreeErrors looks up a single action's failure, which shows inline under the
// worktree or the repository it was on.
export interface WorktreeErrors {
  // worktree is the failure on the worktree at path, or ''.
  worktree: (path: string) => string
  // repo is the failure on the repository at path, such as a prune, or ''.
  repo: (path: string) => string
}

// WorktreesState is the worktrees as the view shows them, and what can be done to them.
export interface WorktreesState {
  // snapshot is the latest listing, or null until the first one arrives.
  snapshot: WorktreesSnapshot | null
  // repos are the listed repositories, none until the first listing arrives.
  repos: readonly WorktreeRepo[]
  // listing numbers the listings that have arrived, 0 before the first. It changes with
  // each, so what was read for one listing (useWorktreeDetails) is dropped at the next.
  listing: number
  // now is when the listing arrived, or when the view opened until then; the ages are
  // measured against it.
  now: Date
  // history is the recently cleaned-up worktrees, or null until they have loaded.
  history: readonly WorktreeCleanup[] | null
  // historyRef goes on the recently cleaned-up list, which focusHistory scrolls to.
  historyRef: RefObject<HTMLElement | null>
  // loading reports a listing that holds the actions: the first one, or one asked for
  // here, by Refresh or after a change.
  loading: boolean
  // checking reports any listing under way, a quiet one after a background sweep or as
  // the page opens included, and progress how far it has got, or null before it first
  // says, or while none runs.
  checking: boolean
  progress: WorktreesProgress | null
  // disabled holds the actions while a change, or a listing that holds them, runs.
  disabled: boolean
  // working is the change under way, until the listing after it lands, or null.
  working: Working | null
  // workOn says what the worktree at path shows of the change under way, or null when the
  // change doesn't take it.
  workOn: (path: string) => RowWork | null
  // clearing reports the recently cleaned-up list being cleared.
  clearing: boolean
  // loadError is why the latest listing failed, or ''.
  loadError: string
  // error is the failure that holds up the whole view: a bulk action's, else the
  // listing's, or ''.
  error: string
  // clearError is why the history could not be cleared, or ''.
  clearError: string
  errors: WorktreeErrors
  // notice says what the latest single change did, or null.
  notice: Summary | null
  // bulk is the outcome of the latest bulk action, or null.
  bulk: Bulk | null
  // confirmation is the destructive action waiting for the user's yes, or null.
  confirmation: Confirmation | null
  // cleanCount and finishedCount are how many worktrees each bulk action would take.
  cleanCount: number
  finishedCount: number
  // refresh lists again now.
  refresh: () => void
  // branchResults is the outcome of the latest deletion of merged branches, or null.
  branchResults: BranchResult[] | null
  // unlock, stop, and prune make one change at once; askRemove, askForceRemove, askCleanUp,
  // askRemoveAllClean, askCleanUpFinished, and askCleanUpMerged wait for confirm, with
  // what the user ticked, or cancel.
  askRemove: (repo: WorktreeRepo, worktree: Worktree) => void
  askForceRemove: (repo: WorktreeRepo, worktree: Worktree) => void
  askCleanUp: (repo: WorktreeRepo, worktree: Worktree) => void
  unlock: (repo: WorktreeRepo, worktree: Worktree) => void
  stop: (repo: WorktreeRepo, worktree: Worktree) => void
  prune: (repo: WorktreeRepo) => void
  askRemoveAllClean: () => void
  askCleanUpFinished: () => void
  askCleanUpMerged: () => void
  confirm: (choice: Choice) => void
  cancel: () => void
  // clearHistory forgets the recently cleaned-up worktrees.
  clearHistory: () => void
  // dismiss puts away what the latest change did.
  dismiss: () => void
}

// Failure is a single action that failed, kept with where it failed. A repository's main
// worktree shares the repository's path, so scope tells the two apart.
interface Failure {
  scope: 'worktree' | 'repo'
  path: string
  message: string
}

// State is what the view reports and holds besides the listings and the writes.
interface State {
  failure: Failure | null
  notice: Summary | null
  bulk: Bulk | null
  branchResults: BranchResult[] | null
  confirmation: Confirmation | null
  working: Working | null
  // refreshing is a listing asked for here, by Refresh or after a change, which holds the
  // actions while it runs, as the first listing does. A listing after a background sweep
  // (reloadKey) runs quietly.
  refreshing: boolean
}

type Action =
  | { type: 'reset' }
  | { type: 'changed'; notice: Summary }
  | { type: 'failed'; failure: Failure }
  | { type: 'bulkDone'; bulk: Bulk }
  | { type: 'branchesDone'; results: BranchResult[] }
  | { type: 'ask'; confirmation: Confirmation }
  | { type: 'cancel' }
  | { type: 'refreshing' }
  | { type: 'refreshed' }
  | { type: 'working'; work: Work }
  | { type: 'worked'; left: ReadonlyMap<string, string> }
  | { type: 'idle' }

const initialState: State = {
  failure: null,
  notice: null,
  bulk: null,
  branchResults: null,
  confirmation: null,
  working: null,
  refreshing: false,
}

// Work is a change about to start, as the view will show it.
type Work = Omit<Working, 'listing' | 'left'>

// noneLeft is a change that left nothing in place, shared so it stays the same object.
const noneLeft: ReadonlyMap<string, string> = new Map()

// workWords are what each kind of change says it is doing, and has done.
const workWords: Readonly<Record<WorkKind, { doing: string; done: string }>> = {
  remove: { doing: 'Removing', done: 'Removed' },
  force: { doing: 'Force removing', done: 'Force removed' },
  cleanUp: { doing: 'Cleaning up', done: 'Cleaned up' },
  unlock: { doing: 'Unlocking', done: 'Unlocked' },
  stop: { doing: 'Stopping what was left in', done: 'Stopped' },
  prune: { doing: 'Pruning', done: 'Pruned' },
  all: { doing: 'Removing', done: 'Removed' },
  finished: { doing: 'Cleaning up', done: 'Cleaned up' },
  merged: { doing: 'Deleting', done: 'Deleted' },
}

// work describes a change of kind on what, the worktrees at paths or the repository repo.
function work(kind: WorkKind, what: string, paths: readonly string[], repo = ''): Work {
  const words = workWords[kind]

  return {
    kind,
    text: `${words.doing} ${what}…`,
    doing: kind === 'stop' ? 'Stopping…' : `${words.doing}…`,
    done: words.done,
    paths,
    repo,
  }
}

// rowWork is what the worktree at path shows of working, or null when it doesn't take it.
// One left in place says why, as the action reported it: "Left in place: the worktree
// changed since it was checked; refresh and try again."
function rowWork(working: Working | null, path: string): RowWork | null {
  if (working === null || !working.paths.includes(path)) {
    return null
  }

  if (!working.listing) {
    return { state: 'doing', text: working.doing, reason: '' }
  }

  const left = working.left.get(path)

  if (left === undefined) {
    return { state: 'done', text: working.done, reason: '' }
  }

  return { state: 'left', text: 'Left in place', reason: left === '' ? '' : sentence(`Left in place: ${left}`) }
}

// reducer applies an action to the state. Every change, bulk action, and refresh starts
// with reset, so only the outcome of the latest one shows.
function reducer(state: State, action: Action): State {
  switch (action.type) {
    case 'reset':
      return { ...state, failure: null, notice: null, bulk: null, branchResults: null }
    case 'changed':
      return { ...state, notice: action.notice }
    case 'failed':
      return { ...state, failure: action.failure }
    case 'bulkDone':
      return { ...state, bulk: action.bulk }
    case 'branchesDone':
      return { ...state, branchResults: action.results }
    case 'ask':
      return { ...state, confirmation: action.confirmation }
    case 'cancel':
      return { ...state, confirmation: null }
    case 'refreshing':
      return { ...state, refreshing: true }
    case 'refreshed':
      return { ...state, refreshing: false }
    case 'working':
      return { ...state, working: { ...action.work, listing: false, left: noneLeft } }
    case 'worked':
      return state.working === null
        ? state
        : { ...state, working: { ...state.working, listing: true, left: action.left } }
    case 'idle':
      return { ...state, working: null }
  }
}

function systemClock(): Date {
  return new Date()
}

// failureAt is the message of failure when it was on the scope and path given, or ''.
function failureAt(failure: Failure | null, scope: Failure['scope'], path: string): string {
  return failure !== null && failure.scope === scope && failure.path === path ? failure.message : ''
}

// targetsOf lists the worktrees a bulk action offers to take: those take keeps.
function targetsOf(repos: readonly WorktreeRepo[], take: (wt: Worktree) => boolean): Target[] {
  return repos.flatMap((repo) => repo.worktrees.filter(take).map((worktree) => ({ repoPath: repo.path, worktree })))
}

// useWorktrees lists the git worktrees of every clone under the clone root, with the
// worktrees cleaned up recently, and makes the changes the view offers. It lists when it
// mounts, when refresh is called, and when reloadKey changes, never on a timer of its own:
// a listing runs git in every clone. After each change it lists again, so the view shows
// what git now reports.
export function useWorktrees({
  clock = systemClock,
  reloadKey = 0,
  onSnapshot,
  focusHistory = false,
  onSummary,
}: WorktreesOptions = {}): WorktreesState {
  // listing is the worktrees as git reports them, with when the listing arrived, which
  // the ages are measured against.
  const listing = useQuery(() => listWorktrees().then((snapshot) => ({ snapshot, at: clock() })), [reloadKey])
  // cleanups are the recently cleaned-up worktrees.
  const cleanups = useQuery(() => recentCleanups(), [reloadKey], {
    log: 'could not read the recently cleaned-up worktrees',
  })
  const [opened] = useState(clock)
  const [state, dispatch] = useReducer(reducer, initialState)
  const changer = useMutation((change: () => Promise<Summary>) => change())
  const bulker = useMutation((action: () => Promise<RemoveResult[]>) => action())
  const brancher = useMutation((picks: BranchPick[]) => deleteBranches(picks))
  const clearer = useMutation(() => clearCleanups())
  const historyRef = useRef<HTMLElement>(null)
  // focused records that focusHistory has scrolled since it was set, so later listings
  // stay put.
  const focused = useRef(false)
  const snapshot = listing.data?.snapshot ?? null
  // arrived is the latest listing counted, and how many have arrived with it. Each answer
  // is a new object, so a new listing is a new answer; a listing that fails keeps the last.
  // Setting state while rendering, as React suggests for state that follows a changed
  // value, counts it without an extra render.
  const [arrived, setArrived] = useState({ data: listing.data, n: 0 })

  if (arrived.data !== listing.data) {
    setArrived({ data: listing.data, n: arrived.n + 1 })
  }

  const listings = arrived.data === listing.data ? arrived.n : arrived.n + 1
  const repos = snapshot?.repos ?? []
  const history = cleanups.data ?? null
  const loading = state.refreshing || (listing.data === undefined && listing.error === '')
  const busy = changer.pending || bulker.pending || brancher.pending
  const checking = listing.pending
  // heard is the latest progress the listing under way told; what an earlier listing
  // told is dropped once it ends, so the next starts from nothing.
  const [heard, setHeard] = useState<WorktreesProgress | null>(null)
  const [wasChecking, setWasChecking] = useState(checking)

  if (wasChecking !== checking) {
    setWasChecking(checking)

    if (!checking) {
      setHeard(null)
    }
  }

  useOn('worktrees:progress', (progress) => {
    setHeard(progress)
  })

  // Each listing is reported, to the latest onSnapshot, so a new callback never lists
  // again.
  const report = useEffectEvent((next: WorktreesSnapshot) => {
    onSnapshot?.(next)
  })

  useEffect(() => {
    if (listing.data !== undefined) {
      report(listing.data.snapshot)
    }
  }, [listing.data])

  useEffect(() => {
    if (!focusHistory) {
      focused.current = false

      return
    }

    if (!focused.current && history !== null && history.length > 0) {
      focused.current = true
      historyRef.current?.scrollIntoView({ block: 'start' })
    }
  }, [focusHistory, history])

  const reload = async () => {
    dispatch({ type: 'refreshing' })
    void cleanups.refetch()
    await listing.refetch()
    dispatch({ type: 'refreshed' })
  }

  const resetMessages = () => {
    dispatch({ type: 'reset' })
    bulker.reset()
    brancher.reset()
    clearer.reset()
  }

  const clearHistory = async () => {
    resetMessages()

    if ((await clearer.run()).ok) {
      cleanups.set(() => [])
    }
  }

  // run performs one change, shown as doing, then lists again. The change returns what it
  // did; a failure is kept with where it happened, and failed names the change for its
  // report.
  const run = async (
    scope: Failure['scope'],
    path: string,
    failed: string,
    doing: Work,
    change: () => Promise<Summary>,
  ) => {
    resetMessages()
    dispatch({ type: 'working', work: doing })

    const result = await changer.run(change)

    if (result.ok) {
      dispatch({ type: 'changed', notice: result.data })
      onSummary?.(result.data)
      dispatch({ type: 'worked', left: noneLeft })
      await reload()
    } else {
      dispatch({ type: 'failed', failure: { scope, path, message: result.error } })
      onSummary?.(failedSummary(failed, result.error))
    }

    dispatch({ type: 'idle' })
  }

  // single makes one confirmed change to one worktree, with the branches ticked.
  const single = (confirmation: Extract<Confirmation, { repoPath: string }>, branches: string[]) => {
    const { repoPath, worktree: wt } = confirmation
    const name = shortName(wt.displayPath)
    const failed = `Couldn’t ${confirmation.kind === 'cleanUp' ? 'clean up' : 'remove'} ${name}`

    void run('worktree', wt.path, failed, work(confirmation.kind, name, [wt.path]), async () => {
      switch (confirmation.kind) {
        case 'remove':
          return singleSummary('Removed', wt, await removeWorktree(repoPath, wt.path, branches))
        case 'force':
          return singleSummary('Force removed', wt, await forceRemoveWorktree(repoPath, wt.path, branches))
        default:
          return singleSummary('Cleaned up', wt, await cleanUpWorktree(repoPath, wt.path, branches))
      }
    })
  }

  // runBranches deletes the merged branches ticked, reports each outcome, and lists again.
  const runBranches = async (picks: BranchPick[]) => {
    resetMessages()
    dispatch({ type: 'working', work: work('merged', counted(picks.length, 'merged branch', 'merged branches'), []) })

    const result = await brancher.run(picks)

    if (result.ok) {
      dispatch({ type: 'branchesDone', results: result.data })
      onSummary?.(branchSummary(result.data))
      dispatch({ type: 'worked', left: noneLeft })
      await reload()
    } else {
      onSummary?.(failedSummary('Couldn’t delete the branches', result.error))
    }

    dispatch({ type: 'idle' })
  }

  // runBulk performs a bulk action, shown as doing, and reports each worktree's outcome;
  // failed names the action for a report of its failure.
  const runBulk = async (
    action: () => Promise<RemoveResult[]>,
    doing: Work,
    noun: string,
    verb: string,
    failed: string,
  ) => {
    resetMessages()
    dispatch({ type: 'working', work: doing })

    const result = await bulker.run(action)

    if (result.ok) {
      dispatch({ type: 'bulkDone', bulk: { results: result.data, noun, verb } })
      onSummary?.(bulkSummary(result.data, noun, verb))
      dispatch({ type: 'worked', left: new Map(result.data.filter((r) => !r.removed).map((r) => [r.path, r.reason])) })
      await reload()
    } else {
      onSummary?.(failedSummary(failed, result.error))
    }

    dispatch({ type: 'idle' })
  }

  // bulkWork describes a bulk action of kind on picks, the worktrees it takes, named noun.
  const bulkWork = (kind: WorkKind, picks: readonly WorktreePick[], noun: string): Work =>
    work(
      kind,
      counted(picks.length, noun, `${noun}s`),
      picks.map((p) => p.path),
    )

  const cleanCount = snapshot?.cleanCount ?? 0
  const finishedCount = snapshot?.finishedCount ?? 0

  return {
    snapshot,
    repos,
    listing: listings,
    now: listing.data?.at ?? opened,
    history,
    historyRef,
    loading,
    checking,
    progress: checking ? heard : null,
    disabled: busy || loading,
    working: state.working,
    workOn: (path) => rowWork(state.working, path),
    clearing: clearer.pending,
    loadError: listing.error,
    error: bulker.error !== '' ? bulker.error : brancher.error !== '' ? brancher.error : listing.error,
    clearError: clearer.error,
    errors: {
      worktree: (path) => failureAt(state.failure, 'worktree', path),
      repo: (path) => failureAt(state.failure, 'repo', path),
    },
    notice: state.notice,
    bulk: state.bulk,
    branchResults: state.branchResults,
    confirmation: state.confirmation,
    cleanCount,
    finishedCount,
    refresh: () => {
      resetMessages()
      void reload()
    },
    askRemove: (repo, wt) => {
      dispatch({ type: 'ask', confirmation: { kind: 'remove', repoPath: repo.path, worktree: wt } })
    },
    askForceRemove: (repo, wt) => {
      dispatch({ type: 'ask', confirmation: { kind: 'force', repoPath: repo.path, worktree: wt } })
    },
    askCleanUp: (repo, wt) => {
      dispatch({ type: 'ask', confirmation: { kind: 'cleanUp', repoPath: repo.path, worktree: wt } })
    },
    unlock: (repo, wt) => {
      const name = shortName(wt.displayPath)

      void run('worktree', wt.path, `Couldn’t unlock ${name}`, work('unlock', name, [wt.path]), async () => {
        await unlockWorktree(repo.path, wt.path)

        return {
          title: `Unlocked ${shortName(wt.displayPath)}`,
          detail: 'The lock its ended session left was released, so it can be removed.',
          tone: 'success',
        }
      })
    },
    stop: (repo, wt) => {
      const name = shortName(wt.displayPath)
      const named = leftoverNames(wt)
      const picks = leftovers(wt).map(({ pid, command }) => ({ pid, command }))

      void run(
        'worktree',
        wt.path,
        `Couldn’t stop what was left in ${name}`,
        work('stop', name, [wt.path]),
        async () => {
          await stopDetached(repo.path, wt.path, picks)

          return {
            title: `Stopped what was left in ${name}`,
            detail: `${named} ended.`,
            tone: 'success',
          }
        },
      )
    },
    prune: (repo) => {
      const pruning = work('prune', repo.displayPath, [], repo.path)

      void run('repo', repo.path, `Couldn’t prune ${repo.displayPath}`, pruning, async () => {
        await pruneWorktrees(repo.path)

        return {
          title: `Pruned ${repo.displayPath}`,
          detail: 'The entries of worktrees whose folders are gone were cleared.',
          tone: 'success',
        }
      })
    },
    askRemoveAllClean: () => {
      dispatch({ type: 'ask', confirmation: { kind: 'all', targets: targetsOf(repos, (wt) => wt.canRemove) } })
    },
    askCleanUpFinished: () => {
      dispatch({ type: 'ask', confirmation: { kind: 'finished', targets: targetsOf(repos, (wt) => wt.canCleanUp) } })
    },
    askCleanUpMerged: () => {
      dispatch({ type: 'ask', confirmation: { kind: 'merged' } })
    },
    confirm: (choice) => {
      const { confirmation } = state

      if (confirmation === null) {
        return
      }

      dispatch({ type: 'cancel' })

      switch (confirmation.kind) {
        case 'all':
          void runBulk(
            () => removeAllCleanWorktrees(choice.picks ?? []),
            bulkWork('all', choice.picks ?? [], 'clean worktree'),
            'clean worktree',
            'Removed',
            'Couldn’t remove the clean worktrees',
          )
          break
        case 'finished':
          void runBulk(
            () => cleanUpFinishedWorktrees(choice.picks ?? []),
            bulkWork('finished', choice.picks ?? [], 'finished worktree'),
            'finished worktree',
            'Cleaned up',
            'Couldn’t clean up the finished worktrees',
          )
          break
        case 'merged':
          void runBranches(choice.branchPicks ?? [])
          break
        default:
          single(confirmation, choice.branches ?? [])
      }
    },
    cancel: () => {
      dispatch({ type: 'cancel' })
    },
    clearHistory: () => {
      void clearHistory()
    },
    dismiss: resetMessages,
  }
}

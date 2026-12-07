// useReview loads the review sheet's pull request: at once from what the sheet read
// before (Open, which asks GitHub nothing), then from GitHub (Refresh), and the diffs
// Open left out and the conversation's earlier pages, on demand. When a setting the sheet
// follows changes while it is open, or the inbox stores something new of the pull request
// (its card changes), it builds the sheet again from what it read and what the inbox read
// since (Rebuild), asking GitHub nothing, and reads GitHub once more (Refresh) only when that
// finds the checks, the held runs, or the head moved since the sheet's own read, or when the
// window comes back to the front more than five minutes after it.

import { useEffect, useEffectEvent, useState } from 'react'

import {
  openReview,
  readReviewAgain,
  rebuildReview,
  refreshReview,
  reviewEarlier,
  reviewPatches,
  type InboxItem,
  type Review,
  type ReviewFilePatch,
  type ReviewUnrun,
} from '../platform'
import { attempt } from './call'
import { useClock } from './useNow'
import { useQuery } from './useQuery'
import { useTimeline, type TimelineState } from './useTimeline'

export interface ReviewState extends Omit<TimelineState, 'timeline'> {
  // review is the pull request as last read, its conversation joined to the earlier pages
  // read since, or null until the first read answers.
  review: Review | null
  // checking reports a read from GitHub under way, and refreshing the sheet loading from
  // GitHub, which it dims meanwhile (RefreshVeil): any read under way, its first included,
  // and the waits between the reads it makes again of its own accord, while it follows held
  // runs it approved or a branch update it started, or GitHub works out whether the pull
  // request can merge. A rebuild asks GitHub nothing, so it is neither.
  checking: boolean
  refreshing: boolean
  // error is why the last read failed, or ''.
  error: string
  // reload reads the pull request from GitHub again, however recently it was read: the
  // user asked for it.
  reload: () => void
  // rebuild builds the sheet again from what it read and what the inbox stored since,
  // asking GitHub nothing: after an edit whose answer the inbox recorded on the card, as a
  // change of who the pull request asks to review.
  rebuild: () => void
  // followRuns reads the pull request again after the sheet approved its held workflow runs,
  // held of them when it did, until their checks start (approvalRetries), and following
  // reports those reads under way or waiting.
  followRuns: (held: number) => void
  following: boolean
  // followBranch reads the pull request again after the sheet started an update of its
  // branch, which head was the head of then, approvalWait later and then approvalWait apart,
  // up to approvalRetries times, until a read finds another head: GitHub answers the update
  // before it pushes the merge, so a read at once would find nothing new. updating reports
  // those reads under way or waiting.
  followBranch: (head: string) => void
  updating: boolean
  // loadPatches reads the diffs of paths that Open left out; loading reports those under
  // way, and patchError why the last read of them failed.
  loadPatches: (paths: readonly string[]) => Promise<void>
  loading: ReadonlySet<string>
  patchError: string
}

// Patches are the diffs read on demand for one head, by path.
interface Patches {
  head: string
  byPath: ReadonlyMap<string, ReviewFilePatch>
}

const noPatches: Patches = { head: '', byPath: new Map() }

// GitHub works out whether a pull request can merge only once asked, so a read right after
// a push can find it still working. The sheet reads again, unknownWait apart, up to
// unknownRetries times, rather than leave the merge offers off until it is reopened.
export const unknownRetries = 2
export const unknownWait = 2000

// Once the sheet approved a pull request's held workflow runs, GitHub takes a few seconds to
// create their checks. The sheet reads again at once, then approvalWait apart, up to
// approvalRetries times, until fewer runs wait for approval and a check is running: at most
// five reads, each of which rewrites the inbox card. However they go, the inbox shows the
// card's checks running and its checks follower reads it until they come.
export const approvalRetries = 4
export const approvalWait = 3000

// When the inbox finds an open sheet's checks, held runs, or head moved since the sheet's
// last read (its card changed, and the rebuild says moved), the sheet reads the pull request
// again of its own accord, as Refresh does, but never sooner than readFloor after its last
// read: the backend's refreshAfter, 20 seconds.
export const readFloor = 20_000

// Retries counts the reads again for one pull request.
interface Retries {
  id: number
  count: number
}

// Follow counts the reads the sheet makes again of its own accord after an action of its
// own: after an approval of a pull request's held runs (runs), held of them when the sheet
// approved them, or after an update of its branch (branch), which head was the head of when
// the sheet started it.
interface Follow extends Retries {
  kind: 'runs' | 'branch'
  held: number
  head: string
}

// approvableRuns are a pull request's workflow runs waiting for an approval the sheet can
// give, onGitHubRuns those waiting for one GitHub takes only on its site that still count,
// as they do while GitHub reports the merge blocked, and ignoredRuns those waiting for
// approval that don't count toward where it stands (a workflow the user ignores, or one
// GitHub approves only on its site), which the backend marks.
export function approvableRuns(review: Review): ReviewUnrun[] {
  return review.unrun.filter((u) => u.approval && !u.onGitHub && !u.ignored)
}

export function onGitHubRuns(review: Review): ReviewUnrun[] {
  return review.unrun.filter((u) => u.approval && u.onGitHub && !u.ignored)
}

export function ignoredRuns(review: Review): ReviewUnrun[] {
  return review.unrun.filter((u) => u.approval && u.ignored)
}

// heldRuns counts a pull request's workflow runs waiting for an approval the sheet can give.
export function heldRuns(review: Review): number {
  return approvableRuns(review).length
}

// headMoved reports a pull request whose head is another than from, as after the push of a
// branch update the sheet started at from. GitHub spells a commit's ID in lowercase, but a
// head is compared ignoring case all the same.
export function headMoved(review: Review, from: string): boolean {
  return review.head.toLowerCase() !== from.toLowerCase()
}

// branchUpdated reports a pull request whose branch update, started at from, has landed: its
// head moved. One no longer open has nothing left to wait for.
export function branchUpdated(review: Review, from: string): boolean {
  return review.state !== 'OPEN' || headMoved(review, from)
}

// runsStarted reports a pull request whose approved workflow runs have started: fewer wait
// for approval than the held when the sheet approved them (GitHub may have refused some),
// and a check is running. One no longer open has nothing left to wait for.
export function runsStarted(review: Review, held: number): boolean {
  return review.state !== 'OPEN' || (heldRuns(review) < held && review.checks.some((c) => c.outcome === 'pending'))
}

// oldAfter is how old the sheet's own read of a pull request grows, with nothing newer in the
// inbox, before what it read of the checks, the held runs, and the conversation is marked
// while it reads them again, and before the window coming back to the front reads it again:
// the inbox's own refresh, five minutes.
export const oldAfter = 5 * 60_000

// ListMark is how the sheet marks what it read of the checks, the held runs, and the
// conversation: as current, as being read again, or as read some time ago.
export type ListMark = 'current' | 'reading' | 'old'

// listMark marks what the sheet read of review at now, while checking says a read from
// GitHub is under way and failed that the last one failed. What it read is older once the
// inbox read the pull request since (counts.newer), or once oldAfter passed: then a read
// under way marks it as being read, and a failed one as read when it was. With no read under
// way, it is also marked as read when it was while the inbox found its checks or head moved
// since (moved), so the counts never contradict the list without a word. Never read, it is
// the first read's placeholders that say so.
export function listMark(review: Review, now: Date, checking: boolean, failed: boolean): ListMark {
  if (review.fetchedAt === '') {
    return 'current'
  }

  const older = review.counts.newer || now.getTime() - Date.parse(review.fetchedAt) >= oldAfter

  switch (true) {
    case !older:
      return 'current'
    case checking:
      return 'reading'
    case failed || review.moved:
      return 'old'
    default:
      return 'current'
  }
}

// withPatches returns review with the diffs read on demand for its head filled in.
function withPatches(review: Review, patches: Patches): Review {
  if (patches.head !== review.head || patches.byPath.size === 0) {
    return review
  }

  return {
    ...review,
    files: review.files.map((f) => {
      const p = patches.byPath.get(f.path)

      return p === undefined ? f : { ...f, patch: p.patch, patchState: p.patchState }
    }),
  }
}

// Round is a read asked for after the first, for one pull request: force marks one the user
// asked for, which reads GitHub however recently the pull request was read, and rebuild one
// that builds the sheet again from what it read, asking GitHub nothing.
interface Round {
  id: number
  n: number
  force: boolean
  rebuild: boolean
}

// cardKey is what of the pull request's inbox card, as one value, changes whenever the inbox
// stores something new of it: its activity, its title and draft, and each read of its
// details (a refresh's, the checks follower's, or a read of it alone), which bring its
// labels, review requests, checks, and head. Empty without a card.
export function cardKey(card: InboxItem | undefined): string {
  return card === undefined
    ? ''
    : JSON.stringify([card.updatedAt, card.title, card.isDraft, card.details?.fetchedAt ?? ''])
}

// useReview loads the pull request with id. An answer about another pull request, from
// before the sheet stepped to this one, is never shown. settingsKey is the settings the sheet
// is built with that can change while it is open, as one value (the ignored workflows'
// ignoreKey), and card the inbox's card (cardKey): a change of either builds it again.
export function useReview(id: number, settingsKey = '', card = ''): ReviewState {
  const opened = useQuery(() => openReview(id), [id])
  const clock = useClock()
  // round counts the reads asked for after the first, for one pull request. Stepping to
  // another pull request starts its rounds afresh, so a reload asked for on one never forces
  // the reads of the next.
  const [round, setRound] = useState<Round>({ id, n: 0, force: false, rebuild: false })
  // built is the settings and the card the sheet of the pull request was last asked for with.
  const key = JSON.stringify([settingsKey, card])
  const [built, setBuilt] = useState({ id, key })

  if (round.id !== id) {
    setRound({ id, n: 0, force: false, rebuild: false })
  }

  if (built.id !== id) {
    setBuilt({ id, key })
  }

  const force = round.id === id && round.force
  const rebuild = round.id === id && round.rebuild
  const refreshed = useQuery(
    () => (rebuild ? rebuildReview(id) : force ? readReviewAgain(id) : refreshReview(id)),
    [id, round.n],
  )

  // A change of the settings or the card builds the sheet again once no read is under way:
  // one under way builds it with both as they are when it answers, and is never cut short.
  // However often the card changed while it ran, the sheet is built again once.
  if (built.id === id && built.key !== key && !refreshed.pending) {
    setBuilt({ id, key })
    setRound((r) => ({ id, n: r.id === id ? r.n + 1 : 0, force: false, rebuild: true }))
  }
  const [patches, setPatches] = useState(noPatches)
  const [loading, setLoading] = useState<ReadonlySet<string>>(new Set())
  const [patchError, setPatchError] = useState('')
  const [retries, setRetries] = useState<Retries>({ id, count: 0 })
  // follow counts the reads after an approval of held runs, or an update of the branch, for
  // the pull request it was made on.
  const [follow, setFollow] = useState<Follow | null>(null)

  const mine = (r: Review | undefined) => (r?.id === id ? r : undefined)
  const fresh = mine(refreshed.data)
  const base = fresh ?? mine(opened.data) ?? null
  const conversation = useTimeline(id, base, mine(opened.data) ?? fresh, reviewEarlier)
  const review =
    base === null || conversation.timeline === null
      ? null
      : withPatches({ ...base, timeline: conversation.timeline }, patches)

  const tries = retries.id === id ? retries.count : 0
  const unsure =
    !refreshed.pending && fresh !== undefined && fresh.state === 'OPEN' && fresh.readiness.state === 'unknown'
  // retrying reports a read again GitHub's unsure answer has the sheet wait for.
  const retrying = unsure && tries < unknownRetries

  // follows is how many reads of this pull request a follow has made, after an approval of
  // its runs or an update of its branch, or -1 without one. It ends once a read answers that
  // the runs started or the head moved, or the last read answers, or with no read of its own
  // to go by; a read under way stops the wait for the next, and its answer starts it again.
  // following is the follow of approved runs, and updating that of a branch update.
  const follows = follow?.id === id ? follow.count : -1
  const landed = (r: Review) =>
    follow?.kind === 'branch' ? branchUpdated(r, follow.head) : runsStarted(r, follow?.held ?? 0)
  const followEnded = !refreshed.pending && (fresh === undefined || landed(fresh) || follows >= approvalRetries)
  const followOn = follows >= 0 && !followEnded
  const following = followOn && follow?.kind === 'runs'
  const updating = followOn && follow?.kind === 'branch'
  const waitsAgain = followOn && !refreshed.pending

  useEffect(() => {
    if (!waitsAgain || follow === null) {
      return
    }

    const timer = setTimeout(() => {
      setFollow({ ...follow, count: follow.count + 1 })
      setRound((r) => ({ id, n: r.n + 1, force: true, rebuild: false }))
    }, approvalWait)

    return () => {
      clearTimeout(timer)
    }
  }, [waitsAgain, follow, id])

  useEffect(() => {
    if (!retrying) {
      return
    }

    const timer = setTimeout(() => {
      setRetries({ id, count: tries + 1 })
      setRound((r) => ({ id, n: r.n + 1, force: false, rebuild: false }))
    }, unknownWait)

    return () => {
      clearTimeout(timer)
    }
  }, [retrying, tries, id])

  // A rebuild that finds the card's checks, held runs, or head moved since the sheet's last
  // read asks GitHub once (Refresh), readFloor after that read at the soonest, and not while
  // the reads after an approval or a branch update run. Only a rebuild's answer asks, never a read's, so a read
  // that fails is not made again until the card moves on, and however often the card changed
  // while a read ran, the one rebuild after it asks for one more read at most. Closing the
  // sheet, or stepping on, drops a read still waiting.
  const lastRead = fresh?.fetchedAt ?? ''
  const movedOn = rebuild && !refreshed.pending && fresh?.moved === true && !followOn

  useEffect(() => {
    if (!movedOn) {
      return
    }

    const last = Date.parse(lastRead)
    const wait = Number.isNaN(last) ? 0 : Math.max(0, last + readFloor - clock.read().getTime())
    const timer = setTimeout(() => {
      setRound((r) => ({ id, n: r.n + 1, force: false, rebuild: false }))
    }, wait)

    return () => {
      clearTimeout(timer)
    }
  }, [movedOn, lastRead, id, clock])

  // The window coming back to the front reads the pull request once (Refresh) when the sheet's
  // last read from GitHub is older than oldAfter, or it never read it, but not while a read
  // or a rebuild is under way, which brings the sheet up to date anyway, nor while the reads
  // after an approval or a branch update run. A focus within oldAfter of the last read asks
  // nothing.
  const focused = useEffectEvent(() => {
    const last = Date.parse(review?.fetchedAt ?? '')

    if (refreshed.pending || followOn || clock.read().getTime() - last < oldAfter) {
      return
    }

    setRound((r) => ({ id, n: r.id === id ? r.n + 1 : 0, force: false, rebuild: false }))
  })

  useEffect(() => {
    const onFocus = () => {
      focused()
    }

    window.addEventListener('focus', onFocus)

    return () => {
      window.removeEventListener('focus', onFocus)
    }
  }, [])

  return {
    review,
    lastSeenAt: conversation.lastSeenAt,
    loadEarlier: conversation.loadEarlier,
    loadingEarlier: conversation.loadingEarlier,
    earlierError: conversation.earlierError,
    // A rebuild asks GitHub nothing, so the sheet says nothing of reading.
    checking: refreshed.pending && !rebuild,
    refreshing: (refreshed.pending && !rebuild) || followOn || retrying,
    error: refreshed.error === '' ? opened.error : refreshed.error,
    reload: () => {
      // A read the user asked for ends a follow of approved runs or a branch update: they
      // read it themselves.
      setFollow(null)
      setRound((r) => ({ id, n: r.n + 1, force: true, rebuild: false }))
    },
    rebuild: () => {
      setRound((r) => ({ id, n: r.id === id ? r.n + 1 : 0, force: false, rebuild: true }))
    },
    followRuns: (heldNow) => {
      setFollow({ id, kind: 'runs', count: 0, held: heldNow, head: '' })
      setRound((r) => ({ id, n: r.n + 1, force: true, rebuild: false }))
    },
    following,
    // The follow starts with no read: its wait comes first (waitsAgain).
    followBranch: (head) => {
      setFollow({ id, kind: 'branch', count: 0, held: 0, head })
    },
    updating,
    loading,
    patchError,
    loadPatches: async (paths) => {
      if (review === null || paths.length === 0) {
        return
      }

      const head = review.head

      setLoading((was) => new Set([...was, ...paths]))

      const result = await attempt(reviewPatches(id, head, [...paths]))

      setLoading((was) => new Set([...was].filter((p) => !paths.includes(p))))

      if (!result.ok) {
        setPatchError(result.error)

        return
      }

      setPatchError('')
      setPatches((was) => {
        const byPath = new Map(was.head === head ? was.byPath : [])

        for (const p of result.data) {
          byPath.set(p.path, p)
        }

        return { head, byPath }
      })
    },
  }
}

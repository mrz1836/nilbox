import { Activity, use, useId, useLayoutEffect, useRef, useState } from 'react'

import { commitsSinceAnchor } from '../../lib/commits'
import {
  fixedInDescription,
  fixOf,
  reviewedSince,
  reviewNotes,
  verdictAction,
  type ReviewVerdict,
} from '../../lib/fixes'
import { agentName } from '../../lib/launch'
import { refText } from '../../lib/format'
import { ignoreKey, type IgnoredWorkflows } from '../../lib/ignoredWorkflows'
import { PicturesContext, reviewPictureLogins, usePictures } from '../../lib/pictures'
import { reviewersRequest } from '../../lib/reviewers'
import type { ReviewDrafts } from '../../lib/reviewDrafts'
import {
  placeIn,
  stepTo,
  useActionProgress,
  useEnded,
  useSheetKeys,
  useTabPlaces,
  type SheetCommonProps,
} from '../../lib/sheet'
import { commentCount, entryAnchor, quoteInto } from '../../lib/timeline'
import { attempt } from '../../lib/call'
import { useMutation } from '../../lib/useMutation'
import { useNowAs } from '../../lib/useNow'
import { useQuery } from '../../lib/useQuery'
import { cardKey, heldRuns, listMark, useReview } from '../../lib/useReview'
import {
  actOnReview,
  editAssignees,
  editReviewers,
  fillReply,
  learnReviewAssignees,
  reviewReplies,
  reviewAssigneeCandidates,
  searchReviewAssignees,
  openExternal,
  reviewerCandidates,
  type InboxItem,
  type MergeMethod,
  type Review,
  type ReviewAction,
  type ReviewOffer,
  type ReviewResult,
  type ReviewTab,
} from '../../platform'
import type { AssigneeReads } from '../AssigneePicker'
import { Description } from '../conversation/Description'
import { Timeline } from '../conversation/Timeline'
import { FixesContext } from '../card/FixChip'
import { buttonClass } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { ChecklistIcon, CommentIcon, CommitIcon, DocumentIcon } from '../icons'
import { Sheet } from '../Sheet'
import { TabPanel, Tabs } from '../Tabs'
import type { ToastMessage } from '../Toast'
import { WorkLine } from '../WorkLine'
import { ActionProgress } from './ActionProgress'
import { AgentVerdict } from './AgentVerdict'
import { BehindBase } from './BehindBase'
import { CommitList } from './CommitList'
import { DiffView, fileAnchor, type Reveal } from './DiffView'
import { FileList } from './FileList'
import { FixBanner } from './FixBanner'
import { FixReviewDialog } from './FixReviewDialog'
import { FixTab } from './FixTab'
import { HeldRuns } from './HeldRuns'
import { menuOnly } from './ActionButton'
import { ActionConfirmDialog } from './ActionConfirmDialog'
import { MergeConfirmDialog, merges } from './MergeConfirmDialog'
import {
  commentFirst,
  fallbackOf,
  heldBack,
  replyActionOf,
  ReviewComposer,
  sendsText,
  sentText,
  useReplyBody,
} from './ReviewComposer'
import { ReviewHeader } from './ReviewHeader'
import {
  DescriptionSkeleton,
  DiffSkeleton,
  FileListSkeleton,
  ReadAge,
  ReadingBanner,
  SummarySkeleton,
} from './ReviewLoading'
import { Readiness, ReviewSummary } from './ReviewSummary'
import { SinceYourReview } from './SinceYourReview'

// ReviewSheetProps are what both sheets take (SheetCommonProps: a pull request, its card,
// and the list it was opened from), and the review sheet's own.
export interface ReviewSheetProps extends SheetCommonProps {
  drafts: ReviewDrafts
  // tab is the tab of the larger column the sheet opens on, the one the user last chose,
  // and onTab hears each choice, which the window remembers.
  tab: ReviewTab
  onTab: (tab: ReviewTab) => void
  // onDone hears an action's outcome, once the sheet closes for it.
  onDone: (result: ReviewResult, review: Review) => void
  onFilesSettings?: (() => void) | undefined
  // onToast raises the toast the sheet shows (toast), as Ignore this workflow does with its
  // Undo.
  onToast?: ((message: Omit<ToastMessage, 'id'>) => void) | undefined
  // ignoring is Settings → Reviewing's Ignored workflows, which the held runs' lines name and
  // add to; without it, they offer to ignore none.
  ignoring?: IgnoredWorkflows | null | undefined
  // onRemoveReview takes the user off the pull request's requested reviewers on GitHub, and
  // resolves with why it couldn't, or '' once it did, when the inbox closes the sheet;
  // without it the sheet doesn't offer it.
  onRemoveReview?: ((item: InboxItem) => Promise<string>) | undefined
  // onUnassign takes the user off the pull request's assignees on GitHub, and resolves with
  // why it couldn't, or '' once it did, when the inbox closes the sheet; without it the
  // sheet doesn't offer it.
  onUnassign?: ((item: InboxItem) => Promise<string>) | undefined
}

// selectedAction is the action the sheet's button runs: the one the user chose, while the
// sheet still offers it enabled, else the sheet's primary; never one that runs only from
// the menu, such as a close.
export function selectedAction(review: Review, chosen: ReviewAction): ReviewAction {
  const offer = review.offers.find((o) => o.action === chosen)

  if (chosen !== '' && !menuOnly(chosen) && offer?.enabled === true) {
    return chosen
  }

  return menuOnly(review.primary) ? '' : review.primary
}

// keepsDraft reports an outcome that leaves the draft for another try: an action refused
// for a push, or one that changed nothing the draft was for, as a branch brought up to date
// or the user's review asked for again, which the draft is still to answer.
function keepsDraft(result: ReviewResult): boolean {
  return (
    result.outcome === 'pushed_since' ||
    result.outcome === 'branch_updating' ||
    result.outcome === 'asked_bot' ||
    result.outcome === 'review_rerequested'
  )
}

// Notice is what the sheet says of one pull request after an action on it: an action
// refused for a push since, or why one failed, as Remove me as reviewer. It says it only
// while that pull request shows, never of the next one the sheet steps to.
interface Notice {
  id: number
  message: string
}

// assigneeReads are the assignee picker's reads of a pull request.
const assigneeReads: AssigneeReads = {
  candidates: reviewAssigneeCandidates,
  learn: learnReviewAssignees,
  search: searchReviewAssignees,
}

// ownAssignment says where the user takes themselves off a pull request: never in the
// picker, which keeps their own row checked.
const ownAssignment = 'Take yourself off with Unassign me, in the card’s menu.'

// SheetTab is a tab of the sheet's larger column: one of the tabs the window remembers, or
// the Fix tab of a pull request with a fix pass, which it never does.
type SheetTab = ReviewTab | 'fix'

// ConversationSkeleton is the conversation's placeholder while the first read comes.
function ConversationSkeleton() {
  return (
    <div className="mx-auto max-w-3xl space-y-3">
      {[0, 1].map((i) => (
        <div key={i} className="rounded-md border border-border p-3">
          <DescriptionSkeleton />
        </div>
      ))}
    </div>
  )
}

// ReviewSheet is the review sheet: a pull request's description, files, and diffs (Files),
// its conversation (Comments), what it still needs to merge, the work on it (its worktree
// and agent session, in a line under that), the latest agent's verdict, and the review to
// send. The tab it opens on is the one the user last chose, and each keeps its place, and
// what was being written in it, while the other shows. ← and → step through its list while
// the user isn't typing or moving between the tabs, ⌘↩ runs the button's action, and
// Escape closes it. It closes after an action, which the inbox's toast reports, except when
// the pull request was pushed to since, when it stays open, with the draft, to reload, and
// after it approved the workflow runs GitHub held, when it stays open, with the draft, and
// reads again until their checks start (HeldRuns says so), or GitHub took the approval of
// none of them, approving them only on its site, when it stays open and reads again. A
// pull request a read finds merged or closed since the inbox read it goes to onEnded,
// which moves the sheet on, so it never shows one that is no longer open as if it were.
export function ReviewSheet({
  id,
  item,
  siblings,
  listTitle,
  drafts,
  tab: openOn,
  onTab,
  order = 'oldest',
  onOrder,
  launch,
  resolution,
  sessions,
  worktree,
  onNavigate,
  onClose,
  onDone,
  onEnded,
  onFilesSettings,
  onManageReplies,
  initialFocus,
  refocus,
  back = null,
  triage,
  toast,
  onToast,
  ignoring = null,
  onRemoveReview,
  onUnassign,
}: ReviewSheetProps) {
  const titleId = useId()
  const tabsId = useId()
  const fixes = use(FixesContext)
  // fixPass is the newest fix pass on the pull request, followed through fixSession when the
  // sheet has it: the banner says where it stands, and the Fix tab lists what it found.
  const fixPass = item === undefined ? undefined : fixOf(fixes, item.repo, item.number)
  const fixSession = fixPass === undefined ? undefined : sessions?.find((s) => s.id === fixPass.followId)
  const fixAgent = fixSession === undefined ? 'The agent' : agentName(launch?.agents ?? [], fixSession.agent)
  const loaded = useReview(id, ignoreKey(ignoring?.names), cardKey(item))
  const review = loaded.review
  // mark is how what the sheet read of the checks, the held runs, and the conversation stands
  // against what it shows around them: being read again, or as read some time ago.
  const mark = useNowAs((now) =>
    review === null ? 'current' : listMark(review, now, loaded.checking, loaded.error !== ''),
  )
  const pictures = usePictures(review === null ? [] : reviewPictureLogins(review))
  // reviewers is who the reviewer picker offers, read from what the app learned, asking
  // GitHub nothing, while the user may change who the pull request asks.
  const canEditReviewers = review?.canEditReviewers === true
  const reviewers = useQuery(() => reviewerCandidates(id), [id], {
    enabled: canEditReviewers,
    log: 'Read who to suggest as reviewers',
  })
  const draft = drafts.get(id)
  // tab shows at once on a click, and the window remembers it (onTab) behind it; each tab
  // keeps its place while another shows.
  const { tab, chooseTab, jumpTo, scroller } = useTabPlaces<SheetTab>(id, openOn, (chosen) => {
    // The Fix tab is the pull request's own while it has a fix pass, so it is never the tab
    // the window remembers for the next sheet.
    if (chosen !== 'fix') {
      onTab(chosen)
    }
  })
  const [reveal, setReveal] = useState<Reveal | null>(null)
  const textRef = useRef<HTMLTextAreaElement>(null)
  const act = useMutation(actOnReview)
  const [confirming, setConfirming] = useState<ReviewOffer | null>(null)
  // fixReview is the review a fix pass recommends while the user confirms it
  // (FixReviewDialog): the pull request it is for, its verdict, the action that sends it,
  // and the text it starts from.
  const [fixReview, setFixReview] = useState<{
    id: number
    verdict: ReviewVerdict
    action: ReviewAction
    text: string
  } | null>(null)
  const [pushed, setPushed] = useState<Notice | null>(null)
  const [approved, setApproved] = useState<Notice | null>(null)
  const [unrequestFailed, setUnrequestFailed] = useState<Notice | null>(null)
  const [unassignFailed, setUnassignFailed] = useState<Notice | null>(null)
  // actedOn is the pull request the last action ran on, and the action, whose error the
  // composer shows, or, for an approval of held runs, their bar.
  const [actedOn, setActedOn] = useState<{ id: number; action: ReviewAction }>({ id: 0, action: '' })
  const [progress, setProgress] = useActionProgress('review:progress', id)
  const pushedHere = pushed?.id === id ? pushed.message : ''
  const approvedHere = approved?.id === id ? approved.message : ''
  const unrequestFailedHere = unrequestFailed?.id === id ? unrequestFailed.message : ''
  const unassignFailedHere = unassignFailed?.id === id ? unassignFailed.message : ''
  const actError = actedOn.id === id ? act.error : ''
  const approving = actedOn.action === 'approve_runs'

  // target names the pull request while it loads, and reading reports its first read from
  // GitHub under way: nothing the sheet would show has come from GitHub yet, so each
  // column shows placeholders shaped like what comes.
  const shown = review ?? item
  const target = shown === undefined ? '' : refText(shown)
  const reading = loaded.checking && (review === null || review.fetchedAt === '')

  const { prev, next, position } = placeIn(siblings, id, listTitle)

  const onDraft = (change: Parameters<ReviewDrafts['update']>[1]) => {
    drafts.update(id, change)
  }

  // send runs action on r, with the composer's text, or body, the text a confirmation
  // settled on before the draft holds it, as a fix pass's review does (FixReviewDialog).
  const send = async (r: Review, action: ReviewAction, method: MergeMethod, accept: boolean, body?: string) => {
    const offer = r.offers.find((o) => o.action === action)
    // A review sends the text and line comments, and so do a merge with no review of its own
    // and a close, which post them as a comment first when there are any, as the offer says.
    const text = sendsText(offer)

    setProgress({
      title: offer?.label ?? 'Working',
      target: refText(r),
      steps: [],
      staysOpen: action === 'approve_runs',
    })
    setActedOn({ id, action })

    const result = await act.run({
      itemId: id,
      action,
      head: r.head,
      body: text ? (body ?? sentText(action, draft, reply.body)) : '',
      comments: text
        ? draft.comments.map((c) => ({
            path: c.path,
            line: c.line,
            side: c.side,
            startLine: c.startLine,
            startSide: c.startLine > 0 ? c.side : '',
            body: c.body,
          }))
        : [],
      method,
      accept,
    })

    setProgress(null)

    if (!result.ok) {
      return
    }

    if (result.data.outcome === 'pushed_since') {
      if (result.data.commented) {
        // The merge posted the text and line comments before it found the push, so the
        // draft keeps the chosen action and nothing that would post them twice. (A close
        // reads the head before its comment, so it never gets here having posted one.)
        drafts.update(id, (d) => ({ ...d, body: '', edited: true, replyId: 0, comments: [] }))
      }

      setPushed({ id, message: result.data.message })
      loaded.reload()

      return
    }

    if (result.data.outcome === 'runs_approved') {
      // The sheet stays open, with the draft, and reads again until the runs' checks start;
      // each read rewrites the inbox card too.
      setApproved({ id, message: result.data.message })
      loaded.followRuns(heldRuns(r))

      return
    }

    if (result.data.outcome === 'runs_on_github') {
      // GitHub approved none of them: it takes their approval only on its site. The sheet
      // stays open, with the draft, says so in a note, and reads again, which lists them as
      // waiting for approval on GitHub.
      setApproved({ id, message: result.data.message })
      loaded.reload()

      return
    }

    if (!keepsDraft(result.data)) {
      drafts.clear(id)
    }

    onDone(result.data, r)
  }

  // changeAssignees assigns and unassigns people, by login, then builds the sheet again from
  // its cache, which kept who GitHub answered the pull request is assigned to, asking GitHub
  // nothing, once GitHub made any of it, since what it made before a step that failed
  // stands. It resolves with why it couldn't, or '' once it did.
  const changeAssignees = async (add: string[], remove: string[]): Promise<string> => {
    const result = await attempt(editAssignees({ itemId: id, add, remove }))

    if (!result.ok) {
      return result.error
    }

    if (result.data.sent > 0) {
      loaded.rebuild()
    }

    return result.data.failed
  }

  // changeReviewers asks and takes off reviewers, by the picker's keys, then builds the sheet
  // again from the card, which the inbox rewrote from GitHub's answer, asking GitHub nothing,
  // once GitHub made any of it, since what it made before a step that failed stands. It
  // resolves with why it couldn't, or '' once it did.
  const changeReviewers = async (add: string[], remove: string[]): Promise<string> => {
    const result = await attempt(editReviewers(reviewersRequest(id, add, remove)))

    if (!result.ok) {
      return result.error
    }

    if (result.data.sent > 0) {
      loaded.rebuild()
      void reviewers.refetch()
    }

    return result.data.failed
  }

  // ignoreWorkflow adds a workflow to the ignored workflows, after which its held runs no
  // longer count, on the card and here (useReview builds the sheet again), and the toast
  // offers to undo it.
  const ignoreWorkflow =
    ignoring === null
      ? undefined
      : (name: string) => {
          void ignoring.save([...ignoring.names, name]).then((result) => {
            if (!result.ok) {
              onToast?.({ text: `Couldn’t ignore ${name}`, detail: result.error, tone: 'error' })

              return
            }

            onToast?.({
              text: `Ignoring ${name}`,
              detail: 'Its held runs no longer count. Settings → Reviewing lists it.',
              tone: 'success',
              undo: () => {
                void ignoring.save(result.data.ignoredWorkflows.filter((n) => n !== name))
              },
            })
          })
        }

  // removeMe takes the user off the pull request's requested reviewers, from their own line
  // in Reviewers or the action menu's foot, while the card says GitHub asks them by name, as
  // the card's menu offers it. It needs no right to edit the reviewers: GitHub lets anyone
  // asked take themselves off. A team's request stays, and the inbox's toast says so.
  const removeMe =
    onRemoveReview === undefined || item === undefined || item.reviewRequest !== 'you'
      ? undefined
      : () => {
          setProgress({ title: 'Remove me as reviewer', target, steps: ['Removing you as a reviewer on GitHub'] })
          setUnrequestFailed(null)

          void onRemoveReview(item).then((error) => {
            setProgress(null)

            if (error !== '') {
              setUnrequestFailed({ id, message: error })
            }
          })
        }

  // unassignMe takes the user off the pull request's assignees, from their own line in
  // Assignees or the assignee picker, while the card says it is assigned to them, as the
  // card's menu offers it.
  const unassignMe =
    onUnassign === undefined || item?.assigned !== true
      ? undefined
      : () => {
          setProgress({ title: 'Unassign me', target, steps: ['Unassigning you on GitHub'] })
          setUnassignFailed(null)

          void onUnassign(item).then((error) => {
            setProgress(null)

            if (error !== '') {
              setUnassignFailed({ id, message: error })
            }
          })
        }

  const run = (action: ReviewAction) => {
    if (review === null) {
      return
    }

    const offer = review.offers.find((o) => o.action === action)

    if (offer === undefined || !offer.enabled) {
      return
    }

    if (offer.confirm) {
      setConfirming(offer)

      return
    }

    void send(review, action, review.defaultMethod, false)
  }

  // shownTab is the tab the larger column shows: the one chosen, but the Files tab for the
  // Fix tab of a pull request with no fix pass, as after moving on to another.
  const shownTab: SheetTab = tab === 'fix' && fixPass === undefined ? 'files' : tab
  const selected = review === null ? '' : selectedAction(review, draft.action)
  // fixed: the newest fix pass on the pull request fixed something, pushed it, and has its
  // checklist in the description, so its approval starts from the default for pull requests
  // you fixed, which points the author there.
  const fixed = fixedInDescription(fixPass)
  const isBot = review?.isBot ?? item?.authorIsBot ?? false
  const reply = useReplyBody(id, isBot, fixed, draft, selected)

  // useAsReview makes text, an agent's verdict or a fix pass's checklist, the review's text,
  // a comment unless another action is chosen.
  const useAsReview = (text: string) => {
    onDraft((d) => ({ ...d, body: text, edited: true, action: d.action === '' ? 'comment' : d.action }))
  }

  // canReview reports a review a fix pass recommends that the sheet offers now.
  const canReview = (verdict: ReviewVerdict) => review !== null && verdictAction(verdict, review.offers) !== ''

  // replyFor is the reply action starts from on this pull request, filled in as the composer
  // fills it, or '' with none, or when it can't be read.
  const replyFor = async (action: ReviewAction): Promise<string> => {
    const replies = await attempt(reviewReplies(replyActionOf(action)))
    const fallback = replies.ok ? fallbackOf(replies.data, isBot, fixed) : 0

    if (fallback === 0) {
      return ''
    }

    const filled = await attempt(fillReply(id, fallback))

    return filled.ok ? filled.data : ''
  }

  // reviewAs opens the review a fix pass recommends, or the one the user chose, to confirm
  // (FixReviewDialog): its action (verdictAction), and its text, the user's own when they
  // wrote any, else the reply that action starts from, with what the pass left for the
  // author added under it once (reviewNotes). Nothing is sent until the user confirms it
  // there (sendFixReview).
  const reviewAs = (verdict: ReviewVerdict) => {
    const action = review === null ? '' : verdictAction(verdict, review.offers)

    if (fixPass === undefined || action === '') {
      return
    }

    const notes = reviewNotes(fixPass, verdict)
    const own = draft.edited ? draft.body : null

    void (async () => {
      const now = (own ?? (await replyFor(action))).trim()
      const text = notes === '' || now.includes(notes) ? now : now === '' ? notes : `${now}\n\n${notes}`

      setFixReview({ id, verdict, action, text })
    })()
  }

  // fixOffer is the offer that sends the review being confirmed, while the sheet offers it.
  const fixOffer = fixReview === null ? undefined : review?.offers.find((o) => o.action === fixReview.action)

  // sendFixReview sends the review the user confirmed, with the text they settled on, which
  // the draft keeps too, so a review GitHub refuses, as after a push, keeps its words.
  const sendFixReview = (text: string) => {
    if (review === null || fixReview === null) {
      return
    }

    const { action } = fixReview
    const offer = review.offers.find((o) => o.action === action)

    setFixReview(null)
    onDraft((d) => ({ ...d, action, body: text, edited: true }))
    void send(review, action, review.defaultMethod, (offer?.warnings.length ?? 0) > 0, text)
  }

  // quoting is what a quote writes to: the pull request shown, its drafts, and the review's
  // text, as the sheet last rendered. quote, made once, reads it, so the conversation's
  // entries keep the same quote while the user types, and render again only when their own
  // entry changes. A quote starts a comment, unless the user chose another action.
  const quoting = useRef({ id, update: drafts.update, body: reply.body })

  useLayoutEffect(() => {
    quoting.current = { id, update: drafts.update, body: reply.body }
  })

  const [quote] = useState(() => (text: string) => {
    const { id: at, update, body } = quoting.current

    update(at, (d) => ({
      ...d,
      body: quoteInto(d.edited ? d.body : body, text),
      edited: true,
      action: d.action === '' ? 'comment' : d.action,
    }))
    textRef.current?.focus()
  })

  // jump shows the file a line comment is on in Files, opening it if it is folded. It is
  // made once, as quote is, for the conversation's entries, and reads the sheet's jumpTo as
  // last rendered.
  const jumping = useRef(jumpTo)

  useLayoutEffect(() => {
    jumping.current = jumpTo
  })

  const [jump] = useState(() => (path: string) => {
    setReveal((r) => ({ path, n: (r?.n ?? 0) + 1 }))
    jumping.current('files', fileAnchor(path))
  })

  // showReview shows a reviewer's review in Comments, or on GitHub while the conversation the
  // sheet holds hasn't it.
  const showReview = (url: string) => {
    const entry = url === '' ? undefined : review?.timeline.items.find((e) => e.url === url)

    if (entry === undefined) {
      openExternal(url)
    } else {
      jumpTo('comments', entryAnchor(entry.id))
    }
  }

  // While an action runs, the sheet waits for it: it neither closes nor moves on, so the
  // outcome is never lost.
  const working = progress !== null

  // A read that finds the pull request merged or closed since the inbox read it hands it to
  // the host, which moves on from it, unless an action runs or left its notice here.
  useEnded(
    review,
    working || pushedHere !== '' || approvedHere !== '' || unrequestFailedHere !== '' || unassignFailedHere !== '',
    onEnded,
  )

  const close = () => {
    if (!working) {
      onClose()
    }
  }

  const toPrev = stepTo(prev, onNavigate)
  const toNext = stepTo(next, onNavigate)

  useSheetKeys(titleId, {
    working,
    run: () => {
      if (
        heldBack(
          review?.offers.find((o) => o.action === selected),
          reply.body,
          draft.comments.length,
        ) === ''
      ) {
        run(selected)
      }
    },
    prev: toPrev,
    next: toNext,
  })

  return (
    <Sheet labelledBy={titleId} onClose={close} initialFocus={initialFocus} refocus={refocus} toast={toast}>
      <div inert={working} className="flex min-h-0 flex-1 flex-col">
        <ReviewHeader
          titleId={titleId}
          review={review}
          item={item}
          position={position}
          checking={loaded.checking}
          onPrev={toPrev}
          onNext={toNext}
          back={back}
          actions={triage}
          onClose={close}
          // A notice that it was pushed to since stays until its own Reload is clicked.
          onRefresh={() => {
            loaded.reload()
          }}
        />
        <div className="space-y-2 px-5 empty:hidden">
          {loaded.error !== '' && <ErrorBanner>{loaded.error}</ErrorBanner>}
          {unrequestFailedHere !== '' && (
            <ErrorBanner
              onClose={() => {
                setUnrequestFailed(null)
              }}
            >
              Couldn’t remove you as a reviewer: {unrequestFailedHere}
            </ErrorBanner>
          )}
          {unassignFailedHere !== '' && (
            <ErrorBanner
              onClose={() => {
                setUnassignFailed(null)
              }}
            >
              Couldn’t unassign you: {unassignFailedHere}
            </ErrorBanner>
          )}
          {(pushedHere !== '' || (review?.stale === true && !loaded.checking && review.fetchedAt !== '')) && (
            <div className="mt-2 flex items-center gap-3 rounded-md border border-warning/60 px-3 py-2 text-sm text-warning">
              <span className="flex-1">
                {pushedHere === '' ? 'This pull request changed since it was read.' : pushedHere}
              </span>
              <button
                type="button"
                onClick={() => {
                  setPushed(null)
                  loaded.reload()
                }}
                className={buttonClass}
              >
                Reload
              </button>
            </div>
          )}
          {fixPass !== undefined && (
            <FixBanner
              pass={fixPass}
              working={fixSession?.state === 'working'}
              agent={fixAgent}
              reviewed={reviewedSince(review?.yourReview, fixPass)}
              onReview={reviewAs}
              canReview={canReview}
              onShow={() => {
                chooseTab('fix')
              }}
              showing={shownTab === 'fix'}
            />
          )}
          {review !== null && (
            <SinceYourReview
              review={review}
              onShow={() => {
                jumpTo('commits', commitsSinceAnchor)
              }}
              busy={act.pending}
              onRerequest={() => {
                run('rerequest_review')
              }}
            />
          )}
          {review !== null && <BehindBase review={review} busy={act.pending} onRun={run} />}
          {review !== null && (
            <HeldRuns
              review={review}
              notice={approvedHere}
              following={loaded.following}
              error={approving ? actError : ''}
              busy={act.pending}
              onApprove={() => {
                run('approve_runs')
              }}
              ignored={ignoring?.names}
              onIgnore={ignoreWorkflow}
              mark={mark}
            />
          )}
          {loaded.patchError !== '' && <ErrorBanner>{loaded.patchError}</ErrorBanner>}
        </div>
        {/* One grid in every state, so the reading banner stays as the inbox's copy of the
            pull request arrives and its seconds run on. Before any copy, each column shows
            placeholders; with nothing read and nothing reading, only the error shows. */}
        {(review !== null || loaded.checking || loaded.error === '') && (
          <PicturesContext value={pictures}>
            <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_22rem]">
              {/* The larger column holds two tabs, each kept mounted while the other shows, so
                  a line comment being written, the files folded, and each tab's place stay. */}
              <section aria-label="Pull request" className="flex min-h-0 flex-col">
                <Tabs
                  baseId={tabsId}
                  label="Pull request"
                  value={shownTab}
                  onChange={chooseTab}
                  tabs={[
                    {
                      value: 'files',
                      label: 'Files',
                      icon: <DocumentIcon className="size-3.5" />,
                      count: review === null ? '' : String(review.totalFiles),
                    },
                    {
                      value: 'comments',
                      label: 'Comments',
                      icon: <CommentIcon className="size-3.5" />,
                      count:
                        review === null || review.fetchedAt === ''
                          ? ''
                          : commentCount(review.timeline.items, review.timeline.before),
                    },
                    {
                      value: 'commits',
                      label: 'Commits',
                      icon: <CommitIcon className="size-3.5" />,
                      count: review === null ? '' : String(review.commits),
                    },
                    ...(fixPass === undefined
                      ? []
                      : [
                          {
                            value: 'fix' as const,
                            label: 'Fix',
                            icon: <ChecklistIcon className="size-3.5" />,
                            count:
                              fixPass.listed && !fixPass.nothing
                                ? `${String(fixPass.fixed)}/${String(fixPass.total)}`
                                : '',
                          },
                        ]),
                  ]}
                  className="flex shrink-0 gap-1 border-b border-border px-4 pt-3"
                />
                {reading && (
                  <div className="shrink-0 px-4 pt-4">
                    <ReadingBanner key={id} target={target} />
                  </div>
                )}
                <TabPanel baseId={tabsId} value={shownTab} className="flex min-h-0 flex-1 flex-col">
                  <Activity mode={shownTab === 'files' ? 'visible' : 'hidden'}>
                    <div className="grid min-h-0 flex-1 grid-cols-[14rem_minmax(0,1fr)]">
                      <aside className="min-h-0 overflow-y-auto border-r border-border p-3">
                        {review === null || (reading && review.files.length === 0) ? (
                          <FileListSkeleton />
                        ) : (
                          <FileList review={review} viewed={draft.viewed} />
                        )}
                      </aside>
                      <main ref={scroller('files')} className="min-h-0 space-y-4 overflow-y-auto p-4">
                        {review === null ? (
                          <>
                            <div className="rounded-md border border-border p-3">
                              <DescriptionSkeleton />
                            </div>
                            <DiffSkeleton />
                          </>
                        ) : (
                          <>
                            <Description
                              author={review.author}
                              openedAt={review.openedAt}
                              editedAt={review.editedAt}
                              body={review.body}
                              bodyTrimmed={review.bodyTrimmed}
                              reactions={review.reactions}
                              url={review.url}
                              reading={reading}
                              read={review.fetchedAt !== ''}
                            />
                            {reading && review.files.length === 0 ? (
                              <DiffSkeleton />
                            ) : (
                              <DiffView
                                review={review}
                                draft={draft}
                                onDraft={onDraft}
                                loading={loaded.loading}
                                onLoad={(paths) => {
                                  void loaded.loadPatches(paths)
                                }}
                                reveal={reveal}
                              />
                            )}
                          </>
                        )}
                      </main>
                    </div>
                  </Activity>
                  <Activity mode={shownTab === 'comments' ? 'visible' : 'hidden'}>
                    <div ref={scroller('comments')} className="min-h-0 flex-1 overflow-y-auto p-4">
                      {review === null || reading ? (
                        <ConversationSkeleton />
                      ) : (
                        <>
                          <div className="mx-auto mb-2 max-w-3xl empty:hidden">
                            <ReadAge mark={mark} fetchedAt={review.fetchedAt} what="the conversation" />
                          </div>
                          <Timeline
                            key={`conversation-${String(id)}`}
                            page={review.timeline}
                            repo={review.repo}
                            author={review.author}
                            lastSeenAt={loaded.lastSeenAt}
                            onEarlier={() => {
                              void loaded.loadEarlier()
                            }}
                            loadingEarlier={loaded.loadingEarlier}
                            earlierError={loaded.earlierError}
                            onQuote={quote}
                            onJump={jump}
                            order={order}
                            onOrder={onOrder}
                            empty={
                              <p className="text-sm text-muted">
                                {review.fetchedAt === '' ? 'Not read from GitHub yet.' : 'No comments yet.'}
                              </p>
                            }
                          />
                        </>
                      )}
                    </div>
                  </Activity>
                  <Activity mode={shownTab === 'commits' ? 'visible' : 'hidden'}>
                    <div ref={scroller('commits')} className="min-h-0 flex-1 overflow-y-auto p-4">
                      {review === null || reading ? (
                        <ConversationSkeleton />
                      ) : (
                        <CommitList
                          key={`commits-${String(id)}`}
                          review={review}
                          onShowPush={(entryId) => {
                            jumpTo('comments', entryAnchor(entryId))
                          }}
                        />
                      )}
                    </div>
                  </Activity>
                  {fixPass !== undefined && (
                    <Activity mode={shownTab === 'fix' ? 'visible' : 'hidden'}>
                      <div ref={scroller('fix')} className="min-h-0 flex-1 overflow-y-auto p-4">
                        <FixTab pass={fixPass} session={fixSession} agent={fixAgent} onUse={useAsReview} />
                      </div>
                    </Activity>
                  )}
                </TabPanel>
              </section>
              {review === null ? (
                <aside className="min-h-0 border-l border-border p-4">
                  <span aria-hidden="true" className="skeleton mb-4 block h-3.5 w-36" />
                  <SummarySkeleton />
                </aside>
              ) : (
                /* The review form sits below the scrolling summary, in no scrolling box of its
                 own, so its menus open over the diff rather than being cut off at the column's
                 edge, and its button never scrolls out of view. The work line sits in the strip
                 above, outside the scroller, so its panel isn't cut off either. */
                <aside className="flex min-h-0 flex-col border-l border-border">
                  {/* How close it is to merging, and the work on it, stay in view while the
                    summary scrolls. */}
                  <div className="shrink-0 space-y-1.5 border-b border-border px-4 py-3">
                    <Readiness review={review} />
                    <WorkLine worktree={worktree} sessions={sessions} agents={launch?.agents ?? []} itemId={id} />
                  </div>
                  <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
                    {reading ? (
                      <SummarySkeleton />
                    ) : (
                      <ReviewSummary
                        review={review}
                        item={item}
                        onFilesSettings={onFilesSettings}
                        onShowReview={showReview}
                        ignored={ignoring?.names}
                        onIgnore={ignoreWorkflow}
                        mark={mark}
                        onRemoveMe={removeMe}
                        onUnassignMe={unassignMe}
                        reviewers={
                          canEditReviewers
                            ? {
                                candidates: reviewers.data,
                                onLearned: (learned) => {
                                  reviewers.set(() => learned)
                                },
                                onEdit: changeReviewers,
                              }
                            : undefined
                        }
                        assignees={
                          review.canEditAssignees
                            ? { reads: assigneeReads, ownLock: ownAssignment, onEdit: changeAssignees }
                            : undefined
                        }
                      />
                    )}
                    <AgentVerdict sessions={sessions} agents={launch?.agents ?? []} onUse={useAsReview} />
                  </div>
                  <div className="shrink-0 border-t border-border p-4">
                    <ReviewComposer
                      review={review}
                      item={item}
                      draft={draft}
                      onDraft={onDraft}
                      reply={reply}
                      selected={selected}
                      onRun={run}
                      busy={act.pending}
                      error={approving ? '' : actError}
                      launch={launch}
                      resolution={resolution}
                      sessions={sessions}
                      onManageReplies={onManageReplies}
                      onRemoveReview={removeMe}
                      textRef={textRef}
                    />
                  </div>
                </aside>
              )}
            </div>
          </PicturesContext>
        )}
      </div>
      {progress !== null && (
        <ActionProgress
          title={progress.title}
          target={progress.target}
          steps={progress.steps}
          staysOpen={progress.staysOpen}
        />
      )}
      {fixReview !== null && fixReview.id === id && review !== null && fixOffer !== undefined && (
        <FixReviewDialog
          review={review}
          verdict={fixReview.verdict}
          offer={fixOffer}
          text={fixReview.text}
          comments={draft.comments.length}
          onSend={sendFixReview}
          onCancel={() => {
            setFixReview(null)
          }}
        />
      )}
      {/* A merge asks with its methods; any other action that asks first, with none. */}
      {confirming !== null &&
        review !== null &&
        (merges(confirming.action) ? (
          <MergeConfirmDialog
            review={review}
            offer={confirming}
            comment={commentFirst(confirming, reply.body, draft.comments.length)}
            onCancel={() => {
              setConfirming(null)
            }}
            onConfirm={(method) => {
              setConfirming(null)
              void send(review, confirming.action, method, confirming.warnings.length > 0)
            }}
          />
        ) : (
          <ActionConfirmDialog
            review={review}
            offer={confirming}
            comment={commentFirst(confirming, sentText(confirming.action, draft, reply.body), draft.comments.length)}
            onCancel={() => {
              setConfirming(null)
            }}
            onConfirm={() => {
              setConfirming(null)
              void send(review, confirming.action, review.defaultMethod, confirming.warnings.length > 0)
            }}
          />
        ))}
    </Sheet>
  )
}

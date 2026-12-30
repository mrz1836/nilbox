import { runRow, type RunRow, type RunRows } from '../../lib/failedRuns'
import type { ThreadGroup } from '../../lib/githubThreads'
import { agentName } from '../../lib/launch'
import { cardSession, runningSession, showable, stateLabel, stateText } from '../../lib/sessions'
import { useNowAs } from '../../lib/useNow'
import type { AgentInfo, InboxItem } from '../../platform'
import { IssueIcon, PullRequestIcon, SparkIcon, TerminalIcon } from '../icons'
import { SessionDot } from '../SessionDot'
import { rowDoneClass } from './EntryRow'

// What a failed workflow run's line shows and does beyond any other notification's
// (ThreadRow), which loads with the first such line.

// OwnerChip relates a failed run to its item in the inbox, as a card's link chip relates a
// pull request to its issue: the item's mark, in its color, and its number. It is no button of
// its own, since the whole line is one; the line's Show in inbox goes there.
function OwnerChip({ item, fix }: { item: InboxItem; fix: boolean }) {
  const pull = item.kind === 'pr'
  const Icon = pull ? PullRequestIcon : IssueIcon
  const words = fix ? 'Its fix, pull request' : pull ? 'Pull request' : 'Issue'

  return (
    <span
      title={`${words} #${String(item.number)}: ${item.title}`}
      className="inline-flex shrink-0 items-center gap-1 rounded-full border border-border px-1.5 text-caption leading-4 font-medium text-muted tabular-nums"
    >
      <Icon className={`size-3 shrink-0 ${item.isDraft ? 'text-muted' : 'text-success'}`} />
      <span className="sr-only">{words} </span>#{item.number}
    </span>
  )
}

// RunSession follows the session launched to fix a failed run, as a card's tag does one on an
// item: its dot, and "Claude · working"; nothing a day after it ended.
function RunSession({ run, agents }: { run: RunRow; agents: readonly AgentInfo[] }) {
  const shownID = useNowAs((now) => cardSession(run.sessions, now)?.id ?? null)
  const shown = run.sessions.find((s) => s.id === shownID)

  if (shown === undefined) {
    return null
  }

  return (
    <span
      title={shown.detail}
      className={`inline-flex shrink-0 items-center gap-1.5 text-caption leading-4 font-medium ${stateText[shown.state]}`}
    >
      <SessionDot state={shown.state} />
      {agentName(agents, shown.agent)} · {stateLabel(shown.state)}
    </span>
  )
}

// RunMarks says, after a failed run's title, which pull request or issue in the inbox it belongs
// to, or else the pull request that fixes it, and where the session fixing it stands.
export function RunMarks({ group, runs }: { group: ThreadGroup; runs: RunRows }) {
  const run = runRow(group, runs)

  if (run === null) {
    return null
  }

  const related = run.owner ?? run.fix

  return (
    <>
      {related !== null && <OwnerChip item={related} fix={run.owner === null} />}
      <RunSession run={run} agents={runs.agents} />
    </>
  )
}

// RunAction is a failed run's own action, before Done: ✦ Fix…, which opens the dialog that
// fixes it, or, while a session is at it, Show, which brings that one's terminal forward, so
// one failure never gets two agents by a stray click.
export function RunAction({ group, runs, busy }: { group: ThreadGroup; runs: RunRows; busy: boolean }) {
  const run = runRow(group, runs)

  if (run === null) {
    return null
  }

  const { title } = group
  const running = runningSession(run.sessions)

  if (running !== null) {
    return (
      <button
        type="button"
        disabled={busy || !showable(running)}
        onClick={() => {
          runs.onShowSession(running.id)
        }}
        aria-label={`Show the session fixing it: ${title}`}
        title="Show the session fixing it in its terminal"
        className={rowDoneClass}
      >
        <TerminalIcon className="size-3.5" />
        <span aria-hidden="true">Show</span>
      </button>
    )
  }

  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => {
        runs.onFix(run)
      }}
      aria-label={`Fix: ${title}`}
      title="Launch an agent to fix it"
      className={rowDoneClass}
    >
      <SparkIcon className="size-3.5 text-accent" />
      <span aria-hidden="true">Fix…</span>
    </button>
  )
}

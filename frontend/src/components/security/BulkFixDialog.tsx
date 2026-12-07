import { useId, useState, type ReactNode } from 'react'

import { alertKindsText } from '../../lib/alertPrompts'
import { all } from '../../lib/call'
import { counted } from '../../lib/format'
import { agentName as agentLabel } from '../../lib/launch'
import { noChoices, repoLaunchRequest, type Choices } from '../../lib/launchChoices'
import {
  bulkOpenLabel,
  bulkRepoOf,
  largeLine,
  launchingOf,
  leftOutLine,
  namesLine,
  sizeLine,
  sizeOf,
  type BulkPick,
  type BulkRepo,
} from '../../lib/securityBulkFix'
import { agentsLine, agentsOf, profilesLine } from '../../lib/securityFix'
import { alertKeysOf, alertsOf, batchPrompts, sizeWarnAbove, uncoveredKinds } from '../../lib/securityRepoFix'
import { useQuery } from '../../lib/useQuery'
import {
  listPrompts,
  listProfiles,
  previewRepoLaunch,
  repoFixPlan,
  resolveRepoLaunches,
  type AgentInfo,
  type RepoTarget,
} from '../../platform'
import { buttonClass, ErrorText, primaryButtonClass, quietButtonClass, smallButtonClass } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { AlertIcon, ShieldAlertIcon, TerminalIcon } from '../icons'
import { LaunchFrame } from '../LaunchDialog'
import { LaunchFields, launchSectionTitle, PromptChoice } from '../LaunchMenu'
import { LaunchPreviewSection, type LaunchSubject } from '../LaunchPreviewSection'
import { Spinner } from '../Spinner'
import type { ToastMessage } from '../Toast'
import { launchWords, retryable, targetProblem, useLaunchQueue, type RowLaunch } from './useLaunchQueue'

export type { BulkPick } from '../../lib/securityBulkFix'

export interface BulkFixDialogProps {
  // picks are the repositories ticked in select mode, each with its fixes ticked, in Go's
  // order.
  picks: readonly BulkPick[]
  // agents are the coding agents, with the company whose models each runs.
  agents: readonly AgentInfo[]
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // samples reports sample alerts standing in (View.samples): the dialog shows what it
  // would launch, and launches nothing.
  samples?: boolean
  // onLaunched hears a repository's session start, by its card's key, with the keys of its
  // fixes ticked, which select mode then unticks: those launched, and those left for the
  // next pass.
  onLaunched?: ((card: string, units: readonly string[]) => void) | undefined
  onClose: () => void
  // onReport says, in the tab's toast, what started and what didn't once the dialog closed
  // while its launches ran.
  onReport: (message: Omit<ToastMessage, 'id'>) => void
}

interface BulkRowProps {
  bulk: BulkRepo | undefined
  pick: BulkPick
  worst: boolean
  target: RepoTarget | undefined
  checked: boolean
  held: string
  locked: boolean
  cloneWhere: string
  launch: RowLaunch | undefined
  onChange: (on: boolean) => void
  onConfirm: () => void
}

// BulkRow is one repository of the dialog, in the merged-branches dialog's style, as the
// Fix dialog by fix lists its repositories: its box, its name, the fixes its session takes
// and the alerts they clear, their names, and, when it can't launch or something is worth
// knowing, why (its size, the ticked fixes left out since, Not cloned); once launched, how
// its launch went, a hold with the way to start beside it.
function BulkRow({
  bulk,
  pick,
  worst,
  target,
  checked,
  held,
  locked,
  cloneWhere,
  launch,
  onChange,
  onConfirm,
}: BulkRowProps) {
  const repo = `${pick.owner}/${pick.name}`
  const launching = bulk === undefined ? [] : launchingOf(bulk.units, worst)
  const size = bulk === undefined ? '' : sizeLine(launching.length)
  const left = bulk === undefined ? '' : leftOutLine(bulk.leftOut)
  const rest = bulk === undefined ? 0 : bulk.units.length - launching.length
  const notCloned = launch === undefined && target !== undefined && !target.clone.cloned && held === ''
  const status = launch === undefined ? null : launchWords(launch, repo)
  // off is a box the user can't tick now: its plan still reading, held, or launching.
  const off = bulk === undefined || held !== '' || locked

  return (
    <li data-bulk-row={repo}>
      <label
        className={`flex items-start gap-2.5 rounded-md px-2 py-1.5 ${off ? 'cursor-default' : 'cursor-pointer hover:bg-raised'}`}
      >
        <input
          type="checkbox"
          aria-label={repo}
          checked={bulk !== undefined && held === '' && checked}
          disabled={off}
          onChange={(e) => {
            onChange(e.target.checked)
          }}
          className="checkbox mt-0.5"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex items-center gap-2">
            <span className={`min-w-0 truncate text-body ${held === '' ? 'text-text' : 'text-muted'}`}>
              <span className="text-muted">{pick.owner}/</span>
              <span className="font-medium">{pick.name}</span>
            </span>
            {bulk !== undefined && (
              <span className="ml-auto shrink-0 text-xs text-muted tabular-nums">
                {counted(launching.length, 'fix', 'fixes')} · {counted(alertsOf(launching), 'alert', 'alerts')}
              </span>
            )}
          </span>
          {launching.length > 0 && <span className="truncate text-xs text-muted">{namesLine(launching)}</span>}
          {launch === undefined && held !== '' && <span className="text-xs text-warning">Not ticked: {held}</span>}
          {launch === undefined && held === '' && size !== '' && <span className="text-xs text-warning">{size}</span>}
          {launch === undefined && worst && rest > 0 && (
            <span className="text-xs text-muted">
              The {counted(launching.length, 'worst', 'worst')} now; {counted(rest, 'fix waits', 'fixes wait')} for the
              next pass.
            </span>
          )}
          {launch === undefined && left !== '' && <span className="text-xs text-muted">{left}</span>}
          {notCloned && <span className="text-xs text-muted">Not cloned: clones into {cloneWhere} first.</span>}
        </span>
      </label>
      {status !== null && launch !== undefined && (
        <p
          role={launch.kind === 'failed' ? 'alert' : 'status'}
          className={`flex flex-wrap items-center gap-2 pr-2 pb-1 pl-8.5 text-xs ${status.tone}`}
        >
          {(launch.kind === 'cloning' || launch.kind === 'starting') && <Spinner className="size-3" />}
          <span>{status.text}</span>
          {launch.kind === 'held' && (
            <button type="button" onClick={onConfirm} className={quietButtonClass}>
              Start beside it…
            </button>
          )}
        </p>
      )}
    </li>
  )
}

// BulkFixDialog is select mode's Fix, one session each (Labs): one session, one worktree,
// and one pull request for each repository ticked, of the fixes ticked there, in the launch
// options' own frame (LaunchFrame). It reads each repository's plan (RepoFixPlan, the one
// its own Fix dialog reads, a local read for each), and lists the repositories as the Fix
// dialog by fix does: each ticked to start, with the fixes its session takes, worst first,
// and the alerts they clear; held, saying why, while nothing ticked there is still to do,
// it holds more than one checklist does (50), or Go says it can't launch; and the ticked
// fixes a launch claimed since, left out and counted. Past 10 fixes in a session it warns
// that large sessions stall, and offers the 10 worst of each, as pass 1: the rest wait for
// the next pass, which each card offers once this one's pull request merges. Then the
// launch options with the batch prompts alone (batchPrompts), each repository on its own
// launch defaults (ResolveRepos), the profile never chosen here, and the first one's preview.
//
// Open launches each through the launch queue the Fix dialogs share (useLaunchQueue), one
// after another: a repository not cloned is cloned first, then its one session names every
// alert of its fixes (RepoLaunchRequest.alerts), which Go takes whole as units, claims for
// its batch, and fills the checklist with. Each that starts unticks its repository's fixes in
// select mode (onLaunched), those left for the next pass too.
export default function BulkFixDialog({
  picks,
  agents,
  cloneWhere,
  samples = false,
  onLaunched,
  onClose,
  onReport,
}: BulkFixDialogProps) {
  const id = useId()
  const [choices, setChoices] = useState<Choices>(noChoices)
  // worst takes the 10 worst fixes of each repository, pass 1, the rest left for the next.
  const [worst, setWorst] = useState(false)
  const queue = useLaunchQueue({
    agents,
    onClose,
    onReport,
    onStarted: (key) => {
      const pick = picks.find((p) => `${p.owner}/${p.name}` === key)

      if (pick !== undefined) {
        onLaunched?.(pick.card, pick.units)
      }
    },
  })
  const { ticks, launches, running, close } = queue
  const repos = picks.map((p) => `${p.owner}/${p.name}`)
  const reposKey = repos.join('\u0000')

  const plans = useQuery(() => all(repos.map((r) => repoFixPlan(r))), [reposKey])
  const config = useQuery(() => all([listPrompts(), listProfiles()]), [])
  const bulks = plans.data?.map((plan, i) => {
    const pick = picks[i]

    return pick === undefined ? undefined : bulkRepoOf(pick, plan)
  })
  const bulkOf = (i: number) => bulks?.[i]
  const sample = samples || plans.data?.some((p) => p.samples) === true
  const units = (bulks ?? []).flatMap((b) => b?.units ?? [])
  const offered = config.data === undefined ? [] : batchPrompts(config.data[0], units)
  const profiles = config.data?.[1] ?? []
  const promptId = choices.promptId !== 0 ? choices.promptId : (offered[0]?.id ?? 0)
  const prompt = offered.find((p) => p.id === promptId)
  const targets = useQuery(
    () => resolveRepoLaunches({ repos, promptId, agent: choices.agent }),
    [reposKey, promptId, choices.agent],
    { enabled: promptId !== 0 },
  )
  const targetOf = (repo: string) => targets.data?.find((t) => t.repo.toLowerCase() === repo.toLowerCase())

  // heldWhy is why the repository at i can't launch, '' when it can.
  const heldWhy = (i: number): string => {
    const bulk = bulkOf(i)

    if (bulk === undefined) {
      return ''
    }

    if (bulk.units.length === 0) {
      return 'nothing ticked here is still to do.'
    }

    if (sizeOf(launchingOf(bulk.units, worst).length) === 'over') {
      return `over 50 fixes in one session. Take the ${String(sizeWarnAbove)} worst of each to launch it.`
    }

    return targetProblem(targetOf(bulk.repo))
  }
  // open reports a repository the user may tick now: read, able to launch, and not done
  // with its launch.
  const open = (i: number) => bulkOf(i) !== undefined && heldWhy(i) === '' && retryable(launches.get(repos[i] ?? ''))
  const chosen = picks.flatMap((_, i) => {
    const bulk = bulkOf(i)

    return bulk !== undefined && open(i) && ticks.on(bulk.repo, true) ? [bulk] : []
  })
  const chosenTargets = chosen.map((b) => targetOf(b.repo)).filter((t): t is RepoTarget => t !== undefined)
  const launchingAll = chosen.flatMap((b) => launchingOf(b.units, worst))
  const uncovered = uncoveredKinds(prompt, launchingAll)
  // lead is the first repository ticked with a clone, whose launch the preview shows and
  // whose settings the launch options start from.
  const lead = chosen.find((b) => targetOf(b.repo)?.clone.cloned === true)
  const leadTarget = lead === undefined ? undefined : targetOf(lead.repo)
  const resolved = (leadTarget ?? chosenTargets[0])?.resolution ?? null
  // While the repositories ticked land on different agents and none is chosen, each
  // launches its own agent with its own model, effort, and Fast mode.
  const inheritedAgents = chosenTargets.flatMap((t) => (t.resolution === null ? [] : [t.resolution.agentInherited]))
  const mixed = choices.agent === '' && new Set(inheritedAgents).size > 1
  const sent: Choices = mixed
    ? { ...choices, profile: '', model: null, effort: null, fast: null }
    : { ...choices, profile: '' }
  const names = agentsOf(chosenTargets).map((a) => agentLabel(agents, a))
  const canOpen =
    !sample &&
    !running &&
    chosen.length > 0 &&
    chosenTargets.length === chosen.length &&
    prompt !== undefined &&
    uncovered.length === 0 &&
    !targets.pending &&
    targets.error === ''

  const choose = (next: Choices) => {
    setChoices({ ...next, profile: '' })
    queue.setError('')
  }

  // openAll launches each repository ticked through the queue, one after another, each
  // with every alert of the fixes its session takes, with the choices to send as the click
  // found them.
  const openAll = () => {
    const sending = sent
    const takeWorst = worst

    return queue.openAll(
      chosen.flatMap((bulk) => {
        const target = targetOf(bulk.repo)
        const alerts = alertKeysOf(launchingOf(bulk.units, takeWorst))

        return target === undefined
          ? []
          : [
              {
                key: bulk.repo,
                repo: bulk.repo,
                cloned: target.clone.cloned,
                dir: target.clone.dir,
                request: (dir: string) => ({ ...repoLaunchRequest(bulk.repo, dir, promptId, sending), alerts }),
              },
            ]
      }),
    )
  }

  // subject is the lead repository's launch, as the launch options plan it.
  const subject: LaunchSubject | null =
    lead === undefined || leadTarget === undefined || sample
      ? null
      : {
          kind: '',
          trusted: true,
          key: JSON.stringify([lead.repo, leadTarget.clone.dir, alertKeysOf(launchingOf(lead.units, worst))]),
          preview: (c) =>
            previewRepoLaunch({
              ...repoLaunchRequest(lead.repo, leadTarget.clone.dir, c.promptId, { ...c, profile: '' }),
              alerts: alertKeysOf(launchingOf(lead.units, worst)),
            }),
        }

  const large = largeLine((bulks ?? []).filter((b): b is BulkRepo => b !== undefined))
  const profileLine = profilesLine(chosenTargets)
  const agentLine = agentsLine(chosenTargets, agents)
  const warnings = [
    config.data !== undefined && offered.length === 0
      ? 'No prompt in your library fixes many alerts at once: restore the Fix repository alerts starter on the Prompts page.'
      : '',
    prompt !== undefined && uncovered.length > 0
      ? `“${prompt.nickname}” doesn’t fix ${alertKindsText(uncovered)}: untick those repositories, or choose another prompt.`
      : '',
  ].filter((w) => w !== '')

  const repositories = (
    <div className="px-1.5 pt-2 pb-1">
      <div className="flex items-baseline justify-between gap-2 pr-2">
        <p id={`${id}-repos`} className={launchSectionTitle}>
          Repositories
        </p>
        <span className="text-xs tabular-nums">
          {chosen.length} of {picks.length} ticked · {counted(launchingAll.length, 'fix', 'fixes')}
        </span>
      </div>
      {large !== '' && (
        <div
          data-guard={worst ? 'worst' : 'large'}
          className="mx-2 mb-2 flex flex-wrap items-center gap-x-2.5 gap-y-1.5 rounded-lg border border-warning/35 bg-warning/10 px-2.5 py-1.5 text-xs"
        >
          <AlertIcon className="size-3.5 shrink-0 text-warning" />
          <span className="min-w-0 grow basis-36 text-text">
            {worst ? (
              <>
                <strong className="font-semibold">Pass 1 now: the {sizeWarnAbove} worst of each.</strong> Each card
                offers the next pass once this one’s pull request merges.
              </>
            ) : (
              <>
                <strong className="font-semibold">Large sessions stall:</strong> {large}
              </>
            )}
          </span>
          <button
            type="button"
            disabled={running}
            onClick={() => {
              setWorst(!worst)
            }}
            className={smallButtonClass}
          >
            {worst ? 'Take them all' : `Take the ${String(sizeWarnAbove)} worst of each`}
          </button>
        </div>
      )}
      <ul
        aria-labelledby={`${id}-repos`}
        className="mx-2 max-h-[30vh] divide-y divide-border overflow-y-auto rounded-md border border-border"
      >
        {picks.map((pick, i) => {
          const repo = repos[i] ?? ''

          return (
            <BulkRow
              key={repo}
              bulk={bulkOf(i)}
              pick={pick}
              worst={worst}
              target={targetOf(repo)}
              checked={ticks.on(repo, true)}
              held={heldWhy(i)}
              locked={running || !retryable(launches.get(repo))}
              cloneWhere={cloneWhere}
              launch={launches.get(repo)}
              onChange={(on) => {
                ticks.set([repo], on)
              }}
              onConfirm={() => {
                queue.confirmHold(repo)
              }}
            />
          )
        })}
      </ul>
    </div>
  )

  const promptChoice = (
    <PromptChoice
      id={id}
      value={promptId}
      options={offered.map((p) => ({ id: p.id, label: p.nickname }))}
      about={prompt === undefined || prompt.name === prompt.nickname ? '' : prompt.name}
      disabled={running}
      onChange={(next) => {
        choose({ ...choices, promptId: next })
      }}
    />
  )

  let options: ReactNode

  if (config.data === undefined) {
    options =
      config.error === '' ? (
        <p role="status" className="flex items-center gap-2 px-3.5 py-3 text-muted">
          <Spinner />
          Loading the launch settings…
        </p>
      ) : (
        <div className="px-3.5 py-3">
          <ErrorBanner>Couldn’t load the launch settings: {config.error}</ErrorBanner>
        </div>
      )
  } else if (prompt === undefined) {
    options = null
  } else if (resolved === null) {
    options = (
      <div className="flex flex-col gap-2 px-3.5 py-3">
        {promptChoice}
        {targets.pending || plans.data === undefined ? (
          <p role="status" className="flex items-center gap-2 text-muted">
            <Spinner />
            Working out each repository’s launch settings…
          </p>
        ) : (
          <ErrorText error={targets.error !== '' ? targets.error : 'Tick a repository that can launch to go on.'} />
        )}
      </div>
    )
  } else {
    options = (
      <>
        <LaunchFields
          subject={{ kind: '', trusted: true }}
          resolved={resolved}
          choices={choices}
          onChoices={choose}
          agents={agents}
          profiles={profiles}
          resolveError={targets.error}
          prompt={promptChoice}
          inheritedAgents={inheritedAgents}
          profile={
            <div className="flex flex-col gap-0.5 text-xs">
              <p className="text-text">{profileLine === '' ? 'Each repository on its own profile' : profileLine}</p>
              {agentLine !== '' && <p className="text-text">{agentLine}</p>}
              <p className="text-muted">
                Each repository launches on its own launch defaults, its org’s profile above all: the profile isn’t
                changed here.
              </p>
            </div>
          }
          worktree={
            <label className="flex items-center gap-2">
              <input type="checkbox" checked disabled className="checkbox" />
              <span className="text-muted">Start in a worktree</span>
              <span className="ml-auto text-caption text-muted">always, one for each repository</span>
            </label>
          }
        />
        {subject === null ? (
          <p className="border-t border-border px-3.5 py-2.5 text-xs text-muted">
            {sample ? 'Sample alerts plan no launch.' : 'The preview shows once a ticked repository is cloned.'}
          </p>
        ) : (
          <LaunchPreviewSection
            subject={subject}
            choices={{ ...sent, promptId }}
            label={`Preview ${lead?.repo ?? ''}’s launch`}
          />
        )}
      </>
    )
  }

  const title = `Fix ${counted(picks.length, 'repository', 'repositories')}`

  return (
    <LaunchFrame
      id={id}
      label={title}
      title={title}
      about={
        <>
          <ShieldAlertIcon className="size-3.5 shrink-0" />
          <span className="truncate">One session each · a worktree and a pull request each</span>
        </>
      }
      aboutTitle="One session for each repository, each in a worktree of its own, each with one pull request"
      onClose={close}
    >
      <div className="flex min-h-0 flex-col text-sm">
        <div className="min-h-0 overflow-y-auto overscroll-contain">
          {plans.error !== '' && (
            <div className="px-3.5 pt-2.5">
              <ErrorBanner>Couldn’t read the fixes ticked: {plans.error}</ErrorBanner>
            </div>
          )}
          {plans.data === undefined && plans.error === '' && (
            <p role="status" className="flex items-center gap-2 px-3.5 pt-2.5 text-muted">
              <Spinner />
              Reading the fixes ticked…
            </p>
          )}
          {repositories}
          {warnings.map((w) => (
            <p key={w} className="mx-3.5 mt-1 mb-2 flex items-start gap-1.5 text-xs text-warning">
              <AlertIcon className="mt-0.5 size-3.5 shrink-0" />
              {w}
            </p>
          ))}
          {options !== null && <div className="mt-1 border-t border-border">{options}</div>}
        </div>
        <div className="flex shrink-0 flex-col gap-2 border-t border-border px-3 py-2.5">
          {sample && (
            <p role="status" className="text-xs text-muted">
              Sample alerts, on sample repositories: this shows what a fix offers, and launches nothing.
            </p>
          )}
          <ErrorText error={queue.error} />
          {running && (
            <p className="text-xs text-muted">
              Closing stops the launches after the one under way; the rest stay ticked to do.
            </p>
          )}
          <div className="flex items-center justify-end gap-2">
            <button type="button" onClick={close} className={`${buttonClass} shrink-0`}>
              {queue.launched ? 'Done' : 'Cancel'}
            </button>
            {(!queue.launched || picks.some((_, i) => open(i))) && (
              <button
                type="button"
                disabled={!canOpen}
                onClick={() => {
                  void openAll()
                }}
                className={`${primaryButtonClass} shrink-0`}
              >
                <TerminalIcon className="size-4" />
                {running ? 'Opening…' : bulkOpenLabel(chosen.length, launchingAll.length, names)}
              </button>
            )}
          </div>
        </div>
      </div>
      {queue.hold(names[0] ?? '')}
    </LaunchFrame>
  )
}

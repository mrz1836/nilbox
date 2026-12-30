import { useId, type ReactNode } from 'react'

import { all } from '../../lib/call'
import { agentName as agentLabel } from '../../lib/launch'
import { repoLaunchRequest } from '../../lib/launchChoices'
import { moreJobsText, pullsText, runPrompts } from '../../lib/failedRuns'
import { shortCommit } from '../../lib/git'
import { formatAgo, formatFull } from '../../lib/time'
import { useQuery } from '../../lib/useQuery'
import {
  findFailedRun,
  listAgents,
  listProfiles,
  listPrompts,
  openExternal,
  resolveRepoLaunches,
  type GitHubThread,
  type InboxItem,
  type RepoTarget,
  type WorkflowRun,
} from '../../platform'
import { buttonClass, captionClass, ErrorText, inkLinkClass, linkClass, primaryButtonClass } from '../controls'
import { AlertIcon, CircleCheckIcon, ExternalIcon, InfoIcon, TerminalIcon, XIcon } from '../icons'
import { LaunchFrame } from '../LaunchDialog'
import { LaunchFields, PromptChoice } from '../LaunchMenu'
import { LaunchPreviewSection } from '../LaunchPreviewSection'
import { RelativeTime } from '../RelativeTime'
import { targetProblem } from '../security/useLaunchQueue'
import { Spinner } from '../Spinner'
import { useRepoLaunch } from '../useRepoLaunch'

// jobsShown is how many failed jobs the dialog names; the run's page has the rest.
const jobsShown = 5

export interface FailedRunDialogProps {
  // thread is GitHub's notification of the run, which names its workflow and its branch.
  thread: GitHubThread
  // owner is the pull request or the issue in the inbox the run belongs to, or null.
  owner: InboxItem | null
  // fixChecks is the inbox's own launch for a pull request's failing checks, which fixes a
  // run of one the inbox holds, its button drawn with buttonClass, or null while it can't show.
  fixChecks: (pull: InboxItem, buttonClass: string) => ReactNode
  // onShowItem shows an item in the inbox.
  onShowItem: (itemId: number) => void
  // onOpenPrompts opens the Prompts page.
  onOpenPrompts: () => void
  onClose: () => void
}

// OutLink is a link that opens GitHub.
function OutLink({ url, label, children }: { url: string; label?: string; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      onClick={() => {
        openExternal(url)
      }}
      className={`${linkClass} inline-flex items-center gap-1`}
    >
      {children}
      <ExternalIcon className="size-3" />
    </button>
  )
}

// Note is a line the dialog says of the run before the launch, in its tone.
function Note({ tone, children }: { tone: 'good' | 'info' | 'warning'; children: ReactNode }) {
  const Icon = { good: CircleCheckIcon, info: InfoIcon, warning: AlertIcon }[tone]
  const color = { good: 'text-success', info: 'text-info', warning: 'text-warning' }[tone]

  return (
    <p className="flex items-start gap-1.5 text-xs text-text">
      <Icon className={`mt-px size-3.5 shrink-0 ${color}`} />
      <span>{children}</span>
    </p>
  )
}

// RunFacts says what failed: the commit the run was on and when it ended, its failed jobs,
// each with the step that did, and then what a fix should know first, such as that the
// workflow passed on the branch since.
function RunFacts({ run, owner }: { run: WorkflowRun; owner: InboxItem | null }) {
  const id = useId()
  const more = moreJobsText(run.jobCount, Math.min(run.jobs.length, jobsShown))
  const elsewhere = owner === null ? run.pulls : []

  return (
    <div className="flex flex-col gap-2 px-3.5 pt-3 pb-3">
      <div className="flex items-baseline justify-between gap-3">
        <p className="min-w-0 truncate text-xs text-muted">
          <span className="text-text">{run.title}</span>
          {' · '}
          <span className="font-mono">{shortCommit(run.commit)}</span>
          {' · '}
          <span title={formatFull(run.endedAt)}>
            <RelativeTime iso={run.endedAt} show={formatAgo} />
          </span>
        </p>
        <span className="shrink-0 text-xs">
          <OutLink url={run.url}>View run</OutLink>
        </span>
      </div>
      {run.jobs.length > 0 && (
        <div>
          <p id={`${id}-jobs`} className="sr-only">
            Failed jobs
          </p>
          <ul aria-labelledby={`${id}-jobs`} className="flex flex-col gap-1 rounded-md bg-background/60 px-2.5 py-2">
            {run.jobs.slice(0, jobsShown).map((job) => (
              <li key={`${job.url} ${job.name}`} className="flex min-w-0 items-start gap-1.5 text-xs">
                <XIcon className="mt-px size-3.5 shrink-0 text-danger" />
                <span className="min-w-0">
                  <button
                    type="button"
                    title="Open the job on GitHub"
                    onClick={() => {
                      openExternal(job.url === '' ? run.url : job.url)
                    }}
                    className={`${inkLinkClass} text-left font-medium break-words`}
                  >
                    {job.name}
                  </button>
                  {job.step !== '' && <span className="text-muted"> · {job.step}</span>}
                </span>
              </li>
            ))}
            {more !== '' && <li className="pl-5 text-xs text-muted">{more}</li>}
          </ul>
        </div>
      )}
      {run.since === 'passed' && (
        <Note tone="good">
          {run.workflow} has passed on {run.ref} since, so this may be fixed already.{' '}
          <OutLink url={run.sinceUrl} label="View the run that passed">
            View
          </OutLink>
        </Note>
      )}
      {run.since === 'running' && (
        <Note tone="info">
          {run.workflow} is running again on {run.ref}.{' '}
          <OutLink url={run.sinceUrl} label="View the run under way">
            View
          </OutLink>
        </Note>
      )}
      {elsewhere.length > 0 && (
        <Note tone="info">
          It’s for {pullsText(elsewhere)}, which {elsewhere.length === 1 ? 'isn’t' : 'aren’t'} in your inbox.
        </Note>
      )}
    </div>
  )
}

// whereWords say where the fix works: its worktree, by the name the plan gives it once there
// is one, and the branch it starts from, with why when that isn't the run's own.
function whereWords(run: WorkflowRun, target: RepoTarget, worktree: string, base: string): string {
  const from = base === '' ? '' : ` off ${base}`
  const where = worktree === '' ? `Runs in a new worktree${from}.` : `Runs in a new worktree, ${worktree},${from}.`
  const clone = target.clone.cloned
    ? ' Your clone isn’t touched.'
    : ` Not cloned yet: clones into ${target.clone.dir} first.`
  const why =
    run.refKind === 'tag'
      ? ` The tag ${run.ref} stays as it is: a fix ships in the next version.`
      : run.refKind === 'gone'
        ? ` The branch ${run.ref} is gone.`
        : ''

  return `${where}${clone}${why}`
}

// Loading says the dialog is waiting on what.
function Loading({ children }: { children: ReactNode }) {
  return (
    <p role="status" className="flex items-center gap-2 px-3.5 py-3 text-muted">
      <Spinner />
      {children}
    </p>
  )
}

// FailedRunDialog fixes a workflow run GitHub notified the user of. As it opens, it looks the
// run up on GitHub (two requests; the list it opens from sends none) and shows what failed. A
// run of a pull request the inbox holds is fixed there, by the inbox's own launch for failing
// checks, on the pull request's branch and in its worktree, so one pull request never has two
// agents at it. Any other, as a release's, a schedule's, or the default branch's, is launched
// here, as the Deps page launches an upgrade (useRepoLaunch): a prompt for failed runs, the
// app's own starter first, in a new worktree of its own, with the launch options' settings
// and a preview of exactly what it runs. It says first when the workflow has passed since,
// which needs no agent; and a run on a fork's branch, which nothing here can push to, is only
// shown.
export default function FailedRunDialog({
  thread,
  owner,
  fixChecks,
  onShowItem,
  onOpenPrompts,
  onClose,
}: FailedRunDialogProps) {
  const id = useId()
  const repo = `${thread.owner}/${thread.name}`
  const { workflow, branch } = thread.failedRun
  const found = useQuery(
    () => findFailedRun({ repo, workflow, branch, at: thread.updatedAt }),
    [repo, workflow, branch, thread.updatedAt],
  )
  const run = found.data
  const pull = owner?.kind === 'pr' ? owner : null
  // launches is whether the fix is launched from here: not for a pull request's run, nor a
  // fork's.
  const launches = run !== undefined && pull === null && run.fork === ''

  const config = useQuery(() => all([listPrompts(), listAgents(), listProfiles()]), [])
  const prompts = runPrompts(config.data?.[0] ?? [])
  const agents = config.data?.[1] ?? []
  const profiles = config.data?.[2] ?? []
  const defaultPrompt = prompts[0]?.id ?? 0
  // target is the repository's launch before any clone: where its clone is, or would be made,
  // and why it can't launch.
  const targets = useQuery(
    () => resolveRepoLaunches({ repos: [repo], promptId: defaultPrompt, agent: '' }),
    [repo, defaultPrompt],
    { enabled: launches && defaultPrompt !== 0 },
  )
  const target = targets.data?.[0]
  const launch = useRepoLaunch({
    repo,
    dir: target?.clone.cloned === true ? target.clone.dir : '',
    agents,
    defaultPrompt,
    request: (dir, promptId, choices) => ({ ...repoLaunchRequest(repo, dir, promptId, choices), run: run?.key ?? '' }),
    enabled: launches && target !== undefined && targetProblem(target) === '',
    onClose,
  })
  const { choices, choose, promptId, started } = launch
  const resolution = launch.resolution ?? target?.resolution ?? null
  const chosen = prompts.find((p) => p.id === promptId)
  const worktree = launch.plan?.worktree
  const agentName = choices.agent !== '' ? agentLabel(agents, choices.agent) : (resolution?.agent.name ?? '')
  const problem = targetProblem(target)

  // options is the launch's own part of the dialog.
  let options: ReactNode = null

  if (launches && config.error !== '') {
    options = (
      <ErrorText error={config.error} className="px-3.5 py-3">
        Could not load the launch settings:{' '}
      </ErrorText>
    )
  } else if (launches && config.data !== undefined && prompts.length === 0) {
    options = (
      <div className="flex flex-col gap-2 px-3.5 py-3">
        <p className="flex items-start gap-2 text-warning">
          <AlertIcon className="mt-0.5 size-4 shrink-0" />
          No prompt in your library is for failed runs. Write one for repositories that uses {'{{.RunURL}}'}.
        </p>
        <button type="button" onClick={onOpenPrompts} className={`${linkClass} self-start`}>
          Open the Prompts page
        </button>
      </div>
    )
  } else if (launches && targets.error !== '') {
    options = <ErrorText error={targets.error} className="px-3.5 py-3" />
  } else if (launches && problem !== '') {
    options = <ErrorText error={problem} className="px-3.5 py-3" />
  } else if (launches && (target === undefined || resolution === null)) {
    options = launch.error === '' && <Loading>Working out the launch settings…</Loading>
  } else if (launches && target !== undefined && resolution !== null) {
    options = (
      <>
        <LaunchFields
          subject={launch.subject}
          resolved={resolution}
          choices={choices}
          onChoices={choose}
          agents={agents}
          profiles={profiles}
          resolveError=""
          prompt={
            <PromptChoice
              id={id}
              value={promptId}
              options={prompts.map((p) => ({ id: p.id, label: p.nickname }))}
              about={chosen === undefined || chosen.name === chosen.nickname ? '' : chosen.name}
              disabled={launch.starting}
              onChange={(next) => {
                choose({ ...choices, promptId: next })
              }}
              onManage={onOpenPrompts}
            />
          }
          worktree={
            <p className="text-text">
              {whereWords(run, target, worktree?.name ?? '', worktree?.base ?? run.startsFrom)}
            </p>
          }
        />
        {target.clone.cloned && (
          <LaunchPreviewSection
            subject={launch.subject}
            choices={{ ...choices, promptId }}
            label="Preview the launch"
          />
        )}
      </>
    )
  }

  return (
    <LaunchFrame
      id={id}
      label="Fix a failed run"
      title="Fix a failed run"
      about={
        <>
          <XIcon className="size-3.5 shrink-0 text-danger" />
          <span className="truncate">
            <span className="font-medium text-text">{repo}</span>
            {` · ${workflow} on ${branch}`}
          </span>
        </>
      }
      aboutTitle={`${repo} · ${workflow} on ${branch}`}
      onClose={onClose}
    >
      {/* No column here takes flex-1, which the desktop's WebKit would draw empty (see
          LaunchFrame): the options scroll, and the buttons stay in view under them. */}
      <div className="flex min-h-0 flex-col text-sm">
        <div className="min-h-0 overflow-y-auto overscroll-contain">
          {started !== null ? (
            <div role="status" className="flex flex-col gap-2 px-3.5 py-3">
              <p className="text-text">{`The fix started in ${started.worktree}.`}</p>
              <p className="flex items-start gap-1.5 text-warning">
                <AlertIcon className="mt-0.5 size-3.5 shrink-0" />
                <span>{started.notice}</span>
              </p>
            </div>
          ) : (
            <>
              {run !== undefined ? (
                <RunFacts run={run} owner={owner} />
              ) : found.error === '' ? (
                <Loading>Finding the run on GitHub…</Loading>
              ) : (
                <div className="flex flex-col items-start gap-2 px-3.5 py-3">
                  <ErrorText error={found.error} />
                  <button
                    type="button"
                    onClick={() => {
                      void found.refetch()
                    }}
                    className={buttonClass}
                  >
                    Try again
                  </button>
                </div>
              )}
              {pull !== null && (
                <div className="flex flex-col gap-1 border-t border-border px-3.5 py-3">
                  <p className={captionClass}>Pull request</p>
                  <p className="text-text">
                    <span className="font-medium">#{pull.number}</span> {pull.title}
                  </p>
                  <p className="text-xs text-muted">
                    The run is on its branch, so it’s fixed there, in the pull request’s own worktree.
                  </p>
                </div>
              )}
              {run !== undefined && pull === null && run.fork !== '' && (
                <div className="border-t border-border px-3.5 py-3">
                  <Note tone="warning">
                    The run is on a branch of {run.fork}, a fork, so it can’t be fixed from here. Fix it from its pull
                    request.
                  </Note>
                </div>
              )}
              {options !== null && options !== false && <div className="border-t border-border">{options}</div>}
            </>
          )}
        </div>
        <div className="flex shrink-0 flex-col gap-2 border-t border-border px-3 py-2.5">
          <ErrorText error={launch.error} />
          <div className="flex flex-wrap items-center justify-end gap-2">
            <button type="button" onClick={onClose} className={`${buttonClass} shrink-0`}>
              {started !== null || pull !== null ? 'Close' : 'Cancel'}
            </button>
            {pull !== null && (
              <>
                <button
                  type="button"
                  onClick={() => {
                    onClose()
                    onShowItem(pull.id)
                  }}
                  className={`${buttonClass} shrink-0`}
                >
                  Show in inbox
                </button>
                {fixChecks(pull, primaryButtonClass)}
              </>
            )}
            {launches && started === null && prompts.length > 0 && (
              <button
                type="button"
                disabled={!launch.canStart || problem !== ''}
                onClick={launch.start}
                className={`${primaryButtonClass} shrink-0`}
              >
                <TerminalIcon className="size-4" />
                {launch.cloning
                  ? 'Cloning…'
                  : launch.starting
                    ? 'Starting the fix…'
                    : agentName === ''
                      ? 'Fix it'
                      : `Fix in ${agentName}`}
              </button>
            )}
          </div>
        </div>
      </div>
      {launch.hold}
    </LaunchFrame>
  )
}

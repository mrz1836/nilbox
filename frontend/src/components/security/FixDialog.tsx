import { useEffect, useId, useRef, useState, type ReactNode } from 'react'

import { alertKindInfo } from '../../lib/alertPrompts'
import { all, attempt } from '../../lib/call'
import { agentName as agentLabel } from '../../lib/launch'
import { noChoices, repoLaunchRequest, type Choices } from '../../lib/launchChoices'
import { alertWhere, contextLine } from '../../lib/security'
import {
  agentsLine,
  agentsOf,
  fixPrompts,
  fixRows,
  heldCount,
  openLabel,
  profilesLine,
  providerOf,
  readsSecret,
  revokedFor,
  revokeLabel,
  revokeWhy,
  type FixRow,
} from '../../lib/securityFix'
import { useQuery } from '../../lib/useQuery'
import {
  cloneRepository,
  focusSession,
  getDefaultPrompts,
  launchRepo,
  listPrompts,
  listProfiles,
  previewRepoLaunch,
  resolveRepoLaunches,
  type AgentInfo,
  type LaunchHold,
  type LaunchResult,
  type RepoLaunchRequest,
  type RepoTarget,
  type SecurityCard,
} from '../../platform'
import { buttonClass, ErrorText, fieldClass, primaryButtonClass, quietButtonClass } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { AlertIcon, ShieldAlertIcon, TerminalIcon } from '../icons'
import { LaunchFrame } from '../LaunchDialog'
import { LaunchHoldDialog } from '../LaunchHoldDialog'
import { LaunchFields, launchSectionTitle } from '../LaunchMenu'
import { LaunchPreviewSection, type LaunchSubject } from '../LaunchPreviewSection'
import { Spinner } from '../Spinner'
import { useTicks } from '../worktrees/BranchChoices'
import { StateTag } from './parts'

export interface FixDialogProps {
  // card is the card to fix, its repositories from every list (fixCard).
  card: SecurityCard
  // first is the repository whose Fix… opened the dialog, owner/name, listed first.
  first: string
  // agents are the coding agents, with the company whose models each runs.
  agents: readonly AgentInfo[]
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  onClose: () => void
}

// RowLaunch is where one ticked repository's launch stands: waiting its turn, cloning,
// starting, started, held back for a session running where it would start (with the
// request to send again once the user confirms), or refused, in words.
type RowLaunch =
  | { kind: 'waiting' }
  | { kind: 'cloning' }
  | { kind: 'starting' }
  | { kind: 'started'; result: LaunchResult }
  | { kind: 'held'; hold: LaunchHold; request: RepoLaunchRequest }
  | { kind: 'failed'; message: string }

// targetProblem is why a repository's launch can't go ahead, as its target says, '' for
// none: its launch can't resolve, or its clone can't be made where Clone it would make it.
function targetProblem(target: RepoTarget | undefined): string {
  if (target === undefined) {
    return ''
  }

  if (target.problem !== '') {
    return target.problem
  }

  return !target.clone.cloned && target.clone.taken
    ? `Not cloned, and ${target.clone.dir} is taken, so it can’t be cloned there.`
    : ''
}

// sentence ends words with a full stop, unless they end a sentence already, as Go's do.
function sentence(words: string): string {
  return /[.!?]$/.test(words) ? words : `${words}.`
}

// launchWords say where a repository's launch stands, for its row.
function launchWords(launch: RowLaunch, repo: string): { text: string; tone: string } {
  switch (launch.kind) {
    case 'waiting':
      return { text: 'Waiting its turn…', tone: 'text-muted' }
    case 'cloning':
      return { text: `Cloning ${repo}…`, tone: 'text-muted' }
    case 'starting':
      return { text: 'Starting…', tone: 'text-muted' }
    case 'started':
      return {
        text: `Started in ${launch.result.worktree}${launch.result.notice === '' ? '' : `. ${launch.result.notice}`}`,
        tone: launch.result.notice === '' ? 'text-success' : 'text-warning',
      }
    case 'held':
      return { text: 'Held: a session is already running where it would start.', tone: 'text-warning' }
    case 'failed':
      return { text: launch.message, tone: 'text-danger' }
  }
}

interface FixRowItemProps {
  fix: FixRow
  card: SecurityCard
  target: RepoTarget | undefined
  checked: boolean
  // locked holds the box as it is: while launches run, and for a secret, fixed one
  // repository at a time.
  locked: boolean
  cloneWhere: string
  launch: RowLaunch | undefined
  onChange: (on: boolean) => void
  onConfirm: () => void
}

// FixRowItem is one repository in the Fix dialog, in the merged-branches dialog's style: its
// box, its name, its state and what is happening there, its version, and, when it can't be
// ticked or starts unticked, why; Not cloned says where it clones first; once launched, how
// its launch went, a hold with the way to start beside it.
function FixRowItem({ fix, card, target, checked, locked, cloneWhere, launch, onChange, onConfirm }: FixRowItemProps) {
  const problem = targetProblem(target)
  const tickable = fix.tickable && problem === ''
  const held = !tickable
  const line = contextLine(fix.row.context, card.kind, fix.row.stillWaiting)
  const where = alertWhere(fix.alert)
  // Once launched, its launch's outcome says what happened, whatever its row says since.
  const why = launch !== undefined ? '' : problem !== '' ? problem : fix.reason
  const notCloned = launch === undefined && target !== undefined && !target.clone.cloned && problem === ''

  return (
    <li data-fix-row={fix.repo}>
      <label
        className={`flex items-start gap-2.5 rounded-md px-2 py-1.5 ${held || locked ? 'cursor-default' : 'cursor-pointer hover:bg-raised'}`}
      >
        <input
          type="checkbox"
          aria-label={fix.repo}
          checked={tickable && checked}
          disabled={held || locked}
          onChange={(e) => {
            onChange(e.target.checked)
          }}
          className="checkbox mt-0.5"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex items-center gap-2">
            <span className={`min-w-0 truncate text-body ${held ? 'text-muted' : 'text-text'}`}>
              <span className="text-muted">{fix.row.owner}/</span>
              <span className="font-medium">{fix.row.name}</span>
            </span>
            <StateTag state={fix.row.state} />
            {where !== '' && (
              <code className="ml-auto shrink-0 truncate font-mono text-caption text-muted" title={where}>
                {where}
              </code>
            )}
          </span>
          {fix.row.state !== 'todo' && <span className="truncate text-xs text-muted">{line.text}</span>}
          {why !== '' && (
            <span className={`text-xs ${held ? 'text-warning' : 'text-muted'}`}>
              {held ? `Not ticked: ${sentence(why)}` : sentence(why)}
            </span>
          )}
          {notCloned && <span className="text-xs text-muted">Not cloned: clones into {cloneWhere} first.</span>}
        </span>
      </label>
      {launch !== undefined && (
        <p
          role={launch.kind === 'failed' ? 'alert' : 'status'}
          className={`flex flex-wrap items-center gap-2 pr-2 pb-1 pl-8.5 text-xs ${launchWords(launch, fix.repo).tone}`}
        >
          {(launch.kind === 'cloning' || launch.kind === 'starting') && <Spinner className="size-3" />}
          <span>{launchWords(launch, fix.repo).text}</span>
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

// FixDialog is the Security tab's Fix dialog, in two parts. The repositories, in the
// merged-branches dialog's style: a row each with its box, its context, and its version,
// ticked to start when to do or Dependabot couldn't, the rest unticked with why (a fix
// running, a pull request open, a merge waiting, snoozed or dismissed), the repository
// whose Fix… opened it first; one not cloned can be ticked, and clones into the clone root
// first. Then the launch options the Deps page's Upgrade shows: a prompt for security
// alerts that covers the card's kind, the kind's default first, and the agent, model,
// effort, plan mode, and Fast mode as the launch menu's layer over each repository's own
// launch defaults, which resolve on their own (ResolveRepos): the profile is never chosen
// here, and the dialog sums up which each lands on. The preview shows the first ticked
// repository's launch, and the button names the count and the agent: Open 3 in Claude.
//
// Open launches each ticked repository one after another (LaunchRepo), cloning one not
// cloned first (CloneRepo), each naming its alert, in a worktree of its own, recorded by Go
// as it starts so its row follows it whatever the dialog does. A refusal (a busy clone, an
// archived repository) or a hold shows on its row, and the others still start; a hold's
// Start beside it asks first, as the launch menu does. When every one started with nothing
// to say, the dialog closes and the rows follow their sessions.
//
// A leaked secret is fixed one repository at a time, never in a batch: its one repository,
// the secret kind's prompt, the warning that the agent's provider will read the file that
// holds it, and Open off until the user ticks that they revoked it (ticked for them when
// its provider says it no longer works). Never the secret: Go never holds it.
export default function FixDialog({ card, first, agents, cloneWhere, onClose }: FixDialogProps) {
  const id = useId()
  const secret = card.kind === 'secret-scanning'
  const [choices, setChoices] = useState<Choices>(noChoices)
  const ticks = useTicks()
  const [launches, setLaunches] = useState<ReadonlyMap<string, RowLaunch>>(() => new Map())
  const [running, setRunning] = useState(false)
  const [confirming, setConfirming] = useState<string | null>(null)
  const [error, setError] = useState('')
  const rows = fixRows(card.rows, first).slice(0, secret ? 1 : undefined)
  const firstAlert = rows[0]?.alert
  const [revoked, setRevoked] = useState(() => revokedFor(firstAlert?.validity ?? 'unknown'))
  // showing says the dialog is still open, so launches that end after it closed close
  // nothing.
  const showing = useRef(true)

  useEffect(() => {
    showing.current = true

    return () => {
      showing.current = false
    }
  }, [])

  const config = useQuery(() => all([listPrompts(), listProfiles(), getDefaultPrompts()]), [])
  const profiles = config.data?.[1] ?? []
  const offered = config.data === undefined ? [] : fixPrompts(config.data[0], card, config.data[2].alerts)
  const promptId = choices.promptId !== 0 ? choices.promptId : (offered[0]?.id ?? 0)
  const repos = rows.map((r) => r.repo)
  const reposKey = repos.join('\u0000')
  // targets are each repository's launch, resolved on its own launch defaults with the
  // prompt and agent chosen: where its clone is, and the profile it lands on.
  const targets = useQuery(
    () => resolveRepoLaunches({ repos, promptId, agent: choices.agent }),
    [reposKey, promptId, choices.agent],
    { enabled: promptId !== 0 },
  )
  const targetOf = (repo: string) => targets.data?.find((t) => t.repo === repo)
  const tickable = (r: FixRow) => r.tickable && targetProblem(targetOf(r.repo)) === ''
  const chosen = rows.filter((r) => tickable(r) && (secret || ticks.on(r.repo, r.ticked)))
  const chosenTargets = chosen.map((r) => targetOf(r.repo)).filter((t): t is RepoTarget => t !== undefined)
  // lead is the first ticked repository with a clone, whose launch the preview shows and
  // whose settings the launch options start from.
  const lead = chosen.find((r) => targetOf(r.repo)?.clone.cloned === true)
  const leadTarget = lead === undefined ? undefined : targetOf(lead.repo)
  const resolved = (leadTarget ?? chosenTargets[0])?.resolution ?? null
  const agentIds = agentsOf(chosenTargets)
  const names = agentIds.map((a) => agentLabel(agents, a))
  const provider = providerOf(agents, agentIds[0] ?? resolved?.agent.id ?? '')
  const done = launches.size > 0 && !running
  const canOpen =
    !running &&
    !done &&
    chosen.length > 0 &&
    chosenTargets.length === chosen.length &&
    !targets.pending &&
    targets.error === '' &&
    (!secret || revoked)

  // choose takes the launch options' choices, never a profile: each repository launches
  // on its own.
  const choose = (next: Choices) => {
    setChoices({ ...next, profile: '' })
    setError('')
  }

  const set = (repo: string, launch: RowLaunch) => {
    setLaunches((was) => new Map(was).set(repo, launch))
  }

  // start sends one repository's launch request, and its row says how it went, which it
  // returns.
  const start = async (repo: string, request: RepoLaunchRequest): Promise<RowLaunch> => {
    set(repo, { kind: 'starting' })

    const launched = await attempt(launchRepo(request))
    const outcome: RowLaunch = !launched.ok
      ? { kind: 'failed', message: launched.error }
      : launched.data.hold === null
        ? { kind: 'started', result: launched.data }
        : { kind: 'held', hold: launched.data.hold, request }

    set(repo, outcome)

    return outcome
  }

  // launchOne launches one ticked repository: clones it first when it has no clone, then
  // starts its fix, naming its alert, with the choices made and no profile. Its row says
  // how it went, which it returns; nothing stops the others.
  const launchOne = async (fix: FixRow, target: RepoTarget): Promise<RowLaunch> => {
    let dir = target.clone.dir

    if (!target.clone.cloned) {
      set(fix.repo, { kind: 'cloning' })

      const made = await attempt(cloneRepository(fix.repo))

      if (!made.ok) {
        const failed: RowLaunch = { kind: 'failed', message: made.error }

        set(fix.repo, failed)

        return failed
      }

      dir = made.data.dir
    }

    return start(fix.repo, repoLaunchRequest(fix.repo, dir, promptId, { ...choices, profile: '' }, fix.alert.key))
  }

  // openAll launches every ticked repository, one after another, then closes the dialog
  // when each started with nothing to say.
  const openAll = async () => {
    const queue = chosen.flatMap((fix) => {
      const target = targetOf(fix.repo)

      return target === undefined ? [] : [{ fix, target }]
    })

    setRunning(true)
    setError('')
    setLaunches(new Map(queue.map(({ fix }) => [fix.repo, { kind: 'waiting' } as const])))

    const outcomes: RowLaunch[] = []

    for (const { fix, target } of queue) {
      outcomes.push(await launchOne(fix, target))
    }

    setRunning(false)

    if (showing.current && outcomes.every((l) => l.kind === 'started' && l.result.notice === '')) {
      onClose()
    }
  }

  // confirm sends a held repository's request again, beside the session the user
  // confirmed, as the launch menu confirms a hold.
  const confirm = async (repo: string) => {
    const launch = launches.get(repo)

    setConfirming(null)

    if (launch?.kind !== 'held') {
      return
    }

    setRunning(true)
    await start(repo, { ...launch.request, alongside: launch.hold.key })
    setRunning(false)
  }

  const show = async (sessionId: string) => {
    setConfirming(null)

    const shown = await attempt(focusSession(sessionId))

    if (!shown.ok) {
      setError(shown.error)
    }
  }

  // subject is the lead repository's launch, as the launch options plan it: trusted, in a
  // worktree of its own, naming its alert.
  const subject: LaunchSubject | null =
    lead === undefined || leadTarget === undefined
      ? null
      : {
          kind: '',
          trusted: true,
          key: JSON.stringify([lead.repo, leadTarget.clone.dir, lead.alert.key]),
          preview: (c) =>
            previewRepoLaunch(
              repoLaunchRequest(lead.repo, leadTarget.clone.dir, c.promptId, { ...c, profile: '' }, lead.alert.key),
            ),
        }

  const held = heldCount(rows)
  const profileLine = profilesLine(chosenTargets)
  const agentLine = agentsLine(chosenTargets, agents)

  const repositories = (
    <div className="px-1.5 pt-2 pb-1">
      <div className="flex items-baseline justify-between gap-2 pr-2">
        <p id={`${id}-repos`} className={launchSectionTitle}>
          {secret ? 'Repository' : 'Repositories'}
        </p>
        {!secret && (
          <span className="text-xs tabular-nums">
            {`${String(chosen.length)} of ${String(rows.length)} ticked`}
            {held !== '' && ` · ${held}`}
          </span>
        )}
      </div>
      <ul
        aria-labelledby={`${id}-repos`}
        className="mx-2 max-h-[30vh] divide-y divide-border overflow-y-auto rounded-md border border-border"
      >
        {rows.map((fix) => (
          <FixRowItem
            key={fix.repo}
            fix={fix}
            card={card}
            target={targetOf(fix.repo)}
            checked={secret || ticks.on(fix.repo, fix.ticked)}
            locked={secret || running || done}
            cloneWhere={cloneWhere}
            launch={launches.get(fix.repo)}
            onChange={(on) => {
              ticks.set([fix.repo], on)
            }}
            onConfirm={() => {
              setConfirming(fix.repo)
            }}
          />
        ))}
      </ul>
    </div>
  )

  const promptChoice = (
    <div className="flex items-center gap-2">
      <label htmlFor={`${id}-prompt`} className="shrink-0 text-xs text-muted">
        Prompt
      </label>
      <select
        id={`${id}-prompt`}
        data-initial-focus
        value={promptId}
        disabled={running || done}
        onChange={(e) => {
          choose({ ...choices, promptId: Number(e.target.value) })
        }}
        className={`${fieldClass} min-w-0 flex-1`}
      >
        {offered.map((p) => (
          <option key={p.id} value={p.id}>
            {p.nickname}
          </option>
        ))}
      </select>
    </div>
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
  } else if (offered.length === 0) {
    options = (
      <p className="flex items-start gap-2 px-3.5 py-3 text-warning">
        <AlertIcon className="mt-0.5 size-4 shrink-0" />
        No prompt in your library is for {alertKindInfo[card.kind].plural}. Write one on the Prompts page to fix them.
      </p>
    )
  } else if (resolved === null) {
    options = (
      <div className="flex flex-col gap-2 px-3.5 py-3">
        {promptChoice}
        {targets.pending ? (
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
            <p className="text-text">
              Each runs in a new worktree of its own, sec-<span className="font-mono">…</span>, off its default branch,
              and opens its own pull request. Your clones aren’t touched.
            </p>
          }
        />
        {subject === null ? (
          <p className="border-t border-border px-3.5 py-2.5 text-xs text-muted">
            The preview shows once a ticked repository is cloned.
          </p>
        ) : (
          <LaunchPreviewSection
            subject={subject}
            choices={{ ...choices, profile: '', promptId }}
            label={`Preview ${lead?.repo ?? ''}’s launch`}
          />
        )}
      </>
    )
  }

  const confirmingLaunch = confirming === null ? undefined : launches.get(confirming)

  return (
    <LaunchFrame
      id={id}
      label={secret ? 'Fix the leaked secret' : 'Fix the alert'}
      title={secret ? 'Fix the leaked secret' : 'Fix the alert'}
      about={
        <>
          <ShieldAlertIcon className="size-3.5 shrink-0" />
          <span className="truncate">
            <span className="font-medium text-text">{card.title}</span>
            {secret ? '' : ` · ${String(rows.length)} ${rows.length === 1 ? 'repository' : 'repositories'}`}
          </span>
        </>
      }
      aboutTitle={card.title}
      onClose={onClose}
    >
      <div className="flex min-h-0 flex-col text-sm">
        <div className="min-h-0 overflow-y-auto overscroll-contain">
          {repositories}
          {secret && firstAlert !== undefined && (
            <div className="mx-3.5 mt-1 mb-2 flex flex-col gap-2 rounded-md border border-danger/45 bg-danger/5 px-3 py-2 text-xs">
              <p className="flex items-start gap-1.5 font-medium text-danger">
                <AlertIcon className="mt-0.5 size-3.5 shrink-0" />
                {readsSecret(provider)}
              </p>
              <div className="flex flex-col gap-0.5">
                <label className="flex cursor-pointer items-start gap-2 text-text">
                  <input
                    type="checkbox"
                    checked={revoked}
                    disabled={running || done}
                    aria-describedby={`${id}-revoke-why`}
                    onChange={(e) => {
                      setRevoked(e.target.checked)
                    }}
                    className="checkbox mt-px"
                  />
                  {revokeLabel(card)}
                </label>
                <p id={`${id}-revoke-why`} className="pl-6 text-muted">
                  {revokeWhy(firstAlert.validity, card)}
                </p>
              </div>
            </div>
          )}
          <div className="mt-1 border-t border-border">{options}</div>
        </div>
        <div className="flex shrink-0 flex-col gap-2 border-t border-border px-3 py-2.5">
          <ErrorText error={error} />
          <div className="flex items-center justify-end gap-2">
            {done ? (
              <button type="button" onClick={onClose} className={buttonClass}>
                Done
              </button>
            ) : (
              <>
                <button type="button" onClick={onClose} className={`${buttonClass} shrink-0`}>
                  Cancel
                </button>
                <button
                  type="button"
                  disabled={!canOpen}
                  title={secret && !revoked ? 'Revoke it first, then tick that you did' : undefined}
                  onClick={() => {
                    void openAll()
                  }}
                  className={`${primaryButtonClass} shrink-0`}
                >
                  <TerminalIcon className="size-4" />
                  {running ? 'Opening…' : openLabel(chosen.length, names)}
                </button>
              </>
            )}
          </div>
        </div>
      </div>
      {confirming !== null && confirmingLaunch?.kind === 'held' && (
        <LaunchHoldDialog
          hold={confirmingLaunch.hold}
          agentName={names[0] ?? ''}
          agents={agents}
          item={{ repo: confirming, number: 0 }}
          onCancel={() => {
            setConfirming(null)
          }}
          onConfirm={() => {
            void confirm(confirming)
          }}
          onShow={(sessionId) => {
            void show(sessionId)
          }}
        />
      )}
    </LaunchFrame>
  )
}

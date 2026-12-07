import { useId, useRef, useState, type ReactNode } from 'react'

import { alertKindInfo } from '../../lib/alertPrompts'
import { all } from '../../lib/call'
import { agentName as agentLabel } from '../../lib/launch'
import { noChoices, repoLaunchRequest, type Choices } from '../../lib/launchChoices'
import { alertWhere, blastWhere, contextLine, stateLabelOf } from '../../lib/security'
import {
  agentsLine,
  agentsOf,
  batchable,
  batchHeld,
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
  rowBatch,
  type FixRow,
} from '../../lib/securityFix'
import { useQuery } from '../../lib/useQuery'
import {
  getDefaultPrompts,
  listPrompts,
  listProfiles,
  previewRepoLaunch,
  resolveRepoLaunches,
  type AgentInfo,
  type RepoLaunchRequest,
  type RepoTarget,
  type SecurityCard,
} from '../../platform'
import { buttonClass, ErrorText, primaryButtonClass, quietButtonClass } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { AlertIcon, ShieldAlertIcon, TerminalIcon } from '../icons'
import { LaunchFrame } from '../LaunchDialog'
import { LaunchFields, launchSectionTitle, PromptChoice } from '../LaunchMenu'
import { LaunchPreviewSection, type LaunchSubject } from '../LaunchPreviewSection'
import { Spinner } from '../Spinner'
import type { ToastMessage } from '../Toast'
import { StateTag } from './parts'
import { launchWords, retryable, targetProblem, useLaunchQueue, type RowLaunch } from './useLaunchQueue'

export interface FixDialogProps {
  // card is the card to fix, its repositories from every list (fixCard).
  card: SecurityCard
  // first is the repository whose Fix… opened the dialog, owner/name, listed first.
  first: string
  // agents are the coding agents, with the company whose models each runs.
  agents: readonly AgentInfo[]
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // promptId is the prompt the card's ▾ chose to fix it with, 0 for the kind's default.
  promptId?: number
  // samples reports sample alerts standing in (View.samples): the dialog shows what a fix
  // offers, and launches nothing, since their repositories are samples.
  samples?: boolean
  onClose: () => void
  // onReport says, in the tab's toast, what started and what didn't once the dialog closed
  // while its launches ran: closing stops them after the one under way.
  onReport: (message: Omit<ToastMessage, 'id'>) => void
}

// sentence ends words with a full stop, unless they end a sentence already, as Go's do.
function sentence(words: string): string {
  return /[.!?]$/.test(words) ? words : `${words}.`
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
  // batch is what a batch prompt's launch of the row takes on, while one is chosen, null
  // otherwise: held, why the row can't go (already under way or set aside, or no unit a
  // batch may take), '' when it can; and leftOut, the units it leaves out and why.
  batch: { held: string; leftOut: readonly string[] } | null
  onChange: (on: boolean) => void
  onConfirm: () => void
}

// FixRowItem is one repository in the Fix dialog, in the merged-branches dialog's style: its
// box, its name, its state and what is happening there, its version, and, when it can't be
// ticked or starts unticked, why; Not cloned says where it clones first; once launched, how
// its launch went, a hold with the way to start beside it.
function FixRowItem({
  fix,
  card,
  target,
  checked,
  locked,
  cloneWhere,
  launch,
  batch,
  onChange,
  onConfirm,
}: FixRowItemProps) {
  const problem = targetProblem(target)
  const batchHeldWhy = batch?.held ?? ''
  const tickable = fix.tickable && problem === '' && batchHeldWhy === ''
  const held = !tickable
  const line = contextLine(fix.row.context, card.kind, fix.row.stillWaiting, fix.row.blast !== null)
  const where = fix.alert !== null ? alertWhere(fix.alert) : fix.row.blast !== null ? blastWhere(fix.row.blast) : ''
  // Once launched, its launch's outcome says what happened, whatever its row says since.
  const why =
    launch !== undefined
      ? ''
      : problem !== ''
        ? problem
        : fix.tickable && batchHeldWhy !== ''
          ? batchHeldWhy
          : fix.reason
  const leftOut = launch === undefined && tickable ? (batch?.leftOut ?? []) : []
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
            <StateTag state={fix.row.state} label={stateLabelOf(fix.row)} />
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
          {leftOut.length > 0 && (
            <span data-left-out className="text-xs text-muted">
              Left out: {sentence(leftOut.join('; '))}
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
// ticked to start when to do or Dependabot couldn't, or when its own Fix… opened the dialog;
// held with why while an agent or a routine is on it, Dependabot's pull request is open, or a
// merge is closing the alert; unticked with why, the user's to tick, when set aside or when a
// fix under way may never close the alert. One not cloned can be ticked, and clones into the
// clone root first. Then the launch options the Deps page's Upgrade shows: a prompt for
// security alerts that covers the card's kind, a batch prompt first, which takes every
// alert of each repository's row in its one session (the batch path, and the rows a batch
// can't take held while it is chosen), then the prompts for one alert, the kind's default
// first; and the agent,
// model, effort, plan mode, and Fast mode as the launch menu's layer over each repository's
// own launch defaults, which resolve on their own (ResolveRepos): the profile is never chosen
// here, and the dialog sums up which each lands on; while the repositories land on different
// agents and none is chosen, their models and efforts are their own. The preview shows the
// first ticked repository's launch, and the button names the count and the agent: Open 3 in
// Claude.
//
// Open launches each ticked repository one after another (LaunchRepo), through the launch
// queue a repository's own dialog shares (useLaunchQueue), each once the one before it
// ended, cloning one not cloned first (CloneRepo), each naming its alert (every alert of
// its row with a batch prompt, so one session clears its whole bump there), in a
// worktree of its own, recorded by Go as it starts so its row follows it whatever the dialog
// does. A refusal (a busy clone, a failed clone, an archived repository) or a hold shows on
// its row, and the others still start; a hold's Start beside it asks first, as the launch
// menu does. When every one started with nothing to say, the dialog closes and the rows
// follow their sessions; otherwise the ones that didn't start can be opened again from it.
// Closing it while they run stops them after the one in flight, the rest left to do, and the
// tab's toast says what started and what didn't (onReport).
//
// A leaked secret is fixed one repository at a time, never in a batch: its one repository,
// the secret kind's prompt, the warning that the agent's provider will read the file that
// holds it, and Open off until the user ticks that they revoked it (ticked for them when
// its provider says it no longer works). Never the secret: Go never holds it.
export default function FixDialog({
  card,
  first,
  agents,
  cloneWhere,
  promptId: chosenPrompt = 0,
  samples = false,
  onClose,
  onReport,
}: FixDialogProps) {
  const id = useId()
  const secret = card.kind === 'secret-scanning'
  const [choices, setChoices] = useState<Choices>(() => ({ ...noChoices, promptId: chosenPrompt }))
  // queue runs the launches (useLaunchQueue): its boxes, each repository's launch, a hold's
  // confirmation, and the close that stops them after the one in flight.
  const queue = useLaunchQueue({ agents, onClose, onReport })
  const { ticks, launches, running, close } = queue
  const rows = fixRows(card.rows, first, card.package).slice(0, secret ? 1 : undefined)
  const firstAlert = rows[0]?.alert ?? undefined
  const [revoked, setRevoked] = useState(() => revokedFor(firstAlert?.validity ?? 'unknown'))
  // promptFocus is where the prompt's focus stands: it takes the focus once it first shows,
  // and keeps it while it moves between the view that waits for each repository's launch
  // settings and the launch options, its new select taking the focus the old one had, until
  // the user moves the focus elsewhere.
  const promptFocus = useRef<'first' | 'held' | 'away'>('first')
  const focusPrompt = (el: HTMLDivElement | null) => {
    const select = el?.querySelector('select')

    if (el === null || select === null || select === undefined) {
      return undefined
    }

    if (promptFocus.current !== 'away') {
      promptFocus.current = 'held'
      select.focus()
    }

    const held = () => {
      promptFocus.current = 'held'
    }
    const left = (e: FocusEvent) => {
      if (e.relatedTarget !== null) {
        promptFocus.current = 'away'
      }
    }

    el.addEventListener('focusin', held)
    el.addEventListener('focusout', left)

    return () => {
      el.removeEventListener('focusin', held)
      el.removeEventListener('focusout', left)
    }
  }

  const config = useQuery(() => all([listPrompts(), listProfiles(), getDefaultPrompts()]), [])
  const profiles = config.data?.[1] ?? []
  const offered = config.data === undefined ? [] : fixPrompts(config.data[0], card, config.data[2].alerts)
  const promptId = choices.promptId !== 0 ? choices.promptId : (offered[0]?.id ?? 0)
  // batch is a batch prompt chosen (never for a secret): each repository's launch takes the
  // fix units of its row a batch may take in one session (rowBatch), leaving out, and
  // saying why, one with no fix released or already under way; a row a batch can't take, as
  // one already under way or set aside, or one with no such unit, is held while it is chosen.
  const batch = !secret && offered.find((p) => p.id === promptId)?.batch === true
  const batchOf = (r: FixRow) => {
    if (!batch) {
      return null
    }

    if (!batchable(r.row)) {
      return { held: batchHeld, leftOut: [], keys: [] }
    }

    const taken = rowBatch(r.row, card)

    return { held: taken.keys.length === 0 ? (taken.leftOut[0] ?? batchHeld) : '', ...taken }
  }
  // request is a repository's launch request with the choices sending, in its clone dir:
  // naming the alerts of its row's units a batch may take with a batch prompt, else its one
  // alert.
  const request = (fix: FixRow, dir: string, prompt: number, sending: Choices): RepoLaunchRequest =>
    batch
      ? { ...repoLaunchRequest(fix.repo, dir, prompt, sending), alerts: batchOf(fix)?.keys ?? [] }
      : repoLaunchRequest(fix.repo, dir, prompt, sending, fix.key)
  const batchOnly = (r: FixRow) => (batchOf(r)?.held ?? '') !== ''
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
  const tickable = (r: FixRow) => r.tickable && !batchOnly(r) && targetProblem(targetOf(r.repo)) === ''
  // open reports a row the user may tick now: one its launch is done with is locked.
  const open = (r: FixRow) => tickable(r) && retryable(launches.get(r.repo))
  const chosen = rows.filter((r) => open(r) && (secret || ticks.on(r.repo, r.ticked)))
  const chosenTargets = chosen.map((r) => targetOf(r.repo)).filter((t): t is RepoTarget => t !== undefined)
  // lead is the first ticked repository with a clone, whose launch the preview shows and
  // whose settings the launch options start from.
  const lead = chosen.find((r) => targetOf(r.repo)?.clone.cloned === true)
  const leadTarget = lead === undefined ? undefined : targetOf(lead.repo)
  const resolved = (leadTarget ?? chosenTargets[0])?.resolution ?? null
  // inheritedAgents are the agents the ticked repositories land on with none chosen here;
  // while they land on more than one and none is chosen, each launches its own agent with
  // its own model, effort, and Fast mode, none of which the dialog can set for them all.
  const inheritedAgents = chosenTargets.flatMap((t) => (t.resolution === null ? [] : [t.resolution.agentInherited]))
  const mixed = choices.agent === '' && new Set(inheritedAgents).size > 1
  // sent are the choices every repository's launch is sent with: never a profile, and,
  // while they land on different agents, none of an agent's own.
  const sent: Choices = mixed
    ? { ...choices, profile: '', model: null, effort: null, fast: null }
    : { ...choices, profile: '' }
  const agentIds = agentsOf(chosenTargets)
  const names = agentIds.map((a) => agentLabel(agents, a))
  const provider = providerOf(agents, agentIds[0] ?? resolved?.agent.id ?? '')
  const launched = queue.launched
  const canOpen =
    !samples &&
    !running &&
    chosen.length > 0 &&
    chosenTargets.length === chosen.length &&
    !targets.pending &&
    targets.error === '' &&
    (!secret || revoked)

  // choose takes the launch options' choices, never a profile: each repository launches
  // on its own.
  const choose = (next: Choices) => {
    setChoices({ ...next, profile: '' })
    queue.setError('')
  }

  // openAll launches every ticked repository through the queue, one after another, each
  // once the one before it ended: cloned first when it has no clone, then its fix, naming
  // its alert, or every alert of its row with a batch prompt, with the choices to send as
  // the click found them.
  const openAll = () => {
    const sending = sent

    return queue.openAll(
      chosen.flatMap((fix) => {
        const target = targetOf(fix.repo)

        return target === undefined
          ? []
          : [
              {
                key: fix.repo,
                repo: fix.repo,
                cloned: target.clone.cloned,
                dir: target.clone.dir,
                request: (dir: string) => request(fix, dir, promptId, sending),
              },
            ]
      }),
    )
  }

  // subject is the lead repository's launch, as the launch options plan it: trusted, in a
  // worktree of its own, naming its alert, or every alert of its row with a batch prompt.
  const subject: LaunchSubject | null =
    lead === undefined || leadTarget === undefined
      ? null
      : {
          kind: '',
          trusted: true,
          key: JSON.stringify([lead.repo, leadTarget.clone.dir, lead.key, batch]),
          preview: (c) => previewRepoLaunch(request(lead, leadTarget.clone.dir, c.promptId, { ...c, profile: '' })),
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
            locked={secret || running || !retryable(launches.get(fix.repo))}
            cloneWhere={cloneWhere}
            launch={launches.get(fix.repo)}
            batch={batchOf(fix)}
            onChange={(on) => {
              ticks.set([fix.repo], on)
            }}
            onConfirm={() => {
              queue.confirmHold(fix.repo)
            }}
          />
        ))}
      </ul>
    </div>
  )

  // promptChoice is the launch options' own Prompt (PromptChoice), the prompts for security
  // alerts that cover the card's kind, said whole under it when its name says more. The
  // dialog's focus moves to it once it shows, as an item's launch options open on it.
  const shownPrompt = offered.find((p) => p.id === promptId)
  const promptChoice = (
    <div ref={focusPrompt}>
      <PromptChoice
        id={id}
        value={promptId}
        options={offered.map((p) => ({ id: p.id, label: p.nickname }))}
        about={shownPrompt === undefined || shownPrompt.name === shownPrompt.nickname ? '' : shownPrompt.name}
        disabled={running}
        onChange={(chosen) => {
          choose({ ...choices, promptId: chosen })
        }}
      />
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
            The preview shows once a ticked repository is cloned.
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
      onClose={close}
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
                    disabled={running}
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
          {samples && (
            <p role="status" className="text-xs text-muted">
              Sample alerts, on sample repositories: this shows what a fix offers, and launches nothing.
            </p>
          )}
          <ErrorText error={queue.error} />
          {running && (
            <p className="text-xs text-muted">
              Closing stops the launches after the one under way; the rest stay to do.
            </p>
          )}
          <div className="flex items-center justify-end gap-2">
            <button type="button" onClick={close} className={`${buttonClass} shrink-0`}>
              {launched ? 'Done' : 'Cancel'}
            </button>
            {(!launched || rows.some(open)) && (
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
            )}
          </div>
        </div>
      </div>
      {queue.hold(names[0] ?? '')}
    </LaunchFrame>
  )
}

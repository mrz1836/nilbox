import { useId, useRef, useState, type ReactNode } from 'react'

import { all } from '../../lib/call'
import { counted, formatCount } from '../../lib/format'
import { agentOf, effortLabel, modelLabel } from '../../lib/launch'
import { noChoices, repoLaunchRequest, type Choices } from '../../lib/launchChoices'
import { profilesLine } from '../../lib/securityFix'
import { severityOrder, severityWords, unitWords, type RepoFixScope } from '../../lib/securityRepo'
import {
  alertKeysOf,
  alertsOf,
  batchPrompts,
  fixesLine,
  fixGroups,
  leftOutWords,
  openingOf,
  placeOf,
  previewLine,
  repoOpenLabel,
  scopeButtons,
  scopeKeys,
  secretsLine,
  sizeGuard,
  sizeMost,
  sizeWarnAbove,
  summaryOf,
  uncoveredKinds,
  type DialogScope,
  type FixPreset,
  type PreviewStands,
  type SectionLine,
  type SizeGuard,
} from '../../lib/securityRepoFix'
import { alertKindsText } from '../../lib/alertPrompts'
import { useQuery } from '../../lib/useQuery'
import {
  listPrompts,
  listProfiles,
  previewRepoLaunch,
  repoFixPlan,
  resolveRepoLaunches,
  type AgentInfo,
  type SecurityFixScopes,
  type SecurityFixUnit,
  type SecuritySeverityCounts,
} from '../../platform'
import { buttonClass, ErrorText, primaryButtonClass, quietButtonClass, smallButtonClass } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import {
  AlertIcon,
  BoxIcon,
  BugIcon,
  FolderIcon,
  LockIcon,
  ScissorsIcon,
  ShieldAlertIcon,
  TerminalIcon,
} from '../icons'
import { LaunchFrame } from '../LaunchDialog'
import { LaunchFields, PromptChoice } from '../LaunchMenu'
import {
  DisclosureSection,
  LaunchPreviewSection,
  usePlannedLaunch,
  type LaunchSubject,
  type PreviewState,
} from '../LaunchPreviewSection'
import { Spinner } from '../Spinner'
import type { ToastMessage } from '../Toast'
import { severityFills } from './parts'
import { launchWords, retryable, targetProblem, useLaunchQueue } from './useLaunchQueue'

export interface RepoFixDialogProps {
  // owner and name are the repository to fix.
  owner: string
  name: string
  // cloned says whether the repository has a clone, as its card says, until its launch
  // settings say where it is.
  cloned: boolean
  // scope is what its card's ✦ Fix… or ▾ chose: every fix, the critical and high ones, one
  // kind's, the user's own (Choose…), or the next pass the repository offers.
  scope: RepoFixScope
  // preset is the scope the dialog opens on in Custom's place: the next pass (its keys the
  // card's, the plan's own once read, FixPlan.next), or, under the list's filter, the fixes
  // its card showed, so the dialog sends what the card counted; null for neither.
  preset?: FixPreset | null
  // agents are the coding agents, with the company whose models each runs.
  agents: readonly AgentInfo[]
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // samples reports sample alerts standing in (View.samples): the dialog shows what a fix
  // offers, and launches nothing.
  samples?: boolean
  // onFixSecret opens a leaked secret's own Fix dialog, by its card's key, on its
  // repository: a secret is revoked first and fixed alone, never with others. Without it,
  // a secret's line offers no fix.
  onFixSecret?: ((key: string, repo: string) => void) | undefined
  onClose: () => void
  // onReport says, in the tab's toast, what started once the dialog closed while its launch
  // ran.
  onReport: (message: Omit<ToastMessage, 'id'>) => void
}

// Section is one of the dialog's one-line sections, of which one opens at a time.
type Section = 'fixes' | 'launch' | 'preview'

// idle is the preview's subject while there is nothing to plan: never asked.
const idle: Pick<LaunchSubject, 'key' | 'preview'> = {
  key: '',
  preview: () => Promise.reject(new Error('Nothing to plan')),
}

// sectionTitleClass is a title in the dialog's pinned part, as its sections' are: the
// prompt library's small capitals, a step brighter than the details beside them.
const sectionTitleClass = 'w-14 shrink-0 text-caption font-semibold tracking-wide text-text/80 uppercase'

// groupIcons are each kind's mark on its groups' headings, as a repository's card has them.
const groupIcons: Readonly<Record<SecurityFixUnit['kind'], ReactNode>> = {
  dependabot: <BoxIcon className="size-3 shrink-0" />,
  'code-scanning': <BugIcon className="size-3 shrink-0" />,
  'secret-scanning': <LockIcon className="size-3 shrink-0" />,
}

// Line is a closed section's one line: its strong part, then the rest.
function Line({ line }: { line: SectionLine }) {
  return (
    <>
      <strong className="font-semibold text-text">{line.strong}</strong>
      {line.rest}
    </>
  )
}

// SeverityCounts are a fix's alerts by severity, worst first, each a swatch of the
// repository card's severity bar and its count; its line's tooltip says them in words.
function SeverityCounts({ counts }: { counts: SecuritySeverityCounts }) {
  return (
    <span aria-hidden="true" className="flex gap-1.75 text-caption whitespace-nowrap text-muted tabular-nums">
      {severityOrder
        .filter((s) => counts[s] > 0)
        .map((s) => (
          <span key={s} className="inline-flex items-center gap-0.75">
            <span className={`size-1.5 rounded-xs ${severityFills[s]}`} />
            {formatCount(counts[s])}
          </span>
        ))}
    </span>
  )
}

// boxName is a fix's box's name: its package and manifest, its rule, or its secret's type.
function boxName(u: SecurityFixUnit): string {
  return u.kind === 'dependabot' && u.manifest !== '' ? `${u.label} in ${u.manifest}` : u.label
}

// UnitWords are a fix's words, as its repository's card says them (unitWords), and, for one
// left out, why; quieter for one the user can't tick.
function UnitWords({ unit, after, quiet }: { unit: SecurityFixUnit; after: string; quiet: boolean }) {
  const words = unitWords(summaryOf(unit))

  return (
    <span className={`block min-w-0 truncate text-body ${quiet ? 'opacity-75' : ''}`}>
      <span className={`font-semibold ${unit.kind === 'secret-scanning' ? 'text-danger' : 'text-text'}`}>
        {words.name}
      </span>
      {words.to !== '' && <span className="text-muted"> {words.to}</span>}
      {words.detail !== '' && <span className="text-muted"> · {words.detail}</span>}
      {unit.scope === 'development' && <span className="text-muted"> · dev</span>}
      {after !== '' && <span className="text-muted"> · {after}</span>}
    </span>
  )
}

// UnitLine is one fix in the Fixes section: a box the user ticks, but for a leaked secret,
// whose box stays off with Fix alone… beside it, and a fix something already handles or with
// no fix released, whose box stays off saying why; its words; its alerts by severity.
function UnitLine({
  unit,
  checked,
  locked,
  onTick,
  onFixAlone,
}: {
  unit: SecurityFixUnit
  checked: boolean
  locked: boolean
  onTick: (on: boolean) => void
  onFixAlone: (() => void) | undefined
}) {
  const place = placeOf(unit)
  const title = severityWords(unit.counts)
  const row = 'grid items-center gap-2.5 rounded-md px-1.5 py-1 -mx-1.5'

  if (place === 'secret') {
    // A label holds no button, so the secret's line is a row of its own, its box off.
    return (
      <li data-unit={unit.key} title={title} className={`${row} grid-cols-[1rem_minmax(0,1fr)_auto_auto]`}>
        <input type="checkbox" disabled aria-label={`${boxName(unit)}: never fixed with others`} className="checkbox" />
        <UnitWords unit={unit} after="" quiet />
        {onFixAlone === undefined ? (
          <span />
        ) : (
          <button type="button" onClick={onFixAlone} className={quietButtonClass}>
            Fix alone…
          </button>
        )}
        <SeverityCounts counts={unit.counts} />
      </li>
    )
  }

  const off = place !== 'open' || locked
  const after = place === 'handled' ? leftOutWords(unit) : ''

  return (
    <li data-unit={unit.key}>
      <label
        title={title}
        className={`${row} grid-cols-[1rem_minmax(0,1fr)_auto] ${off ? 'cursor-default' : 'cursor-pointer hover:bg-raised'}`}
      >
        <input
          type="checkbox"
          aria-label={boxName(unit)}
          checked={place === 'open' && checked}
          disabled={off}
          onChange={(e) => {
            onTick(e.target.checked)
          }}
          className="checkbox"
        />
        <UnitWords unit={unit} after={after} quiet={place !== 'open'} />
        <SeverityCounts counts={unit.counts} />
      </label>
    </li>
  )
}

// Guard is the Size row's warning, never inside a section: over 50 fixes, in red, with Take
// the 10 worst; split into passes, with One session to undo it; or over 10, with Take the 10
// worst and Split into passes.
function Guard({ guard, onTake, onSplit }: { guard: SizeGuard; onTake: () => void; onSplit: () => void }) {
  if (guard.kind === 'none') {
    return null
  }

  const red = guard.kind === 'over'
  const take = (
    <button type="button" onClick={onTake} className={smallButtonClass}>
      Take the {formatCount(sizeWarnAbove)} worst
    </button>
  )

  return (
    <div
      data-guard={guard.kind}
      className={`mt-2.5 flex flex-wrap items-center gap-x-2.5 gap-y-1.5 rounded-lg border px-2.5 py-1.5 text-xs short:mt-2 ${red ? 'border-danger/35 bg-danger/8' : 'border-warning/35 bg-warning/10'}`}
    >
      {guard.kind === 'pass' ? (
        <ScissorsIcon className="size-3.5 shrink-0 text-warning" />
      ) : (
        <AlertIcon className={`size-3.5 shrink-0 ${red ? 'text-danger' : 'text-warning'}`} />
      )}
      <span className="min-w-0 grow basis-36 text-text">
        {guard.kind === 'over' && (
          <>
            <strong className="font-semibold">Over {formatCount(sizeMost)} fixes.</strong> One checklist holds{' '}
            {formatCount(sizeMost)} at most.
          </>
        )}
        {guard.kind === 'large' && (
          <>
            <strong className="font-semibold">Large sessions stall:</strong> {counted(guard.n, 'fix', 'fixes')} in one.
          </>
        )}
        {guard.kind === 'pass' && (
          <>
            <strong className="font-semibold">Pass 1 of {formatCount(guard.passes)} now:</strong> the{' '}
            {formatCount(sizeWarnAbove)} worst, {counted(guard.alerts, 'alert', 'alerts')}. The card offers the next
            pass once this one’s pull request merges.
          </>
        )}
      </span>
      {guard.kind !== 'pass' && take}
      {guard.kind === 'large' && (
        <button type="button" onClick={onSplit} className={smallButtonClass}>
          <ScissorsIcon className="size-3.5 shrink-0" />
          Split into {formatCount(guard.passes)} passes
        </button>
      )}
      {guard.kind === 'pass' && (
        <button type="button" onClick={onSplit} className={smallButtonClass}>
          One session
        </button>
      )}
    </div>
  )
}

// RepoFixDialog is a repository's Fix dialog (Labs): one session, one worktree, and one pull
// request for the fixes ticked there, in the launch options' own frame (LaunchFrame), at its
// bounds, 34rem wide and the window's height less 3rem, which it never scrolls past as a
// whole. Its title, Scope, Size, and footer are pinned; between them, three one-line
// sections, Fixes, Launch, and Preview, each saying what it holds while closed, of which
// one opens at a time and scrolls inside itself (DisclosureSection), its height what the
// pinned parts leave it.
//
// Scope ticks a scope's fixes, each button counting them as Go does (FixScopes, its alerts
// in the tooltip): Critical & high, Runtime, Everything, or Custom, the user's own ticks,
// which opens Fixes. Size is a meter to 50 with a mark at 10; past 10, a warning offers the
// 10 worst or passes of 10, worst first, the first now and the card offering the next once
// its pull request merges; past 50, the launch is off. Warnings never sit inside a section:
// the size's, a repository not cloned, a launch that can't go ahead, a prompt that doesn't
// cover a kind ticked. Fixes lists the repository's fix units in their groups (fixGroups),
// each group's heading pinned while it scrolls and counting what it ticks: a fix something
// already handles, a batch, a session, or a pull request, is left out and says so, and
// counted on the closed line; a bump with no fix released can't be ticked; a leaked secret
// is never batched, its line offering Fix alone… (onFixSecret). Launch is the launch
// options' own (LaunchFields) with the batch prompts alone (batchPrompts): the prompt, the
// agent, model, effort, plan mode, and the worktree; the repository launches on its own
// launch defaults, the profile never chosen here, as the Fix dialog by fix launches each.
// Preview is the prompt filled in with the real alerts of the fixes launched
// (RepoFixPlan's), planned whether open or not, so its closed line counts its lines.
//
// Open launches through the launch queue the Fix dialog by fix shares (useLaunchQueue): a
// repository not cloned is cloned into the clone root first (Clone and open), then one
// session names every alert of the fixes launched (RepoLaunchRequest.alerts), which Go
// takes whole as units, claims for the batch, and fills the checklist with. A hold asks
// first; a launch that starts with nothing to say closes the dialog.
export default function RepoFixDialog({
  owner,
  name,
  cloned,
  scope,
  preset = null,
  agents,
  cloneWhere,
  samples = false,
  onFixSecret,
  onClose,
  onReport,
}: RepoFixDialogProps) {
  const id = useId()
  const repo = `${owner}/${name}`
  const [opening] = useState(() => openingOf(scope, preset !== null))
  const [pressed, setPressed] = useState<DialogScope>(opening.pressed)
  // split runs the fixes ticked past 10 in passes of 10, the first now.
  const [split, setSplit] = useState(false)
  const [open, setOpen] = useState<Section | null>(opening.fixes ? 'fixes' : null)
  const [choices, setChoices] = useState<Choices>(noChoices)
  const plan = useQuery(() => repoFixPlan(repo), [repo])
  // queue runs the one launch: once it starts, the fixes it took are unticked and the plan
  // read again, so they read as the batch's, and the same ticks never launch twice.
  const queue = useLaunchQueue({
    agents,
    onClose,
    onReport,
    onStarted: () => {
      void plan.refetch()
    },
  })
  const { ticks, running } = queue

  const config = useQuery(() => all([listPrompts(), listProfiles()]), [])
  const units = plan.data?.units ?? []
  const sample = samples || plan.data?.samples === true
  // presetKeys are the preset's fixes: the next pass's as the plan reads it (FixPlan.next),
  // else as the card had it, or those the card showed in view.
  const nextPass = plan.data?.next ?? null
  const presetKeys =
    preset === null
      ? []
      : scope === 'next' && nextPass !== null && nextPass.units.length > 0
        ? nextPass.units
        : preset.keys
  // A fix the user never ticked or unticked is ticked as the scope the dialog opened on
  // ticks it; a scope chosen since sets each one.
  const byDefault = new Set(
    opening.ticks === 'preset' ? presetKeys : opening.ticks === null ? [] : scopeKeys(units, opening.ticks),
  )
  const tickable = units.filter((u) => placeOf(u) === 'open')
  const ticked = tickable.filter((u) => ticks.on(u.key, byDefault.has(u.key)))
  const n = ticked.length
  const passing = split && n > sizeWarnAbove && n <= sizeMost
  const launching = passing ? ticked.slice(0, sizeWarnAbove) : ticked
  const guard = sizeGuard(n, split, alertsOf(launching))
  const handled = units.filter((u) => placeOf(u) === 'handled').length

  const offered = config.data === undefined ? [] : batchPrompts(config.data[0], units)
  const profiles = config.data?.[1] ?? []
  const promptId = choices.promptId !== 0 ? choices.promptId : (offered[0]?.id ?? 0)
  const prompt = offered.find((p) => p.id === promptId)
  const uncovered = uncoveredKinds(prompt, launching)
  // target is the repository's launch, resolved on its own launch defaults with the prompt
  // and agent chosen: where its clone is, or would go, and the settings it lands on.
  const targets = useQuery(
    () => resolveRepoLaunches({ repos: [repo], promptId, agent: choices.agent }),
    [repo, promptId, choices.agent],
    { enabled: promptId !== 0 },
  )
  const target = targets.data?.find((t) => t.repo.toLowerCase() === repo.toLowerCase())
  const resolved = target?.resolution ?? null
  const isCloned = target?.clone.cloned ?? cloned
  const problem = targetProblem(target)
  const agent = resolved === null ? undefined : agentOf(agents, resolved.agent.id)
  const agentName = agent?.name ?? resolved?.agent.name ?? ''
  // sent are the choices the launch is sent with: never a profile.
  const sent: Choices = { ...choices, profile: '' }
  const keys = alertKeysOf(launching)
  // subject is the launch as the preview plans it, with every alert of the fixes launched,
  // once the repository has a clone and something is ticked; samples plan nothing.
  const subject =
    target === undefined || !target.clone.cloned || resolved === null || problem !== '' || keys.length === 0 || sample
      ? null
      : {
          kind: '' as const,
          trusted: true,
          key: JSON.stringify([repo, target.clone.dir, keys]),
          preview: (c: Choices) =>
            previewRepoLaunch({
              ...repoLaunchRequest(repo, target.clone.dir, c.promptId, { ...c, profile: '' }),
              alerts: keys,
            }),
        }
  const planned: PreviewState = usePlannedLaunch(
    subject ?? idle,
    { ...sent, promptId },
    subject !== null && promptId !== 0,
  )
  const launch = queue.launches.get(repo)
  const canOpen =
    !sample &&
    !running &&
    launching.length > 0 &&
    n <= sizeMost &&
    prompt !== undefined &&
    uncovered.length === 0 &&
    resolved !== null &&
    target !== undefined &&
    !targets.pending &&
    targets.error === '' &&
    problem === '' &&
    retryable(launch)

  // focused says the pressed scope took the focus as it first showed, as the launch
  // options' prompt does, once the plan is read.
  const focused = useRef(false)
  const focusScope = (el: HTMLButtonElement | null) => {
    if (el !== null && !focused.current) {
      focused.current = true
      el.focus()
    }
  }

  const toggle = (section: Section) => {
    setOpen(open === section ? null : section)
  }

  // choose presses a scope: Custom keeps the ticks and opens Fixes; any other ticks that
  // scope's fixes alone.
  const choose = (s: DialogScope) => {
    setSplit(false)
    setPressed(s)

    if (s === 'custom') {
      setOpen('fixes')

      return
    }

    ticks.set(
      tickable.map((u) => u.key),
      false,
    )
    ticks.set(s === 'preset' ? presetKeys : scopeKeys(units, s), true)
  }

  // takeWorst ticks the 10 worst of those ticked alone, which is what pass 1 would take.
  const takeWorst = () => {
    ticks.set(
      tickable.map((u) => u.key),
      false,
    )
    ticks.set(
      ticked.slice(0, sizeWarnAbove).map((u) => u.key),
      true,
    )
    setPressed('custom')
    setSplit(false)
  }

  const tick = (unit: SecurityFixUnit, on: boolean) => {
    ticks.set([unit.key], on)
    setPressed('custom')
    setSplit(false)
  }

  const chooseLaunch = (next: Choices) => {
    setChoices({ ...next, profile: '' })
    queue.setError('')
  }

  // openIt launches the fixes ticked, or pass 1 of them, in one session, with the choices
  // and alerts as the click found them, cloning the repository first when it has none.
  const openIt = () => {
    if (target === undefined) {
      return
    }

    const sending = sent
    const alerts = keys

    void queue.openAll([
      {
        key: repo,
        repo,
        cloned: target.clone.cloned,
        dir: target.clone.dir,
        request: (dir) => ({ ...repoLaunchRequest(repo, dir, promptId, sending), alerts }),
        boxes: launching.map((u) => u.key),
      },
    ])
  }

  // The sections' closed lines, each saying what it holds.
  const fixes = fixesLine(ticked, handled)
  const worktree =
    planned.kind === 'ready' && planned.preview.worktree !== null
      ? (planned.preview.worktree.path.split('/').at(-1) ?? '')
      : 'a worktree of its own'
  // launchProblem is why the launch has no settings, once that is settled: the library that
  // couldn't load, no batch prompt in it, or Go's refusal, in its words; '' while it has
  // them or they are still being worked out.
  const launchProblem =
    config.data === undefined
      ? config.error
      : prompt === undefined
        ? 'No prompt in your library fixes many alerts at once.'
        : targets.pending
          ? ''
          : targets.error !== ''
            ? targets.error
            : resolved === null
              ? problem || 'Its launch settings couldn’t be worked out.'
              : ''
  const launchLine: SectionLine =
    resolved === null
      ? launchProblem !== ''
        ? { strong: 'Can’t launch', rest: ` · ${launchProblem}` }
        : { strong: config.data === undefined ? 'Loading…' : 'Working it out…', rest: '' }
      : {
          strong: agentName,
          rest: [
            '',
            (choices.model ?? resolved.model.inherited) === ''
              ? 'default model'
              : modelLabel(choices.model ?? resolved.model.inherited, agent?.models),
            resolved.effortOff
              ? ''
              : (choices.effort ?? resolved.effort.inherited) === ''
                ? 'default effort'
                : `${effortLabel(choices.effort ?? resolved.effort.inherited, agent?.effortLevels)} effort`,
            (choices.planMode ?? resolved.planMode.inherited) ? 'plan first' : '',
            prompt?.nickname ?? '',
            worktree,
          ]
            .filter((p, i) => i === 0 || p !== '')
            .join(' · '),
        }
  // previewStands is where the preview stands: a launch that can't be planned says why, in
  // Go's words, never planning on.
  const previewStands = (): PreviewStands => {
    if (launching.length === 0) {
      return 'none'
    }

    if (!isCloned) {
      return 'not-cloned'
    }

    if (sample) {
      return { failed: 'Sample alerts plan no launch.' }
    }

    if (subject === null) {
      return launchProblem === '' ? 'planning' : { failed: launchProblem }
    }

    switch (planned.kind) {
      case 'ready':
        return planned.preview.prompt.split('\n').length
      case 'failed':
        return { failed: planned.message }
      default:
        return 'planning'
    }
  }
  const previewWords = previewLine(previewStands(), alertsOf(launching))

  // last is the fourth scope button: Custom, or the preset the dialog opened on in its place,
  // counting the fixes of it the dialog may tick.
  const inPreset = tickable.filter((u) => presetKeys.includes(u.key))
  const last: { scope: DialogScope; label: string; count: SecurityFixScopes['all'] | null } =
    preset === null
      ? { scope: 'custom', label: 'Custom', count: { units: n, alerts: alertsOf(ticked) } }
      : { scope: 'preset', label: preset.label, count: { units: inPreset.length, alerts: alertsOf(inPreset) } }
  const buttons = [
    ...scopeButtons.map((b) => ({ scope: b.scope, label: b.label, count: plan.data?.scopes[b.field] ?? null })),
    last,
  ]
  const scopes = (
    <div role="group" aria-label="Scope" className="grid grid-cols-4 gap-1.5">
      {buttons.map((b) => {
        const count = b.count
        const own = b.scope === 'custom' && pressed !== 'custom'
        const fixWords = own || count === null ? 'tick your own' : counted(count.units, 'fix', 'fixes')
        const on = pressed === b.scope

        return (
          <button
            key={b.scope}
            ref={on ? focusScope : undefined}
            type="button"
            data-scope={b.scope}
            aria-pressed={on}
            aria-label={`${b.label}: ${fixWords}`}
            title={
              own || count === null
                ? 'Tick the fixes yourself'
                : `${counted(count.units, 'fix', 'fixes')} · ${counted(count.alerts, 'alert', 'alerts')}`
            }
            disabled={running}
            onClick={() => {
              choose(b.scope)
            }}
            className={`flex min-w-0 flex-col items-start gap-px rounded-lg border px-2.5 py-1.5 text-left transition-colors focus-visible:outline-2 focus-visible:outline-accent disabled:opacity-disabled short:flex-row short:items-baseline short:justify-between short:gap-1.5 short:py-1 ${on ? 'border-accent/65 bg-accent/10' : 'border-border hover:bg-raised'}`}
          >
            <span className="max-w-full truncate text-body font-semibold text-text">{b.label}</span>
            <span className="text-xs whitespace-nowrap text-muted tabular-nums short:hidden">{fixWords}</span>
            <span aria-hidden="true" className="hidden text-xs text-muted tabular-nums short:inline">
              {own || count === null ? '…' : formatCount(count.units)}
            </span>
          </button>
        )
      })}
    </div>
  )

  const meter = (
    <div
      data-size
      className={`mt-4 flex items-center gap-2.5 short:mt-3 ${guard.kind === 'none' ? '' : 'short:hidden'}`}
    >
      <span className={sectionTitleClass}>Size</span>
      <span
        role="meter"
        aria-label="Fixes in one session"
        aria-valuemin={0}
        aria-valuemax={sizeMost}
        aria-valuenow={Math.min(n, sizeMost)}
        title={
          n <= sizeWarnAbove
            ? 'A size one session finishes; worst first, so if it stops early the worst are done'
            : 'Past 10, sessions stall'
        }
        className="relative h-2 min-w-0 grow rounded-full bg-raised"
      >
        <span
          className={`absolute inset-y-0 left-0 rounded-full ${n > sizeMost ? 'bg-danger' : n > sizeWarnAbove ? 'bg-warning' : 'bg-success'}`}
          style={{ width: `${String(Math.min(100, (n / sizeMost) * 100))}%` }}
        />
        <span aria-hidden="true" className="absolute -inset-y-1 left-1/5 w-0.5 rounded-xs bg-text/55" />
      </span>
      <span className="shrink-0 text-xs text-muted tabular-nums">
        {formatCount(n)} of {formatCount(sizeMost)}
      </span>
    </div>
  )

  // warnings are the pinned part's other warnings, never inside a section.
  const warnings = [
    config.data !== undefined && offered.length === 0
      ? 'No prompt in your library fixes many alerts at once: restore the Fix repository alerts starter on the Prompts page.'
      : '',
    prompt !== undefined && uncovered.length > 0
      ? `“${prompt.nickname}” doesn’t fix ${alertKindsText(uncovered)}: untick them, or choose another prompt.`
      : '',
    problem,
  ].filter((w) => w !== '')

  let fixesBody: ReactNode

  if (units.length === 0) {
    fixesBody = <p className="pt-2 text-xs text-muted">Nothing on {repo} to fix now.</p>
  } else {
    fixesBody = fixGroups(units).map((g) => {
      const kind = g.units[0]?.kind ?? 'dependabot'
      const on = g.units.filter((u) => ticked.includes(u)).length

      return (
        <section key={g.key} data-group={g.key} aria-label={g.heading}>
          <h4 className="sticky top-0 z-10 -mx-3.5 mb-1 flex items-center gap-1.5 border-b border-border bg-surface px-3.5 pt-2.5 pb-1.5 text-caption font-semibold tracking-wide whitespace-nowrap text-text/80 uppercase">
            {groupIcons[kind]}
            <span className="min-w-0 truncate">{g.heading}</span>
            {kind !== 'secret-scanning' && (
              <span className="ml-auto shrink-0 font-medium tracking-normal text-muted normal-case tabular-nums">
                {formatCount(on)} of {formatCount(g.units.length)} ticked
              </span>
            )}
          </h4>
          <ul aria-label={g.heading}>
            {g.units.map((u) => (
              <UnitLine
                key={u.key}
                unit={u}
                checked={ticked.includes(u)}
                locked={running}
                onTick={(on) => {
                  tick(u, on)
                }}
                onFixAlone={
                  onFixSecret === undefined || u.alerts[0] === undefined
                    ? undefined
                    : () => {
                        const key = u.alerts[0]?.key ?? ''

                        queue.close()
                        onFixSecret(key, repo)
                      }
                }
              />
            ))}
          </ul>
        </section>
      )
    })
  }

  let launchBody: ReactNode

  if (config.data === undefined) {
    launchBody =
      config.error === '' ? (
        <p role="status" className="flex items-center gap-2 pt-2 text-muted">
          <Spinner />
          Loading the launch settings…
        </p>
      ) : (
        <ErrorBanner>Couldn’t load the launch settings: {config.error}</ErrorBanner>
      )
  } else if (prompt === undefined) {
    launchBody = <p className="pt-2 text-xs text-muted">No prompt to launch with.</p>
  } else if (resolved === null) {
    launchBody = targets.pending ? (
      <p role="status" className="flex items-center gap-2 pt-2 text-muted">
        <Spinner />
        Working out the launch settings…
      </p>
    ) : (
      <ErrorText error={targets.error} />
    )
  } else {
    const profileLine = target === undefined ? '' : profilesLine([target])

    launchBody = (
      <div className="-mx-3.5">
        <LaunchFields
          subject={{ kind: '', trusted: true }}
          resolved={resolved}
          choices={choices}
          onChoices={chooseLaunch}
          agents={agents}
          profiles={profiles}
          resolveError={targets.error}
          prompt={
            <PromptChoice
              id={id}
              value={promptId}
              options={offered.map((p) => ({ id: p.id, label: p.nickname }))}
              about={prompt.name === prompt.nickname ? '' : prompt.name}
              disabled={running}
              onChange={(chosen) => {
                chooseLaunch({ ...choices, promptId: chosen })
              }}
            />
          }
          profile={
            <div className="flex flex-col gap-0.5 text-xs">
              <p className="text-text">{profileLine === '' ? 'On its own profile' : profileLine}</p>
              <p className="text-muted">
                It launches on the repository’s own launch defaults, its org’s profile above all: the profile isn’t
                changed here.
              </p>
            </div>
          }
          worktree={
            <label className="flex items-center gap-2">
              <input type="checkbox" checked disabled className="checkbox" />
              <span className="text-muted">Start in a worktree</span>
              <span className="ml-auto text-caption text-muted">always, one for the whole session</span>
            </label>
          }
        />
      </div>
    )
  }

  const status = launch === undefined ? null : launchWords(launch, repo)

  return (
    <LaunchFrame
      id={id}
      label={`Fix ${repo}`}
      title={`Fix ${repo}`}
      about={
        <>
          <ShieldAlertIcon className="size-3.5 shrink-0 short:hidden" />
          <span className="truncate short:hidden">One session · one worktree · one pull request</span>
        </>
      }
      aboutTitle="One session · one worktree · one pull request"
      onClose={queue.close}
    >
      {/* No column here takes flex-1, which the desktop's WebKit would draw empty (see
          LaunchFrame): the pinned parts keep their height, and the one open section shrinks
          to what they leave it, scrolling inside itself. */}
      <div data-fix-body className="flex min-h-0 flex-col text-sm">
        {plan.data === undefined ? (
          <div className="shrink-0 px-3.5 py-3">
            {plan.error === '' ? (
              <p role="status" className="flex items-center gap-2 text-muted">
                <Spinner />
                Reading {repo}’s fixes…
              </p>
            ) : (
              <ErrorBanner>
                Couldn’t read {repo}’s fixes: {plan.error}
              </ErrorBanner>
            )}
          </div>
        ) : (
          <>
            <div data-pinned className="shrink-0 px-3.5 pt-2.5 pb-3 short:pt-2 short:pb-2.5">
              {!isCloned && problem === '' && (
                <p className="mb-2 flex items-center gap-1.5 text-xs text-warning">
                  <FolderIcon className="size-3.5 shrink-0" />
                  Not cloned: Open clones it into {cloneWhere} first.
                </p>
              )}
              {scopes}
              {meter}
              <Guard
                guard={guard}
                onTake={takeWorst}
                onSplit={() => {
                  setSplit(!split)
                }}
              />
              {warnings.map((w) => (
                <p key={w} className="mt-2 flex items-start gap-1.5 text-xs text-warning">
                  <AlertIcon className="mt-0.5 size-3.5 shrink-0" />
                  {w}
                </p>
              ))}
            </div>
            <DisclosureSection
              id={`${id}-fixes`}
              title="Fixes"
              summary={<Line line={fixes} />}
              open={open === 'fixes'}
              onToggle={() => {
                toggle('fixes')
              }}
            >
              {fixesBody}
            </DisclosureSection>
            <DisclosureSection
              id={`${id}-launch`}
              title="Launch"
              summary={<Line line={launchLine} />}
              open={open === 'launch'}
              onToggle={() => {
                toggle('launch')
              }}
            >
              {launchBody}
            </DisclosureSection>
            <LaunchPreviewSection
              subject={subject ?? idle}
              choices={{ ...sent, promptId }}
              planned={
                subject !== null
                  ? planned
                  : {
                      kind: 'none',
                      why: sample
                        ? 'Sample alerts plan no launch.'
                        : launching.length === 0
                          ? 'Tick a fix to preview the launch.'
                          : `The preview shows once ${repo} is cloned.`,
                    }
              }
              open={open === 'preview'}
              onToggle={() => {
                toggle('preview')
              }}
              summary={<Line line={previewWords} />}
            />
          </>
        )}
        <div className="flex shrink-0 flex-col gap-2 border-t border-border px-3.5 py-2.5 short:py-2">
          {sample && (
            <p role="status" className="text-xs text-muted">
              Sample alerts, on sample repositories: this shows what a fix offers, and launches nothing.
            </p>
          )}
          {status !== null && launch !== undefined && (
            <p
              role={launch.kind === 'failed' ? 'alert' : 'status'}
              className={`flex flex-wrap items-center gap-2 text-xs ${status.tone}`}
            >
              {(launch.kind === 'cloning' || launch.kind === 'starting') && <Spinner className="size-3" />}
              <span>{status.text}</span>
              {launch.kind === 'held' && (
                <button
                  type="button"
                  onClick={() => {
                    queue.confirmHold(repo)
                  }}
                  className={quietButtonClass}
                >
                  Start beside it…
                </button>
              )}
            </p>
          )}
          <ErrorText error={queue.error} />
          {running && <p className="text-xs text-muted">Closing leaves the launch under way to finish.</p>}
          <div className="flex items-center justify-end gap-2">
            <span className="mr-auto flex min-w-0 items-center gap-1.5 truncate text-xs text-muted">
              {secretsLine(units) !== '' && (
                <>
                  <LockIcon className="size-3.5 shrink-0" />
                  <span className="truncate">{secretsLine(units)}</span>
                </>
              )}
            </span>
            <button type="button" onClick={queue.close} className={`${buttonClass} shrink-0`}>
              {queue.launched ? 'Done' : 'Cancel'}
            </button>
            {retryable(launch) && (
              <button type="button" disabled={!canOpen} onClick={openIt} className={`${primaryButtonClass} shrink-0`}>
                <TerminalIcon className="size-4" />
                {running ? 'Opening…' : repoOpenLabel(launching.length, agentName, isCloned, passing)}
              </button>
            )}
          </div>
        </div>
      </div>
      {queue.hold(agentName)}
    </LaunchFrame>
  )
}

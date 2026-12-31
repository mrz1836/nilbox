import { memo, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'

import { attempt } from '../../lib/call'
import { counted, formatCount } from '../../lib/format'
import { agentName } from '../../lib/launch'
import type { Edge } from '../../lib/nextStep'
import { asks, severityLabels } from '../../lib/security'
import type { SecurityTab } from '../../lib/securityTab'
import { followOf, nextWords, ticksOf, ticksWords, type Follow, type Tick } from '../../lib/securityFollow'
import {
  groupCount,
  groupHeading,
  groupsOf,
  initials,
  kindTitle,
  pullOf,
  repoFixScopes,
  repoLine,
  repoStory,
  scopeUnits,
  severityOrder,
  unitFixing,
  unitReason,
  unitStateLabel,
  unitWords,
  type RepoFixScope,
  type ShownRepoCard,
  type ShownUnit,
} from '../../lib/securityRepo'
import { cardBox, clickTicks, noUnits, tickable, untickableWhy } from '../../lib/securitySelect'
import { noSessionsById, sessionsFor, type SessionsById } from '../../lib/securitySessions'
import { cardSession, endedShownMs, sinceWhen } from '../../lib/sessions'
import { formatAge, formatAgo } from '../../lib/time'
import { toneFill, toneText, type Tone } from '../../lib/tone'
import { useNowAs } from '../../lib/useNow'
import {
  focusSession,
  openExternal,
  securityUnitAlerts,
  type AgentSession,
  type SecurityBatch,
  type SecurityRepoCard,
  type SecuritySeverityCounts,
  type SecurityUnit,
  type SecurityUnitAlert,
} from '../../platform'
import { AgentSlot, optionsClass, partRing } from '../card/AgentSlot'
import { ActionColumn, cardVerbClass } from '../card/CardActions'
import { cardRowClass, edgeBar, ToneChip, TriageTag } from '../card/CardParts'
import { CardStory } from '../card/CardStory'
import { ErrorText, ghostButtonClass, inkLinkClass } from '../controls'
import {
  ArchiveIcon,
  BoxIcon,
  BugIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ClockIcon,
  ExternalIcon,
  FolderIcon,
  LinkIcon,
  LockIcon,
  MoreIcon,
  MuteIcon,
  PinIcon,
  ResetIcon,
  ShieldAlertIcon,
  SparkIcon,
  TerminalIcon,
} from '../icons'
import { repoRuleItems } from '../ItemMenu'
import { MenuButton, type MenuItem } from '../Menu'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { hoverClass, snoozeMenu } from '../TriageControls'
import { RefreshButton, refreshItems, useCardRefresh, type CardRefresh } from './CardRefresh'
import { severityFills, StateTag } from './parts'
import { repoSetAside, RepoTriage, type SecurityActions } from './SecurityRow'

// SeverityBar is a repository card's state column: its alerts by severity, worst first, as
// a gapped bar whose parts are as long as their counts, and the counts under it.
function SeverityBar({ counts }: { counts: SecuritySeverityCounts }) {
  const shown = severityOrder.filter((s) => counts[s] > 0)
  const words = shown.map((s) => `${formatCount(counts[s])} ${s}`).join(' · ')

  return (
    <div data-severity className="flex w-full max-w-28 flex-col items-end gap-1">
      <span
        role="img"
        aria-label={words === '' ? 'No alert' : words}
        title={words}
        className="flex h-1.75 w-full gap-0.5 overflow-hidden rounded-full bg-raised"
      >
        {shown.map((s) => (
          <span key={s} className={`min-w-0.75 ${severityFills[s]}`} style={{ flexGrow: counts[s] }} />
        ))}
      </span>
      <span aria-hidden="true" className="flex gap-1.75 text-caption whitespace-nowrap text-muted tabular-nums">
        {shown.map((s) => (
          <span key={s} title={`${formatCount(counts[s])} ${s}`} className="inline-flex items-center gap-0.75">
            <span className={`size-1.5 rounded-xs ${severityFills[s]}`} />
            {formatCount(counts[s])}
          </span>
        ))}
      </span>
    </div>
  )
}

// KindCounts are a card's alerts by kind, after its byline: two quiet counts, a package's
// mark and Dependabot's, a bug's and code scanning's, each said whole in its tooltip.
function KindCounts({ card }: { card: ShownRepoCard }) {
  const { dependabot, codeScanning } = card.kinds

  if (dependabot === 0 && codeScanning === 0) {
    return null
  }

  return (
    <span data-kinds className="relative z-10 inline-flex shrink-0 items-center gap-2.25 tabular-nums @max-3xl:hidden">
      {dependabot > 0 && (
        <span title={kindTitle(dependabot, 'dependabot')} className="inline-flex items-center gap-0.75">
          <BoxIcon className="size-3 shrink-0" />
          <span className="sr-only">Dependabot</span>
          {formatCount(dependabot)}
        </span>
      )}
      {codeScanning > 0 && (
        <span title={kindTitle(codeScanning, 'code-scanning')} className="inline-flex items-center gap-0.75">
          <BugIcon className="size-3 shrink-0" />
          <span className="sr-only">Code scanning</span>
          {formatCount(codeScanning)}
        </span>
      )}
    </span>
  )
}

// RepoChips are a card's chips, only when something is unusual: a leaked secret, which is
// revoked first and fixed alone, and a repository not cloned, which a fix clones first.
function RepoChips({ card, cloneWhere }: { card: ShownRepoCard; cloneWhere: string }) {
  const secrets = card.kinds.secretScanning

  if (secrets === 0 && card.cloned) {
    return null
  }

  return (
    <span data-chips className="relative z-10 inline-flex shrink-0 items-center gap-1.5">
      {secrets > 0 && (
        <ToneChip tone="danger" title="A leaked secret: revoke it, then fix it alone">
          <LockIcon className="size-3 shrink-0" />
          {counted(secrets, 'leaked secret', 'leaked secrets')}
        </ToneChip>
      )}
      {!card.cloned && (
        <ToneChip tone="warning" title={`Not cloned: a fix clones it into ${cloneWhere} first`}>
          <FolderIcon className="size-3 shrink-0" />
          Not cloned
        </ToneChip>
      )}
    </span>
  )
}

// PrimaryMove is a card's primary, the human's move: in the Snoozed and Dismissed lists,
// Unsnooze or Restore where the repository's own triage put it there; while it follows a
// batch (follow), Show terminal, breathing, while the batch's session waits on the user, and
// the batch's pull request once it has one, loud while some of it came back to do; Open #88
// once a pull request about its fixes is open and it waits on it, in the review sheet while
// the inbox holds it; else Show, which unfolds its fixes (Hide once it has), loud while a fix
// is the user's to do.
function PrimaryMove({
  card,
  tab,
  edge,
  follow,
  canFocus,
  open,
  onToggle,
  onError,
  actions,
}: {
  card: ShownRepoCard
  tab: SecurityTab
  edge: Edge
  follow: Follow | null
  // canFocus reports the batch's session's terminal tab there to show.
  canFocus: boolean
  open: boolean
  onToggle: () => void
  onError: (message: string) => void
  actions: SecurityActions
}) {
  const name = `${card.owner}/${card.name}`
  const snoozed = tab === 'snoozed' && card.snoozedUntil !== ''
  const session = follow?.batch.session ?? null
  const batchPull = follow?.batch.pull ?? null

  if (follow?.batch.stage === 'needs-you' && session !== null) {
    return (
      <button
        type="button"
        data-verb="terminal"
        disabled={!canFocus}
        title="The session waits on you: show its terminal tab"
        onClick={() => {
          void attempt(focusSession(session.id)).then((shown) => {
            onError(shown.ok ? '' : shown.error)
          })
        }}
        className={`${cardVerbClass('urgent', false)} motion-safe:animate-breathe`}
      >
        <TerminalIcon className="size-3.5" />
        Show terminal
      </button>
    )
  }

  if (follow !== null && batchPull !== null && follow.batch.stage !== 'working') {
    const number = String(batchPull.number)

    return (
      <button
        type="button"
        data-verb="open-pull"
        aria-label={batchPull.itemId > 0 ? undefined : `Open #${number} on GitHub`}
        title={batchPull.itemId > 0 ? `Open #${number} in the review sheet` : `Open #${number} on GitHub`}
        onClick={() => {
          actions.onOpenPull(batchPull)
        }}
        className={cardVerbClass(edge, edge !== 'yours')}
      >
        Open #{number}
      </button>
    )
  }

  if (snoozed || (tab === 'dismissed' && card.dismissedAt !== '')) {
    return (
      <button
        type="button"
        data-verb={snoozed ? 'unsnooze' : 'restore'}
        title={snoozed ? `End the snooze of every alert on ${name}` : `Put every alert on ${name} back in Open`}
        onClick={() => {
          actions.onRestore([{ of: 'repo', key: card.repoKey }], name, snoozed)
        }}
        className={cardVerbClass(card.edge, true)}
      >
        {snoozed ? 'Unsnooze' : 'Restore'}
      </button>
    )
  }

  const number = tab === 'open' && edge === 'waiting' ? card.pulls[0] : undefined

  if (number !== undefined) {
    const pull = pullOf(card.units, number)
    const inSheet = pull !== null && pull.itemId > 0

    return (
      <button
        type="button"
        data-verb="open-pull"
        aria-label={inSheet ? undefined : `Open #${String(number)} on GitHub`}
        title={inSheet ? `Open #${String(number)} in the review sheet` : `Open #${String(number)} on GitHub`}
        onClick={() => {
          if (pull === null) {
            openExternal(`https://github.com/${name}/pull/${String(number)}`)
          } else {
            actions.onOpenPull(pull)
          }
        }}
        className={cardVerbClass(edge, true)}
      >
        Open #{number}
      </button>
    )
  }

  return (
    <button
      type="button"
      data-verb="show"
      aria-expanded={open}
      title={open ? `Fold ${name}’s fixes` : `Show ${name}’s fixes`}
      onClick={onToggle}
      className={cardVerbClass(edge, edge !== 'yours')}
    >
      {open ? 'Hide' : 'Show'}
    </button>
  )
}

// FixSplit is a card's agent slot while nothing runs on it: ✦ Fix 23 in one session…, every
// fix the repository's Fix dialog ticks to start, in one session, one worktree, and one
// pull request (the leaked secrets stay out, fixed alone), and its ▾, which takes Critical
// & high, Dependabot only, Code scanning only, or Choose…, each counted, as the dialog
// counts them. Once a pass's pull request merged and the repository offers the next
// (RepoCard.next), the button is that pass: ✦ Fix the next 10…, which opens the dialog with
// its fixes ticked. Nothing while no fix is to do, nor while the tab hands no fix (onFix).
function FixSplit({
  card,
  onFix,
}: {
  card: ShownRepoCard
  onFix: ((card: SecurityRepoCard, scope: RepoFixScope) => void) | undefined
}) {
  const next = card.next !== null && card.next.units.length > 0 ? card.next : null
  const n = next === null ? scopeUnits(card.units, 'all').length : next.units.length

  if (onFix === undefined || n === 0) {
    return null
  }

  const name = `${card.owner}/${card.name}`
  const clones = card.cloned ? '' : ', cloning it first'
  const words = next === null ? `Fix ${formatCount(n)}` : `Fix the next ${formatCount(n)}`

  return (
    <div data-fix-split className="inline-flex h-7.5 max-w-full min-w-0 items-stretch text-body">
      <button
        type="button"
        aria-haspopup="dialog"
        aria-label={`${words} in one session…`}
        title={
          next === null
            ? `Fix ${counted(n, 'fix', 'fixes')} on ${name} in one session${clones}: one worktree, one pull request`
            : `The pass after #${String(next.pull)} merged: the next ${counted(n, 'fix', 'fixes')} of ${formatCount(next.left)} still to do on ${name}, the worst first, in one session${clones}`
        }
        onClick={() => {
          onFix(card, next === null ? 'all' : 'next')
        }}
        className={`inline-flex min-w-0 items-center gap-1.5 rounded-l-lg border border-border pr-1.75 pl-2.25 font-semibold text-text transition-colors hover:bg-raised ${partRing}`}
      >
        <SparkIcon className="size-3.5 shrink-0 text-accent" />
        <span className="min-w-0 truncate @max-5xl:hidden">{words} in one session…</span>
        <span className="hidden min-w-0 truncate @max-5xl:inline @max-3xl:sr-only">{words}…</span>
      </button>
      <MenuButton
        label="Fix options"
        title="Choose the fixes the session takes"
        boxClassName="flex"
        items={() =>
          repoFixScopes.map(({ scope, label }) => {
            const taken = scopeUnits(card.units, scope).length

            return {
              label,
              hint: scope === 'choose' ? undefined : counted(taken, 'fix', 'fixes'),
              disabled: taken === 0,
              onSelect: () => {
                onFix(card, scope)
              },
            }
          })
        }
        className={optionsClass(true)}
      >
        <ChevronDownIcon className="size-3 shrink-0" />
      </MenuButton>
    </div>
  )
}

// ticksTone is a batch's ticks' color, its words' and its done ticks', by where it stands:
// an agent's while its session works, amber while it waits on the user, the accent once some
// came back to do, done's otherwise.
function ticksTone(batch: SecurityBatch): Tone {
  if (batch.stage === 'working') {
    return 'info'
  }

  if (batch.stage === 'needs-you') {
    return 'warning'
  }

  return batch.released.length > 0 ? 'accent' : 'success'
}

// tickFill is a tick's fill, by what the batch's session did of its unit: done, in the
// batch's tone; given back, amber; still to do, faint.
function tickFill(tick: Tick, tone: Tone): string {
  switch (tick) {
    case 'on':
      return toneFill[tone]
    case 'no':
      return 'bg-warning'
    case '':
      return 'bg-muted/30'
  }
}

// BatchTicks are how far a batch has got, the last part of its card's live pill (joined) or
// alone: "3 of 7", then a tick per unit it took on, filled as its session ticks them off its
// checklist, those it gave back last, in amber. A batch of more than tickMost units draws its
// ticks as one bar, each part as long as its count.
function BatchTicks({ batch, joined }: { batch: SecurityBatch; joined: boolean }) {
  const ticks = ticksOf(batch)
  const runs = ticks.length > tickMost ? tickRuns(ticks) : ticks.map((t) => ({ tick: t, n: 1 }))
  const tone = ticksTone(batch)

  return (
    <span
      data-ticks={`${String(batch.done)}/${String(batch.units)}`}
      role="img"
      aria-label={ticksWords(batch)}
      title={ticksWords(batch)}
      className={`inline-flex shrink-0 items-center gap-1.5 px-2 font-semibold tabular-nums ${toneText[tone]} ${joined ? 'rounded-r-lg border border-l-0 border-border' : 'h-7.5 rounded-lg border border-border text-body'}`}
    >
      {formatCount(batch.done)} of {formatCount(batch.units)}
      <span aria-hidden="true" className="flex h-1.75 w-10 gap-0.5 @max-3xl:hidden">
        {runs.map((r, i) => (
          <span
            key={i}
            data-tick={r.tick}
            className={`min-w-0.75 rounded-full ${tickFill(r.tick, tone)}`}
            style={{ flexGrow: r.n }}
          />
        ))}
      </span>
    </span>
  )
}

// tickMost is the most ticks drawn one by one, the soft guard's ten: more draw as one bar.
const tickMost = 10

// tickRuns are ticks as runs of the same, each with how many it holds.
function tickRuns(ticks: readonly Tick[]): { tick: Tick; n: number }[] {
  const out: { tick: Tick; n: number }[] = []

  for (const tick of ticks) {
    const last = out.at(-1)

    if (last?.tick === tick) {
      last.n += 1
    } else {
      out.push({ tick, n: 1 })
    }
  }

  return out
}

// BatchSlot is a card's agent slot while it follows a batch: the batch's session as the
// inbox's live pill (AgentSlot), which opens its sessions, with its ticks (BatchTicks) as the
// split's last part; while the session waits on the user the card's primary shows its
// terminal, breathing, and the slot holds the ticks alone, as an inbox card's holds its ▾.
// Once no session shows (one that ended a day ago, or none listed), fallback.
function BatchSlot({
  batch,
  sessions,
  actions,
  fallback,
  onError,
}: {
  batch: SecurityBatch
  sessions: readonly AgentSession[]
  actions: SecurityActions
  fallback: ReactNode
  onError: (message: string) => void
}) {
  // The pill's session reads the clock for plain values alone, as a card by fix's does.
  const sessionId = useNowAs((now) => cardSession(sessions, now)?.id ?? null)
  const fresh = useNowAs((now) => {
    const s = cardSession(sessions, now)

    return s?.state === 'failed' && now.getTime() - Date.parse(sinceWhen(s)) < endedShownMs
  })
  const found = sessions.find((s) => s.id === sessionId) ?? null
  const session = found?.state === 'failed' && !fresh ? null : found

  if (session === null) {
    return fallback
  }

  return (
    <AgentSlot
      session={session}
      sessions={sessions}
      agents={actions.agents}
      busy={false}
      waits={batch.stage !== 'needs-you'}
      // A session shows, so the slot offers no launch.
      launch={{ words: '', label: '', title: '', disabled: true, onClick: () => undefined }}
      options={(joined) => <BatchTicks batch={batch} joined={joined} />}
      onShowTerminal={(id) => {
        void attempt(focusSession(id)).then((shown) => {
          onError(shown.ok ? '' : shown.error)
        })
      }}
    />
  )
}

// unitsShown is how many fixes of a group an unfolded card shows before Show all: enough to
// say what the group holds, few enough that the biggest repository unfolds at once.
const unitsShown = 3

// groupIcons are each kind's mark on its groups' headings.
const groupIcons: Readonly<Record<SecurityUnit['kind'], ReactNode>> = {
  dependabot: <BoxIcon className="size-3 shrink-0" />,
  'code-scanning': <BugIcon className="size-3 shrink-0" />,
  'secret-scanning': <LockIcon className="size-3 shrink-0" />,
}

// unitLinkWords say where a fix's name opens on GitHub (ShownUnit.url): its one alert, the
// worst of its alerts, or, for a fix the clones alone raise, its advisory.
function unitLinkWords(unit: ShownUnit): string {
  if (unit.alertCount === 0) {
    return 'Open its advisory on GitHub'
  }

  return unit.alertCount === 1
    ? 'Open its alert on GitHub'
    : `Open the worst of its ${formatCount(unit.alertCount)} alerts on GitHub`
}

// alertWhat is what tells one of a fix's alerts apart from the others in the list of them: a
// Dependabot alert's advisory, a code scanning alert's place (its file and line), else
// nothing.
function alertWhat(alert: SecurityUnitAlert): string {
  if (alert.ghsa !== '') {
    return alert.ghsa
  }

  const at = alert.location

  if (at === null || at.path === '') {
    return ''
  }

  return at.startLine > 0 ? `${at.path}:${String(at.startLine)}` : at.path
}

// alertMeta is the quieter line under one of a fix's alerts in the list of them: its
// number, what tells it apart (alertWhat), and its manifest, as "#3 · GHSA-… ·
// web/package-lock.json".
function alertMeta(alert: SecurityUnitAlert): string {
  return [`#${String(alert.number)}`, alertWhat(alert), alert.manifestPath].filter((p) => p !== '').join(' · ')
}

// UnitAlertsRead is what the list of a fix's alerts read: its alerts, as of the alert count
// the line had then (of), or why it couldn't; null before it first opens.
type UnitAlertsRead = { ok: true; alerts: SecurityUnitAlert[]; of: number } | { ok: false; error: string } | null

// UnitAlertsList is the list of a fix's alerts its line shows while unfolded, from what it
// read: each alert, worst first as its name opens the first, with its severity's dot and
// word, its advisory's summary or the tool's words, and, quieter, its number, what tells it
// apart, and its manifest (alertMeta), each opening its own page on GitHub; while it first
// reads, a line that says so; when it couldn't, why, and the worst alert its name opens; and
// when none is left, that.
function UnitAlertsList({ read, name, url }: { read: UnitAlertsRead; name: string; url: string }) {
  if (read === null) {
    return (
      <p role="status" className="flex items-center gap-1.5 px-1.5 py-1 text-xs text-muted">
        <Spinner className="size-3.5" />
        Reading its alerts…
      </p>
    )
  }

  if (!read.ok) {
    return (
      <p className="flex flex-wrap items-center gap-x-2 px-1.5 py-1 text-xs">
        <span role="alert" title={read.error} className="text-danger">
          Couldn’t read its alerts
        </span>
        {url !== '' && (
          <button
            type="button"
            onClick={() => {
              openExternal(url)
            }}
            className="inline-flex items-center gap-0.75 rounded-sm text-info hover:underline focus-visible:outline-2 focus-visible:outline-accent"
          >
            Open the worst on GitHub
            <ExternalIcon className="size-2.75 shrink-0" />
          </button>
        )}
      </p>
    )
  }

  if (read.alerts.length === 0) {
    return (
      <p title="GitHub closed them, or they were set aside" className="px-1.5 py-1 text-xs text-muted">
        None left in this list
      </p>
    )
  }

  return (
    <ul aria-label={`${name}’s alerts`} className="flex flex-col">
      {read.alerts.map((a) => {
        const said = [a.summary, a.message].find((w) => w !== '') ?? ''

        return (
          <li key={a.key}>
            <button
              type="button"
              data-alert={a.number}
              disabled={a.url === ''}
              title={a.url === '' ? undefined : 'Open it on GitHub'}
              onClick={() => {
                openExternal(a.url)
              }}
              className="flex w-full items-start gap-2 rounded-sm px-1.5 py-1 text-left focus-visible:outline-2 focus-visible:outline-accent enabled:cursor-pointer enabled:hover:bg-raised"
            >
              <span className="mt-px flex w-16 shrink-0 items-center gap-1.5 text-xs font-medium text-text">
                <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${severityFills[a.severity]}`} />
                {severityLabels[a.severity]}
              </span>
              <span className="min-w-0 flex-1">
                {said !== '' && <span className="block truncate text-xs text-text">{said}</span>}
                <span className="block truncate text-caption text-muted tabular-nums">{alertMeta(a)}</span>
              </span>
              {a.url !== '' && <ExternalIcon className="mt-0.5 size-3 shrink-0 text-muted" />}
            </button>
          </li>
        )
      })}
    </ul>
  )
}

// useUnitAlerts reads a fix's alerts for its list (a local read of the list the card is in,
// since the card only counts them, which asks GitHub nothing) as the list first unfolds, and
// again on a later unfold only when the last read failed or the fix's alert count has
// changed since.
function useUnitAlerts(unit: ShownUnit, repo: string, tab: SecurityTab) {
  const [read, setRead] = useState<UnitAlertsRead>(null)
  const [reading, setReading] = useState(false)

  const load = () => {
    if (reading || (read?.ok === true && read.of === unit.alertCount)) {
      return
    }

    const of = unit.alertCount

    setReading(true)
    void attempt(securityUnitAlerts(repo, tab, unit.key)).then((got) => {
      setReading(false)
      setRead(got.ok ? { ok: true, alerts: got.data, of } : { ok: false, error: got.error })
    })
  }

  // A read under way shows as reading, not what the last, failed, read said.
  return { read: reading && read?.ok !== true ? null : read, load }
}

// UnitAlertsToggle is the "2 alerts ▸" after the words of a fix with alerts, outside their
// clip, always shown: it unfolds the list of them under its line (UnitAlertsList) and folds
// it away again.
function UnitAlertsToggle({
  count,
  name,
  open,
  controls,
  onToggle,
}: {
  count: number
  name: string
  open: boolean
  controls: string
  onToggle: () => void
}) {
  const Chevron = open ? ChevronDownIcon : ChevronRightIcon
  const many = counted(count, 'alert', 'alerts')

  return (
    <button
      type="button"
      data-unit-alerts
      aria-label={`${name}’s ${many}`}
      aria-expanded={open}
      aria-controls={controls}
      title={open ? 'Hide its alerts' : 'Show its alerts, each with its advisory'}
      onClick={onToggle}
      className="inline-flex shrink-0 items-center gap-0.5 rounded-sm text-xs whitespace-nowrap text-info hover:underline focus-visible:outline-2 focus-visible:outline-accent"
    >
      {many}
      <Chevron className="size-2.75 shrink-0" />
    </button>
  )
}

// UnitLine is one fix of an unfolded card, a line: what it changes and what it clears
// (unitWords), its name opening its alert on GitHub, the worst of them (unitLinkWords), and,
// for a fix with alerts, "2 alerts ▸", which unfolds the list of each of them under the line
// (UnitAlertsList, read in the list tab from the repository repo); who is fixing it, the
// agent's reason for one its batch gave back (unitReason), a development dependency's dev
// tag, its state (StateTag: To do, Fixing, Done in session, PR #88 open), on how many other
// repositories the same fix is needed (Also in 3, which shows its card by fix), or, for a
// leaked secret, Fix alone…, which opens its own Fix dialog; and how old its oldest alert
// is. A fix someone is on reads quieter. In select mode its box leads it (onSelect), off for
// a fix a batch can't take, saying why.
function UnitLine({
  unit,
  repo,
  tab,
  onAlsoIn,
  onFixAlone,
  checked,
  onSelect,
}: {
  unit: ShownUnit
  repo: string
  tab: SecurityTab
  onAlsoIn: ((key: string) => void) | undefined
  onFixAlone: (() => void) | undefined
  checked: boolean
  onSelect: ((on: boolean) => void) | undefined
}) {
  const words = unitWords(unit)
  const listId = useId()
  const [open, setOpen] = useState(false)
  const alerts = useUnitAlerts(unit, repo, tab)
  const fixing = unitFixing(unit)
  const reason = unitReason(unit)
  const said = [words.name, words.to, words.detail, fixing, reason].filter((p) => p !== '').join(' ')
  const also = unit.alsoIn
  const alsoWords = `Also in ${counted(also, 'repository', 'repositories')}`
  // A narrow list says the count alone, the whole still read out.
  const where = (
    <>
      Also in {formatCount(also)}
      <span className="@max-3xl:sr-only"> {also === 1 ? 'repository' : 'repositories'}</span>
    </>
  )

  return (
    <li
      data-unit={unit.key}
      className={`group/unit -mx-2 grid grid-cols-[minmax(0,1fr)_auto_auto_2.25rem] items-center gap-x-2.5 rounded-md px-2 py-1 text-body hover:bg-raised/60 ${onSelect === undefined ? '' : 'selecting:grid-cols-[1rem_minmax(0,1fr)_auto_auto_2.25rem]'}`}
    >
      {onSelect !== undefined && (
        // Its box shows in select mode alone (the list's data-selecting), so entering it
        // draws no line again.
        <input
          type="checkbox"
          data-select-unit
          aria-label={`Select ${words.name}`}
          title={tickable(unit) ? undefined : untickableWhy(unit)}
          checked={tickable(unit) && checked}
          disabled={!tickable(unit)}
          onChange={(e) => {
            onSelect(e.target.checked)
          }}
          className="checkbox hidden selecting:block"
        />
      )}
      {/* Its words truncate, and its alerts' toggle follows them, outside their clip and
          their fade, so it always shows whole. */}
      <span className="flex min-w-0 items-center gap-1">
        <span title={said} className={`min-w-0 truncate ${asks(unit.state) ? '' : 'opacity-75'}`}>
          {unit.url === '' ? (
            <span className={`font-semibold ${unit.kind === 'secret-scanning' ? 'text-danger' : 'text-text'}`}>
              {words.name}
            </span>
          ) : (
            <button
              type="button"
              data-unit-link
              aria-label={`Open ${words.name} on GitHub`}
              title={`${said}\n${unitLinkWords(unit)}`}
              onClick={() => {
                openExternal(unit.url)
              }}
              className={`max-w-full cursor-pointer truncate rounded-sm align-bottom font-semibold hover:underline focus-visible:outline-2 focus-visible:outline-accent ${unit.kind === 'secret-scanning' ? 'text-danger' : 'text-text hover:text-accent'}`}
            >
              {words.name}
            </button>
          )}
          {words.to !== '' && <span className="text-muted"> {words.to}</span>}
          {words.detail !== '' && <span className="text-muted"> · {words.detail}</span>}
          {fixing !== '' && (
            <span data-fixing className="text-muted">
              {' '}
              · {fixing}
            </span>
          )}
          {reason !== '' && (
            <span data-reason title={`Given back by batch ${unit.releasedBy}`} className="text-muted">
              {' '}
              · {reason}
            </span>
          )}
          {unit.scope === 'development' && (
            <span
              title="Needed only to develop"
              className="ml-1.5 rounded-sm border border-border px-1 text-badge font-semibold text-muted"
            >
              dev
            </span>
          )}
        </span>
        {unit.alertCount > 0 && (
          <UnitAlertsToggle
            count={unit.alertCount}
            name={words.name}
            open={open}
            controls={listId}
            onToggle={() => {
              if (!open) {
                alerts.load()
              }

              setOpen(!open)
            }}
          />
        )}
      </span>
      <StateTag state={unit.state} label={unitStateLabel(unit)} />
      {onFixAlone !== undefined ? (
        <button
          type="button"
          data-fix-alone
          title="Revoke it first, then fix it in a session of its own"
          onClick={onFixAlone}
          className="rounded-sm text-xs font-semibold whitespace-nowrap text-info hover:underline focus-visible:outline-2 focus-visible:outline-accent"
        >
          Fix alone…
        </button>
      ) : also > 0 && onAlsoIn !== undefined ? (
        <button
          type="button"
          data-also={unit.card}
          aria-label={alsoWords}
          title="Show this fix by fix, across repositories"
          onClick={() => {
            onAlsoIn(unit.card)
          }}
          className="inline-flex items-center gap-0.75 rounded-sm text-xs whitespace-nowrap text-info hover:underline focus-visible:outline-2 focus-visible:outline-accent"
        >
          {where}
          <ExternalIcon className="size-2.75 shrink-0" />
        </button>
      ) : (
        <span className="text-xs whitespace-nowrap text-muted">{also > 0 && where}</span>
      )}
      <span className="text-right text-xs text-muted tabular-nums">
        {unit.oldestAt !== '' && <RelativeTime iso={unit.oldestAt} show={formatAge} />}
      </span>
      {open && (
        <div id={listId} data-unit-alert-list className="col-span-full mt-0.5 mb-1 ml-1 border-l border-border pl-2">
          <UnitAlertsList read={alerts.read} name={words.name} url={unit.url} />
        </div>
      )}
    </li>
  )
}

// RepoUnits are an unfolded card's fixes, grouped as Go grouped and ordered them
// (groupsOf): Dependabot's by ecosystem and manifest, code scanning's by tool, the leaked
// secrets last, each group under a heading in the prompt library's style (small capitals
// over a line in the border color, a step brighter than the lines' details) that names it
// and counts its fixes and alerts. Each group shows its first three fixes, then how many
// more it holds, until Show all shows every one. A leaked secret's line offers Fix alone…
// (onFixSecret, by its card's key). In select mode each line leads with its box, ticked as
// selected says (onSelect).
function RepoUnits({
  card,
  tab,
  all,
  onShowAll,
  onAlsoIn,
  onFixSecret,
  selected,
  onSelect,
}: {
  card: ShownRepoCard
  tab: SecurityTab
  all: boolean
  onShowAll: () => void
  onAlsoIn: ((key: string) => void) | undefined
  onFixSecret: ((key: string) => void) | undefined
  selected: ReadonlySet<string>
  onSelect: ((unit: string, on: boolean) => void) | undefined
}) {
  const groups = groupsOf(card.units)
  const hidden = all ? 0 : groups.reduce((n, g) => n + Math.max(0, g.units.length - unitsShown), 0)
  const repo = `${card.owner}/${card.name}`

  return (
    // Over the card's stretched toggle, so its lines take their own clicks.
    <div data-units className="relative z-10 col-[3/-1] row-start-2 mt-1.5 flex flex-col">
      {groups.map((g) => {
        const heading = groupHeading(g)
        const shown = all ? g.units : g.units.slice(0, unitsShown)
        const more = g.units.length - shown.length
        const kind = g.units[0]?.kind ?? 'dependabot'

        return (
          <section key={g.key} data-group={g.key} aria-label={heading} className="mt-2.5 first:mt-1">
            <h4 className="mb-1 flex items-center gap-1.5 border-b border-border pb-1.5 text-caption font-semibold tracking-wide whitespace-nowrap text-text/80 uppercase">
              {groupIcons[kind]}
              <span className="min-w-0 truncate">{heading}</span>
              <span className="ml-auto shrink-0 font-medium tracking-normal text-muted normal-case tabular-nums @max-xl:hidden">
                {groupCount(g)}
              </span>
            </h4>
            <ul aria-label={heading}>
              {shown.map((u) => (
                <UnitLine
                  key={u.key}
                  unit={u}
                  repo={repo}
                  tab={tab}
                  checked={selected.has(u.key)}
                  onSelect={
                    onSelect === undefined
                      ? undefined
                      : (on) => {
                          onSelect(u.key, on)
                        }
                  }
                  onAlsoIn={onAlsoIn}
                  onFixAlone={
                    u.kind === 'secret-scanning' && onFixSecret !== undefined
                      ? () => {
                          onFixSecret(u.card)
                        }
                      : undefined
                  }
                />
              ))}
            </ul>
            {more > 0 && (
              <p className="pt-0.5 text-xs text-muted">and {counted(more, 'more fix', 'more fixes')} here</p>
            )}
          </section>
        )
      })}
      {hidden > 0 && (
        <button
          type="button"
          data-show-all
          onClick={onShowAll}
          className={`${inkLinkClass} mt-2 self-start rounded-sm text-xs font-semibold focus-visible:outline-2 focus-visible:outline-accent`}
        >
          Show all {formatCount(card.units.length)}
        </button>
      )}
    </div>
  )
}

// GivenBack are the fixes a batch the card follows gave back, to do again, each on its line
// with the agent's reason, under the card while its fixes are folded, so none goes back
// silently.
function GivenBack({
  units,
  repo,
  onAlsoIn,
}: {
  units: readonly ShownUnit[]
  repo: string
  onAlsoIn: ((key: string) => void) | undefined
}) {
  return (
    <div data-given-back className="relative z-10 col-[3/-1] row-start-2 mt-1.5 has-[[aria-expanded=true]]:z-30">
      <ul aria-label="Given back to do">
        {units.map((u) => (
          <UnitLine
            key={u.key}
            unit={u}
            repo={repo}
            // A batch the card follows is in the Open list alone.
            tab="open"
            onAlsoIn={onAlsoIn}
            onFixAlone={undefined}
            checked={false}
            onSelect={undefined}
          />
        ))}
      </ul>
    </div>
  )
}

// menuIconClass is a menu item's icon, as the inbox card's menu draws it.
const menuIconClass = 'size-3.5 shrink-0 text-muted'

// repoRefreshTitle says what a repository's card's Refresh reads, and what it leaves alone.
const repoRefreshTitle =
  'Read its alerts from GitHub again, on this repository alone, without checking every repository'

// repoAlertActions are a repository's card's own actions, gathered under Alert actions as a
// card by fix's are, each about every alert on it, those GitHub raises there later too
// (repoSetAside): in the Open list, Refresh from GitHub (refreshItems, where the tab can
// read it again), its pin or mute (the inbox's, repoRuleItems, where the tab can change the
// rules), then Snooze all (the inbox's lengths) and Dismiss all; in the Snoozed and
// Dismissed lists, Unsnooze or Restore where its own triage put it there, then its pin or
// mute, then Refresh from GitHub, as a card by fix's.
function repoAlertActions(
  card: ShownRepoCard,
  tab: SecurityTab,
  actions: SecurityActions,
  refresh: CardRefresh | null,
): MenuItem[] {
  const name = `${card.owner}/${card.name}`
  const set = repoSetAside(card.repoKey, name, card, actions)
  const rules = actions.rules
  const repository: MenuItem[] =
    rules === undefined
      ? []
      : [
          {
            label: 'Pin or mute repository',
            icon: <MuteIcon className={menuIconClass} />,
            items: () => repoRuleItems(name, rules),
          },
        ]

  if (tab !== 'open') {
    const back = set.back
    const others = [
      ...(back === null
        ? []
        : [
            {
              label: back.label,
              icon: <ResetIcon className={menuIconClass} />,
              title: back.title,
              onSelect: back.restore,
            },
          ]),
      ...repository,
    ]

    return [...others, ...refreshItems(refresh, others.length > 0)]
  }

  return [
    ...refreshItems(refresh, false),
    ...repository,
    {
      label: 'Snooze all',
      icon: <ClockIcon className={menuIconClass} />,
      title: `Snooze ${set.every}, now and later`,
      divided: repository.length > 0 || refresh !== null,
      items: () => snoozeMenu(set.snooze),
    },
    {
      label: 'Dismiss all',
      icon: <ArchiveIcon className={menuIconClass} />,
      title: set.dismissTitle,
      onSelect: set.dismiss,
    },
  ]
}

// repoCardMenu is a repository's card's ⋯, a card by fix's menu (cardMenu) for what a
// repository's card does: open its page on GitHub (RepoCard.url: its one alert, its alerts'
// list, or its Security page) or copy its link; then its own actions, gathered under Alert
// actions (repoAlertActions), while it has any.
function repoCardMenu(
  card: ShownRepoCard,
  tab: SecurityTab,
  actions: SecurityActions,
  refresh: CardRefresh | null,
): MenuItem[] {
  const own = repoAlertActions(card, tab, actions, refresh)
  const what =
    tab === 'open'
      ? 'Snooze or dismiss every alert on it, or pin or mute it'
      : 'Bring every alert on it back, or pin or mute it'

  return [
    {
      label: 'Open on GitHub',
      icon: <ExternalIcon className={menuIconClass} />,
      disabled: card.url === '',
      onSelect: () => {
        openExternal(card.url)
      },
    },
    {
      label: 'Copy link',
      icon: <LinkIcon className={menuIconClass} />,
      disabled: card.url === '',
      onSelect: () => {
        actions.onCopyLink(card.url)
      },
    },
    ...(own.length === 0
      ? []
      : [
          {
            label: 'Alert actions',
            icon: <ShieldAlertIcon className={menuIconClass} />,
            title: `${refresh === null ? what : `${what}, or refresh it`}. These stay on this Mac.`,
            divided: true,
            items: () => own,
          },
        ]),
  ]
}

export interface RepoCardViewProps {
  card: ShownRepoCard
  tab: SecurityTab
  actions: SecurityActions
  // highlighted marks the card a click elsewhere asked for.
  highlighted?: boolean
  // heading is the section's heading the card shows under in the Org order, its owner,
  // which its title doesn't say again.
  heading?: string
  // batch is the batch the card follows (batchOf: the newest that took any of its fixes
  // on), as far as it has got, shared across reads; null for none.
  batch?: SecurityBatch | null
  // sessions are the window's agent sessions the card names, by ID (repoSessionsById),
  // where its live pill finds the batch's: none without it.
  sessions?: SessionsById
  // whole is the card as Go sent it, before the filter narrowed it (card), which the batch it
  // follows is read from, since following is about the session, not the filter: card itself
  // without it.
  whole?: SecurityRepoCard
  // selected are the keys of its fixes ticked in select mode, noUnits (one object) while
  // none is, so a card keeps its props while others are ticked.
  selected?: ReadonlySet<string>
}

// RepoCardView is one repository's card in the repository lens, an inbox card in its
// anatomy and its parts (cardRowClass): the edge in the color of whose move it is (the
// user's while a fix is to do, an agent's in blue, someone else's while it waits on a pull
// request or GitHub); the repository's initials where an inbox card shows its author; its
// name, a button that unfolds its fixes (⌘-click opens its page on GitHub, RepoCard.url),
// the pin of a pinned one, and, while it is lit, the ↗ that opens its page; its second
// line, the story (repoStory: "24 fixes to do") and the byline (repoLine: "112 alerts ·
// worst critical", and its oldest alert's age), its alerts by kind (KindCounts), and chips
// only when something is unusual (RepoChips); its state column, the severity bar with its
// counts, under the quiet controls while it is lit or refreshing: in every list its Refresh
// (the inbox card's ↻, which reads every kind of alert again on this repository alone), in
// the Open list those that set the whole repository aside (RepoTriage), and in every list its
// ⋯ (repoCardMenu: Open on GitHub, Copy link, and Alert actions); and its action column, the human's move (PrimaryMove: Show, Open #88, or
// Unsnooze and Restore) and the agent's (FixSplit: ✦ Fix 23 in one session… and its ▾, or ✦
// Fix the next 10 in one session… once the last pass merged).
//
// In the Open list it is the session's card while it follows a batch (followOf), until
// GitHub closes what the batch fixed: its edge, story, and byline say where the batch stands
// ("Claude working · 3 of 7", "Claude needs your approval", "PR #215 open" with "7 of 7
// ticked", "5 fixed · 2 couldn’t", "Merged #215 · waiting for GitHub" and which service
// closes what when); its agent slot is the batch's session as the inbox's live pill with its
// ticks (BatchSlot); and the fixes it gave back show under it with the agent's reasons
// (GivenBack).
//
// In the Open list, select mode (the list's data-selecting) shows a box in its mark's place,
// which ticks every fix its ✦ Fix… would (cardBox; a shift-click every card drawn since the
// last box clicked), partly ticked while some of them are, and a box on each fix's line
// once unfolded; neither is drawn again by entering it, only by what is ticked on this card
// (selected).
//
// It is memo's, as a card by fix is (SecurityCardView), its props the same while its data
// is: its card (shared across reads, securityShare.ts), the tab's actions, its batch (shared
// too), its sessions (repoSessionsById), and its fixes ticked.
export const RepoCardView = memo(function RepoCardView({
  card,
  tab,
  actions,
  highlighted = false,
  heading = '',
  batch = null,
  sessions: known = noSessionsById,
  whole,
  selected = noUnits,
}: RepoCardViewProps) {
  const [open, setOpen] = useState(false)
  // all is Show all: every fix of each group, not its first three.
  const [all, setAll] = useState(false)
  const [slotError, setSlotError] = useState('')
  // The batch's session as the window's list has it, else as Go named it, which words the
  // card's story: whose session, and whether it waits for an approval or an answer.
  const batchSession = batch?.session ?? null
  const listed = batchSession === null ? null : (known.get(batchSession.id) ?? null)
  // Following is about the session, not the filter: it reads the whole card, whatever fixes
  // the filter leaves shown.
  const follow =
    tab === 'open'
      ? followOf(
          whole ?? card,
          batch,
          batchSession === null ? '' : agentName(actions.agents, batchSession.agent),
          listed,
        )
      : null
  // given are the fixes the batch gave back that the filter shows.
  const given = follow === null ? [] : card.units.filter((u) => u.releasedBy === follow.batch.task)
  const edge: Edge = follow?.edge ?? card.edge
  const story = follow?.story ?? repoStory(card, tab)
  const next = tab === 'open' && card.next !== null ? card.next : null
  const line = [follow?.line ?? repoLine(card, tab), next === null ? '' : nextWords(next)]
    .filter((p) => p !== '')
    .join(' · ')
  // since is when the batch at work started, which its byline says in place of the oldest
  // alert's age.
  const since = follow !== null && ['working', 'needs-you'].includes(follow.batch.stage) ? follow.batch.launchedAt : ''
  const name = `${card.owner}/${card.name}`
  // refresh reads the repository's alerts again from GitHub, every kind on it alone, which its
  // Refresh button and its menu share, so a second click sends no second read.
  const refresh = useCardRefresh(actions.onRefresh, card.key, name, repoRefreshTitle)
  const busy = refresh?.busy === true
  const aside = { snoozedUntil: card.snoozedUntil, dismissedAt: card.dismissedAt, setAsideBy: 0 }
  const asideKnown = tab === 'snoozed' ? card.snoozedUntil !== '' : card.dismissedAt !== ''
  const toggle = () => {
    setOpen(!open)
  }
  // alsoIn shows a fix's card by fix, looked for first in the list this card is in.
  const alsoIn = actions.onAlsoIn
  // fixSecret opens a leaked secret's own Fix dialog, in the Open list.
  const fixSecret = actions.onFixSecret
  const onAlsoIn =
    alsoIn === undefined
      ? undefined
      : (key: string) => {
          alsoIn(key, tab)
        }
  // offer is the agent slot while no session of a batch shows: ✦ Fix N in one session…, or
  // the next pass once Go offers it (FixSplit); offers reports it shows, the tab handing a
  // fix and something to fix.
  const onFix = actions.onFixRepo
  const offer = <FixSplit card={card} onFix={onFix} />
  const offers =
    onFix !== undefined && (next === null ? scopeUnits(card.units, 'all').length > 0 : next.units.length > 0)
  let agent: ReactNode = null

  if (follow !== null) {
    agent = (
      <BatchSlot
        batch={follow.batch}
        // The pill is the batch's own session, never another fix's on the repository.
        sessions={batchSession === null ? [] : sessionsFor([batchSession], known)}
        actions={actions}
        // With no session to show, the slot offers what the card offers, else its ticks.
        fallback={offers ? offer : <BatchTicks batch={follow.batch} joined={false} />}
        onError={setSlotError}
      />
    )
  } else if (tab === 'open') {
    agent = offer
  }

  // selectCard and selectUnit tick the card and its fixes in select mode, in the Open list.
  const selectCard = tab === 'open' ? actions.onSelectCard : undefined
  const selectUnit = tab === 'open' ? actions.onSelectUnit : undefined
  const box = cardBox(card.units, selected)
  // boxRef is the card's box, which shows partly ticked from what is ticked after every
  // render: a click clears the browser's own indeterminate whatever the ticks say.
  const boxRef = useRef<HTMLInputElement>(null)

  useLayoutEffect(() => {
    if (boxRef.current !== null) {
      boxRef.current.indeterminate = box.mixed
    }
  })

  return (
    <li
      data-card={card.key}
      data-fixes={card.units.length}
      data-highlighted={highlighted || undefined}
      aria-label={name}
      className={`${cardRowClass} scroll-mt-12`}
    >
      <span
        aria-hidden="true"
        data-edge={edge}
        className={`col-start-1 row-span-2 row-start-1 -my-0.5 self-stretch rounded-r-[0.1875rem] ${edgeBar[edge]}`}
      />
      <span
        aria-hidden="true"
        data-mark
        className={`col-start-2 row-start-1 grid size-7 place-items-center rounded-lg bg-raised text-caption font-semibold text-text ${selectCard === undefined ? '' : 'selecting:hidden'}`}
      >
        {initials(card.name)}
      </span>
      {selectCard !== undefined && (
        // The card's box, in its mark's place in select mode alone.
        <span className="relative z-10 col-start-2 row-start-1 hidden size-7 place-items-center selecting:grid">
          <input
            type="checkbox"
            data-select-card
            aria-label={`Select ${name}`}
            title={box.disabled ? 'Nothing here a batch can take' : `Tick every fix to do on ${name}`}
            checked={box.checked}
            disabled={box.disabled}
            ref={boxRef}
            onChange={(e) => {
              // What a click does comes from what is ticked, never the box the browser
              // toggled: a partly ticked box unticks the card, then ticks it all. The box
              // shows what is ticked until the ticks change, the browser having cleared it.
              e.currentTarget.indeterminate = box.mixed
              selectCard(card, clickTicks(box), e.nativeEvent instanceof MouseEvent && e.nativeEvent.shiftKey)
            }}
            className="checkbox"
          />
        </span>
      )}
      <div className="col-start-3 row-start-1 min-w-0">
        <div className="flex min-w-0 items-center gap-1.5">
          <h3 className="flex max-w-full min-w-0 items-baseline">
            <button
              type="button"
              data-card-title
              aria-expanded={open}
              title={`${name}\n${open ? 'Fold its fixes' : 'Show its fixes'}${card.url === '' ? '' : '; ⌘-click opens GitHub'}`}
              onClick={(e) => {
                if (e.metaKey && card.url !== '') {
                  openExternal(card.url)
                } else {
                  toggle()
                }
              }}
              className={`${inkLinkClass} relative z-10 max-w-full min-w-[8ch] cursor-pointer truncate rounded-sm text-left text-sm focus-visible:outline-2 focus-visible:outline-accent`}
            >
              {heading !== card.owner && <span className="font-medium text-muted">{card.owner}/</span>}
              <span className="font-semibold">{card.name}</span>
            </button>
          </h3>
          {card.pinned && (
            <span title="Pinned" className="relative z-10 inline-flex shrink-0 text-accent">
              <PinIcon className="size-3" />
              <span className="sr-only">Pinned</span>
            </span>
          )}
          {card.url !== '' && (
            // The ↗ a card by fix shows by its title, while the card is lit.
            <button
              type="button"
              aria-label="Open on GitHub"
              title="Open on GitHub"
              onClick={() => {
                openExternal(card.url)
              }}
              className="relative z-10 shrink-0 rounded-sm text-muted/70 opacity-0 transition-opacity group-hover:opacity-100 hover:text-accent focus-visible:opacity-100"
            >
              <ExternalIcon className="size-3" />
            </button>
          )}
          {/* The stretched toggle, as an inbox card's: a click on the card's empty space
              unfolds its fixes, as its name does. */}
          <button
            type="button"
            tabIndex={-1}
            aria-label={open ? 'Hide its fixes' : 'Show its fixes'}
            aria-expanded={open}
            onClick={toggle}
            className="absolute inset-0 z-0"
          />
        </div>
        <div className="mt-1 flex min-w-0 items-center gap-2 overflow-hidden text-xs whitespace-nowrap text-muted has-[:focus-visible]:overflow-visible">
          {story.triage ? (
            <CardStory
              story={
                asideKnown ? story : { ...story, triage: false, text: tab === 'snoozed' ? 'Snoozed' : 'Dismissed' }
              }
              edge={edge}
            >
              <TriageTag item={aside} tab={tab === 'snoozed' ? 'snoozed' : 'dismissed'} withName="" />
            </CardStory>
          ) : (
            <CardStory story={story} edge={edge} />
          )}
          <span data-line title={line} className="relative z-10 min-w-0 truncate">
            <span aria-hidden="true" className="mr-2 opacity-60">
              ·
            </span>
            {line}
            {since !== '' ? (
              <>
                {' · started '}
                <RelativeTime iso={since} show={formatAgo} />
              </>
            ) : (
              card.oldestAt !== '' && (
                <>
                  {' · oldest '}
                  <RelativeTime iso={card.oldestAt} show={formatAge} />
                </>
              )
            )}
          </span>
          <KindCounts card={card} />
          <RepoChips card={card} cloneWhere={actions.cloneWhere} />
        </div>
      </div>
      <div
        data-state-column
        className={`relative z-10 col-start-4 row-start-1 flex flex-col items-end justify-center transition-opacity @max-xl:hidden card-lit:opacity-0 ${busy ? 'opacity-0' : ''}`}
      >
        <SeverityBar counts={card.counts} />
      </div>
      {/* The inbox card's quiet controls over the state column while the card is lit, and
          while it refreshes: in every list its Refresh, the repository's alerts read again
          on it alone, spinning while it reads; in the Open list the whole repository's
          triage, every alert on it, those GitHub raises later too; in every list its menu
          (repoCardMenu). */}
      <div
        data-triage
        className={`${hoverClass(busy ? 'refresh' : null)} absolute inset-y-0 right-0 z-20 col-[4/5] row-[1/2] w-max rounded-lg wash-raised p-0.5 @max-xl:col-[3/4]`}
      >
        {refresh !== null && <RefreshButton refresh={refresh} />}
        {tab === 'open' && <RepoTriage repoKey={card.repoKey} repo={name} tab={tab} aside={card} actions={actions} />}
        <MenuButton
          label="More actions"
          title="More actions"
          items={() => repoCardMenu(card, tab, actions, refresh)}
          className={`${ghostButtonClass} px-1`}
        >
          <MoreIcon className="size-4" />
        </MenuButton>
      </div>
      <ActionColumn
        className="col-[-2/-1] row-start-1"
        primary={
          <PrimaryMove
            card={card}
            tab={tab}
            edge={edge}
            follow={follow}
            canFocus={listed?.canFocus ?? batchSession?.canFocus ?? false}
            open={open}
            onToggle={toggle}
            onError={setSlotError}
            actions={actions}
          />
        }
        agent={agent}
      />
      {open ? (
        <RepoUnits
          card={card}
          tab={tab}
          all={all}
          onShowAll={() => {
            setAll(true)
          }}
          onAlsoIn={onAlsoIn}
          onFixSecret={
            fixSecret === undefined || tab !== 'open'
              ? undefined
              : (key) => {
                  fixSecret(key, name)
                }
          }
          selected={selected}
          onSelect={
            selectUnit === undefined
              ? undefined
              : (unit, on) => {
                  selectUnit(card.key, unit, on)
                }
          }
        />
      ) : (
        given.length > 0 && <GivenBack units={given} repo={name} onAlsoIn={onAlsoIn} />
      )}
      <ErrorText error={slotError} className="relative z-10 col-[3/-1] mt-1.5" />
    </li>
  )
})

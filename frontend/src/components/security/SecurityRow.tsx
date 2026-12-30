import { createContext, memo, use, useId, useState, type ReactNode } from 'react'

import { counted } from '../../lib/format'
import {
  alertWhere,
  bareVersion,
  blastLine,
  blastSentence,
  contextLine,
  noAlertTitle,
  pullLine,
  pullsOf,
  repoName,
  repoTriageName,
  rowAdminOnlyLine,
  rowBand,
  samePull,
  secretFlags,
  secretSteps,
  severityLabels,
  stateLabelOf,
} from '../../lib/security'
import { advisoryOf, type SecurityTab } from '../../lib/securityTab'
import { useRowToggle } from '../../lib/rowToggle'
import { givenBackReason, rowFollow } from '../../lib/securityFollow'
import type { RepoFixScope, ShownRepoCard } from '../../lib/securityRepo'
import { rowSessions, type SessionsById } from '../../lib/securitySessions'
import { formatAge, formatAgo, formatFull } from '../../lib/time'
import {
  openExternal,
  type AgentInfo,
  type SecurityAlert,
  type SecurityBlast,
  type SecurityCard,
  type SecurityContext,
  type SecurityPull,
  type SecurityRepoCard,
  type SecurityRow,
  type SecurityTarget,
} from '../../platform'
import { ActionColumn } from '../card/CardActions'
import { FilterText, tagClass } from '../card/CardParts'
import type { RepoRuleActions } from '../ItemMenu'
import {
  ErrorText,
  ghostButtonClass,
  linkClass,
  quietButtonClass,
  smallButtonClass,
  smallIconButtonClass,
} from '../controls'
import {
  AlertIcon,
  ArchiveIcon,
  ChevronRightIcon,
  ClockIcon,
  ExternalIcon,
  EyeIcon,
  PinIcon,
  ResetIcon,
  SparkIcon,
} from '../icons'
import { rowVerbClass } from '../LaunchControls'
import { MenuButton } from '../Menu'
import { RelativeTime } from '../RelativeTime'
import { SessionTag } from '../SessionTag'
import { Spinner } from '../Spinner'
import { BringBackButton, DismissButton, SnoozeSplit, snoozeMenu, type SnoozeChoice } from '../TriageControls'
import {
  columnHeadingClass,
  columnNoneClass,
  drawerBoxClass,
  drawerColumnClass,
  drawerColumnsClass,
  drawerFooterClass,
} from '../worktrees/layout'
import { CopyButton } from '../worktrees/CopyButton'
import { SafetyBand } from '../worktrees/SafetyBand'
import { SeverityChip, StateTag, ValidityChip } from './parts'

// SecurityActions are what a card and its rows do: the user's triage (snooze, dismiss,
// bring back), of a card, of alerts, or of a whole repository, each confirmed by the tab's
// toast with an Undo; opening a related pull request; cloning a pinned repository with no
// clone; and the Fix dialog, whose button doesn't show while onFix is undefined. While
// samples stand in for the user's alerts, nothing acts on their repositories: no Clone it
// and no Fix checks (FixChecksContext), and the Fix dialog shows what a fix offers and
// launches nothing.
//
// The tab hands every card one SecurityActions, made again only when what rarely changes
// does (the agents, the snooze length, the clone root, samples, the prompts a Fix… is
// named for, and the pinned and muted repositories), so a card renders again for its own
// changes alone; its functions are made once and act on what the tab holds when they run.
// What changes often reaches the cards apart: each card's sessions as its own prop
// (cardSessionsById), and Fix checks through FixChecksContext.
export interface SecurityActions {
  agents: readonly AgentInfo[]
  snoozeDays: number
  // onSnoozeSettings opens the snooze settings, from a snooze's menu, as an inbox card's
  // does.
  onSnoozeSettings: () => void
  // onCopyLink puts a card's page on GitHub on the clipboard, and says so in the toast.
  onCopyLink: (url: string) => void
  // onFilterBy adds a filter to the tab's query, or takes it away: a row's repository
  // offers it when clicked, as an inbox card's does. Without it the repository is text.
  onFilterBy?: ((key: string, value: string) => void) | undefined
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // samples reports sample alerts, whose repositories are samples (View.samples).
  samples: boolean
  onSnooze: (targets: SecurityTarget[], name: string, days: number) => void
  onDismiss: (targets: SecurityTarget[], name: string) => void
  // onRestore brings back what is set aside; snoozed says it was snoozed, which its toast
  // says it unsnoozed.
  onRestore: (targets: SecurityTarget[], name: string, snoozed?: boolean) => void
  // repoAlerts counts the alerts the Open list holds on a repository, by its key (a row's
  // repoKey), which a whole repository's Snooze and Dismiss name in their toast; without
  // it they name the repository alone.
  repoAlerts?: ((key: string) => number) | undefined
  // onRefresh reads one card's alerts from GitHub again, by its key, a card by fix's on its
  // repositories alone or a repository's (repo:<owner>/<name>) on that repository alone, and
  // settles once the tab shows what it read, saying why it couldn't itself, naming the card
  // name, so it never rejects. Without it, a card offers no refresh, as How to read's sample
  // doesn't.
  onRefresh?: ((key: string, name: string) => Promise<void>) | undefined
  // onOpenPull opens a related pull request: in the review sheet while the inbox holds
  // it, on GitHub otherwise.
  onOpenPull: (pull: SecurityPull) => void
  // onClone clones a repository, by owner/name, into the clone root, and resolves to why
  // it couldn't, '' once it did.
  onClone: (repo: string) => Promise<string>
  // onFix opens the Fix dialog for a card, the repository named ticked first, on the
  // prompt chosen from the card's ▾ (its kind's default when none is).
  onFix?: ((card: SecurityCard, repo: string, promptId?: number) => void) | undefined
  // onFixRepo opens the Fix dialog of a repository's card (RepoFixDialog), one session for
  // its fixes in scope, the one its ▾ chose ('all' from the button). The card offers no fix
  // without it.
  onFixRepo?: ((card: SecurityRepoCard, scope: RepoFixScope) => void) | undefined
  // onFixSecret opens a leaked secret's own Fix dialog, by its card's key, on its
  // repository (owner/name): a secret is revoked first and fixed alone, never with others.
  // Without it, a repository's secret offers no Fix alone….
  onFixSecret?: ((key: string, repo: string) => void) | undefined
  // onAlsoIn shows the card by fix a repository's fix is on (UnitSummary.card), in the fix
  // lens, as a card asked for elsewhere shows; without it, Also in is text.
  // The list it is asked from (tab) is where the card is looked for first, as Go counts Also
  // in within the same list.
  onAlsoIn?: ((key: string, tab: SecurityTab) => void) | undefined
  // fixName is the nickname of the prompt a card's Fix… opens the dialog on (fixName), which
  // the card's ✦ launch says; without it, or while it is '' (the library still loading, or a
  // kind no prompt covers), the launch says Fix….
  fixName?: ((card: SecurityCard) => string) | undefined
  // rules are what a card's menu pins and mutes its repositories with (Pin or mute
  // repository, the inbox's); without them it offers none.
  rules?: RepoRuleActions | undefined
  // onSelectCard ticks a repository's card in select mode, or unticks it: every fix its box
  // ticks (on), or every fix of it; with range, every card drawn from the last box clicked
  // to this one. onSelectUnit ticks or unticks one fix, by its card's key and its own.
  // Without them, a repository's card offers no box.
  onSelectCard?: ((card: ShownRepoCard, on: boolean, range: boolean) => void) | undefined
  onSelectUnit?: ((card: string, unit: string, on: boolean) => void) | undefined
}

// FixChecks is the inbox's Fix checks launch for a Dependabot pull request whose checks
// fail, null when the inbox doesn't hold it.
export type FixChecks = (pull: SecurityPull) => ReactNode

// FixChecksContext is Fix checks as the tab offers it on rows whose Dependabot pull request
// fails its checks (RowMoves), or undefined for none, as for samples: a context, since it
// changes with every change of the inbox and the sessions, which only those rows read.
export const FixChecksContext = createContext<FixChecks | undefined>(undefined)

// failingPull is the row's Dependabot pull request whose checks fail, which the inbox
// holds, for Fix checks on it; null for none.
export function failingPull(row: SecurityRow): SecurityPull | null {
  for (const ctx of [row.context, ...row.lines]) {
    const pull = ctx.pull

    if (ctx.state === 'dependabot-open' && pull !== null && pull.checksFailing && pull.itemId > 0) {
      return pull
    }
  }

  return null
}

// CloneIt clones a pinned repository with no clone into the clone root, on the user's
// click alone, saying why when it can't; the sweep notices the new clone at once.
function CloneIt({ repo, actions }: { repo: string; actions: SecurityActions }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <button
        type="button"
        disabled={busy}
        title={`Clone ${repo} into ${actions.cloneWhere}`}
        onClick={() => {
          setBusy(true)
          setError('')
          void actions.onClone(repo).then((why) => {
            setBusy(false)
            setError(why)
          })
        }}
        className={smallButtonClass}
      >
        {busy && <Spinner className="size-3" />}
        {busy ? 'Cloning…' : 'Clone it'}
      </button>
      <ErrorText error={error} />
    </span>
  )
}

// PullLink opens a row's related pull request: in the review sheet while the inbox holds
// it, on GitHub otherwise.
function PullLink({ pull, actions, children }: { pull: SecurityPull; actions: SecurityActions; children: string }) {
  return (
    <button
      type="button"
      title={pull.itemId > 0 ? 'Open it in the review sheet' : 'Open it on GitHub'}
      onClick={() => {
        actions.onOpenPull(pull)
      }}
      className={linkClass}
    >
      {children}
    </button>
  )
}

// CardMove is what a card of one row's next move already does for its row, which the row's
// drawer doesn't offer again: the related pull request it opens, and whether it is Resolve
// on GitHub.
export interface CardMove {
  pull: SecurityPull | null
  resolve: boolean
}

// ContextItem is one thing happening about a row's alerts, in its drawer: the context's
// sentence and what follows it, and its pull request's link where the drawer links it
// (linked: once a drawer, never one its card's next move opens). A session's tag is the
// row's, or its card's, never said again here.
function ContextItem({
  ctx,
  card,
  stillWaiting,
  clone,
  linked,
  actions,
}: {
  ctx: SecurityContext
  card: SecurityCard
  stillWaiting: boolean
  // clone reports a row the clones alone raise, with no alert for GitHub to close.
  clone: boolean
  linked: boolean
  actions: SecurityActions
}) {
  const line = contextLine(ctx, card.kind, stillWaiting, clone)

  return (
    <li className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <StateTag state={ctx.state} />
      <span className="text-text">{line.text}</span>
      {line.detail !== '' && (
        <span className={stillWaiting && ctx.state === 'waiting' ? 'text-warning' : 'text-muted'}>{line.detail}</span>
      )}
      {ctx.pull !== null && linked && (
        <PullLink pull={ctx.pull} actions={actions}>
          {ctx.pull.itemId > 0 ? 'Review' : 'Open on GitHub'}
        </PullLink>
      )}
    </li>
  )
}

// snoozeOf is the snooze of targets, named name in its toast, as an inbox card's snooze is
// (SnoozeSplit, snoozeMenu): the Snooze button's own length, the other lengths, and the
// snooze settings.
export function snoozeOf(targets: SecurityTarget[], name: string, actions: SecurityActions): SnoozeChoice {
  return {
    snoozeDays: actions.snoozeDays,
    onSnooze: (days) => {
      actions.onSnooze(targets, name, days)
    },
    onChangeDefault: actions.onSnoozeSettings,
  }
}

// dismissTitle is Dismiss's tooltip on the Security tab, whose dismissal stays on this Mac
// as an inbox card's does, with what that means for an alert.
export const dismissTitle = 'Dismiss: hide it until you restore it. GitHub never hears, so the alert stays open there'

// RepoAside is where a repository's own triage put what shows: when its snooze ends, or
// when it was dismissed whole, '' for neither (a row's or a Repo-order section's).
export interface RepoAside {
  snoozedUntil: string
  dismissedAt: string
}

export interface RepoTriageProps {
  // repoKey names the repository for its triage (a row's repoKey, a section's repo), and
  // repo is its owner/name as the tab shows it.
  repoKey: string
  repo: string
  tab: SecurityTab
  // aside is the repository's own triage where it put what shows, which a set-aside list
  // brings back.
  aside: RepoAside
  actions: SecurityActions
  // labelled draws the controls with their words, as a row's drawer does; without it,
  // the icon buttons a Repo-order section's heading shows.
  labelled?: boolean
}

// RepoSetAside is what sets a whole repository aside, or brings it back, as RepoTriage and a
// repository's card's menu offer it: every alert on it (every), those GitHub raises there
// later too; its Snooze, the inbox's lengths, and its Dismiss, with Dismiss's tooltip
// (dismissTitle), each naming in its toast the repository and its alerts counted as the
// click finds them in Open, which a heading or a drawer drawn before the last read may not
// show; and, where its own triage put it (aside), Unsnooze or Restore, null elsewhere.
export interface RepoSetAside {
  every: string
  snooze: SnoozeChoice
  dismissTitle: string
  dismiss: () => void
  back: { label: 'Unsnooze' | 'Restore'; title: string; restore: () => void } | null
}

// repoSetAside is the repository keyed repoKey's RepoSetAside, repo its owner/name as the
// tab shows it.
export function repoSetAside(repoKey: string, repo: string, aside: RepoAside, actions: SecurityActions): RepoSetAside {
  const targets: SecurityTarget[] = [{ of: 'repo', key: repoKey }]
  const every = `every alert on ${repo}`
  const named = () => repoTriageName(repo, actions.repoAlerts?.(repoKey) ?? 0)
  const snoozed = aside.snoozedUntil !== ''

  return {
    every,
    snooze: {
      snoozeDays: actions.snoozeDays,
      onSnooze: (days) => {
        actions.onSnooze(targets, named(), days)
      },
      onChangeDefault: actions.onSnoozeSettings,
    },
    dismissTitle: `Dismiss ${every}, now and later. GitHub never hears, so they stay open there`,
    dismiss: () => {
      actions.onDismiss(targets, named())
    },
    back:
      !snoozed && aside.dismissedAt === ''
        ? null
        : {
            label: snoozed ? 'Unsnooze' : 'Restore',
            title: snoozed ? `End the snooze of ${every} and put them back in Open now` : `Put ${every} back in Open`,
            restore: () => {
              actions.onRestore(targets, repo, snoozed)
            },
          },
  }
}

// RepoTriage sets a whole repository aside, every alert on it, those GitHub raises there
// later too, or brings it back (repoSetAside): in the Open list, Snooze (the inbox's
// lengths) and Dismiss; in the Snoozed and Dismissed lists, Unsnooze or Restore where the
// repository's own triage put it there, and nothing elsewhere. Like the rest of the tab's
// triage it stays on this Mac, and its toast offers Undo.
export function RepoTriage({ repoKey, repo, tab, aside, actions, labelled = false }: RepoTriageProps) {
  const { every, snooze, dismissTitle: dismissAll, dismiss, back } = repoSetAside(repoKey, repo, aside, actions)

  if (tab !== 'open') {
    if (back === null) {
      return null
    }

    return labelled ? (
      <button type="button" title={back.title} onClick={back.restore} className={quietButtonClass}>
        <ResetIcon className="size-3.5" />
        {back.label} {repo}
      </button>
    ) : (
      <BringBackButton label={back.label} name={`${back.label} ${every}`} title={back.title} onClick={back.restore} />
    )
  }

  if (labelled) {
    return (
      <>
        <MenuButton
          label={`Snooze ${every} for…`}
          title={`Snooze ${every}, now and later`}
          heading="Snooze until"
          items={() => snoozeMenu(snooze)}
          className={quietButtonClass}
        >
          <ClockIcon className="size-3.5" />
          Snooze all
        </MenuButton>
        <button type="button" title={dismissAll} onClick={dismiss} className={quietButtonClass}>
          <ArchiveIcon className="size-3.5" />
          Dismiss all on {repo}
        </button>
      </>
    )
  }

  return (
    <div className="flex items-center gap-0.5">
      <SnoozeSplit snooze={snooze} what={every} />
      <DismissButton what={every} title={dismissAll} onDismiss={dismiss} />
    </div>
  )
}

// AlertItem is one alert on a row, in its drawer: its number, severity, where it is, what
// the tool said, and for a secret whether it still works, where it leaked, and the steps;
// then its own triage, the inbox card's Snooze split button and Dismiss while open, or
// Unsnooze or Restore while it is set aside by its own (one set aside with its whole card
// comes back with its card), and Open on GitHub. Never the secret: Go never holds it.
function AlertItem({
  alert,
  card,
  row,
  tab,
  actions,
}: {
  alert: SecurityAlert
  card: SecurityCard
  row: SecurityRow
  tab: SecurityTab
  actions: SecurityActions
}) {
  const where = alertWhere(alert)
  const target: SecurityTarget[] = [{ of: 'alert', key: alert.key }]
  const name = `#${String(alert.number)} on ${repoName(row)}`
  const raised = alert.createdAt === '' ? alert.firstSeenAt : alert.createdAt
  const setAside = ownTriage(alert)
  // advisory is a Dependabot alert's own advisory, one of its package card's.
  const advisory = alert.ghsa === '' ? undefined : advisoryOf(card, alert.ghsa)

  return (
    <li data-alert={alert.key} className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-medium text-text tabular-nums">#{alert.number}</span>
        <SeverityChip severity={alert.severity} />
        {card.kind === 'dependabot' && alert.ghsa !== '' && (
          <span data-alert-ghsa title={advisory?.summary} className="font-mono text-caption text-muted">
            {alert.ghsa}
          </span>
        )}
        {card.kind === 'secret-scanning' && <ValidityChip validity={alert.validity} />}
        {where !== '' && <span className="font-mono text-caption text-muted">{where}</span>}
        <span className="text-muted" title={formatFull(raised)}>
          raised <RelativeTime iso={raised} show={formatAgo} />
        </span>
        <span data-alert-triage className="ml-auto flex items-center gap-0.5">
          {tab === 'open' && !setAside ? (
            <>
              <SnoozeSplit snooze={snoozeOf(target, name, actions)} what={name} />
              <DismissButton
                what={name}
                title={dismissTitle}
                onDismiss={() => {
                  actions.onDismiss(target, name)
                }}
              />
            </>
          ) : (
            setAside && (
              <BringBackButton
                label={alert.snoozedUntil !== '' ? 'Unsnooze' : 'Restore'}
                name={`${alert.snoozedUntil !== '' ? 'Unsnooze' : 'Restore'} ${name}`}
                title={alert.snoozedUntil !== '' ? 'End the snooze and put it back in Open now' : 'Put it back in Open'}
                onClick={() => {
                  actions.onRestore(target, name, alert.snoozedUntil !== '')
                }}
              />
            )
          )}
          <button
            type="button"
            aria-label={`Open alert ${name} on GitHub`}
            title="Open on GitHub"
            onClick={() => {
              openExternal(alert.url)
            }}
            className={ghostButtonClass}
          >
            <ExternalIcon className="size-3.5" />
          </button>
        </span>
      </div>
      {alert.message !== '' && <p className="text-muted">{alert.message}</p>}
      {card.kind === 'secret-scanning' && (
        <>
          {secretFlags(alert).length > 0 && (
            <p className="flex flex-wrap gap-1.5">
              {secretFlags(alert).map((f) => (
                <span key={f} className={`${tagClass} text-danger`}>
                  {f}
                </span>
              ))}
            </p>
          )}
          <ol className="list-decimal pl-5 text-muted">
            {secretSteps(card).map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
        </>
      )}
    </li>
  )
}

// BlastItem is a row the clones alone raise, in its drawer: why GitHub shows no alert there
// (or closed it while the clone is behind), each go.mod that requires the package at a
// version the advisory covers, and what was read. The drawer's footer opens the advisory.
function BlastItem({ blast, row }: { blast: SecurityBlast; row: SecurityRow }) {
  return (
    <div data-blast className="flex flex-col gap-1.5">
      <p className="text-text">{blastSentence(blast, row.state)}</p>
      <RequiresList blast={blast} label={`What ${repoName(row)} requires`} />
      <p className="text-muted">
        Read from {blast.tip === '' ? 'your clone' : `${blast.tip} in your clone`}, asking GitHub nothing.
      </p>
    </div>
  )
}

// RaisedItem is what a row's clone alone raises beside its alerts, under them in its
// drawer: the package's advisories GitHub raised no alert of there, which its clone's
// go.mod files require a version of, never counted as alerts, and what was read.
function RaisedItem({ raised, row }: { raised: SecurityBlast; row: SecurityRow }) {
  return (
    <div data-raised className="mt-2.5 flex flex-col gap-1.5 border-t border-border/70 pt-2 text-xs">
      <p className="text-text">
        Raised by the clone, not an alert: GitHub shows none of {raised.advisories.join(' and ')} here, but your clone
        requires a version {raised.advisories.length === 1 ? 'it covers' : 'they cover'}.
      </p>
      <RequiresList blast={raised} label={`What ${repoName(row)} requires`} />
      <p className="text-muted">
        Read from {raised.tip === '' ? 'your clone' : `${raised.tip} in your clone`}, asking GitHub nothing.
      </p>
    </div>
  )
}

// RequiresList lists each go.mod of blast that requires the package at a version its
// advisories cover: the version, the range that covers it, and the version that fixes it.
function RequiresList({ blast, label }: { blast: SecurityBlast; label: string }) {
  return (
    <ul aria-label={label} className="flex flex-col gap-0.5">
      {blast.requires.map((req) => (
        <li key={`${req.manifestPath}\u0000${req.module}`} className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
          <code className="font-mono text-caption text-muted">{req.manifestPath}</code>
          <span className="text-text">
            requires <code className="font-mono text-caption">{req.module}</code> {bareVersion(req.version)}
          </span>
          {req.indirect && <span className={`${tagClass} text-muted`}>indirect</span>}
          {req.vulnerableRange !== '' && <span className="text-muted">covered by {req.vulnerableRange}</span>}
          {req.patchedVersion !== '' && <span className="text-muted">fixed in {req.patchedVersion}</span>}
        </li>
      ))}
    </ul>
  )
}

// DrawerColumn is one of a drawer's columns, under its heading in capitals, as a Worktrees
// drawer's are, its count after it (Alerts 2) as theirs say Changes 23.
function DrawerColumn({ heading, count, children }: { heading: string; count?: number; children: ReactNode }) {
  return (
    <div className={drawerColumnClass}>
      <h4 className={columnHeadingClass}>
        {heading}
        {count !== undefined && <span className="tabular-nums">{count}</span>}
      </h4>
      {children}
    </div>
  )
}

// Drawer is a row unfolded, the Worktrees view's drawer (worktrees/layout): on top, its
// band (SafetyBand, rowBand), what is happening about its alerts there in its state's words;
// then every other thing that applies, its alerts with their own triage, or, for a row the clones alone raise, what its clone
// requires, and what is known of the repository (where it is read from, Not cloned, what
// GitHub didn't list, that its secret scanning is shown to admins alone), side by side, or
// one above another when narrow; then what its last read couldn't list; and its actions in
// words: its state's pull request (Review #12, or Open #12 on GitHub), unless its card's next
// move opens it, Resolve on GitHub for a secret whose fix merged, Clone it for a pinned repository
// with no clone, and the advisory's page for a row with no alert.
function Drawer({
  id,
  card,
  row,
  tab,
  cardMove,
  actions,
}: {
  id: string
  card: SecurityCard
  row: SecurityRow
  tab: SecurityTab
  cardMove: CardMove
  actions: SecurityActions
}) {
  const repo = repoName(row)
  const resolve = [row.context, ...row.lines].some((c) => c.state === 'resolve') && !cardMove.resolve
  const advisory = row.blast === null ? '' : (advisoryOf(card, row.blast.advisories[0] ?? '')?.url ?? '')
  const clone = !row.cloned && !actions.samples
  // wholeRepo offers the row's whole repository to set aside, in the Open list while the row
  // has an alert of its own (one the clones alone raise has none to set aside), or to bring
  // back where the repository's own triage put the row.
  const wholeRepo =
    row.repoKey !== '' && (tab === 'open' ? row.alerts.length > 0 : row.snoozedUntil !== '' || row.dismissedAt !== '')
  // Each pull request is linked once a drawer, and never the one its card's next move opens:
  // the one the row's state names in its footer, then each other a line names, by its line.
  const linkedPulls: SecurityPull[] = cardMove.pull === null ? [] : [cardMove.pull]
  const links = (p: SecurityPull | null): boolean => {
    if (p === null || linkedPulls.some((l) => samePull(p, l))) {
      return false
    }

    linkedPulls.push(p)

    return true
  }
  const first = row.context.pull
  const pull = first !== null && links(first) ? first : null
  const lineLinks = row.lines.map((ctx) => links(ctx.pull))
  const about: { term: string; value: ReactNode }[] = [
    {
      term: 'Repository',
      value: (
        <>
          {repo}
          {row.pinned && <span className="text-muted"> · pinned</span>}
        </>
      ),
    },
    {
      // Where its clone is, as a Worktrees drawer shows a worktree's path, once the clones
      // were listed in this run.
      term: row.cloned && row.dir !== '' ? 'Path' : 'Clone',
      value:
        row.cloned && row.dir !== '' ? (
          <>
            <span className="font-mono text-caption [overflow-wrap:anywhere]">{row.displayDir}</span>{' '}
            <CopyButton
              text={row.dir}
              what="clone path"
              ariaLabel="Copy the path"
              title="Copy the path"
              className={`${quietButtonClass} align-[-0.125rem]`}
            />
          </>
        ) : row.cloned ? (
          <span className="text-muted">Read from your clone and from GitHub</span>
        ) : actions.samples ? (
          <span className="text-muted">Not cloned: a sample repository, so nothing clones it</span>
        ) : (
          <span className="text-muted">
            Not cloned: its alerts read from GitHub. A fix needs a clone: Clone it makes one in {actions.cloneWhere}.
          </span>
        ),
    },
  ]

  if (row.adminOnly.length > 0) {
    about.push({
      term: 'Secret scanning',
      value: <span className="text-muted">{rowAdminOnlyLine(row.adminOnly)}</span>,
    })
  }

  if (row.truncated) {
    about.push({
      term: 'Alerts',
      value: (
        <span className="text-muted">GitHub counts more open here than it listed; the rest are on GitHub alone.</span>
      ),
    })
  }

  return (
    <div id={id} data-drawer aria-label={`About ${repo}`} className={`col-span-full ${drawerBoxClass}`}>
      <SafetyBand safety={rowBand(row, card.kind)} />
      <div className={drawerColumnsClass}>
        <DrawerColumn heading="Also happening">
          {row.lines.length === 0 ? (
            <p className={columnNoneClass}>Nothing else</p>
          ) : (
            <ul aria-label={`What else is happening about it on ${repo}`} className="flex flex-col gap-1.5 text-xs">
              {row.lines.map((ctx, i) => (
                <ContextItem
                  key={`${ctx.state}-${String(i)}`}
                  ctx={ctx}
                  card={card}
                  stillWaiting={row.stillWaiting}
                  clone={row.blast !== null}
                  linked={lineLinks[i] === true}
                  actions={actions}
                />
              ))}
            </ul>
          )}
        </DrawerColumn>
        {row.blast !== null ? (
          <DrawerColumn heading="What the clone requires">
            <div className="text-xs">
              <BlastItem blast={row.blast} row={row} />
            </div>
          </DrawerColumn>
        ) : (
          <DrawerColumn heading="Alerts" count={row.alerts.length}>
            {row.alerts.length === 0 ? (
              <p className={columnNoneClass}>None listed</p>
            ) : (
              <ul
                aria-label={`${counted(row.alerts.length, 'alert', 'alerts')} on ${repo}`}
                className="flex flex-col gap-2.5 text-xs"
              >
                {row.alerts.map((a) => (
                  <AlertItem key={a.key} alert={a} card={card} row={row} tab={tab} actions={actions} />
                ))}
              </ul>
            )}
            {row.raised !== null && <RaisedItem raised={row.raised} row={row} />}
          </DrawerColumn>
        )}
        <DrawerColumn heading="About">
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1 text-xs">
            {about.map(({ term, value }) => (
              <div key={term} className="contents">
                <dt className="whitespace-nowrap text-muted">{term}</dt>
                <dd className="min-w-0 leading-normal">{value}</dd>
              </div>
            ))}
          </dl>
        </DrawerColumn>
      </div>
      {row.problem !== '' && (
        <p className="flex items-start gap-1.5 border-t border-border/70 px-3 py-1.5 text-xs text-warning">
          <AlertIcon className="mt-0.5 size-3 shrink-0" />
          GitHub didn’t list this repository’s alerts on the last read: {row.problem}. It shows those it last listed.
        </p>
      )}
      {(pull !== null || resolve || clone || advisory !== '' || wholeRepo) && (
        <div className={drawerFooterClass}>
          {pull !== null && (
            <button
              type="button"
              title={pull.itemId > 0 ? 'Open it in the review sheet' : 'Open it on GitHub'}
              onClick={() => {
                actions.onOpenPull(pull)
              }}
              className={quietButtonClass}
            >
              {pull.itemId > 0 ? <EyeIcon className="size-3.5" /> : <ExternalIcon className="size-3.5" />}
              {pull.itemId > 0 ? `Review #${String(pull.number)}` : `Open #${String(pull.number)} on GitHub`}
            </button>
          )}
          {resolve && (
            <button
              type="button"
              title="Mark it revoked there once the provider says it no longer works"
              onClick={() => {
                openExternal(row.alerts[0]?.url ?? '')
              }}
              className={quietButtonClass}
            >
              <ExternalIcon className="size-3.5" />
              Resolve on GitHub
            </button>
          )}
          {advisory !== '' && (
            <button
              type="button"
              onClick={() => {
                openExternal(advisory)
              }}
              className={quietButtonClass}
            >
              <ExternalIcon className="size-3.5" />
              Open the advisory
            </button>
          )}
          <span className="flex-1" />
          {wholeRepo && (
            <RepoTriage repoKey={row.repoKey} repo={repo} tab={tab} aside={row} actions={actions} labelled />
          )}
          {clone && <CloneIt repo={repo} actions={actions} />}
        </div>
      )}
    </div>
  )
}

// ownTriage reports an alert set aside by its own triage, not its card's: the one Bring
// back brings back alone.
export function ownTriage(alert: SecurityAlert): boolean {
  return alert.snoozedUntil !== '' || alert.dismissedAt !== ''
}

// readProblem reports a row whose list's last read didn't list it: refused, not found,
// refused for want of a scope, or failed. It shows the alerts last listed, never none.
function readProblem(row: SecurityRow): boolean {
  return row.read !== 'listed' && row.read !== 'unread' && row.read !== 'disabled'
}

export interface SecurityRowLineProps {
  card: SecurityCard
  row: SecurityRow
  tab: SecurityTab
  // cardMove is what its card's next move does for it already, on a card of one row.
  cardMove: CardMove
  open: boolean
  // onToggle unfolds or folds the row's drawer, by its repository: its card's, which every
  // row shares, so a row whose card renders keeps its props.
  onToggle: (repo: string) => void
  actions: SecurityActions
  // sessions are the window's sessions its card's rows name (cardSessionsById), where the
  // row finds its own.
  sessions: SessionsById
  // guide marks the row for How to read's marker (data-guide), on its sample card alone.
  guide?: string | undefined
  // pillSession is the session its card's agent slot shows as its pill, by its ID, which
  // the row's tag never shows again.
  pillSession?: string
  // heading is the section's heading the card shows under in the Repo and Org orders, its
  // repository (which the row then doesn't name) or its owner (which it doesn't repeat).
  heading?: string
}

// fixPull is a row's fix's pull request while it is open, which the row names as soon as
// it is known, even while the fix's session still works beside it; null for none.
function fixPull(row: SecurityRow): SecurityPull | null {
  return pullsOf(row).find((p) => p.by === 'fix' && p.state === 'open') ?? null
}

// rowSaid is what a row says in a few words, never its state's name again: for one to do,
// where its alert is (none for a leaked secret, whose card's line says where it is), or, for
// a row the clones alone raise, why GitHub shows no alert and what its clone requires ("No
// alert yet, but the clone requires 0.30.0"), and the agent's reason when a batch gave it
// back (givenBackReason); for a fix at work, its pull request with its checks and review once
// it is known, before it the repository's batch whose session holds it ("in example-api's
// session", rowFollow), and nothing else (its session's tag says it is at work); in the
// Snoozed and Dismissed lists, nothing of its triage, which its card's story says; otherwise
// its context's words (said).
function rowSaid(card: SecurityCard, row: SecurityRow, tab: SecurityTab, said: string): string {
  const first = row.alerts[0]

  // In the Snoozed and Dismissed lists the card's story says when it comes back, or when it
  // was dismissed, never its row again.
  if (tab !== 'open' && (row.state === 'snoozed' || row.state === 'dismissed')) {
    return ''
  }

  if (row.state === 'fixing') {
    const pull = fixPull(row)

    return pull === null ? (rowFollow(row)?.said ?? '') : pullLine(pull)
  }

  if (row.state !== 'todo') {
    return said
  }

  if (row.blast !== null) {
    return joinSaid(blastLine(row.blast), givenBackReason(row))
  }

  if (first === undefined) {
    return said
  }

  // A leaked secret's card says where it is, and so does a code scanning card of one row.
  const where =
    card.kind === 'secret-scanning' || (card.kind === 'code-scanning' && card.rows.length === 1)
      ? ''
      : alertWhere(first)

  return joinSaid(where, givenBackReason(row))
}

// joinSaid joins what a row says, each part that says something, after a dot.
function joinSaid(...parts: string[]): string {
  return parts.filter((p) => p !== '').join(' · ')
}

// RowMoves are a row's own moves, in its action column's first slot: Fix checks on its
// Dependabot pull request whose checks fail, and Clone it for a pinned repository with no
// clone (in its drawer once unfolded).
function RowMoves({
  row,
  tab,
  open,
  actions,
}: {
  row: SecurityRow
  tab: SecurityTab
  open: boolean
  actions: SecurityActions
}) {
  const repo = repoName(row)
  const failing = tab === 'open' ? failingPull(row) : null
  // Fix checks is read only by a row whose checks fail, so a change of it, as each change of
  // the inbox and the sessions makes, renders those rows alone.
  const fixChecks = failing === null ? undefined : use(FixChecksContext)
  const clone = !row.cloned && !open && !actions.samples

  if ((failing === null || fixChecks === undefined) && !clone) {
    return null
  }

  return (
    <span data-row-controls className="inline-flex min-w-0 items-center gap-1.5">
      {failing !== null && fixChecks !== undefined && (
        <span data-fix-checks className="inline-flex shrink-0 flex-col items-start">
          {fixChecks(failing)}
        </span>
      )}
      {clone && <CloneIt repo={repo} actions={actions} />}
    </span>
  )
}

// asksFix reports a row whose next move is a fix, as the plan's table of contexts has it: to
// do, or Dependabot couldn't open a pull request. Every other row has something happening
// about it already (a fix, a pull request, a bump, a merge GitHub closes it after) or waits
// on the user otherwise, so it invites no fix of its own; the Fix dialog can still tick one
// that may never close the alert.
export function asksFix(row: Pick<SecurityRow, 'state'>): boolean {
  return row.state === 'todo' || row.state === 'dependabot-failed'
}

// RowFix is a row's own Fix… on a card of more than one row, where it means this repository
// first, under its card's ✦ Fix… in the agent's slot, as a row's verb (rowVerbClass), only on
// a row to do (asksFix): a card of one row, as every card of the Repo and Org orders is, has
// its own Fix… alone.
function RowFix({ card, row, actions }: { card: SecurityCard; row: SecurityRow; actions: SecurityActions }) {
  const repo = repoName(row)
  const fix = actions.onFix

  if (card.rows.length < 2 || fix === undefined || !asksFix(row)) {
    return null
  }

  return (
    <button
      type="button"
      aria-label={`Fix ${repo}…`}
      title={`Fix ${repo} first: choose the repositories to fix, this one ticked`}
      onClick={() => {
        fix(card, repo)
      }}
      className={rowVerbClass}
    >
      <SparkIcon className="size-3 shrink-0 text-accent" />
      Fix…
    </button>
  )
}

// SecurityRowLine is one repository's row on a card, as the Worktrees view's rows are,
// unfolding into a drawer, on the card's own columns (a subgrid of the inbox card's), so
// its moves and session line up with the card's: its state's dot and name (on a card of
// more than one row: a card of one says it in its story), its repository
// (pinned marked, Not cloned, No alert for a row the clones alone raise whose state says
// something else), what is happening there in a few words (for such a row to do, why
// GitHub shows no alert and what the clone requires; for a fix, its pull request with its
// checks and review once known), can't be read when its list's last read didn't list it;
// then, on a card of more than one row, its newest alert's age in the state column; and in
// the action column its own moves (RowMoves), and, on a card of more than one row (a card
// of one has them already), its own Fix… (RowFix) and its session's tag (the inbox's
// SessionTag), and the chevron, whose
// → and ← unfold and fold it and ↑ ↓ move between rows. A click anywhere on the row unfolds
// or folds it, as the Worktrees view's rows do, but on a control in it, after a drag across
// its text, or as it closes a menu; the keyboard reaches the same through the chevron.
//
// It is memo's, as an inbox row is (ItemRow): the React Compiler keeps a component's own
// output for unchanged props, but not the element a list hands each row, so without memo
// every row of every card renders again whenever its card does. Its props stay the same
// while the row's data does: its card and row (shared across reads, securityShare.ts), the
// tab's actions, which change only with what rarely does, its card's toggle, and its card's
// sessions.
export const SecurityRowLine = memo(function SecurityRowLine({
  card,
  row,
  tab,
  cardMove,
  open,
  onToggle,
  actions,
  sessions: known,
  guide,
  pillSession = '',
  heading = '',
}: SecurityRowLineProps) {
  const drawerId = useId()
  const repo = repoName(row)
  const line = contextLine(row.context, card.kind, row.stillWaiting, row.blast !== null)
  const said = rowSaid(card, row, tab, line.text)
  // noAlert reports a row the clones alone raise where GitHub shows no alert at all, whose
  // state says something else: one to do, or that may already be fixed, says so itself.
  const noAlert = row.blast !== null && !['behind', 'maybe-fixed', 'todo'].includes(row.state)
  const onToggleRow = () => {
    onToggle(repo)
  }
  const toggle = useRowToggle(open, onToggleRow, 'data-security-toggle')
  // many reports a card of more than one row, whose rows each say what its card can't say
  // for all of them: their own state, session, and age.
  const many = card.rows.length > 1
  const sessions = many ? rowSessions(row, known).filter((s) => s.id !== pillSession) : []
  // named says how much of its repository the row names: none under its own heading, its
  // name alone under its owner's.
  const named =
    heading.toLowerCase() === repo.toLowerCase()
      ? 'none'
      : heading.toLowerCase() === row.owner.toLowerCase()
        ? 'name'
        : 'all'

  return (
    <li data-row={repo} data-open={open || undefined} className="group/row col-span-full grid grid-cols-subgrid">
      {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- the row's click is a pointer's shortcut for its chevron, which the keyboard and a screen reader reach */}
      <div
        data-row-line
        data-guide={guide}
        onMouseDown={toggle.row.onMouseDown}
        onClick={toggle.row.onClick}
        className="col-span-full grid min-h-7.5 cursor-pointer grid-cols-subgrid items-center rounded-md py-0.5 pl-1.5 text-xs group-data-open/row:bg-raised/75 focus-within:bg-raised/60 hover:bg-raised/60"
      >
        <span className="flex min-w-0 items-center gap-2.5">
          {many && <StateTag state={row.state} label={rowFollow(row)?.label ?? stateLabelOf(row)} />}
          <span className="inline-flex min-w-0 shrink items-center gap-1 text-control">
            {named !== 'none' && (
              <span className="truncate">
                <FilterText filterKey="repo" value={repo} name="repository" onFilterBy={actions.onFilterBy}>
                  {named === 'all' && <span className="text-muted">{row.owner}/</span>}
                  <span className="font-medium text-text">{row.name}</span>
                </FilterText>
              </span>
            )}
            {row.pinned && (
              <span role="img" aria-label="Pinned" title="Pinned" className="inline-flex text-accent">
                <PinIcon filled className="size-3" />
              </span>
            )}
          </span>
          {!row.cloned && (
            <span
              title={
                actions.samples
                  ? 'A sample repository: nothing clones it'
                  : `Pinned without a clone: its alerts read from GitHub, and a fix clones it into ${actions.cloneWhere} first`
              }
              className={`${tagClass} text-warning`}
            >
              Not cloned
            </span>
          )}
          {noAlert && row.blast !== null && (
            <span title={noAlertTitle(row.blast)} className={`${tagClass} text-warning`}>
              No alert
            </span>
          )}
          {readProblem(row) && (
            <span title={row.problem} className={`${tagClass} text-warning`}>
              Can’t be read
            </span>
          )}
          {row.stillWaiting && <span className={`${tagClass} text-warning`}>Still waiting after a day</span>}
          {row.severity !== card.severity && <span className="text-muted">{severityLabels[row.severity]}</span>}
          <span className="min-w-0 flex-1 truncate text-muted" title={said}>
            {said}
          </span>
        </span>
        <span className="flex justify-end text-muted tabular-nums @max-xl:hidden">
          {many && row.newestAt !== '' && (
            <span title={formatFull(row.newestAt)}>
              <RelativeTime iso={row.newestAt} show={formatAge} />
            </span>
          )}
        </span>
        <ActionColumn
          guide={false}
          className="pr-0.5"
          primary={<RowMoves row={row} tab={tab} open={open} actions={actions} />}
          agent={
            <span className="inline-flex max-w-full min-w-0 items-center gap-1">
              <RowFix card={card} row={row} actions={actions} />
              {sessions.length > 0 && (
                <span data-row-controls className="inline-flex min-w-0">
                  <SessionTag sessions={sessions} agents={actions.agents} align="right" shrinks />
                </span>
              )}
              <button
                type="button"
                data-security-toggle
                aria-expanded={open}
                aria-controls={open ? drawerId : undefined}
                aria-label={`${open ? 'Fold' : 'Unfold'} ${repo}`}
                onClick={onToggleRow}
                onKeyDown={toggle.onChevronKeyDown}
                className={smallIconButtonClass}
              >
                <ChevronRightIcon className={`size-3.5 motion-safe:transition-transform ${open ? 'rotate-90' : ''}`} />
              </button>
            </span>
          }
        />
      </div>
      {open && <Drawer id={drawerId} card={card} row={row} tab={tab} cardMove={cardMove} actions={actions} />}
    </li>
  )
})

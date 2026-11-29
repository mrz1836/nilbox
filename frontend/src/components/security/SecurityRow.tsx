import { useId, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'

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
  rowAdminOnlyLine,
  secretFlags,
  secretSteps,
  severityLabels,
  stateLabelOf,
  type SecurityTab,
} from '../../lib/security'
import { fixable } from '../../lib/securityFix'
import { rowSessions, type SessionsById } from '../../lib/securitySessions'
import { snoozeLength } from '../../lib/triage'
import { formatAgo, formatFull } from '../../lib/time'
import {
  openExternal,
  type AgentInfo,
  type Prompt,
  type SecurityAlert,
  type SecurityBlast,
  type SecurityCard,
  type SecurityContext,
  type SecurityPull,
  type SecurityRow,
  type SecurityTarget,
} from '../../platform'
import { ActionColumn } from '../card/CardActions'
import { tagClass } from '../card/CardParts'
import { ErrorText, ghostButtonClass, linkClass, smallButtonClass, smallIconButtonClass } from '../controls'
import { ChevronRightIcon, ExternalIcon, PinIcon, SparkIcon } from '../icons'
import { rowVerbClass } from '../LaunchControls'
import { RelativeTime } from '../RelativeTime'
import { SessionTag } from '../SessionTag'
import { Spinner } from '../Spinner'
import { SeverityChip, StateTag, ValidityChip } from './parts'

// SecurityActions are what a card and its rows do: the user's triage (snooze, dismiss,
// bring back), of a card or of alerts, each confirmed by the tab's toast with an Undo;
// opening a related pull request; cloning a pinned repository with no clone; the Fix
// dialog, whose button doesn't show while onFix is undefined; and Fix checks on a
// Dependabot pull request whose checks fail. While samples stand in for the user's alerts,
// nothing acts on their repositories: no Clone it and no Fix checks, and the Fix dialog
// shows what a fix offers and launches nothing.
export interface SecurityActions {
  agents: readonly AgentInfo[]
  // sessions are the window's agent sessions by ID, the list the inbox's cards follow,
  // where a card and its rows find their sessions for the inbox's session tag and panel.
  sessions: SessionsById
  snoozeDays: number
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // samples reports sample alerts, whose repositories are samples (View.samples).
  samples: boolean
  onSnooze: (targets: SecurityTarget[], name: string, days: number) => void
  onDismiss: (targets: SecurityTarget[], name: string) => void
  onRestore: (targets: SecurityTarget[], name: string) => void
  // onOpenPull opens a related pull request: in the review sheet while the inbox holds
  // it, on GitHub otherwise.
  onOpenPull: (pull: SecurityPull) => void
  // onClone clones a repository, by owner/name, into the clone root, and resolves to why
  // it couldn't, '' once it did.
  onClone: (repo: string) => Promise<string>
  // onFix opens the Fix dialog for a card, the repository named ticked first, on the
  // prompt chosen from the card's ▾ (its kind's default when none is).
  onFix?: ((card: SecurityCard, repo: string, promptId?: number) => void) | undefined
  // fixPrompts are the prompts that fix a kind of alert, the kind's default first, which a
  // card's ▾ offers.
  fixPrompts: (kind: SecurityCard['kind']) => readonly Prompt[]
  // fixChecks is the inbox's Fix checks launch for a Dependabot pull request whose checks
  // fail, null when the inbox doesn't hold it; undefined offers none, as for samples.
  fixChecks?: ((pull: SecurityPull) => ReactNode) | undefined
}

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

// samePull reports a and b the same pull request.
function samePull(a: SecurityPull, b: SecurityPull | null): boolean {
  return b !== null && a.repo === b.repo && a.number === b.number
}

// ContextItem is one thing happening about a row's alerts, in its drawer: the context's
// sentence and what follows it, and the pull request's link, unless its card's next move
// opens it already. A session's tag is the row's, or its card's, never said again here.
function ContextItem({
  ctx,
  card,
  stillWaiting,
  clone,
  cardMove,
  actions,
}: {
  ctx: SecurityContext
  card: SecurityCard
  stillWaiting: boolean
  // clone reports a row the clones alone raise, with no alert for GitHub to close.
  clone: boolean
  cardMove: CardMove
  actions: SecurityActions
}) {
  const line = contextLine(ctx, card.kind, stillWaiting, clone)
  // opened reports the pull request its card's next move opens already, which it lists
  // without offering the same again.
  const opened = ctx.pull !== null && samePull(ctx.pull, cardMove.pull)

  return (
    <li className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <StateTag state={ctx.state} />
      <span className="text-text">{line.text}</span>
      {line.detail !== '' && (
        <span className={stillWaiting && ctx.state === 'waiting' ? 'text-warning' : 'text-muted'}>{line.detail}</span>
      )}
      {ctx.pull !== null && !opened && (
        <PullLink pull={ctx.pull} actions={actions}>
          {ctx.pull.itemId > 0 ? 'Review' : 'Open on GitHub'}
        </PullLink>
      )}
    </li>
  )
}

// AlertItem is one alert on a row, in its drawer: its number, severity, where it is, what
// the tool said, and for a secret whether it still works, where it leaked, and the steps;
// then its own triage, Snooze and Dismiss while open, or Bring back while it is set aside
// by its own (one set aside with its whole card comes back with its card), and Open on
// GitHub. Never the secret: Go never holds it.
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

  return (
    <li data-alert={alert.key} className="flex flex-col gap-1 rounded-md border border-border/70 px-2.5 py-2">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-medium text-text tabular-nums">#{alert.number}</span>
        <SeverityChip severity={alert.severity} />
        {card.kind === 'secret-scanning' && <ValidityChip validity={alert.validity} />}
        {where !== '' && <span className="font-mono text-caption text-muted">{where}</span>}
        <span className="text-muted" title={formatFull(raised)}>
          raised <RelativeTime iso={raised} show={formatAgo} />
        </span>
        <span className="ml-auto flex items-center gap-0.5">
          {tab === 'open' && !setAside ? (
            <>
              <button
                type="button"
                onClick={() => {
                  actions.onSnooze(target, name, actions.snoozeDays)
                }}
                title={`Snooze this alert for ${snoozeLength(actions.snoozeDays)}`}
                className={ghostButtonClass}
              >
                Snooze
              </button>
              <button
                type="button"
                onClick={() => {
                  actions.onDismiss(target, name)
                }}
                title="Dismiss this alert on this Mac: GitHub never hears"
                className={ghostButtonClass}
              >
                Dismiss
              </button>
            </>
          ) : (
            setAside && (
              <button
                type="button"
                onClick={() => {
                  actions.onRestore(target, name)
                }}
                className={ghostButtonClass}
              >
                Bring back
              </button>
            )
          )}
          <button
            type="button"
            aria-label={`Open alert ${name} on GitHub`}
            title="Open on GitHub"
            onClick={() => {
              openExternal(alert.url)
            }}
            className={smallIconButtonClass}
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
// version the advisory covers, what was read, and the advisory's page.
function BlastItem({ blast, card, row }: { blast: SecurityBlast; card: SecurityCard; row: SecurityRow }) {
  const url = card.advisory?.url ?? ''

  return (
    <div data-blast className="flex flex-col gap-1.5 rounded-md border border-border/70 px-2.5 py-2">
      <p className="text-text">{blastSentence(blast, row.state)}</p>
      <ul aria-label={`What ${repoName(row)} requires`} className="flex flex-col gap-0.5">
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
      <p className="text-muted">
        Read from {blast.tip === '' ? 'your clone' : `${blast.tip} in your clone`}, asking GitHub nothing.
      </p>
      {url !== '' && (
        <p>
          <button
            type="button"
            onClick={() => {
              openExternal(url)
            }}
            className={smallButtonClass}
          >
            Open the advisory
          </button>
        </p>
      )}
    </div>
  )
}

// Drawer is a row unfolded: what is happening about its alerts there (its state's context,
// then every other that applies), what its read said when GitHub didn't list it whole, Not
// cloned with Clone it for a pinned repository with no clone, Resolve on GitHub for a
// secret whose fix merged, and each of its alerts, or, for a row the clones alone raise,
// what its clone requires.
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
  const resolve = [row.context, ...row.lines].some((c) => c.state === 'resolve')

  return (
    <div
      id={id}
      data-drawer
      className="col-span-full ml-4 flex flex-col gap-2.5 border-l border-border py-2 pr-1 pl-3 text-xs"
    >
      <ul aria-label={`What is happening about it on ${repo}`} className="flex flex-col gap-1.5">
        {[row.context, ...row.lines].map((ctx, i) => (
          <ContextItem
            key={`${ctx.state}-${String(i)}`}
            ctx={ctx}
            card={card}
            stillWaiting={row.stillWaiting}
            clone={row.blast !== null}
            cardMove={cardMove}
            actions={actions}
          />
        ))}
      </ul>
      {!row.cloned &&
        (actions.samples ? (
          <p className="text-muted">Not cloned: {repo} is a sample repository, so nothing clones it.</p>
        ) : (
          <p className="flex flex-wrap items-center gap-2 text-muted">
            <span>
              Not cloned: {repo} is pinned, and its alerts read from GitHub. A fix needs a clone: Clone it makes one in{' '}
              {actions.cloneWhere}.
            </span>
            <CloneIt repo={repo} actions={actions} />
          </p>
        ))}
      {row.adminOnly.length > 0 && <p className="text-muted">{rowAdminOnlyLine(row.adminOnly)}</p>}
      {row.problem !== '' && (
        <p className="text-warning">
          GitHub didn’t list this repository’s alerts on the last read: {row.problem}. It shows those it last listed.
        </p>
      )}
      {row.truncated && (
        <p className="text-muted">GitHub counts more open here than it listed; the rest are on GitHub alone.</p>
      )}
      {resolve && (
        <p className="flex items-center gap-2">
          {!cardMove.resolve && (
            <button
              type="button"
              onClick={() => {
                openExternal(row.alerts[0]?.url ?? '')
              }}
              className={smallButtonClass}
            >
              Resolve on GitHub
            </button>
          )}
          <span className="text-muted">Mark it revoked there once the provider says it no longer works.</span>
        </p>
      )}
      {row.blast !== null && <BlastItem blast={row.blast} card={card} row={row} />}
      {row.alerts.length > 0 && (
        <ul
          aria-label={`${counted(row.alerts.length, 'alert', 'alerts')} on ${repo}`}
          className="flex flex-col gap-1.5"
        >
          {row.alerts.map((a) => (
            <AlertItem key={a.key} alert={a} card={card} row={row} tab={tab} actions={actions} />
          ))}
        </ul>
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

// selectingText reports a click that ends a drag across text, which selects the words
// rather than acting on the row they're in, as the Worktrees view's rows read it.
function selectingText(): boolean {
  return (window.getSelection()?.toString() ?? '') !== ''
}

// rowControls are what a row's click leaves to themselves: its buttons and links, a menu,
// a dialog, and the cells marked as controls (the session's pill, Fix checks).
const rowControls = 'button, a, input, label, select, textarea, dialog, [role="menu"], [data-row-controls]'

// onAControl reports a click on one of a row's controls, or on something rendered out of
// the row's place, whose clicks still bubble through React to the row.
function onAControl(e: MouseEvent<HTMLElement>): boolean {
  const target = e.target as Element

  return !e.currentTarget.contains(target) || target.closest(rowControls) !== null
}

// menuOpen reports a menu open anywhere in the window, which a press outside it closes: the
// click that press ends only closes the menu, never folding or unfolding the row.
function menuOpen(): boolean {
  return document.querySelector('[role="menu"]') !== null
}

// rowToggles finds every row's chevron, in the order the page shows them.
function rowToggles(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>('[data-security-toggle]'))
}

export interface SecurityRowLineProps {
  card: SecurityCard
  row: SecurityRow
  tab: SecurityTab
  // cardMove is what its card's next move does for it already, on a card of one row.
  cardMove: CardMove
  open: boolean
  onToggle: () => void
  actions: SecurityActions
}

// fixPull is a row's fix's pull request while it is open, which the row names as soon as
// it is known, even while the fix's session still works beside it; null for none.
function fixPull(row: SecurityRow): SecurityPull | null {
  return pullsOf(row).find((p) => p.by === 'fix' && p.state === 'open') ?? null
}

// rowSaid is what a row says in a few words, never its state's name again: for one to do,
// where its alert is (none for a leaked secret, whose card's line says where it is), or, for
// a row the clones alone raise, why GitHub shows no alert and what its clone requires ("No
// alert yet, but the clone requires 0.30.0"); for a fix at work, its pull request with its
// checks and review once it is known, and nothing before (its session's tag says it is at
// work); otherwise its context's words (said).
function rowSaid(card: SecurityCard, row: SecurityRow, said: string): string {
  const first = row.alerts[0]

  if (row.state === 'fixing') {
    const pull = fixPull(row)

    return pull === null ? '' : pullLine(pull)
  }

  if (row.state !== 'todo') {
    return said
  }

  if (row.blast !== null) {
    return blastLine(row.blast)
  }

  if (first === undefined) {
    return said
  }

  return card.kind === 'secret-scanning' ? '' : alertWhere(first)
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
  const failing = tab === 'open' && actions.fixChecks !== undefined ? failingPull(row) : null
  const clone = !row.cloned && !open && !actions.samples

  if (failing === null && !clone) {
    return null
  }

  return (
    <span data-row-controls className="inline-flex min-w-0 items-center gap-1.5">
      {failing !== null && (
        <span data-fix-checks className="inline-flex shrink-0 flex-col items-start">
          {actions.fixChecks?.(failing)}
        </span>
      )}
      {clone && <CloneIt repo={repo} actions={actions} />}
    </span>
  )
}

// RowFix is a row's own Fix… on a card of more than one row, where it means this repository
// first, under its card's ✦ Fix… in the agent's slot, as a row's verb (rowVerbClass): a card
// of one row, as every card of the Repo and Org orders is, has its own Fix… alone.
function RowFix({ card, row, actions }: { card: SecurityCard; row: SecurityRow; actions: SecurityActions }) {
  const repo = repoName(row)
  const fix = actions.onFix

  if (card.rows.length < 2 || fix === undefined || !fixable(row)) {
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
export function SecurityRowLine({ card, row, tab, cardMove, open, onToggle, actions }: SecurityRowLineProps) {
  const drawerId = useId()
  const repo = repoName(row)
  const line = contextLine(row.context, card.kind, row.stillWaiting, row.blast !== null)
  const said = rowSaid(card, row, line.text)
  // noAlert reports a row the clones alone raise where GitHub shows no alert at all, whose
  // state says something else: one to do, or that may already be fixed, says so itself.
  const noAlert = row.blast !== null && !['behind', 'maybe-fixed', 'todo'].includes(row.state)
  // pressedOverMenu is a press that began while a menu was open, which only closes it.
  const pressedOverMenu = useRef(false)
  // many reports a card of more than one row, whose rows each say what its card can't say
  // for all of them: their own state, session, and age.
  const many = card.rows.length > 1
  const sessions = many ? rowSessions(row, actions.sessions) : []

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if ((e.key === 'ArrowRight' && !open) || (e.key === 'ArrowLeft' && open)) {
      e.preventDefault()
      onToggle()

      return
    }

    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const toggles = rowToggles()
      const next = toggles[toggles.indexOf(e.currentTarget) + (e.key === 'ArrowDown' ? 1 : -1)]

      if (next !== undefined) {
        e.preventDefault()
        next.focus()
      }
    }
  }

  return (
    <li data-row={repo} data-open={open || undefined} className="group/row col-span-full grid grid-cols-subgrid">
      {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- the row's click is a pointer's shortcut for its chevron, which the keyboard and a screen reader reach */}
      <div
        data-row-line
        onMouseDown={() => {
          pressedOverMenu.current = menuOpen()
        }}
        onClick={(e) => {
          const closingMenu = pressedOverMenu.current

          pressedOverMenu.current = false

          if (!closingMenu && !selectingText() && !onAControl(e)) {
            onToggle()
          }
        }}
        className="col-span-full grid min-h-7.5 cursor-pointer grid-cols-subgrid items-center rounded-md py-0.5 pl-1.5 text-xs group-data-open/row:bg-raised/75 hover:bg-raised/60"
      >
        <span className="flex min-w-0 items-center gap-2.5">
          {many && <StateTag state={row.state} label={stateLabelOf(row)} />}
          <span className="inline-flex min-w-0 shrink items-center gap-1 text-control">
            <span className="truncate">
              <span className="text-muted">{row.owner}/</span>
              <span className="font-medium text-text">{row.name}</span>
            </span>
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
              <RelativeTime iso={row.newestAt} show={formatAgo} />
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
                onClick={onToggle}
                onKeyDown={onKeyDown}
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
}

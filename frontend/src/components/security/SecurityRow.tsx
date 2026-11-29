import { useId, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'

import { counted } from '../../lib/format'
import {
  alertWhere,
  bareVersion,
  blastLine,
  contextLine,
  noAlertTitle,
  repoName,
  rowAdminOnlyLine,
  secretFlags,
  secretSteps,
  severityLabels,
  type SecurityTab,
} from '../../lib/security'
import { fixable } from '../../lib/securityFix'
import { snoozeLength } from '../../lib/triage'
import { formatAgo, formatFull } from '../../lib/time'
import {
  openExternal,
  type AgentInfo,
  type SecurityAlert,
  type SecurityBlast,
  type SecurityCard,
  type SecurityContext,
  type SecurityPull,
  type SecurityRow,
  type SecurityTarget,
} from '../../platform'
import { tagClass } from '../card/CardParts'
import { ErrorText, ghostButtonClass, linkClass, smallButtonClass, smallIconButtonClass } from '../controls'
import { ChevronRightIcon, ExternalIcon, PinIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { SessionPill, SeverityChip, StateTag, ValidityChip } from './parts'

// SecurityActions are what a card and its rows do: the user's triage (snooze, dismiss,
// bring back), of a card or of alerts, each confirmed by the tab's toast with an Undo;
// opening a related pull request; cloning a pinned repository with no clone; the Fix
// dialog, whose button doesn't show while onFix is undefined; and Fix checks on a
// Dependabot pull request whose checks fail. While samples stand in for the user's alerts,
// nothing acts on their repositories: no Clone it, no Fix…, and no Fix checks.
export interface SecurityActions {
  agents: readonly Pick<AgentInfo, 'id' | 'name'>[]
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
  // onFix opens the Fix dialog for a card, the repository named ticked first.
  onFix?: ((card: SecurityCard, repo: string) => void) | undefined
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

// ContextItem is one thing happening about a row's alerts, in its drawer: the context's
// sentence and what follows it, the session's pill with Show in terminal, and the pull
// request's link.
function ContextItem({
  ctx,
  card,
  stillWaiting,
  clone,
  actions,
}: {
  ctx: SecurityContext
  card: SecurityCard
  stillWaiting: boolean
  // clone reports a row the clones alone raise, with no alert for GitHub to close.
  clone: boolean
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
      <SessionPill ctx={ctx} agents={actions.agents} />
      {ctx.pull !== null && (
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

// BlastItem is a row the clones alone raise, in its drawer: that GitHub raised no alert
// there (or closed it while the clone is behind), each go.mod that requires the package at
// a version the advisory covers, what was read, and the advisory's page.
function BlastItem({ blast, card, row }: { blast: SecurityBlast; card: SecurityCard; row: SecurityRow }) {
  const behind = row.state === 'behind'
  const url = card.advisory?.url ?? ''

  return (
    <div data-blast className="flex flex-col gap-1.5 rounded-md border border-border/70 px-2.5 py-2">
      <p className="text-text">
        {behind
          ? 'GitHub closed its alert here, but your clone still requires a version the advisory covers.'
          : 'GitHub raised no alert here, but your clone requires a version the advisory covers.'}
      </p>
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
        {row.read === 'disabled' && ' Dependabot alerts are off on this repository, so GitHub raises none here.'}
        {behind && ' Fetch the clone, and the next sweep clears this row.'}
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
  actions,
}: {
  id: string
  card: SecurityCard
  row: SecurityRow
  tab: SecurityTab
  actions: SecurityActions
}) {
  const repo = repoName(row)
  const resolve = [row.context, ...row.lines].some((c) => c.state === 'resolve')

  return (
    <div id={id} data-drawer className="ml-4 flex flex-col gap-2.5 border-l border-border py-2 pr-1 pl-3 text-xs">
      <ul aria-label={`What is happening about it on ${repo}`} className="flex flex-col gap-1.5">
        {[row.context, ...row.lines].map((ctx, i) => (
          <ContextItem
            key={`${ctx.state}-${String(i)}`}
            ctx={ctx}
            card={card}
            stillWaiting={row.stillWaiting}
            clone={row.blast !== null}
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
          <button
            type="button"
            onClick={() => {
              openExternal(row.alerts[0]?.url ?? '')
            }}
            className={smallButtonClass}
          >
            Resolve on GitHub
          </button>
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
  open: boolean
  onToggle: () => void
  actions: SecurityActions
}

// rowSaid is what a row says in a few words, never its state's name again: for one to do,
// where its alert is (none for a leaked secret, whose card's line says where it is), or, for
// a row the clones alone raise, what its clone requires; otherwise its context's words
// (said).
function rowSaid(card: SecurityCard, row: SecurityRow, said: string): string {
  const first = row.alerts[0]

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

// SecurityRowLine is one repository's row on a card, as the Worktrees view's rows are,
// unfolding into a drawer: its state's dot and name, its repository (pinned marked, Not
// cloned with Clone it, No alert for a row the clones alone raise), what is happening there
// in a few words ("Clone requires 0.30.0" for such a row to do), can't be read when its
// list's last read didn't list it, its newest alert's age, and the chevron, whose → and ←
// unfold and fold it and ↑ ↓ move between rows. A click anywhere on the row unfolds or folds
// it, as the Worktrees view's rows do, but on a control in it, after a drag across its text,
// or as it closes a menu; the keyboard reaches the same through the chevron.
export function SecurityRowLine({ card, row, tab, open, onToggle, actions }: SecurityRowLineProps) {
  const drawerId = useId()
  const repo = repoName(row)
  const line = contextLine(row.context, card.kind, row.stillWaiting, row.blast !== null)
  const said = rowSaid(card, row, line.text)
  // noAlert reports a row the clones alone raise where GitHub raised no alert at all.
  const noAlert = row.blast !== null && row.state !== 'behind'
  // pressedOverMenu is a press that began while a menu was open, which only closes it.
  const pressedOverMenu = useRef(false)
  const failing = tab === 'open' && actions.fixChecks !== undefined ? failingPull(row) : null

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
    <li data-row={repo} data-open={open || undefined} className="group flex flex-col">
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
        className="flex min-h-7.5 cursor-pointer items-center gap-2.5 rounded-md py-0.5 pr-0.5 pl-1.5 text-xs group-data-open:bg-raised/75 hover:bg-raised/60"
      >
        <StateTag state={row.state} />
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
        {noAlert && (
          <span title={noAlertTitle(row.read === 'disabled')} className={`${tagClass} text-warning`}>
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
        {card.rows.length > 1 && (
          <span data-row-controls className="inline-flex">
            <SessionPill ctx={row.context} agents={actions.agents} />
          </span>
        )}
        {!row.cloned && !open && !actions.samples && <CloneIt repo={repo} actions={actions} />}
        {failing !== null && (
          <span data-fix-checks data-row-controls className="inline-flex shrink-0 flex-col items-end">
            {actions.fixChecks?.(failing)}
          </span>
        )}
        {actions.onFix !== undefined && tab === 'open' && fixable(row) && (
          <button
            type="button"
            onClick={() => {
              actions.onFix?.(card, repo)
            }}
            className={ghostButtonClass}
          >
            Fix…
          </button>
        )}
        {row.newestAt !== '' && (
          <span className="shrink-0 text-muted tabular-nums" title={formatFull(row.newestAt)}>
            <RelativeTime iso={row.newestAt} show={formatAgo} />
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
      </div>
      {open && <Drawer id={drawerId} card={card} row={row} tab={tab} actions={actions} />}
    </li>
  )
}

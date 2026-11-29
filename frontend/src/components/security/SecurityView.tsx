import { lazy, Suspense, useEffect, useId, useRef, useState, type ReactNode } from 'react'

import { attempt } from '../../lib/call'
import { counted, formatCount } from '../../lib/format'
import {
  adminOnlyLine,
  capabilityLine,
  listLabels,
  listOf,
  sectionsOf,
  securityTabs,
  sortChoices,
  triageWords,
  unreadableLine,
  type SecurityTab,
} from '../../lib/security'
import { filterSecurity } from '../../lib/securityFilter'
import { fixCard, fixPrompts } from '../../lib/securityFix'
import { sessionsById } from '../../lib/securitySessions'
import { formatAgo, formatUntil } from '../../lib/time'
import type { SecurityState } from '../../lib/useSecurity'
import { useNowAs } from '../../lib/useNow'
import {
  checkSecurityNow,
  cloneRepository,
  dismissSecurity,
  restoreSecurity,
  setSecuritySortOrder,
  setSecurityWarningsHidden,
  snoozeSecurity,
  type AgentInfo,
  type AgentSession,
  type AlertDefaults,
  type Prompt,
  type SecurityPull,
  type SecuritySortOrder,
  type SecurityTarget,
  type SecurityView as View,
} from '../../platform'
import { BetaBadge } from '../BetaBadge'
import { CommandLine } from '../CommandLine'
import { ErrorText, quietButtonClass, Segmented, smallIconButtonClass } from '../controls'
import { HelpIcon, RefreshIcon, ShieldAlertIcon, ShieldCheckIcon, XIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { TabPanel, Tabs } from '../Tabs'
import { Toast, type ToastMessage } from '../Toast'
import { openPullWith, SecurityCardView } from './SecurityCard'
import { SecurityGuideDialog } from './SecurityGuide'
import type { SecurityActions } from './SecurityRow'

// SecurityRequest asks the tab to show a card, by its key, which App found from what asked
// (the menu bar's Security group, a banner, a pull request's chip), having opened its list;
// seq numbers the requests, so asking for the same card again shows it again.
export interface SecurityRequest {
  key: string
  seq: number
}

// highlightMs is how long a card asked for stays marked once it has scrolled into view.
const highlightMs = 4000

// FixDialog loads on the first Fix…, so the tab's own code stays small.
const FixDialog = lazy(() => import('./FixDialog'))

// Fixing is the card the Fix dialog is open on, by its key, the repository whose Fix…
// opened it, listed first, and the prompt its ▾ chose, 0 for its kind's default.
interface Fixing {
  key: string
  first: string
  promptId: number
}

// noAlertDefaults is no default prompt for any kind of alert, until the defaults load.
const noAlertDefaults: AlertDefaults = { dependabot: 0, codeScanning: 0, secretScanning: 0 }

export interface SecurityViewProps {
  security: SecurityState
  // tab is the list shown, which App keeps so the toolbar's field counts what it shows.
  tab: SecurityTab
  onTab: (tab: SecurityTab) => void
  // query is the toolbar's filter, and onClearQuery clears it.
  query: string
  onClearQuery: () => void
  request: SecurityRequest | null
  agents: readonly AgentInfo[]
  // sessions are the window's agent sessions, the list the inbox's cards follow
  // (useSessions), where the cards and rows find theirs by ID.
  sessions: readonly AgentSession[]
  // prompts are the prompt library's agent prompts, and alertDefaults each kind of alert's
  // default prompt, which a card's ▾ offers (null until they load).
  prompts: readonly Prompt[]
  alertDefaults: AlertDefaults | null
  snoozeDays: number
  toastSeconds: number
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // onShowItem opens an item of the inbox in its sheet, or its page when the inbox no
  // longer holds it.
  onShowItem: (itemId: number, url: string) => void
  // fixChecks is the inbox's Fix checks launch for a Dependabot pull request whose checks
  // fail, while the inbox holds it: "Fix checks on #12", or null when it can't be offered.
  fixChecks?: ((pull: SecurityPull) => ReactNode) | undefined
}

// SweepLine says how the sweep stands, in the tab's header: when it last read, Check now,
// and what held or stopped it.
function SweepLine({ security }: { security: SecurityState }) {
  const status = security.status
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState('')
  const held = useNowAs((now) =>
    status === null || status.heldUntil === ''
      ? ''
      : `REST reads wait for the budget, ${formatUntil(now, status.heldUntil)}`,
  )

  const check = () => {
    setChecking(true)
    setError('')
    void attempt(checkSecurityNow()).then((result) => {
      setChecking(false)

      if (!result.ok) {
        setError(result.error)
      }

      security.reload()
    })
  }

  const sweeping = checking || status?.sweeping === true

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted">
      {sweeping ? (
        <span className="inline-flex items-center gap-1.5">
          <Spinner className="size-3" />
          Checking…
        </span>
      ) : (
        status !== null &&
        status.sweptAt !== '' && (
          <span>
            Read <RelativeTime iso={status.sweptAt} show={formatAgo} />
          </span>
        )
      )}
      <button type="button" disabled={sweeping} onClick={check} className={quietButtonClass}>
        <RefreshIcon className="size-3" />
        Check now
      </button>
      {held !== '' && <span className="text-warning">{held}</span>}
      {status !== null && status.error !== '' && <span className="text-warning">{status.error}</span>}
      <ErrorText error={error} />
    </div>
  )
}

// Readability says what the sweep couldn't read, never as clean: each repository's list
// GitHub didn't list on the last read, and each kind turned off for want of a scope, with
// the command that grants it, each with a Hide that keeps it hidden on this Mac until what
// it says changes; a quiet "2 hidden · Show" that brings the hidden ones back; and, quietly,
// where secret scanning isn't read because GitHub shows it to admins alone. While sample
// alerts stand in (samples), nothing hides or shows: the warnings are the samples', and
// what is hidden the user's.
function Readability({ security, samples }: { security: SecurityState; samples: boolean }) {
  const status = security.status
  const [error, setError] = useState('')

  if (status === null) {
    return null
  }

  const shown = status.unreadable.filter((u) => !u.hidden)
  const scopes = status.scopes.filter((p) => !p.hidden)
  const hidden = [...status.unreadable, ...status.scopes].filter((w) => w.hidden).map((w) => w.key)
  const quiet = adminOnlyLine(status)

  const setHidden = (keys: string[], hide: boolean) => {
    setError('')
    void attempt(setSecurityWarningsHidden(keys, hide)).then((result) => {
      if (result.ok) {
        security.setStatus(result.data)
      } else {
        setError(result.error)
      }
    })
  }

  if (shown.length === 0 && scopes.length === 0 && hidden.length === 0 && quiet === '' && error === '') {
    return null
  }

  return (
    <div data-readability className="flex flex-col gap-1.5">
      {(shown.length > 0 || scopes.length > 0) && (
        <div className="flex flex-col gap-1.5 rounded-md border border-warning/45 bg-warning/5 px-3 py-2 text-xs">
          {shown.map((u) => (
            <p key={u.key} data-warning={u.key} className="flex items-start gap-2 text-warning">
              <span className="min-w-0 flex-1">{unreadableLine(u)}</span>
              {!samples && (
                <HideWarning
                  label={unreadableLine(u)}
                  onHide={() => {
                    setHidden([u.key], true)
                  }}
                />
              )}
            </p>
          ))}
          {scopes.map((p) => (
            <div key={p.key} data-warning={p.key} className="flex flex-col gap-1">
              <p className="flex items-start gap-2 text-muted">
                <span className="min-w-0 flex-1">Grant one of the scopes GitHub takes it with, then Check now:</span>
                {!samples && (
                  <HideWarning
                    label={`Grant a scope for ${listLabels[p.kind]}`}
                    onHide={() => {
                      setHidden([p.key], true)
                    }}
                  />
                )}
              </p>
              <CommandLine command={p.command} />
            </div>
          ))}
        </div>
      )}
      {hidden.length > 0 && !samples && (
        <p className="flex items-center gap-1.5 text-xs text-muted">
          <span>{formatCount(hidden.length)} hidden</span>
          <span aria-hidden="true">·</span>
          <button
            type="button"
            title="Show the warnings hidden on this Mac again"
            onClick={() => {
              setHidden(hidden, false)
            }}
            className={quietButtonClass}
          >
            Show
          </button>
        </p>
      )}
      {quiet !== '' && <p className="text-xs text-muted">{quiet}</p>}
      <ErrorText error={error} />
    </div>
  )
}

// HideWarning hides one warning on this Mac, until what it says changes.
function HideWarning({ label, onHide }: { label: string; onHide: () => void }) {
  return (
    <button
      type="button"
      aria-label={`Hide: ${label}`}
      title="Hide this on this Mac, until it changes"
      onClick={onHide}
      className={smallIconButtonClass}
    >
      <XIcon className="size-3" />
    </button>
  )
}

// Empty says a list holds nothing: on Open, "Nothing open" with what the sweeps can read
// and what the user set aside, never as clean when some repository can't be read, whose
// shield then warns, nor when GitHub shows some repository's secret scanning to its admins
// alone, whose shield is then muted; with a filter, that nothing matches.
function Empty({
  tab,
  filtered,
  security,
  view,
  onClearQuery,
}: {
  tab: SecurityTab
  filtered: boolean
  security: SecurityState
  view: View
  onClearQuery: () => void
}) {
  if (filtered) {
    return (
      <div role="status" className="flex flex-col items-center gap-2 py-16 text-center text-sm text-muted">
        <p>No alert matches the filter.</p>
        <button type="button" onClick={onClearQuery} className={quietButtonClass}>
          Clear the filter
        </button>
      </div>
    )
  }

  if (tab !== 'open') {
    return (
      <p role="status" className="py-16 text-center text-sm text-muted">
        {tab === 'snoozed' ? 'Nothing snoozed.' : 'Nothing dismissed.'}
      </p>
    )
  }

  const status = security.status
  const unreadable = (status?.unreadable.length ?? 0) > 0
  // adminOnly is secret scanning GitHub shows only to the admins of some repository: not a
  // problem to warn of, but nothing the sweep read, so never clean either.
  const adminOnly = !unreadable && (status?.adminOnly.length ?? 0) > 0
  const learned = status !== null && status.learned !== '' ? status.learned : capabilityLine(status)
  const aside = setAsideLine(view)

  return (
    <div role="status" className="flex flex-col items-center gap-2 px-6 py-16 text-center">
      <span data-icon={unreadable ? 'warning' : adminOnly ? 'partial' : 'clean'} className="inline-flex">
        {unreadable ? (
          <ShieldAlertIcon className="size-8 text-warning" />
        ) : adminOnly ? (
          <ShieldAlertIcon className="size-8 text-muted" />
        ) : (
          <ShieldCheckIcon className="size-8 text-success" />
        )}
      </span>
      <p className="text-body-lg font-semibold">
        {unreadable || adminOnly ? 'Nothing open that the sweep could read' : 'Nothing open'}
      </p>
      <p className="max-w-lg text-sm text-muted">{[learned, aside].filter((p) => p !== '').join(' ')}</p>
    </div>
  )
}

// setAsideLine says what the user set aside on this Mac, "1 snoozed, 10 dismissed on this
// Mac.", or "" for nothing.
function setAsideLine(view: View): string {
  const parts = [
    view.snoozed.length > 0 ? `${formatCount(view.snoozed.length)} snoozed` : '',
    view.dismissed.length > 0 ? `${formatCount(view.dismissed.length)} dismissed` : '',
  ].filter((p) => p !== '')

  return parts.length === 0 ? '' : `${parts.join(', ')} on this Mac.`
}

// useTriage runs the tab's triage: each change sets what Go answered as the view at once,
// and says so in a toast whose Undo brings it back; a refusal says why.
function useTriage(security: SecurityState) {
  const [toast, setToast] = useState<ToastMessage | null>(null)
  const seq = useRef(0)

  const say = (message: Omit<ToastMessage, 'id'>) => {
    seq.current += 1
    setToast({ ...message, id: seq.current })
  }

  const run = (call: Promise<View>, text: string, undo?: () => Promise<View>) => {
    void attempt(call).then((result) => {
      if (!result.ok) {
        say({ text: result.error, tone: 'error' })

        return
      }

      security.setView(result.data)
      say({
        text,
        ...(undo === undefined
          ? {}
          : {
              undo: () => {
                void attempt(undo()).then((back) => {
                  if (back.ok) {
                    security.setView(back.data)
                  } else {
                    say({ text: back.error, tone: 'error' })
                  }
                })
              },
            }),
      })
    })
  }

  return {
    toast,
    close: () => {
      setToast(null)
    },
    say,
    snooze: (targets: SecurityTarget[], name: string, days: number) => {
      run(snoozeSecurity(targets, days), triageWords('snooze', name, days), () => restoreSecurity(targets))
    },
    dismiss: (targets: SecurityTarget[], name: string) => {
      run(dismissSecurity(targets), triageWords('dismiss', name), () => restoreSecurity(targets))
    },
    restore: (targets: SecurityTarget[], name: string) => {
      run(restoreSecurity(targets), `Brought back ${name}`)
    },
  }
}

// SecurityView is the Security tab (Labs): its header, with the sweep's last read and
// Check now, How to read, and the order at its right (Level, Recent, Repo, Org, kept across
// launches, which Go orders); what the sweep couldn't read; the Open, Snoozed, and Dismissed
// lists, each counting its cards; and the list's sections, under quiet headings in the Repo
// and Org orders, narrowed by the toolbar's filter, which never reorders them. A card asked
// for elsewhere (the menu bar, a banner, a chip) scrolls into view, marked. It loads on its
// first visit, so the inbox's first paint never pays for it.
export default function SecurityView({
  security,
  tab,
  onTab,
  query,
  onClearQuery,
  request,
  agents,
  sessions,
  prompts,
  alertDefaults,
  snoozeDays,
  toastSeconds,
  cloneWhere,
  onShowItem,
  fixChecks,
}: SecurityViewProps) {
  const id = useId()
  const view = security.view
  const triage = useTriage(security)
  const [guide, setGuide] = useState(false)
  const [fixing, setFixing] = useState<Fixing | null>(null)
  const [orderError, setOrderError] = useState('')
  const listRef = useRef<HTMLDivElement>(null)
  // scrolled is the request last scrolled to, and faded the one whose mark has faded.
  const scrolled = useRef(0)
  const fade = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [faded, setFaded] = useState(0)
  // highlighted is the card a click elsewhere asked for, which App opened the list of,
  // marked until its mark fades.
  const highlighted = request !== null && request.seq !== faded ? request.key : ''

  // The card asked for scrolls into view once, as soon as its list shows it, and its mark
  // fades a little later; a refresh of the list never pulls it back.
  useEffect(() => {
    if (request === null || request.key === '' || scrolled.current === request.seq) {
      return
    }

    const card = listRef.current?.querySelector(`[data-card="${CSS.escape(request.key)}"]`)

    if (card === null || card === undefined) {
      return
    }

    scrolled.current = request.seq
    card.scrollIntoView({ block: 'center' })
    clearTimeout(fade.current)

    const seq = request.seq

    fade.current = setTimeout(() => {
      setFaded(seq)
    }, highlightMs)
  }, [request, tab, view])

  useEffect(
    () => () => {
      clearTimeout(fade.current)
    },
    [],
  )

  if (view === null) {
    return (
      <p role="status" className="p-4 text-sm text-muted">
        {security.error === '' ? 'Loading…' : `Could not read the Security tab: ${security.error}`}
      </p>
    )
  }

  const choose = (order: SecuritySortOrder) => {
    setOrderError('')
    void attempt(setSecuritySortOrder(order)).then((result) => {
      if (result.ok) {
        security.setView(result.data)
      } else {
        setOrderError(result.error)
      }
    })
  }

  const actions: SecurityActions = {
    agents,
    sessions: sessionsById(sessions),
    snoozeDays,
    cloneWhere,
    samples: view.samples,
    onSnooze: triage.snooze,
    onDismiss: triage.dismiss,
    onRestore: triage.restore,
    onOpenPull: openPullWith(onShowItem),
    onClone: async (repo) => {
      const result = await attempt(cloneRepository(repo))

      if (!result.ok) {
        return result.error
      }

      triage.say({
        text: result.data.found
          ? `${repo} is already cloned, in ${result.data.dir}`
          : `Cloned ${repo} into ${result.data.dir}`,
        tone: 'success',
      })

      return ''
    },
    // Fix… opens on sample alerts too, its dialog launching nothing; Fix checks stays off
    // them, since their repositories are samples.
    onFix: (card, repo, promptId = 0) => {
      setFixing({ key: card.key, first: repo, promptId })
    },
    fixPrompts: (kind) => fixPrompts(prompts, { kind }, alertDefaults ?? noAlertDefaults),
    fixChecks: view.samples ? undefined : fixChecks,
  }
  // fixed is the card the Fix dialog fixes, its repositories from every list, while it is
  // open and the view still holds the card.
  const fixed = fixing === null ? null : fixCard(view, fixing.key)

  const all = sectionsOf(view, tab)
  const filtered = filterSecurity(all, query)
  const sections = filtered?.sections ?? all
  const perRepo = view.order === 'repo' || view.order === 'org'
  const tabs = securityTabs.map((t) => {
    const n = listOf(view, t.id).length
    const shown = t.id === tab && filtered !== null

    return {
      value: t.id,
      label: t.label,
      count: shown ? `${formatCount(filtered.matches)} of ${formatCount(n)}` : n === 0 ? '' : formatCount(n),
      filtered: shown,
    }
  })

  return (
    <div className="flex h-full flex-col">
      <header className="flex flex-col gap-2 border-b border-border px-4 pt-3">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <h2 className="flex items-center gap-2 text-heading font-semibold">
            Security
            <BetaBadge />
          </h2>
          <SweepLine security={security} />
          <span className="ml-auto flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                setGuide(true)
              }}
              className={quietButtonClass}
            >
              <HelpIcon className="size-3" />
              How to read
            </button>
            <Segmented<SecuritySortOrder>
              label="Sort alerts by"
              size="sm"
              value={view.order}
              options={sortChoices}
              onChange={choose}
            />
          </span>
        </div>
        <ErrorText error={orderError} />
        <Readability security={security} samples={view.samples} />
        <Tabs
          baseId={id}
          label="Alerts"
          tabs={tabs}
          value={tab}
          onChange={onTab}
          className="flex shrink-0 items-end gap-1"
        />
      </header>
      <TabPanel baseId={id} value={tab} className="min-h-0 flex-1 overflow-y-auto px-4">
        <div ref={listRef} className="py-3">
          {sections.length === 0 ? (
            <Empty tab={tab} filtered={filtered !== null} security={security} view={view} onClearQuery={onClearQuery} />
          ) : (
            sections.map((section, i) => (
              <section
                key={`${section.heading}-${String(i)}`}
                aria-label={section.heading === '' ? (i === 0 ? 'Alerts' : 'More alerts') : section.heading}
                className="mb-4 flex flex-col gap-2"
              >
                {section.heading !== '' && (
                  <h3 className="sticky top-0 z-20 -mx-4 bg-background px-4 py-1.5 text-xs text-muted">
                    <span className="font-semibold text-text">{section.heading}</span>
                    {section.pinned && <span className="ml-1.5">· pinned</span>}
                    <span className="ml-1.5">· {counted(section.cards.length, 'card', 'cards')}</span>
                  </h3>
                )}
                <ul className="@container rounded-lg border border-border bg-surface">
                  {section.cards.map((card) => (
                    <SecurityCardView
                      key={`${card.key}@${card.rows[0]?.owner ?? ''}/${card.rows[0]?.name ?? ''}`}
                      card={card}
                      tab={tab}
                      actions={actions}
                      perRepo={perRepo && card.kind !== 'secret-scanning'}
                      highlighted={card.key === highlighted}
                    />
                  ))}
                </ul>
              </section>
            ))
          )}
        </div>
      </TabPanel>
      {fixing !== null && fixed !== null && (
        <Suspense fallback={null}>
          <FixDialog
            card={fixed}
            first={fixing.first}
            promptId={fixing.promptId}
            samples={view.samples}
            agents={agents}
            cloneWhere={cloneWhere}
            onClose={() => {
              setFixing(null)
            }}
            onReport={triage.say}
          />
        </Suspense>
      )}
      {guide && (
        <SecurityGuideDialog
          agents={agents}
          onClose={() => {
            setGuide(false)
          }}
        />
      )}
      <Toast toast={triage.toast} seconds={toastSeconds} onClose={triage.close} />
    </div>
  )
}

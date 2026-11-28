import { useEffect, useId, useRef, useState } from 'react'

import { attempt } from '../../lib/call'
import { counted, formatCount } from '../../lib/format'
import {
  capabilityLine,
  listOf,
  sectionsOf,
  securityTabs,
  sortChoices,
  triageWords,
  unreadableLine,
  type SecurityTab,
} from '../../lib/security'
import { filterSecurity } from '../../lib/securityFilter'
import { formatAgo, formatUntil } from '../../lib/time'
import type { SecurityState } from '../../lib/useSecurity'
import { useNowAs } from '../../lib/useNow'
import {
  checkSecurityNow,
  cloneRepository,
  dismissSecurity,
  restoreSecurity,
  setSecuritySortOrder,
  snoozeSecurity,
  type AgentInfo,
  type SecurityCard,
  type SecuritySortOrder,
  type SecurityTarget,
  type SecurityView as View,
} from '../../platform'
import { BetaBadge } from '../BetaBadge'
import { CommandLine } from '../CommandLine'
import { ErrorText, quietButtonClass, Segmented } from '../controls'
import { HelpIcon, RefreshIcon, ShieldCheckIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { TabPanel, Tabs } from '../Tabs'
import { Toast, type ToastMessage } from '../Toast'
import { openPullWith, SecurityCardView } from './SecurityCard'
import { SecurityGuideDialog } from './SecurityGuide'
import type { SecurityActions } from './SecurityRow'

// SecurityRequest asks the tab to show a card, by its key, which App found from what asked
// (the menu bar's Security group, a banner's page, a pull request's chip), having opened
// its list; seq numbers the requests, so asking for the same card again shows it again.
export interface SecurityRequest {
  key: string
  url: string
  seq: number
}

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
  snoozeDays: number
  toastSeconds: number
  // cloneWhere is where a new clone goes, the clone root, as in "~/projects".
  cloneWhere: string
  // onShowItem opens an item of the inbox in its sheet, or its page when the inbox no
  // longer holds it.
  onShowItem: (itemId: number, url: string) => void
  // onFix opens the Fix dialog; while undefined, no Fix… button shows.
  onFix?: ((card: SecurityCard, repo: string) => void) | undefined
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
// the command that grants it.
function Readability({ security }: { security: SecurityState }) {
  const status = security.status

  if (status === null || (status.unreadable.length === 0 && status.scopes.length === 0)) {
    return null
  }

  return (
    <div className="flex flex-col gap-1.5 rounded-md border border-warning/45 bg-warning/5 px-3 py-2 text-xs">
      {unreadableLine(status).map((line) => (
        <p key={line} className="text-warning">
          {line}
        </p>
      ))}
      {status.scopes.map((p) => (
        <div key={p.kind} className="flex flex-col gap-1">
          <p className="text-muted">Grant one of the scopes GitHub takes it with, then Check now:</p>
          <CommandLine command={p.command} />
        </div>
      ))}
    </div>
  )
}

// Empty says a list holds nothing: on Open, the capability sentence and "Nothing open",
// never as clean when some repository can't be read; with a filter, that nothing matches.
function Empty({
  tab,
  filtered,
  security,
  onClearQuery,
}: {
  tab: SecurityTab
  filtered: boolean
  security: SecurityState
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

  const unreadable = (security.status?.unreadable.length ?? 0) > 0

  return (
    <div role="status" className="flex flex-col items-center gap-2 px-6 py-16 text-center">
      <ShieldCheckIcon className="size-8 text-success" />
      <p className="text-body-lg font-semibold">
        {unreadable ? 'Nothing open that the sweep could read' : 'Nothing open'}
      </p>
      <p className="max-w-lg text-sm text-muted">{capabilityLine(security.status)}</p>
    </div>
  )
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
    snooze: (target: SecurityTarget, name: string, days: number) => {
      run(snoozeSecurity([target], days), triageWords('snooze', name, days), () => restoreSecurity([target]))
    },
    dismiss: (target: SecurityTarget, name: string) => {
      run(dismissSecurity([target]), triageWords('dismiss', name), () => restoreSecurity([target]))
    },
    restore: (target: SecurityTarget, name: string) => {
      run(restoreSecurity([target]), `Brought back ${name}`)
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
  snoozeDays,
  toastSeconds,
  cloneWhere,
  onShowItem,
  onFix,
}: SecurityViewProps) {
  const id = useId()
  const view = security.view
  const triage = useTriage(security)
  const [guide, setGuide] = useState(false)
  const [orderError, setOrderError] = useState('')
  const listRef = useRef<HTMLDivElement>(null)
  // highlighted is the card a click elsewhere asked for, which App opened the list of.
  const highlighted = request?.key ?? ''

  // The card asked for scrolls into view once its list shows it.
  useEffect(() => {
    if (highlighted === '') {
      return
    }

    listRef.current?.querySelector(`[data-card="${CSS.escape(highlighted)}"]`)?.scrollIntoView({ block: 'center' })
  }, [highlighted, request?.seq, tab, view])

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
    snoozeDays,
    cloneWhere,
    onSnooze: triage.snooze,
    onDismiss: triage.dismiss,
    onRestore: triage.restore,
    onOpenPull: openPullWith(onShowItem),
    onClone: async (repo) => {
      const result = await attempt(cloneRepository(repo))

      if (!result.ok) {
        return result.error
      }

      triage.say({ text: `Cloned ${repo} into ${result.data.dir}`, tone: 'success' })

      return ''
    },
    onFix,
  }

  const all = sectionsOf(view, tab)
  const filtered = filterSecurity(all, query)
  const sections = filtered?.sections ?? all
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
        <Readability security={security} />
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
            <Empty tab={tab} filtered={filtered !== null} security={security} onClearQuery={onClearQuery} />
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
                <ul className="flex flex-col gap-2">
                  {section.cards.map((card) => (
                    <SecurityCardView
                      key={`${card.key}@${card.rows[0]?.owner ?? ''}/${card.rows[0]?.name ?? ''}`}
                      card={card}
                      tab={tab}
                      actions={actions}
                      highlighted={card.key === highlighted}
                    />
                  ))}
                </ul>
              </section>
            ))
          )}
        </div>
      </TabPanel>
      {guide && (
        <SecurityGuideDialog
          onClose={() => {
            setGuide(false)
          }}
        />
      )}
      <Toast toast={triage.toast} seconds={toastSeconds} onClose={triage.close} />
    </div>
  )
}

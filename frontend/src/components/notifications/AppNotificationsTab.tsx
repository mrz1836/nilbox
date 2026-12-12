import { useState } from 'react'

import { formatCount } from '../../lib/format'
import { filterAppNotifications } from '../../lib/notificationFilter'
import { appTypeOrder, appTypes, filterEntries, type AppTypeID, type NotificationShow } from '../../lib/notifications'
import { useMutation } from '../../lib/useMutation'
import type { NotificationsState } from '../../lib/useNotifications'
import type { AppNotification } from '../../platform'
import { ConfirmDialog } from '../ConfirmDialog'
import { buttonClass, quietButtonClass, Segmented } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { CheckIcon, SlidersIcon, TrashIcon } from '../icons'
import { DayGroups } from './DayGroups'
import { EntryRow } from './EntryRow'
import { NoMatches, PageNote, Toolbar, type ElsewhereMatches } from './parts'

// showOptions and typeOptions are the tab's Show and Type, as the segmented controls offer
// them; Autopilot's type only while Autopilot (beta) is on, and the Security tab's only while
// Security alerts (beta) is.
const showOptions: readonly { value: NotificationShow; label: string }[] = [
  { value: 'new', label: 'New' },
  { value: 'history', label: 'History' },
]

// otherShow is the tab's other list, and what it is called.
const otherShow: Readonly<Record<NotificationShow, { show: NotificationShow; label: string }>> = {
  new: { show: 'history', label: 'History' },
  history: { show: 'new', label: 'New' },
}

const typeOptions = appTypeOrder.map((id) => ({ value: id, label: appTypes[id].label }))

// offeredTypes are the Type options with Autopilot's and the Security tab's while each is on.
function offeredTypes(autopilot: boolean, security: boolean) {
  return typeOptions.filter((o) => (autopilot || o.value !== 'autopilot') && (security || o.value !== 'security'))
}

export interface AppNotificationsTabProps {
  notifications: NotificationsState
  // show and type are the tab's Show and Type, which the window holds, so the toolbar's
  // field counts what the list shows; onShow and onType hear each choice.
  show: NotificationShow
  type: AppTypeID
  onShow: (show: NotificationShow) => void
  onType: (type: AppTypeID) => void
  // query is the toolbar's field, and onClearQuery empties it.
  query: string
  onClearQuery: () => void
  // onOpen opens an entry and marks it read; onSettings opens the notification settings.
  onOpen: (entry: AppNotification) => void
  onSettings: () => void
  // autopilot is Autopilot (beta), on unless it says off: off, Type offers no Autopilot,
  // and a choice of it lists every type; security is Security alerts (beta), the same way.
  autopilot?: boolean
  security?: boolean
}

// AppNotificationsTab is the Notifications page's tab of the app's own notifications,
// newest first, under a heading for each day, narrowed by Show, Type, and the toolbar's
// field. Show splits them in two, each entry in exactly one: New, the unread, which the bell
// and the tab count, and History, the read. A row opens its entry and marks it read, which
// moves it to History; while the pointer or the focus is on it, a row in New offers Done,
// which does the same, and one in History Mark unread, which moves it back to New and the
// bell. Mark all done (New) marks every entry read; Clear history (History) forgets every
// read one, after asking. New with nothing in it is the nil state, with a way to History.
export function AppNotificationsTab({
  notifications,
  show,
  type: chosen,
  onShow,
  onType,
  query,
  onClearQuery,
  onOpen,
  onSettings,
  autopilot = true,
  security = true,
}: AppNotificationsTabProps) {
  const type = (!autopilot && chosen === 'autopilot') || (!security && chosen === 'security') ? 'all' : chosen
  const { log, error, markRead, markUnread, markAllRead, markError, clear } = notifications
  const [asking, setAsking] = useState(false)
  const clearing = useMutation(clear)
  const history = show === 'history'
  const listed = filterEntries(log.items, show, type)
  const matched = filterAppNotifications(listed, query)
  const shown = matched ?? listed
  // read is how many entries History holds, of every type, which Clear history forgets.
  const read = log.items.length - log.unread

  const clearHistory = () => {
    setAsking(false)
    void clearing.run()
  }

  // elsewhere is what the toolbar's field matches in the tab's other list, of the same type,
  // when it matches nothing in this one, or undefined when it matches nothing there either.
  const elsewhere = (): ElsewhereMatches | undefined => {
    const other = otherShow[show]
    const found = filterAppNotifications(filterEntries(log.items, other.show, type), query)?.length ?? 0

    if (found === 0) {
      return undefined
    }

    return {
      text: `${formatCount(found)} in ${other.label}`,
      label: found === 1 ? 'Show it' : 'Show them',
      onShow: () => {
        onShow(other.show)
      },
    }
  }

  // empty says why the list is empty: no notifications at all, a filter that matches
  // nothing here (and what it matches in the other list), nothing new (the nil state), no
  // history yet, or nothing of the type.
  const empty = () => {
    if (log.items.length === 0 && !history) {
      return (
        <PageNote title="No notifications yet">
          New review requests, assignments, snoozes that end early, releases, and failed runs show up here.
        </PageNote>
      )
    }

    if (matched !== null) {
      return <NoMatches onClear={onClearQuery} elsewhere={elsewhere()} />
    }

    if (history && read === 0) {
      return <PageNote title="No history yet">Notifications you open or mark done move here.</PageNote>
    }

    if (!history && type === 'all') {
      return (
        <PageNote title="You’re all caught up">
          <button
            type="button"
            onClick={() => {
              onShow('history')
            }}
            className={`mt-2 ${buttonClass}`}
          >
            Show history
          </button>
        </PageNote>
      )
    }

    return <PageNote title={appTypes[type].none} />
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <Toolbar>
        <Segmented label="Show" size="sm" value={show} options={showOptions} onChange={onShow} />
        <Segmented label="Type" size="sm" value={type} options={offeredTypes(autopilot, security)} onChange={onType} />
        <span className="ml-auto flex items-center gap-1">
          {!history && log.unread > 0 && (
            <button type="button" onClick={markAllRead} className={quietButtonClass}>
              <CheckIcon className="size-3.5" />
              Mark all done
            </button>
          )}
          {history && (
            <button
              type="button"
              disabled={clearing.pending || read === 0}
              onClick={() => {
                setAsking(true)
              }}
              className={quietButtonClass}
            >
              <TrashIcon className="size-3.5" />
              Clear history
            </button>
          )}
        </span>
      </Toolbar>
      <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-4">
        {error !== '' && <ErrorBanner className="mx-2 mt-3">Could not load the notifications: {error}</ErrorBanner>}
        {markError !== '' && <ErrorBanner className="mx-2 mt-3">Could not mark them: {markError}</ErrorBanner>}
        {clearing.error !== '' && (
          <ErrorBanner className="mx-2 mt-3">Could not clear the history: {clearing.error}</ErrorBanner>
        )}
        {shown.length === 0 ? (
          empty()
        ) : (
          <DayGroups
            items={shown}
            when={(entry) => entry.createdAt}
            render={(entry) => (
              <EntryRow
                key={entry.id}
                entry={entry}
                onOpen={() => {
                  onOpen(entry)
                }}
                onDone={() => {
                  markRead([entry.id])
                }}
                onUnread={() => {
                  markUnread([entry.id])
                }}
              />
            )}
          />
        )}
        <p className="mt-4 flex items-center justify-center gap-2 px-3 text-xs text-muted">
          {history && (
            <>
              Keeps your latest {formatCount(1000)} notifications
              <span aria-hidden="true">·</span>
            </>
          )}
          <button type="button" onClick={onSettings} className={quietButtonClass}>
            <SlidersIcon className="size-3.5" />
            Notification settings
          </button>
        </p>
      </div>
      {asking && (
        <ConfirmDialog
          title="Clear the notification history?"
          confirmLabel="Clear history"
          onConfirm={clearHistory}
          onCancel={() => {
            setAsking(false)
          }}
        >
          This forgets every read notification; unread ones, banners and settings stay.
        </ConfirmDialog>
      )}
    </div>
  )
}

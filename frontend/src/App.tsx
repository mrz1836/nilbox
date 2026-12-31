import {
  Activity,
  lazy,
  Suspense,
  useDeferredValue,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useReducer,
  useRef,
  useState,
} from 'react'

import { AppHeader, type View } from './components/AppHeader'
import { AutopilotRowsContext } from './components/autopilot/AutopilotChip'
import { FixesContext } from './components/card/FixChip'
import { SecurityChipsContext } from './components/card/SecurityChip'
import type { SecurityRequest } from './components/security/SecurityView'
import { AutopilotMenuContext, useRoutineMenu } from './components/autopilot/RoutineMenu'
import type { RowsKit } from './components/autopilot/WatchingList'
import { DataResetNotice } from './components/DataResetNotice'
import { ErrorBanner } from './components/ErrorBanner'
import { MoveDialog } from './components/MoveDialog'
import { UpdateBanner } from './components/UpdateBanner'
import { UpdateRestartDialog } from './components/UpdateRestartDialog'
import { InboxView, type Reveal } from './components/InboxView'
import { EndedTogetherAsk, EndedTogetherDialog } from './components/launchDialogs'
import { LaunchControls, type LaunchPlace } from './components/LaunchControls'
import { QuitDialog } from './components/QuitDialog'
import type { PromptRequest } from './components/PromptsView'
import type { SearchFieldProps } from './components/SearchField'
import type { SettingsSection } from './components/SettingsView'
import { defaultToastSeconds, Toast, ToastQueue, type ToastMessage } from './components/Toast'
import { activityTarget, autopilotBadge, type AutopilotRequest } from './lib/autopilot'
import { attempt, logFailure, serial } from './lib/call'
import type { RunRow, RunRows } from './lib/failedRuns'
import { filterInbox, inboxItems, inboxSpec, inboxSuggestions } from './lib/inboxFilter'
import { isFindKey, isTyping, useKeyDown } from './lib/keys'
import { bulkToastText, filterThreads } from './lib/githubThreads'
import { cloneWhere } from './lib/locations'
import {
  appNotificationSuggestions,
  filterAppNotifications,
  filterGitHubThreads,
  githubNotificationSuggestions,
  notificationSpec,
} from './lib/notificationFilter'
import { addFilterValue, filterValues, fold, removeFilterValue, toggleFilter, type QuerySpec } from './lib/query'
import {
  bannerEntry,
  bannerOpens,
  filterEntries,
  opensAutopilot,
  opensBudget,
  opensRun,
  opensSecurity,
  opensUpdate,
  startLists,
  type NotificationLists,
} from './lib/notifications'
import type { ReleaseRequest } from './lib/release'
import { findCard, findCardByURL, SecurityFilterText, securitySpec, type SecurityTab } from './lib/securityTab'
import { useSecurity, useSecurityChips } from './lib/useSecurity'
import { useFixes } from './lib/useFixes'
import type { RunRequest } from './lib/scriptRuns'
import { foundToolsText, scriptsBadge, showsScripts } from './lib/scriptsTab'
import { itemWorktrees } from './lib/itemWorktrees'
import { runningSession, sessionsOf } from './lib/sessions'
import { useGitHubThreads } from './lib/useGitHubThreads'
import { useServiceStatus } from './lib/useServiceStatus'
import { useSessions } from './lib/useSessions'
import { defaultHiddenLabels, HiddenLabelsContext, labelMatcher } from './lib/labels'
import { CardPrefsContext, defaultCardPrefs, type CardPrefs } from './lib/cardPrefs'
import { CelebrationsContext, defaultCelebrations } from './lib/celebrations'
import type { IgnoredWorkflows } from './lib/ignoredWorkflows'
import { CardPicturesContext, useCardPictures } from './lib/pictures'
import { agentName, type LaunchOptions } from './lib/launch'
import { offersProjects } from './lib/projects'
import { useTextSize } from './lib/textSize'
import { defaultSnoozeDays, findItem } from './lib/triage'
import { useAutopilot, useAutopilotChips, useAutopilotUpcoming } from './lib/useAutopilot'
import { useCollapsedSections } from './lib/useCollapsedSections'
import { useBudget } from './lib/useBudget'
import { useInbox } from './lib/useInbox'
import { useInboxOrder } from './lib/useInboxOrder'
import { useIntegrations } from './lib/useIntegrations'
import { useScriptRuns } from './lib/useScriptRuns'
import { SettingsQueue } from './lib/useSettingsSave'
import { useSetup, type SetupControl } from './lib/useSetup'
import { useIssueDrafts } from './lib/issueDrafts'
import { useReviewDrafts } from './lib/reviewDrafts'
import { useLaunchConfig } from './lib/useLaunchConfig'
import { useNotifications } from './lib/useNotifications'
import { useOn } from './lib/useOn'
import { useQuery } from './lib/useQuery'
import { useTheme } from './lib/useTheme'
import { useToolUpdates } from './lib/useToolUpdates'
import { useTriage } from './lib/useTriage'
import { releasePageOf, unsentSheets } from './lib/update'
import { watchSessionWith } from './lib/watchSession'
import { useRestartToUpdate, useUpdate, useUpdateControl } from './lib/useUpdate'
import { filterWorktrees, worktreeSpec, worktreeSuggestions } from './lib/worktreeFilter'
import type { Summary } from './lib/worktreeSummary'
import {
  ackUpdated,
  focusSession,
  getAppInfo,
  getScriptRun,
  getSettings,
  lastWorktreeSweep,
  openExternal,
  securityCards,
  setNotificationsTab,
  setSecurityLens,
  setIgnoredWorkflows,
  setProjectsTipDismissed,
  setReviewTab,
  setConversationOrder,
  setIntegrationsAnnounced,
  setScriptsLastPage,
  setScriptsLastRepo,
  setScriptsSectionOpen,
  setShowRuns,
  setReleaseSort,
  setDepsSort,
  type AfterMerge,
  type AgentID,
  type AgentSession,
  type AppNotification,
  type AutopilotTarget,
  type GitHubBulkDone,
  type SecurityChipInfo,
  type SecurityPull,
  type SecurityView,
  type IntegrationTools,
  type InboxSnapshot,
  type LinkedItem,
  type NotificationsTab,
  type RemoveResult,
  type Settings,
  type SweepReport,
  type UpdateStatus,
  type WorktreesSnapshot,
} from './platform'

// The pages besides the inbox load on their first visit, so the code the window runs
// before its first paint is the inbox's alone. The inbox itself is never behind a lazy
// boundary: main.tsx reports the first paint once it has rendered.
const NotificationsView = lazy(() => import('./components/notifications/NotificationsView'))
// The dialog that fixes a failed workflow run loads on the first Fix.
const FailedRunDialog = lazy(() => import('./components/notifications/FailedRunDialog'))
const AutopilotView = lazy(() => import('./components/autopilot/AutopilotView'))
const PromptsView = lazy(() => import('./components/PromptsView').then((m) => ({ default: m.PromptsView })))
const ScriptsView = lazy(() => import('./components/scripts/ScriptsView'))
const SettingsView = lazy(() => import('./components/SettingsView').then((m) => ({ default: m.SettingsView })))
const WorktreesView = lazy(() => import('./components/WorktreesView').then((m) => ({ default: m.WorktreesView })))
// The Security tab (Labs) loads on its first visit too, so a window that never opens it
// never pays for it.
const SecurityView = lazy(() => import('./components/security/SecurityView'))

// noAgentSessions is the Security tab's sessions before the list loads, shared so it stays
// the same array.
const noAgentSessions: readonly AgentSession[] = []

// The first-run setup loads only when it shows, so a window opening on the inbox never
// pays for it.
const SetupView = lazy(() => import('./components/setup/SetupView'))
// The card guide loads on its first opening, from the inbox or Settings → Cards, so the
// inbox's first paint never pays for it.
const CardGuideDialog = lazy(() =>
  import('./components/card/CardGuideDialog').then((m) => ({ default: m.CardGuideDialog })),
)
// The strip that offers a tool's newer release says something only once one is out, so its
// code, and the Replace dialog's, loads as the window first renders, apart from the first
// paint, with nothing in its place until it has; its live region is mounted from then on.
const ToolUpdateBanner = lazy(() =>
  import('./components/ToolUpdateBanner').then((m) => ({ default: m.ToolUpdateBanner })),
)
// The settings' index, the words Find a setting searches, loads on its own as well: the
// toolbar counts its matches only on the Settings page, which loads it with its own code
// on its first visit, so the inbox's first paint never pays for it.
const loadSettingsIndex = () => import('./lib/settingsIndex')
// The Security tab's filter, which the toolbar counts and suggests with in either lens, loads
// on its own the same way: the tab imports it with its own code.
const loadSecurityFilter = () => import('./lib/securityFilter')

// useLoaded is what load loads, null until it has, which the window starts once it has
// painted, long before the page that needs it can show. A load that fails leaves the
// toolbar without a count or suggestions; the page imports the module itself.
function useLoaded<T>(load: () => Promise<T>): T | null {
  const [loaded, setLoaded] = useState<T | null>(null)

  useEffect(() => {
    load().then(setLoaded, () => undefined)
  }, [load])

  return loaded
}

// SetupCover stands over the window while the setup's code loads, opaque, so the inbox
// never shows through before the setup's first frame.
function SetupCover() {
  return <div aria-hidden="true" data-testid="setup-cover" className="fixed inset-0 z-[55] bg-background" />
}

// PageLoading stands in for a page while its code loads, the first time it opens.
function PageLoading() {
  return (
    <p role="status" className="p-4 text-sm text-muted">
      Loading…
    </p>
  )
}

// inboxKey is the part of the settings the stored inbox shows (internal/inbox's
// settingsKey): the trusted bots decide each card's trust, the sensitive-file settings what
// each card points out, the ignored workflows which held runs each card counts, and the
// auto-merge bots whether a pull request's card names one that approved it.
function inboxKey(settings: Settings): string {
  return JSON.stringify([
    settings.trustedBots,
    settings.sensitiveFiles,
    settings.ignoredWorkflows,
    settings.mergeBotsOn,
    settings.mergeBots,
  ])
}

// cleanedToast tells what an automatic sweep cleaned up, in the background: it waits for a
// toast that answers a click.
function cleanedToast(seq: number, cleaned: readonly RemoveResult[]): ToastMessage {
  const n = cleaned.length

  return {
    background: true,
    id: seq,
    text: n === 1 ? 'Cleaned up a finished worktree' : `Cleaned up ${String(n)} finished worktrees`,
    detail: cleaned.map((r) => (r.item === '' ? r.displayPath : r.item)).join(', '),
  }
}

// useWorktreeSweeps follows the automatic worktree cleanup: how many linked worktrees are
// on disk and how many of them are done on GitHub, the latest sweep that changed
// something (so an open Worktrees view lists again), and a toast for each sweep that
// removed a worktree.
function useWorktreeSweeps() {
  const sweep = useQuery(() => lastWorktreeSweep(), [], { log: 'could not read the latest worktree sweep' })

  useOn('worktrees:updated', () => {
    void sweep.refetch()
  })

  const [counts, setCounts] = useState({ count: 0, attention: 0 })
  // reported is the latest sweep reported, so each one is reported once.
  const [reported, setReported] = useState<SweepReport | null>(null)
  const [toast, setToast] = useState<ToastMessage | null>(null)
  const report = sweep.data

  if (report !== undefined && report.seq > (reported?.seq ?? 0)) {
    setReported(report)
    setCounts({ count: report.worktreeCount, attention: report.leftover })

    if (report.cleaned.length > 0) {
      setToast(cleanedToast(report.seq, report.cleaned))
    }
  }

  // snapshot is the Worktrees view's latest listing, which the inbox's rows read their
  // worktrees from; null until the view has listed. Nothing lists for the inbox alone.
  const [snapshot, setSnapshot] = useState<WorktreesSnapshot | null>(null)

  // listed counts from a listing of the Worktrees view, which sees the same worktrees.
  const listed = (snapshot: WorktreesSnapshot) => {
    setSnapshot(snapshot)
    setCounts({ count: snapshot.worktreeCount, attention: snapshot.finishedCount + snapshot.reviewCount })
  }

  const closeToast = () => {
    setToast(null)
  }

  return { ...counts, seq: reported?.seq ?? 0, toast, listed, closeToast, snapshot }
}

// BannerClick is what a clicked banner names: the notification it stands for, which is
// marked read, and its item, page, run, or what it opens in the Autopilot tab.
interface BannerClick {
  notificationId: number
  itemId: number
  url: string
  runId: number
  autopilot: AutopilotTarget
}

// useReveal shows an item in the inbox when asked: by the menu bar, a notification, or an
// entry in the notification history. An item no longer in the inbox opens on GitHub
// instead. show opens the inbox at the item, so reveal is the request the inbox view
// follows; clear drops it once another view opens. A notification about a run, as a
// failed run's banner is, opens the run with openRun instead, and one about a new version
// of the app, whose banner names nothing but itself, shows the update's banner with
// openUpdate. One about an API budget draining, whose banner names nothing but itself
// too, opens the API budget's panel with openBudget. One of Autopilot's, or a row of the
// menu bar's Autopilot group, opens what it names in the Autopilot tab with openAutopilot.
// A row of the menu bar's Security group, or a banner of one of the Security tab's kinds,
// opens its card in the Security tab with openSecurity, by the card's key the row or the
// notification names, or the alert's page; a banner that sums up many opens the tab.
// A clicked banner names the notification it
// stands for, which markBanner marks read first, and opens what that entry opens, by its
// kind (entryOf looks it up in the log), or by what the banner names when the log doesn't
// hold it. While held, as the first-run setup holds the window, a request is let go.
function useReveal(
  snapshot: InboxSnapshot | null,
  openInbox: () => void,
  openRun: (id: number, started: string) => void,
  openUpdate: () => void,
  openBudget: () => void,
  openAutopilot: (target: AutopilotTarget) => void,
  openSecurity: (key: string, url: string) => void,
  markBanner: (click: BannerClick) => void,
  entryOf: (id: number) => AppNotification | undefined,
  held: boolean,
) {
  const [reveal, setReveal] = useState<Reveal | null>(null)
  // requests numbers the requests, so asking for the same item again shows it again.
  const requests = useRef(0)

  const show = (itemId: number, url: string) => {
    if (itemId > 0 && snapshot !== null && findItem(snapshot, itemId) !== undefined) {
      requests.current += 1
      openInbox()
      setReveal({ id: itemId, seq: requests.current })

      return
    }

    if (url !== '') {
      openExternal(url)
    }
  }

  // The menu bar's request is read against the inbox as shown when it arrives.
  useOn('inbox:reveal', ({ itemId, url, runId, runStarted, notificationId, autopilot, security }) => {
    if (held) {
      return
    }

    if (security !== '') {
      openSecurity(security, url)

      return
    }

    const click: BannerClick = { notificationId, itemId, url, runId, autopilot }
    const named = click.notificationId > 0

    if (named) {
      markBanner(click)
    }

    switch (bannerOpens(named ? entryOf(click.notificationId) : undefined, click, named)) {
      case 'run':
        openRun(click.runId, runStarted)
        break
      case 'update':
        openUpdate()
        break
      case 'budget':
        openBudget()
        break
      case 'autopilot':
        openAutopilot(click.autopilot)
        break
      case 'security':
        openSecurity(entryOf(click.notificationId)?.securityCard ?? '', click.url)
        break
      case 'item':
        show(click.itemId, click.url)
        break
    }
  })

  const clear = () => {
    setReveal(null)
  }

  return { reveal, show, clear }
}

// useFoundTools announces the Scripts tab once, as it first appears because a tool was
// found: shown is whether the tab shows, and ready whether that is known yet (the tools
// and the settings have loaded). A tab already showing when that is first known was
// announced before, so only a tab that appears while the window is open is announced, and
// only once while it is; announcedBefore, the stored integrations.announced, says it was
// announced at a past start, so it never is again. announced says the toast showed, which
// the window then stores.
function useFoundTools(tools: IntegrationTools | null, shown: boolean, ready: boolean, announcedBefore: boolean) {
  // was is whether the tab showed when last looked at, or null until it is known.
  const [was, setWas] = useState<boolean | null>(null)
  const [announced, setAnnounced] = useState(false)
  const [toast, setToast] = useState<ToastMessage | null>(null)

  if (ready && was !== shown) {
    setWas(shown)

    const text = foundToolsText(tools)

    if (was === false && shown && !announced && !announcedBefore && text !== '') {
      setAnnounced(true)
      setToast({ id: 0, text, tone: 'success', background: true })
    }
  }

  const close = () => {
    setToast(null)
  }

  return { toast, close, announced }
}

// useBulkDoneToast says, in the background, from any page, when a bulk mark of the user's
// GitHub notifications (Mark all done) that the window saw running finishes: "Marked 1,180
// notifications done on GitHub", with how many couldn't be. One the user stopped says so
// in its band alone, and one already over when the window opened says nothing.
function useBulkDoneToast(bulk: GitHubBulkDone | null) {
  // running is the job last seen running, by when it started, or ''.
  const [running, setRunning] = useState('')
  const [toast, setToast] = useState<ToastMessage | null>(null)

  if (bulk !== null && bulk.running && running !== bulk.startedAt) {
    setRunning(bulk.startedAt)
  }

  if (bulk !== null && !bulk.running && running !== '') {
    setRunning('')

    if (running === bulk.startedAt && !bulk.stopped) {
      const { text, detail } = bulkToastText(bulk)

      // Its id is the job's own, apart from every other toast's.
      setToast({
        id: -Date.parse(bulk.startedAt),
        text,
        tone: bulk.failed > 0 ? 'warning' : 'success',
        background: true,
        ...(detail === '' ? {} : { detail }),
      })
    }
  }

  const close = () => {
    setToast(null)
  }

  return { toast, close }
}

// updatedToastId is the id of the toast that says the app updated, apart from every other
// toast's.
const updatedToastId = Number.MIN_SAFE_INTEGER

// useUpdatedToast says once, as the window opens on the version an update installed,
// "Updated to 0.3.0", with What's new, and then tells the update it was said (AckUpdated),
// so no later start says it again. While held, as the first-run setup holds the window, it
// waits, so the toast is never said where it can't be seen.
function useUpdatedToast(status: UpdateStatus | null, held: boolean) {
  // told is the version said, and page its release page, while the toast shows.
  const [told, setTold] = useState('')
  const [shown, setShown] = useState<{ version: string; page: string } | null>(null)
  const version = status?.justUpdated ?? ''

  if (!held && status !== null && version !== '' && version !== told) {
    setTold(version)
    setShown({ version, page: releasePageOf(status.releaseUrl, version) })
  }

  useEffect(() => {
    if (told === '') {
      return
    }

    logFailure(ackUpdated(), 'could not record that the update was said:')
  }, [told])

  const close = () => {
    setShown(null)
  }

  const toast: ToastMessage | null =
    shown === null
      ? null
      : {
          id: updatedToastId,
          background: true,
          text: `Updated to ${shown.version}`,
          tone: 'success',
          action: {
            label: 'What’s new',
            onClick: () => {
              openExternal(shown.page)
              close()
            },
          },
        }

  return { toast, close }
}

// SearchView is a page the toolbar's field filters; Prompts searches in its own sidebar,
// Scripts in each of its pages, and Autopilot by its Activity's filters.
type SearchView = Exclude<View, 'prompts' | 'scripts' | 'autopilot'>

// searches reports a page the toolbar's field filters.
function searches(view: View): view is SearchView {
  return view !== 'prompts' && view !== 'scripts' && view !== 'autopilot'
}

// placeholders say what the field does on each page.
const placeholders: Readonly<Record<SearchView, string>> = {
  inbox: 'Filter inbox',
  notifications: 'Filter notifications',
  security: 'Filter alerts',
  worktrees: 'Filter worktrees',
  settings: 'Find a setting',
}

// Nav is where the window is: the page it shows, and the pages visited so far, each of
// which stays mounted once visited; where closing the settings goes back to; the section
// the settings open at, with a count of their openings, so each opening turns to its
// section; whether the Worktrees view opens at its recently cleaned-up list, as a
// cleanup toast's View asks; the Notifications page's tab, once the user or a quick
// view's View all chose one (null opens it on the tab the settings remember), and each of
// its tabs' Show and Type; and each page's query in the toolbar's field. The queries last
// only as long as the window: a filter that came back after a relaunch would make items
// look lost.
interface Nav {
  view: View
  visited: ReadonlySet<View>
  returnView: View
  settingsSection: SettingsSection
  settingsOpened: number
  historyFocus: boolean
  notificationsTab: NotificationsTab | null
  notificationLists: NotificationLists
  queries: Readonly<Record<SearchView, string>>
}

type NavAction =
  | { type: 'show'; view: View }
  | { type: 'settings'; section: SettingsSection }
  | { type: 'closeSettings' }
  | { type: 'cleanups' }
  | { type: 'reveal' }
  | { type: 'search'; view: SearchView; query: string }
  | { type: 'filterBy'; view: 'inbox' | 'security'; key: string; value: string }
  | { type: 'setFilter'; view: 'inbox' | 'security'; key: string; value: string; negated: boolean }
  | { type: 'notifications'; tab: NotificationsTab; viewAll?: boolean }
  | { type: 'notificationLists'; lists: NotificationLists }

const startNav: Nav = {
  view: 'inbox',
  visited: new Set(['inbox']),
  returnView: 'inbox',
  settingsSection: 'account',
  settingsOpened: 0,
  historyFocus: false,
  notificationsTab: null,
  notificationLists: startLists,
  queries: { inbox: '', notifications: '', security: '', worktrees: '', settings: '' },
}

// visit shows a page, with any other change to where the window is. Leaving the settings,
// by any way out, forgets what was being found there.
function visit(nav: Nav, view: View, change: Partial<Nav> = {}): Nav {
  const visited = nav.visited.has(view) ? nav.visited : new Set([...nav.visited, view])
  const next = { ...nav, ...change, view, visited }

  return nav.view === 'settings' && view !== 'settings' && next.queries.settings !== ''
    ? { ...next, queries: { ...next.queries, settings: '' } }
    : next
}

// search sets one page's query.
function search(nav: Nav, view: SearchView, query: string): Nav {
  return nav.queries[view] === query ? nav : { ...nav, queries: { ...nav.queries, [view]: query } }
}

// navigate moves the window: show opens a page (and drops the cleaned-up list's focus);
// settings opens the settings at a section, remembering the page to go back to, unless
// they are open already; closeSettings goes back; cleanups opens the Worktrees view at
// its recently cleaned-up list; reveal opens the inbox unfiltered, so the item asked for
// is surely in it; search sets a page's query; filterBy adds a filter to the inbox's or
// the Security tab's query, or takes it away; setFilter adds one value to a key's filters
// there (excluding ones with negated), or takes it out where the query has it, as the
// Security tab's tiles and switches do; notifications opens the Notifications page on a tab, as
// choosing a tab there does, or as View all does (viewAll), which also sets that tab's Show
// back to where it starts, so the list shown is the one the quick view's count counts; and
// notificationLists sets its tabs' Show and Type. filterBy and setFilter edit the query as
// typed, never the page's deferred one, so no keystroke is lost.
function navigate(nav: Nav, action: NavAction): Nav {
  const specOf = (view: 'inbox' | 'security'): QuerySpec => (view === 'inbox' ? inboxSpec : securitySpec)

  switch (action.type) {
    case 'show':
      return visit(nav, action.view, { historyFocus: false })
    case 'settings':
      return nav.view === 'settings'
        ? nav
        : visit(nav, 'settings', {
            returnView: nav.view,
            settingsSection: action.section,
            settingsOpened: nav.settingsOpened + 1,
          })
    case 'closeSettings':
      return visit(nav, nav.returnView)
    case 'cleanups':
      return visit(nav, 'worktrees', { historyFocus: true })
    case 'reveal':
      return visit(search(nav, 'inbox', ''), 'inbox', { historyFocus: false })
    case 'search':
      return search(nav, action.view, action.query)
    case 'filterBy':
      return search(
        nav,
        action.view,
        toggleFilter(nav.queries[action.view], action.key, action.value, specOf(action.view)),
      )
    case 'setFilter': {
      const { view, key, value, negated } = action
      const src = nav.queries[view]
      const write = filterValues(src, key, specOf(view), negated).includes(fold(value))
        ? removeFilterValue
        : addFilterValue

      return search(nav, view, write(src, key, value, specOf(view), negated))
    }
    case 'notifications':
      return visit(nav, 'notifications', {
        notificationsTab: action.tab,
        historyFocus: false,
        ...(action.viewAll === true && { notificationLists: startShow(nav.notificationLists, action.tab) }),
      })
    case 'notificationLists':
      return { ...nav, notificationLists: action.lists }
  }
}

// startShow is lists with tab's Show back to where the window starts it (New, or Inbox),
// its Type as it was.
function startShow(lists: NotificationLists, tab: NotificationsTab): NotificationLists {
  return tab === 'app'
    ? { ...lists, app: { ...lists.app, show: startLists.app.show } }
    : { ...lists, github: { ...lists.github, show: startLists.github.show } }
}

// useQueryOf is a page's query as its page filters by it: a step behind while the window
// is busy, so typing stays quick, but at once when cleared, so a reveal that clears the
// inbox's query finds its row in the same render.
function useQueryOf(query: string): string {
  const deferred = useDeferredValue(query)

  return query === '' ? '' : deferred
}

// App is the window's root: the toolbar over the active page. It holds the state the
// pages share: the theme, the inbox (the lists, the account, and the API budget) and its
// triage, the launch configuration (settings, profiles, prompts, launch defaults, and
// each item's resolved launch settings) that the rows, the Prompts page, and the settings
// page use, which inbox lists are collapsed, the automatic worktree cleanup's latest
// news, the notification history, the user's GitHub notifications, and the item the menu
// bar or a notification last asked to show.
//
// Each page stays mounted once visited, hidden while another shows (Activity), so it
// comes back as it was left: a list's tab, an unsaved prompt draft. A hidden page runs no
// effects, so its listeners stop and the worktrees are listed again each time their view
// opens. The settings turn to the section asked for at every opening.
export function App() {
  const theme = useTheme()
  // setup is the first-run setup, which shows over the whole window until it ends.
  const setup = useSetup()
  // appInfo says, among the rest, whether the window runs on a sandbox's data.
  const appInfo = useQuery(() => getAppInfo(), [], { log: 'could not read the app info' })
  const inbox = useInbox()
  const budget = useBudget()
  const triaged = useTriage(inbox.snapshot)
  const config = useLaunchConfig(inbox.snapshot)
  // serviceStatus is where the services the user watches stand, from the status pages as
  // the app last read them, which the toolbar warns of while a part watched has a problem;
  // turning the check off or on, or changing what is watched, in the settings shows at once.
  const serviceStatus = useServiceStatus(config.settings?.refresh.serviceStatus, config.settings?.serviceStatus)
  // reviewDrafts keeps what the user wrote in the review sheet, for the session.
  const reviewDrafts = useReviewDrafts()
  // issueDrafts keeps what the user wrote in the issue sheet, for the session.
  const issueDrafts = useIssueDrafts()
  // update is the app's own update: its status, the banner, the one restart to update,
  // which asks first while a sheet holds text not sent, or a run goes, and the move into
  // Applications, which the update offers on every launch where moving lets it update;
  // updated says once which version an update installed.
  const updateStatus = useUpdate()
  const restartFlow = useRestartToUpdate(() => unsentSheets(reviewDrafts.all(), issueDrafts.all()))
  const update = useUpdateControl(restartFlow, updateStatus)
  const updated = useUpdatedToast(updateStatus.status, setup.showing)
  // The text size follows the stored settings; until they load, it is the size the
  // window opened at (main.tsx).
  useTextSize(config.settings?.textSize)
  const sweeps = useWorktreeSweeps()
  // agentSessions are the agent sessions the inbox's cards follow, loaded as the window
  // opens and again whenever one changes.
  const agentSessions = useSessions()
  // fixes are the fix passes, each pull request's newest, which its card counts and its
  // review sheet lists (FixesContext).
  const fixes = useFixes()
  const notifications = useNotifications()
  // autopilotOn is Autopilot (beta), as the settings say: off, as on a fresh install, and
  // until the settings load, the window shows none of Autopilot (no tab, no settings, no
  // chip or mark on a row, no banner switch, no type of notification).
  const autopilotOn = config.settings?.autopilot.enabled === true
  // autopilot is Autopilot as the whole window shares it: what its tab counts, the
  // routines (whose names the rows give a routine's marks), and the engine; chips are the
  // newest match a routine has on each inbox item, for its ⚡ chip, and upcoming the routines
  // that will run on each by themselves, which the chip says before they do, both read only
  // while Autopilot is on.
  const autopilot = useAutopilot()
  // securityOn is Security alerts (beta), as the settings say: off, as on a fresh install,
  // and until the settings load, the window shows none of the Security tab (no tab, no chip
  // on a pull request, no settings of its own). security is its view and its sweep's
  // status, which its badge counts, and securityChips the chips of the inbox's pull
  // requests that relate to an alert, both read only while it is on.
  const securityOn = config.settings?.security.enabled === true
  const security = useSecurity(securityOn)
  const securityChips = useSecurityChips(securityOn)
  // securityTab is the Security tab's list, kept here so the toolbar's field counts what
  // the tab shows.
  const [securityTab, setSecurityTab] = useState<SecurityTab>('open')
  const inboxIds = autopilotOn ? config.items.map((i) => i.id).join(',') : ''
  const chips = useAutopilotChips(inboxIds)
  const upcoming = useAutopilotUpcoming(inboxIds)
  const [nav, go] = useReducer(navigate, startNav)
  // settingsSection is the section the settings page shows, as it says, which can be
  // another than the one it opened at.
  const [settingsSection, setSettingsSection] = useState<SettingsSection>(startNav.settingsSection)
  // A visit to a lens the Security tab doesn't keep, for a card asked for from outside it,
  // lasts while the tab shows: leaving it goes back to the lens kept, which it opens in next.
  const securityShows = nav.view === 'security'
  const endSecurityVisit = security.endVisit

  useEffect(() => {
    if (!securityShows) {
      endSecurityVisit()
    }
  }, [securityShows, endSecurityVisit])
  // notificationsTab is the Notifications page's tab: the one chosen this run, or else the
  // one the settings remember.
  const notificationsTab = nav.notificationsTab ?? config.settings?.notificationsTab ?? 'app'
  // githubThreads are the user's GitHub notifications, as the app mirrors them: the
  // toolbar's button, the inbox's cards, the Notifications page, and their settings share
  // them. Every one is listed only while the page shows its GitHub tab.
  const githubThreads = useGitHubThreads(nav.view === 'notifications' && notificationsTab === 'github')
  const bulkDone = useBulkDoneToast(githubThreads.bulk)
  // settingsQueue is the one queue every settings save in the window goes through
  // (useSettingsSave), the toolbar's and the settings page's alike.
  const [settingsQueue] = useState(serial)
  // sections lives here rather than in the inbox page, so the lists stay as they were
  // left without reading them again.
  const sections = useCollapsedSections()
  const inboxOrder = useInboxOrder()
  // The tools the app runs, and the runs, decide whether the Scripts tab shows and what
  // its badge says; the tab itself reads both from here. The runs are listed only while
  // the tab shows.
  const integrations = useIntegrations()
  const scriptsShown = showsScripts(integrations.tools, config.settings?.integrations ?? null)
  const scriptRuns = useScriptRuns(scriptsShown)
  const found = useFoundTools(
    integrations.tools,
    scriptsShown,
    integrations.tools !== null && config.settings !== null,
    config.settings?.integrations.announced ?? false,
  )
  // A Scripts tab gone, as when every integration was turned off, shows the inbox, and so
  // does an Autopilot tab gone, as Autopilot (beta) is turned off.
  const view =
    (nav.view === 'scripts' && !scriptsShown) ||
    (nav.view === 'autopilot' && !autopilotOn) ||
    (nav.view === 'security' && !securityOn)
      ? 'inbox'
      : nav.view
  // notificationLists are the Notifications page's Show and Type, Autopilot's type read as
  // every type while Autopilot is off, and the Security tab's while it is, since the page
  // doesn't offer either then.
  const appType = nav.notificationLists.app.type
  const notificationLists =
    (autopilotOn || appType !== 'autopilot') && (securityOn || appType !== 'security')
      ? nav.notificationLists
      : { ...nav.notificationLists, app: { ...nav.notificationLists.app, type: 'all' as const } }
  const inboxQuery = useQueryOf(nav.queries.inbox)
  const securityQuery = useQueryOf(nav.queries.security)
  const worktreesQuery = useQueryOf(nav.queries.worktrees)
  const notificationsQuery = useQueryOf(nav.queries.notifications)
  const settingsQuery = useQueryOf(nav.queries.settings)
  const settingsIndex = useLoaded(loadSettingsIndex)
  const securityFilter = useLoaded(loadSecurityFilter)
  // onFilterBy is made once, so the inbox's cards, which take it, keep their identity.
  const [onFilterBy] = useState(() => (key: string, value: string) => {
    go({ type: 'filterBy', view: 'inbox', key, value })
  })
  // onSecurityFilterBy is the Security tab's, which a row's repository adds to its query.
  const [onSecurityFilterBy] = useState(() => (key: string, value: string) => {
    go({ type: 'filterBy', view: 'security', key, value })
  })
  // onSecuritySetFilter is the Security tab's tiles' and switches', each toggling one value of
  // its query as typed.
  const [onSecuritySetFilter] = useState(() => (key: string, value: string, negated = false) => {
    go({ type: 'setFilter', view: 'security', key, value, negated })
  })
  // searchRef is the toolbar's field, which ⌘F focuses.
  const searchRef = useRef<HTMLInputElement>(null)
  // cardGuide says the card guide's dialog is open, which the inbox's "How to read a card"
  // button and Settings → Cards open.
  const [cardGuide, setCardGuide] = useState(false)

  const showCardGuide = () => {
    setCardGuide(true)
  }

  // openInbox shows the inbox at an item the menu bar or a notification asked for. It
  // clears the inbox's filter, so the item is always found.
  const openInbox = () => {
    go({ type: 'reveal' })
  }

  // releaseRequest is the release sheet a merge's toast asked for last, and runRequest the
  // run a failed run's notification asked for last, which the Scripts tab opens; requests
  // numbers them.
  const [releaseRequest, setReleaseRequest] = useState<ReleaseRequest | null>(null)
  const [runRequest, setRunRequest] = useState<RunRequest | null>(null)
  // promptRequest is the prompt the Prompts page was last asked to open, as the Deps page's
  // upgrade dialog's Edit asks.
  const [promptRequest, setPromptRequest] = useState<PromptRequest | null>(null)
  const requests = useRef(0)

  // changes numbers the toasts the window raises itself, counting down, so they never meet
  // a sweep toast's: a change made in the Worktrees view, or a run a notification asked for
  // that can't open.
  const changes = useRef(0)

  // runToast says why what a notification asked for didn't open: a failed run's run, or
  // what one of Autopilot's opens in the Autopilot tab.
  const [runToast, setRunToast] = useState<ToastMessage | null>(null)
  const sayOfRun = (text: string) => {
    changes.current -= 1
    setRunToast({ id: changes.current, text, tone: 'warning' })
  }

  // autopilotRequest is what an Autopilot notification, a row of the menu bar's Autopilot
  // group, or an item's ⚡ chip last asked the Autopilot tab to show, numbered as requests
  // are.
  const [autopilotRequest, setAutopilotRequest] = useState<AutopilotRequest | null>(null)

  // openAutopilot opens the Autopilot tab at what a target names: Activity, at its match
  // when it names one, or its routine. The tab says why when that is no longer there; while
  // Autopilot (beta) is off, there is no tab, and a toast says where to turn it on.
  const openAutopilot = (target: AutopilotTarget) => {
    if (!autopilotOn) {
      sayOfRun('Autopilot is off. Turn it on in Settings → Labs to see this.')

      return
    }

    requests.current += 1
    setAutopilotRequest({ seq: requests.current, target })
    go({ type: 'show', view: 'autopilot' })
  }

  // openAutopilotWith opens the Autopilot tab at a new routine's builder filled in from an
  // item (Make a routine from this…), at a template's quick setup, as the first-run setup's
  // suggestion asks, or at Describe it with an item attached (Describe a routine for
  // this…).
  const openAutopilotWith = (ask: Pick<AutopilotRequest, 'fromItem' | 'template' | 'describe'>) => {
    if (!autopilotOn) {
      sayOfRun('Autopilot is off. Turn it on in Settings → Labs to make routines.')

      return
    }

    requests.current += 1
    setAutopilotRequest({ seq: requests.current, target: activityTarget, ...ask })
    go({ type: 'show', view: 'autopilot' })
  }

  // securityRequest is the card the menu bar, a banner, or a pull request's chip last asked
  // the Security tab to show, numbered as requests are.
  const [securityRequest, setSecurityRequest] = useState<SecurityRequest | null>(null)

  // openSecurity opens the Security tab at a card, by its key or by an alert's or an
  // advisory's page, on the list that holds it, its filter cleared so the card shows; one
  // that names neither, as a banner summing up many cards, opens the tab itself. One the
  // tab no longer holds opens its page on GitHub, when one is named, or a toast says so.
  // While Security alerts (beta) is off, there is no tab: a page named opens on GitHub, as
  // before the tab was turned off, and otherwise a toast says where to turn it on. Asked
  // before the settings or the tab's cards have loaded, as a banner clicked as the app
  // opens is, it reads them first, so it never says the tab is off before it knows, and
  // finds the card in the cards as they are. One asked for from the tab's own list (from,
  // Also in) is looked for in that list first.
  const openSecurity = (key: string, url: string, from?: SecurityTab) => {
    if (config.settings === null) {
      void attempt(getSettings()).then((read) => {
        if (read.ok) {
          openSecurityIn(read.data.security.enabled, key, url, from)
        }
      })

      return
    }

    openSecurityIn(securityOn, key, url, from)
  }

  // openSecurityIn is openSecurity once whether the tab is on is known: on, it reads the
  // tab's cards first while none have loaded.
  const openSecurityIn = (on: boolean, key: string, url: string, from?: SecurityTab) => {
    if (!on) {
      if (url !== '') {
        openExternal(url)
      } else {
        sayOfRun('Security alerts are off. Turn them on in Settings → Labs to see this.')
      }

      return
    }

    if (security.view !== null) {
      showSecurityCard(security.view, key, url, from)

      return
    }

    void attempt(securityCards()).then((read) => {
      if (read.ok && read.data.enabled) {
        security.setView(read.data)
        showSecurityCard(read.data, key, url, from)
      } else {
        showSecurityCard(null, key, url, from)
      }
    })
  }

  // showSecurityCard opens the Security tab at the card key or url names in shown, its
  // cards, or at the tab alone when neither names one, or shown couldn't be read. A card of
  // the other lens (a repository's, repo:..., or one by fix, as every link elsewhere names)
  // shows in its own lens (switched), found in the view in it, in the list from first: one
  // asked for from outside the tab for this visit alone (security.visit), never changing the
  // lens kept; one asked for from the tab's own list (Also in) as the user's choice, which Go
  // keeps.
  const showSecurityCard = (
    shown: SecurityView | null,
    key: string,
    url: string,
    from?: SecurityTab,
    switched = false,
  ) => {
    const named = key !== '' || url !== ''
    const lens = key.startsWith('repo:') ? 'repo' : 'fix'

    if (!switched && shown !== null && named && shown.lens !== lens) {
      const again = (view: SecurityView | null) => {
        showSecurityCard(view, key, url, from, true)
      }

      if (from === undefined) {
        void security.visit(lens).then(again)
      } else {
        void attempt(setSecurityLens(lens)).then((read) => {
          if (read.ok) {
            security.setView(read.data, true)
          }

          again(read.ok ? read.data : null)
        })
      }

      return
    }

    const at =
      shown === null || !named ? null : ((key === '' ? null : findCard(shown, key, from)) ?? findCardByURL(shown, url))

    if (shown !== null && named && at === null) {
      if (url !== '') {
        openExternal(url)
      } else {
        sayOfRun('That alert isn’t on the Security tab any more.')
      }

      return
    }

    if (at !== null) {
      setSecurityTab(at.tab)
      requests.current += 1
      setSecurityRequest({ key: at.key, seq: requests.current })
    }

    go({ type: 'search', view: 'security', query: '' })
    go({ type: 'show', view: 'security' })
  }

  // opening is openSecurity as the window last drew it, which a chip's click calls.
  const opening = useRef(openSecurity)

  useLayoutEffect(() => {
    opening.current = openSecurity
  })

  // openSecurityChip opens a pull request's security chip: its card in the Security tab,
  // or, once every alert of it closed, the alert's page on GitHub. It is made once, so the
  // inbox's chips, which take it, keep their props while the tab reads and sweeps.
  const [openSecurityChip] = useState(() => (chip: SecurityChipInfo) => {
    if (chip.cardKey === '') {
      openExternal(chip.url)

      return
    }

    opening.current(chip.cardKey, chip.url)
  })

  // openRun opens Scripts → Runs with a run in its panel, as a failed run's notification
  // asks, once the run with that id says it started when the notification says: the history
  // hands an id out again once it is cleared, and a later run must never open in its place.
  // With the Scripts tab gone, or the run no longer in the history, a toast says so instead.
  const openRun = (id: number, started: string) => {
    if (!scriptsShown) {
      sayOfRun('Turn on an integration in Settings to see your runs.')

      return
    }

    void attempt(getScriptRun(id)).then((result) => {
      if (!result.ok || started === '' || result.data.startedAt !== started) {
        sayOfRun('That run is no longer in the history.')

        return
      }

      requests.current += 1
      setRunRequest({ id, seq: requests.current })
      go({ type: 'show', view: 'scripts' })
    })
  }
  // markBanner marks read the notification a clicked banner stands for, while the log's
  // entry with its id is still the one it stood for.
  const entryOf = (id: number) => notifications.log.items.find((n) => n.id === id)
  const markBanner = (click: BannerClick) => {
    const entry = entryOf(click.notificationId)

    if (entry !== undefined && !entry.read && bannerEntry(entry, click)) {
      notifications.markRead([entry.id])
    }
  }
  // openUpdate shows the update's banner, lifting Later, as a click on its notification
  // asks; when the banner would show nothing, as once the update installed, while a quiet
  // download goes on, or with its failure put away, About says where the app stands.
  const openUpdate = () => {
    void update.reveal().then((shows) => {
      if (!shows) {
        go({ type: 'settings', section: 'about' })
      }
    })
  }
  // budgetOpens counts the requests to open the API budget's panel, as a click on a budget
  // draining's notification makes one; the toolbar's gauge opens its panel at each.
  const [budgetOpens, setBudgetOpens] = useState(0)
  const openBudget = () => {
    setBudgetOpens((n) => n + 1)
  }
  const revealer = useReveal(
    inbox.snapshot,
    openInbox,
    openRun,
    openUpdate,
    openBudget,
    openAutopilot,
    openSecurity,
    markBanner,
    entryOf,
    setup.showing,
  )
  const { clear: clearReveal, show: showItem } = revealer
  // endedTogether is whether the dialog that resumes the sessions that ended together shows:
  // the menu bar's line opens it, and a sessions panel's Resume… (EndedTogetherAsk), unless
  // the first-run setup holds the window. It loads on its first opening.
  const [endedTogether, setEndedTogether] = useState(false)
  const askEndedTogether = () => {
    if (!setup.showing) {
      setEndedTogether(true)
    }
  }

  useOn('sessions:endedTogether', askEndedTogether)
  // revealItem shows a card a card links to, as the menu bar shows one.
  const revealItem = (itemId: number) => {
    showItem(itemId, '')
  }

  const changeView = (next: View) => {
    clearReveal()
    go({ type: 'show', view: next })
  }

  // viewNotifications opens the Notifications page on a tab, as each quick view's View all
  // does, at the list the quick view counts: New, or Inbox.
  const viewNotifications = (tab: NotificationsTab) => {
    clearReveal()
    go({ type: 'notifications', tab, viewAll: true })
  }

  const { closeToast: closeSweepToast } = sweeps

  // viewCleanups opens the Worktrees view at the recently cleaned-up list.
  const viewCleanups = () => {
    closeSweepToast()
    go({ type: 'cleanups' })
  }

  // sweepToast offers View on a cleanup toast, unless the Worktrees view is already open.
  const sweepToast =
    sweeps.toast === null || view === 'worktrees'
      ? sweeps.toast
      : { ...sweeps.toast, action: { label: 'View', onClick: viewCleanups } }

  // changeToast confirms a change made in the Worktrees view as it finishes: what it did,
  // or why it failed. It shows over a sweep's toast, and offers View once another view is
  // open.
  const [changeToast, setChangeToast] = useState<ToastMessage | null>(null)

  const reportChange = (summary: Summary) => {
    // Its ids count down, so they never meet a sweep toast's.
    changes.current -= 1
    setChangeToast({ id: changes.current, text: summary.title, detail: summary.detail, tone: summary.tone })
  }

  const closeChangeToast = () => {
    setChangeToast(null)
  }

  // openRelease opens Scripts → Release at a repository's sheet, as a merge offers.
  const [openRelease] = useState(() => (offer: AfterMerge) => {
    requests.current += 1
    setReleaseRequest({ repo: offer.repo, dir: offer.dir, branch: offer.branch, seq: requests.current })
    go({ type: 'show', view: 'scripts' })
  })

  // foundToast announces the Scripts tab, over every other toast, with a way to open it.
  const foundToast =
    found.toast === null
      ? null
      : {
          ...found.toast,
          action: {
            label: 'Open Scripts',
            onClick: () => {
              found.close()
              changeView('scripts')
            },
          },
        }

  const changeShown =
    changeToast === null
      ? sweepToast
      : view === 'worktrees'
        ? changeToast
        : {
            ...changeToast,
            action: {
              label: 'View',
              onClick: () => {
                closeChangeToast()
                changeView('worktrees')
              },
            },
          }
  // A run that couldn't open is said over a change's or a sweep's toast, as it answers the
  // click just made.
  const closeRunToast = () => {
    setRunToast(null)
  }
  // toastSeconds is how long every toast shows, the inbox's too, as set in Settings.
  const toastSeconds = config.settings?.toastSeconds ?? defaultToastSeconds
  // hiddenKey is the patterns of the labels the cards leave out as one string, so a save of
  // the settings that leaves them as they were makes no new matcher, and renders no card. No
  // pattern holds a line break: the settings refuse a control character in one.
  const hiddenKey = (config.settings?.hiddenLabels ?? defaultHiddenLabels).join('\n')
  const hideLabels = labelMatcher(hiddenKey.split('\n'))
  // cardAvatars, cardDensity, and cardUnread are Settings → Cards' Author pictures,
  // Density, and Unread dots, and nudgeAfterHours, nudgeSnooze, fixTellAuthor, and
  // confirmPosts Settings → Reviewing's Offer a nudge after, Snooze after a nudge, Tell the
  // author when a fix starts, and Confirm before posting to GitHub, a fresh install's until
  // the settings load. cardPrefs are built from such primitives alone, so a save of the settings that
  // leaves the cards' as they were makes no new value, and renders no card.
  const cardAvatars = config.settings?.cardAvatars ?? defaultCardPrefs.avatars
  const cardDensity = config.settings?.cardDensity ?? defaultCardPrefs.density
  const cardUnread = config.settings?.cardUnread ?? defaultCardPrefs.unread
  const nudgeAfterHours = config.settings?.nudgeAfterHours ?? defaultCardPrefs.nudgeAfterHours
  const nudgeSnooze = config.settings?.nudgeSnooze ?? defaultCardPrefs.nudgeSnooze
  const fixTellAuthor = config.settings?.fixTellAuthor ?? defaultCardPrefs.fixTellAuthor
  const confirmPosts = config.settings?.confirmPosts ?? defaultCardPrefs.confirmPosts
  // celebrations is Settings → Appearance's Celebrations, a fresh install's until the
  // settings load: how the inbox's party, the setup's end, and a release celebrate.
  const celebrations = config.settings?.celebrations ?? defaultCelebrations
  const cardPrefs: CardPrefs = {
    avatars: cardAvatars,
    density: cardDensity,
    unread: cardUnread,
    nudgeAfterHours,
    nudgeSnooze,
    fixTellAuthor,
    confirmPosts,
  }
  // cardPictures are the pictures of the inbox's authors, asked for once the settings load
  // and only while they say to show them on comfortable cards, so a user who turned them off,
  // or whose cards are compact and show no avatar, has none asked for; turning compact
  // cancels the requests under way.
  const cardPictures = useCardPictures(
    config.items,
    config.settings !== null && cardAvatars && cardDensity === 'comfortable',
  )
  // routineMenu is what every item's ⋯ menu offers of Autopilot, while it is on, and the
  // dialogs and toasts its choices show.
  const routineMenu = useRoutineMenu(
    autopilot.routines,
    toastSeconds,
    (item) => {
      openAutopilotWith({ fromItem: item.id })
    },
    (item) => {
      openAutopilotWith({ describe: { itemId: item.id } })
    },
  )

  const openSettings = () => {
    go({ type: 'settings', section: 'account' })
  }

  // openSettingsAt opens the settings at a section, as the Scripts tab's fixes do.
  const openSettingsAt = (section: SettingsSection) => {
    go({ type: 'settings', section })
  }

  // openSnoozeSettings opens the setting for the Snooze button's length.
  const openSnoozeSettings = () => {
    go({ type: 'settings', section: 'snoozing' })
  }

  // openRepoRuleSettings opens the pinned and muted repositories and orgs. It is made
  // once, so the inbox's cards, which take it, keep their identity.
  const [openRepoRuleSettings] = useState(() => () => {
    go({ type: 'settings', section: 'repositories' })
  })

  // openFilesSettings opens what counts as a sensitive file.
  const openFilesSettings = () => {
    go({ type: 'settings', section: 'files' })
  }

  // openNotificationSettings opens the menu bar and notification settings.
  const openNotificationSettings = () => {
    go({ type: 'settings', section: 'notifications' })
  }

  // openServiceStatusSettings opens what the service status check watches.
  const openServiceStatusSettings = () => {
    go({ type: 'settings', section: 'status' })
  }

  // openNotification marks a history entry read and shows its item, or opens its page, its
  // run, or what it opens in the Autopilot tab.
  const openNotification = (entry: AppNotification) => {
    if (!entry.read) {
      notifications.markRead([entry.id])
    }

    if (opensRun(entry)) {
      openRun(entry.runId, entry.runStarted)

      return
    }

    if (opensAutopilot(entry)) {
      openAutopilot(entry.autopilot)

      return
    }

    if (opensUpdate(entry)) {
      openUpdate()

      return
    }

    if (opensBudget(entry)) {
      openBudget()

      return
    }

    if (opensSecurity(entry)) {
      openSecurity(entry.securityCard, entry.url)

      return
    }

    showItem(entry.itemId, entry.url)
  }

  // openGitHubThreadsSettings opens the GitHub notification settings.
  const openGitHubThreadsSettings = () => {
    go({ type: 'settings', section: 'github' })
  }

  const closeSettings = () => {
    go({ type: 'closeSettings' })
  }

  // ⌘, opens the settings page, as in every Mac app. ⌘F, or / while not typing, focuses
  // the toolbar's field with its text selected; on Prompts, ⌘F belongs to the page's own
  // search. None of them reaches the window beneath the first-run setup.
  useKeyDown((e) => {
    if (setup.showing) {
      return
    }

    if (e.metaKey && e.key === ',') {
      e.preventDefault()
      openSettings()

      return
    }

    const slash = e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey && !e.defaultPrevented && !isTyping(e)

    if (searches(view) && (isFindKey(e) || slash)) {
      e.preventDefault()
      searchRef.current?.focus()
      searchRef.current?.select()
    }
  })

  const { reload, setSettings } = config
  const { reload: reloadInbox } = inbox

  // saveSettings records the settings a setter stored and returned. The stored inbox is
  // read again only when a setting it shows changed.
  const saveSettings = (next: Settings) => {
    const was = config.settings

    setSettings(next)

    if (was === null || inboxKey(was) !== inboxKey(next)) {
      reloadInbox()
    }
  }

  // toolUpdates is the strip under the toolbar that says a newer mage-x or go-pre-commit is
  // out, and updates it with one click: hidden during the setup, and while Settings →
  // Integrations shows, whose cards say it already.
  const toolUpdates = useToolUpdates(integrations, config.settings, saveSettings)
  const toolUpdatesShown = !setup.showing && !(view === 'settings' && settingsSection === 'integrations')

  // The update's toast says what the window opened on, so it shows first; what an update of
  // a tool did answers its click, as a run that couldn't open does; a bulk mark that
  // finished, in the background, comes last.
  const shownToast = updated.toast ?? foundToast ?? runToast ?? toolUpdates.toast ?? changeShown ?? bulkDone.toast
  const closeToast =
    updated.toast !== null
      ? updated.close
      : foundToast !== null
        ? found.close
        : runToast !== null
          ? closeRunToast
          : toolUpdates.toast !== null
            ? toolUpdates.closeToast
            : changeToast !== null
              ? closeChangeToast
              : sweepToast !== null
                ? closeSweepToast
                : bulkDone.close

  // ignoredWorkflows is Settings → Reviewing's Ignored workflows, which the review sheet
  // names and adds to, through the window's settings queue; null until the settings load. A
  // save reads the inbox again, whatever the list was, so the cards count with it.
  const ignoredWorkflows: IgnoredWorkflows | null =
    config.settings === null
      ? null
      : {
          names: config.settings.ignoredWorkflows,
          save: async (names) => {
            const result = await attempt(settingsQueue(() => setIgnoredWorkflows(names)))

            if (result.ok) {
              setSettings(result.data)
              reloadInbox()
            }

            return result
          },
        }

  const openPrompts = () => {
    changeView('prompts')
  }

  // openPromptsAt opens the Prompts page on the prompt promptId when one is named, as the
  // Deps page's upgrade dialog's Edit does, or as it is otherwise.
  const openPromptsAt = (promptId?: number) => {
    if (promptId !== undefined) {
      requests.current += 1
      setPromptRequest({ id: promptId, seq: requests.current })
    }

    openPrompts()
  }

  // dismissProjects stores that the user put away the inbox's offer to show issue
  // projects. The inbox hides it at once; a store that fails only means it is offered
  // again at the next start.
  const dismissProjects = () => {
    logFailure(setProjectsTipDismissed(true), 'could not store that the projects tip was put away:', saveSettings)
  }

  // remember stores a change to the window's memory: that the Scripts tab was announced, the
  // page or clone it reopens on, the Release or Deps page's order, the review sheet's tab,
  // the Notifications page's tab, or the conversations' order. What shows has changed
  // already; a store that fails only means the next start doesn't remember it.
  const remember = (store: Promise<Settings>, what: string) => {
    logFailure(store, `could not remember ${what}:`, saveSettings)
  }

  // Once the found-tools toast shows, that is stored, so a later start never shows it again.
  const storeAnnounced = useEffectEvent(() => {
    remember(setIntegrationsAnnounced(true), 'that the Scripts tab was announced')
  })

  useEffect(() => {
    if (found.announced) {
      storeAnnounced()
    }
  }, [found.announced])

  const launch: LaunchOptions | null =
    config.settings === null
      ? null
      : {
          agents: config.agents,
          profiles: config.profiles,
          prompts: config.prompts,
          launchDefaults: config.launchDefaults,
          onDefaultsSaved: reload,
          onManagePrompts: openPrompts,
          // A location added from a launch changes nothing the inbox shows, so the stored
          // settings are only recorded; the launch options stay the same between renders.
          onSettingsSaved: setSettings,
        }
  // worktrees are the inbox items' worktrees, as the Worktrees view last listed them, apart
  // from launch so a listing renders only the rows whose worktree it lists.
  const worktrees = itemWorktrees(sweeps.snapshot)
  // rowsKit is what a routine's Watching list shares with the inbox's lists, so its rows
  // and sheets are the inbox's own.
  const rowsKit: RowsKit = {
    inbox,
    launch,
    sessions: agentSessions.byItem,
    worktrees,
    snoozeDays: config.settings?.snoozeDays ?? defaultSnoozeDays,
    toastSeconds,
    repoRules: config.settings?.repoRules,
    drafts: { review: reviewDrafts, issue: issueDrafts },
    reviewTab: config.settings?.reviewTab,
    onReviewTab: (tab) => {
      remember(setReviewTab(tab), 'the review sheet’s tab')
    },
    conversationOrder: config.settings?.conversationOrder,
    onConversationOrder: (order) => {
      remember(setConversationOrder(order), 'the conversations’ order')
    },
    onSnoozeSettings: openSnoozeSettings,
    onFilesSettings: openFilesSettings,
    onRepoRuleSettings: openRepoRuleSettings,
    onManageReplies: openPrompts,
    onSettingsSaved: setSettings,
    onItemOpened: notifications.markItemRead,
    ignoring: ignoredWorkflows,
  }
  // watchSession opens the run view of the agent's background run a session is, as its
  // panel's and its launch button's Watch do; a session that is no run of Autopilot's any
  // more says so.
  const watchSession = (sessionId: string) => {
    watchSessionWith(openAutopilot, sayOfRun)(sessionId)
  }

  // rows are what every row says of Autopilot: the routines' names, each inbox item's
  // chip and the routines that will run on it, the way to Activity, and the way to a
  // background run's view.
  const rows = {
    names: autopilot.names,
    chips,
    upcoming,
    onShow: openAutopilot,
    onWatch: watchSession,
    terminal: config.settings?.terminal ?? null,
  }

  // launchFor is the launch control for a worktree's item, when the inbox lists it: the
  // row's verb, placed in the row's cells (place), which launches in the item's worktree
  // and so resumes it.
  const launchFor = (linked: LinkedItem, place: LaunchPlace) => {
    const target = `${linked.owner}/${linked.name}`.toLowerCase()
    const found = config.items.find(
      (i) => i.kind === linked.kind && i.number === linked.number && i.repo.toLowerCase() === target,
    )

    if (launch === null || found === undefined) {
      return null
    }

    return (
      <LaunchControls
        item={found}
        resolution={config.resolutions.get(found.id) ?? null}
        {...launch}
        initial={{ worktree: true }}
        running={runningSession(sessionsOf(agentSessions.byItem, found))}
        variant="row"
        boxClass={place.boxClass}
        outcomeClass={place.outcomeClass}
      />
    )
  }

  // fixChecksFor is Fix checks on a pull request whose checks fail, while the inbox holds it,
  // outside its card: the Security tab's, on a Dependabot pull request, and a failed run's
  // dialog's, on the one it belongs to. It is the inbox's own launch for its failing checks,
  // its situation's prompt and launch path, as a card's Fix checks starts it, its button drawn
  // as verbClass says, a row's own by default.
  const fixChecksFor = (pull: Pick<SecurityPull, 'itemId' | 'number'>, verbClass?: string) => {
    const found = config.items.find((i) => i.id === pull.itemId)

    if (launch === null || found === undefined) {
      return null
    }

    return (
      <LaunchControls
        item={found}
        resolution={config.resolutions.get(found.id) ?? null}
        {...launch}
        running={runningSession(sessionsOf(agentSessions.byItem, found))}
        variant="row"
        situation="checks_failing"
        verb={`Fix checks on #${String(pull.number)}`}
        verbClass={verbClass}
        boxClass="shrink-0"
        outcomeClass="mt-1 max-w-72 text-right"
      />
    )
  }

  // fixingRun is the failed workflow run whose fix the dialog launches, or null. runs is what
  // the toolbar's panel and the Notifications page know and do about failed runs, from the
  // inbox and the sessions the window holds.
  const [fixingRun, setFixingRun] = useState<RunRow | null>(null)
  const runs: RunRows = {
    snapshot: inbox.snapshot,
    sessions: agentSessions.byItem,
    agents: config.agents,
    onFix: setFixingRun,
    onShowSession: (sessionId) => {
      void attempt(focusSession(sessionId)).then((shown) => {
        if (!shown.ok) {
          sayOfRun(shown.error)
        }
      })
    },
  }

  const account = inbox.snapshot?.account ?? null
  const mode = (page: View) => (view === page ? 'visible' : 'hidden')
  const viewer = account?.login ?? ''
  const inboxFilter = triaged === null ? null : filterInbox(triaged, inboxQuery, viewer)
  const wtRepos = sweeps.snapshot?.repos ?? []
  const wtOptions = { agentName: (id: AgentID) => agentName(config.agents, id) }

  // securityMatches is how many cards of the Security tab's list the toolbar's filter keeps
  // in the lens it shows, and securitySuggest what it suggests, worked out here, where they
  // are kept until the view, its list, or the query changes: a filter of hundreds of cards,
  // not one for every render of the window.
  const securityShown = security.view
  const securityMatches =
    securityShown === null || securityFilter === null
      ? null
      : (securityFilter.filterView(securityShown, securityTab, securityQuery)?.matches ?? null)
  const securitySuggest =
    securityShown === null || securityFilter === null
      ? undefined
      : (src: string, caret: number) => securityFilter.suggestView(securityShown, securityTab, src, caret)

  // searchFor is the toolbar's field on a page that has one: its query, what it counts,
  // and what it suggests.
  const searchFor = (page: SearchView): SearchFieldProps => {
    const base = {
      value: nav.queries[page],
      onChange: (query: string) => {
        go({ type: 'search', view: page, query })
      },
      placeholder: placeholders[page],
    }

    switch (page) {
      case 'inbox': {
        const items = triaged === null ? [] : inboxItems(triaged)

        return {
          ...base,
          spec: inboxSpec,
          matches: inboxFilter?.matches ?? null,
          suggest: (src, caret) => inboxSuggestions(items, src, caret, viewer),
        }
      }
      case 'worktrees':
        return {
          ...base,
          spec: worktreeSpec,
          matches:
            sweeps.snapshot === null ? null : (filterWorktrees(wtRepos, worktreesQuery, wtOptions)?.matches ?? null),
          suggest: (src, caret) => worktreeSuggestions(wtRepos, src, caret, wtOptions),
        }
      case 'notifications': {
        if (notificationsTab === 'app') {
          const { show, type } = notificationLists.app
          const entries = filterEntries(notifications.log.items, show, type)

          return {
            ...base,
            spec: notificationSpec,
            matches: filterAppNotifications(entries, notificationsQuery)?.length ?? null,
            suggest: (src, caret) => appNotificationSuggestions(entries, src, caret),
          }
        }

        const { show, type } = notificationLists.github
        const threads = filterThreads(githubThreads.list?.threads ?? [], show, type)

        return {
          ...base,
          spec: notificationSpec,
          matches:
            githubThreads.list === null || show === 'cleared'
              ? null
              : (filterGitHubThreads(threads, notificationsQuery)?.matches ?? null),
          suggest: (src, caret) => githubNotificationSuggestions(threads, src, caret),
        }
      }
      case 'security':
        return { ...base, spec: securitySpec, matches: securityMatches, suggest: securitySuggest }
      case 'settings':
        return {
          ...base,
          matches:
            settingsIndex?.matchSettings(settingsQuery, settingsIndex.hiddenOf(config.settings))?.matches ?? null,
        }
    }
  }

  // setupControl is the setup, with its end showing the inbox beneath it.
  const setupControl: SetupControl = {
    ...setup,
    finish: () => {
      setup.finish()
      changeView('inbox')
    },
  }

  // The window is one column the height of the screen: the toolbar, then the page area,
  // which alone scrolls (a page scrolls in it, or in panes of its own), so the toolbar never
  // leaves the window. The column is the containing block of everything absolutely
  // positioned inside it that no nearer box holds, and clips it. Such an element, like a
  // label only screen readers see, sits where it would with every pane scrolled to its top,
  // so one far down a long page (the protected branches in Settings → Worktrees) reached
  // past the window and let the document scroll, toolbar and all. Clip, where hidden would
  // leave the column itself scrollable, leaves scrollIntoView and focus nothing to scroll.
  //
  // The column is a stacking context of its own (isolate), so nothing inside it, a toast or
  // a menu, paints over the first-run setup beside it, and it is inert while the setup
  // shows. The quit dialog sits beside it, since an inert ancestor would make a modal inert
  // too.
  return (
    <SettingsQueue value={settingsQueue}>
      <EndedTogetherAsk value={askEndedTogether}>
        <CelebrationsContext value={celebrations}>
          <ToastQueue>
            <div
              inert={setup.showing}
              className="relative isolate flex h-screen flex-col overflow-clip bg-background text-text"
            >
              <AppHeader
                view={view}
                onViewChange={changeView}
                account={account}
                gauge={budget.gauge}
                onBudgetCheck={budget.check}
                budgetOpenRequest={budgetOpens}
                serviceStatus={serviceStatus}
                onServiceStatusSettings={openServiceStatusSettings}
                inboxCount={triaged?.count ?? 0}
                inboxRefreshing={inbox.refreshing}
                worktreeCount={sweeps.count}
                worktreeAttention={sweeps.attention}
                scripts={scriptsShown ? scriptsBadge(scriptRuns.runs, integrations.tools) : null}
                autopilot={autopilotOn ? autopilotBadge(autopilot.glance, autopilot.routines, autopilot.engine) : null}
                security={securityOn ? { badge: security.view?.badge ?? 0, asking: security.view?.asking ?? 0 } : null}
                onOpenSettings={openSettings}
                notifications={notifications}
                onOpenNotification={openNotification}
                onNotificationSettings={openNotificationSettings}
                onViewAll={viewNotifications}
                githubThreads={githubThreads}
                settings={config.settings}
                onGitHubThreadsSettings={openGitHubThreadsSettings}
                runs={runs}
                onSettingsSaved={saveSettings}
                search={searches(view) ? searchFor(view) : undefined}
                searchRef={searchRef}
                sandbox={appInfo.data?.sandbox ?? false}
              />
              <DataResetNotice />
              <UpdateBanner
                update={update}
                onDetails={() => {
                  openSettingsAt('about')
                }}
              />
              <Suspense fallback={null}>
                <ToolUpdateBanner
                  updates={toolUpdates}
                  shown={toolUpdatesShown}
                  onDetails={() => {
                    openSettingsAt('integrations')
                  }}
                />
              </Suspense>
              {config.error !== '' && (
                <ErrorBanner className="mx-4 mt-4">Could not load the launch settings: {config.error}</ErrorBanner>
              )}
              <main className="min-h-0 flex-1 overflow-y-auto">
                <HiddenLabelsContext value={hideLabels}>
                  <CardPrefsContext value={cardPrefs}>
                    <AutopilotMenuContext value={autopilotOn ? routineMenu.menu : null}>
                      <AutopilotRowsContext value={autopilotOn ? rows : null}>
                        <SecurityChipsContext
                          value={securityOn ? { chips: securityChips, onOpen: openSecurityChip } : null}
                        >
                          <FixesContext value={fixes}>
                            <Activity mode={mode('inbox')}>
                              <CardPicturesContext value={cardPictures}>
                                <InboxView
                                  inbox={inbox}
                                  triaged={triaged}
                                  launch={launch}
                                  resolutions={config.resolutions}
                                  worktrees={worktrees}
                                  sessions={agentSessions.byItem}
                                  snoozeDays={config.settings?.snoozeDays ?? defaultSnoozeDays}
                                  toastSeconds={toastSeconds}
                                  onSnoozeSettings={openSnoozeSettings}
                                  onFilesSettings={openFilesSettings}
                                  collapsed={sections.collapsed}
                                  onCollapse={sections.setCollapsed}
                                  reveal={revealer.reveal}
                                  onReveal={revealItem}
                                  showing={view === 'inbox'}
                                  offerProjects={offersProjects(inbox.snapshot, config.settings)}
                                  onDismissProjects={dismissProjects}
                                  inboxOrder={inboxOrder}
                                  filter={inboxFilter}
                                  onFilterBy={onFilterBy}
                                  onClearFilter={() => {
                                    go({ type: 'search', view: 'inbox', query: '' })
                                  }}
                                  drafts={{ review: reviewDrafts, issue: issueDrafts }}
                                  onManageReplies={openPrompts}
                                  onRelease={openRelease}
                                  repoRules={config.settings?.repoRules}
                                  onSettingsSaved={setSettings}
                                  onRepoRuleSettings={openRepoRuleSettings}
                                  reviewTab={config.settings?.reviewTab}
                                  onReviewTab={(tab) => {
                                    remember(setReviewTab(tab), 'the review sheet’s tab')
                                  }}
                                  conversationOrder={config.settings?.conversationOrder}
                                  onConversationOrder={(order) => {
                                    remember(setConversationOrder(order), 'the conversations’ order')
                                  }}
                                  onItemOpened={notifications.markItemRead}
                                  onShowCardGuide={showCardGuide}
                                  ignoring={ignoredWorkflows}
                                />
                              </CardPicturesContext>
                            </Activity>
                            {nav.visited.has('notifications') && (
                              <Activity mode={mode('notifications')}>
                                <Suspense fallback={<PageLoading />}>
                                  <NotificationsView
                                    tab={notificationsTab}
                                    onTab={(tab) => {
                                      go({ type: 'notifications', tab })
                                      remember(setNotificationsTab(tab), 'the Notifications page’s tab')
                                    }}
                                    lists={notificationLists}
                                    onLists={(lists) => {
                                      go({ type: 'notificationLists', lists })
                                    }}
                                    query={notificationsQuery}
                                    onClearQuery={() => {
                                      go({ type: 'search', view: 'notifications', query: '' })
                                    }}
                                    notifications={notifications}
                                    githubThreads={githubThreads}
                                    settings={config.settings}
                                    onSettingsSaved={saveSettings}
                                    snapshot={inbox.snapshot}
                                    onShowItem={(itemId) => {
                                      showItem(itemId, '')
                                    }}
                                    runs={runs}
                                    onOpen={openNotification}
                                    onNotificationSettings={openNotificationSettings}
                                    onGitHubSettings={openGitHubThreadsSettings}
                                  />
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('autopilot') && (
                              <Activity mode={mode('autopilot')}>
                                <Suspense fallback={<PageLoading />}>
                                  <div className="h-full">
                                    <AutopilotView
                                      autopilot={autopilot}
                                      settings={config.settings}
                                      onSettingsSaved={saveSettings}
                                      request={autopilotRequest}
                                      kit={rowsKit}
                                      listed={(itemId) =>
                                        inbox.snapshot !== null && findItem(inbox.snapshot, itemId) !== undefined
                                      }
                                      onShowItem={showItem}
                                      onSettings={() => {
                                        openSettingsAt('autopilot')
                                      }}
                                      viewer={viewer}
                                      prompts={config.prompts}
                                      agents={config.agents}
                                      profiles={config.profiles}
                                      onEditPrompts={openPrompts}
                                      onShowInbox={() => {
                                        changeView('inbox')
                                      }}
                                      toastSeconds={toastSeconds}
                                    />
                                  </div>
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('security') && securityOn && (
                              <Activity mode={mode('security')}>
                                <Suspense fallback={<PageLoading />}>
                                  {/* The filter as typed, which the posture strip shows its tiles on
                                    by, while the tab draws the deferred query. */}
                                  <SecurityFilterText value={nav.queries.security}>
                                    <div className="h-full">
                                      <SecurityView
                                        security={security}
                                        tab={securityTab}
                                        onTab={setSecurityTab}
                                        query={securityQuery}
                                        onClearQuery={() => {
                                          go({ type: 'search', view: 'security', query: '' })
                                        }}
                                        onFilterBy={onSecurityFilterBy}
                                        onSetFilter={onSecuritySetFilter}
                                        onSnoozeSettings={openSnoozeSettings}
                                        request={securityRequest}
                                        onOpenCard={(key, tab) => {
                                          opening.current(key, '', tab)
                                        }}
                                        agents={config.agents}
                                        sessions={agentSessions.snapshot?.sessions ?? noAgentSessions}
                                        prompts={config.prompts}
                                        defaultPrompts={config.defaultPrompts}
                                        repoRules={config.settings?.repoRules}
                                        onSettingsSaved={setSettings}
                                        onRepoRuleSettings={openRepoRuleSettings}
                                        snoozeDays={config.settings?.snoozeDays ?? defaultSnoozeDays}
                                        toastSeconds={toastSeconds}
                                        cloneWhere={config.settings?.cloneRoot ?? ''}
                                        onShowItem={showItem}
                                        fixChecks={fixChecksFor}
                                      />
                                    </div>
                                  </SecurityFilterText>
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('worktrees') && (
                              <Activity mode={mode('worktrees')}>
                                <Suspense fallback={<PageLoading />}>
                                  <div className="h-full">
                                    <WorktreesView
                                      reloadKey={sweeps.seq}
                                      onSnapshot={sweeps.listed}
                                      focusHistory={nav.historyFocus}
                                      agentName={(id) => agentName(config.agents, id)}
                                      launchFor={launchFor}
                                      branchRules={config.settings?.branches}
                                      onSummary={reportChange}
                                      query={worktreesQuery}
                                      onQuery={(query) => {
                                        go({ type: 'search', view: 'worktrees', query })
                                      }}
                                      sessions={agentSessions.snapshot}
                                      inboxItems={config.items}
                                    />
                                  </div>
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('prompts') && (
                              <Activity mode={mode('prompts')}>
                                <Suspense fallback={<PageLoading />}>
                                  <div className="h-full">
                                    <PromptsView
                                      agents={config.agents}
                                      prompts={config.prompts}
                                      replies={config.replies}
                                      defaults={config.defaultPrompts}
                                      variables={config.variables}
                                      items={config.items}
                                      onChanged={reload}
                                      request={promptRequest}
                                      securityOn={config.settings?.security.enabled ?? false}
                                    />
                                  </div>
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('scripts') && (
                              <Activity mode={mode('scripts')}>
                                <Suspense fallback={<PageLoading />}>
                                  <div className="h-full">
                                    <ScriptsView
                                      terminal={config.settings?.terminal ?? null}
                                      runsChosen={config.settings?.runsTerminal ?? null}
                                      runsIn={config.settings?.integrations.runsIn ?? 'app'}
                                      where={config.settings === null ? '' : cloneWhere(config.settings)}
                                      integrations={integrations}
                                      scriptsSwitch={config.settings?.integrations.switches.scripts ?? 'auto'}
                                      runs={scriptRuns}
                                      request={releaseRequest}
                                      runRequest={runRequest}
                                      onOpenSettings={openSettingsAt}
                                      lastPage={config.settings?.integrations.lastPage ?? ''}
                                      lastRepo={config.settings?.integrations.lastRepo ?? ''}
                                      onPage={(page) => {
                                        remember(setScriptsLastPage(page), 'the Scripts page shown')
                                      }}
                                      onRepo={(dir) => {
                                        remember(setScriptsLastRepo(dir), 'the clone Repo scripts shows')
                                      }}
                                      sections={config.settings?.integrations.sections ?? {}}
                                      onSection={(section, open) => {
                                        remember(
                                          setScriptsSectionOpen(section, open),
                                          'a Scripts section opened or folded',
                                        )
                                      }}
                                      showRuns={config.settings?.integrations.showRuns ?? false}
                                      onShowRuns={(on) => {
                                        remember(setShowRuns(on), 'whether a run shows beside Repo scripts')
                                      }}
                                      repoRules={config.settings?.repoRules}
                                      onSettingsSaved={setSettings}
                                      releaseSort={config.settings?.integrations.releaseSort ?? 'newest'}
                                      onReleaseSort={(sort) => {
                                        remember(setReleaseSort(sort), 'the Release page’s order')
                                      }}
                                      depsSort={config.settings?.integrations.depsSort ?? 'oldest'}
                                      onDepsSort={(sort) => {
                                        remember(setDepsSort(sort), 'the Deps page’s order')
                                      }}
                                      onOpenPrompts={openPromptsAt}
                                    />
                                  </div>
                                </Suspense>
                              </Activity>
                            )}
                            {nav.visited.has('settings') && (
                              <Activity mode={mode('settings')}>
                                <Suspense fallback={<PageLoading />}>
                                  <SettingsView
                                    initialSection={nav.settingsSection}
                                    opened={nav.settingsOpened}
                                    settings={config.settings}
                                    agents={config.agents}
                                    profiles={config.profiles}
                                    prompts={config.prompts}
                                    defaultPrompts={config.defaultPrompts}
                                    launchDefaults={config.launchDefaults}
                                    account={account}
                                    projectAccess={inbox.snapshot?.projectAccess ?? ''}
                                    theme={theme.theme}
                                    onThemeChange={theme.chooseTheme}
                                    onSaved={saveSettings}
                                    onLaunchChanged={reload}
                                    onClose={closeSettings}
                                    query={settingsQuery}
                                    githubThreads={githubThreads}
                                    onRunSetup={setup.restart}
                                    update={update}
                                    onShowCardGuide={showCardGuide}
                                    onManageReplies={openPrompts}
                                    autopilotEngine={autopilot.engine}
                                    security={securityOn ? security : null}
                                    onSection={setSettingsSection}
                                  />
                                </Suspense>
                              </Activity>
                            )}
                          </FixesContext>
                        </SecurityChipsContext>
                      </AutopilotRowsContext>
                    </AutopilotMenuContext>
                    {fixingRun !== null && (
                      <Suspense fallback={null}>
                        <FailedRunDialog
                          thread={fixingRun.thread}
                          owner={fixingRun.owner}
                          fixChecks={(pull, buttonClass) =>
                            fixChecksFor({ itemId: pull.id, number: pull.number }, buttonClass)
                          }
                          onShowItem={(itemId) => {
                            showItem(itemId, '')
                          }}
                          onOpenPrompts={() => {
                            setFixingRun(null)
                            openPrompts()
                          }}
                          onClose={() => {
                            setFixingRun(null)
                          }}
                        />
                      </Suspense>
                    )}
                    {cardGuide && (
                      <Suspense fallback={null}>
                        <CardGuideDialog
                          onClose={() => {
                            setCardGuide(false)
                          }}
                        />
                      </Suspense>
                    )}
                  </CardPrefsContext>
                </HiddenLabelsContext>
              </main>
              {routineMenu.node}
              {/* The setup holds the window's toasts until it ends. */}
              <Toast toast={setup.showing ? null : shownToast} seconds={toastSeconds} onClose={closeToast} />
            </div>
            {setup.showing && (
              <Suspense fallback={<SetupCover />}>
                {/* Its Finish step shows a card, which follows the cards' settings. */}
                <CardPrefsContext value={cardPrefs}>
                  <SetupView
                    control={setupControl}
                    theme={theme.theme}
                    onThemeChange={theme.chooseTheme}
                    settings={config.settings}
                    onSaved={saveSettings}
                    agents={config.agents}
                    profiles={config.profiles}
                    onLaunchChanged={reload}
                    inbox={inbox}
                    integrations={integrations}
                    autopilot={autopilotOn}
                    onTemplate={(key) => {
                      setupControl.finish()
                      openAutopilotWith({ template: key })
                    }}
                  />
                </CardPrefsContext>
              </Suspense>
            )}
            <QuitDialog />
            {endedTogether && (
              <Suspense fallback={null}>
                <EndedTogetherDialog
                  onReveal={showItem}
                  onClose={() => {
                    setEndedTogether(false)
                  }}
                />
              </Suspense>
            )}
            <UpdateRestartDialog
              flow={restartFlow.step}
              onConfirm={restartFlow.confirm}
              onCancel={restartFlow.cancel}
            />
            <MoveDialog move={update.move} />
          </ToastQueue>
        </CelebrationsContext>
      </EndedTogetherAsk>
    </SettingsQueue>
  )
}

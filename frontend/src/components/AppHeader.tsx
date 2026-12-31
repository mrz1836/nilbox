import type { RefObject } from 'react'

import { brand } from '../generated/brand'
import type { RunRows } from '../lib/failedRuns'
import type { AutopilotBadge, AutopilotLive } from '../lib/autopilot'
import { counted, formatCount } from '../lib/format'
import { scriptsBadgeTitle, type ScriptsBadge } from '../lib/scriptsTab'
import { badgeTitle } from '../lib/securityTab'
import type { GitHubThreadsState } from '../lib/useGitHubThreads'
import type { NotificationsState } from '../lib/useNotifications'
import type { ServiceStatusState } from '../lib/useServiceStatus'
import type { Account, AppNotification, BudgetGauge, NotificationsTab, Settings } from '../platform'
import { AccountMenu } from './AccountMenu'
import { BetaBadge } from './BetaBadge'
import { BudgetMenu } from './BudgetMenu'
import { toolbarClass } from './controls'
import { GitHubThreadsMenu } from './GitHubThreadsMenu'
import { Logo } from './Logo'
import { NotificationsMenu } from './NotificationsMenu'
import { SearchField, type SearchFieldProps } from './SearchField'
import { ServiceStatusMenu } from './ServiceStatusMenu'
import { Spinner } from './Spinner'

// View is the page the window shows. Settings is opened from the account menu (or ⌘,)
// rather than from a tab.
export type View =
  'inbox' | 'notifications' | 'autopilot' | 'security' | 'worktrees' | 'prompts' | 'scripts' | 'settings'

// tabs are the view tabs, in their order: Notifications sits beside the Inbox, and
// Autopilot and Security after it, so none moves when Scripts comes and goes at the end.
const tabs: readonly { id: View; label: string }[] = [
  { id: 'inbox', label: 'Inbox' },
  { id: 'notifications', label: 'Notifications' },
  { id: 'autopilot', label: 'Autopilot' },
  { id: 'security', label: 'Security' },
  { id: 'worktrees', label: 'Worktrees' },
  { id: 'prompts', label: 'Prompts' },
  { id: 'scripts', label: 'Scripts' },
]

export interface AppHeaderProps {
  view: View
  onViewChange: (view: View) => void
  // account is null until the inbox has loaded, and gauge until the budgets have.
  account: Account | null
  gauge: BudgetGauge | null
  // onBudgetCheck reads every budget from GitHub now; the budget menu asks while it is open.
  onBudgetCheck?: () => void
  // budgetOpenRequest opens the budget menu's panel each time it rises above 0, as a click
  // on a budget's draining notification asks.
  budgetOpenRequest?: number
  // serviceStatus is where the services the user watches stand (GitHub, Claude, OpenAI),
  // which shows a warning beside the budget gauge while a part watched has a problem, and
  // each provider watched in the account menu's Service status, with Check again; without
  // it there is neither. onServiceStatusSettings opens Settings → Service status, where the user
  // chooses what to watch; it defaults to onOpenSettings.
  serviceStatus?: ServiceStatusState
  onServiceStatusSettings?: () => void
  // inboxCount is how many items are in the inbox; the Inbox tab shows it when it is not 0.
  inboxCount?: number
  // inboxRefreshing is set while a whole refresh of the inbox runs, whoever started it;
  // the Inbox tab shows a small spinner beside its count, so a refresh shows from any page.
  inboxRefreshing?: boolean
  // worktreeCount is how many linked worktrees are on disk, and worktreeAttention how many
  // of them are done on GitHub. The Worktrees tab shows the count when it is not 0, marked
  // when some are done.
  worktreeCount?: number
  worktreeAttention?: number
  // scripts is the Scripts tab's badge while the tab shows, or null while it doesn't: no
  // integration is on (D2).
  scripts?: ScriptsBadge | null
  // autopilot is the Autopilot tab's badge: the agents working, an amber dot while
  // something waits for the user, and a red dot while a routine is broken or can't run;
  // or null while the tab doesn't show: Autopilot (beta) is off. The tab, while it shows,
  // is marked Beta.
  autopilot?: AutopilotBadge | null
  // security is the Security tab's badge: its open cards, as the Open list counts them, and
  // how many of them ask something of the user, which mark it with an amber dot; or null
  // while the tab doesn't show: Security alerts (beta) is off. The tab, while it shows, is
  // marked Beta.
  security?: { badge: number; asking: number } | null
  onOpenSettings: () => void
  // notifications is the notification history the bell shows; without it there is no bell.
  // onOpenNotification shows an entry's item, and onNotificationSettings opens their
  // settings. onViewAll opens the Notifications page on a tab, as each quick view's View
  // all does. The Notifications tab counts the unread of both the bell and the GitHub
  // button.
  notifications?: NotificationsState
  onOpenNotification?: (entry: AppNotification) => void
  onNotificationSettings?: () => void
  onViewAll?: (tab: NotificationsTab) => void
  // githubThreads is the user's GitHub notifications, which the button beside the bell
  // shows; without it there is no button. settings are the stored settings, or null until
  // they load, which say whether the app reads the notifications and clears them on its
  // own. onGitHubThreadsSettings opens their settings, and onSettingsSaved receives the
  // settings as stored after the button turned automatic clearing on.
  githubThreads?: GitHubThreadsState
  settings?: Settings | null
  onGitHubThreadsSettings?: () => void
  // runs is what a failed workflow run's line in the button's panel shows and does.
  runs?: RunRows | undefined
  onSettingsSaved?: (settings: Settings) => void
  // search is the current page's filter field, or undefined on a page with none, and
  // searchRef reaches its text field, for ⌘F to focus it.
  search?: SearchFieldProps | undefined
  searchRef?: RefObject<HTMLInputElement | null>
  // sandbox marks a window running on a sandbox's data (--data-dir), never the user's
  // own, with a Test data chip beside the logo.
  sandbox?: boolean
}

// TabCount is what a view tab counts: how many, what that means, whether some of them
// need a look (an amber dot), and whether something failed (a red dot).
interface TabCount {
  count: number
  title: string
  attention: boolean
  failed?: boolean
  // live is whether the tab's work runs now, which its dot shows: Autopilot's alone.
  live?: AutopilotLive
}

// worktreesTitle explains the Worktrees tab's count.
function worktreesTitle(count: number, attention: number): string {
  const worktrees = counted(count, 'linked worktree', 'linked worktrees')

  return attention > 0 ? `${worktrees}, ${formatCount(attention)} done on GitHub but still on disk` : worktrees
}

// githubInbox is how many notifications the user's GitHub inbox holds, read or unread, as
// the GitHub tab's Inbox lists them: Done, not a read, takes one out. Counted only while
// the app reads them, as the settings say before the mirror does.
function githubInbox(props: AppHeaderProps): number {
  const status = props.githubThreads?.snapshot?.status

  if (props.settings?.githubNotifications.read === false || status?.reading !== true) {
    return 0
  }

  return status.count
}

// notificationsTitle explains the Notifications tab's count: "3 unread in <app> · 12 in
// your GitHub inbox", each part only when it counts something.
function notificationsTitle(own: number, github: number): string {
  return [
    own > 0 ? `${formatCount(own)} unread in ${brand.name}` : '',
    github > 0 ? `${formatCount(github)} in your GitHub inbox` : '',
  ]
    .filter((part) => part !== '')
    .join(' · ')
}

// tabCount is the count a tab shows; Prompts and Settings show none. Notifications counts what its
// tabs list first: the app's own unread and the GitHub inbox, together. Autopilot counts the agents
// working, with an amber dot while something waits for the user and a red one while a routine is
// broken or can't run, and says whether it runs now (live). Security counts the repositories with
// open alerts (its open repository cards), with an amber dot while one asks something of the user.
// Scripts counts the runs going, with a red dot after a run failed until it is opened, and an amber
// one while a tool that's on can't be used.
function tabCount(id: View, props: AppHeaderProps): TabCount {
  const { inboxCount = 0, worktreeCount = 0, worktreeAttention = 0, scripts = null, autopilot = null } = props

  switch (id) {
    case 'autopilot':
      return autopilot === null
        ? { count: 0, title: '', attention: false }
        : {
            count: autopilot.count,
            title: autopilot.title,
            attention: autopilot.attention,
            failed: autopilot.failed,
            live: autopilot.live,
          }
    case 'inbox':
      return {
        count: inboxCount,
        title: counted(inboxCount, 'item in the inbox', 'items in the inbox'),
        attention: false,
      }
    case 'notifications': {
      const own = props.notifications?.log.unread ?? 0
      const github = githubInbox(props)

      return { count: own + github, title: notificationsTitle(own, github), attention: false }
    }
    case 'worktrees':
      return {
        count: worktreeCount,
        title: worktreesTitle(worktreeCount, worktreeAttention),
        attention: worktreeAttention > 0,
      }
    case 'security':
      return props.security === null || props.security === undefined
        ? { count: 0, title: '', attention: false }
        : {
            count: props.security.badge,
            title: badgeTitle(props.security.badge, props.security.asking),
            attention: props.security.asking > 0,
          }
    case 'scripts':
      return scripts === null
        ? { count: 0, title: '', attention: false }
        : {
            count: scripts.running,
            title: scriptsBadgeTitle(scripts),
            attention: scripts.blocked,
            failed: scripts.failed,
          }
    default:
      return { count: 0, title: '', attention: false }
  }
}

// AppHeader is the window's single toolbar, sitting beside the macOS window controls:
// the logo, the view tabs (Inbox, Notifications, Autopilot while Autopilot (beta) is on,
// marked Beta, and Worktrees with their counts, Prompts, and Scripts while an integration
// is on), and on the
// right the page's filter field, the notification bell, the GitHub notifications button,
// a warning while a service the user watches reports a problem, the API budget gauge, and
// the account menu. The filter gives way first as the window narrows; the logo and the tabs
// keep their size. The bar itself drags the window
// (--wails-draggable), double-clicking it zooms, and the controls opt out so they take
// clicks. The left inset clears the traffic lights. The bar's height and that inset line
// it up with the native window controls, which keep their size whatever the text size, so
// both stay in px while everything inside the bar follows the text size.
export function AppHeader(props: AppHeaderProps) {
  const {
    view,
    onViewChange,
    account,
    gauge,
    onBudgetCheck,
    budgetOpenRequest,
    serviceStatus,
    onOpenSettings,
    notifications,
    onOpenNotification = () => undefined,
    onNotificationSettings = onOpenSettings,
    onViewAll,
    githubThreads,
    settings = null,
    onGitHubThreadsSettings = onOpenSettings,
    runs,
    onServiceStatusSettings = onOpenSettings,
    onSettingsSaved = () => undefined,
    search,
    searchRef,
    sandbox = false,
  } = props

  return (
    <header className={`${toolbarClass} relative z-30`}>
      <h1 className="flex shrink-0">
        <Logo />
      </h1>
      {sandbox && (
        <span
          title="This window runs on fresh test data, not yours: magex app:run goes back to your own."
          className="-ml-2 shrink-0 rounded-full border border-warning/60 bg-warning/10 px-2 py-px text-caption font-semibold whitespace-nowrap text-warning"
        >
          Test data
        </span>
      )}
      {/* The tabs run the bar's full height, so the open one's accent line sits on the bar's
          bottom edge, as the page tabs' lines below it do (Tabs), and the whole column
          takes a click. */}
      <nav aria-label="Views" className="flex shrink-0 items-stretch gap-0.5 self-stretch [--wails-draggable:no-drag]">
        {tabs.map(({ id, label }) => {
          if (
            (id === 'scripts' && (props.scripts ?? null) === null) ||
            (id === 'autopilot' && props.autopilot === null) ||
            (id === 'security' && (props.security ?? null) === null)
          ) {
            return null
          }

          const { count, title, attention, failed = false, live = 'off' } = tabCount(id, props)
          const badged = count > 0 || attention || failed

          return (
            <button
              key={id}
              type="button"
              aria-pressed={view === id}
              aria-label={label}
              title={badged || live !== 'off' ? title : undefined}
              onClick={() => {
                onViewChange(id)
              }}
              className="group relative flex items-center outline-none"
            >
              {/* The open tab reads in full text over an accent line on the bar's edge, the
                  line growing out from its middle as the tab opens; a hovered one shows its
                  pill, and the keyboard's focus rings the pill rather than the column. */}
              <span className="flex items-center gap-1.5 rounded-md px-2.5 py-1 text-sm font-medium text-muted transition-colors group-hover:bg-raised group-hover:text-text group-focus-visible:outline-2 group-focus-visible:outline-offset-2 group-focus-visible:outline-accent group-aria-pressed:text-text">
                {/* Autopilot's dot: a soft steady glow while it runs, breathing while an
                    agent works, none while it runs nothing. */}
                {live !== 'off' && (
                  <span
                    data-testid={`${id}-live`}
                    data-live={live}
                    aria-hidden="true"
                    className={`size-1.5 shrink-0 rounded-full bg-accent text-accent ${
                      live === 'working' ? 'motion-safe:animate-breathe' : 'ring-2 ring-accent/25'
                    }`}
                  />
                )}
                {label}
                {(id === 'autopilot' || id === 'security') && <BetaBadge />}
                {id === 'inbox' && props.inboxRefreshing === true && (
                  <span data-testid="inbox-refreshing" title="Refreshing from GitHub…" className="flex">
                    <Spinner className="size-3" />
                  </span>
                )}
                {/* The pill sits one step above the tab: raised on the bar, border on a
                  hovered tab, and the accent's tint on the open one, as a page tab's count
                  is. */}
                {badged && (
                  <span
                    data-testid={`${id}-count`}
                    className="flex items-center gap-1 rounded-full bg-raised px-1.5 text-caption leading-[1.125rem] font-medium tabular-nums transition-colors group-hover:bg-border group-aria-pressed:bg-accent/14 group-aria-pressed:text-text"
                  >
                    {failed && (
                      <span
                        data-testid={`${id}-failed`}
                        aria-hidden="true"
                        className="size-1.5 rounded-full bg-danger"
                      />
                    )}
                    {attention && (
                      <span
                        data-testid={id === 'worktrees' ? 'worktree-attention' : `${id}-attention`}
                        aria-hidden="true"
                        className="size-1.5 rounded-full bg-warning"
                      />
                    )}
                    {count > 0 && formatCount(count)}
                  </span>
                )}
              </span>
              <span
                aria-hidden="true"
                className="absolute inset-x-2.5 -bottom-px h-0.5 scale-x-50 rounded-full bg-accent opacity-0 transition-[opacity,scale] duration-200 ease-out group-aria-pressed:scale-x-100 group-aria-pressed:opacity-100 motion-reduce:transition-none"
              />
            </button>
          )
        })}
      </nav>
      <div className="ml-auto flex min-w-0 items-center gap-1 [--wails-draggable:no-drag]">
        {/* Each page has a field of its own, so its list and caret start afresh. */}
        {search !== undefined && <SearchField key={view} {...search} inputRef={searchRef} />}
        {notifications !== undefined && (
          <NotificationsMenu
            notifications={notifications}
            onOpen={onOpenNotification}
            onSettings={onNotificationSettings}
            onViewAll={
              onViewAll === undefined
                ? undefined
                : () => {
                    onViewAll('app')
                  }
            }
          />
        )}
        {githubThreads !== undefined && (
          <GitHubThreadsMenu
            threads={githubThreads}
            settings={settings}
            onSettings={onGitHubThreadsSettings}
            runs={runs}
            onSettingsSaved={onSettingsSaved}
            onViewAll={
              onViewAll === undefined
                ? undefined
                : () => {
                    onViewAll('github')
                  }
            }
          />
        )}
        {serviceStatus !== undefined && (
          <ServiceStatusMenu service={serviceStatus} onChooseWatch={onServiceStatusSettings} />
        )}
        <BudgetMenu gauge={gauge} onCheck={onBudgetCheck} openRequest={budgetOpenRequest} />
        <AccountMenu
          account={account}
          service={serviceStatus}
          onOpenSettings={onOpenSettings}
          onChooseWatch={onServiceStatusSettings}
        />
      </div>
    </header>
  )
}

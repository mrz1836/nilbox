import {
  lazy,
  startTransition,
  Suspense,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'

import { all, attempt } from '../../lib/call'
import { counted, formatCount } from '../../lib/format'
import {
  adminOnlyRepos,
  alertsOnRepo,
  capabilityLine,
  listLabels,
  sectionsOf,
  unreadableLine,
  warningsLine,
} from '../../lib/security'
import { findCard, securityTabs, type SecurityTab } from '../../lib/securityTab'
import { filterView } from '../../lib/securityFilter'
import { fixCard, fixName } from '../../lib/securityFix'
import { batchesByTask, batchOf } from '../../lib/securityFollow'
import { narrowPackage } from '../../lib/securityPackage'
import {
  lensChoices,
  listCount,
  listTabTitle,
  repoCardsOf,
  scopeUnits,
  sortChoicesOf,
  type RepoFixScope,
  type ShownRepoCard,
} from '../../lib/securityRepo'
import type { BulkPick } from '../../lib/securityBulkFix'
import type { FixPreset } from '../../lib/securityRepoFix'
import {
  doneEntries,
  entriesName,
  noSelection,
  noUnits,
  pickedIn,
  picksName,
  prunedSelection,
  rangeOf,
  triageBatches,
  triageEntries,
  wholeTicked,
  withCard,
  withoutUnits,
  withUnit,
  type Selection,
  type TriageEntry,
} from '../../lib/securitySelect'
import { cardSessionsById, repoSessionsById, sessionsById } from '../../lib/securitySessions'
import { shareView } from '../../lib/securityShare'
import { formatAgo, formatUntil, formatWhen } from '../../lib/time'
import { snoozeEnd } from '../../lib/triage'
import type { SecurityState } from '../../lib/useSecurity'
import { useClock, useNowAs } from '../../lib/useNow'
import {
  checkSecurityNow,
  cloneRepository,
  copyText,
  dismissSecurity,
  refreshSecurityCard,
  restoreSecurity,
  securityCardsIn,
  setSecurityLens,
  setSecuritySortOrder,
  setSecurityWarningsHidden,
  repoFixPlan,
  snoozeSecurity,
  type AgentInfo,
  type AgentSession,
  type DefaultPrompts,
  type Prompt,
  type RepoRules,
  type Settings,
  type SecurityAlertKind,
  type SecurityCard,
  type SecurityFixPlan,
  type SecurityLens,
  type SecurityPull,
  type SecurityRepoCard,
  type SecuritySection,
  type SecuritySortOrder,
  type SecurityTarget,
  type SecurityView as View,
} from '../../platform'
import { CommandLine } from '../CommandLine'
import { ErrorText, ghostButtonClass, Segmented } from '../controls'
import { ErrorBanner } from '../ErrorBanner'
import { BoxIcon, ChecklistIcon, FolderIcon } from '../icons'
import type { RepoRuleActions } from '../ItemMenu'
import {
  FilterHides,
  ListHeader,
  listFrameClass,
  ListNote,
  NoMatches,
  NoMatchesHere,
  setAsideTab,
  type Elsewhere,
} from '../ListSection'
import { LoadMore } from '../LoadMore'
import { SortControl } from '../ListSortControl'
import { RefreshBar } from '../RefreshBar'
import { RelativeTime } from '../RelativeTime'
import { TabPanel } from '../Tabs'
import { Toast, type ToastMessage } from '../Toast'
import { ruleChange } from '../useItemActions'
import { BulkBar, BulkFoot } from './BulkBar'
import type { default as StripComponent, PostureStripProps, SetFilter } from './PostureStrip'
import { RepoCardView } from './RepoCard'
import { openPullWith, SecurityCardView } from './SecurityCard'
import { SecurityGuideDialog } from './SecurityGuide'
import { FixChecksContext, RepoTriage, type SecurityActions } from './SecurityRow'
import { SweepProgress } from './SweepProgress'

// SecurityRequest asks the tab to show a card, by its key, which App found from what asked
// (the menu bar's Security group, a banner, a pull request's chip), having opened its list;
// seq numbers the requests, so asking for the same card again shows it again.
export interface SecurityRequest {
  key: string
  seq: number
}

// highlightMs is how long a card asked for stays marked once it has scrolled into view.
const highlightMs = 4000

// pageSize is how many cards a list draws at first, and how many more each time its end
// comes near: enough to fill a tall window twice, few enough to draw at once.
const pageSize = 40

// lensFirst is how many cards a list draws at first after a change of lens, the rest of its
// first page following a frame later: a tall window's screenful. Every card of the other
// lens is new, each to render, style, and lay out (a card by fix about 1.5 ms in the app's
// WebKit), so the other lens shows a screenful sooner than its whole first page would.
const lensFirst = 16

// cardsIn are a section's cards in lens: its cards by fix, or its repositories' cards.
function cardsIn(section: SecuritySection, lens: SecurityLens): readonly { key: string }[] {
  return lens === 'repo' ? section.repos : section.cards
}

// indexOfCard is where in sections, counted across them in order, the first card of key
// in lens is, or -1 when none is.
function indexOfCard(sections: readonly SecuritySection[], key: string, lens: SecurityLens): number {
  let at = 0

  for (const section of sections) {
    const cards = cardsIn(section, lens)
    const i = cards.findIndex((c) => c.key === key)

    if (i >= 0) {
      return at + i
    }

    at += cards.length
  }

  return -1
}

// Drawn is a section as the list draws it: the section, whose heading counts and sets
// aside all of it, and the cards of it drawn, by fix or the repositories', by the lens.
interface Drawn {
  section: SecuritySection
  cards: readonly SecurityCard[]
  repos: readonly SecurityRepoCard[]
}

// upTo are sections as the list draws the first count of their cards in lens: each whole,
// but the last, which is cut at count, and none after it.
function upTo(sections: readonly SecuritySection[], count: number, lens: SecurityLens): Drawn[] {
  const out: Drawn[] = []
  let left = count

  for (const section of sections) {
    if (left <= 0) {
      break
    }

    const all = cardsIn(section, lens)
    const n = Math.min(all.length, left)
    const cut = <T,>(list: readonly T[]) => (list.length <= n ? list : list.slice(0, n))

    out.push(
      lens === 'repo'
        ? { section, cards: [], repos: cut(section.repos) }
        : { section, cards: cut(section.cards), repos: [] },
    )
    left -= n
  }

  return out
}

// Left is the view of the lens the tab showed before its lens last changed, and the view the
// change showed (to): while the tab still shows that very view, no read since has changed
// it, so as far as the tab knows nothing the lens left was built from has changed either.
interface Left {
  view: View
  to: View
}

// leftOf is what the tab keeps of the lens it left once it shows view, having shown was: was
// itself when view is of another lens; left, as it was, while view is was (a read that
// changed nothing); and nothing once a read changed the view.
function leftOf(was: View | null, view: View | null, left: Left | null): Left | null {
  if (view === was) {
    return left
  }

  return was !== null && view !== null && was.lens !== view.lens ? { view: was, to: view } : null
}

// FixDialog loads on the first Fix…, and RepoFixDialog on the first repository's ✦ Fix…,
// so neither the first paint nor the tab's own code carries them.
const FixDialog = lazy(() => import('./FixDialog'))
const RepoFixDialog = lazy(() => import('./RepoFixDialog'))
// BulkFixDialog, select mode's Fix, one session each, loads on its first opening too.
const BulkFixDialog = lazy(() => import('./BulkFixDialog'))

// The posture strip is a chunk of its own, which starts loading with the tab's own code, so
// the inbox's first paint never pays for it. loadedStrip is its component once its code is
// in.
let loadedStrip: typeof StripComponent | null = null

const loadStrip = () =>
  import('./PostureStrip').then((m) => {
    loadedStrip = m.default

    return m.default
  })

void loadStrip()

// StripSlot draws the strip once its code is in, and nothing until then. It never suspends,
// as a lazy component's first render does even with its code in: a render thrown away for
// it would draw the tab's cards again.
function StripSlot(props: PostureStripProps) {
  const [Strip, setStrip] = useState(() => loadedStrip)

  useEffect(() => {
    if (Strip !== null) {
      return undefined
    }

    let live = true

    void loadStrip().then((c) => {
      if (live) {
        setStrip(() => c)
      }
    })

    return () => {
      live = false
    }
  }, [Strip])

  return Strip === null ? null : <Strip {...props} />
}

// Fixing is the card the Fix dialog is open on, by its key, the repository whose Fix…
// opened it, listed first, and the prompt its ▾ chose, 0 for its kind's default; and, for
// a leaked secret asked for from a repository's card, the card as the fix lens read it
// (CardsIn), since the repository lens's view holds no card by fix.
interface Fixing {
  key: string
  first: string
  promptId: number
  card?: SecurityCard | undefined
}

// RepoFixing is the repository whose own Fix dialog is open, as its card says it, and the
// scope its ✦ Fix… or ▾ chose.
interface RepoFixing {
  owner: string
  name: string
  cloned: boolean
  scope: RepoFixScope
  preset: FixPreset | null
}

// fixPreset is the scope a repository's Fix dialog opens on in Custom's place for card, as
// its ✦ Fix… or ▾ chose scope: the next pass it offers (RepoCard.next), or, while the list's
// filter narrows the card, the fixes it shows in scope (the card as full, its card in the
// view the tab holds), so the dialog sends what the card counted; null for neither, when
// the card shows every fix of the scope.
function fixPreset(card: SecurityRepoCard, full: SecurityRepoCard | undefined, scope: RepoFixScope): FixPreset | null {
  if (scope === 'next') {
    return { label: 'Next pass', keys: card.next?.units ?? [] }
  }

  const taken = scope === 'choose' ? 'all' : scope
  const inView = scopeUnits(card.units, taken).map((u) => u.key)
  const all = full === undefined ? inView : scopeUnits(full.units, taken).map((u) => u.key)

  return inView.length === all.length && inView.every((k) => all.includes(k))
    ? null
    : { label: 'In view', keys: inView }
}

// secretCard is the leaked secret's card by fix with key, its repositories from every
// list, as the fix lens reads it for the moment, never keeping it (CardsIn): a repository's
// card asks for it, whose view holds no card by fix; null once no list holds it.
async function secretCard(key: string): Promise<SecurityCard | null> {
  const read = await attempt(securityCardsIn('fix', ''))

  return read.ok && read.data.view !== null ? fixCard(read.data.view, key) : null
}

// listTitle names the tab's list, its tabs, and its sort ("Sort alerts by").
const listTitle = 'alerts'

// filterWords say what the toolbar's filter looks at, under No items match.
const filterWords =
  'The filter looks at the alerts in every list, snoozed and dismissed ones too: their packages, rules, secrets, GHSA and CVE IDs, repositories, and manifests, and the keys kind:, severity:, scope:, repo:, package:, state:, and is:.'

export interface SecurityViewProps {
  security: SecurityState
  // tab is the list shown, which App keeps so the toolbar's field counts what it shows.
  tab: SecurityTab
  onTab: (tab: SecurityTab) => void
  // query is the toolbar's filter, and onClearQuery clears it.
  query: string
  onClearQuery: () => void
  // onFilterBy adds a filter to the toolbar's query, or takes it away, from a row's
  // repository, as an inbox card's does.
  onFilterBy?: ((key: string, value: string) => void) | undefined
  // onSetFilter toggles one value of a key in the toolbar's query as typed (App's
  // setFilter), from the posture strip's tiles and switches, which show only with it.
  onSetFilter?: SetFilter | undefined
  request: SecurityRequest | null
  // onOpenCard shows a card by its key as a card asked for elsewhere is shown, in its lens,
  // looked for first in the list tab: a repository's fix's card by fix (Also in), which has
  // Go keep the fix lens first, as the user's choice.
  onOpenCard?: ((key: string, tab: SecurityTab) => void) | undefined
  agents: readonly AgentInfo[]
  // sessions are the window's agent sessions, the list the inbox's cards follow
  // (useSessions), where the cards and rows find theirs by ID.
  sessions: readonly AgentSession[]
  // prompts are the prompt library, and defaultPrompts the default of each slot (null while
  // they load), App's launch configuration: a card's ✦ Fix… is named for the prompt its
  // dialog opens on, and says Fix… without them.
  prompts?: readonly Prompt[] | undefined
  defaultPrompts?: DefaultPrompts | null | undefined
  // repoRules are the pinned and muted repositories and orgs, from the settings, which a
  // card's menu pins and mutes its repositories by, as an inbox card's does; onSettingsSaved
  // receives the settings as stored after each change, and onRepoRuleSettings opens them in
  // Settings → Repositories. Without repoRules, no card offers them.
  repoRules?: RepoRules | undefined
  onSettingsSaved?: ((settings: Settings) => void) | undefined
  onRepoRuleSettings?: (() => void) | undefined
  snoozeDays: number
  // onSnoozeSettings opens the snooze settings, from a snooze's menu.
  onSnoozeSettings?: (() => void) | undefined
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

// SweepStatus says how the sweep stands, beside Check now, where the inbox says when it
// last refreshed: while a sweep reads, how far it has got (SweepProgress), where the inbox
// shows its own; else when the last sweep read, and what held or stopped it.
function SweepStatus({ security, sweeping, error }: { security: SecurityState; sweeping: boolean; error: string }) {
  const status = security.status
  const held = useNowAs((now) =>
    status === null || status.heldUntil === ''
      ? ''
      : `REST reads wait for the budget, ${formatUntil(now, status.heldUntil)}`,
  )

  return (
    <span data-sweep className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      {sweeping ? (
        <SweepProgress progress={security.progress} />
      ) : (
        <span className="text-muted">
          {status === null || status.sweptAt === '' ? (
            'Not read yet'
          ) : (
            <>
              Read <RelativeTime iso={status.sweptAt} show={formatAgo} />
            </>
          )}
        </span>
      )}
      {held !== '' && <span className="text-warning">{held}</span>}
      {status !== null && status.error !== '' && <span className="text-warning">{status.error}</span>}
      <ErrorText error={error} />
    </span>
  )
}

// Disclosure is a notice's "· Show" that unfolds its list, and folds it again.
function Disclosure({ open, controls, onToggle }: { open: boolean; controls: string; onToggle: () => void }) {
  // Its words are Show and Hide, as the app's other disclosures' are.
  return (
    <>
      <span aria-hidden="true"> · </span>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={controls}
        onClick={onToggle}
        className="font-medium underline-offset-2 hover:underline"
      >
        {open ? 'Hide' : 'Show'}
      </button>
    </>
  )
}

// Notices are what the sweep couldn't read, as the inbox's banners say what holds it up,
// each hideable as they are (ErrorBanner's close), on this Mac, until what it says changes:
// the warning that some repositories' lists can't be read, or that a kind needs a scope,
// with the command that grants it, never as clean; and, quietly, where secret scanning
// isn't read because GitHub shows it to admins alone. Each is one short line, with its list
// in a disclosure once it holds more than one thing. A notice shows while any of what it
// says isn't hidden, so one that changes shows whole again. While sample alerts stand in
// (samples), Go keeps nothing hidden, the notices being the samples', so a close hides them
// until the window reloads.
function Notices({ security, samples }: { security: SecurityState; samples: boolean }) {
  const status = security.status
  const id = useId()
  const [error, setError] = useState('')
  // Each notice unfolds its own list, the other staying as it is.
  const [warningsOpen, setWarningsOpen] = useState(false)
  const [adminsOpen, setAdminsOpen] = useState(false)
  // closed are the keys closed while samples stand in, which Go keeps no record of.
  const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set())

  if (status === null) {
    return null
  }

  const hidden = (w: { key: string; hidden: boolean }) => w.hidden || closed.has(w.key)
  const warnings = [...status.unreadable, ...status.scopes]
  const warned = warnings.some((w) => !hidden(w))
  const admins = adminOnlyRepos(status)
  const adminsShown = status.adminOnly.some((u) => !hidden(u))

  const hide = (keys: string[]) => {
    setError('')

    if (samples) {
      setClosed((was) => new Set([...was, ...keys]))

      return
    }

    void attempt(setSecurityWarningsHidden(keys, true)).then((result) => {
      if (result.ok) {
        security.setStatus(result.data)
      } else {
        setError(result.error)
      }
    })
  }

  // single is the one warning a notice says whole, with nothing to unfold.
  const single = status.scopes.length === 0 && status.unreadable.length === 1 ? status.unreadable[0] : undefined

  return (
    <>
      {warned && (
        <ErrorBanner
          tone="warning"
          closeLabel="Hide these warnings"
          onClose={() => {
            hide(warnings.map((w) => w.key))
          }}
        >
          <div data-readability className="flex flex-col gap-1.5">
            <p>
              {single === undefined ? warningsLine(status.unreadable, status.scopes) : unreadableLine(single)}
              {single === undefined && (
                <Disclosure
                  open={warningsOpen}
                  controls={`${id}-warnings`}
                  onToggle={() => {
                    setWarningsOpen(!warningsOpen)
                  }}
                />
              )}
            </p>
            {single === undefined && warningsOpen && (
              <div id={`${id}-warnings`} className="flex flex-col gap-1.5 text-xs">
                {status.unreadable.length > 0 && (
                  <ul aria-label="What can’t be read" className="flex flex-col gap-0.5">
                    {status.unreadable.map((u) => (
                      <li key={u.key} data-warning={u.key}>
                        {unreadableLine(u)}
                      </li>
                    ))}
                  </ul>
                )}
                {status.scopes.map((p) => (
                  <div key={p.key} data-warning={p.key} className="flex flex-col gap-1 text-muted">
                    <p>Grant one of the scopes GitHub takes {listLabels[p.kind]} with, then Check now:</p>
                    <CommandLine command={p.command} />
                  </div>
                ))}
              </div>
            )}
          </div>
        </ErrorBanner>
      )}
      {adminsShown && (
        <ErrorBanner
          tone="muted"
          closeLabel="Hide this note"
          onClose={() => {
            hide(status.adminOnly.map((u) => u.key))
          }}
        >
          <div data-admin-only className="flex flex-col gap-1.5">
            <p>
              Secret scanning isn’t read on {counted(admins.length, 'repository', 'repositories')}
              <span aria-hidden="true"> · </span>
              shown only to admins
              <Disclosure
                open={adminsOpen}
                controls={`${id}-admins`}
                onToggle={() => {
                  setAdminsOpen(!adminsOpen)
                }}
              />
            </p>
            {adminsOpen && (
              <ul
                id={`${id}-admins`}
                aria-label="Repositories whose secret scanning only admins see"
                className="flex flex-col gap-0.5 text-xs"
              >
                {admins.map((repo) => (
                  <li key={repo}>{repo}</li>
                ))}
              </ul>
            )}
          </div>
        </ErrorBanner>
      )}
      <ErrorText error={error} />
    </>
  )
}

// emptyWords is what an empty list says in place of its cards, as an inbox list's tab says
// it (ListNote): on Open, that nothing is open, never as clean while some repository can't
// be read or its secret scanning is its admins' alone, with what the sweeps can read and what
// the user set aside; on Snoozed and Dismissed, what comes there.
function emptyWords(tab: SecurityTab, security: SecurityState, view: View): string {
  if (tab === 'snoozed') {
    return 'Nothing snoozed. A snoozed alert comes back to Open on its own when its time is up.'
  }

  if (tab === 'dismissed') {
    return 'Nothing dismissed. A dismissed alert stays here until you restore it, while GitHub keeps it open.'
  }

  const status = security.status
  const partial = (status?.unreadable.length ?? 0) > 0 || (status?.adminOnly.length ?? 0) > 0
  const learned = status !== null && status.learned !== '' ? status.learned : capabilityLine(status)

  return [partial ? 'Nothing open that the sweep could read.' : 'Nothing open.', learned, setAsideLine(view)]
    .filter((p) => p !== '')
    .join(' ')
}

// setAsideLine says what the user set aside on this Mac, "1 snoozed, 10 dismissed on this
// Mac.", or "" for nothing.
function setAsideLine(view: View): string {
  const snoozed = listCount(view, 'snoozed')
  const dismissed = listCount(view, 'dismissed')
  const parts = [
    snoozed > 0 ? `${formatCount(snoozed)} snoozed` : '',
    dismissed > 0 ? `${formatCount(dismissed)} dismissed` : '',
  ].filter((p) => p !== '')

  return parts.length === 0 ? '' : `${parts.join(', ')} on this Mac.`
}

// snoozedUntil is when what a snooze set aside comes back, as Go answered it: its card's
// time, its first alert's, or its repository's; '' when the view doesn't say.
function snoozedUntil(view: View, targets: readonly SecurityTarget[]): string {
  const first = targets[0]

  if (first === undefined) {
    return ''
  }

  // A repository's card in its lens says its own snooze.
  const repo = repoCardsOf(view.shown.snoozed).find((r) => first.of === 'repo' && r.repoKey === first.key)

  if (repo !== undefined && repo.snoozedUntil !== '') {
    return repo.snoozedUntil
  }

  for (const card of [...view.snoozed, ...view.open]) {
    if (first.of === 'card' && card.key === first.key) {
      return card.snoozedUntil
    }

    for (const row of card.rows) {
      const alert = row.alerts.find((a) => a.key === first.key)

      if (first.of === 'alert' && alert !== undefined && alert.snoozedUntil !== '') {
        return alert.snoozedUntil
      }

      if (first.of === 'repo' && row.repoKey === first.key && row.snoozedUntil !== '') {
        return row.snoozedUntil
      }
    }
  }

  return ''
}

// SectionHeading is a section's quiet heading in the Repo and Org orders, kept in sight as
// its cards scroll: the repository or the owner, whether it is pinned, and how many cards it
// holds. A repository's heading also sets the whole repository aside or brings it back
// (RepoTriage): every alert on it, those GitHub raises there later too; not one whose cards
// in Open are rows the clones alone raise, with no alert of the repository's own to set
// aside.
function SectionHeading({
  section,
  tab,
  lens,
  actions,
}: {
  section: SecuritySection
  tab: SecurityTab
  lens: SecurityLens
  actions: SecurityActions
}) {
  const whole = section.repo !== '' && (tab !== 'open' || section.cards.some((c) => c.alerts > 0))
  const count =
    lens === 'repo'
      ? counted(section.repos.length, 'repository', 'repositories')
      : counted(section.cards.length, 'card', 'cards')

  return (
    <div className="sticky top-0 z-30 flex min-h-8 items-center gap-2 border-b border-border bg-surface px-4 text-xs text-muted">
      <h3 className="min-w-0 flex-1 truncate py-1.5">
        <span className="font-semibold text-text">{section.heading}</span>
        {section.pinned && <span className="ml-1.5">· pinned</span>}
        <span className="ml-1.5">· {count}</span>
      </h3>
      {whole && (
        <RepoTriage repoKey={section.repo} repo={section.heading} tab={tab} aside={section} actions={actions} />
      )}
    </div>
  )
}

// useTriage runs the tab's triage as the inbox's cards do theirs (useItemActions): each
// change sets what Go answered as the view at once, and says so in the inbox's toast,
// "Snoozed until Tue 9:00 AM", "Dismissed", "Unsnoozed", or "Restored", with what it was
// as its detail, and Undo after a snooze or a dismissal; a refusal says why.
function useTriage(security: SecurityState) {
  const clock = useClock()
  const [toast, setToast] = useState<ToastMessage | null>(null)
  const seq = useRef(0)

  const say = (message: Omit<ToastMessage, 'id'>) => {
    seq.current += 1
    setToast({ ...message, id: seq.current })
  }

  const run = (
    what: string,
    name: string,
    call: Promise<View>,
    text: (view: View) => string,
    undo?: () => Promise<View>,
  ) => {
    void attempt(call).then((result) => {
      if (!result.ok) {
        say({ text: `Could not ${what} “${name}”`, detail: result.error, tone: 'error' })

        return
      }

      security.setView(result.data)
      say({
        text: text(result.data),
        detail: name,
        ...(undo === undefined
          ? {}
          : {
              undo: () => {
                setToast(null)
                void attempt(undo()).then((back) => {
                  if (back.ok) {
                    security.setView(back.data)
                  } else {
                    say({ text: `Could not restore “${name}”`, detail: back.error, tone: 'error' })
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
      run(
        'snooze',
        name,
        snoozeSecurity(targets, days),
        (view) => {
          const now = clock.getSnapshot()
          const until = snoozedUntil(view, targets)

          return `Snoozed until ${formatWhen(now, until === '' ? snoozeEnd(now, days) : new Date(until))}`
        },
        () => restoreSecurity(targets),
      )
    },
    dismiss: (targets: SecurityTarget[], name: string) => {
      run(
        'dismiss',
        name,
        dismissSecurity(targets),
        () => 'Dismissed',
        () => restoreSecurity(targets),
      )
    },
    restore: (targets: SecurityTarget[], name: string, snoozed = false) => {
      run('restore', name, restoreSecurity(targets), () => (snoozed ? 'Unsnoozed' : 'Restored'))
    },
  }
}

// Triage is the tab's triage and toast (useTriage).
type Triage = ReturnType<typeof useTriage>

// Batched is how a run of triage calls went: how many Go took, one after another, the view
// the last answered (null for none), and why it refused the next ('' while it refused none).
interface Batched {
  ran: number
  view: View | null
  error: string
}

// inBatches runs call on each batch of targets in turn, each at most what one call takes
// (maxTargets), stopping at the first Go refuses.
async function inBatches(
  batches: readonly SecurityTarget[][],
  call: (targets: SecurityTarget[]) => Promise<View>,
): Promise<Batched> {
  let view: View | null = null
  let ran = 0

  for (const batch of batches) {
    const result = await attempt(call(batch))

    if (!result.ok) {
      return { ran, view, error: result.error }
    }

    view = result.data
    ran += 1
  }

  return { ran, view, error: '' }
}

// BulkRun is a bulk snooze or dismissal as it ran, which its toast words: snooze for days, or
// dismiss; when it ended (now); its calls (run); the entries every call carrying them did
// (done), and those it didn't (rest); the targets of the calls Go took (sent), in their
// batches; and the tab's state and toast.
interface BulkRun {
  what: 'snooze' | 'dismiss'
  days: number | null
  now: Date
  run: Batched
  done: readonly TriageEntry[]
  rest: readonly TriageEntry[]
  sent: readonly SecurityTarget[][]
  security: SecurityState
  triage: Triage
}

// bulkToast is what the toast says of a bulk snooze or dismissal, as the tab's triage says
// one ("Snoozed until Wed, 9:00 AM", "Dismissed", named for what it set aside), with Undo,
// which brings back every target it sent, in calls Go takes; after a refusal, what it
// couldn't and why, and what it did.
function bulkToast(b: BulkRun): Omit<ToastMessage, 'id'> {
  const doneName = entriesName(b.done)
  const past = b.what === 'snooze' ? 'Snoozed' : 'Dismissed'
  const undo = () => {
    b.triage.close()
    void inBatches(b.sent, restoreSecurity).then((back) => {
      if (back.view !== null) {
        b.security.setView(back.view)
      }

      if (back.error !== '') {
        b.triage.say({ text: `Could not restore “${doneName}”`, detail: back.error, tone: 'error' })
      }
    })
  }
  const undoable = b.done.length > 0 ? { undo } : {}

  if (b.run.error !== '') {
    return {
      text: `Could not ${b.what} “${entriesName(b.rest)}”`,
      detail: b.done.length > 0 ? `${b.run.error} ${past} ${doneName}.` : b.run.error,
      tone: 'error',
      ...undoable,
    }
  }

  let text = past

  if (b.days !== null && b.run.view !== null) {
    const until = snoozedUntil(b.run.view, b.sent.flat())

    text = `Snoozed until ${formatWhen(b.now, until === '' ? snoozeEnd(b.now, b.days) : new Date(until))}`
  }

  return { text, detail: doneName, ...undoable }
}

// Latest is what the cards' actions act on when they run (SecurityView's act): the tab as last
// drawn.
interface Latest {
  security: SecurityState
  view: View | null
  // query is the toolbar's filter, which a shift-click's range of cards is drawn under.
  query: string
  triage: Triage
  onShowItem: (itemId: number, url: string) => void
  onFilterBy: ((key: string, value: string) => void) | undefined
  onOpenCard: ((key: string, tab: SecurityTab) => void) | undefined
  onSnoozeSettings: (() => void) | undefined
  onRepoRuleSettings: (() => void) | undefined
  onSettingsSaved: ((settings: Settings) => void) | undefined
  repoRules: RepoRules | undefined
}

// TabActions are the functions of the cards' actions (SecurityActions), and what a card's
// menu pins and mutes its repositories with (RepoRuleActions).
type TabActions = Omit<
  SecurityActions,
  'agents' | 'snoozeDays' | 'cloneWhere' | 'samples' | 'fixName' | 'rules' | 'onFilterBy' | 'onAlsoIn'
> &
  Pick<RepoRuleActions, 'onRepoRule' | 'onRepoRuleSettings'> & {
    onFilterBy: (key: string, value: string) => void
    onAlsoIn: (key: string, tab: SecurityTab) => void
  }

// drawnRepos are the keys of the repositories' cards list draws now, in its order.
function drawnRepos(list: HTMLElement | null): string[] {
  return Array.from(list?.querySelectorAll('li[data-card^="repo:"]') ?? [], (el) => el.getAttribute('data-card') ?? '')
}

// rangeIn are the repositories' cards drawn now (drawn, their keys in the list's order) from
// the one keyed from to card, by their place in the list, each as the filter under query
// shows it, card itself as clicked: a shift-click's range. Only card when from isn't drawn
// now, as after a change of order or filter drew the list from its first page again.
function rangeIn(
  view: View,
  query: string,
  drawn: readonly string[],
  from: string,
  card: ShownRepoCard,
): ShownRepoCard[] {
  if (!drawn.includes(from) || !drawn.includes(card.key)) {
    return [card]
  }

  const cards = repoCardsOf(filterView(view, 'open', query)?.sections ?? sectionsOf(view, 'open'))
  const byKey = new Map(cards.map((c) => [c.key, c]))

  return rangeOf(drawn, from, card.key).flatMap((key) => {
    const c = key === card.key ? card : byKey.get(key)

    return c === undefined ? [] : [c]
  })
}

// copyLink puts url on the clipboard, and says so in the toast of the tab as the click
// found it (l).
function copyLink(l: Latest, url: string): void {
  void attempt(copyText(url)).then((result) => {
    l.triage.say(
      result.ok
        ? { text: 'Link copied', detail: url }
        : { text: 'Could not copy the link', detail: result.error, tone: 'error' },
    )
  })
}

// refreshCard reads the alerts of the card keyed key, named name, again, a card by fix's on
// its repositories alone or a repository's (repo:<owner>/<name>) on that repository alone,
// and shows the view it answers with, saying so when the card closed on GitHub, as an inbox
// card's Refresh says an item no longer open is gone; l is the tab as the click found it.
async function refreshCard(l: Latest, key: string, name: string): Promise<void> {
  const result = await attempt(refreshSecurityCard(key))

  if (!result.ok) {
    l.triage.say({ text: `Could not refresh “${name}”`, detail: result.error, tone: 'error' })

    return
  }

  l.security.setView(result.data)

  if (findCard(result.data, key) === null) {
    // A repository's card leaves once nothing on it is open.
    l.triage.say({
      text: key.startsWith('repo:') ? 'No alerts left open on GitHub' : 'No longer open on GitHub',
      detail: name,
    })
  }
}

// cloneRepo clones repo into the clone root, says so in the toast, and resolves to why it
// couldn't, '' once it did; l is the tab as the click found it.
async function cloneRepo(l: Latest, repo: string): Promise<string> {
  const result = await attempt(cloneRepository(repo))

  if (!result.ok) {
    return result.error
  }

  l.triage.say({
    text: result.data.found
      ? `${repo} is already cloned, in ${result.data.dir}`
      : `Cloned ${repo} into ${result.data.dir}`,
    tone: 'success',
  })

  return ''
}

// changeRepoRule pins or mutes a repository or its org, as a card's menu asks, the inbox's
// way (ruleChange), with the rules as the click found them in l.
function changeRepoRule(l: Latest, ...[target, rule]: Parameters<RepoRuleActions['onRepoRule']>): void {
  const { repoRules, onSettingsSaved, triage } = l

  if (repoRules !== undefined) {
    void ruleChange({ repoRules, onSettingsSaved, showToast: triage.say, closeToast: triage.close }).changeRule(
      target,
      rule,
    )
  }
}

// fixNames are the nickname of the prompt each kind of card's ✦ Fix… opens the dialog on
// (fixName), which depends on the card's kind alone, worked out once for every card; ''
// each while the prompts load.
function fixNames(
  prompts: readonly Prompt[],
  defaults: DefaultPrompts | null,
): Readonly<Record<SecurityAlertKind, string>> {
  const of = (kind: SecurityAlertKind) => (defaults === null ? '' : fixName(prompts, { kind }, defaults.alerts))

  return {
    dependabot: of('dependabot'),
    'code-scanning': of('code-scanning'),
    'secret-scanning': of('secret-scanning'),
  }
}

// SecurityView is the Security tab (Labs), drawn as the inbox is: the inbox's refresh row
// (RefreshBar), with Check now, when the sweep last read, and How to read; what the sweep
// couldn't read, as the inbox's banners (Notices); while something is open, the posture
// strip (PostureStrip), whose tiles and switches write the toolbar's filter; then one list as an inbox list is
// (ListHeader): its tabs, Open, then Snoozed (a clock) and Dismissed, each counting its
// cards, and the order at its right (SortControl: Level, Recent, Repo, Org, kept across
// launches, which Go orders), over the list's sections, under quiet headings in the Repo and
// Org orders, narrowed by the toolbar's filter, which never reorders them. A card asked for
// elsewhere (the menu bar, a banner, a chip) scrolls into view, marked. It loads on its first
// visit, so the inbox's first paint never pays for it.
export default function SecurityView({
  security,
  tab,
  onTab,
  query,
  onClearQuery,
  onFilterBy,
  onSetFilter,
  request,
  onOpenCard,
  agents,
  sessions,
  prompts = [],
  defaultPrompts = null,
  repoRules,
  onSettingsSaved,
  onRepoRuleSettings,
  snoozeDays,
  onSnoozeSettings,
  toastSeconds,
  cloneWhere,
  onShowItem,
  fixChecks,
}: SecurityViewProps) {
  const id = useId()
  // shared is the view as the tab last drew it, what didn't change since kept from the view
  // before (shareView), and the view it was shared from, so a read that changed one card
  // hands every other card the object it had; and the view of the lens it showed before its
  // lens last changed (leftOf), which going back to that lens shows at once.
  const [shared, setShared] = useState<{ from: View | null; view: View | null; left: Left | null }>({
    from: null,
    view: null,
    left: null,
  })
  let view = shared.view

  if (security.view !== shared.from) {
    view = security.view === null ? null : shareView(shared.view, security.view)
    setShared({ from: security.view, view, left: leftOf(shared.view, view, shared.left) })
  }

  const triage = useTriage(security)
  const clock = useClock()
  const [guide, setGuide] = useState(false)
  const [fixing, setFixing] = useState<Fixing | null>(null)
  const [repoFixing, setRepoFixing] = useState<RepoFixing | null>(null)
  // selecting is select mode, which the Open list by repository offers, and selection the
  // fixes ticked in it; lastBox is the card whose box was clicked last, where a shift-click's
  // range starts.
  const [selecting, setSelecting] = useState(false)
  const [selection, setSelection] = useState<Selection>(noSelection)
  const lastBox = useRef('')
  // Each view the tab takes drops the ticks whose fixes the user may no longer tick (a launch
  // claimed them, something is under way about them, or they left Open), so none comes back
  // ticked on its own. By fix, the view holds no repository to tell by, and the ticks wait.
  const [prunedFor, setPrunedFor] = useState(view)

  if (view !== prunedFor) {
    setPrunedFor(view)

    if (view?.lens === 'repo') {
      const kept = prunedSelection(selection, repoCardsOf(view.shown.open))

      if (kept !== selection) {
        setSelection(kept)
      }
    }
  }

  // listRef is the list's cards, where a shift-click finds the cards drawn.
  const listRef = useRef<HTMLDivElement>(null)
  // bulkFixing are the repositories select mode's Fix, one session each, is open on, and
  // bulkBusy holds the bulk bar while its snooze or dismissal reads what it sets aside.
  const [bulkFixing, setBulkFixing] = useState<readonly BulkPick[] | null>(null)
  const [bulkBusy, setBulkBusy] = useState(false)
  // latest is what the cards' actions act on when they run: the tab as last drawn.
  const latest = useRef<Latest>({
    security,
    view,
    query,
    triage,
    onShowItem,
    onFilterBy,
    onOpenCard,
    onSnoozeSettings,
    onRepoRuleSettings,
    onSettingsSaved,
    repoRules,
  })

  useLayoutEffect(() => {
    latest.current = {
      security,
      view,
      query,
      triage,
      onShowItem,
      onFilterBy,
      onOpenCard,
      onSnoozeSettings,
      onRepoRuleSettings,
      onSettingsSaved,
      repoRules,
    }
  })

  // act are the functions of the cards' actions, made once: each acts on the tab as last
  // drawn (latest) when it runs, so they stay the same whatever changes, and a card that
  // takes them renders again for its own changes alone. Fix… opens on sample alerts too,
  // its dialog launching nothing.
  const [act] = useState((): TabActions => ({
    onSnoozeSettings: () => {
      latest.current.onSnoozeSettings?.()
    },
    onCopyLink: (url) => {
      copyLink(latest.current, url)
    },
    onFilterBy: (key, value) => {
      latest.current.onFilterBy?.(key, value)
    },
    onAlsoIn: (key, tab) => {
      latest.current.onOpenCard?.(key, tab)
    },
    onSnooze: (targets, name, days) => {
      latest.current.triage.snooze(targets, name, days)
    },
    onDismiss: (targets, name) => {
      latest.current.triage.dismiss(targets, name)
    },
    onRestore: (targets, name, snoozed) => {
      latest.current.triage.restore(targets, name, snoozed)
    },
    repoAlerts: (key) => {
      const shown = latest.current.view

      return shown?.lens === 'repo'
        ? (repoCardsOf(shown.shown.open).find((r) => r.repoKey === key)?.alerts ?? 0)
        : alertsOnRepo(shown?.open ?? [], key)
    },
    onRefresh: (key, name) => refreshCard(latest.current, key, name),
    onOpenPull: (pull) => {
      openPullWith(latest.current.onShowItem)(pull)
    },
    onClone: (repo) => cloneRepo(latest.current, repo),
    onFix: (card, repo, promptId = 0) => {
      setFixing({ key: card.key, first: repo, promptId })
    },
    onFixRepo: (card, scope) => {
      const full = repoCardsOf(latest.current.view?.shown.open ?? []).find((r) => r.key === card.key)

      setRepoFixing({
        owner: card.owner,
        name: card.name,
        cloned: card.cloned,
        scope,
        preset: fixPreset(card, full, scope),
      })
    },
    onFixSecret: (key, repo) => {
      void secretCard(key).then((card) => {
        if (card === null) {
          latest.current.triage.say({ text: 'That leaked secret is no longer open', detail: repo })
        } else {
          setFixing({ key, first: repo, promptId: 0, card })
        }
      })
    },
    onRepoRule: (target, rule) => {
      changeRepoRule(latest.current, target, rule)
    },
    onRepoRuleSettings: () => {
      latest.current.onRepoRuleSettings?.()
    },
    onSelectCard: (card, on, range) => {
      const { view: shown, query: q } = latest.current
      const cards =
        range && lastBox.current !== '' && shown !== null
          ? rangeIn(shown, q, drawnRepos(listRef.current), lastBox.current, card)
          : [card]

      lastBox.current = card.key
      setSelection((was) => cards.reduce((s, c) => withCard(s, c, on), was))
    },
    onSelectUnit: (card, unit, on) => {
      lastBox.current = card
      setSelection((was) => withUnit(was, card, unit, on))
    },
  }))
  // headError is why the last change of order or lens wasn't kept.
  const [headError, setHeadError] = useState('')
  const [checking, setChecking] = useState(false)
  const [checkError, setCheckError] = useState('')
  // scrolled is the request last scrolled to, and faded the one whose mark has faded.
  const scrolled = useRef(0)
  const fade = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [faded, setFaded] = useState(0)
  // highlighted is the card a click elsewhere asked for, which App opened the list of,
  // marked until its mark fades.
  const highlighted = request !== null && request.seq !== faded ? request.key : ''
  // shownList names the list as the tab shows it, by its tab, its lens, its order, and the
  // filter, a change of which draws it from its first cards again.
  const shownLens = security.view?.lens ?? ''
  const shownList = `${tab}\n${shownLens}\n${security.view?.order ?? ''}\n${query}`
  // limit is how many of the list's cards the tab draws (count), for the list it was set
  // for (shownList) in its lens, and the last card asked for that it drew (seq): a list of
  // hundreds draws its first cards at once and more as its end comes near (LoadMore), rather
  // than every card before any shows. It holds across reads and while the tab is hidden.
  const [limit, setLimit] = useState({ list: shownList, lens: shownLens, count: pageSize, seq: 0 })

  // A list a change of lens drew a screenful of first (lensFirst) draws the rest of its first
  // page once that has painted: at the frame after it, as a transition, as LoadMore's more.
  useEffect(() => {
    if (limit.count >= pageSize) {
      return undefined
    }

    let timer: ReturnType<typeof setTimeout> | undefined
    const frame = requestAnimationFrame(() => {
      timer = setTimeout(() => {
        startTransition(() => {
          setLimit((was) => (was.list === limit.list && was.count < pageSize ? { ...was, count: pageSize } : was))
        })
      })
    })

    return () => {
      cancelAnimationFrame(frame)
      clearTimeout(timer)
    }
  }, [limit.list, limit.count])

  // The card asked for scrolls into view once, as soon as its list shows it, and its mark
  // fades a little later; a refresh of the list never pulls it back. A card past the cards
  // drawn is drawn first (limit), which runs this again.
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
  }, [request, tab, view, limit])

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

  const sweeping = checking || security.sweeping

  const check = () => {
    setChecking(true)
    setCheckError('')
    void attempt(checkSecurityNow()).then((result) => {
      setChecking(false)

      // The status Check now answers is the one its sweep left, shown at once rather than
      // after a read behind the others its end set off; the reload brings the rest up to date.
      if (result.ok) {
        security.setStatus(result.data)
      } else {
        setCheckError(result.error)
      }

      security.reload()
    })
  }

  // keep has Go keep an order or a lens across launches, and shows the view it answers in
  // it, or says why it couldn't. A lens chosen ends a visit to another (chosen).
  const keep = (call: Promise<View>, chosen = false) => {
    setHeadError('')
    void attempt(call).then((result) => {
      if (result.ok) {
        security.setView(result.data, chosen)
      } else {
        setHeadError(result.error)
      }
    })
  }
  const choose = (order: SecuritySortOrder) => {
    keep(setSecuritySortOrder(order))
  }
  // chooseLens has Go keep a lens and shows the view it answers in it, as keep does; going
  // back to the lens the tab showed before, while nothing it was built from has changed as
  // far as the tab knows (the view the change showed still shows), it shows that lens's view
  // at once, rather than after Go has built, sent, and the window parsed its megabytes again,
  // and takes Go's answer as any read's (shareView keeps every card that didn't change). A
  // refusal reads the view in the lens Go kept again.
  const chooseLens = (lens: SecurityLens) => {
    const back = shared.left

    if (back === null || back.view.lens !== lens || back.to !== view) {
      keep(setSecurityLens(lens), true)

      return
    }

    setHeadError('')
    security.setView(back.view, true)
    void attempt(setSecurityLens(lens)).then((result) => {
      if (result.ok) {
        security.setView(result.data, true)
      } else {
        setHeadError(result.error)
        security.reload()
      }
    })
  }
  const lens = view.lens
  // Select mode is the Open list's, by repository: a box on each card and each fix, by the
  // list's data-selecting alone, so entering it draws no card again. Leaving it unticks
  // every fix.
  const selectable = lens === 'repo' && tab === 'open'
  const selectMode = selecting && selectable
  const clearSelection = () => {
    setSelection(noSelection)
    lastBox.current = ''
  }
  const toggleSelect = () => {
    setSelecting(!selecting)
    clearSelection()
  }
  // picked are the repositories with fixes ticked that a batch may still take, in Go's
  // order, which the bulk bar counts and acts on.
  const picked = selectMode ? pickedIn(repoCardsOf(view.shown.open), selection) : []
  // setAsideTicked snoozes for days, or with null dismisses, what is ticked: a repository
  // whose every fix is ticked whole, as its own triage does, and each fix of any other by its
  // alerts, read from the repository's plan (RepoFixPlan, a local read; the card only counts
  // them), in calls Go takes (maxTargets) one after another, stopping at the first refused.
  // It unticks what the calls did, keeps the rest ticked, and says it in the toast: what was
  // set aside, with Undo, and what was refused and why.
  const setAsideTicked = (days: number | null) => {
    if (bulkBusy || picked.length === 0) {
      return
    }

    const chosen = picked
    const name = picksName(chosen)
    const what = days === null ? 'dismiss' : 'snooze'
    const partial = chosen.filter((p) => !wholeTicked(p))
    const call = (targets: SecurityTarget[]) =>
      days === null ? dismissSecurity(targets) : snoozeSecurity(targets, days)

    setBulkBusy(true)
    void attempt(all(partial.map((p) => repoFixPlan(`${p.card.owner}/${p.card.name}`)))).then(async (read) => {
      if (!read.ok) {
        setBulkBusy(false)
        triage.say({ text: `Could not ${what} “${name}”`, detail: read.error, tone: 'error' })

        return
      }

      const plans = new Map<string, SecurityFixPlan>()

      partial.forEach((p, i) => {
        const plan = read.data[i]

        if (plan !== undefined) {
          plans.set(p.card.key, plan)
        }
      })

      const entries = triageEntries(chosen, plans)

      if (entries.length === 0) {
        setBulkBusy(false)
        triage.say({
          text: `Nothing to ${what}`,
          detail: `${name}: the clones alone raise them, with no alert of GitHub’s`,
        })

        return
      }

      const batches = triageBatches(entries)
      const run = await inBatches(
        batches.map((b) => b.targets),
        call,
      )
      const done = doneEntries(entries, batches, run.ran)

      setBulkBusy(false)

      if (run.view !== null) {
        security.setView(run.view)
      }

      setSelection((was) =>
        withoutUnits(
          was,
          done.map((e) => [e.card, e.units] as const),
        ),
      )
      triage.say(
        bulkToast({
          what,
          days,
          now: clock.getSnapshot(),
          run,
          done,
          rest: entries.filter((e) => !done.includes(e)),
          sent: batches.slice(0, run.ran).map((b) => b.targets),
          security,
          triage,
        }),
      )
    })
  }
  // fixTicked opens Fix, one session each, on the repositories ticked and their fixes.
  const fixTicked = () => {
    setBulkFixing(
      picked.map((p) => ({
        card: p.card.key,
        owner: p.card.owner,
        name: p.card.name,
        cloned: p.card.cloned,
        units: p.units.map((u) => u.key),
      })),
    )
  }

  // The cards' actions: the functions made once (tabActions), and what rarely changes,
  // so the actions, and so each card's props, change only with it. The React Compiler keeps
  // this object while those stay the same.
  const named = fixNames(prompts, defaultPrompts)
  const filters = onFilterBy !== undefined
  const actions: SecurityActions = {
    ...act,
    agents,
    snoozeDays,
    cloneWhere,
    samples: view.samples,
    onFilterBy: filters ? act.onFilterBy : undefined,
    onAlsoIn: onOpenCard === undefined ? undefined : act.onAlsoIn,
    fixName: (card) => named[card.kind],
    rules:
      repoRules === undefined
        ? undefined
        : { repoRules, onRepoRule: act.onRepoRule, onRepoRuleSettings: act.onRepoRuleSettings },
  }
  // known are the window's sessions by ID, where each card finds the ones it names
  // (cardSessionsById, repoSessionsById).
  const known = sessionsById(sessions)
  // batches are the batches Go follows, by repository and task, where each repository's
  // card finds the one it follows (batchOf), each kept across reads while it didn't tick.
  const batches = batchesByTask(view.batches)
  // wholeRepos are the list's repositories' cards as Go sent them, by key, which a card the
  // filter narrows follows its batch by: the same objects the list draws while no filter is on.
  const wholeRepos = new Map(lens === 'repo' ? repoCardsOf(view.shown[tab]).map((c) => [c.key, c]) : [])
  // fixed is the card the Fix dialog fixes, its repositories from every list, while it is
  // open and the view still holds the card, or the card the fix lens read for a leaked
  // secret asked for from a repository's card.
  const fixed = fixing === null ? null : (fixing.card ?? fixCard(view, fixing.key))

  // Each list as the filter leaves it, every list's counted in the lens shown, as the
  // inbox's tabs count theirs while it filters.
  const lists = securityTabs.map((t) => {
    const all = sectionsOf(view, t.id)
    const filtered = filterView(view, t.id, query, narrowPackage)

    return { tab: t, n: listCount(view, t.id), sections: filtered?.sections ?? all, filtered }
  })
  const shown = lists.find((l) => l.tab.id === tab) ?? lists[0]
  const filtering = shown?.filtered != null
  const sections = shown?.sections ?? []
  // total is how many cards the list holds, of which drawn are the first drawing, the card
  // asked for among them: the list drawn for another tab, order, or filter starts again from
  // its first pageSize; for another lens, from a screenful of it (lensFirst), the rest of
  // its first page a frame later, as every card of the other lens is new to draw.
  const total = sections.reduce((n, s) => n + cardsIn(s, lens).length, 0)
  const at = request === null || request.seq === limit.seq ? -1 : indexOfCard(sections, request.key, lens)
  const relensed = limit.lens !== '' && limit.lens !== shownLens
  let drawing = limit.list === shownList ? limit.count : relensed ? lensFirst : pageSize

  if (limit.list !== shownList || at >= 0) {
    drawing = Math.max(drawing, at + 1)
    setLimit({
      list: shownList,
      lens: shownLens,
      count: drawing,
      seq: at >= 0 && request !== null ? request.seq : limit.seq,
    })
  }

  const drawn = upTo(sections, drawing, lens)
  const more = () => {
    startTransition(() => {
      setLimit((was) => ({ ...was, count: was.count + pageSize }))
    })
  }
  const matches = lists.reduce((n, l) => n + (l.filtered?.matches ?? l.n), 0)
  const elsewhere: Elsewhere<SecurityTab>[] = lists
    .filter((l) => l.tab.id !== tab && (l.filtered?.matches ?? 0) > 0)
    .map((l) => ({ tab: l.tab.id, name: l.tab.label, count: l.filtered?.matches ?? 0 }))
  const perRepo = view.order === 'repo' || view.order === 'org'
  // Each tab's tooltip names what its count counts (listTabTitle): repositories, and their
  // alerts, or cards by fix.
  const tabs = lists.map((l) => {
    const count = l.filtered?.matches ?? l.n
    const title = listTabTitle(view, l.tab.id)
    const label = l.tab.id === 'snoozed' ? 'Snoozed' : 'Dismissed'

    return l.tab.id === 'open'
      ? {
          value: l.tab.id,
          label: l.tab.label,
          count: filtering ? `${formatCount(count)} of ${formatCount(l.n)}` : String(l.n),
          title,
          strong: true,
          filtered: filtering,
        }
      : setAsideTab<SecurityTab>(l.tab.id, label, count, filtering, `${label} · ${title}`)
  })

  return (
    <div className="flex flex-col gap-4 p-4">
      <RefreshBar
        label="Check now"
        busyLabel="Checking…"
        busy={sweeping}
        onRefresh={check}
        title="Read every repository’s alerts now, the lists GitHub said are off and those it refused included"
        guide={{
          label: 'How to read the Security tab',
          onOpen: () => {
            setGuide(true)
          },
        }}
        barTestId="security-loading-bar"
      >
        <SweepStatus security={security} sweeping={sweeping} error={checkError} />
      </RefreshBar>
      <Notices security={security} samples={view.samples} />
      {/* The strip shows while something is open, whatever the filter keeps of it. */}
      {onSetFilter !== undefined && view.posture.units > 0 && (
        <StripSlot view={view} query={query} onSetFilter={onSetFilter} />
      )}
      {filtering && matches === 0 && (
        <NoMatches query={query} onClear={onClearQuery}>
          {filterWords}
        </NoMatches>
      )}
      <section
        aria-label="Security alerts"
        hidden={filtering && matches === 0}
        data-selecting={selectMode || undefined}
        className={listFrameClass}
      >
        <ListHeader<SecurityTab>
          baseId={id}
          title={listTitle}
          tabs={tabs}
          value={tab}
          onChange={onTab}
          lead={
            <span data-lens className="mr-1.5 inline-flex shrink-0">
              <Segmented<SecurityLens>
                label="Show alerts by"
                size="sm"
                value={lens}
                onChange={chooseLens}
                options={lensChoices.map((c) => ({
                  value: c.value,
                  label: '',
                  title: c.title,
                  // A narrow header shows each lens's icon alone, its name still read out.
                  icon: (
                    <>
                      {c.value === 'repo' ? (
                        <FolderIcon className="size-3.5 shrink-0" />
                      ) : (
                        <BoxIcon className="size-3.5 shrink-0" />
                      )}
                      <span className="@max-2xl:sr-only">{c.label}</span>
                    </>
                  ),
                }))}
              />
            </span>
          }
        >
          {selectable && (
            <button
              type="button"
              data-select
              aria-pressed={selecting}
              title={
                selecting
                  ? 'Leave select mode, unticking every fix'
                  : 'Tick repositories and fixes, then fix, snooze, or dismiss them together'
              }
              onClick={toggleSelect}
              className={`${ghostButtonClass} mr-1 shrink-0 aria-pressed:bg-accent/14 aria-pressed:text-accent`}
            >
              <ChecklistIcon className="size-3.5 shrink-0" />
              <span className="@max-2xl:sr-only">Select</span>
            </button>
          )}
          <SortControl<SecuritySortOrder>
            title={listTitle}
            sort={view.order}
            options={sortChoicesOf(lens)}
            onSortChange={choose}
          />
        </ListHeader>
        {headError !== '' && <ErrorText error={headError} className="px-4 pt-2" />}
        <TabPanel baseId={id} value={tab}>
          {/* Fix checks stays off sample alerts, since their repositories are samples. */}
          <FixChecksContext value={view.samples ? undefined : fixChecks}>
            <div ref={listRef}>
              {sections.length === 0 ? (
                filtering ? (
                  <NoMatchesHere elsewhere={elsewhere} onSelect={onTab} />
                ) : (
                  <ListNote>{emptyWords(tab, security, view)}</ListNote>
                )
              ) : (
                <>
                  <div>
                    {drawn.map(({ section, cards, repos }, i) => (
                      <section
                        key={`${section.heading}-${String(i)}`}
                        aria-label={section.heading === '' ? (i === 0 ? 'Alerts' : 'More alerts') : section.heading}
                        className="border-b border-border last:border-b-0"
                      >
                        {/* A heading counts and sets aside its whole section, drawn or not. */}
                        {section.heading !== '' && (
                          <SectionHeading section={section} tab={tab} lens={lens} actions={actions} />
                        )}
                        <ul className="@container">
                          {cards.map((card) => (
                            <SecurityCardView
                              // The Repo and Org orders show a card once per repository; any
                              // other, once, so a card the filter narrows keeps its place.
                              key={
                                perRepo
                                  ? `${card.key}@${card.rows[0]?.owner ?? ''}/${card.rows[0]?.name ?? ''}`
                                  : card.key
                              }
                              card={card}
                              tab={tab}
                              actions={actions}
                              perRepo={perRepo && card.kind !== 'secret-scanning'}
                              highlighted={card.key === highlighted}
                              heading={section.heading}
                              sessions={cardSessionsById(card, known)}
                            />
                          ))}
                          {repos.map((card) => (
                            <RepoCardView
                              key={card.key}
                              card={card}
                              tab={tab}
                              actions={actions}
                              highlighted={card.key === highlighted}
                              heading={section.heading}
                              batch={batchOf(card, batches)}
                              sessions={repoSessionsById(card, known)}
                              whole={wholeRepos.get(card.key) ?? card}
                              selected={selection.get(card.key) ?? noUnits}
                            />
                          ))}
                        </ul>
                      </section>
                    ))}
                  </div>
                  {/* The list's tail is always there, holding what comes and goes after the
                      cards (Show more, remounted with each page, and the filter's note), so
                      the cards' <div> never turns last of its parent: the app's WebKit
                      restyles every element inside one whose :last-child changes, every
                      card drawn, 250 ms at 200 cards (docs/performance/security-tab.md). */}
                  <div>
                    {drawing < total && (
                      <LoadMore
                        key={drawing}
                        more
                        onMore={more}
                        label={`Show ${formatCount(Math.min(pageSize, total - drawing))} more of ${formatCount(total - drawing)}`}
                        ahead="100% 0px"
                      />
                    )}
                    {shown?.filtered != null && (
                      <FilterHides
                        hidden={shown.n - shown.filtered.matches}
                        noun={lens === 'repo' ? ['repository', 'repositories'] : ['card', 'cards']}
                        query={query}
                        onClear={onClearQuery}
                      />
                    )}
                  </div>
                </>
              )}
            </div>
          </FixChecksContext>
        </TabPanel>
        {/* Select mode's bar, held at the list's foot as it scrolls, while anything is
            ticked, in a foot that is always there (BulkFoot), so neither a tick nor leaving
            select mode changes the frame's children or moves the list while its end is off
            screen (docs/performance/security-tab.md). */}
        <BulkFoot>
          {picked.length > 0 && (
            <BulkBar
              picked={picked}
              snoozeDays={snoozeDays}
              busy={bulkBusy}
              onFix={fixTicked}
              onSnooze={setAsideTicked}
              onDismiss={() => {
                setAsideTicked(null)
              }}
              onSnoozeSettings={act.onSnoozeSettings}
              onClear={clearSelection}
            />
          )}
        </BulkFoot>
      </section>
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
      {bulkFixing !== null && (
        <Suspense fallback={null}>
          <BulkFixDialog
            picks={bulkFixing}
            samples={view.samples}
            agents={agents}
            cloneWhere={cloneWhere}
            onLaunched={(card, units) => {
              setSelection((was) => withoutUnits(was, [[card, units]]))
            }}
            onClose={() => {
              setBulkFixing(null)
            }}
            onReport={triage.say}
          />
        </Suspense>
      )}
      {repoFixing !== null && (
        <Suspense fallback={null}>
          <RepoFixDialog
            owner={repoFixing.owner}
            name={repoFixing.name}
            cloned={repoFixing.cloned}
            scope={repoFixing.scope}
            preset={repoFixing.preset}
            samples={view.samples}
            agents={agents}
            cloneWhere={cloneWhere}
            onFixSecret={act.onFixSecret}
            onClose={() => {
              setRepoFixing(null)
            }}
            onReport={triage.say}
          />
        </Suspense>
      )}
      {guide && (
        <SecurityGuideDialog
          agents={agents}
          fixName={actions.fixName}
          onClose={() => {
            setGuide(false)
          }}
        />
      )}
      <Toast toast={triage.toast} seconds={toastSeconds} onClose={triage.close} />
    </div>
  )
}

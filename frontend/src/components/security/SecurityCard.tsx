import { memo, useId, useState } from 'react'

import { attempt } from '../../lib/call'
import { counted } from '../../lib/format'

import type { Edge } from '../../lib/nextStep'
import {
  cardBlastLines,
  cardEdge,
  cardLead,
  cardPull,
  cardStory,
  cardTrack,
  dependabotInboxWords,
  repoName,
  secretFlags,
  setAsideOf as setAsideTag,
  validityWords,
  whatFixes,
  type SecurityTab,
} from '../../lib/security'
import { useRowWork } from '../../lib/rowWork'
import { advisoryLine, bumpWords, cardLine, shieldWords } from '../../lib/securityCard'
import { fixable } from '../../lib/securityFix'
import { rowFollow } from '../../lib/securityFollow'
import { cardSessions, noSessionsById, type SessionsById } from '../../lib/securitySessions'
import { cardSession, endedShownMs, sinceWhen } from '../../lib/sessions'
import { formatAge } from '../../lib/time'
import { useNowAs } from '../../lib/useNow'
import {
  focusSession,
  openExternal,
  type AgentSession,
  type SecurityCard,
  type SecurityContext,
  type SecurityPull,
  type SecurityTarget,
} from '../../platform'
import { ActionColumn, cardVerbClass } from '../card/CardActions'
import { AgentSlot, optionsClass } from '../card/AgentSlot'
import { cardRowClass, edgeBar, ToneChip, TriageTag } from '../card/CardParts'
import { CardStory } from '../card/CardStory'
import { ShieldChip } from '../card/SecurityChip'
import { lookIcon, Track } from '../card/StateTrack'
import { ErrorText, ghostButtonClass, inkLinkClass } from '../controls'
import {
  ArchiveIcon,
  ChevronDownIcon,
  ClockIcon,
  ExternalIcon,
  LinkIcon,
  MoreIcon,
  MuteIcon,
  RefreshIcon,
  ResetIcon,
  ShieldAlertIcon,
} from '../icons'
import { CardChips, type CardChip } from '../ItemRow'
import { repoRuleItems } from '../ItemMenu'
import { MenuButton, type MenuItem } from '../Menu'
import { RelativeTime } from '../RelativeTime'
import { DismissButton, hoverClass, SnoozeSplit, snoozeMenu } from '../TriageControls'
import {
  asksFix,
  dismissTitle,
  ownTriage,
  SecurityRowLine,
  snoozeOf,
  type CardMove,
  type SecurityActions,
} from './SecurityRow'
import { SeverityChip } from './parts'

// cardURL is a card's page on GitHub: its package's worst advisory's, or its one alert's,
// or its first's.
export function cardURL(card: SecurityCard): string {
  return card.package?.advisories[0]?.url || card.rows[0]?.alerts[0]?.url || ''
}

// cardName is a card's title as it reads in full: a package's with its bump ("lodash →
// 4.17.21"), any other's as it is.
function cardName(card: SecurityCard): string {
  return card.package === null ? card.title : `${card.title} ${bumpWords(card.package)}`
}

// PackageAdvisories are a package card's advisories, as its details list them: each its
// GHSA ID, which opens its page on GitHub, its severity, its one line and the version that
// fixes it, and how many of the card's alerts it raised, or that the clones alone raise it.
function PackageAdvisories({ card }: { card: SecurityCard }) {
  const advisories = card.package?.advisories ?? []

  if (advisories.length === 0) {
    return null
  }

  return (
    <ul
      data-advisories
      aria-label={`Advisories of ${card.title}`}
      className="col-span-full mt-1.5 flex flex-col gap-1 pl-1.5 text-xs text-muted"
    >
      {advisories.map((a) => (
        <li key={a.ghsa} data-advisory={a.ghsa} className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          <button
            type="button"
            title={`Open ${a.ghsa} on GitHub`}
            disabled={a.url === ''}
            onClick={() => {
              openExternal(a.url)
            }}
            className={`${inkLinkClass} font-mono text-caption`}
          >
            {a.ghsa}
          </button>
          <SeverityChip severity={a.severity} />
          <span className="min-w-0">{advisoryLine(a)}</span>
          <span className="tabular-nums">
            {a.alerts === 0 ? 'raised by the clones' : counted(a.alerts, 'alert', 'alerts')}
          </span>
        </li>
      ))}
    </ul>
  )
}

// NextMove is a card's next move, its primary button: its words, as short as the inbox's
// primaries so it fits their slot (--card-primary) and the agent's pill beside it reads
// whole; its tooltip, and its accessible name where the words alone don't say where it
// opens ("on GitHub", which, as on an inbox card's, no mark says); and whether it is the
// user's move, loud in the edge's color, as an inbox card's always is beside an orange
// edge, or quiet.
interface NextMove {
  verb: string
  label: string
  title: string
  name?: string
  loud: boolean
  act: () => void
  // pull is the related pull request it opens, if it opens one.
  pull?: SecurityPull
}

// firstContext is the first context of the card's rows in state, with its row.
function firstContext(card: SecurityCard, states: readonly SecurityContext['state'][]) {
  for (const row of card.rows) {
    for (const ctx of [row.context, ...row.lines]) {
      if (states.includes(ctx.state)) {
        return { row, ctx }
      }
    }
  }

  return null
}

// pullMove opens a related pull request as an inbox card opens its item: in the review
// sheet while the inbox holds it ("Open #215"), else on GitHub, which its name and tooltip
// say ("Open #2"): Dependabot's come to the inbox only when they ask for the user's review.
// It is loud while it is the user's move (the card's edge says yours), as an inbox card's
// primary is.
function pullMove(pull: SecurityPull, edge: Edge, actions: SecurityActions): NextMove {
  const number = `#${String(pull.number)}`
  const act = () => {
    actions.onOpenPull(pull)
  }

  if (pull.itemId > 0) {
    return {
      verb: 'open-pull',
      label: `Open ${number}`,
      title: `Open ${number} in the review sheet`,
      loud: edge === 'yours',
      act,
      pull,
    }
  }

  return {
    verb: 'open-pull',
    label: `Open ${number}`,
    name: `Open ${number} on GitHub`,
    title:
      pull.by === 'dependabot'
        ? `Open Dependabot’s ${number} on GitHub. ${dependabotInboxWords}.`
        : `Open ${number} on GitHub: your inbox doesn’t hold it`,
    loud: edge === 'yours',
    act,
    pull,
  }
}

// nextMove is a card's primary, the human's move, in the tab it shows in: in the Snoozed and
// Dismissed lists, Unsnooze or Restore, as an inbox card's there; else Resolve (on GitHub)
// for a secret whose fix merged; the related pull request once one is open (cardPull); or
// Open (on GitHub); each loud in the edge's color while a row is the user's to do, as an
// inbox card's own move is beside its agent's Work on it. The fix is the agent's move, the
// slot's.
function nextMove(card: SecurityCard, tab: SecurityTab, edge: Edge, actions: SecurityActions): NextMove {
  const open: NextMove = {
    verb: 'open',
    label: 'Open',
    name: 'Open on GitHub',
    title: 'Open it on GitHub',
    loud: edge === 'yours',
    act: () => {
      openExternal(cardURL(card))
    },
  }

  if (tab !== 'open') {
    const back = broughtBackOf(card)
    const snoozed = tab === 'snoozed'

    return back === null
      ? { ...open, loud: false }
      : {
          verb: snoozed ? 'unsnooze' : 'restore',
          label: snoozed ? 'Unsnooze' : 'Restore',
          title: snoozed ? 'End the snooze and put it back in Open now' : 'Put it back in Open',
          loud: false,
          act: () => {
            actions.onRestore(back.targets, back.name, snoozed)
          },
        }
  }

  const resolve = firstContext(card, ['resolve'])

  if (resolve !== null) {
    return {
      verb: 'resolve',
      label: 'Resolve',
      name: 'Resolve on GitHub',
      title: 'A secret never closes on a merge: mark it revoked on GitHub',
      loud: true,
      act: () => {
        openExternal(resolve.row.alerts[0]?.url ?? cardURL(card))
      },
    }
  }

  const pull = cardPull(card)

  return pull === null ? open : pullMove(pull, edge, actions)
}

// fixFirst is the repository a card's Fix… lists first: its first row to do (asksFix), else
// the first the Fix dialog lets the user tick (fixable: a fix that may never close its
// alert, a merge GitHub hasn't closed it after in a day, a clone that may already be fixed),
// which it leaves unticked; undefined for none, when every repository has an agent or a pull
// request on it, or waits on GitHub.
function fixFirst(card: SecurityCard): SecurityCard['rows'][number] | undefined {
  return card.rows.find(asksFix) ?? card.rows.find(fixable)
}

// FixSlot is a card's agent slot, the inbox card's own (AgentSlot): with no session, ✦ Fix…,
// named for the prompt the dialog opens on (actions.fixName, "✦ Fix security alert") as an
// inbox card's launch is named for its prompt, which opens the Fix dialog, the inbox's launch
// options (LaunchFrame, LaunchFields, and the Preview) for a fix of many repositories, as an
// inbox card's launch opens its options, and the ▾, which opens the same, as an inbox card's
// does; off, and saying why, while no repository may be ticked.
// With a session, the card's session as its pill, in the inbox's colors for its state, which
// opens its sessions' panel; one waiting on the user or failed shows too, since the card's
// primary is its own move.
function FixSlot({
  card,
  tab,
  sessions,
  actions,
  onError,
}: {
  card: SecurityCard
  tab: SecurityTab
  sessions: readonly AgentSession[]
  actions: SecurityActions
  onError: (message: string) => void
}) {
  // The card's session reads the clock for plain values alone, as an inbox card's does.
  const sessionId = useNowAs((now) => cardSession(sessions, now)?.id ?? null)
  const sessionFresh = useNowAs((now) => {
    const s = cardSession(sessions, now)

    return s?.state === 'failed' && now.getTime() - Date.parse(sinceWhen(s)) < endedShownMs
  })
  const found = sessions.find((s) => s.id === sessionId) ?? null
  const session = found?.state === 'failed' && !sessionFresh ? null : found
  const first = fixFirst(card)
  const fix = actions.onFix
  const can = first !== undefined && fix !== undefined
  const repo = first === undefined ? '' : repoName(first)
  // name is the prompt the dialog opens on, which the launch says, as an inbox card's says
  // its prompt's; Fix… while none is known.
  const name = actions.fixName?.(card) ?? ''
  const prompt = name === '' ? '' : ` with “${name}”`
  const why =
    card.kind === 'secret-scanning'
      ? `Fix the leaked secret: revoke it first, then launch an agent on its repository${prompt}`
      : `Choose the repositories to fix, and launch an agent on each${prompt}`
  const open = () => {
    if (can) {
      fix(card, repo)
    }
  }

  return (
    <AgentSlot
      session={session}
      sessions={sessions}
      agents={actions.agents}
      busy={false}
      waits
      launch={{
        words: name === '' ? 'Fix…' : name,
        label: `Fix ${card.title}…`,
        title: can
          ? why
          : tab === 'open'
            ? 'Nothing here to fix now: each repository has an agent or a pull request on it, or waits on GitHub'
            : 'Nothing here to fix now',
        disabled: !can,
        onClick: open,
      }}
      options={(joined) => (
        <button
          type="button"
          disabled={!can}
          aria-label="Launch options"
          title="Prompt, agent, and options for the fix"
          aria-haspopup="dialog"
          onClick={open}
          className={optionsClass(joined)}
        >
          <ChevronDownIcon className="size-3 shrink-0" />
        </button>
      )}
      onShowTerminal={(sessionId) => {
        void attempt(focusSession(sessionId)).then((shown) => {
          onError(shown.ok ? '' : shown.error)
        })
      }}
    />
  )
}

// PrimaryMove is a card's primary button, the inbox card's (cardVerbClass): loud in its
// edge's color for the user's own move, quiet otherwise.
function PrimaryMove({ move, edge }: { move: NextMove; edge: Edge }) {
  return (
    <button
      type="button"
      data-verb={move.verb}
      aria-label={move.name}
      title={move.title}
      onClick={move.act}
      className={cardVerbClass(edge, !move.loud)}
    >
      {move.label}
    </button>
  )
}

// avatarTints are each severity's shield, where an inbox card shows its author, spelled out
// in full so Tailwind finds them, as a bot's mark sits on its own tint.
export const avatarTints: Readonly<Record<SecurityCard['severity'], string>> = {
  critical: 'bg-danger/14 text-danger',
  high: 'bg-warning/14 text-warning',
  medium: 'bg-caution/14 text-caution',
  low: 'bg-raised text-muted',
}

// cardChips are a card's chips after its 🛡 chip, as an inbox card's follow its risk chip
// (CardChips: the first two, then "+N"): for a secret whether it still works and where it
// leaked, and development only.
function cardChips(card: SecurityCard): CardChip[] {
  const first = card.rows[0]?.alerts[0]
  const out: CardChip[] = []

  if (card.kind === 'secret-scanning' && first !== undefined) {
    const validity = validityWords[first.validity]

    out.push({
      key: 'validity',
      words: validity.label,
      node: (
        <ToneChip tone={validity.tone} title={validity.title}>
          {validity.label}
        </ToneChip>
      ),
    })

    for (const flag of secretFlags(first)) {
      out.push({ key: flag, words: flag, node: <ToneChip tone="danger">{flag}</ToneChip> })
    }
  }

  if (card.developmentOnly) {
    out.push({
      key: 'development',
      words: 'Development only',
      node: (
        <ToneChip tone="muted" title="Each alert is on a dependency needed only to develop">
          Development only
        </ToneChip>
      ),
    })
  }

  return out
}

// Triage is what a card's menu sets aside or brings back, and how its toast names it.
interface Triage {
  targets: SecurityTarget[]
  name: string
}

// setAsideOf is what a card's menu sets aside: the whole card, its package or rule on
// every repository; or, for a card of one repository in the Repo and Org orders (perRepo),
// that repository's alerts alone, which its toast says; null for such a card of a row the
// clones alone raise, which has no alert of its own to set aside. The whole card stays a
// click away in the Level and Recent orders.
function setAsideOf(card: SecurityCard, perRepo: boolean): Triage | null {
  const row = card.rows[0]

  if (!perRepo || row === undefined) {
    return { targets: [{ of: 'card', key: card.key }], name: whatFixes(card) }
  }

  if (row.alerts.length === 0) {
    return null
  }

  return {
    targets: row.alerts.map((a) => ({ of: 'alert', key: a.key })),
    name: `${whatFixes(card)} on ${repoName(row)}`,
  }
}

// broughtBackOf is what a card's Bring back brings back: the card, when its own triage put
// it where it shows; otherwise each of its alerts set aside by its own, the one snoozed or
// dismissed alone, and each repository whose own triage put its row there, which brings
// back every alert on that repository; null when none is, so the menu offers no Bring back
// that would change nothing.
function broughtBackOf(card: SecurityCard): Triage | null {
  if (card.snoozedUntil !== '' || card.dismissedAt !== '') {
    return { targets: [{ of: 'card', key: card.key }], name: whatFixes(card) }
  }

  const alerts = card.rows.flatMap((row) =>
    row.alerts.filter(ownTriage).map((a) => ({ alert: a, repo: repoName(row) })),
  )
  const repos = card.rows.filter((row) => row.repoKey !== '' && (row.snoozedUntil !== '' || row.dismissedAt !== ''))
  const targets: SecurityTarget[] = [
    ...alerts.map(({ alert }): SecurityTarget => ({ of: 'alert', key: alert.key })),
    ...repos.map((row): SecurityTarget => ({ of: 'repo', key: row.repoKey })),
  ]
  const onlyAlert = alerts.length === 1 && repos.length === 0 ? alerts[0] : undefined
  const onlyRepo = repos.length === 1 && alerts.length === 0 ? repos[0] : undefined

  if (targets.length === 0) {
    return null
  }

  return {
    targets,
    name:
      onlyAlert !== undefined
        ? `#${String(onlyAlert.alert.number)} on ${onlyAlert.repo}`
        : onlyRepo !== undefined
          ? `every alert on ${repoName(onlyRepo)}`
          : whatFixes(card),
  }
}

// menuIconClass is a menu item's icon, as the inbox card's menu draws it.
const menuIconClass = 'size-3.5 shrink-0 text-muted'

// repositoryItems are a card's Pin or mute repository, the inbox's (repoRuleItems): its
// repository's pin and mute, and its org's, or, on a card of many, each repository's under
// its name; none where the tab can't change the rules (as in How to read's sample).
function repositoryItems(card: SecurityCard, actions: SecurityActions): MenuItem[] {
  const rules = actions.rules

  if (rules === undefined || card.rows.length === 0) {
    return []
  }

  const repos = [...new Set(card.rows.map(repoName))]
  const only = repos.length === 1 ? repos[0] : undefined

  return [
    {
      label: 'Pin or mute repository',
      icon: <MuteIcon className={menuIconClass} />,
      items: () =>
        only === undefined
          ? repos.map((repo) => ({ label: repo, items: () => repoRuleItems(repo, rules) }))
          : repoRuleItems(only, rules),
    },
  ]
}

// CardRefresh is a card's Refresh, which its quiet button and its menu share: whether it
// reads now (busy), and run, which starts it unless the card is busy already.
interface CardRefresh {
  busy: boolean
  run: () => void
}

// refreshTitle says what a card's Refresh reads, and what it leaves alone.
const refreshTitle = 'Read its alerts from GitHub again, on its repositories alone, without checking every repository'

// refreshItems are a card's Refresh from GitHub, as an inbox card's menu has it, or none
// where the card offers no refresh; divided where it follows other actions.
function refreshItems(refresh: CardRefresh | null, divided: boolean): MenuItem[] {
  if (refresh === null) {
    return []
  }

  return [
    {
      label: 'Refresh from GitHub',
      icon: <RefreshIcon className={menuIconClass} />,
      title: refreshTitle,
      disabled: refresh.busy,
      divided,
      onSelect: refresh.run,
    },
  ]
}

// alertActions are a card's own actions, gathered as an inbox card's Inbox actions are: in
// the Open list, Refresh from GitHub, its repository's pin or mute, then Snooze (the
// inbox's lengths, snoozeMenu) and Dismiss, for what setAsideOf sets aside; in the Snoozed
// and Dismissed lists, Unsnooze or Restore, for what put it there (broughtBackOf), then the
// pin or mute, then Refresh from GitHub.
function alertActions(
  card: SecurityCard,
  tab: SecurityTab,
  perRepo: boolean,
  actions: SecurityActions,
  refresh: CardRefresh | null,
): MenuItem[] {
  const repository = repositoryItems(card, actions)

  if (tab !== 'open') {
    const back = broughtBackOf(card)
    const snoozed = tab === 'snoozed'
    const others = [
      ...(back === null
        ? []
        : [
            {
              label: snoozed ? 'Unsnooze' : 'Restore',
              icon: <ResetIcon className={menuIconClass} />,
              title: snoozed ? 'End the snooze and put it back in Open now' : 'Put it back in Open',
              onSelect: () => {
                actions.onRestore(back.targets, back.name, snoozed)
              },
            },
          ]),
      ...repository,
    ]

    return [...others, ...refreshItems(refresh, others.length > 0)]
  }

  const aside = setAsideOf(card, perRepo)

  return [
    ...refreshItems(refresh, false),
    ...repository,
    ...(aside === null
      ? []
      : [
          {
            label: 'Snooze',
            icon: <ClockIcon className={menuIconClass} />,
            divided: repository.length > 0 || refresh !== null,
            items: () => snoozeMenu(snoozeOf(aside.targets, aside.name, actions)),
          },
          {
            label: 'Dismiss',
            icon: <ArchiveIcon className={menuIconClass} />,
            title: dismissTitle,
            onSelect: () => {
              actions.onDismiss(aside.targets, aside.name)
            },
          },
        ]),
  ]
}

// cardMenu is a card's ⋯, the inbox card's menu (ItemMenu) for what a Security card does:
// open it on GitHub or copy its link; then its own actions, gathered under Alert actions
// as an inbox card's are under Inbox actions (alertActions), while it has any.
function cardMenu(
  card: SecurityCard,
  tab: SecurityTab,
  perRepo: boolean,
  actions: SecurityActions,
  refresh: CardRefresh | null,
): MenuItem[] {
  const url = cardURL(card)
  const own = alertActions(card, tab, perRepo, actions, refresh)

  return [
    {
      label: 'Open on GitHub',
      icon: <ExternalIcon className={menuIconClass} />,
      onSelect: () => {
        openExternal(url)
      },
    },
    {
      label: 'Copy link',
      icon: <LinkIcon className={menuIconClass} />,
      disabled: url === '',
      onSelect: () => {
        actions.onCopyLink(url)
      },
    },
    ...(own.length === 0
      ? []
      : [
          {
            label: 'Alert actions',
            icon: <ShieldAlertIcon className={menuIconClass} />,
            title:
              refresh === null
                ? 'Snooze, dismiss, pin, or mute it. These stay on this Mac.'
                : 'Snooze, dismiss, pin, mute, or refresh it. These stay on this Mac.',
            divided: true,
            items: () => own,
          },
        ]),
  ]
}

// CardTriage is a card's quiet controls, the inbox card's (ItemRow's data-triage), over its
// state column while it is lit (hoverClass: the pointer on it, keyboard focus in it, or its
// menu open), and while it refreshes: Show details, which unfolds every repository's drawer
// and folds them again; Refresh, the inbox card's, which reads the card's alerts again on
// its repositories alone, spinning while it does; in the Open list the inbox's Snooze split
// button and Dismiss, for what setAsideOf sets aside; and the card's menu (cardMenu).
function CardTriage({
  card,
  tab,
  perRepo,
  allOpen,
  onToggleAll,
  actions,
  refresh,
}: {
  card: SecurityCard
  tab: SecurityTab
  perRepo: boolean
  allOpen: boolean
  onToggleAll: () => void
  actions: SecurityActions
  refresh: CardRefresh | null
}) {
  const aside = tab === 'open' ? setAsideOf(card, perRepo) : null
  const busy = refresh?.busy === true

  return (
    <div
      data-triage
      className={`${hoverClass(busy ? 'refresh' : null)} absolute inset-y-0 right-0 z-20 col-[4/5] row-[1/2] w-max rounded-lg wash-raised p-0.5 @max-xl:col-[3/4]`}
    >
      <button
        type="button"
        aria-label="Show details"
        title={allOpen ? 'Fold every repository’s details' : 'Show every repository’s details'}
        aria-expanded={allOpen}
        onClick={onToggleAll}
        className={ghostButtonClass}
      >
        <ChevronDownIcon className={`size-3.5 transition-transform ${allOpen ? 'rotate-180' : ''}`} />
      </button>
      {refresh !== null && (
        <button
          type="button"
          aria-label="Refresh from GitHub"
          title={refreshTitle}
          disabled={busy}
          onClick={refresh.run}
          className={`${ghostButtonClass} disabled:cursor-default`}
        >
          <RefreshIcon className={`size-3.5 ${busy ? 'motion-safe:animate-spin' : ''}`} />
        </button>
      )}
      {aside !== null && (
        <div className="flex items-center gap-0.5 self-center">
          <SnoozeSplit snooze={snoozeOf(aside.targets, aside.name, actions)} />
          <DismissButton
            title={dismissTitle}
            onDismiss={() => {
              actions.onDismiss(aside.targets, aside.name)
            }}
          />
        </div>
      )}
      <div className={hoverClass(null)}>
        <MenuButton
          label="More actions"
          title="More actions"
          items={() => cardMenu(card, tab, perRepo, actions, refresh)}
          className={`${ghostButtonClass} px-1`}
        >
          <MoreIcon className="size-4" />
        </MenuButton>
      </div>
    </div>
  )
}

export interface SecurityCardViewProps {
  card: SecurityCard
  tab: SecurityTab
  actions: SecurityActions
  // perRepo reports a card of one repository, as the Repo and Org orders show them, whose
  // menu sets aside that repository's alerts alone.
  perRepo?: boolean
  // highlighted marks the card a click elsewhere asked for: the menu bar, a banner, or a
  // pull request's chip.
  highlighted?: boolean
  // guided marks its first row, and its first row the clones alone raise, for How to read's
  // markers (data-guide), as the sample card is.
  guided?: boolean
  // heading is the section's heading the card shows under in the Repo and Org orders, its
  // repository or its owner, which its rows don't say again.
  heading?: string
  // sessions are the window's agent sessions the card and its rows name, by ID
  // (cardSessionsById), where they find theirs for the inbox's session tag and panel: none
  // without it.
  sessions?: SessionsById
}

// guideOf is the data-guide mark of a card's row at index i: rows on its first, blast on
// the first row the clones alone raise.
function guideOf(card: SecurityCard, i: number): string | undefined {
  if (i === 0) {
    return 'rows'
  }

  return card.rows.findIndex((r) => r.blast !== null) === i ? 'blast' : undefined
}

// SecurityCardView is one card of the Security tab, an inbox card in its anatomy and its
// parts (ItemRow): the edge down its left side in the color of whose move it is (the
// user's, an agent's in blue, or someone else's); a shield in its severity's tone where an
// inbox card shows its author; its title, a button that unfolds every row's drawer and
// folds them again, a package's with its bump ("lodash → 4.17.21"); its second line, the
// inbox card's story (CardStory: where it stands, by the state its rows lead with), its
// byline (what fixes it, a package's ecosystem and how many advisories and alerts it holds,
// and with more than one row the others counted, and how long ago its newest alert was
// raised), then its chips, the 🛡 chip a related pull request carries (ShieldChip: its
// advisory or how many, rule, or secret and its severity, which opens its page on GitHub)
// and the inbox's chips after it (CardChips); the inbox's track (Track) of where its fix
// stands, each step titled; the inbox's action column (ActionColumn), its next move (the
// inbox's primary) and the agent's slot, the inbox's own (AgentSlot: ✦ Fix… and its ▾ of
// prompts, or the card's session as its pill, which opens its panel); over its state column
// while it is lit, the inbox card's triage (CardTriage: Show details, Refresh, Snooze,
// Dismiss, and ⋯); then a row per repository, each unfolding into its drawer, with its
// details shown a package's advisories (PackageAdvisories), and, on a Go package's card,
// what its clones without an alert said (its blast radius). Never the secret itself.
//
// It is memo's, as an inbox row is (ItemRow): the React Compiler keeps a component's own
// output for unchanged props, but not the element a list hands each card, so without memo
// every card of the tab renders again whenever the tab does, as each read, each sweep's
// progress, and each toast make it. Its props stay the same while its data does: its card
// (shared across reads, securityShare.ts), the tab's actions (SecurityActions), and its
// sessions (cardSessionsById).
export const SecurityCardView = memo(function SecurityCardView({
  card,
  tab,
  actions,
  perRepo = false,
  highlighted = false,
  guided = false,
  heading = '',
  sessions: known = noSessionsById,
}: SecurityCardViewProps) {
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set())
  const edge = cardEdge(card, tab)
  const move = nextMove(card, tab, edge, actions)
  const [slotError, setSlotError] = useState('')
  // work is the card's read from GitHub under way, which its Refresh button and its menu
  // share, so a second click sends no second read.
  const [work, start] = useRowWork()
  const onRefresh = actions.onRefresh
  const refresh: CardRefresh | null =
    onRefresh === undefined
      ? null
      : {
          busy: work === 'refresh',
          run: () => {
            start('refresh', () => onRefresh(card))
          },
        }
  // A card of one row a batch holds says what its row's tag would (rowFollow): Done in
  // session once the batch's session did what it took on there.
  const only = card.rows.length === 1 ? card.rows[0] : undefined
  const held = only === undefined || tab !== 'open' ? null : rowFollow(only)
  const told = cardStory(card, tab)
  const story = held === null ? told : { ...told, text: held.label }
  // aside is when a card in the Snoozed or Dismissed list comes back, or was dismissed, which
  // its triage story says while it is known.
  const aside = setAsideTag(card)
  const asideKnown = tab === 'snoozed' ? aside.snoozedUntil !== '' : aside.dismissedAt !== ''
  const line = cardLine(card, tab === 'open' && card.rows.length > 1 ? cardLead(card)?.state : undefined)
  const sessions = cardSessions(card, known)
  // pillSession is the session the card's agent slot shows as its pill, which no row's tag
  // shows again; cardMove what the card's next move opens, which no drawer offers again.
  const pillSession = useNowAs((now) => cardSession(sessions, now)?.id ?? '')
  const cardMove: CardMove = { pull: move.pull ?? null, resolve: move.verb === 'resolve' }
  const shield = shieldWords(card)
  const chips = cardChips(card)
  const blast = card.blast === null ? [] : cardBlastLines(card.blast)

  const toggle = (repo: string) => {
    setOpen((was) => {
      const next = new Set(was)

      if (next.has(repo)) {
        next.delete(repo)
      } else {
        next.add(repo)
      }

      return next
    })
  }

  // allOpen reports every row's drawer unfolded, which the title folds again.
  const allOpen = card.rows.length > 0 && card.rows.every((r) => open.has(repoName(r)))
  const toggleAll = () => {
    setOpen(allOpen ? new Set() : new Set(card.rows.map(repoName)))
  }
  // chipsId names what the chips say, which describes the card to a screen reader: its
  // kind and severity, and for a secret whether it still works and where it leaked.
  const chipsId = useId()

  return (
    <li
      data-card={card.key}
      data-highlighted={highlighted || undefined}
      aria-label={card.title}
      aria-describedby={chipsId}
      className={`${cardRowClass} scroll-mt-12`}
    >
      <span
        aria-hidden="true"
        data-edge={edge}
        data-guide="edge"
        className={`col-start-1 row-span-2 row-start-1 -my-0.5 self-stretch rounded-r-[0.1875rem] ${edgeBar[edge]}`}
      />
      <span
        aria-hidden="true"
        data-guide="avatar"
        className={`col-start-2 row-start-1 grid size-7 place-items-center rounded-lg ${avatarTints[card.severity]}`}
      >
        <ShieldAlertIcon className="size-4" />
      </span>
      <div className="col-start-3 row-start-1 min-w-0">
        <div className="flex min-w-0 items-center gap-2">
          {/* The heading doesn't clip: the title truncates inside its button, so the
              button's focus ring is drawn whole, and a package's bump after it never does,
              so a long name gives way before the version it moves to. */}
          <h3 className="flex max-w-full min-w-0 items-baseline gap-1">
            <button
              type="button"
              data-card-title
              data-guide="title"
              aria-expanded={allOpen}
              title={`${cardName(card)}\n${allOpen ? 'Fold every repository’s details' : 'Unfold every repository’s details'}; ⌘-click opens GitHub`}
              onClick={(e) => {
                if (e.metaKey) {
                  openExternal(cardURL(card))
                } else {
                  toggleAll()
                }
              }}
              className={`${inkLinkClass} relative z-10 max-w-full min-w-[8ch] cursor-pointer truncate rounded-sm text-left text-sm font-semibold focus-visible:outline-2 focus-visible:outline-accent`}
            >
              {card.title}
            </button>
            {card.package !== null && ' '}
            {card.package !== null && (
              <span data-bump className="shrink-0 text-sm whitespace-nowrap text-muted">
                {bumpWords(card.package)}
              </span>
            )}
          </h3>
          {/* The stretched toggle, as an inbox card's: a click on the card's empty space
              shows its details, every repository's drawer, as Show details does. Every
              control and everything with a title sits above it (relative z-10). Keyboard
              users reach Show details instead, which keyboard focus in the card reveals. */}
          <button
            type="button"
            tabIndex={-1}
            aria-label="Show details"
            aria-expanded={allOpen}
            onClick={toggleAll}
            className="absolute inset-0 z-0"
          />
          <button
            type="button"
            aria-label="Open on GitHub"
            title="Open on GitHub"
            onClick={() => {
              openExternal(cardURL(card))
            }}
            className="relative z-10 shrink-0 rounded-sm text-muted/70 opacity-0 transition-opacity group-hover:opacity-100 hover:text-accent focus-visible:opacity-100"
          >
            <ExternalIcon className="size-3" />
          </button>
        </div>
        {/* The second line clips at the card's edge, but not while a chip's panel is open
            or keyboard focus is in it, so the focus ring shows whole. */}
        <div className="mt-1 flex min-w-0 items-center gap-2 overflow-hidden text-xs whitespace-nowrap text-muted has-[:focus-visible]:overflow-visible has-[[aria-expanded=true]]:overflow-visible">
          {story.triage && asideKnown ? (
            <CardStory story={story} edge={edge}>
              <TriageTag item={aside} tab={tab === 'snoozed' ? 'snoozed' : 'dismissed'} withName={aside.repo} />
            </CardStory>
          ) : story.triage ? (
            <CardStory
              story={{ ...story, triage: false, text: tab === 'snoozed' ? 'Snoozed' : 'Dismissed' }}
              edge={edge}
            />
          ) : (
            story.text !== '' && <CardStory story={story} edge={edge} />
          )}
          <span data-guide="byline" data-line title={line} className="relative z-10 min-w-0 truncate">
            {(story.text !== '' || story.triage) && (
              <span aria-hidden="true" className="mr-2 opacity-60">
                ·
              </span>
            )}
            {line}
            {card.newestAt !== '' && (
              <>
                {line === '' ? '' : ' · '}
                <RelativeTime iso={card.newestAt} show={formatAge} />
              </>
            )}
          </span>
          <span id={chipsId} className="sr-only">
            {[shield.label, ...chips.map((c) => c.words)].join(', ')}
          </span>
          <span data-guide="chips" className="relative z-10 inline-flex shrink-0 items-center gap-1.5">
            <ShieldChip
              severity={card.severity}
              words={shield.words}
              label={shield.label}
              title={shield.title}
              onClick={() => {
                openExternal(shield.url || cardURL(card))
              }}
            />
            <CardChips chips={chips} />
          </span>
        </div>
      </div>
      <div
        data-state-column
        className="relative z-10 col-start-4 row-start-1 flex flex-col items-end justify-center transition-opacity @max-xl:hidden card-lit:opacity-0"
      >
        <Track
          titled
          steps={cardTrack(card).map((s) => ({
            name: s.step,
            state: s.look,
            look: s.look,
            icon: lookIcon(s.look),
            sentence: s.sentence,
          }))}
        />
      </div>
      <CardTriage
        card={card}
        tab={tab}
        perRepo={perRepo}
        allOpen={allOpen}
        onToggleAll={toggleAll}
        actions={actions}
        refresh={refresh}
      />
      <ActionColumn
        className="col-[-2/-1] row-start-1"
        primary={<PrimaryMove move={move} edge={edge} />}
        agent={
          <span className="inline-flex max-w-full min-w-0 items-center">
            <FixSlot card={card} tab={tab} sessions={sessions} actions={actions} onError={setSlotError} />
          </span>
        }
      />
      {/* How to read's sample leaves room between its lines and its rows for the markers
          under its story, byline, and chips, as the inbox's guide leaves room around its
          sample. */}
      <div className={`relative z-10 col-[3/-1] row-start-2 grid grid-cols-subgrid ${guided ? 'mt-7' : 'mt-2'}`}>
        <ErrorText error={slotError} className="col-span-full mb-1" />
        <ul aria-label={`Repositories with ${card.title}`} className="col-span-full grid grid-cols-subgrid gap-y-0.5">
          {card.rows.map((row, i) => {
            const repo = repoName(row)

            return (
              <SecurityRowLine
                key={repo}
                card={card}
                row={row}
                tab={tab}
                guide={guided ? guideOf(card, i) : undefined}
                cardMove={cardMove}
                pillSession={pillSession}
                heading={heading}
                open={open.has(repo)}
                onToggle={toggle}
                actions={actions}
                sessions={known}
              />
            )
          })}
        </ul>
        {allOpen && <PackageAdvisories card={card} />}
        {blast.length > 0 && (
          <div data-blast-card className="col-span-full mt-1.5 flex flex-col gap-0.5 pl-1.5 text-xs text-muted">
            {blast.map((l) => (
              <p key={l}>{l}</p>
            ))}
          </div>
        )}
      </div>
    </li>
  )
})

// openPullWith opens a related pull request: the review sheet through onShowItem while the
// inbox holds it, else its page on GitHub.
export function openPullWith(onShowItem: (itemId: number, url: string) => void): (pull: SecurityPull) => void {
  return (pull) => {
    if (pull.itemId > 0) {
      onShowItem(pull.itemId, pull.url)

      return
    }

    openExternal(pull.url)
  }
}

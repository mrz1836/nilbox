import { useId, useState } from 'react'

import { attempt } from '../../lib/call'

import type { Edge } from '../../lib/nextStep'
import {
  cardBlastLines,
  cardEdge,
  cardLead,
  cardLine,
  cardStory,
  cardTrack,
  dependabotInboxWords,
  pullsOf,
  repoName,
  secretFlags,
  setAsideOf as setAsideTag,
  shieldWords,
  validityWords,
  whatFixes,
  type SecurityTab,
} from '../../lib/security'
import { cardSessions } from '../../lib/securitySessions'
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
import { edgeBar, TriageTag } from '../card/CardParts'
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
  ResetIcon,
  ShieldAlertIcon,
} from '../icons'
import { CardChips, type CardChip } from '../ItemRow'
import { MenuButton, type MenuItem } from '../Menu'
import { RelativeTime } from '../RelativeTime'
import { DismissButton, hoverClass, SnoozeSplit, snoozeMenu } from '../TriageControls'
import { Chip } from './parts'
import {
  asksFix,
  dismissTitle,
  ownTriage,
  SecurityRowLine,
  snoozeOf,
  type CardMove,
  type SecurityActions,
} from './SecurityRow'

// cardURL is a card's page on GitHub: an advisory's, or its one alert's, or its first's.
export function cardURL(card: SecurityCard): string {
  return card.advisory?.url || card.rows[0]?.alerts[0]?.url || ''
}

// NextMove is a card's next move, its primary button: its words, its tooltip, and its
// accessible name when the words alone don't say where it opens; whether it is the user's
// move, loud in the edge's color, or quiet; and whether it opens GitHub, which its ↗ marks.
interface NextMove {
  verb: string
  label: string
  title: string
  name?: string
  loud: boolean
  external: boolean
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

// cardPull is the related pull request a card's next move opens, while one is open: the
// fix's first (as soon as it is known, even while its session still works), then
// Dependabot's, then one that bumps the package; null for none.
export function cardPull(card: SecurityCard): SecurityPull | null {
  const open = [...card.pulls, ...card.rows.flatMap(pullsOf)].filter((p) => p.state === 'open')

  return open.find((p) => p.by === 'fix') ?? open.find((p) => p.by === 'dependabot') ?? open[0] ?? null
}

// pullMove opens a related pull request as an inbox card opens its item: in the review
// sheet while the inbox holds it ("Open #215"), else on GitHub, which its ↗ marks and its
// name and tooltip say ("Open #2" ↗): Dependabot's come to the inbox only when they ask for
// the user's review. Its words fit the primary's slot (--card-primary), so the agent's pill
// beside it reads whole, as an inbox card's does.
function pullMove(pull: SecurityPull, actions: SecurityActions): NextMove {
  const number = `#${String(pull.number)}`
  const act = () => {
    actions.onOpenPull(pull)
  }

  if (pull.itemId > 0) {
    return {
      verb: 'open-pull',
      label: `Open ${number}`,
      title: `Open ${number} in the review sheet`,
      loud: false,
      external: false,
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
    loud: false,
    external: true,
    act,
    pull,
  }
}

// nextMove is a card's primary, the human's move, in the tab it shows in: in the Snoozed and
// Dismissed lists, Unsnooze or Restore, as an inbox card's there; else Resolve on GitHub for
// a secret whose fix merged; the related pull request once one is open (cardPull); or Open
// on GitHub, loud in the edge's color while a row is the user's to do, as an inbox card's
// own move is beside its agent's Work on it. The fix is the agent's move, the slot's.
function nextMove(card: SecurityCard, tab: SecurityTab, edge: Edge, actions: SecurityActions): NextMove {
  const open: NextMove = {
    verb: 'open',
    label: 'Open on GitHub',
    title: 'Open it on GitHub',
    loud: edge === 'yours',
    external: false,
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
          external: false,
          act: () => {
            actions.onRestore(back.targets, back.name, snoozed)
          },
        }
  }

  const resolve = firstContext(card, ['resolve'])

  if (resolve !== null) {
    return {
      verb: 'resolve',
      label: 'Resolve on GitHub',
      title: 'A secret never closes on a merge: mark it revoked on GitHub',
      loud: true,
      external: false,
      act: () => {
        openExternal(resolve.row.alerts[0]?.url ?? cardURL(card))
      },
    }
  }

  const pull = cardPull(card)

  return pull === null ? open : pullMove(pull, actions)
}

// fixFirst is the repository a card's Fix… ticks first: its first row to do (asksFix), the
// rows a fix is the next move on; undefined for none, when every repository has something
// happening about it already, so the card invites no fix.
function fixFirst(card: SecurityCard): SecurityCard['rows'][number] | undefined {
  return card.rows.find(asksFix)
}

// fixMenu is the slot's ▾ on a card, as an inbox card's opens its launch options: the
// prompts for the card's kind of alert, the kind's default first, each opening the Fix
// dialog with it chosen; or, with none, why.
function fixMenu(card: SecurityCard, first: string, actions: SecurityActions): MenuItem[] {
  const fix = actions.onFix
  const offered = actions.fixPrompts(card.kind)

  if (fix === undefined || offered.length === 0) {
    return [{ label: 'No prompt fixes this kind of alert', disabled: true, title: 'Add one on the Prompts page' }]
  }

  return offered.map((p, i) => ({
    label: p.nickname,
    hint: i === 0 ? 'Default' : undefined,
    title: p.name,
    onSelect: () => {
      fix(card, first, p.id)
    },
  }))
}

// FixSlot is a card's agent slot, the inbox card's own (AgentSlot): with no session, ✦ Fix…,
// which opens the Fix dialog on the kind's default prompt, as an inbox card's Work on it
// opens its launch options, and the ▾, the prompts for the card's kind of alert, each
// opening the dialog with it chosen; off, and saying why, while no repository can be ticked.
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
  const why =
    card.kind === 'secret-scanning'
      ? 'Fix the leaked secret: revoke it first, then launch an agent on its repository'
      : 'Choose the repositories to fix, and launch an agent on each'

  return (
    <AgentSlot
      session={session}
      sessions={sessions}
      agents={actions.agents}
      busy={false}
      waits
      launch={{
        words: 'Fix…',
        label: `Fix ${card.title}…`,
        title: can
          ? why
          : tab === 'open'
            ? 'Nothing here to fix now: each repository is being fixed, or waits on a pull request or on GitHub'
            : 'Nothing here to fix now',
        disabled: !can,
        onClick: () => {
          if (can) {
            fix(card, repo)
          }
        },
      }}
      options={(joined) => (
        <MenuButton
          label={`Fix with: ${actions.fixPrompts(card.kind)[0]?.nickname ?? 'no prompt'}`}
          title="Fix with another prompt for these alerts"
          heading="Fix with"
          items={() => fixMenu(card, repo, actions)}
          disabled={!can}
          boxClassName="flex"
          className={optionsClass(joined)}
        >
          <ChevronDownIcon className="size-3 shrink-0" />
        </MenuButton>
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
      {move.external && <ExternalIcon className="size-3 shrink-0" />}
    </button>
  )
}

// noCardMove is what a row of a card of many rows takes from its card's next move: nothing,
// since that move is the card's, never one row's.
const noCardMove: CardMove = { pull: null, resolve: false }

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
        <Chip tone={validity.tone} title={validity.title}>
          {validity.label}
        </Chip>
      ),
    })

    for (const flag of secretFlags(first)) {
      out.push({ key: flag, words: flag, node: <Chip tone="danger">{flag}</Chip> })
    }
  }

  if (card.developmentOnly) {
    out.push({
      key: 'development',
      words: 'Development only',
      node: (
        <Chip tone="muted" title="Each alert is on a dependency needed only to develop">
          Development only
        </Chip>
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

// setAsideOf is what a card's menu sets aside: the whole card, its advisory or rule on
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
// dismissed alone; null when none is, so the menu offers no Bring back that would change
// nothing.
function broughtBackOf(card: SecurityCard): Triage | null {
  if (card.snoozedUntil !== '' || card.dismissedAt !== '') {
    return { targets: [{ of: 'card', key: card.key }], name: whatFixes(card) }
  }

  const alerts = card.rows.flatMap((row) =>
    row.alerts.filter(ownTriage).map((a) => ({ alert: a, repo: repoName(row) })),
  )
  const only = alerts.length === 1 ? alerts[0] : undefined

  if (alerts.length === 0) {
    return null
  }

  return {
    targets: alerts.map(({ alert }) => ({ of: 'alert', key: alert.key })),
    name: only === undefined ? whatFixes(card) : `#${String(only.alert.number)} on ${only.repo}`,
  }
}

// menuIconClass is a menu item's icon, as the inbox card's menu draws it.
const menuIconClass = 'size-3.5 shrink-0 text-muted'

// cardMenu is a card's ⋯, the inbox card's menu (ItemMenu) for what a Security card does:
// open it on GitHub or copy its link; then, in the Open list, Snooze (the inbox's lengths,
// snoozeMenu) and Dismiss, for what setAsideOf sets aside, or, in the Snoozed and Dismissed
// lists, Unsnooze or Restore, for what put it there (broughtBackOf).
function cardMenu(card: SecurityCard, tab: SecurityTab, perRepo: boolean, actions: SecurityActions): MenuItem[] {
  const url = cardURL(card)
  const items: MenuItem[] = [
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
  ]

  if (tab !== 'open') {
    const back = broughtBackOf(card)
    const snoozed = tab === 'snoozed'

    return back === null
      ? items
      : [
          ...items,
          {
            label: snoozed ? 'Unsnooze' : 'Restore',
            icon: <ResetIcon className={menuIconClass} />,
            title: snoozed ? 'End the snooze and put it back in Open now' : 'Put it back in Open',
            divided: true,
            onSelect: () => {
              actions.onRestore(back.targets, back.name, snoozed)
            },
          },
        ]
  }

  const aside = setAsideOf(card, perRepo)

  return aside === null
    ? items
    : [
        ...items,
        {
          label: 'Snooze',
          icon: <ClockIcon className={menuIconClass} />,
          divided: true,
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
      ]
}

// CardTriage is a card's quiet controls, the inbox card's (ItemRow's data-triage), over its
// state column while it is lit (hoverClass: the pointer on it, keyboard focus in it, or its
// menu open): Show details, which unfolds every repository's drawer and folds them again;
// in the Open list the inbox's Snooze split button and Dismiss, for what setAsideOf sets
// aside; and the card's menu (cardMenu).
function CardTriage({
  card,
  tab,
  perRepo,
  allOpen,
  onToggleAll,
  actions,
}: {
  card: SecurityCard
  tab: SecurityTab
  perRepo: boolean
  allOpen: boolean
  onToggleAll: () => void
  actions: SecurityActions
}) {
  const aside = tab === 'open' ? setAsideOf(card, perRepo) : null

  return (
    <div
      data-triage
      className={`${hoverClass(null)} absolute inset-y-0 right-0 z-20 col-[4/5] row-[1/2] w-max rounded-lg wash-raised p-0.5 @max-xl:col-[3/4]`}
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
          items={() => cardMenu(card, tab, perRepo, actions)}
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
}

// guideOf is the data-guide mark of a card's row at index i: rows on its first, blast on
// the first row the clones alone raise.
function guideOf(card: SecurityCard, i: number): string | undefined {
  if (i === 0) {
    return 'rows'
  }

  return card.rows.findIndex((r) => r.blast !== null) === i ? 'blast' : undefined
}

// cardGrid is the inbox card's grid (ItemRow), its columns and their widths the same, so
// a Security card's parts line up with an inbox card's: the edge, the shield where the
// author's picture is, the body, the state column (dropped in a narrow list), and the
// action column; its rows span from the body to the card's end on a grid of the same
// columns, each row's moves and session in the action column.
const cardGrid =
  'grid grid-cols-[0.1875rem_1.875rem_minmax(0,1fr)_var(--card-state)_var(--card-actions)] gap-x-3.5 [--card-actions:20.75rem] [--card-primary:5.625rem] [--card-state:8.25rem] @max-5xl:[--card-actions:16.875rem] @max-4xl:[--card-state:4.75rem] @max-3xl:[--card-actions:10.75rem] @max-3xl:[--card-primary:auto] @max-xl:grid-cols-[0.1875rem_1.875rem_minmax(0,1fr)_var(--card-actions)]'

// SecurityCardView is one card of the Security tab, an inbox card in its anatomy and its
// parts (ItemRow): the edge down its left side in the color of whose move it is (the
// user's, an agent's in blue, or someone else's); a shield in its severity's tone where an
// inbox card shows its author; its title, a button that unfolds every row's drawer and
// folds them again; its second line, the inbox card's story (CardStory: where it stands, by
// the state its rows lead with), its byline (what fixes it, and with more than one row the
// others counted, and how long ago its newest alert was raised), then its chips, the 🛡
// chip a related pull request carries (ShieldChip: its advisory, rule, or secret and its
// severity, which opens its page on GitHub) and the inbox's chips after it (CardChips); the
// inbox's track (Track) of where its fix stands, each step titled; the inbox's action
// column (ActionColumn), its next move (the inbox's primary) and the agent's slot, the
// inbox's own (AgentSlot: ✦ Fix… and its ▾ of prompts, or the card's session as its pill,
// which opens its panel); over its state column while it is lit, the inbox card's triage
// (CardTriage: Show details, Snooze, Dismiss, and ⋯); then a row per repository, each
// unfolding into its drawer, and, on a Go
// advisory's card, what its clones without an alert said (its blast radius). Never the
// secret itself.
export function SecurityCardView({
  card,
  tab,
  actions,
  perRepo = false,
  highlighted = false,
  guided = false,
}: SecurityCardViewProps) {
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set())
  const edge = cardEdge(card, tab)
  const move = nextMove(card, tab, edge, actions)
  const [slotError, setSlotError] = useState('')
  const story = cardStory(card, tab)
  // aside is when a card in the Snoozed or Dismissed list comes back, or was dismissed, which
  // its triage story says while it is known.
  const aside = setAsideTag(card)
  const asideKnown = tab === 'snoozed' ? aside.snoozedUntil !== '' : aside.dismissedAt !== ''
  const line = cardLine(card, tab === 'open' && card.rows.length > 1 ? cardLead(card)?.state : undefined)
  const sessions = cardSessions(card, actions.sessions)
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
      className={`group relative ${cardGrid} scroll-mt-12 items-center border-b border-border py-3 pr-4 transition-colors last:border-b-0 hover:bg-raised/40 data-highlighted:bg-accent/10`}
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
              button's focus ring is drawn whole. */}
          <h3 className="flex max-w-full min-w-0">
            <button
              type="button"
              data-card-title
              data-guide="title"
              aria-expanded={allOpen}
              title={`${card.title}\n${allOpen ? 'Fold every repository’s details' : 'Unfold every repository’s details'}`}
              onClick={toggleAll}
              className={`${inkLinkClass} relative z-10 max-w-full min-w-[8ch] cursor-pointer truncate rounded-sm text-left text-sm font-semibold focus-visible:outline-2 focus-visible:outline-accent`}
            >
              {card.title}
            </button>
          </h3>
        </div>
        {/* The second line clips at the card's edge, but not while a chip's panel is open
            or keyboard focus is in it, so the focus ring shows whole. */}
        <div className="mt-1 flex min-w-0 items-center gap-2 overflow-hidden text-xs whitespace-nowrap text-muted has-[:focus-visible]:overflow-visible has-[[aria-expanded=true]]:overflow-visible">
          {story.triage && asideKnown ? (
            <CardStory story={story} edge={edge}>
              <TriageTag item={aside} tab={tab === 'snoozed' ? 'snoozed' : 'dismissed'} />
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
        className="col-start-4 row-start-1 flex flex-col items-end justify-center transition-opacity @max-xl:hidden card-lit:opacity-0"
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
      <CardTriage card={card} tab={tab} perRepo={perRepo} allOpen={allOpen} onToggleAll={toggleAll} actions={actions} />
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
      <div className={`col-[3/-1] row-start-2 grid grid-cols-subgrid ${guided ? 'mt-7' : 'mt-2'}`}>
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
                cardMove={
                  card.rows.length === 1 ? { pull: move.pull ?? null, resolve: move.verb === 'resolve' } : noCardMove
                }
                open={open.has(repo)}
                onToggle={() => {
                  toggle(repo)
                }}
                actions={actions}
              />
            )
          })}
        </ul>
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
}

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

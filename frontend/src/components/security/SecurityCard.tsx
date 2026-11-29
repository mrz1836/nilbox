import { useId, useState } from 'react'

import {
  cardBlastLines,
  cardEdge,
  cardLine,
  cardTrack,
  repoName,
  secretFlags,
  trackSentence,
  whatFixes,
  type SecurityTab,
} from '../../lib/security'
import { fixable } from '../../lib/securityFix'
import { snoozeChoices, snoozeLength } from '../../lib/triage'
import {
  openExternal,
  type SecurityCard,
  type SecurityContext,
  type SecurityPull,
  type SecurityTarget,
} from '../../platform'
import { edgeBar } from '../card/CardParts'
import { ghostButtonClass, inkLinkClass, primaryButtonClass, smallButtonClass } from '../controls'
import { MoreIcon, ShieldAlertIcon } from '../icons'
import { MenuButton, type MenuItem } from '../Menu'
import { Chip, KindChip, SecurityTrack, SessionPill, SeverityChip, ValidityChip } from './parts'
import { ownTriage, SecurityRowLine, type SecurityActions } from './SecurityRow'

// cardURL is a card's page on GitHub: an advisory's, or its one alert's, or its first's.
export function cardURL(card: SecurityCard): string {
  return card.advisory?.url || card.rows[0]?.alerts[0]?.url || ''
}

// cardIdLink is a card's ID as its chip shows it, and the page it opens: an advisory's GHSA
// ID, its advisory's page; a code scanning rule's ID, its first alert's page, where GitHub
// shows the rule's help; null for a secret, whose card opens on GitHub already, and for an
// ID with no page to open.
function cardIdLink(card: SecurityCard): { text: string; url: string; title: string } | null {
  if (card.advisory !== null && card.advisory.ghsa !== '' && card.advisory.url !== '') {
    return { text: card.advisory.ghsa, url: card.advisory.url, title: 'Open the advisory on GitHub' }
  }

  const first = card.rows[0]?.alerts[0]

  if (card.rule !== null && card.rule.id !== '' && first !== undefined && first.url !== '') {
    return { text: card.rule.id, url: first.url, title: 'Open the alert, with the rule’s help, on GitHub' }
  }

  return null
}

// NextMove is a card's next move, its primary button: Fix… while a row is to do and the
// Fix dialog can open, Resolve on GitHub for a secret whose fix merged, the related pull
// request open, or Open on GitHub.
interface NextMove {
  label: string
  title: string
  act: () => void
}

// asksFix reports a row whose next move is Fix…: to do, or Dependabot couldn't.
function asksFix(row: SecurityCard['rows'][number]): boolean {
  return row.state === 'todo' || row.state === 'dependabot-failed'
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

// nextMove is a card's primary in the tab it shows in.
function nextMove(card: SecurityCard, tab: SecurityTab, actions: SecurityActions): NextMove {
  const open: NextMove = {
    label: 'Open on GitHub',
    title: 'Open it on GitHub',
    act: () => {
      openExternal(cardURL(card))
    },
  }

  if (tab !== 'open') {
    return open
  }

  const resolve = firstContext(card, ['resolve'])

  if (resolve !== null) {
    return {
      label: 'Resolve on GitHub',
      title: 'A secret never closes on a merge: mark it revoked on GitHub',
      act: () => {
        openExternal(resolve.row.alerts[0]?.url ?? cardURL(card))
      },
    }
  }

  const todo = card.rows.find(asksFix)
  const fix = actions.onFix

  if (todo !== undefined && fix !== undefined) {
    return {
      label: 'Fix…',
      title: 'Choose the repositories to fix, and launch an agent on each',
      act: () => {
        fix(card, repoName(todo))
      },
    }
  }

  const pull = firstContext(card, ['fix-open', 'dependabot-open', 'bumped'])?.ctx.pull

  if (pull !== undefined && pull !== null) {
    return {
      label: `Open #${String(pull.number)}`,
      title: pull.itemId > 0 ? 'Open it in the review sheet' : 'Open it on GitHub',
      act: () => {
        actions.onOpenPull(pull)
      },
    }
  }

  return open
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

// triageItems are a card's menu: its snooze lengths, Dismiss, or Bring back once set
// aside, and Open on GitHub.
function triageItems(card: SecurityCard, tab: SecurityTab, perRepo: boolean, actions: SecurityActions): MenuItem[] {
  const open: MenuItem = {
    label: 'Open on GitHub',
    divided: true,
    onSelect: () => {
      openExternal(cardURL(card))
    },
  }

  if (tab !== 'open') {
    const back = broughtBackOf(card)

    return back === null
      ? [{ ...open, divided: false }]
      : [
          {
            label: 'Bring back',
            onSelect: () => {
              actions.onRestore(back.targets, back.name)
            },
          },
          open,
        ]
  }

  const aside = setAsideOf(card, perRepo)
  // fixRow is the first row the Fix dialog may tick, when the card's next move isn't Fix…
  // already: a fix's pull request open, a bump, or a merge GitHub hasn't closed the alert
  // after in a day, which may each never close it.
  const fixRow = card.rows.some(asksFix) ? undefined : card.rows.find(fixable)
  const fix = actions.onFix
  const fixItems: MenuItem[] =
    fixRow === undefined || fix === undefined
      ? []
      : [
          {
            label: 'Fix…',
            title: 'Launch an agent on the repositories to fix again',
            onSelect: () => {
              fix(card, repoName(fixRow))
            },
          },
        ]

  if (aside === null) {
    return [...fixItems, { ...open, divided: fixItems.length > 0 }]
  }

  return [
    ...fixItems,
    ...snoozeChoices.map((days, i) => ({
      divided: i === 0 && fixItems.length > 0,
      label: `Snooze for ${snoozeLength(days)}`,
      hint: days === actions.snoozeDays ? 'Default' : undefined,
      onSelect: () => {
        actions.onSnooze(aside.targets, aside.name, days)
      },
    })),
    {
      label: 'Dismiss on this Mac',
      divided: true,
      title: 'GitHub never hears: the alert stays open there',
      onSelect: () => {
        actions.onDismiss(aside.targets, aside.name)
      },
    },
    open,
  ]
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
}

// SecurityCardView is one card of the Security tab, in the inbox card's anatomy: the edge
// down its left side in the color of whose move it is (the user's, an agent's in blue, or
// someone else's), its title, a button that unfolds every row's drawer and folds them
// again, with its chips (severity, kind, development only, and for a secret whether it
// still works and where it leaked) and its GHSA or rule ID, which opens its page on GitHub,
// one line of what fixes it (and, with more than one row, the rows' states counted),
// the track of where its fix stands, its next move with the agent's session beside it, and
// its menu (Snooze, Dismiss, Bring back, Open on GitHub); then a row per repository, each
// unfolding into its drawer, and, on a Go advisory's card, what its clones without an alert
// said (its blast radius: how many were checked, and those left out). Never the secret
// itself.
export function SecurityCardView({ card, tab, actions, perRepo = false, highlighted = false }: SecurityCardViewProps) {
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set())
  const move = nextMove(card, tab, actions)
  const session = firstContext(card, ['fixing', 'session'])
  const secret = card.kind === 'secret-scanning'
  const firstAlert = card.rows[0]?.alerts[0]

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
  const line = cardLine(card)
  const idLink = cardIdLink(card)
  // chipsId names the chips, which describe the card to a screen reader: its severity and
  // kind, which its line no longer repeats.
  const chipsId = useId()

  return (
    <li
      data-card={card.key}
      data-highlighted={highlighted || undefined}
      aria-label={card.title}
      aria-describedby={chipsId}
      className="relative scroll-mt-12 rounded-lg border border-border bg-surface py-2.5 pr-2.5 pl-4 shadow-card data-highlighted:ring-2 data-highlighted:ring-accent/45"
    >
      <span
        aria-hidden="true"
        data-edge={cardEdge(card, tab)}
        className={`absolute top-2 bottom-2 left-1.5 w-0.75 rounded-sm ${edgeBar[cardEdge(card, tab)]}`}
      />
      <div className="flex items-start gap-3">
        <ShieldAlertIcon className={`mt-0.5 size-4 shrink-0 ${secret ? 'text-danger' : 'text-muted'}`} />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            {/* The heading doesn't clip: the title truncates inside its button, so the
                button's focus ring is drawn whole. */}
            <h3 className="flex max-w-full min-w-0 text-body-lg font-semibold">
              <button
                type="button"
                data-card-title
                aria-expanded={allOpen}
                title={allOpen ? 'Fold every repository’s details' : 'Unfold every repository’s details'}
                onClick={toggleAll}
                className={`${inkLinkClass} max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left focus-visible:outline-2 focus-visible:outline-accent`}
              >
                {card.title}
              </button>
            </h3>
            <span id={chipsId} className="contents">
              <SeverityChip severity={card.severity} />
              <KindChip kind={card.kind} />
            </span>
            {card.developmentOnly && (
              <Chip tone="muted" title="Each alert is on a dependency needed only to develop">
                Development only
              </Chip>
            )}
            {secret && firstAlert !== undefined && <ValidityChip validity={firstAlert.validity} />}
            {secret &&
              firstAlert !== undefined &&
              secretFlags(firstAlert).map((f) => (
                <Chip key={f} tone="danger">
                  {f}
                </Chip>
              ))}
            {idLink !== null && (
              <button
                type="button"
                data-card-id
                title={idLink.title}
                onClick={() => {
                  openExternal(idLink.url)
                }}
                className="cursor-pointer rounded-sm font-mono text-caption text-muted hover:text-accent hover:underline focus-visible:outline-2 focus-visible:outline-accent"
              >
                {idLink.text}
              </button>
            )}
          </div>
          {line !== '' && (
            <p data-line className="mt-1 truncate text-xs text-muted" title={line}>
              {line}
            </p>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <SecurityTrack steps={cardTrack(card)} sentence={trackSentence(card)} />
          <button
            type="button"
            title={move.title}
            onClick={move.act}
            className={move.label === 'Fix…' ? primaryButtonClass : smallButtonClass}
          >
            {move.label}
          </button>
          {session !== null && <SessionPill ctx={session.ctx} agents={actions.agents} />}
          <MenuButton
            label={`More for ${card.title}`}
            title="Snooze, dismiss, or open it on GitHub"
            items={() => triageItems(card, tab, perRepo, actions)}
            className={ghostButtonClass}
          >
            <MoreIcon className="size-3.5" />
          </MenuButton>
        </div>
      </div>
      <ul aria-label={`Repositories with ${card.title}`} className="mt-2 flex flex-col gap-0.5">
        {card.rows.map((row) => {
          const repo = repoName(row)

          return (
            <SecurityRowLine
              key={repo}
              card={card}
              row={row}
              tab={tab}
              open={open.has(repo)}
              onToggle={() => {
                toggle(repo)
              }}
              actions={actions}
            />
          )
        })}
      </ul>
      {card.blast !== null && cardBlastLines(card.blast).length > 0 && (
        <div data-blast-card className="mt-1.5 flex flex-col gap-0.5 pl-1.5 text-xs text-muted">
          {cardBlastLines(card.blast).map((l) => (
            <p key={l}>{l}</p>
          ))}
        </div>
      )}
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

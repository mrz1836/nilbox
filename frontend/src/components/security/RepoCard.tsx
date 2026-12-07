import { memo, useState } from 'react'

import { formatCount } from '../../lib/format'
import type { SecurityTab } from '../../lib/security'
import { initials, repoLine, repoStory, severityOrder, type ShownUnit } from '../../lib/securityRepo'
import { formatAge } from '../../lib/time'
import type { SecurityRepoCard, SecuritySeverity, SecuritySeverityCounts } from '../../platform'
import { ActionColumn, cardVerbClass } from '../card/CardActions'
import { cardRowClass, edgeBar, TriageTag } from '../card/CardParts'
import { CardStory } from '../card/CardStory'
import { inkLinkClass } from '../controls'
import { PinIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import type { SecurityActions } from './SecurityRow'

// ShownRepoCard is a repository's card as the filter shows it: its units those the filter
// keeps, each narrowed to the alerts it keeps (ShownUnit), and its counts summed over them.
export type ShownRepoCard = Omit<SecurityRepoCard, 'units'> & { units: ShownUnit[] }

// severityFills are each severity's part of a card's severity bar and its swatch: one hue,
// the danger token's, fading a step for each severity less bad, so the worst is the boldest
// in either theme. The bar only orders them; the counts under it say which is which.
const severityFills: Readonly<Record<SecuritySeverity, string>> = {
  critical: 'bg-danger',
  high: 'bg-danger/70',
  medium: 'bg-danger/45',
  low: 'bg-danger/25',
}

// SeverityBar is a repository card's state column: its alerts by severity, worst first, as
// a gapped bar whose parts are as long as their counts, and the counts under it.
function SeverityBar({ counts }: { counts: SecuritySeverityCounts }) {
  const shown = severityOrder.filter((s) => counts[s] > 0)
  const words = shown.map((s) => `${formatCount(counts[s])} ${s}`).join(' · ')

  return (
    <div data-severity className="flex w-full max-w-28 flex-col items-end gap-1">
      <span
        role="img"
        aria-label={words === '' ? 'No alert' : words}
        title={words}
        className="flex h-1.75 w-full gap-0.5 overflow-hidden rounded-full bg-raised"
      >
        {shown.map((s) => (
          <span key={s} className={`min-w-0.75 ${severityFills[s]}`} style={{ flexGrow: counts[s] }} />
        ))}
      </span>
      <span aria-hidden="true" className="flex gap-1.75 text-caption whitespace-nowrap text-muted tabular-nums">
        {shown.map((s) => (
          <span key={s} title={`${formatCount(counts[s])} ${s}`} className="inline-flex items-center gap-0.75">
            <span className={`size-1.5 rounded-xs ${severityFills[s]}`} />
            {formatCount(counts[s])}
          </span>
        ))}
      </span>
    </div>
  )
}

export interface RepoCardViewProps {
  card: ShownRepoCard
  tab: SecurityTab
  actions: SecurityActions
  // highlighted marks the card a click elsewhere asked for.
  highlighted?: boolean
  // heading is the section's heading the card shows under in the Org order, its owner,
  // which its title doesn't say again.
  heading?: string
}

// RepoCardView is one repository's card in the repository lens, an inbox card in its
// anatomy and its parts (cardRowClass): the edge in the color of whose move it is (the
// user's while a fix is to do, an agent's in blue, someone else's while it waits on a pull
// request or GitHub); the repository's initials where an inbox card shows its author; its
// name, a button that unfolds its fixes, and the pin of a pinned one; its second line, the
// story (repoStory: "24 fixes to do") and the byline (repoLine: "112 alerts · worst
// critical", and its oldest alert's age); its state column, the severity bar with its
// counts; and its action column, Show (Hide while unfolded), loud while the move is the
// user's.
//
// It is memo's, as a card by fix is (SecurityCardView), its props the same while its data
// is: its card (shared across reads, securityShare.ts) and the tab's actions.
export const RepoCardView = memo(function RepoCardView({
  card,
  tab,
  highlighted = false,
  heading = '',
}: RepoCardViewProps) {
  const [open, setOpen] = useState(false)
  const edge = card.edge
  const story = repoStory(card, tab)
  const line = repoLine(card, tab)
  const name = `${card.owner}/${card.name}`
  const aside = { snoozedUntil: card.snoozedUntil, dismissedAt: card.dismissedAt, setAsideBy: 0 }
  const asideKnown = tab === 'snoozed' ? card.snoozedUntil !== '' : card.dismissedAt !== ''
  const toggle = () => {
    setOpen(!open)
  }

  return (
    <li
      data-card={card.key}
      data-highlighted={highlighted || undefined}
      aria-label={name}
      className={`${cardRowClass} scroll-mt-12`}
    >
      <span
        aria-hidden="true"
        data-edge={edge}
        className={`col-start-1 row-span-2 row-start-1 -my-0.5 self-stretch rounded-r-[0.1875rem] ${edgeBar[edge]}`}
      />
      <span
        aria-hidden="true"
        data-mark
        className="col-start-2 row-start-1 grid size-7 place-items-center rounded-lg bg-raised text-caption font-semibold text-text"
      >
        {initials(card.name)}
      </span>
      <div className="col-start-3 row-start-1 min-w-0">
        <div className="flex min-w-0 items-center gap-1.5">
          <h3 className="flex max-w-full min-w-0 items-baseline">
            <button
              type="button"
              data-card-title
              aria-expanded={open}
              title={`${name}\n${open ? 'Fold its fixes' : 'Show its fixes'}`}
              onClick={toggle}
              className={`${inkLinkClass} relative z-10 max-w-full min-w-[8ch] cursor-pointer truncate rounded-sm text-left text-sm focus-visible:outline-2 focus-visible:outline-accent`}
            >
              {heading !== card.owner && <span className="font-medium text-muted">{card.owner}/</span>}
              <span className="font-semibold">{card.name}</span>
            </button>
          </h3>
          {card.pinned && (
            <span title="Pinned" className="relative z-10 inline-flex shrink-0 text-accent">
              <PinIcon className="size-3" />
              <span className="sr-only">Pinned</span>
            </span>
          )}
          {/* The stretched toggle, as an inbox card's: a click on the card's empty space
              unfolds its fixes, as its name does. */}
          <button
            type="button"
            tabIndex={-1}
            aria-label={open ? 'Hide its fixes' : 'Show its fixes'}
            aria-expanded={open}
            onClick={toggle}
            className="absolute inset-0 z-0"
          />
        </div>
        <div className="mt-1 flex min-w-0 items-center gap-2 overflow-hidden text-xs whitespace-nowrap text-muted has-[:focus-visible]:overflow-visible">
          {story.triage ? (
            <CardStory
              story={
                asideKnown ? story : { ...story, triage: false, text: tab === 'snoozed' ? 'Snoozed' : 'Dismissed' }
              }
              edge={edge}
            >
              <TriageTag item={aside} tab={tab === 'snoozed' ? 'snoozed' : 'dismissed'} withName="" />
            </CardStory>
          ) : (
            <CardStory story={story} edge={edge} />
          )}
          <span data-line title={line} className="relative z-10 min-w-0 truncate">
            <span aria-hidden="true" className="mr-2 opacity-60">
              ·
            </span>
            {line}
            {card.oldestAt !== '' && (
              <>
                {' · oldest '}
                <RelativeTime iso={card.oldestAt} show={formatAge} />
              </>
            )}
          </span>
        </div>
      </div>
      <div
        data-state-column
        className="relative z-10 col-start-4 row-start-1 flex flex-col items-end justify-center transition-opacity @max-xl:hidden card-lit:opacity-0"
      >
        <SeverityBar counts={card.counts} />
      </div>
      <ActionColumn
        className="col-[-2/-1] row-start-1"
        primary={
          <button
            type="button"
            data-verb="show"
            aria-expanded={open}
            title={open ? `Fold ${name}’s fixes` : `Show ${name}’s fixes`}
            onClick={toggle}
            className={cardVerbClass(edge, edge !== 'yours')}
          >
            {open ? 'Hide' : 'Show'}
          </button>
        }
        agent={null}
      />
    </li>
  )
})

import type { ReactNode } from 'react'

import { brand } from '../generated/brand'
import {
  autopilotShareOf,
  budgets,
  drainOf,
  levelFill,
  levelLabels,
  levelText,
  newestRead,
  paceOf,
  readBudget,
  fixesShareOf,
  securityShareOf,
  shareOf,
  summarize,
  writesHeld,
  type AutopilotShare,
  type Budget,
  type Pace,
  type PurposeShare,
} from '../lib/budget'
import { counted, formatCount } from '../lib/format'
import { formatAge, formatUntil } from '../lib/time'
import { toneText } from '../lib/tone'
import type { BudgetDrain, BudgetGauge, BudgetReading, BudgetWrites } from '../platform'
import { AlertIcon } from './icons'

export interface RateGaugeProps {
  // gauge is null until the budgets have loaded.
  gauge: BudgetGauge | null
  now: Date
  // titleId is the id for the heading, which names the panel around it.
  titleId: string
}

const unread: BudgetReading = {
  known: false,
  limit: 0,
  remaining: 0,
  used: 0,
  resetAt: '',
  takenAt: '',
  spent: 0,
  requests: 0,
  complete: false,
  purposes: { inbox: 0, watches: 0, follower: 0, autopilot: 0, security: 0, fixes: 0, other: 0 },
  drain: { draining: false, others: 0, mine: 0, minutes: 0, runsOutAt: '' },
}

// amountText reads a budget as "4,980 of 5,000 left", or says it is unknown.
function amountText(budget: Budget): string {
  return budget.known ? `${formatCount(budget.remaining)} of ${formatCount(budget.limit)} left` : 'not read yet'
}

// resetText says when a budget refills: "Resets in 42m", or that it already has.
function resetText(rate: BudgetReading, budget: Budget, now: Date): string {
  if (!budget.known) {
    return 'Not read yet'
  }

  if (budget.refilled) {
    return 'Refilled since it was read'
  }

  const until = formatUntil(now, rate.resetAt)

  if (until === '') {
    return ''
  }

  return until === 'now' ? 'Resets within a minute' : `Resets in ${until}`
}

// shareText says who used a budget since it refilled: the app's name and what it spent,
// then everything else's ("<app> 45 · everything else 62"), or what the app spent since it
// opened, when it opened after the refill.
function shareText(rate: BudgetReading, now: Date): string {
  const share = shareOf(rate, now)

  if (share === null) {
    return ''
  }

  if (!share.complete) {
    return `${brand.name} ${formatCount(share.app)} since it opened`
  }

  return `${brand.name} ${formatCount(share.app)} · everything else ${formatCount(share.others)}`
}

// readText says how fresh the readings are: each GitHub response the app gets, and each
// look at this panel, reads them again.
function readText(gauge: BudgetGauge | null, now: Date): string {
  const age = formatAge(now, newestRead(gauge))

  if (age === '') {
    return 'Read with every GitHub request'
  }

  return age === 'just now' ? 'Live · read just now' : `Read ${age} ago`
}

// runsOutText says when a draining budget runs out at its pace: "in 12m", or "any minute
// now" once that time is here.
function runsOutText(drain: BudgetDrain, now: Date): string {
  const until = formatUntil(now, drain.runsOutAt)

  return until === '' || until === 'now' ? 'any minute now' : `in ${until}`
}

// DrainLine says, under a budget's row, that everything else spends it fast enough to run
// it out before it refills: how much over how long, and when it runs out at that pace. It
// leads with a short warning and keeps the rest quiet.
function DrainLine({ drain, now }: { drain: BudgetDrain; now: Date }) {
  return (
    <p
      className="mt-1.5 flex gap-1.5 text-xs"
      title={`Something signed in as you, such as gh, a coding agent, or another app, is spending this budget fast. ${brand.name} can't tell which; it spent ${formatCount(drain.mine)} of it meanwhile.`}
    >
      <AlertIcon className={`mt-px size-3.5 shrink-0 ${toneText.warning}`} />
      <span className="text-muted">
        <span className={`font-medium ${toneText.warning}`}>Draining fast.</span> Everything else used{' '}
        <span className="tabular-nums">{formatCount(drain.others)}</span> in{' '}
        {counted(drain.minutes, 'minute', 'minutes')}. At this pace it runs out {runsOutText(drain, now)}.
      </span>
    </p>
  )
}

// percentText reads a small share: "<1%" below one percent, else whole percents.
function percentText(percent: number): string {
  return percent > 0 && percent < 1 ? '<1%' : `${String(Math.round(percent))}%`
}

interface BudgetRowProps {
  label: string
  rate: BudgetReading
  now: Date
}

function BudgetRow({ label, rate, now }: BudgetRowProps) {
  const budget = readBudget(rate, now)
  const reset = resetText(rate, budget, now)
  const share = shareText(rate, now)
  const drain = drainOf(rate, now)

  return (
    <li>
      <div className="flex items-baseline justify-between gap-4 text-sm">
        <span className="font-medium">{label}</span>
        <span className="whitespace-nowrap tabular-nums">
          {budget.known ? (
            <>
              {formatCount(budget.remaining)}
              <span className="text-muted"> of {formatCount(budget.limit)}</span>
            </>
          ) : (
            <span className="text-muted">—</span>
          )}
        </span>
      </div>
      <div
        role="meter"
        aria-label={`${label} budget remaining`}
        aria-valuemin={0}
        aria-valuemax={budget.limit}
        aria-valuenow={budget.remaining}
        aria-valuetext={amountText(budget)}
        className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-raised"
      >
        <div
          className={`h-full rounded-full transition-[width] duration-300 ${levelFill[budget.level]}`}
          style={{ width: `${String(Math.round(budget.percent))}%` }}
        />
      </div>
      {reset !== '' && <p className="mt-1 text-xs whitespace-nowrap text-muted">{reset}</p>}
      {share !== '' && (
        <p
          className="mt-0.5 text-xs whitespace-nowrap text-muted tabular-nums"
          title={`Used since it last refilled: by ${brand.name}, and by everything else signed in as you`}
        >
          Used: {share}
        </p>
      )}
      {drain !== null && <DrainLine drain={drain} now={now} />}
    </li>
  )
}

// purposeText says what a part of the app spent of both budgets: "4 GraphQL points and 12
// REST requests", leaving out a budget it spent nothing of.
function purposeText(share: PurposeShare): string {
  return [
    share.points > 0 ? counted(share.points, 'GraphQL point', 'GraphQL points') : '',
    share.requests > 0 ? counted(share.requests, 'REST request', 'REST requests') : '',
  ]
    .filter((part) => part !== '')
    .join(' and ')
}

// PaceRow says what the inbox's own refreshes spend: what the last cost for the items it
// tracks, and what that comes to in an hour of refreshes. Once Autopilot spent something
// since the GraphQL budget refilled, one line says how much, and once the Security tab's
// reads, or the fix passes telling the authors, spent something of GraphQL or REST, another
// for each.
function PaceRow({
  pace,
  perHour,
  autopilot,
  security,
  fixes,
}: {
  pace: Pace | null
  perHour: number
  autopilot: AutopilotShare | null
  security: PurposeShare | null
  fixes: PurposeShare | null
}) {
  return (
    <div className="border-t border-border px-4 py-3">
      <div className="flex items-baseline justify-between gap-4 text-sm">
        <span className="font-medium">Inbox refresh</span>
        {pace !== null && (
          <span className="whitespace-nowrap tabular-nums">
            {counted(pace.points, 'point', 'points')}
            <span className="text-muted"> · {counted(pace.items, 'item', 'items')}</span>
          </span>
        )}
      </div>
      <p className="mt-1 text-xs text-muted">
        {pace === null
          ? 'Its cost shows after the first refresh.'
          : `${String(perHour)} refreshes an hour: about ${formatCount(pace.perHour)} GraphQL points (${percentText(pace.percent)} of the budget). More items cost more.`}
      </p>
      {autopilot !== null && (
        <p
          className="mt-1 text-xs text-muted tabular-nums"
          title="Its routines' searches, what they watch, and its own reads"
        >
          Autopilot: {counted(autopilot.points, 'GraphQL point', 'GraphQL points')} since it last refilled (
          {percentText(autopilot.percent)} of the budget)
        </p>
      )}
      {security !== null && (
        <p
          className="mt-1 text-xs text-muted tabular-nums"
          title="Its Dependabot, code scanning, and secret scanning reads; one GitHub answers 304 Not Modified costs nothing"
        >
          Security alerts: {purposeText(security)} since each budget last refilled
        </p>
      )}
      {fixes !== null && (
        <p
          className="mt-1 text-xs text-muted tabular-nums"
          title="Telling the authors of the pull requests you fix: a read of each description before it is changed, the comments, and the changes"
        >
          Fixes: {purposeText(fixes)} since each budget last refilled
        </p>
      )}
    </div>
  )
}

interface LaneRowProps {
  heading: string
  // lane is what the app sent GitHub lately in one lane of writes, and how it paces it.
  lane: BudgetWrites
  now: Date
  // amount is what the lane sent lately, beside the heading.
  amount: ReactNode
  description: string
  // resumes names what waits out GitHub's pause, with its verb: "changes resume".
  resumes: string
}

// LaneRow says what the app sent GitHub lately in one of its lanes of writes, and how it
// paces them. While GitHub has asked for a pause, which holds every lane, it says until
// when.
function LaneRow({ heading, lane, now, amount, description, resumes }: LaneRowProps) {
  const held = writesHeld(lane, now)
  const until = formatUntil(now, lane.heldUntil)

  return (
    <div className="border-t border-border px-4 py-3">
      <div className="flex items-baseline justify-between gap-4 text-sm">
        <span className="font-medium">{heading}</span>
        {amount}
      </div>
      <p className="mt-1 text-xs text-muted">{description}</p>
      {held && (
        <p className="mt-1 text-xs font-medium text-warning">
          {until === 'now' || until === ''
            ? `GitHub asked for a pause: ${resumes} shortly`
            : `GitHub asked for a pause: ${resumes} in ${until}`}
        </p>
      )}
    </div>
  )
}

// WritesRow says what the app changed on GitHub for the user in the last hour, such as
// taking them off an item's assignees, and how it paces those changes: what each spends,
// the most it makes, and the reserve it leaves for everything else signed in as the user.
function WritesRow({ writes, now }: { writes: BudgetWrites; now: Date }) {
  return (
    <LaneRow
      heading="Changes on GitHub"
      lane={writes}
      now={now}
      amount={
        <span className="whitespace-nowrap tabular-nums">
          {formatCount(writes.lastHour)}
          <span className="text-muted"> in the last hour</span>
        </span>
      }
      description={`Each spends 1 REST point. ${brand.name} makes at most ${String(writes.perMinute)} a minute and ${String(writes.perHour)} an hour, and none while REST is down to its last ${formatCount(writes.reserve)}.`}
      resumes="changes resume"
    />
  )
}

// ChoresRow says what the app cleared of the user's GitHub notifications in the last hour,
// out of the most it clears in an hour, and how it paces that housekeeping: apart from the
// changes above, with the same reserve.
function ChoresRow({ chores, now }: { chores: BudgetWrites; now: Date }) {
  return (
    <LaneRow
      heading="Housekeeping on GitHub"
      lane={chores}
      now={now}
      amount={
        <span
          className="whitespace-nowrap tabular-nums"
          title={`${formatCount(chores.lastHour)} in the last hour, of ${formatCount(chores.perHour)}`}
        >
          {formatCount(chores.lastHour)}
          <span className="text-muted"> of {formatCount(chores.perHour)}</span>
        </span>
      }
      description={`Notifications marked done or read for you in the last hour. Each spends 1 REST point. ${brand.name} clears at most ${String(chores.perMinute)} a minute and ${String(chores.perHour)} an hour, apart from the changes above, and none while REST is down to its last ${formatCount(chores.reserve)}.`}
      resumes="housekeeping resumes"
    />
  )
}

// RateGauge details the GitHub API budgets behind the toolbar gauge: an overall level set
// by the budget with the least left, then each budget's meter, what is left, when it
// refills, and who used it, then what the inbox's own refreshes cost for the items they
// track, the changes the app made on GitHub, and the notifications it cleared there.
// Every GitHub response the app gets updates it.
export function RateGauge({ gauge, now, titleId }: RateGaugeProps) {
  const summary = summarize(gauge, now)

  return (
    <div className="flex flex-col">
      <div className="flex items-center justify-between gap-4 px-4 pt-3.5">
        <h2 id={titleId} className="text-sm font-semibold">
          API budget
        </h2>
        <span className={`inline-flex items-center gap-1.5 text-xs font-medium ${levelText[summary.level]}`}>
          <span aria-hidden="true" className={`size-1.5 rounded-full ${levelFill[summary.level]}`} />
          {levelLabels[summary.level]}
        </span>
      </div>
      <p className="px-4 pt-0.5 text-xs text-muted">{readText(gauge, now)}</p>
      <ul className="flex flex-col gap-3.5 px-4 py-3.5">
        {budgets.map(({ key, label }) => (
          <BudgetRow key={key} label={label} rate={gauge?.[key] ?? unread} now={now} />
        ))}
      </ul>
      {gauge !== null && (
        <PaceRow
          pace={paceOf(gauge)}
          perHour={gauge.refreshesPerHour}
          autopilot={autopilotShareOf(gauge, now)}
          security={securityShareOf(gauge, now)}
          fixes={fixesShareOf(gauge, now)}
        />
      )}
      {gauge !== null && <WritesRow writes={gauge.writes} now={now} />}
      {gauge !== null && <ChoresRow chores={gauge.chores} now={now} />}
      <p className="border-t border-border px-4 py-2.5 text-xs text-muted">
        Shared with gh, your agents, and anything else signed in as you.
      </p>
    </div>
  )
}

import { use, useId, type ReactNode } from 'react'

import { counted, formatCount } from '../../lib/format'
import { severityLabels } from '../../lib/security'
import { SecurityFilterText } from '../../lib/securityTab'
import { kindOrder, postureIn, stripFilters, type StripPosture } from '../../lib/securityPosture'
import { severityOrder } from '../../lib/securityRepo'
import { formatAge } from '../../lib/time'
import type { SecurityAlertKind, SecurityKindCounts, SecurityView } from '../../platform'
import { captionClass, Switch } from '../controls'
import { BoxIcon, BugIcon, CheckIcon, LockIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { severityFills } from './parts'
import { TrendLine } from './TrendLine'

// SetFilter toggles one value of a key in the toolbar's filter as typed, excluding filters
// with negated (App's setFilter): the strip never writes the query it was drawn with, which
// may be a keystroke behind.
export type SetFilter = (key: string, value: string, negated?: boolean) => void

// kindChips are the kind chips' words, icons, and the KindCounts each counts.
const kindChips: Readonly<
  Record<SecurityAlertKind, { label: string; icon: ReactNode; count: keyof SecurityKindCounts }>
> = {
  dependabot: { label: 'Dependabot', icon: <BoxIcon className="size-3 shrink-0" />, count: 'dependabot' },
  'code-scanning': { label: 'Code scanning', icon: <BugIcon className="size-3 shrink-0" />, count: 'codeScanning' },
  'secret-scanning': { label: 'Secrets', icon: <LockIcon className="size-3 shrink-0" />, count: 'secretScanning' },
}

// partClass is one of the strip's parts; each after the tiles is set apart by a hairline, over
// it while the parts stack, beside it once they sit side by side.
const partClass = 'min-w-0 px-3.5 py-3'

// tileClass is a severity tile, pressedClass its look while the filter has its severity; one
// the filter leaves out while it has another fades, at once: its colors and ring ease, never
// its opacity, whose transition the app's WebKit runs as an animation of a layer of its own,
// holding back the frame that shows the filtered list by two or three frames.
const tileClass =
  'relative flex min-w-0 flex-col items-start gap-px rounded-lg border px-2.5 pt-2 pb-1.75 text-left transition-[color,background-color,border-color,box-shadow]'
const pressedClass = 'border-accent/60 bg-accent/10 ring-1 ring-accent/45 ring-inset hover:bg-accent/14'
const restClass = 'border-border hover:bg-raised/40'

// chipClass is a kind chip, which turns the accent while the filter has its kind.
const chipClass =
  'inline-flex h-5.5 items-center gap-1.25 rounded-full border border-border px-2 text-xs whitespace-nowrap text-muted transition-colors hover:bg-raised hover:text-text aria-pressed:border-accent/60 aria-pressed:bg-accent/10 aria-pressed:text-text'

// Heading is a part's caption.
function Heading({ children }: { children: ReactNode }) {
  return <h3 className={`${captionClass} mb-2`}>{children}</h3>
}

// Tiles are the open alerts by severity, each a toggle of its severity in the filter
// (severity:critical,high), counted under every filter but severity, with the fixes that
// hold them; under them, Runtime only (-is:dev) and the kind chips (kind:), each chip counted
// under every filter but kind. Each is on as the filter is typed (SecurityFilterText), so a
// click shows at once, while the counts follow the query the tab draws with.
function Tiles({ posture, query, onSetFilter }: { posture: StripPosture; query: string; onSetFilter: SetFilter }) {
  const id = useId()
  const on = stripFilters(use(SecurityFilterText) ?? query)

  return (
    <div className={`${partClass} @2xl:col-span-2 @5xl:col-span-1`}>
      <Heading>Open alerts by severity</Heading>
      <div role="group" aria-label="Filter by severity" className="grid grid-cols-2 gap-2 @xl:grid-cols-4">
        {severityOrder.map((s) => {
          const pressed = on.severities.has(s)
          const secrets = s === 'critical' ? posture.secrets : 0
          const fixes = `in ${counted(posture.fixes[s], 'fix', 'fixes')}`

          return (
            <button
              key={s}
              type="button"
              data-tile={s}
              aria-pressed={pressed}
              aria-label={[
                `${severityLabels[s]}: ${counted(posture.counts[s], 'alert', 'alerts')} ${fixes}`,
                secrets > 0 ? `, ${counted(secrets, 'leaked secret', 'leaked secrets')} among them` : '',
              ].join('')}
              title={`${pressed ? 'Stop filtering by' : 'Filter to'} ${s} (severity:${s})`}
              onClick={() => {
                onSetFilter('severity', s)
              }}
              className={`${tileClass} ${pressed ? pressedClass : on.severities.size > 0 ? `${restClass} opacity-60` : restClass}`}
            >
              <span className="flex items-center gap-1.5 text-xs font-semibold text-muted">
                <span aria-hidden="true" className={`size-2.25 shrink-0 rounded-xs ${severityFills[s]}`} />
                {severityLabels[s]}
              </span>
              <span className="text-heading font-semibold text-text tabular-nums">
                {formatCount(posture.counts[s])}
              </span>
              <span
                className="max-w-full truncate text-caption text-muted"
                title={
                  secrets > 0
                    ? `Includes ${counted(secrets, 'leaked secret', 'leaked secrets')}: GitHub gives a secret no severity, so it counts as critical`
                    : undefined
                }
              >
                {fixes}
                {secrets > 0 ? '*' : ''}
              </span>
              {pressed && <CheckIcon className="absolute top-2 right-2 size-3 text-accent" />}
            </button>
          )
        })}
      </div>
      <div className="mt-2.5 flex flex-wrap items-center gap-2 text-xs text-muted">
        <label htmlFor={`${id}-runtime`} className="mr-1 inline-flex items-center gap-2 font-medium text-text">
          <Switch
            id={`${id}-runtime`}
            checked={on.runtime}
            title="Leave out what only development dependencies hold (-is:dev); code scanning and secrets stay"
            onChange={() => {
              onSetFilter('is', 'dev', true)
            }}
          />
          Runtime only
        </label>
        <span role="group" aria-label="Filter by kind" className="inline-flex flex-wrap items-center gap-1.5">
          {kindOrder.map((k) => (
            <button
              key={k}
              type="button"
              data-kind-chip={k}
              aria-pressed={on.kinds.has(k)}
              title={`${on.kinds.has(k) ? 'Stop filtering by' : 'Filter to'} ${kindChips[k].label.toLowerCase()} (kind:${k})`}
              onClick={() => {
                onSetFilter('kind', k)
              }}
              className={chipClass}
            >
              {kindChips[k].icon}
              {kindChips[k].label}{' '}
              <b className="font-semibold text-text tabular-nums">{formatCount(posture.kinds[kindChips[k].count])}</b>
            </button>
          ))}
        </span>
      </div>
    </div>
  )
}

// Headline says the alerts in view and the fixes that clear them: "202 alerts · 53 fixes
// clear them".
function Headline({ posture }: { posture: StripPosture }) {
  if (posture.units === 0) {
    return <p className="text-heading-sm font-semibold text-text">No alert in view</p>
  }

  const fixes = counted(posture.units, 'fix', 'fixes')

  return (
    <p className="text-heading-sm font-semibold text-text">
      {posture.alerts === 0 ? (
        <>
          <b className="text-accent">{fixes}</b> the clones raise
        </>
      ) : (
        <>
          {counted(posture.alerts, 'alert', 'alerts')} · <b className="text-accent">{fixes}</b>{' '}
          {posture.units === 1 ? 'clears it' : 'clear them'}
        </>
      )}
    </p>
  )
}

// Facts say where the alerts in view stand: how many and the fixes that clear them, what is
// being handled (fixes a session works on, pull requests open: their alerts still counted,
// since handled isn't closed), the oldest critical alert, and the repositories and cards by
// fix that hold them.
function Facts({ posture }: { posture: StripPosture }) {
  const oldest = posture.oldestCritical
  const handled = posture.fixing > 0 || posture.pulls > 0

  return (
    <div data-facts className={`${partClass} border-t border-border @5xl:border-t-0 @5xl:border-l`}>
      <Heading>Where you stand</Heading>
      <Headline posture={posture} />
      <ul className="mt-2 flex flex-col gap-1 text-xs text-muted [&_b]:font-semibold [&_b]:text-text [&_b]:tabular-nums">
        <li>
          Being handled:{' '}
          {handled ? (
            <>
              <b>{formatCount(posture.fixing)}</b> fixing in a session · <b>{formatCount(posture.pulls)}</b>{' '}
              {posture.pulls === 1 ? 'pull request open' : 'pull requests open'}
            </>
          ) : (
            'nothing yet'
          )}
        </li>
        <li>
          Oldest critical:{' '}
          {oldest === null ? (
            'none'
          ) : (
            <>
              <b>
                <RelativeTime iso={oldest.at} show={formatAge} />
              </b>{' '}
              ({oldest.label} in {oldest.name})
            </>
          )}
        </li>
        <li>
          In <b>{counted(posture.repos, 'repository', 'repositories')}</b> ·{' '}
          <b>{counted(posture.cards, 'card', 'cards')}</b> by fix
        </li>
      </ul>
    </div>
  )
}

export interface PostureStripProps {
  // view is the tab's view, whose Open list the strip counts in its lens, whichever list
  // shows.
  view: SecurityView
  // query is the toolbar's filter as the tab draws it, which the strip counts under and
  // reads its tiles and switches from.
  query: string
  onSetFilter: SetFilter
}

// PostureStrip is the strip over the Security tab's list, in three parts side by side, the
// tiles over the other two in a narrower tab, and one under another in a narrow one: where its
// open alerts stand, the tiles and switches that filter them, which write the toolbar's filter
// as typing does and read back from it, and the last 30 days. It counts the same in either
// lens. It loads as a chunk of its own with the tab, never in the first paint.
export default function PostureStrip({ view, query, onSetFilter }: PostureStripProps) {
  const posture = postureIn(view, query)

  return (
    <section
      aria-label="Where the open alerts stand"
      data-posture
      className="@container overflow-hidden rounded-xl border border-border bg-surface"
    >
      <div className="grid grid-cols-1 @2xl:grid-cols-2 @5xl:grid-cols-[minmax(0,1.45fr)_minmax(0,1fr)_minmax(0,0.85fr)]">
        <Tiles posture={posture} query={query} onSetFilter={onSetFilter} />
        <Facts posture={posture} />
        <div data-trend className={`${partClass} border-t border-border @2xl:border-l @5xl:border-t-0`}>
          <Heading>Last 30 days</Heading>
          <TrendLine version={view.version} />
        </div>
      </div>
    </section>
  )
}

import { picksName, picksOf, picksWords, type Picked } from '../../lib/securitySelect'
import { ghostButtonClass, iconButtonClass, primaryButtonClass } from '../controls'
import { ArchiveIcon, SparkIcon, XIcon } from '../icons'
import { SnoozeSplit } from '../TriageControls'

export interface BulkBarProps {
  // picked are the repositories with fixes ticked, in Go's order.
  picked: readonly Picked[]
  snoozeDays: number
  // busy holds the bar's actions while one reads what it acts on (a snooze while busy does
  // nothing: the tab drops it).
  busy: boolean
  // onFix opens Fix, one session each; onSnooze and onDismiss set the fixes' alerts aside;
  // onSnoozeSettings opens the snooze settings, from the snooze's menu; onClear unticks
  // every fix.
  onFix: () => void
  onSnooze: (days: number) => void
  onDismiss: () => void
  onSnoozeSettings: () => void
  onClear: () => void
}

// BulkBar is select mode's bar, held at the bottom of the list while the user scrolls and
// anything is ticked: what is ticked, "2 repositories · 26 fixes selected · 117 alerts",
// then ✦ Fix, one session each…, which opens the dialog that launches one session per
// repository, the inbox's Snooze split button and Dismiss for every alert of the fixes
// ticked (on this Mac: GitHub never hears), and ✕, which unticks them all.
export function BulkBar({
  picked,
  snoozeDays,
  busy,
  onFix,
  onSnooze,
  onDismiss,
  onSnoozeSettings,
  onClear,
}: BulkBarProps) {
  const picks = picksOf(picked)
  const words = picksWords(picks)
  const name = picksName(picked)

  return (
    <div
      data-bulk-bar
      role="region"
      aria-label="Selection"
      className="sticky bottom-3 z-30 mx-3 mb-3 flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface py-2 pr-2 pl-3.5 text-body shadow-float"
    >
      <span className="min-w-0">
        <strong className="font-semibold text-text tabular-nums">{words.strong}</strong> selected
        <span className="text-muted tabular-nums"> · {words.alerts}</span>
      </span>
      <span className="grow" />
      <button
        type="button"
        aria-haspopup="dialog"
        title="Fix the fixes ticked: one session, one worktree, and one pull request for each repository"
        disabled={busy}
        onClick={onFix}
        className={`${primaryButtonClass} shrink-0`}
      >
        <SparkIcon className="size-3.5 shrink-0" />
        Fix, one session each…
      </button>
      <SnoozeSplit what={name} snooze={{ snoozeDays, onSnooze, onChangeDefault: onSnoozeSettings }} />
      <button
        type="button"
        aria-label={`Dismiss ${name}`}
        title="Dismiss every alert of the fixes ticked, until you restore them. GitHub never hears, so they stay open there"
        disabled={busy}
        onClick={onDismiss}
        className={`${ghostButtonClass} disabled:opacity-disabled`}
      >
        <ArchiveIcon className="size-3.5" />
        Dismiss
      </button>
      <button
        type="button"
        aria-label="Clear the selection"
        title="Clear the selection"
        onClick={onClear}
        className={iconButtonClass}
      >
        <XIcon className="size-4" />
      </button>
    </div>
  )
}

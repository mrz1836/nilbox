import { formatCount } from '../../lib/format'
import { formatDuration } from '../../lib/scriptRuns'
import {
  failedLine,
  failureLine,
  failuresTitle,
  readingNow,
  slowLine,
  sweepStep,
  type SweepRead,
} from '../../lib/securityProgress'
import { useSeconds } from '../../lib/useSeconds'
import type { SecurityProgress } from '../../platform'
import { ProgressStatus } from '../ProgressStatus'

export interface SweepProgressProps {
  // progress is how far the sweep running has got, or null before it first says.
  progress: SecurityProgress | null
  // detail lists, under the line, each repository being read now with how long it has
  // been, and each read that failed with why, as Settings → Security has room for; the
  // tab's header says it all in one line.
  detail?: boolean
}

// ReadRow is one repository being read now, and how long it has been once that is a
// second or more (most reads take less), marked once slow.
function ReadRow({ read }: { read: SweepRead }) {
  return (
    <li className={read.slow ? 'text-warning' : 'text-muted'}>
      <span className="font-mono">{read.repo}</span>
      {read.ms >= 1000 && <span className="tabular-nums"> · {formatDuration(read.ms)}</span>}
      {read.slow && ' · slow'}
    </li>
  )
}

// SweepProgress is how far a sweep of the Security tab's alerts has got, as the Scripts
// tab's pages show a read of the clones and a run: the shared ProgressStatus (a spinner,
// the lists being read in words, how many repositories are done of how many, and a thin bar
// for a phase that counts them), how long the sweep has run, counted every second as a
// run's time is, then the repository being read the longest, or which ones are slow (past
// slowAfterMs), and how many reads failed so far, each named with why in the count's
// tooltip; or, in detail, every repository being read now and every read that failed,
// listed under it. The step is a status a screen reader reads as it
// changes; the time and the lists aren't, so nothing is heard every second.
export function SweepProgress({ progress, detail = false }: SweepProgressProps) {
  const now = useSeconds(progress !== null)
  const reads = progress === null ? [] : readingNow(progress, now)
  const slow = slowLine(reads)
  const failed = progress === null ? '' : failedLine(progress)
  const elapsed =
    progress === null || progress.startedAt === '' ? '' : formatDuration(now - Date.parse(progress.startedAt))
  const line = (
    <span data-sweep-progress className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      <ProgressStatus step={sweepStep(progress)} />
      {elapsed !== '' && <span className="text-muted tabular-nums">{elapsed}</span>}
      {!detail && slow !== '' && <span className="truncate text-warning">{slow}</span>}
      {!detail && slow === '' && reads[0] !== undefined && <span className="truncate text-muted">{reads[0].repo}</span>}
      {!detail && failed !== '' && progress !== null && (
        <span className="text-warning" title={failuresTitle(progress)}>
          {failed}
        </span>
      )}
    </span>
  )

  if (!detail || progress === null) {
    return line
  }

  const more = progress.failed - progress.failures.length

  return (
    <div className="flex flex-col gap-1.5">
      {line}
      {reads.length > 0 && (
        <ul aria-label="Reading now" className="flex flex-col gap-0.5 pl-5.5">
          {reads.map((read) => (
            <ReadRow key={read.repo} read={read} />
          ))}
        </ul>
      )}
      {progress.failed > 0 && (
        <div className="flex flex-col gap-0.5 pl-5.5 text-warning">
          <p>{failed}:</p>
          <ul aria-label="Reads that failed" className="flex flex-col gap-0.5">
            {progress.failures.map((read, i) => (
              // One repository may fail on more than one list.
              <li key={`${read.repo}-${String(i)}`}>{failureLine(read)}</li>
            ))}
            {more > 0 && <li>and {formatCount(more)} more</li>}
          </ul>
        </div>
      )}
    </div>
  )
}

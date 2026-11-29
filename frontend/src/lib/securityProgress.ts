import type { SecurityProgress } from '../platform'
import { counted, formatCount } from './format'

// The words for how far a sweep of the Security tab's alerts has got, as the tab's header
// and Settings → Security show them while it runs, the way the Scripts tab's pages word a
// read of the clones (lib/manifests' readStep) and a run's time (formatDuration). The
// backend names the phases (internal/event.SecurityPhase) and counts the repositories;
// this file only words them, and decides which read is slow. It is apart from
// lib/security, which the window's first paint loads, since only the tab and the settings
// page, each loaded on its first visit, show a sweep's progress.

// slowAfterMs is how long one repository's reads may take before the progress names it as
// slow: a list answers in about a second, and the GitHub client gives up on a request after
// 30 seconds, so a read past 10 seconds is one to point at, well before it fails.
export const slowAfterMs = 10_000

// RepoRead is one repository's read in a sweep, as the progress lists the reads under way
// and those that failed: the repository, since when, and, for one that failed, why.
type RepoRead = SecurityProgress['reading'][number]

// SweepStep is a sweep's progress in words, with the share of its phase done, from 0 to 1,
// or null for a phase that counts nothing, as ProgressStatus shows it.
export interface SweepStep {
  text: string
  share: number | null
}

// of is "12 of 99 repositories", or "1 of 1 repository".
function of(done: number, total: number): string {
  return `${formatCount(done)} of ${counted(total, 'repository', 'repositories')}`
}

// sweepStep words where a sweep stands, with the share of its phase done: working out the
// repositories, which counts nothing; Dependabot's alerts, one query for every 50
// repositories; the code scanning and secret scanning lists, a read each, four
// repositories at once; then the clones' go.mod files for an open Go advisory, which
// counts nothing. A re-read of a few repositories after a merge says it reads them again.
// Before the sweep first says how far it has got, it only reads.
export function sweepStep(progress: SecurityProgress | null): SweepStep {
  if (progress === null) {
    return { text: 'Reading your repositories’ alerts…', share: null }
  }

  const { phase, done, total, reread } = progress
  const again = reread ? ' again' : ''
  const share = total > 0 ? Math.min(done / total, 1) : null

  switch (phase) {
    case 'repos':
      return { text: 'Finding the repositories to read…', share: null }
    case 'dependabot':
      return { text: `Reading Dependabot alerts${again} · ${of(done, total)}`, share }
    case 'scanning':
      return { text: `Reading code scanning and secret scanning${again} · ${of(done, total)}`, share }
    case 'clones':
      return { text: 'Reading your clones’ go.mod files…', share: null }
  }
}

// SweepRead is one repository being read now, how long it has been, and whether that is
// slow (past slowAfterMs).
export interface SweepRead {
  repo: string
  ms: number
  slow: boolean
}

// readingNow are the repositories the sweep reads now, as of nowMs, the longest first, as
// Go lists them.
export function readingNow(progress: SecurityProgress, nowMs: number): SweepRead[] {
  return progress.reading.map((r) => {
    const ms = Math.max(0, nowMs - Date.parse(r.since))

    return { repo: r.repo, ms, slow: ms >= slowAfterMs }
  })
}

// slowLine says which repositories are slow, the longest first, for the one line the tab's
// header has: "acme-org/api is slow", "acme-org/api and 1 more are slow", or '' while none
// is.
export function slowLine(reads: readonly SweepRead[]): string {
  const slow = reads.filter((r) => r.slow)
  const first = slow[0]

  if (first === undefined) {
    return ''
  }

  return slow.length === 1 ? `${first.repo} is slow` : `${first.repo} and ${formatCount(slow.length - 1)} more are slow`
}

// failedLine says how many reads failed so far: "1 read failed", "3 reads failed", or ''.
export function failedLine(progress: SecurityProgress): string {
  return progress.failed === 0 ? '' : `${counted(progress.failed, 'read', 'reads')} failed`
}

// failureLine says one read that failed, and why: "acme-org/api: Bad credentials".
export function failureLine(read: RepoRead): string {
  return read.problem === '' ? read.repo : `${read.repo}: ${read.problem}`
}

// failuresTitle lists the reads that failed so far, a line each, and how many more Go
// counted than it named, for the tooltip of the header's count.
export function failuresTitle(progress: SecurityProgress): string {
  const lines = progress.failures.map(failureLine)
  const more = progress.failed - progress.failures.length

  return more > 0 ? [...lines, `and ${formatCount(more)} more`].join('\n') : lines.join('\n')
}

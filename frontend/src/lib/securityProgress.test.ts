import { describe, expect, it } from 'vitest'

import { FIXED_NOW } from '../test/clock'
import { securityProgress } from '../test/fixtures'
import {
  failedLine,
  failureLine,
  failuresTitle,
  readingNow,
  slowAfterMs,
  slowLine,
  sweepStep,
} from './securityProgress'

// secondsAgo is the time seconds before FIXED_NOW, as RFC 3339 text.
function secondsAgo(seconds: number): string {
  return new Date(FIXED_NOW.getTime() - seconds * 1000).toISOString()
}

describe('sweepStep', () => {
  it('words each phase, with how many repositories are done of how many', () => {
    expect(sweepStep(null)).toEqual({ text: 'Reading your repositories’ alerts…', share: null })
    expect(sweepStep(securityProgress({ phase: 'repos', done: 0, total: 0 }))).toEqual({
      text: 'Finding the repositories to read…',
      share: null,
    })
    expect(sweepStep(securityProgress({ phase: 'dependabot', done: 50, total: 120 }))).toEqual({
      text: 'Reading Dependabot alerts · 50 of 120 repositories',
      share: 50 / 120,
    })
    expect(sweepStep(securityProgress({ phase: 'scanning', done: 0, total: 1 }))).toEqual({
      text: 'Reading code scanning and secret scanning · 0 of 1 repository',
      share: 0,
    })
    expect(sweepStep(securityProgress({ phase: 'scanning', done: 1234, total: 2500 })).text).toBe(
      'Reading code scanning and secret scanning · 1,234 of 2,500 repositories',
    )
    expect(sweepStep(securityProgress({ phase: 'clones', done: 0, total: 0 }))).toEqual({
      text: 'Reading your clones’ go.mod files…',
      share: null,
    })
  })

  it('says a re-read of a few repositories reads them again', () => {
    expect(sweepStep(securityProgress({ phase: 'dependabot', done: 1, total: 2, reread: true })).text).toBe(
      'Reading Dependabot alerts again · 1 of 2 repositories',
    )
    expect(sweepStep(securityProgress({ phase: 'scanning', done: 0, total: 1, reread: true })).text).toBe(
      'Reading code scanning and secret scanning again · 0 of 1 repository',
    )
  })

  it('counts nothing for a phase with no total, and never past the whole', () => {
    expect(sweepStep(securityProgress({ phase: 'scanning', done: 0, total: 0 })).share).toBeNull()
    expect(sweepStep(securityProgress({ phase: 'scanning', done: 5, total: 4 })).share).toBe(1)
  })
})

describe('the reads under way', () => {
  it('says how long each repository has been read, the slow ones past the threshold', () => {
    const progress = securityProgress({
      reading: [
        { repo: 'acme-org/api', since: secondsAgo(42), problem: '' },
        { repo: 'acme-org/web', since: secondsAgo(slowAfterMs / 1000), problem: '' },
        { repo: 'beta-org/tools', since: secondsAgo(3), problem: '' },
      ],
    })
    const reads = readingNow(progress, FIXED_NOW.getTime())

    expect(reads).toEqual([
      { repo: 'acme-org/api', ms: 42_000, slow: true },
      { repo: 'acme-org/web', ms: slowAfterMs, slow: true },
      { repo: 'beta-org/tools', ms: 3000, slow: false },
    ])
    expect(slowLine(reads)).toBe('acme-org/api and 1 more are slow')
    expect(slowLine(reads.slice(1))).toBe('acme-org/web is slow')
    expect(slowLine(reads.slice(2))).toBe('')
    expect(slowLine([])).toBe('')
  })

  it('never counts a read as begun after now', () => {
    const progress = securityProgress({ reading: [{ repo: 'acme-org/api', since: secondsAgo(-5), problem: '' }] })

    expect(readingNow(progress, FIXED_NOW.getTime())).toEqual([{ repo: 'acme-org/api', ms: 0, slow: false }])
  })
})

describe('the reads that failed', () => {
  it('counts them, names each with why, and how many more Go counted', () => {
    expect(failedLine(securityProgress())).toBe('')
    expect(failedLine(securityProgress({ failed: 1 }))).toBe('1 read failed')

    const progress = securityProgress({
      failures: [
        { repo: 'acme-org/api', since: secondsAgo(10), problem: 'Bad credentials' },
        { repo: 'acme-org/web', since: secondsAgo(5), problem: '' },
      ],
      failed: 7,
    })

    expect(failedLine(progress)).toBe('7 reads failed')
    expect(failureLine(progress.failures[0] ?? { repo: '', since: '', problem: '' })).toBe(
      'acme-org/api: Bad credentials',
    )
    expect(failuresTitle(progress)).toBe('acme-org/api: Bad credentials\nacme-org/web\nand 5 more')
    expect(failuresTitle({ ...progress, failed: 2 })).toBe('acme-org/api: Bad credentials\nacme-org/web')
  })
})

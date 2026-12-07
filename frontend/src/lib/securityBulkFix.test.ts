import { describe, expect, it } from 'vitest'

import type { SecurityFixUnit } from '../platform'
import { fixPlan, fixUnit } from '../test/fixtures'
import {
  bulkOpenLabel,
  bulkRepoOf,
  largeLine,
  launchingOf,
  leftOutLine,
  namesLine,
  sizeLine,
  sizeOf,
  type BulkPick,
} from './securityBulkFix'

// dep is a Dependabot unit bumping pkg, to do unless over says.
function dep(pkg: string, over: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
  return fixUnit({ key: `dependabot:npm:${pkg}:web/package.json`, label: pkg, package: pkg, ...over })
}

// pick is example-api's pick of the units keyed keys.
function pick(keys: string[]): BulkPick {
  return { card: 'repo:acme-org/example-api', owner: 'acme-org', name: 'example-api', cloned: true, units: keys }
}

describe('Fix, one session each', () => {
  it('takes a repository’s fixes ticked a batch may still take, in Go’s order, counting the rest', () => {
    const plan = fixPlan([
      dep('lodash'),
      dep('qs', { state: 'fixing', claimedBy: 'sec-example-api-20261207' }),
      dep('minimist'),
      dep('semver'),
    ])
    // minimist first in the pick: the plan's order wins.
    const bulk = bulkRepoOf(
      pick([
        'dependabot:npm:minimist:web/package.json',
        'dependabot:npm:lodash:web/package.json',
        'dependabot:npm:qs:web/package.json',
        'dependabot:npm:gone:web/package.json',
      ]),
      plan,
    )

    expect(bulk.repo).toBe('acme-org/example-api')
    expect(bulk.units.map((u) => u.package)).toEqual(['lodash', 'minimist'])
    expect(bulk.leftOut).toBe(2)
    expect(leftOutLine(bulk.leftOut)).toBe('2 ticked fixes left out: in a session or PR now, or gone')
    expect(leftOutLine(0)).toBe('')
  })

  it('takes the 10 worst on asking, and sizes a session as one checklist holds', () => {
    const units = Array.from({ length: 12 }, (_, i) => dep(`pkg-${String(i)}`))

    expect(launchingOf(units, false)).toHaveLength(12)
    expect(launchingOf(units, true).map((u) => u.package)).toEqual(units.slice(0, 10).map((u) => u.package))
    expect([sizeOf(10), sizeOf(11), sizeOf(50), sizeOf(51)]).toEqual(['fine', 'large', 'large', 'over'])
    expect(sizeLine(7)).toBe('')
    expect(sizeLine(23)).toBe('Large sessions stall: 23 fixes in one.')
    expect(sizeLine(51)).toBe('Over 50 fixes: one checklist holds 50 at most.')
  })

  it('names the fixes as a repository’s Fixes line does, and what the dialog launches', () => {
    const units = [
      dep('github.com/go-git/go-git/v5'),
      dep('golang.org/x/crypto'),
      dep('lodash'),
      dep('qs'),
      dep('semver'),
    ]

    expect(namesLine(units)).toBe('go-git/v5, x/crypto, lodash, qs, +1')
    expect(bulkOpenLabel(2, 26, ['Claude'])).toBe('Open 2 sessions in Claude · 26 fixes')
    expect(bulkOpenLabel(1, 1, ['Claude', 'Codex'])).toBe('Open 1 session · 1 fix')
  })

  it('warns of the repositories past 10 fixes, by name for one', () => {
    const many = (n: number) => Array.from({ length: n }, (_, i) => dep(`pkg-${String(i)}`))
    const keys = (units: SecurityFixUnit[]) => units.map((u) => u.key)
    const big = many(23)
    const small = many(3)

    expect(largeLine([bulkRepoOf(pick(keys(small)), fixPlan(small))])).toBe('')
    expect(largeLine([bulkRepoOf(pick(keys(big)), fixPlan(big))])).toBe('example-api has 23 fixes.')
    expect(largeLine([bulkRepoOf(pick(keys(big)), fixPlan(big)), bulkRepoOf(pick(keys(big)), fixPlan(big))])).toBe(
      '2 repositories have more than 10 fixes.',
    )
  })
})

import { describe, expect, it } from 'vitest'

import type { SecurityFixUnit } from '../platform'
import { fixAlert, fixClone, fixUnit, prompt } from '../test/fixtures'
import {
  alertKeysOf,
  batchPrompts,
  fixesLine,
  fixGroups,
  leftOutWords,
  openingOf,
  placeOf,
  previewLine,
  repoOpenLabel,
  scopeKeys,
  secretsLine,
  shortName,
  sizeGuard,
  uncoveredKinds,
} from './securityRepoFix'

// dep is a Dependabot unit of pkg in manifest, of severity, to do.
function dep(pkg: string, manifest = 'web/package.json', over: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
  return fixUnit({ key: `dependabot:npm:${pkg}:${manifest}`, label: pkg, package: pkg, manifest, ...over })
}

// code is a code scanning unit of CodeQL's rule id.
function code(id: string, over: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
  return fixUnit({
    key: `code-scanning:CodeQL:${id}`,
    kind: 'code-scanning',
    label: id,
    rule: id,
    tool: 'CodeQL',
    ...over,
  })
}

const secret = fixUnit({
  key: 'secret:9',
  kind: 'secret-scanning',
  label: 'Generic API key',
  secretTypeName: 'Generic API key',
})

describe('openingOf', () => {
  it('opens Fix… on Everything, Critical & high on its button, a kind on Custom, and Choose… on Fixes', () => {
    expect(openingOf('all', false)).toEqual({ pressed: 'all', ticks: 'all', fixes: false })
    expect(openingOf('critical-high', false)).toEqual({
      pressed: 'critical-high',
      ticks: 'critical-high',
      fixes: false,
    })
    expect(openingOf('dependabot', false)).toEqual({ pressed: 'custom', ticks: 'dependabot', fixes: false })
    expect(openingOf('code-scanning', false)).toEqual({ pressed: 'custom', ticks: 'code-scanning', fixes: false })
    expect(openingOf('choose', false)).toEqual({ pressed: 'custom', ticks: null, fixes: true })
  })

  it('opens on its preset, the fixes in view or the next pass, but for Choose…', () => {
    expect(openingOf('all', true)).toEqual({ pressed: 'preset', ticks: 'preset', fixes: false })
    expect(openingOf('code-scanning', true)).toEqual({ pressed: 'preset', ticks: 'preset', fixes: false })
    expect(openingOf('next', true)).toEqual({ pressed: 'preset', ticks: 'preset', fixes: false })
    expect(openingOf('choose', true)).toEqual({ pressed: 'custom', ticks: null, fixes: true })
  })
})

describe('scopeKeys', () => {
  it('takes the units the dialog ticks to start that the scope holds', () => {
    const units = [
      dep('crit', 'web/package.json', { alerts: [fixAlert(1, 'critical')] }),
      dep('dev', 'web/package.json', { alerts: [fixAlert(2, 'low')], scope: 'development' }),
      code('go/xss', { alerts: [fixAlert(3, 'medium')] }),
      dep('maybe', 'web/package.json', { state: 'maybe-fixed' }),
      secret,
    ]

    expect(scopeKeys(units, 'all')).toEqual([
      'dependabot:npm:crit:web/package.json',
      'dependabot:npm:dev:web/package.json',
      'code-scanning:CodeQL:go/xss',
    ])
    expect(scopeKeys(units, 'critical-high')).toEqual(['dependabot:npm:crit:web/package.json'])
    expect(scopeKeys(units, 'runtime')).toEqual(['dependabot:npm:crit:web/package.json', 'code-scanning:CodeQL:go/xss'])
    expect(scopeKeys(units, 'code-scanning')).toEqual(['code-scanning:CodeQL:go/xss'])
  })
})

describe('placeOf', () => {
  it('lists a secret apart, a unit something handles as left out, and a bump with no fix as such', () => {
    expect(placeOf(dep('a'))).toBe('open')
    expect(placeOf(dep('a', 'web/package.json', { state: 'maybe-fixed' }))).toBe('open')
    expect(placeOf(secret)).toBe('secret')
    expect(placeOf(dep('a', 'web/package.json', { state: 'fixing', claimedBy: 'sec-x-1' }))).toBe('handled')
    expect(placeOf(dep('a', 'web/package.json', { state: 'fix-open' }))).toBe('handled')
    expect(placeOf(dep('a', 'web/package.json', { noFix: true }))).toBe('unreleased')
  })

  it('says why a unit is left out', () => {
    expect(leftOutWords(dep('a', 'web/package.json', { state: 'fixing', claimedBy: 'sec-x-1' }))).toBe(
      'In batch sec-x-1, left out',
    )
    expect(leftOutWords(dep('a', 'web/package.json', { state: 'dependabot-open' }))).toBe('Dependabot PR, left out')
    // A unit its batch's session ticked done waits for the batch, never batched again.
    const done = dep('a', 'web/package.json', { state: 'fixing', doneIn: 'sec-x-1' })
    expect(placeOf(done)).toBe('handled')
    expect(leftOutWords(done)).toBe('Done in batch sec-x-1, left out')
  })
})

describe('fixGroups', () => {
  it('groups as a repository’s card does: each kind’s groups where their worst comes, the secrets last', () => {
    const groups = fixGroups([
      secret,
      code('go/xss'),
      dep('lodash', 'tools/package.json'),
      dep('qs', 'web/package.json'),
      dep('minimist', 'tools/package.json'),
    ])

    expect(groups.map((g) => [g.heading, g.units.map((u) => u.label)])).toEqual([
      ['Dependabot · npm · tools/package.json', ['lodash', 'minimist']],
      ['Dependabot · npm · web/package.json', ['qs']],
      ['Code scanning · CodeQL', ['go/xss']],
      ['Leaked secret', ['Generic API key']],
    ])
  })
})

describe('shortName', () => {
  it('drops a module path’s host, and its owner when a path follows', () => {
    expect(shortName(dep('github.com/go-git/go-git/v5'))).toBe('go-git/v5')
    expect(shortName(dep('golang.org/x/crypto'))).toBe('x/crypto')
    expect(shortName(dep('@babel/traverse'))).toBe('@babel/traverse')
    expect(shortName(code('go/sql-injection'))).toBe('go/sql-injection')
    expect(shortName(secret)).toBe('Generic API key')
  })
})

describe('the sections’ lines', () => {
  it('says the fixes ticked, those left out, and the first four by name', () => {
    const ticked = ['a', 'b', 'c', 'd', 'e', 'f'].map((p) => dep(p))

    expect(fixesLine(ticked, 7)).toEqual({
      strong: '6 fixes · 12 alerts',
      rest: ' · 7 left out (in a session or PR) · a, b, c, d, +2',
    })
    expect(fixesLine(ticked.slice(0, 1), 0)).toEqual({ strong: '1 fix · 2 alerts', rest: ' · a' })
    expect(fixesLine([], 2)).toEqual({
      strong: 'Nothing ticked',
      rest: ' · 2 left out (in a session or PR) · open to choose',
    })
  })

  it('says the preview’s lines, or why it has none yet', () => {
    expect(previewLine(15, 49)).toEqual({ strong: '15 lines', rest: ' · one pull request for 49 alerts' })
    expect(previewLine('planning', 1)).toEqual({ strong: 'Planning…', rest: ' · one pull request for 1 alert' })
    expect(previewLine('not-cloned', 2)).toEqual({
      strong: 'Planned once cloned',
      rest: ' · one pull request for 2 alerts',
    })
    expect(previewLine('none', 0)).toEqual({ strong: 'Nothing to preview', rest: ' · tick a fix' })
    // A plan Go refused says why, never that it plans on.
    expect(previewLine({ failed: 'A batch runs in a worktree of its own.' }, 3)).toEqual({
      strong: 'Can’t plan it',
      rest: ' · A batch runs in a worktree of its own.',
    })
  })
})

describe('sizeGuard', () => {
  it('warns past 10, splits into passes of 10, and refuses past 50', () => {
    expect(sizeGuard(10, false, 0)).toEqual({ kind: 'none' })
    expect(sizeGuard(23, false, 0)).toEqual({ kind: 'large', n: 23, passes: 3 })
    expect(sizeGuard(23, true, 71)).toEqual({ kind: 'pass', passes: 3, alerts: 71 })
    expect(sizeGuard(51, true, 0)).toEqual({ kind: 'over', n: 51 })
  })
})

describe('repoOpenLabel', () => {
  it('names what the launch takes', () => {
    expect(repoOpenLabel(7, 'Claude', true, false)).toBe('Open in Claude · 7 fixes')
    expect(repoOpenLabel(10, 'Claude', true, true)).toBe('Open pass 1 in Claude · 10 fixes')
    expect(repoOpenLabel(1, 'Codex', false, false)).toBe('Clone and open in Codex · 1 fix')
    expect(repoOpenLabel(3, '', true, false)).toBe('Open · 3 fixes')
  })
})

describe('batchPrompts', () => {
  const both = prompt({ id: 1, appliesTo: 'alert', alertKinds: ['dependabot', 'code-scanning'], batch: true })
  const deps = prompt({ id: 2, appliesTo: 'alert', alertKinds: ['dependabot'], batch: true })
  const one = prompt({ id: 3, appliesTo: 'alert', alertKinds: ['dependabot'] })
  const secrets = prompt({ id: 4, appliesTo: 'alert', alertKinds: ['secret-scanning'], batch: true })

  it('offers the batch prompts for a kind a batch takes, those covering every kind first', () => {
    expect(batchPrompts([deps, one, both, secrets], [dep('a'), code('b')]).map((p) => p.id)).toEqual([1, 2])
    expect(batchPrompts([deps, one, both], [dep('a')]).map((p) => p.id)).toEqual([2, 1])
  })

  it('names the kinds a prompt doesn’t cover', () => {
    expect(uncoveredKinds(deps, [dep('a'), code('b')])).toEqual(['code-scanning'])
    expect(uncoveredKinds(both, [dep('a'), code('b')])).toEqual([])
    expect(uncoveredKinds(undefined, [code('b')])).toEqual([])
  })
})

describe('alertKeysOf', () => {
  it('names each unit’s alerts and the rows its clones raise', () => {
    const unit = dep('lodash', 'web/package.json', {
      alerts: [fixAlert(1), fixAlert(2)],
      clones: [fixClone('GHSA-c')],
    })

    expect(alertKeysOf([unit])).toEqual([
      'dependabot:acme-org/example-api#1',
      'dependabot:acme-org/example-api#2',
      'dependabot:acme-org/example-api@GHSA-c',
    ])
  })
})

describe('secretsLine', () => {
  it('counts the leaked secrets fixed alone', () => {
    expect(secretsLine([dep('a'), secret])).toBe('1 leaked secret, fixed alone')
    expect(secretsLine([dep('a')])).toBe('')
  })
})

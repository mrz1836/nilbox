// A Dependabot card's package as some of its rows show it (Labs): the advisories of their
// alerts and of what their clones alone raise, and the bump that clears those. Go words the
// whole card's package, and the repository order's narrowed card, by this rule
// (secalerts' narrowPackage and patchTo); the filter, which keeps some of a card's rows, and
// the Fix dialog, which bumps one row, keep the same rule here, so the window never says a
// bump Go wouldn't.

import type { SecurityRow } from '../platform'
import type { SecurityPackage } from './securityTab'

// Semver is a version semantic versioning reads: its three numbers, as written with no
// leading zero, and its pre-release identifiers, none for a release.
interface Semver {
  core: [string, string, string]
  pre: string[]
}

// numeric reports a number as a version writes one: digits, with no leading zero but for 0.
function numeric(s: string): boolean {
  return /^(0|[1-9]\d*)$/.test(s)
}

// identifiers reports dot-separated identifiers, each a run of ASCII letters, digits, and
// hyphens; for a pre-release, a numeric one has no leading zero.
function identifiers(s: string, prerelease: boolean): boolean {
  return s.split('.').every((id) => /^[0-9A-Za-z-]+$/.test(id) && !(prerelease && /^\d+$/.test(id) && !numeric(id)))
}

// parseSemver reads raw as semantic versioning does, a leading v aside, as Go's semver.Parse
// does; null for one it can't read (1.2, 1.0.post1).
export function parseSemver(raw: string): Semver | null {
  let rest = raw.startsWith('v') ? raw.slice(1) : raw
  const plus = rest.indexOf('+')

  if (plus >= 0) {
    if (!identifiers(rest.slice(plus + 1), false)) {
      return null
    }

    rest = rest.slice(0, plus)
  }

  const dash = rest.indexOf('-')
  const core = (dash >= 0 ? rest.slice(0, dash) : rest).split('.')
  const pre = dash >= 0 ? rest.slice(dash + 1) : null

  if (core.length !== 3 || !core.every(numeric) || (pre !== null && !identifiers(pre, true))) {
    return null
  }

  return { core: [core[0] ?? '', core[1] ?? '', core[2] ?? ''], pre: pre === null ? [] : pre.split('.') }
}

// compareText compares a and b by their code units, as Go compares strings of ASCII.
function compareText(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0
}

// compareNumber compares two runs of digits by their numbers, of any length.
function compareNumber(a: string, b: string): number {
  const x = a.replace(/^0+(?=\d)/, '')
  const y = b.replace(/^0+(?=\d)/, '')

  return x.length !== y.length ? (x.length < y.length ? -1 : 1) : compareText(x, y)
}

// compareIdent compares two pre-release identifiers: numbers numerically, and below words.
function compareIdent(a: string, b: string): number {
  const na = /^\d+$/.test(a)
  const nb = /^\d+$/.test(b)

  if (na && nb) {
    return compareNumber(a, b)
  }

  return na ? -1 : nb ? 1 : compareText(a, b)
}

// compareSemver compares a and b by semantic versioning's precedence, -1, 0, or 1.
function compareSemver(a: Semver, b: Semver): number {
  for (let i = 0; i < 3; i++) {
    const c = compareNumber(a.core[i] ?? '', b.core[i] ?? '')

    if (c !== 0) {
      return c
    }
  }

  // A release sorts after any of its pre-releases.
  if (a.pre.length === 0 || b.pre.length === 0) {
    return Math.sign(b.pre.length - a.pre.length)
  }

  for (let i = 0; i < a.pre.length && i < b.pre.length; i++) {
    const c = compareIdent(a.pre[i] ?? '', b.pre[i] ?? '')

    if (c !== 0) {
      return c
    }
  }

  return Math.sign(a.pre.length - b.pre.length)
}

// sameVersion reports whether a and b name one version: alike as written, or alike by
// semantic versioning (v1.2.3 and 1.2.3).
export function sameVersion(a: string, b: string): boolean {
  const x = a.trim()
  const y = b.trim()

  if (x === y) {
    return x !== ''
  }

  const pa = parseSemver(x)
  const pb = parseSemver(y)

  return pa !== null && pb !== null && compareSemver(pa, pb) === 0
}

// highest is the highest of versions, each read: the first A to Z of those that spell it.
function highest(versions: readonly { raw: string; v: Semver }[]): string {
  let top: { raw: string; v: Semver } | null = null

  for (const next of versions) {
    const c = top === null ? 1 : compareSemver(next.v, top.v)

    if (top === null || c > 0 || (c === 0 && next.raw < top.raw)) {
      top = next
    }
  }

  return top?.raw ?? ''
}

// naturalCompare orders a and b as people read versions: each run of digits by its number
// (1.9 before 1.10), the rest by its text.
function naturalCompare(a: string, b: string): number {
  const runs = (s: string) => s.match(/\d+|\D+/g) ?? []
  const ra = runs(a)
  const rb = runs(b)

  for (let i = 0; i < ra.length && i < rb.length; i++) {
    const x = ra[i] ?? ''
    const y = rb[i] ?? ''
    const c = /^\d/.test(x) && /^\d/.test(y) ? compareNumber(x, y) : compareText(x, y)

    if (c !== 0) {
      return c
    }
  }

  // Alike as far as both go: the one with more left is the later.
  return Math.sign(ra.length - rb.length)
}

// Bump is what a bump moves a package to: to, the highest version, when each reads as a
// semantic version; else atLeast, the highest that reads, then each that doesn't; and
// noFix when no advisory has a fixed version.
export interface Bump {
  to: string
  atLeast: string[]
  noFix: boolean
}

// patchTo is the bump that clears every advisory whose first patched versions are patched
// ('' for one with none), as Go's patchTo works it out: the highest of them, as written,
// the first A to Z of two spellings of it (1.2.3 before v1.2.3), when each reads as a
// semantic version; else at least the highest of those that read, then each that doesn't
// once, in natural order (1.9 before 1.10), a leading v aside; and no fix when none has one.
export function patchTo(patched: readonly string[]): Bump {
  const parsed: { raw: string; v: Semver }[] = []
  const others: string[] = []

  for (const written of patched) {
    const raw = written.trim()
    const v = parseSemver(raw)

    if (v !== null) {
      parsed.push({ raw, v })
    } else if (raw !== '') {
      others.push(raw)
    }
  }

  if (parsed.length === 0 && others.length === 0) {
    return { to: '', atLeast: [], noFix: true }
  }

  if (others.length === 0) {
    return { to: highest(parsed), atLeast: [], noFix: false }
  }

  const bare = (v: string) => (v.startsWith('v') ? v.slice(1) : v)
  const sorted = [...others].sort((a, b) => naturalCompare(bare(a), bare(b)) || compareText(a, b))
  const once = sorted.filter((v, i) => i === 0 || bare(v) !== bare(sorted[i - 1] ?? ''))

  return { to: '', atLeast: [...(parsed.length > 0 ? [highest(parsed)] : []), ...once], noFix: false }
}

// majorVersion reports a path element that names a Go module's major version, as v2 does.
function majorVersion(elem: string): boolean {
  return /^v\d+$/.test(elem)
}

// provides reports whether the Go module provides the package: it is the module, or a
// package inside it, never one of another major version's module (example.com/mod/v2).
function provides(module: string, pkg: string): boolean {
  if (module === pkg) {
    return true
  }

  if (module === '' || !pkg.startsWith(`${module}/`)) {
    return false
  }

  return !majorVersion(pkg.slice(module.length + 1).split('/')[0] ?? '')
}

// samePackage reports whether a module and a package name one Go package, alike in case, as
// Go's samePackage does for Go's ecosystem, whose names compare as written: only a Go card's
// clones raise anything.
function samePackage(a: string, b: string): boolean {
  return a.toLowerCase() === b.toLowerCase()
}

// clonesNeed are the versions what rows' clones alone raise (a row's blast, or what its
// clone raises beside its alerts) need of a module that provides pkg's package, and the
// advisories they are raised by.
function clonesNeed(pkg: SecurityPackage, rows: readonly SecurityRow[]): { patched: string[]; raisedBy: string[] } {
  const patched: string[] = []
  const raisedBy: string[] = []

  for (const row of rows) {
    for (const b of [row.blast, row.raised]) {
      if (b === null) {
        continue
      }

      for (const q of b.requires) {
        if (provides(q.module, pkg.name) || samePackage(q.module, pkg.name)) {
          patched.push(q.patchedVersion)
        }
      }

      raisedBy.push(...b.advisories)
    }
  }

  return { patched, raisedBy }
}

// narrowPackage is pkg as rows alone show it: only the advisories of their alerts and of
// what their clones alone raise, each with its alerts on them, and the bump that clears
// those, from each advisory's first patched version and each version their go.mod files
// need; null for null.
export function narrowPackage(pkg: SecurityPackage | null, rows: readonly SecurityRow[]): SecurityPackage | null {
  if (pkg === null) {
    return null
  }

  const on = new Map<string, number>()

  for (const row of rows) {
    for (const a of row.alerts) {
      on.set(a.ghsa, (on.get(a.ghsa) ?? 0) + 1)
    }
  }

  const { patched, raisedBy } = clonesNeed(pkg, rows)

  for (const ghsa of raisedBy) {
    on.set(ghsa, on.get(ghsa) ?? 0)
  }

  const advisories = pkg.advisories.filter((a) => on.has(a.ghsa)).map((a) => ({ ...a, alerts: on.get(a.ghsa) ?? 0 }))
  const bump = patchTo([...patched, ...advisories.map((a) => a.patchedVersion)])

  return {
    ...pkg,
    ...bump,
    advisories,
    unpatched: advisories.filter((a) => a.patchedVersion.trim() === '').length,
  }
}

// The words and rules of the Security tab's Fix, one session each (Labs): the dialog select
// mode's bulk bar opens on the repositories ticked, which launches one session for each, of
// the fixes ticked there. Each repository's plan is the one its own Fix dialog reads
// (RepoFixPlan): Go decides every unit, its state, and what a batch may take; these only read
// them. Only the dialog loads it.

import type { SecurityFixPlan, SecurityFixUnit } from '../platform'
import { counted, formatCount } from './format'
import { placeOf, shortName, sizeMost, sizeWarnAbove } from './securityRepoFix'

// BulkPick is a repository the bulk bar hands the dialog: its card's key, its owner and
// name, whether its card says it is cloned, and the keys of its fix units ticked, in Go's
// order.
export interface BulkPick {
  card: string
  owner: string
  name: string
  cloned: boolean
  units: readonly string[]
}

// BulkRepo is one repository of the dialog as its plan reads now: its units ticked that a
// batch may still take, worst first as Go orders them, and how many of those ticked no
// longer can (a launch claimed them since, or they left Open).
export interface BulkRepo {
  repo: string
  pick: BulkPick
  units: SecurityFixUnit[]
  leftOut: number
}

// bulkRepoOf is pick as plan, its repository's, reads now.
export function bulkRepoOf(pick: BulkPick, plan: SecurityFixPlan): BulkRepo {
  const keys = new Set(pick.units)
  const units = plan.units.filter((u) => keys.has(u.key) && placeOf(u) === 'open')

  return { repo: `${pick.owner}/${pick.name}`, pick, units, leftOut: pick.units.length - units.length }
}

// launchingOf are the units a repository's session takes: every one ticked, or with worst,
// its 10 worst (Go's order is worst first), as a repository's own dialog takes them.
export function launchingOf(units: readonly SecurityFixUnit[], worst: boolean): SecurityFixUnit[] {
  return worst ? units.slice(0, sizeWarnAbove) : [...units]
}

// BulkSize is how a repository's session stands for its size: fine; large past 10 fixes,
// which sessions stall at; or over 50, more than one checklist holds, so it can't launch.
export type BulkSize = 'fine' | 'large' | 'over'

// sizeOf is how n fixes in one session stand.
export function sizeOf(n: number): BulkSize {
  if (n > sizeMost) {
    return 'over'
  }

  return n > sizeWarnAbove ? 'large' : 'fine'
}

// namesLine names a session's fixes as a repository's Fixes line does: "go-git/v5,
// x/crypto, lodash, +3".
export function namesLine(units: readonly SecurityFixUnit[]): string {
  const names = units.map(shortName)
  const more = names.length > 4 ? `, +${formatCount(names.length - 4)}` : ''

  return `${names.slice(0, 4).join(', ')}${more}`
}

// leftOutLine says how many fixes ticked on a repository no batch can take now, "2 ticked
// fixes left out: in a session or PR now"; '' for none.
export function leftOutLine(n: number): string {
  return n === 0 ? '' : `${counted(n, 'ticked fix', 'ticked fixes')} left out: in a session or PR now, or gone`
}

// sizeLine is a repository's line about its size, '' while it is fine: past 10, "Large
// sessions stall: 23 fixes in one."; past 50, "Over 50 fixes: one checklist holds 50 at
// most."
export function sizeLine(n: number): string {
  switch (sizeOf(n)) {
    case 'over':
      return `Over ${formatCount(sizeMost)} fixes: one checklist holds ${formatCount(sizeMost)} at most.`
    case 'large':
      return `Large sessions stall: ${counted(n, 'fix', 'fixes')} in one.`
    default:
      return ''
  }
}

// largeLine is the dialog's warning while some repository ticked would launch more than
// 10 fixes in its session: "example-api has 23 fixes." for one, "2 repositories have more
// than 10 fixes." for more; '' for none.
export function largeLine(repos: readonly BulkRepo[]): string {
  const large = repos.filter((r) => r.units.length > sizeWarnAbove)
  const only = large.length === 1 ? large[0] : undefined

  if (large.length === 0) {
    return ''
  }

  return only === undefined
    ? `${formatCount(large.length)} repositories have more than ${formatCount(sizeWarnAbove)} fixes.`
    : `${only.pick.name} has ${counted(only.units.length, 'fix', 'fixes')}.`
}

// bulkOpenLabel is the dialog's launch button, which names what it launches: "Open 2
// sessions in Claude · 26 fixes", "Open 1 session · 7 fixes" while the agents differ.
export function bulkOpenLabel(sessions: number, fixes: number, agentNames: readonly string[]): string {
  const only = agentNames.length === 1 ? agentNames[0] : undefined
  const where = only === undefined ? '' : ` in ${only}`

  return `Open ${counted(sessions, 'session', 'sessions')}${where} · ${counted(fixes, 'fix', 'fixes')}`
}

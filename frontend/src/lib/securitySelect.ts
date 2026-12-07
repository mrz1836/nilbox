// The Security tab's select mode (Labs), by repository: which of a repository's fix units a
// card's box ticks, how its box stands, the cards a shift-click ticks, and what the bulk bar
// counts. Go decides every unit, its state, and what a batch may take (UnitSummary.ticked and
// batchable); these only read them, and never reorder what Go ordered. Only the tab loads it.

import type { SecurityFixPlan, SecurityRepoCard, SecurityTarget, SecurityUnit } from '../platform'
import { counted } from './format'

// Selection is what the user ticked: the keys of the fix units ticked on each repository,
// by the key of its card (RepoCard.key). A repository with none ticked has no entry.
export type Selection = ReadonlyMap<string, ReadonlySet<string>>

// noUnits is a card's selection while none of its units is ticked: one object, so a card
// handed it keeps its props whatever else is ticked.
export const noUnits: ReadonlySet<string> = new Set()

// noSelection is a selection with nothing ticked.
export const noSelection: Selection = new Map()

// boxUnits are the units a card's box ticks: those a batch may take that are to do or that
// Dependabot couldn't (UnitSummary.ticked), as its ✦ Fix… and its Fix dialog tick them;
// never a leaked secret, one claimed by a batch, one something is under way about, or a
// bump with no fix released.
export function boxUnits(units: readonly SecurityUnit[]): SecurityUnit[] {
  return units.filter((u) => u.ticked)
}

// tickable reports a unit the user may tick on its own line: one a batch may take
// (UnitSummary.batchable), which a unit of clone rows that may already be fixed is too.
export function tickable(unit: SecurityUnit): boolean {
  return unit.batchable
}

// untickableWhy says why a unit's box is off, in its tooltip: a leaked secret, which is
// revoked first and fixed alone; a bump with no fix released; one a batch claims; or
// something already under way about it.
export function untickableWhy(unit: SecurityUnit): string {
  if (unit.kind === 'secret-scanning') {
    return 'A leaked secret is revoked first and fixed alone, never with others'
  }

  if (unit.noFix) {
    return 'No fix released yet'
  }

  return unit.claimedBy === '' ? 'Already under way' : `In batch ${unit.claimedBy}`
}

// CardBox is how a card's box stands: ticked once every unit it ticks is, partly while
// some unit is ticked but not every one, and off while it has nothing to tick.
export interface CardBox {
  checked: boolean
  mixed: boolean
  disabled: boolean
}

// cardBox is how the box of a card of units stands, with selected ticked.
export function cardBox(units: readonly SecurityUnit[], selected: ReadonlySet<string>): CardBox {
  const box = boxUnits(units)
  const some = units.some((u) => tickable(u) && selected.has(u.key))
  const checked = box.length > 0 && box.every((u) => selected.has(u.key))

  return { checked, mixed: some && !checked, disabled: box.length === 0 && !some }
}

// withUnits is selection with card's units keyed keys ticked (on) or unticked.
function withUnits(selection: Selection, card: string, keys: readonly string[], on: boolean): Selection {
  const was = selection.get(card) ?? noUnits
  const next = new Set(was)

  for (const key of keys) {
    if (on) {
      next.add(key)
    } else {
      next.delete(key)
    }
  }

  const out = new Map(selection)

  if (next.size === 0) {
    out.delete(card)
  } else {
    out.set(card, next)
  }

  return out
}

// withCard is selection with card's box ticked (on: every unit it ticks, besides any its
// lines ticked) or unticked (every unit of it).
export function withCard(
  selection: Selection,
  card: Pick<SecurityRepoCard, 'key'> & { units: readonly SecurityUnit[] },
  on: boolean,
): Selection {
  if (!on) {
    if (!selection.has(card.key)) {
      return selection
    }

    const out = new Map(selection)

    out.delete(card.key)

    return out
  }

  return withUnits(
    selection,
    card.key,
    boxUnits(card.units).map((u) => u.key),
    true,
  )
}

// withUnit is selection with one unit of the card keyed card ticked (on) or unticked.
export function withUnit(selection: Selection, card: string, unit: string, on: boolean): Selection {
  return withUnits(selection, card, [unit], on)
}

// rangeOf are the keys of order from the one keyed from to the one keyed to, both
// included, as the list draws them: a shift-click ticks every card between the last box
// clicked and this one. Only to, when from isn't drawn.
export function rangeOf(order: readonly string[], from: string, to: string): string[] {
  const a = order.indexOf(from)
  const b = order.indexOf(to)

  if (a < 0 || b < 0) {
    return [to]
  }

  return order.slice(Math.min(a, b), Math.max(a, b) + 1)
}

// Picked is a repository with units ticked, as the bulk bar and its actions take it: its
// card and the units ticked a batch may still take, in Go's order.
export interface Picked {
  card: SecurityRepoCard
  units: SecurityUnit[]
}

// pickedIn are the repositories of cards (the Open list's, unfiltered, in Go's order) with
// units ticked that a batch may still take: one a launch claimed since it was ticked, or
// that left Open, no longer counts.
export function pickedIn(cards: readonly SecurityRepoCard[], selection: Selection): Picked[] {
  if (selection.size === 0) {
    return []
  }

  const out: Picked[] = []

  for (const card of cards) {
    const selected = selection.get(card.key)

    if (selected === undefined) {
      continue
    }

    const units = card.units.filter((u) => tickable(u) && selected.has(u.key))

    if (units.length > 0) {
      out.push({ card, units })
    }
  }

  return out
}

// Picks counts what is ticked: the repositories, the fixes, and the alerts they clear.
export interface Picks {
  repos: number
  fixes: number
  alerts: number
}

// picksOf counts picked.
export function picksOf(picked: readonly Picked[]): Picks {
  let fixes = 0
  let alerts = 0

  for (const p of picked) {
    fixes += p.units.length
    alerts += p.units.reduce((n, u) => n + u.alertCount, 0)
  }

  return { repos: picked.length, fixes, alerts }
}

// picksWords say what is ticked, as the bulk bar says it: its strong part, "2 repositories
// · 26 fixes", and the alerts they clear, "117 alerts".
export function picksWords(picks: Picks): { strong: string; alerts: string } {
  return {
    strong: `${counted(picks.repos, 'repository', 'repositories')} · ${counted(picks.fixes, 'fix', 'fixes')}`,
    alerts: counted(picks.alerts, 'alert', 'alerts'),
  }
}

// picksName names what is ticked in a toast: "26 fixes on 2 repositories", or on the one,
// "3 fixes on acme-org/example-api".
export function picksName(picked: readonly Picked[]): string {
  const { repos, fixes } = picksOf(picked)
  const only = picked.length === 1 ? picked[0] : undefined
  const where =
    only === undefined ? counted(repos, 'repository', 'repositories') : `${only.card.owner}/${only.card.name}`

  return `${counted(fixes, 'fix', 'fixes')} on ${where}`
}

// alertTargetsOf are the alerts of the fixes picked, as a snooze's or a dismissal's targets,
// by each repository's plan (plans, in picked's order: RepoFixPlan lists each unit's alerts,
// where its card only counts them): every alert of each fix ticked, never a row the clones
// alone raise, which has no alert of its own to set aside.
export function alertTargetsOf(picked: readonly Picked[], plans: readonly SecurityFixPlan[]): SecurityTarget[] {
  const out: SecurityTarget[] = []

  picked.forEach((p, i) => {
    const keys = new Set(p.units.map((u) => u.key))

    for (const unit of plans[i]?.units ?? []) {
      if (keys.has(unit.key)) {
        out.push(...unit.alerts.map((a): SecurityTarget => ({ of: 'alert', key: a.key })))
      }
    }
  })

  return out
}

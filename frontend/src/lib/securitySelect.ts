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

// maxTargets is the most cards, alerts, and repositories one snooze, dismissal, or restore
// takes (secalerts.MaxTargets): Go refuses more.
export const maxTargets = 500

// wholeTicked reports a repository whose every fix the user may tick is ticked, which a
// snooze or a dismissal sets aside whole, as its own triage does.
export function wholeTicked(p: Picked): boolean {
  return p.units.length === p.card.units.filter(tickable).length
}

// TriageEntry is one part of a bulk snooze or dismissal: a whole repository (one repository
// target), or one fix of a repository partly ticked (its alerts, from the repository's
// plan); its repository's card and name, and the fixes it unticks once done.
export interface TriageEntry {
  card: string
  repo: string
  units: string[]
  targets: SecurityTarget[]
}

// triageEntries are what setting picked aside takes, in picked's order: a repository whose
// every fix is ticked whole (wholeTicked), and each fix ticked on any other by its alerts, as
// its plan lists them (plans, by its card's key; RepoFixPlan, where the card only counts
// them). A fix with no alert of its own, a row the clones alone raise, has nothing to set
// aside, and no entry.
export function triageEntries(picked: readonly Picked[], plans: ReadonlyMap<string, SecurityFixPlan>): TriageEntry[] {
  const out: TriageEntry[] = []

  for (const p of picked) {
    const repo = `${p.card.owner}/${p.card.name}`
    const units = p.units.map((u) => u.key)

    if (wholeTicked(p)) {
      out.push({ card: p.card.key, repo, units, targets: [{ of: 'repo', key: p.card.repoKey }] })

      continue
    }

    const keys = new Set(units)

    for (const unit of plans.get(p.card.key)?.units ?? []) {
      if (keys.has(unit.key) && unit.alerts.length > 0) {
        out.push({
          card: p.card.key,
          repo,
          units: [unit.key],
          targets: unit.alerts.map((a): SecurityTarget => ({ of: 'alert', key: a.key })),
        })
      }
    }
  }

  return out
}

// TriageBatch is one call of a bulk snooze or dismissal: at most maxTargets targets, and the
// entries whose targets it carries, by their index (an entry of more targets than a call
// takes spans calls).
export interface TriageBatch {
  targets: SecurityTarget[]
  entries: number[]
}

// triageBatches are entries' targets in calls of at most most each, in order, an entry kept
// in one call whenever it fits in one.
export function triageBatches(entries: readonly TriageEntry[], most = maxTargets): TriageBatch[] {
  const out: TriageBatch[] = []
  let batch: TriageBatch = { targets: [], entries: [] }

  const close = () => {
    if (batch.targets.length > 0) {
      out.push(batch)
      batch = { targets: [], entries: [] }
    }
  }

  entries.forEach((entry, i) => {
    // One that fits in a call starts a new one rather than span two; one too big for any
    // fills the call under way first.
    if (entry.targets.length <= most && batch.targets.length + entry.targets.length > most) {
      close()
    }

    let rest = entry.targets

    while (rest.length > 0) {
      if (batch.targets.length === most) {
        close()
      }

      const room = most - batch.targets.length

      batch.targets.push(...rest.slice(0, room))
      batch.entries.push(i)
      rest = rest.slice(room)
    }
  })

  close()

  return out
}

// doneEntries are the entries every call carrying them succeeded: the first ran of batches.
export function doneEntries(
  entries: readonly TriageEntry[],
  batches: readonly TriageBatch[],
  ran: number,
): TriageEntry[] {
  const failed = new Set(batches.slice(ran).flatMap((b) => b.entries))

  return entries.filter((_, i) => !failed.has(i))
}

// entriesName names what entries set aside in a toast, as picksName does: "26 fixes on 2
// repositories", "3 fixes on acme-org/example-api".
export function entriesName(entries: readonly TriageEntry[]): string {
  const repos = [...new Set(entries.map((e) => e.repo))]
  const fixes = entries.reduce((n, e) => n + e.units.length, 0)
  const where = repos.length === 1 ? (repos[0] ?? '') : counted(repos.length, 'repository', 'repositories')

  return `${counted(fixes, 'fix', 'fixes')} on ${where}`
}

// withoutUnits is selection with the units done names unticked, by their card's key, every
// other card's set kept as it was, and selection itself while nothing changes.
export function withoutUnits(selection: Selection, done: Iterable<readonly [string, readonly string[]]>): Selection {
  let out: Map<string, ReadonlySet<string>> | null = null

  for (const [card, units] of done) {
    const was = (out ?? selection).get(card)

    if (was === undefined || !units.some((u) => was.has(u))) {
      continue
    }

    const next = new Set(was)

    for (const unit of units) {
      next.delete(unit)
    }

    out ??= new Map(selection)

    if (next.size === 0) {
      out.delete(card)
    } else {
      out.set(card, next)
    }
  }

  return out ?? selection
}

// prunedSelection is selection as cards (the Open list's repositories, unfiltered) leave it:
// each tick whose fix the user may no longer tick dropped (a launch claimed it, something is
// under way about it, or it left Open), so nothing comes back ticked on its own. It is
// selection itself while nothing drops, and each card's set that drops nothing stays.
export function prunedSelection(selection: Selection, cards: readonly SecurityRepoCard[]): Selection {
  if (selection.size === 0) {
    return selection
  }

  const byKey = new Map(cards.map((c) => [c.key, c]))
  const dropped: [string, string[]][] = []

  for (const [key, units] of selection) {
    const open = new Set(
      byKey
        .get(key)
        ?.units.filter(tickable)
        .map((u) => u.key),
    )
    const gone = [...units].filter((u) => !open.has(u))

    if (gone.length > 0) {
      dropped.push([key, gone])
    }
  }

  return withoutUnits(selection, dropped)
}

// clickTicks is what a click on a card's box does: tick every fix it ticks while none of the
// card's is, else untick them all, so a partly ticked box goes to none, then to all.
export function clickTicks(box: CardBox): boolean {
  return !box.checked && !box.mixed
}

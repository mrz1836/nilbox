// Which kinds of item a routine acts on, and so which routines an item's menu offers. The
// first paint loads these for the inbox's menus, so the builder's own half
// (lib/routineBuilder), which is far more, loads with the Autopilot tab.

import type { AutopilotCatalog, AutopilotRoutine, AutopilotSpec, ItemKind } from '../platform'

// bothKinds are every kind of item, in the catalog's order.
const bothKinds: readonly ItemKind[] = ['pr', 'issue']

// watchKinds are the kinds of item a spec's watch holds: every kind with no source.
export function watchKinds(catalog: AutopilotCatalog, spec: AutopilotSpec): ItemKind[] {
  if (spec.watch.sources.length === 0) {
    return [...bothKinds]
  }

  const seen = new Set<ItemKind>()

  for (const src of spec.watch.sources) {
    if (src.search !== undefined && src.search !== null) {
      for (const k of src.search.kind === 'pr' || src.search.kind === 'issue' ? [src.search.kind] : bothKinds) {
        seen.add(k)
      }
    }

    for (const l of src.lists ?? []) {
      for (const k of catalog.lists.find((info) => info.id === l)?.kinds ?? []) {
        seen.add(k)
      }
    }
  }

  return bothKinds.filter((k) => seen.has(k))
}

// actsOn are the kinds of item a routine acts on: those its watch holds and its trigger
// fires for.
export function actsOn(catalog: AutopilotCatalog, spec: AutopilotSpec): ItemKind[] {
  const trigger = catalog.triggers.find((t) => t.event === spec.trigger.event)

  return watchKinds(catalog, spec).filter((k) => trigger === undefined || trigger.kinds.includes(k))
}

// askable are the routines an item's menu can ask about: the user's own that load and act
// on its kind, on or off, in the list's order.
export function askable(
  catalog: AutopilotCatalog,
  routines: readonly AutopilotRoutine[],
  kind: ItemKind,
): AutopilotRoutine[] {
  return routines.filter((r) => !r.otherAccount && r.broken === '' && actsOn(catalog, r.spec).includes(kind))
}

// runnable are the routines an item's menu can run on it now: those it can ask about that
// are on.
export function runnable(
  catalog: AutopilotCatalog,
  routines: readonly AutopilotRoutine[],
  kind: ItemKind,
): AutopilotRoutine[] {
  return askable(catalog, routines, kind).filter((r) => r.enabled)
}

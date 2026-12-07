import type {
  SecurityBatch,
  SecurityCard,
  SecurityRepoCard,
  SecurityRow,
  SecuritySection,
  SecurityView,
} from '../platform'
import { same } from './share'

// The Security tab's view arrives whole from Go each time it changed: every card a new
// object, changed or not. Sharing keeps the objects of the view before wherever the data
// is the same, as the inbox's snapshot does (share.ts), so a card that didn't change keeps
// its object, and the card, and each row of it, render nothing again: one card changed out
// of hundreds renders that card alone.

// rowId names a row of a card: its repository, which a card holds one row of.
function rowId(row: SecurityRow): string {
  return `${row.owner}/${row.name}`
}

// shownId names a card of a list as the tab shows it: by its key and its first row's
// repository, since the Repo and Org orders show a card once per repository, each narrowed
// to that repository's row.
function shownId(card: SecurityCard): string {
  const first = card.rows[0]

  return first === undefined ? card.key : `${card.key}@${rowId(first)}`
}

// shareAll returns next with each element known from before under its id in its place,
// shared by share, or was itself when every element is was's own, in was's order.
function shareAll<T>(
  was: readonly T[],
  next: readonly T[],
  known: ReadonlyMap<string, T>,
  id: (v: T) => string,
  share: (old: T, v: T) => T,
): T[] {
  const out = next.map((v) => {
    const old = known.get(id(v))

    return old === undefined ? v : share(old, v)
  })

  return out.length === was.length && out.every((v, i) => v === was[i]) ? (was as T[]) : out
}

// index maps each of values by its id.
function index<T>(values: readonly T[], id: (v: T) => string): Map<string, T> {
  return new Map(values.map((v) => [id(v), v]))
}

// shareCard returns next, or was when it holds the same data, or next with each row that
// holds the same data as was's on its repository taken from was.
function shareCard(was: SecurityCard, next: SecurityCard): SecurityCard {
  if (same(was, next)) {
    return was
  }

  const rows = shareAll(was.rows, next.rows, index(was.rows, rowId), rowId, (old, row) => (same(old, row) ? old : row))

  return rows === next.rows ? next : { ...next, rows }
}

// shareCards shares a list of cards with was's, each by id.
function shareCards(
  was: readonly SecurityCard[],
  next: readonly SecurityCard[],
  id: (card: SecurityCard) => string,
): SecurityCard[] {
  return shareAll(was, next, index(was, id), id, shareCard)
}

// sectionIds name a list's sections: each by its heading and repository, and how many
// before it share them, as the Level and Recent orders' unheaded sections do.
function sectionIds(sections: readonly SecuritySection[]): string[] {
  const seen = new Map<string, number>()

  return sections.map((s) => {
    const base = `${s.heading}\n${s.repo}`
    const n = seen.get(base) ?? 0

    seen.set(base, n + 1)

    return `${base}\n${String(n)}`
  })
}

// repoId names a repository's card of a list (its key), which a list holds one of.
function repoId(card: SecurityRepoCard): string {
  return card.key
}

// shareRepos shares a section's repositories' cards with was's, each by its key, one that
// holds the same data kept whole: its fixes are drawn by the card alone.
function shareRepos(was: readonly SecurityRepoCard[], next: readonly SecurityRepoCard[]): SecurityRepoCard[] {
  return shareAll(was, next, index(was, repoId), repoId, (old, card) => (same(old, card) ? old : card))
}

// batchId names a batch the view follows, by its repository and its task.
function batchId(batch: SecurityBatch): string {
  return `${batch.repoKey}\n${batch.task}`
}

// shareBatches shares the view's batches with was's, each by its repository and task, one
// that holds the same data kept whole: a repository's card is handed its own, so a batch that
// ticked renders its card alone.
function shareBatches(was: readonly SecurityBatch[], next: readonly SecurityBatch[]): SecurityBatch[] {
  return shareAll(was, next, index(was, batchId), batchId, (old, batch) => (same(old, batch) ? old : batch))
}

// shareSection returns section, or was when it holds the same data, its cards by fix shared
// with was's by shownId, and its repositories' cards by their keys.
function shareSection(was: SecuritySection, section: SecuritySection): SecuritySection {
  const cards = shareCards(was.cards, section.cards, shownId)
  const repos = shareRepos(was.repos, section.repos)

  return cards === was.cards &&
    repos === was.repos &&
    same({ ...was, cards: [], repos: [] }, { ...section, cards: [], repos: [] })
    ? was
    : { ...section, cards, repos }
}

// shareSections shares one list's sections with was's, each by sectionIds, or returns was
// itself when every section is was's own.
function shareSections(was: readonly SecuritySection[], next: readonly SecuritySection[]): SecuritySection[] {
  const wasIds = sectionIds(was)
  const nextIds = sectionIds(next)
  const known = new Map(was.map((s, i) => [wasIds[i] ?? '', s]))
  const out = next.map((section, i) => {
    const old = known.get(nextIds[i] ?? '')

    return old === undefined ? section : shareSection(old, section)
  })

  return out.length === was.length && out.every((s, i) => s === was[i]) ? (was as SecuritySection[]) : out
}

// shareView returns next with every part that holds the same data as in was taken from
// was: each unchanged card, each unchanged row of a changed card, each list and section
// whose cards are all unchanged, and each batch followed that didn't change; was itself
// when nothing changed at all. Each list's cards are matched by key, and each list as the
// tab shows it (shown) by its sections, apart, since a card the Repo and Org orders narrow
// to one repository is not the card its list holds whole.
export function shareView(was: SecurityView | null, next: SecurityView): SecurityView {
  if (was === null) {
    return next
  }

  const byKey = (card: SecurityCard) => card.key
  const shared: SecurityView = {
    ...next,
    open: shareCards(was.open, next.open, byKey),
    snoozed: shareCards(was.snoozed, next.snoozed, byKey),
    dismissed: shareCards(was.dismissed, next.dismissed, byKey),
    shown: {
      open: shareSections(was.shown.open, next.shown.open),
      snoozed: shareSections(was.shown.snoozed, next.shown.snoozed),
      dismissed: shareSections(was.shown.dismissed, next.shown.dismissed),
    },
    batches: shareBatches(was.batches, next.batches),
  }

  const unchanged =
    shared.open === was.open &&
    shared.snoozed === was.snoozed &&
    shared.dismissed === was.dismissed &&
    shared.shown.open === was.shown.open &&
    shared.shown.snoozed === was.shown.snoozed &&
    shared.shown.dismissed === was.shown.dismissed &&
    same(
      { ...was, open: [], snoozed: [], dismissed: [], shown: null },
      { ...shared, open: [], snoozed: [], dismissed: [], shown: null },
    )

  if (unchanged) {
    return was
  }

  const shown =
    shared.shown.open === was.shown.open &&
    shared.shown.snoozed === was.shown.snoozed &&
    shared.shown.dismissed === was.shown.dismissed
      ? was.shown
      : shared.shown

  return { ...shared, shown }
}

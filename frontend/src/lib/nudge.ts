// When a card offers to nudge the author of a pull request the user asked for changes on,
// and what it says of the wait: pure functions of the item and the time, which the caller
// reads (useNowAs), so a tick renders a card only when what it says changes. A nudge is a
// comment on the pull request's conversation (the inbox's Nudge), which the card's primary
// offers once the author has been quiet for Settings → Reviewing's Offer a nudge after.

import type { InboxItem, InboxSnapshot, NudgeVia } from '../platform'
import { formatAge, formatAgo } from './time'

// hourMs is an hour in milliseconds.
const hourMs = 60 * 60 * 1000

// awaitsAuthor reports a pull request someone else opened whose author the user asked for
// changes, that hasn't been pushed to since nor asks for the user's review again: nothing
// is the user's to do until its author answers (nextStep's awaiting_author).
export function awaitsAuthor(item: InboxItem): boolean {
  const d = item.details

  return (
    item.kind === 'pr' &&
    !item.authored &&
    item.reviewRequest === 'none' &&
    d !== null &&
    d.viewerVerdict === 'changes' &&
    !d.pushedSinceReview
  )
}

// nudgeable reports a pull request waiting on its author that a nudge can ask: one a person
// opened, since a bot reads no comment.
export function nudgeable(item: InboxItem): boolean {
  return awaitsAuthor(item) && !item.authorIsBot
}

// quietSince is when the pull request last moved, as RFC 3339: the later of its last
// activity and the user's last nudge, so a nudge just posted starts the wait again.
export function quietSince(item: InboxItem): string {
  if (item.nudgedAt === '') {
    return item.updatedAt
  }

  return Date.parse(item.nudgedAt) > Date.parse(item.updatedAt) ? item.nudgedAt : item.updatedAt
}

// nudgeDue reports a nudgeable pull request quiet for at least afterHours at now; never
// while afterHours is 0 (Off).
export function nudgeDue(item: InboxItem, now: Date, afterHours: number): boolean {
  if (afterHours <= 0 || !nudgeable(item)) {
    return false
  }

  const since = Date.parse(quietSince(item))

  return !Number.isNaN(since) && now.getTime() - since >= afterHours * hourMs
}

// viaWords say where a nudge went, after "you nudged them": "" for a comment on GitHub,
// which a nudge has always been, " on Slack", or " by email".
export function viaWords(via: NudgeVia): string {
  switch (via) {
    case 'slack':
      return ' on Slack'
    case 'email':
      return ' by email'
    default:
      return ''
  }
}

// quietWords say how long a pull request has waited on its author, at now: since the
// user's nudge, "you nudged them 5h ago" ("on Slack" or "by email" when it went there),
// or else since it last moved, "quiet for 2d".
export function quietWords(item: InboxItem, now: Date): string {
  return item.nudgedAt === ''
    ? `quiet for ${formatAge(now, item.updatedAt)}`
    : `you nudged them${viaWords(item.nudgedVia)} ${formatAgo(now, item.nudgedAt)}`
}

// nudgeWords are what a card's story says of the wait, at now, for a pull request waiting
// on its author: that the user nudged them, once they did, or how long it has been quiet,
// once a nudge is due with afterHours; '' otherwise, when the story says only that the
// user requested changes.
export function nudgeWords(item: InboxItem, now: Date, afterHours: number): string {
  if (!awaitsAuthor(item)) {
    return ''
  }

  return item.nudgedAt !== '' || nudgeDue(item, now, afterHours) ? quietWords(item, now) : ''
}

// waitingItems are the pull requests in the inbox waiting on their authors that a nudge can
// ask, snoozed ones too, by repository and number: everything but what the user dismissed or
// a muted rule set apart, which needs no one.
export function waitingItems(snapshot: InboxSnapshot | null): InboxItem[] {
  if (snapshot === null) {
    return []
  }

  return [...snapshot.reviewRequested.items, ...snapshot.yours.items]
    .filter((item) => nudgeable(item) && item.dismissedAt === '' && item.repoRule !== 'muted')
    .sort((a, b) => a.repo.localeCompare(b.repo) || a.number - b.number)
}

// sameLogin reports two GitHub logins naming one person, as GitHub compares them.
export function sameLogin(a: string, b: string): boolean {
  return a.toLowerCase() === b.toLowerCase()
}

// waitingOn are author's pull requests waitingItems lists.
export function waitingOn(snapshot: InboxSnapshot | null, author: string): InboxItem[] {
  return waitingItems(snapshot).filter((item) => sameLogin(item.author, author))
}

// LastNudge is the latest nudge among some pull requests: when, as RFC 3339, and where it
// went; '' and '' with none.
export interface LastNudge {
  at: string
  via: NudgeVia
}

// lastNudge is the latest nudge among items.
export function lastNudge(items: readonly InboxItem[]): LastNudge {
  let last: LastNudge = { at: '', via: '' }

  for (const item of items) {
    if (item.nudgedAt !== '' && (last.at === '' || Date.parse(item.nudgedAt) > Date.parse(last.at))) {
      last = { at: item.nudgedAt, via: item.nudgedVia }
    }
  }

  return last
}

// WaitingAuthor is one person with pull requests waiting on them: their login, as their
// latest pull request spells it, the pull requests, and the latest nudge among them.
export interface WaitingAuthor {
  author: string
  items: InboxItem[]
  last: LastNudge
}

// waitingAuthors groups waitingItems by author: those with the most first, then by login.
export function waitingAuthors(snapshot: InboxSnapshot | null): WaitingAuthor[] {
  const byLogin = new Map<string, InboxItem[]>()

  for (const item of waitingItems(snapshot)) {
    const key = item.author.toLowerCase()

    byLogin.set(key, [...(byLogin.get(key) ?? []), item])
  }

  return [...byLogin.values()]
    .map((items) => ({ author: newest(items).author, items, last: lastNudge(items) }))
    .sort((a, b) => b.items.length - a.items.length || a.author.localeCompare(b.author))
}

// newest is the item among items, never empty, with the latest activity.
function newest(items: readonly InboxItem[]): InboxItem {
  return items.reduce((a, b) => (Date.parse(b.updatedAt) > Date.parse(a.updatedAt) ? b : a))
}

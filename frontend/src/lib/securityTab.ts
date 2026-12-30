// What the window needs of the Security tab (Labs) before the tab opens: its lists, what its
// filter understands, the tab's badge, and finding the card a banner or another page asks for.
// The first paint loads these, so the tab's own words (lib/security), which are far more, load
// with the tab.

import { createContext } from 'react'

import type { SecurityCard, SecurityView } from '../platform'
import { counted, formatCount } from './format'
import type { QuerySpec } from './query'

// SecurityTab is one of the tab's lists.
export type SecurityTab = 'open' | 'snoozed' | 'dismissed'

// securitySpec is what the tab's filter understands (lib/securityFilter, which loads apart
// from the first paint): the kind of alert, its severity, its dependency's scope, the
// repository, the package (or the rule), the row's state, and is: secret, todo, or dev. A
// card can be several of is:'s at once, so repeats must all match.
export const securitySpec: QuerySpec = {
  keys: ['kind', 'severity', 'scope', 'repo', 'package', 'state', 'is'],
  multi: ['is'],
}

// SecurityFilterText is the tab's filter as typed, which App provides: the posture strip reads
// which of its tiles and switches are on from it, so a click shows at once, while the list
// and the counts follow the page's deferred query. null where nothing provides it, as in a
// test of the tab alone, which then reads the query the tab draws with.
export const SecurityFilterText = createContext<string | null>(null)

// securityTabs are the lists, in the order the tab offers them, each with its label.
export const securityTabs: readonly { id: SecurityTab; label: string }[] = [
  { id: 'open', label: 'Open' },
  { id: 'snoozed', label: 'Snoozed' },
  { id: 'dismissed', label: 'Dismissed' },
]

// SecurityPackage is a Dependabot card's package: its bump and its advisories.
export type SecurityPackage = NonNullable<SecurityCard['package']>

// SecurityAdvisory is one advisory of a package card.
export type SecurityAdvisory = SecurityPackage['advisories'][number]

// advisoryOf is the advisory ghsa of card's package, undefined for none.
export function advisoryOf(card: SecurityCard, ghsa: string): SecurityAdvisory | undefined {
  return card.package?.advisories.find((a) => a.ghsa === ghsa)
}

// CardAt is where a card is: its list, and its key.
export interface CardAt {
  tab: SecurityTab
  key: string
}

// advisoryKey is the prefix of a Dependabot card's key from before a card was a package
// (dependabot:GHSA-...), as a banner recorded then still names one.
const advisoryKey = 'dependabot:GHSA-'

// findCard finds the card with key in view, the list first names first (a repository's fix's
// Also in looks in its own list), else the open list first, a card by fix or a repository's
// (repo:...); for a Dependabot card's key from before a card was a package, one advisory's
// (dependabot:GHSA-...), the card of the package that holds that advisory now, so a banner
// delivered then still opens it.
export function findCard(view: SecurityView, key: string, first?: SecurityTab): CardAt | null {
  const tabs = [...securityTabs].sort((a, b) => Number(b.id === first) - Number(a.id === first))

  for (const { id } of tabs) {
    if (view[id].some((c) => c.key === key) || view.shown[id].some((s) => s.repos.some((r) => r.key === key))) {
      return { tab: id, key }
    }
  }

  if (!key.startsWith(advisoryKey)) {
    return null
  }

  const ghsa = key.slice('dependabot:'.length)

  for (const { id } of tabs) {
    const card = view[id].find((c) => advisoryOf(c, ghsa) !== undefined)

    if (card !== undefined) {
      return { tab: id, key: card.key }
    }
  }

  return null
}

// findCardByURL finds the card a page on GitHub belongs to, as a banner names one: an
// alert's page, or one of its package's advisories'; the open list first.
export function findCardByURL(view: SecurityView, url: string): CardAt | null {
  if (url === '') {
    return null
  }

  for (const { id } of securityTabs) {
    const card = view[id].find(
      (c) =>
        (c.package?.advisories.some((a) => a.url === url) ?? false) ||
        c.rows.some((r) => r.alerts.some((a) => a.url === url)),
    )

    if (card !== undefined) {
      return { tab: id, key: card.key }
    }
  }

  return null
}

// badgeTitle explains the tab's badge, which counts repositories, not alerts: the Open
// list's repository cards, "1 repository with open alerts", then how many of them ask
// something of the user (the view's asking), which mark the badge.
export function badgeTitle(badge: number, asking: number): string {
  if (badge === 0) {
    return 'Nothing open'
  }

  const open = `${counted(badge, 'repository', 'repositories')} with open alerts`

  return asking > 0 ? `${open} · ${formatCount(asking)} ${asking === 1 ? 'needs' : 'need'} you` : open
}

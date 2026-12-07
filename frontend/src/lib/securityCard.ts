// The words of a Security card's own lines (Labs): its title's bump, its byline, its 🛡 chip,
// and a package's advisories, apart from lib/security.ts, which the first paint loads for
// the tab's badge, the filter, and a card asked for elsewhere, so the tab's cards alone,
// which load with the tab, carry them. Go decides everything here; these only word it.

import type { SecurityCard, SecurityRowState } from '../platform'
import { counted, formatCount, joinList } from './format'
import { alertWhere, severityLabels, statesLine, type SecurityAdvisory, type SecurityPackage } from './security'

// ecosystemNames are what people call the ecosystems GitHub's advisories name, by GitHub's
// word for each.
const ecosystemNames: Readonly<Record<string, string>> = {
  ACTIONS: 'Actions',
  COMPOSER: 'Composer',
  ERLANG: 'Hex',
  GO: 'Go',
  MAVEN: 'Maven',
  NPM: 'npm',
  NUGET: 'NuGet',
  PIP: 'pip',
  PUB: 'pub',
  RUBYGEMS: 'RubyGems',
  RUST: 'Rust',
  SWIFT: 'Swift',
}

// ecosystemName is an ecosystem as people call it ("npm", "Go"), GitHub's own word for one
// this build doesn't know, and '' for none.
export function ecosystemName(ecosystem: string): string {
  return ecosystemNames[ecosystem.toUpperCase()] ?? ecosystem
}

// bumpWords say what a package card's bump moves the package to, after its name: "→ 4.17.21",
// "→ at least 1.2.0 and 1.0.post1" where the versions don't compare, or "no fixed version
// yet".
export function bumpWords(pkg: SecurityPackage): string {
  if (pkg.noFix) {
    return 'no fixed version yet'
  }

  return pkg.to !== '' ? `→ ${pkg.to}` : `→ at least ${joinList(pkg.atLeast)}`
}

// advisoryLine is one advisory as a package card's detail lists it, after its ID and its
// severity: its one line, and the version that fixes it.
export function advisoryLine(advisory: SecurityAdvisory): string {
  const fixed = advisory.patchedVersion === '' ? 'no fixed version yet' : `fixed in ${advisory.patchedVersion}`

  return [advisory.summary, fixed].filter((p) => p !== '').join(' · ')
}

// cardLine is a card's one line, which never says again what its title and its chips say
// (the package and its bump, the kind, the severity, development only, the rule ID, a rule's
// tool): for a package its ecosystem, how many advisories it holds and how many of those no
// version fixes yet, and how many alerts ("npm · 6 advisories · 1 with no fix yet · 24
// alerts"); for a rule, on a card of one repository, the file and line it is at; and for a
// secret where it is; then, on a card of more than one repository, each state counted ("4
// repositories: 3 fixing, 1 to do"). A card of one repository never names it: its row does.
export function cardLine(card: SecurityCard, except?: SecurityRowState): string {
  const states = statesLine(card, except)
  const repos = counted(card.repos, 'repository', 'repositories')
  const counts = card.rows.length > 1 ? (states === '' ? repos : `${repos}: ${states}`) : ''

  return [...cardWhat(card), counts].filter((p) => p !== '').join(' · ')
}

// ShieldWords are what a card's 🛡 chip says, the inbox chip's words for its kind and its
// severity: what it is, its accessible name, its tooltip, and the page a click opens.
export interface ShieldWords {
  words: string
  label: string
  title: string
  url: string
}

// shieldWords are a card's 🛡 chip, as a related pull request's chip says its card
// (card/SecurityChip's chipWords), with its severity always: "GHSA-2c6m-9xrv-q8fj · high"
// for a package of one advisory, whose click opens the advisory's page, and "3 advisories ·
// critical" for one of more, each listed in its tooltip, whose click opens the worst's;
// "CodeQL go/clear-text-logging · medium" for a rule, its first alert's page, where GitHub
// shows the rule's help; and "Leaked secret · critical", the alert's page.
export function shieldWords(card: SecurityCard): ShieldWords {
  const first = card.rows[0]?.alerts[0]
  const severity = severityLabels[card.severity].toLowerCase()
  const alertURL = first?.url ?? ''

  switch (card.kind) {
    case 'dependabot': {
      const advisories = card.package?.advisories ?? []
      const worst = advisories[0]
      const url = worst?.url || alertURL

      if (advisories.length > 1) {
        const lines = advisories.map((a) => `${a.ghsa} · ${severityLabels[a.severity].toLowerCase()}: ${a.summary}`)
        const many = counted(advisories.length, 'advisory', 'advisories')

        return {
          words: `${many} · ${severity}`,
          label: `Dependabot alerts of ${many}, ${severity}`,
          title: [...lines, 'Click to open the worst advisory on GitHub'].join('\n'),
          url,
        }
      }

      const ghsa = worst?.ghsa || first?.ghsa || card.group

      return {
        words: `${ghsa} · ${severity}`,
        label: `Dependabot alert ${ghsa}, ${severity}`,
        title: `${worst?.summary || card.title}\nClick to open the advisory on GitHub`,
        url,
      }
    }
    case 'code-scanning': {
      const rule = card.rule === null ? card.group : [card.rule.tool, card.rule.id].filter((p) => p !== '').join(' ')

      return {
        words: `${rule} · ${severity}`,
        label: `Code scanning alert ${rule}, ${severity}`,
        title: `${card.rule?.name || card.title}\nClick to open the alert, with the rule’s help, on GitHub`,
        url: alertURL,
      }
    }
    case 'secret-scanning':
      return {
        words: `Leaked secret · ${severity}`,
        label: `Secret scanning alert, ${severity}`,
        title: `${card.title}\nClick to open the alert on GitHub`,
        url: alertURL,
      }
  }
}

// cardWhat is what fixes a card, in a few words each, as its line says it: its group when
// its kind's part is missing.
function cardWhat(card: SecurityCard): string[] {
  const first = card.rows[0]?.alerts[0]

  switch (card.kind) {
    case 'dependabot': {
      if (card.package === null) {
        return [card.group]
      }

      // Those no version fixes yet, which its bump never clears, unless none has a fix,
      // which its title says.
      const { unpatched, noFix } = card.package

      return [
        ecosystemName(card.package.ecosystem),
        counted(card.package.advisories.length, 'advisory', 'advisories'),
        unpatched > 0 && !noFix ? `${formatCount(unpatched)} with no fix yet` : '',
        counted(card.alerts, 'alert', 'alerts'),
      ]
    }
    case 'code-scanning':
      // Its chip says the tool and the rule: a card of one repository says where the
      // alert is instead, and one of many counts them (cardLine).
      return card.rows.length === 1 && first !== undefined ? [alertWhere(first)] : []
    case 'secret-scanning':
      return [first === undefined ? '' : alertWhere(first)]
  }
}

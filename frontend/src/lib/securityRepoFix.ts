// A repository's Fix dialog's words and rules (Labs): which of its fix units each scope
// ticks, the size a session takes and the passes it splits into, what each of the dialog's
// one-line sections says while closed, the batch prompts it offers, and the alerts a launch
// names. Go decides every unit, its state, and what a batch may take (RepoFixPlan); these
// only read them. Only the dialog loads it.

import type {
  Prompt,
  PromptAlertKind,
  SecurityFixScopes,
  SecurityFixUnit,
  SecurityRowState,
  SecurityUnit,
} from '../platform'
import { coversAlert } from './alertPrompts'
import { counted, formatCount } from './format'
import { groupHeading, unitStateLabel, type RepoFixScope } from './securityRepo'

// sizeWarnAbove is how many fixes one session takes before the dialog warns that large
// sessions stall (secalerts.BatchWarnAbove), and the size of a pass.
export const sizeWarnAbove = 10

// sizeMost is the most fixes one session takes, the most its checklist holds
// (secalerts.BatchMost).
export const sizeMost = 50

// DialogScope is the scope button pressed: one of the three that tick a scope's fixes,
// Custom, the user's own ticks, or the preset the dialog opened on (FixPreset).
export type DialogScope = 'critical-high' | 'runtime' | 'all' | 'custom' | 'preset'

// FixPreset is a scope the dialog opens on beside its own, which takes Custom's place among
// the scope buttons: the next pass the repository offers ("Next pass"), or, under the
// list's filter, the fixes its card showed ("In view"), by their keys, so the dialog sends
// what the card counted.
export interface FixPreset {
  label: string
  keys: readonly string[]
}

// scopeButtons are the scope buttons that tick a scope's fixes, in the dialog's order, each
// with the count Go keeps for it (FixScopes). Custom follows them.
export const scopeButtons: readonly {
  scope: Exclude<DialogScope, 'custom'>
  label: string
  field: keyof SecurityFixScopes
}[] = [
  { scope: 'critical-high', label: 'Critical & high', field: 'criticalHigh' },
  { scope: 'runtime', label: 'Runtime', field: 'runtime' },
  { scope: 'all', label: 'Everything', field: 'all' },
]

// TickScope is what a scope ticks: the dialog's buttons' and the card's ▾'s.
type TickScope = Exclude<DialogScope, 'custom'> | 'dependabot' | 'code-scanning'

// inScope reports a unit scope takes: those whose worst is critical or high, those not only
// on development dependencies, one kind's, or every one, as Go counts them (scopesOf).
function inScope(u: SecurityFixUnit, scope: TickScope): boolean {
  switch (scope) {
    case 'critical-high':
      return u.severity === 'critical' || u.severity === 'high'
    case 'runtime':
      return u.scope !== 'development'
    case 'dependabot':
    case 'code-scanning':
      return u.kind === scope
    default:
      return true
  }
}

// scopeKeys are the keys of the units scope ticks: those the dialog ticks to start
// (Unit.ticked: a batch may take them, to do or Dependabot couldn't) that scope takes.
export function scopeKeys(units: readonly SecurityFixUnit[], scope: TickScope): string[] {
  return units.filter((u) => u.ticked && inScope(u, scope)).map((u) => u.key)
}

// Opening is how the dialog opens for the scope a card's ✦ Fix… or its ▾ chose: the scope
// button pressed, the scope whose fixes it ticks (the preset's, or none for Choose…), and
// whether Fixes opens.
export interface Opening {
  pressed: DialogScope
  ticks: TickScope | 'preset' | null
  fixes: boolean
}

// openingOf is how the dialog opens for scope: ✦ Fix… on Everything, Critical & high on its
// button, Dependabot only and Code scanning only on Custom with that kind's fixes ticked,
// and Choose… on Custom with nothing ticked and Fixes open, for the user to tick their own;
// with a preset (the next pass, or the fixes in view under the list's filter), on it, its
// fixes ticked, but for Choose….
export function openingOf(scope: RepoFixScope, preset: boolean): Opening {
  if (scope === 'choose') {
    return { pressed: 'custom', ticks: null, fixes: true }
  }

  if (preset || scope === 'next') {
    return { pressed: 'preset', ticks: 'preset', fixes: false }
  }

  switch (scope) {
    case 'critical-high':
      return { pressed: 'critical-high', ticks: 'critical-high', fixes: false }
    case 'dependabot':
    case 'code-scanning':
      return { pressed: 'custom', ticks: scope, fixes: false }
    default:
      return { pressed: 'all', ticks: 'all', fixes: false }
  }
}

// toDo reports a state nothing is happening about yet, which a batch may take (Go's toDo).
export function toDo(state: SecurityRowState): boolean {
  return state === 'todo' || state === 'dependabot-failed' || state === 'maybe-fixed'
}

// UnitPlace is how the dialog lists a unit: one it may tick (open), a leaked secret, fixed
// alone (secret), one something already handles, left out (handled: in a batch, a session,
// or a pull request), or a bump with no fix released (unreleased).
export type UnitPlace = 'open' | 'secret' | 'handled' | 'unreleased'

// placeOf is how the dialog lists u.
export function placeOf(u: SecurityFixUnit): UnitPlace {
  if (u.kind === 'secret-scanning') {
    return 'secret'
  }

  if (u.claimedBy !== '' || u.doneIn !== '' || !toDo(u.state)) {
    return 'handled'
  }

  return u.batchable ? 'open' : 'unreleased'
}

// summaryOf is u as a repository's card sums it up (UnitSummary), so its line is worded as
// the card's is.
export function summaryOf(u: SecurityFixUnit): SecurityUnit {
  return {
    ...u,
    group: groupOf(u),
    card: '',
    alsoIn: 0,
    fileCount: u.files.length,
    ids: [],
    alertCount: u.alerts.length,
    cloneCount: u.clones.length,
    stillWaiting: false,
    pulls: [],
  }
}

// leftOutWords say why a unit something handles is left out: the batch that claims it, or
// its state ("PR #88 open, left out").
export function leftOutWords(u: SecurityFixUnit): string {
  if (u.claimedBy !== '') {
    return `In batch ${u.claimedBy}, left out`
  }

  return u.doneIn !== '' ? `Done in batch ${u.doneIn}, left out` : `${unitStateLabel(summaryOf(u))}, left out`
}

// groupOf is the group a unit is listed under, as Go groups a repository's card's
// (unitGroup): Dependabot's by ecosystem and manifest, code scanning's by tool, and the
// leaked secrets together.
function groupOf(u: SecurityFixUnit): string {
  switch (u.kind) {
    case 'dependabot':
      return `dependabot:${u.ecosystem.toLowerCase()}:${u.manifest}`
    case 'code-scanning':
      return `code-scanning:${u.tool}`
    case 'secret-scanning':
      return 'secret-scanning'
  }
}

// kindRank is where a kind's groups come: Dependabot's, then code scanning's, then the
// leaked secrets.
const kindRank: Readonly<Record<SecurityFixUnit['kind'], number>> = {
  dependabot: 0,
  'code-scanning': 1,
  'secret-scanning': 2,
}

// FixGroup is a run of the dialog's units under one heading.
export interface FixGroup {
  key: string
  heading: string
  units: SecurityFixUnit[]
}

// fixGroups are units, a plan's, worst first, in their groups as a repository's card lists
// them (groupedOrder): each kind's groups where their worst unit comes, Dependabot's first,
// the leaked secrets last, the units of each worst first.
export function fixGroups(units: readonly SecurityFixUnit[]): FixGroup[] {
  const out: FixGroup[] = []

  for (const u of units) {
    const key = groupOf(u)
    const group = out.find((g) => g.key === key)

    if (group === undefined) {
      out.push({ key, heading: '', units: [u] })
    } else {
      group.units.push(u)
    }
  }

  return out
    .map((g, at) => ({ g, at }))
    .sort(
      (a, b) =>
        kindRank[a.g.units[0]?.kind ?? 'dependabot'] - kindRank[b.g.units[0]?.kind ?? 'dependabot'] || a.at - b.at,
    )
    .map(({ g }) => ({ ...g, heading: groupHeading({ key: g.key, units: g.units.map(summaryOf) }) }))
}

// alertsOf is how many alerts units clear.
export function alertsOf(units: readonly SecurityFixUnit[]): number {
  return units.reduce((n, u) => n + u.alerts.length, 0)
}

// passesOf is how many passes of sizeWarnAbove fixes n splits into.
export function passesOf(n: number): number {
  return Math.ceil(n / sizeWarnAbove)
}

// shortName is a unit's name as the Fixes line says it: a module path without its host,
// and without its owner when it has a path below that (github.com/go-git/go-git/v5 →
// go-git/v5; golang.org/x/crypto → x/crypto), a rule by its ID, a secret by its type.
export function shortName(u: SecurityFixUnit): string {
  switch (u.kind) {
    case 'code-scanning':
      return u.rule || u.label
    case 'secret-scanning':
      return u.secretTypeName || u.label
    default: {
      const parts = (u.package || u.label)
        .replace(/^(github\.com|golang\.org|google\.golang\.org|gopkg\.in)\//, '')
        .split('/')

      return (parts.length > 2 ? parts.slice(1) : parts).join('/')
    }
  }
}

// SectionLine is a closed section's one line, its strong part and the rest: "7 fixes · 49
// alerts", then " · 7 left out (in a session or PR) · go-git/v5, x/crypto, +3".
export interface SectionLine {
  strong: string
  rest: string
}

// fixesLine says what the Fixes section holds: the fixes ticked and the alerts they clear,
// how many are left out as something already handles them, and the first four ticked by
// name; or, with none ticked, that it opens to choose.
export function fixesLine(ticked: readonly SecurityFixUnit[], handled: number): SectionLine {
  const left = handled > 0 ? ` · ${formatCount(handled)} left out (in a session or PR)` : ''

  if (ticked.length === 0) {
    return { strong: 'Nothing ticked', rest: `${left} · open to choose` }
  }

  const names = ticked.map(shortName)
  const more = names.length > 4 ? `, +${formatCount(names.length - 4)}` : ''

  return {
    strong: `${counted(ticked.length, 'fix', 'fixes')} · ${counted(alertsOf(ticked), 'alert', 'alerts')}`,
    rest: `${left} · ${names.slice(0, 4).join(', ')}${more}`,
  }
}

// PreviewStands is where the preview stands, as its closed line says it: the filled
// prompt's lines, planning, a repository to clone first, nothing ticked, or why Go
// couldn't plan it, in its words.
export type PreviewStands = number | 'planning' | 'not-cloned' | 'none' | { failed: string }

// previewLine says what the Preview section holds: the filled prompt's lines and the one
// pull request, for alerts alerts: "15 lines · one pull request for 49 alerts"; before it is
// planned, why (planning, or a repository to clone first); and, when Go couldn't plan it,
// its reason, never a pending state.
export function previewLine(lines: PreviewStands, alerts: number): SectionLine {
  const pull = `one pull request for ${counted(alerts, 'alert', 'alerts')}`

  if (typeof lines === 'object') {
    return { strong: 'Can’t plan it', rest: ` · ${lines.failed}` }
  }

  switch (lines) {
    case 'none':
      return { strong: 'Nothing to preview', rest: ' · tick a fix' }
    case 'planning':
      return { strong: 'Planning…', rest: ` · ${pull}` }
    case 'not-cloned':
      return { strong: 'Planned once cloned', rest: ` · ${pull}` }
    default:
      return { strong: counted(lines, 'line', 'lines'), rest: ` · ${pull}` }
  }
}

// SizeGuard is the Size row's warning, none while the fixes ticked fit one session: over
// sizeMost (red, the launch off), split into passes (amber, the first pass's), or over
// sizeWarnAbove (amber, with Take the 10 worst and Split).
export type SizeGuard =
  | { kind: 'none' }
  | { kind: 'over'; n: number }
  | { kind: 'pass'; passes: number; alerts: number }
  | { kind: 'large'; n: number; passes: number }

// sizeGuard is the warning for n fixes ticked, split into passes or not, the first pass
// clearing passAlerts alerts.
export function sizeGuard(n: number, split: boolean, passAlerts: number): SizeGuard {
  if (n > sizeMost) {
    return { kind: 'over', n }
  }

  if (n > sizeWarnAbove) {
    return split ? { kind: 'pass', passes: passesOf(n), alerts: passAlerts } : { kind: 'large', n, passes: passesOf(n) }
  }

  return { kind: 'none' }
}

// repoOpenLabel is the dialog's launch button, which always names what it launches: "Open in
// Claude · 7 fixes", "Open pass 1 in Claude · 10 fixes", "Clone and open in Claude · 9
// fixes"; with no agent known yet, "Open · 7 fixes".
export function repoOpenLabel(n: number, agent: string, cloned: boolean, split: boolean): string {
  const verb = `${cloned ? 'Open' : 'Clone and open'}${split ? ' pass 1' : ''}`

  return `${verb}${agent === '' ? '' : ` in ${agent}`} · ${counted(n, 'fix', 'fixes')}`
}

// batchKinds are the kinds of alert a batch may take: never a leaked secret.
const batchKinds: readonly PromptAlertKind[] = ['dependabot', 'code-scanning']

// batchPrompts are the prompts the dialog offers: batch prompts (Prompt.batch, one that
// fixes many alerts at once) for alerts of a kind a batch may take, those that cover every
// kind of units first, then the library's order.
export function batchPrompts(library: readonly Prompt[], units: readonly SecurityFixUnit[]): Prompt[] {
  const offered = library.filter((p) => p.batch && batchKinds.some((k) => coversAlert(p, k)))
  const kinds = batchKinds.filter((k) => units.some((u) => u.batchable && u.kind === k))
  const all = (p: Prompt) => kinds.every((k) => coversAlert(p, k))

  return [...offered.filter(all), ...offered.filter((p) => !all(p))]
}

// uncoveredKinds are the kinds of units prompt doesn't cover, which a batch with it would
// refuse.
export function uncoveredKinds(prompt: Prompt | undefined, units: readonly SecurityFixUnit[]): PromptAlertKind[] {
  if (prompt === undefined) {
    return []
  }

  return batchKinds.filter((k) => units.some((u) => u.kind === k) && !coversAlert(prompt, k))
}

// alertKeysOf are the keys a batch of units names (RepoLaunchRequest.alerts): each unit's
// alerts', and the rows' the clones alone raise there (Blast.key), from which Go takes each
// unit whole.
export function alertKeysOf(units: readonly SecurityFixUnit[]): string[] {
  return units.flatMap((u) => [...u.alerts.map((a) => a.key), ...u.clones.map((c) => c.blast.key)])
}

// secretsLine is the footer's note of the leaked secrets, which no batch takes: "1 leaked
// secret, fixed alone"; '' for none.
export function secretsLine(units: readonly SecurityFixUnit[]): string {
  const n = units.filter((u) => u.kind === 'secret-scanning').length

  return n === 0 ? '' : `${counted(n, 'leaked secret', 'leaked secrets')}, fixed alone`
}

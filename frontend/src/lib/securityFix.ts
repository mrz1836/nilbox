// The Security tab's Fix dialog's words and rules: which repositories it ticks to start and
// why it leaves the others, the prompts it offers, the profiles the ticked repositories land
// on, and the leaked secret's revoke check. Go decides every row's state and every
// repository's launch settings; these only read them.

import type {
  AgentID,
  AgentInfo,
  AlertDefaults,
  Prompt,
  RepoTarget,
  SecurityAlert,
  SecurityCard,
  SecurityRow,
  SecurityValidity,
  SecurityView,
} from '../platform'
import { alertKindInfo, coversAlert } from './alertPrompts'
import { counted, formatCount } from './format'
import { agentName } from './launch'
import { pullWords, repoName, stateLabels } from './security'
import { narrowPackage, sameVersion } from './securityPackage'

// FixRow is one repository in the Fix dialog: its row on the card, the key its launch names
// (fixTarget: an alert's, what its clone raises beside them, or, for a row the clones alone
// raise, the row's own), the alert it is said by (null for such a row), whether the user may
// tick it, whether it starts ticked, and, for one that doesn't, why.
export interface FixRow {
  row: SecurityRow
  repo: string
  key: string
  alert: SecurityAlert | null
  tickable: boolean
  ticked: boolean
  reason: string
}

// heldReason is why a row an agent or a routine is on now is held, never ticked: a second
// fix there would only race the first; '' for a row the dialog may tick.
function heldReason(row: SecurityRow): string {
  const pull = pullWords(row.context)

  switch (row.state) {
    case 'fixing':
      return 'A fix’s agent session is running there'
    case 'session':
      return `An agent session works on ${pull === '' ? 'its pull request' : pull}`
    case 'routine':
      return `Autopilot is on ${pull === '' ? 'its pull request' : pull}`
    case 'dependabot-open':
      return `${pull} is open`
    case 'waiting':
      if (row.stillWaiting) {
        return ''
      }

      return row.blast === null
        ? `${pull} merged, waiting for GitHub`
        : `${pull} merged: it clears once your clone has fetched it`
    case 'resolve':
      return `${pull} merged: resolve it on GitHub`
    case 'behind':
      return 'Fixed on GitHub: fetch your clone, and the row clears'
    default:
      return ''
  }
}

// asideReason is why a row that may be ticked starts unticked, '' for one that starts
// ticked: the user set it aside, a fix of it is under way that may never close its alert
// (a pull request open, a bump, a merge GitHub still hasn't closed the alert after a day),
// or its clone is behind GitHub, which shows no alert, so it may already be fixed; the user
// decides whether to fix it.
function asideReason(row: SecurityRow): string {
  const pull = pullWords(row.context)

  switch (row.state) {
    case 'snoozed':
      return 'Snoozed on this Mac'
    case 'dismissed':
      return 'Dismissed on this Mac'
    case 'fix-open':
      return `Your fix’s ${pull} is open: tick it to fix it again`
    case 'bumped':
      return `${pull} bumps it to ${row.context.pull?.bumpsTo || 'the fixed version'}: tick it to fix it anyway`
    case 'waiting':
      return row.blast === null
        ? `${pull} merged a day ago and GitHub still hasn’t closed the alert: tick it to fix it again`
        : `${pull} merged a day ago and your clone still requires it: fetch it, or tick it to fix it again`
    case 'maybe-fixed':
      return 'Your clone is behind GitHub, which shows no alert, so it may already be fixed: fetch it, or tick it to fix it anyway'
    default:
      return ''
  }
}

// fixable reports a row the Fix dialog lets the user tick: every row but one an agent or a
// routine is on now, Dependabot's pull request open, a merge GitHub is still closing the
// alert after, a secret to resolve on GitHub, or a clone behind an alert GitHub closed.
export function fixable(row: SecurityRow): boolean {
  return heldReason(row) === ''
}

// fixTarget is what a row's launch names, and the alert the dialog says it by: on a
// package's row, the alert whose advisory's fixed version is the bump the row needs
// (narrowPackage, the furthest fix, as Go works it out), so the prompt asks for the bump that
// clears every advisory there a version fixes (a session that takes every alert of the row
// is to come), the worst of those alike; or, when that bump is what the row's clone alone
// raises beside its alerts (its raised), the raised advisory's own key, which bumps that far.
// Where versions don't compare, the alert fixed in the highest that does, else the worst. A
// row the clones alone raise names itself (its blast's key, its furthest fix's), and any
// other row its first alert, the worst; '' and null for a row with none.
function fixTarget(row: SecurityRow, pkg: SecurityCard['package']): { key: string; alert: SecurityAlert | null } {
  const first = row.alerts[0] ?? null

  if (first === null) {
    return { key: row.blast?.key ?? '', alert: null }
  }

  const bump = narrowPackage(pkg, [row])

  if (pkg === null || bump === null) {
    return { key: first.key, alert: first }
  }

  const to = bump.to !== '' ? bump.to : (bump.atLeast[0] ?? '')
  const fixedIn = (a: SecurityAlert) => pkg.advisories.find((adv) => adv.ghsa === a.ghsa)?.patchedVersion ?? ''
  const reaching = row.alerts.find((a) => sameVersion(fixedIn(a), to))

  if (reaching !== undefined) {
    return { key: reaching.key, alert: reaching }
  }

  if (row.raised !== null && row.raised.requires.some((q) => sameVersion(q.patchedVersion, to))) {
    return { key: row.raised.key, alert: first }
  }

  return { key: first.key, alert: first }
}

// fixRow is row as the Fix dialog lists it, its launch naming what fixTarget says, by pkg,
// its card's package; null for a row with nothing to name.
function fixRow(row: SecurityRow, pkg: SecurityCard['package']): FixRow | null {
  const { key, alert } = fixTarget(row, pkg)

  if (key === '') {
    return null
  }

  const held = heldReason(row)

  return {
    row,
    repo: repoName(row),
    key,
    alert,
    tickable: held === '',
    ticked: row.state === 'todo' || row.state === 'dependabot-failed',
    reason: held !== '' ? held : asideReason(row),
  }
}

// fixRows are a card's repositories as the Fix dialog lists them: the one first named first,
// ticked when it may be, since its own Fix… opened the dialog, then the rest in the card's
// order, each ticked to start when it is to do or Dependabot couldn't, held with its reason
// while an agent or a routine is on it, and left unticked with its reason, which the user
// may change, when they set it aside or a fix of it is under way.
export function fixRows(rows: readonly SecurityRow[], first: string, pkg: SecurityCard['package'] = null): FixRow[] {
  const out = rows.map((row) => fixRow(row, pkg)).filter((r): r is FixRow => r !== null)
  const lead = out.findIndex((r) => r.repo.toLowerCase() === first.toLowerCase())
  const led = out[lead]

  if (led === undefined) {
    return out
  }

  return [{ ...led, ticked: led.tickable }, ...out.slice(0, lead), ...out.slice(lead + 1)]
}

// fixCard is the card with key as the Fix dialog fixes it: its repositories from every
// list, the open ones first, each once, since a card part of whose alerts are set aside
// shows in each place; null once no list holds it.
export function fixCard(view: SecurityView, key: string): SecurityCard | null {
  const cards = [...view.open, ...view.snoozed, ...view.dismissed].filter((c) => c.key === key)
  const base = cards[0]

  if (base === undefined) {
    return null
  }

  const rows: SecurityRow[] = []

  for (const card of cards) {
    for (const row of card.rows) {
      if (!rows.some((r) => repoName(r) === repoName(row))) {
        rows.push(row)
      }
    }
  }

  return { ...base, rows }
}

// fixPrompts are the prompts the Fix dialog offers a card of kind, never a reply, or a
// prompt for items or repositories (which promptApplies alone would offer): first the batch
// prompts that cover it (Prompt.batch), in the library's order, so each repository's launch
// takes every alert of its row, its whole bump there, in one session (the batch path); then
// the prompts that fix one alert at a time, the kind's default first. A leaked secret is
// never batched: its card is offered the prompts for one alert alone.
export function fixPrompts(
  library: readonly Prompt[],
  card: Pick<SecurityCard, 'kind'>,
  defaults: AlertDefaults,
): Prompt[] {
  const covering = library.filter((p) => coversAlert(p, card.kind))
  const batches = card.kind === 'secret-scanning' ? [] : covering.filter((p) => p.batch)
  const single = covering.filter((p) => !p.batch)
  const id = defaults[alertKindInfo[card.kind].field]
  const preferred = single.find((p) => p.id === id)

  return [...batches, ...(preferred === undefined ? single : [preferred, ...single.filter((p) => p !== preferred)])]
}

// batchable reports a row a batch prompt's launch may take, as Go's batch takes a unit
// (toDo): to do, Dependabot couldn't, or a clone that may already be fixed. Anything else is
// already under way, or set aside, which a batch leaves out; a prompt for one alert fixes
// it again.
export function batchable(row: Pick<SecurityRow, 'state'>): boolean {
  return row.state === 'todo' || row.state === 'dependabot-failed' || row.state === 'maybe-fixed'
}

// batchHeld is why a row a batch can't take is held while the prompt chosen is a batch
// prompt.
export const batchHeld =
  'A prompt for many alerts fixes only what’s still to do: choose one for a single alert to fix it again'

// rowAlerts are the keys a batch of row names (RepoLaunchRequest.alerts) when Go names none
// of its fix units: its alerts', and what its clone raises beside them (its raised), or,
// for a row the clones alone raise, its own.
function rowAlerts(row: Pick<SecurityRow, 'alerts' | 'raised' | 'blast'>): string[] {
  const keys = row.alerts.map((a) => a.key)

  if (row.raised !== null) {
    keys.push(row.raised.key)
  }

  if (keys.length === 0 && row.blast !== null) {
    keys.push(row.blast.key)
  }

  return keys
}

// RowBatch is what a batch prompt's launch of a row takes on: the keys it names
// (RepoLaunchRequest.alerts), those of the row's fix units a batch may take, from which Go
// takes each unit whole; and why it leaves out each of the others, in words.
export interface RowBatch {
  keys: string[]
  leftOut: string[]
}

// rowBatch is what a batch of row, on card, takes on (RowBatch): each of its fix units
// (Row.units) still to do, as Go's batch takes one, by its alerts' keys, or, for a unit the
// clones alone raise, the row's own key for it; never a unit with no fix released, whose
// advisories have no patched version, which Go would refuse the whole batch for ("No fix
// released yet for lodash in tools/package.json"), nor one something already handles. A row
// whose units Go doesn't name is taken whole (rowAlerts).
export function rowBatch(row: SecurityRow, card: Pick<SecurityCard, 'title' | 'package'>): RowBatch {
  if (row.units.length === 0) {
    return { keys: rowAlerts(row), leftOut: [] }
  }

  const pkg = card.package
  const patched = (ghsa: string) => pkg?.advisories.find((a) => a.ghsa === ghsa)?.patchedVersion ?? '?'
  const name = pkg?.name || card.title
  const out: RowBatch = { keys: [], leftOut: [] }

  for (const unit of row.units) {
    const alerts = row.alerts.filter((a) => unit.alerts.includes(a.number))
    const blast = alerts.length === 0 ? (row.blast ?? row.raised) : null
    const where = alerts[0]?.manifestPath || blast?.requires[0]?.manifestPath || ''
    const label = where === '' ? name : `${name} in ${where}`
    const ghsas = [...alerts.map((a) => a.ghsa), ...unit.clones]

    if (unit.doneIn !== '' || !batchable(unit)) {
      out.leftOut.push(`${label} is already under way (${stateLabels[unit.state]})`)
    } else if (pkg !== null && ghsas.length > 0 && ghsas.every((g) => patched(g) === '')) {
      out.leftOut.push(`No fix released yet for ${label}`)
    } else if (alerts.length > 0) {
      out.keys.push(...alerts.map((a) => a.key))
    } else if (blast !== null) {
      out.keys.push(blast.key)
    }
  }

  return out
}

// fixName is the nickname of the prompt the Fix dialog opens a card of kind on, fixPrompts'
// first, which the card's ✦ launch says as an inbox card's says its prompt's ("Fix security
// alert"); '' for a kind no prompt covers, where the launch says Fix….
export function fixName(library: readonly Prompt[], card: Pick<SecurityCard, 'kind'>, defaults: AlertDefaults): string {
  return fixPrompts(library, card, defaults)[0]?.nickname ?? ''
}

// profileWords names where a repository's launch lands: "your default profile",
// "acme-org’s work profile", "acme-org/api’s work profile", or "the prompt’s work profile".
function profileWords(target: RepoTarget): string {
  const res = target.resolution

  if (res === null) {
    return ''
  }

  const name = res.profile.value

  switch (res.profile.source) {
    case 'org':
      return `${res.owner}’s ${name} profile`
    case 'repo':
      return `${res.repo}’s ${name} profile`
    case 'prompt':
      return `the prompt’s ${name} profile`
    case 'app':
      return name === 'default' ? 'your default profile' : `your default profile, ${name}`
    default:
      return `the ${name} profile`
  }
}

// profilesLine sums up the profiles the targets land on, each repository on its own launch
// defaults: "2 on your default profile, 1 on acme-org’s work profile", or, for one, "On your
// default profile"; '' for none.
export function profilesLine(targets: readonly RepoTarget[]): string {
  const counts = new Map<string, number>()

  for (const t of targets) {
    const words = profileWords(t)

    if (words !== '') {
      counts.set(words, (counts.get(words) ?? 0) + 1)
    }
  }

  if (counts.size === 0) {
    return ''
  }

  if (targets.length === 1) {
    return `On ${[...counts.keys()][0] ?? ''}`
  }

  return [...counts].map(([words, n]) => `${formatCount(n)} on ${words}`).join(', ')
}

// agentsOf are the agents the targets launch, each once, in order.
export function agentsOf(targets: readonly RepoTarget[]): AgentID[] {
  const out: AgentID[] = []

  for (const t of targets) {
    const id = t.resolution?.agent.id

    if (id !== undefined && !out.includes(id)) {
      out.push(id)
    }
  }

  return out
}

// agentsLine says which agents the targets launch when they differ: "2 in Claude, 1 in
// Codex"; '' when one agent launches them all.
export function agentsLine(targets: readonly RepoTarget[], agents: readonly Pick<AgentInfo, 'id' | 'name'>[]): string {
  const ids = agentsOf(targets)

  if (ids.length <= 1) {
    return ''
  }

  return ids
    .map(
      (id) => `${formatCount(targets.filter((t) => t.resolution?.agent.id === id).length)} in ${agentName(agents, id)}`,
    )
    .join(', ')
}

// openLabel is the Fix dialog's button: "Open 3 in Claude", "Open 1 in Codex", or "Open 3"
// when the ticked repositories launch different agents.
export function openLabel(count: number, agentNames: readonly string[]): string {
  const only = agentNames.length === 1 ? agentNames[0] : undefined

  return only === undefined ? `Open ${formatCount(count)}` : `Open ${formatCount(count)} in ${only}`
}

// providerOf is the company whose models an agent runs, which reads what its session sends
// them, from the agent registry: "Anthropic", "OpenAI"; '' when unknown.
export function providerOf(agents: readonly Pick<AgentInfo, 'id' | 'provider'>[], id: AgentID): string {
  return agents.find((a) => a.id === id)?.provider ?? ''
}

// secretName names a leaked secret's type as GitHub names it for people.
function secretName(card: SecurityCard): string {
  return card.secret?.typeName || card.secret?.type || 'secret'
}

// revokeLabel is the box a leaked secret's fix waits for: "I revoked this GitHub Personal
// Access Token at GitHub", or "at its provider" when the app can't tell who issued it.
export function revokeLabel(card: SecurityCard): string {
  const provider = card.secret?.provider ?? ''

  return `I revoked this ${secretName(card)} at ${provider === '' ? 'its provider' : provider}`
}

// revokedFor reports whether the revoke box starts ticked: only when the provider says the
// secret no longer works (inactive); active or unknown, the user ticks it.
export function revokedFor(validity: SecurityValidity): boolean {
  return validity === 'inactive'
}

// revokeWhy says why the revoke box is as it starts.
export function revokeWhy(validity: SecurityValidity, card: SecurityCard): string {
  const provider = card.secret?.provider || 'Its provider'

  switch (validity) {
    case 'inactive':
      return `${provider} says it no longer works, so this is ticked for you.`
    case 'active':
      return `${provider} says it still works: revoke it there before an agent reads it.`
    case 'unknown':
      return `${provider} can’t say whether it still works: revoke it to be sure.`
  }
}

// readsSecret is the dialog's plain warning before an agent reads a leaked secret's file:
// "The agent reads the file that holds the secret, so Anthropic will see it. Revoke it
// first."
export function readsSecret(provider: string): string {
  const who = provider === '' ? 'the agent’s provider' : provider

  return `The agent reads the file that holds the secret, so ${who} will see it. Revoke it first.`
}

// heldCount says how many repositories can't be ticked, an agent or a routine on each, or
// a merge GitHub is closing the alert after: "2 repositories already being handled", ''
// for none.
export function heldCount(rows: readonly FixRow[]): string {
  const held = rows.filter((r) => !r.tickable).length

  return held === 0 ? '' : `${counted(held, 'repository', 'repositories')} already being handled`
}

// BatchOutcome is how one repository's launch from the Fix dialog ended: started (with what
// it said, '' for nothing), held for a session running where it would start, or refused,
// in words.
export interface BatchOutcome {
  repo: string
  kind: 'started' | 'held' | 'failed'
  message: string
}

// stoppedReport sums up, for the tab's toast, the Fix dialog's launches that ran before the
// dialog closed, and those left to do: "Fix stopped when its dialog closed: 1 started, 1
// held, 1 refused, 2 not started.", each named in its detail.
export function stoppedReport(
  outcomes: readonly BatchOutcome[],
  left: readonly string[],
): { text: string; detail: string; tone: 'success' | 'warning' } {
  const of = (kind: BatchOutcome['kind']) => outcomes.filter((o) => o.kind === kind)
  const started = of('started')
  const held = of('held')
  const failed = of('failed')
  const counts = [
    started.length > 0 ? `${formatCount(started.length)} started` : '',
    held.length > 0 ? `${formatCount(held.length)} held` : '',
    failed.length > 0 ? `${formatCount(failed.length)} refused` : '',
    left.length > 0 ? `${formatCount(left.length)} not started` : '',
  ].filter((p) => p !== '')
  const named = (o: BatchOutcome) => (o.message === '' ? o.repo : `${o.repo} (${o.message.replace(/\.$/, '')})`)
  const detail = [
    started.length > 0 ? `Started: ${started.map(named).join(', ')}.` : '',
    held.length > 0
      ? `Held, a session already running where each would start: ${held.map((o) => o.repo).join(', ')}.`
      : '',
    failed.length > 0 ? `Refused: ${failed.map(named).join(', ')}.` : '',
    left.length > 0 ? `Not started, still to do: ${left.join(', ')}.` : '',
  ].filter((p) => p !== '')
  const clean = held.length === 0 && failed.length === 0 && left.length === 0 && started.every((o) => o.message === '')

  return {
    text: `Fix stopped when its dialog closed: ${counts.length === 0 ? 'nothing started' : counts.join(', ')}.`,
    detail: detail.join(' '),
    tone: clean ? 'success' : 'warning',
  }
}

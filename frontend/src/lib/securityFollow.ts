// Following a batch (Labs): what a repository's card says of the batch Go follows on it, from
// its launch until GitHub closes what it fixed, and what a row of the fix lens says of the
// batch that holds it. Go decides every part (BatchProgress: its stage, how many of its units
// its session ticked, what it gave back and why, its session, and its pull request; RowBatch
// on a card and a row; each unit's ClaimedBy, DoneIn, ReleasedBy, and Reason; the next pass);
// these only word it. Only the tab loads it, never the first paint.

import type {
  AgentSession,
  SecurityBatch,
  SecurityNextPass,
  SecurityRepoCard,
  SecurityRow,
  SecurityUnit,
} from '../platform'
import { counted, formatCount } from './format'
import type { Edge, Story } from './nextStep'
import { pullLine } from './security'

// batchId names a batch by its repository and its task, which a repository holds one of.
function batchId(repoKey: string, task: string): string {
  return `${repoKey}\n${task}`
}

// BatchesByTask are the view's batches by their repository and task (batchesByTask).
export type BatchesByTask = ReadonlyMap<string, SecurityBatch>

// batchesByTask maps each of the view's batches by its repository and task, where each
// repository's card finds its own (batchOf).
export function batchesByTask(batches: readonly SecurityBatch[]): BatchesByTask {
  return new Map(batches.map((b) => [batchId(b.repoKey, b.task), b]))
}

// batchOf is the batch a repository's card follows: the newest that took any of its units on
// (RepoCard.batch), as far as it has got; null for none.
export function batchOf(card: SecurityRepoCard, batches: BatchesByTask): SecurityBatch | null {
  return card.batch === null ? null : (batches.get(batchId(card.repoKey, card.batch.task)) ?? null)
}

// Tick is one of a batch's units on its ticks: done in its session (on), given back (no), or
// still to do ('').
export type Tick = 'on' | 'no' | ''

// ticksOf are a batch's ticks, one per unit it took on: those done first, then those still
// to do, then those it gave back.
export function ticksOf(batch: SecurityBatch): Tick[] {
  const back = batch.released.length

  return Array.from({ length: batch.units }, (_, i): Tick => {
    if (i < batch.done) {
      return 'on'
    }

    return i >= batch.units - back ? 'no' : ''
  })
}

// ticksWords say how far a batch has got: "3 of 7 fixes done in its session", and how many it
// gave back.
export function ticksWords(batch: SecurityBatch): string {
  const back = batch.released.length

  return [
    `${formatCount(batch.done)} of ${counted(batch.units, 'fix', 'fixes')} done in its session`,
    back > 0 ? `${formatCount(back)} given back` : '',
  ]
    .filter((p) => p !== '')
    .join(', ')
}

// Follow is what a repository's card says while it follows a batch: the edge, in the color of
// whose move it is; the story, at the start of its second line; and the byline after it.
// held are the card's units the batch still holds (claimed, or done in its session), and given
// those it gave back, each to do again with the agent's reason.
export interface Follow {
  batch: SecurityBatch
  edge: Edge
  story: Story
  line: string
  held: SecurityUnit[]
  given: SecurityUnit[]
}

// partialWords say a batch that gave some back: "5 fixed · 2 couldn’t", or, when it did none
// it kept, "None fixed · 7 back to do".
function partialWords(done: number, back: number): string {
  return done > 0
    ? `${formatCount(done)} fixed · ${formatCount(back)} couldn’t`
    : `None fixed · ${formatCount(back)} back to do`
}

// closesWords say which service closes what a merged batch fixed, and when: "Dependabot closes
// 25 alerts within a minute or so · code scanning closes 24 at its next analysis"; the clones
// clear what they alone raise once fetched.
function closesWords(held: readonly SecurityUnit[]): string {
  const alerts = (kind: SecurityUnit['kind']) =>
    held.filter((u) => u.kind === kind).reduce((n, u) => n + u.alertCount, 0)
  const dependabot = alerts('dependabot')
  const scanning = alerts('code-scanning')
  const clones = held.reduce((n, u) => n + u.cloneCount, 0)

  return [
    dependabot > 0 ? `Dependabot closes ${counted(dependabot, 'alert', 'alerts')} within a minute or so` : '',
    scanning > 0 ? `code scanning closes ${counted(scanning, 'alert', 'alerts')} at its next analysis` : '',
    clones > 0 ? 'your clone clears what it raised once fetched' : '',
  ]
    .filter((p) => p !== '')
    .join(' · ')
}

// nextWords say the next pass a repository offers once its last batch's pull request merged:
// "next pass: the 10 worst of 17 to do".
export function nextWords(next: SecurityNextPass): string {
  return `next pass: the ${formatCount(next.units.length)} worst of ${formatCount(next.left)} to do`
}

// pullWords name a batch's pull request in its story: "PR #215 open · checks running",
// "Merged #215", or "PR #215 closed without merging".
function pullWords(pull: NonNullable<SecurityBatch['pull']>): string {
  const number = `#${String(pull.number)}`

  switch (pull.state) {
    case 'merged':
      return `Merged ${number}`
    case 'closed':
      return `PR ${number} closed without merging`
    case 'open':
      return `PR ${number} open${pullLine(pull).slice(number.length)}`
  }
}

// followOf is what card says of batch, the batch it follows (batchOf), in the Open list, or
// null while it follows none: while the batch still holds some of its units, or gave some
// back and hasn't merged. Once GitHub closed what a merged batch fixed, the card reads as any
// other again, what it gave back to do with the agent's reason on its line. agent names the
// batch's session's agent, and session is that session as the window's list has it (null when
// it doesn't), which says whether it waits for an approval or an answer, and what for.
export function followOf(
  card: Pick<SecurityRepoCard, 'edge' | 'toDo'> & { units: readonly SecurityUnit[] },
  batch: SecurityBatch | null,
  agent: string,
  session: AgentSession | null,
): Follow | null {
  if (batch === null) {
    return null
  }

  const task = batch.task
  const held = card.units.filter((u) => u.claimedBy === task || u.doneIn === task)
  const given = card.units.filter((u) => u.releasedBy === task)
  const back = batch.released.length
  const pull = batch.pull
  const stage = batch.stage

  if (held.length === 0 && (given.length === 0 || stage === 'merged')) {
    return null
  }

  const ticks = `${formatCount(batch.done)} of ${formatCount(batch.units)}`
  // who names the batch's session's agent, "The agent" while no session of it is listed.
  const who = agent === '' ? 'The agent' : agent
  const follow = (edge: Edge, text: string, line: readonly string[], icon: Story['icon'] = 'dot'): Follow => ({
    batch,
    edge,
    story: { text, detail: '', icon, triage: false, state: '' },
    line: line.filter((p) => p !== '').join(' · '),
    held,
    given,
  })
  const claimed = counted(
    held.reduce((n, u) => n + u.alertCount, 0),
    'alert claimed',
    'alerts claimed',
  )

  switch (stage) {
    case 'working':
      return follow(
        'agent',
        `${who} working · ${ticks}`,
        [card.toDo > 0 ? `${formatCount(card.toDo)} to do` : '', claimed],
        'ping',
      )
    case 'needs-you':
      return follow(
        'urgent',
        `${who} needs your ${session?.state === 'needs_input' ? 'answer' : 'approval'}`,
        [session?.detail ?? '', `${ticks} done`],
        'ping',
      )
    case 'merged':
      return follow('waiting', `${pull === null ? 'Merged' : pullWords(pull)} · waiting for GitHub`, [
        closesWords(held),
        back > 0 ? `${formatCount(back)} back to do` : '',
      ])
    case 'pull-open':
    case 'stopped':
      break
  }

  // Its pull request closed without merging: nothing it did will merge from there, whatever
  // it gave back, and what to do about it is the user's.
  if (pull?.state === 'closed') {
    return follow('yours', pullWords(pull), [`${ticks} done`, back > 0 ? `${formatCount(back)} back to do` : ''])
  }

  if (back > 0) {
    return follow('yours', partialWords(batch.done, back), [
      pull === null ? '' : pullWords(pull),
      `${formatCount(back)} back to do`,
    ])
  }

  if (pull !== null && stage === 'pull-open') {
    return follow('waiting', pullWords(pull), [pull.title === '' ? '' : `“${pull.title}”`, `${ticks} ticked`])
  }

  // Its session is idle or ended, and its last words not read yet: the batch holds the rest
  // until the session ends, when what it left goes back to do with why.
  return follow(card.edge, `${ticks} done`, [
    `${agent === '' ? 'Its' : `${agent}’s`} session holds the rest until it ends`,
  ])
}

// RowFollow is what a row of the fix lens says of the batches that hold its fixes: its
// state's tag (Fixing, or Done in session once batches did every one) and its words.
export interface RowFollow {
  label: string
  said: string
}

// rowFollow is what a row of the fix lens reads while batches on its repository hold its
// fixes, decided fix by fix from what Go says each batch did of each (RowUnit.claimedBy,
// doneIn): "in example-api's session", or "in 2 of example-api's sessions" when two batches
// hold them, "1 of 2 fixes in example-api's session" when some of its fixes no batch holds
// (a fix of its own, say), with how many of those held their sessions did; and "Done in
// session" only once every fix of the row is done in a batch's session. Null for a row no
// batch holds a fix of.
export function rowFollow(row: Pick<SecurityRow, 'name' | 'state' | 'units'>): RowFollow | null {
  if (row.state !== 'fixing') {
    return null
  }

  const held = row.units.filter((u) => u.claimedBy !== '' || u.doneIn !== '')

  if (held.length === 0) {
    return null
  }

  const holders = new Set(held.map((u) => u.claimedBy || u.doneIn)).size
  const done = held.filter((u) => u.doneIn !== '').length
  const all = row.units.length
  const label = held.length === all && done === all ? 'Done in session' : 'Fixing'
  const some = held.length < all ? `${formatCount(held.length)} of ${counted(all, 'fix', 'fixes')} ` : ''
  const where = holders > 1 ? `in ${formatCount(holders)} of ${row.name}’s sessions` : `in ${row.name}’s session`
  const ticked =
    label === 'Fixing' && done > 0 && held.length > 1
      ? ` · ${formatCount(done)} of ${formatCount(held.length)} done`
      : ''

  return { label, said: `${some}${where}${ticked}` }
}

// givenBackReason is the agent's reason for leaving a fix of a row its batch gave back, to do
// again, quoted ("“needs go 1.23”"), which the row says beside where its alert is; '' for a
// row no batch gave anything back on.
export function givenBackReason(row: Pick<SecurityRow, 'units'>): string {
  const reason = row.units.find((u) => u.releasedBy !== '' && u.reason !== '')?.reason ?? ''

  return reason === '' ? '' : `“${reason}”`
}

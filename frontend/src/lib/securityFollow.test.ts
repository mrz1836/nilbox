import { describe, expect, it } from 'vitest'

import type { SecurityUnit } from '../platform'
import {
  agentSession,
  securityBatch,
  securityPull,
  securityRepoCard,
  securityRow,
  securityUnit,
} from '../test/fixtures'
import {
  batchesByTask,
  batchOf,
  followOf,
  givenBackReason,
  nextWords,
  rowFollow,
  ticksOf,
  ticksWords,
} from './securityFollow'

const task = 'sec-example-api-20260615'

// held is a unit the batch claims, or did in its session (done).
function held(name: string, done = false): SecurityUnit {
  return securityUnit({
    key: `dependabot:npm:${name}:web/package.json`,
    label: name,
    package: name,
    state: 'fixing',
    batchable: false,
    ...(done ? { doneIn: task } : { claimedBy: task }),
  })
}

describe('following a batch', () => {
  it('finds the batch a repository’s card follows by its repository and task', () => {
    const batch = securityBatch()
    const batches = batchesByTask([batch, securityBatch({ repoKey: 'acme-org/example-web' })])

    expect(batchOf(securityRepoCard({ batch: { task, units: 7, done: 3, released: [] } }), batches)).toBe(batch)
    expect(batchOf(securityRepoCard(), batches), 'a card that follows none').toBeNull()
    expect(
      batchOf(
        securityRepoCard({ batch: { task: 'sec-example-api-20260601', units: 1, done: 0, released: [] } }),
        batches,
      ),
      'a batch Go no longer follows',
    ).toBeNull()
  })

  it('ticks those done first, then those to do, then those given back', () => {
    const batch = securityBatch({
      units: 5,
      done: 2,
      released: [{ key: 'dependabot:npm:qs:web/package.json', tag: 5, reason: '' }],
    })

    expect(ticksOf(batch)).toEqual(['on', 'on', '', '', 'no'])
    expect(ticksWords(batch)).toBe('2 of 5 fixes done in its session, 1 given back')
    expect(ticksWords(securityBatch({ units: 1, done: 0 }))).toBe('0 of 1 fix done in its session')
  })

  it('says the batch holds what is left while its session is idle, before its last words are read', () => {
    const card = securityRepoCard({ edge: 'agent' }, [held('lodash', true), held('qs')])
    const follow = followOf(
      card,
      securityBatch({ stage: 'stopped', units: 2, done: 1 }),
      'Claude',
      agentSession({ state: 'idle' }),
    )

    expect(follow).toMatchObject({ edge: 'agent', story: { text: '1 of 2 done' } })
    expect(follow?.line).toBe('Claude’s session holds the rest until it ends')
    expect(follow?.held).toHaveLength(2)

    const unlisted = followOf(card, securityBatch({ stage: 'stopped', units: 2, done: 1, session: null }), '', null)
    expect(unlisted?.line).toBe('Its session holds the rest until it ends')
  })

  it('says a batch that kept none of what it did, its session gone with no pull request', () => {
    const back = securityUnit({ releasedBy: task, reason: 'Done in the session, but no pull request was opened.' })
    const follow = followOf(
      securityRepoCard({ edge: 'yours' }, [back]),
      securityBatch({
        stage: 'stopped',
        units: 1,
        done: 0,
        released: [{ key: back.key, tag: 1, reason: back.reason }],
        session: null,
      }),
      '',
      null,
    )

    expect(follow).toMatchObject({ edge: 'yours', story: { text: 'None fixed · 1 back to do' }, line: '1 back to do' })
    expect(follow?.given).toEqual([back])
  })

  it('says a pull request closed unmerged as closed without merging, the user’s move, whatever came back', () => {
    const closed = securityPull({ number: 9, state: 'closed' })
    const card = securityRepoCard({ edge: 'agent' }, [held('lodash', true), held('qs', true)])

    expect(
      followOf(card, securityBatch({ stage: 'stopped', units: 2, done: 2, pull: closed }), 'Claude', null),
      'nothing given back: never that its session holds the rest, nor an agent’s edge',
    ).toMatchObject({ edge: 'yours', story: { text: 'PR #9 closed without merging' }, line: '2 of 2 done' })

    const back = securityUnit({ releasedBy: task, reason: 'Unticked' })
    const given = followOf(
      securityRepoCard({ edge: 'yours' }, [held('lodash', true), back]),
      securityBatch({
        stage: 'stopped',
        units: 2,
        done: 1,
        released: [{ key: back.key, tag: 2, reason: back.reason }],
        pull: closed,
      }),
      'Claude',
      null,
    )

    expect(given).toMatchObject({
      edge: 'yours',
      story: { text: 'PR #9 closed without merging' },
      line: '1 of 2 done · 1 back to do',
    })
  })

  it('names the session’s agent as the agent while none is listed', () => {
    const follow = followOf(securityRepoCard({}, [held('lodash')]), securityBatch({ session: null }), '', null)

    expect(follow?.story.text).toBe('The agent working · 3 of 7')
  })

  it('reads as any other card once GitHub closed what a merged batch did', () => {
    const pull = securityPull({ number: 215, state: 'merged' })
    const back = securityUnit({ releasedBy: task, reason: 'needs go 1.23' })

    expect(followOf(securityRepoCard({}, [back]), securityBatch({ stage: 'merged', pull }), 'Claude', null)).toBeNull()
    expect(followOf(securityRepoCard(), null, 'Claude', null)).toBeNull()
  })

  it('words a fix lens row by what each batch holds of its fixes, fix by fix', () => {
    const other = `${task}-2`
    const [base] = securityRow().units

    if (base === undefined) {
      throw new Error('the sample lost its fix')
    }

    // fix is one of the row's fixes, claimed by a batch, or done in one, or neither.
    const fix = (claimedBy: string, doneIn = '', releasedBy = '') => ({ ...base, claimedBy, doneIn, releasedBy })
    const row = (...units: (typeof base)[]): Parameters<typeof rowFollow>[0] => ({
      name: 'example-api',
      state: 'fixing',
      units,
    })

    expect(rowFollow(row(fix(task)))).toEqual({ label: 'Fixing', said: 'in example-api’s session' })
    expect(rowFollow(row(fix('', task)))).toEqual({ label: 'Done in session', said: 'in example-api’s session' })
    expect(rowFollow(row(fix('', task), fix(task), fix(task)))).toEqual({
      label: 'Fixing',
      said: 'in example-api’s session · 1 of 3 done',
    })
    // web/ in one batch, tools/ done in another's session: never Done in session while one works.
    expect(rowFollow(row(fix(task), fix('', other)))).toEqual({
      label: 'Fixing',
      said: 'in 2 of example-api’s sessions · 1 of 2 done',
    })
    expect(rowFollow(row(fix('', task), fix('', other))), 'every fix done, in two sessions').toEqual({
      label: 'Done in session',
      said: 'in 2 of example-api’s sessions',
    })
    // web/ in a batch, tools/ fixed alone: the batch's session named for its fix alone.
    expect(rowFollow(row(fix(task), fix('')))).toEqual({
      label: 'Fixing',
      said: '1 of 2 fixes in example-api’s session',
    })
    expect(rowFollow(row(fix('', task), fix(''))), 'not done while the fix alone works').toEqual({
      label: 'Fixing',
      said: '1 of 2 fixes in example-api’s session',
    })
    expect(rowFollow(row(fix('', '', task))), 'all given back').toBeNull()
    expect(rowFollow(row(fix(''))), 'a fix of its own').toBeNull()
    expect(rowFollow({ ...row(fix('', task)), state: 'fix-open' }), 'its pull request says more').toBeNull()
  })

  it('quotes the agent’s reason for a fix of a row its batch gave back', () => {
    const given = securityRow()
    const units = given.units.map((u) => ({ ...u, releasedBy: task, reason: 'needs go 1.23' }))

    expect(givenBackReason({ units })).toBe('“needs go 1.23”')
    expect(givenBackReason(given)).toBe('')
  })

  it('says the next pass Go offers', () => {
    expect(
      nextWords({
        owner: 'acme-org',
        name: 'example-api',
        repoKey: 'acme-org/example-api',
        after: task,
        pull: 215,
        units: ['a', 'b'],
        left: 12,
      }),
    ).toBe('next pass: the 2 worst of 12 to do')
  })
})

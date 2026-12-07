import { describe, expect, it } from 'vitest'

import type { SecurityView } from '../platform'
import {
  securityBatch,
  securityCard,
  securityRepoCard,
  securityRepoView,
  securityRow,
  securitySection,
  securityView,
} from '../test/fixtures'
import { shareView } from './securityShare'

// decoded is view as Go's JSON decodes it: every object a new one.
function decoded(view: SecurityView): SecurityView {
  return JSON.parse(JSON.stringify(view)) as SecurityView
}

// tab is a view of three open cards, one of two rows, in the Level order.
function tab(): SecurityView {
  return securityView({
    open: [
      securityCard({ key: 'dependabot:a', rows: [securityRow({ name: 'api' }), securityRow({ name: 'web' })] }),
      securityCard({ key: 'dependabot:b', rows: [securityRow({ name: 'api' })] }),
      securityCard({ key: 'code-scanning:c', kind: 'code-scanning', rows: [securityRow({ name: 'web' })] }),
    ],
  })
}

describe('shareView', () => {
  it('takes the first view as it is', () => {
    const view = tab()

    expect(shareView(null, view)).toBe(view)
  })

  it('keeps the view before whole when nothing changed', () => {
    const was = tab()

    expect(shareView(was, decoded(was))).toBe(was)
  })

  it('keeps every card that didn’t change, and every row of a changed card that didn’t', () => {
    const was = tab()
    const next = decoded(was)
    const changed = next.open[0]

    if (changed?.rows[1] === undefined) {
      throw new Error('the sample lost its rows')
    }

    changed.rows[1].state = 'fixing'

    const shared = shareView(was, next)

    expect(shared).not.toBe(was)
    expect(shared.open[1]).toBe(was.open[1])
    expect(shared.open[2]).toBe(was.open[2])
    expect(shared.open[0]).not.toBe(was.open[0])
    expect(shared.open[0]?.rows[0]).toBe(was.open[0]?.rows[0])
    expect(shared.open[0]?.rows[1]).toEqual(changed.rows[1])
    expect(shared.snoozed).toBe(was.snoozed)
    expect(shared.shown.snoozed).toBe(was.shown.snoozed)
    expect(shared.shown.open[0]?.cards[1]).toBe(was.shown.open[0]?.cards[1])
  })

  it('keeps the cards that moved, in their new places, as a change of order moves them', () => {
    const was = tab()
    const next = decoded(was)

    next.open.reverse()
    next.shown.open[0]?.cards.reverse()
    next.order = 'recent'

    const shared = shareView(was, next)

    expect(shared.order).toBe('recent')
    expect(shared.open).toEqual([was.open[2], was.open[1], was.open[0]])
    expect(shared.open[0]).toBe(was.open[2])
    expect(shared.shown.open[0]?.cards[2]).toBe(was.shown.open[0]?.cards[0])
  })

  it('takes a card new to the view as it comes, and drops one gone', () => {
    const was = tab()
    const next = decoded(was)
    const added = securityCard({ key: 'secret-scanning:d', kind: 'secret-scanning' })

    next.open = [next.open[0], added].filter((c) => c !== undefined)

    const shared = shareView(was, next)

    expect(shared.open).toHaveLength(2)
    expect(shared.open[0]).toBe(was.open[0])
    expect(shared.open[1]).toBe(added)
  })

  it('tells apart a card the Repo order narrows to each repository, and unheaded sections', () => {
    const card = (name: string) => securityCard({ key: 'dependabot:a', rows: [securityRow({ name })] })
    const was = securityView({
      order: 'repo',
      open: [securityCard({ key: 'dependabot:a', rows: [securityRow({ name: 'api' }), securityRow({ name: 'web' })] })],
      shown: {
        open: [
          securitySection({ heading: 'acme-org/api', repo: 'acme-org/api', cards: [card('api')] }),
          securitySection({ heading: 'acme-org/web', repo: 'acme-org/web', cards: [card('web')] }),
          securitySection({ cards: [card('api')] }),
          securitySection({ cards: [card('web')] }),
        ],
        snoozed: [],
        dismissed: [],
      },
    })
    const next = decoded(was)
    const web = next.shown.open[1]?.cards[0]?.rows[0]

    if (web === undefined) {
      throw new Error('the sample lost its rows')
    }

    web.state = 'fixing'

    const shared = shareView(was, next)

    expect(shared.shown.open[0]).toBe(was.shown.open[0])
    expect(shared.shown.open[1]).not.toBe(was.shown.open[1])
    expect(shared.shown.open[2]).toBe(was.shown.open[2])
    expect(shared.shown.open[3]).toBe(was.shown.open[3])
    expect(shared.open[0], 'the whole card its list holds is apart from the narrowed ones').toBe(was.open[0])
  })

  it('takes a section whose own words changed, its cards kept', () => {
    const was = securityView({
      shown: {
        open: [securitySection({ heading: 'acme-org/api', cards: [securityCard()] })],
        snoozed: [],
        dismissed: [],
      },
    })
    const next = decoded(was)
    const section = next.shown.open[0]

    if (section === undefined) {
      throw new Error('the sample lost its section')
    }

    section.pinned = true

    const shared = shareView(was, next)

    expect(shared.shown.open[0]).not.toBe(was.shown.open[0])
    expect(shared.shown.open[0]?.pinned).toBe(true)
    expect(shared.shown.open[0]?.cards[0]).toBe(was.shown.open[0]?.cards[0])
  })

  it('keeps the lists but takes the view when only its own fields changed', () => {
    const was = tab()
    const next = decoded(was)

    next.badge = was.badge + 1

    const shared = shareView(was, next)

    expect(shared).not.toBe(was)
    expect(shared.badge).toBe(was.badge + 1)
    expect(shared.open).toBe(was.open)
    expect(shared.shown).toBe(was.shown)
  })

  it('keeps every repository’s card that didn’t change, by repository', () => {
    const was = securityRepoView([
      securityRepoCard({ name: 'example-api' }),
      securityRepoCard({ name: 'example-web' }),
      securityRepoCard({ name: 'example-docs' }),
    ])

    expect(shareView(was, decoded(was)), 'nothing changed: the view before').toBe(was)

    const next = decoded(was)
    const web = next.shown.open[0]?.repos[1]

    if (web !== undefined) {
      web.toDo = 0
      web.edge = 'waiting'
    }

    const before = was.shown.open[0]?.repos ?? []
    const after = shareView(was, next).shown.open[0]?.repos ?? []

    expect(after[0]).toBe(before[0])
    expect(after[1]).not.toBe(before[1])
    expect(after[1]?.edge).toBe('waiting')
    expect(after[2]).toBe(before[2])

    // A repository gone, and the others moved up, keep their cards.
    const fewer = decoded(was)
    fewer.shown.open[0]?.repos.splice(0, 1)

    const kept = shareView(was, fewer).shown.open[0]?.repos ?? []
    expect(kept).toEqual([before[1], before[2]])
    expect(kept[0]).toBe(before[1])
  })

  it('keeps every batch followed that didn’t tick, by repository and task', () => {
    const was = securityRepoView([securityRepoCard()], {
      batches: [
        securityBatch(),
        securityBatch({ repoKey: 'acme-org/example-web', name: 'example-web', task: 'sec-example-web-20260615' }),
      ],
    })

    expect(shareView(was, decoded(was)), 'nothing changed: the view before').toBe(was)

    const next = decoded(was)
    const web = next.batches[1]

    if (web !== undefined) {
      web.done += 1
    }

    const shared = shareView(was, next)

    expect(shared.batches[0]).toBe(was.batches[0])
    expect(shared.batches[1]).not.toBe(was.batches[1])
    expect(shared.batches[1]?.done).toBe(4)
    expect(shared.shown).toBe(was.shown)
  })
})

import { describe, expect, it } from 'vitest'

import type { InboxItem } from '../platform'
import { details, issueInfo, item, project } from '../test/fixtures'
import type { Edge } from './nextStep'
import { edgeRanks, fieldPriority, labelPriority, priorityRank, sortByPriority } from './priority'

// labelled is an issue carrying the labels named.
function labelled(id: number, ...names: string[]): InboxItem {
  return item({
    id,
    kind: 'issue',
    details: details({ labels: names.map((name) => ({ name, color: '' })) }),
  })
}

// edges hands sortByPriority each item's edge by its ID, 'waiting' for any other.
function edges(byId: Readonly<Record<number, Edge>>): (i: InboxItem) => Edge {
  return (i) => byId[i.id] ?? 'waiting'
}

// ids are the items' IDs, in order.
function ids(items: readonly InboxItem[]): number[] {
  return items.map((i) => i.id)
}

describe('priorityRank', () => {
  it.each([
    ['P0', 0],
    ['p1', 1],
    ['P4', 4],
    ['P-2', 2],
    ['P1 - High', 1],
    ['P2: high', 2],
    ['priority: high', 1],
    ['Priority: Medium', 2],
    ['priority: normal', 2],
    ['priority/critical', 0],
    ['priority-1', 1],
    ['prio-low', 3],
    ['pri: urgent', 0],
    ['high-priority', 1],
    ['Low Priority', 3],
    ['🔥 urgent', 0],
    ['Critical', 0],
    ['blocker', 0],
    ['priority 1 - critical', 0],
  ])('reads %j as %i', (text, want) => {
    expect(priorityRank(text)).toBe(want)
  })

  it.each([
    'high',
    'low',
    '1',
    'bug',
    'p5',
    'P10',
    'help wanted',
    'not urgent',
    'urgent-fix-needed',
    'priority',
    'needs priority review',
    '',
    '🔥',
  ])('names no priority in %j', (text) => {
    expect(priorityRank(text)).toBeNull()
  })

  it('reads a qualified value, as a Priority field holds, by its level alone', () => {
    expect(priorityRank('High', true)).toBe(1)
    expect(priorityRank('🟡 Medium', true)).toBe(2)
    expect(priorityRank('Low', true)).toBe(3)
    expect(priorityRank('0', true)).toBe(0)
    expect(priorityRank('P3', true)).toBe(3)
    expect(priorityRank('Someday', true), 'a value that names no level').toBeNull()
    expect(priorityRank('', true)).toBeNull()
  })
})

describe('labelPriority', () => {
  it('is the most urgent of the item’s labels', () => {
    expect(labelPriority(labelled(1, 'bug', 'priority: low', 'P1'))).toBe(1)
    expect(labelPriority(labelled(1, 'size/L', 'urgent'))).toBe(0)
  })

  it('is null without a priority label, or before the details load', () => {
    expect(labelPriority(labelled(1, 'bug', 'help wanted'))).toBeNull()
    expect(labelPriority(item({ details: null }))).toBeNull()
  })
})

describe('fieldPriority', () => {
  it('reads the Priority field of the issue’s projects and its organization’s issue fields', () => {
    const fromProject = item({
      kind: 'issue',
      details: details({
        projects: [
          project({
            fields: [
              { name: 'Size', value: 'XL', color: '' },
              { name: 'Priority', value: 'Medium', color: '' },
            ],
          }),
        ],
      }),
    })
    const fromIssue = item({
      kind: 'issue',
      details: details({ issue: issueInfo({ fields: [{ name: 'Prio', value: 'P0', color: '' }] }) }),
    })

    expect(fieldPriority(fromProject)).toBe(2)
    expect(fieldPriority(fromIssue)).toBe(0)
  })

  it('takes the most urgent across both sources', () => {
    const both = item({
      kind: 'issue',
      details: details({
        issue: issueInfo({ fields: [{ name: 'Priority', value: 'Low', color: '' }] }),
        projects: [
          project({ fields: [{ name: 'Priority', value: 'High', color: '' }] }),
          project({ title: 'Ops', fields: [{ name: 'Priority', value: 'Urgent', color: '' }] }),
        ],
      }),
    })

    expect(fieldPriority(both)).toBe(0)
  })

  it('ignores the other fields, such as Size, and is null without a Priority field', () => {
    const sized = item({
      kind: 'issue',
      details: details({ projects: [project({ fields: [{ name: 'Size', value: 'P1', color: '' }] })] }),
    })

    expect(fieldPriority(sized)).toBeNull()
    expect(fieldPriority(item({ details: details() })), 'a pull request has none').toBeNull()
    expect(fieldPriority(item({ details: null }))).toBeNull()
  })
})

describe('sortByPriority', () => {
  it('ranks whose move each card is, most pressing first', () => {
    const items = [1, 2, 3, 4, 5, 6].map((id) => item({ id }))
    const by = edges({ 1: 'waiting', 2: 'agent', 3: 'ready', 4: 'yours', 5: 'blocked', 6: 'urgent' })

    expect(ids(sortByPriority(items, 'move', by))).toEqual([6, 5, 4, 3, 2, 1])
  })

  it('keeps the order it was given among cards alike', () => {
    const items = [3, 1, 2].map((id) => item({ id }))

    expect(ids(sortByPriority(items, 'move', edges({})))).toEqual([3, 1, 2])
    expect(ids(sortByPriority(items, 'labels', edges({})))).toEqual([3, 1, 2])
    expect(ids(sortByPriority(items, 'field', edges({})))).toEqual([3, 1, 2])
  })

  it('ranks by labels, then by whose move for ties, with the unlabelled last', () => {
    const items = [labelled(1, 'bug'), labelled(2, 'P2'), labelled(3, 'P1'), labelled(4, 'priority: medium')]
    const by = edges({ 1: 'urgent', 2: 'waiting', 4: 'blocked' })

    expect(ids(sortByPriority(items, 'labels', by))).toEqual([3, 4, 2, 1])
  })

  it('ranks by the Priority field, putting pull requests, which have none, after', () => {
    const issue = (id: number, value: string) =>
      item({
        id,
        kind: 'issue',
        details: details({ projects: [project({ fields: [{ name: 'Priority', value, color: '' }] })] }),
      })
    const pr = item({ id: 9, kind: 'pr', details: details() })
    const items = [pr, issue(1, 'Low'), issue(2, 'Urgent'), issue(3, 'Low')]

    expect(ids(sortByPriority(items, 'field', edges({ 9: 'urgent', 3: 'yours' })))).toEqual([2, 3, 1, 9])
  })

  it('leaves the items it was given as they were', () => {
    const items = [item({ id: 1 }), item({ id: 2 })]

    sortByPriority(items, 'move', edges({ 2: 'urgent' }))

    expect(ids(items)).toEqual([1, 2])
  })
})

describe('edgeRanks', () => {
  it('orders the edges as the card guide does, set-aside last', () => {
    const order = (Object.keys(edgeRanks) as Edge[]).sort((a, b) => edgeRanks[a] - edgeRanks[b])

    expect(order).toEqual(['urgent', 'blocked', 'yours', 'ready', 'agent', 'waiting', 'none'])
  })
})

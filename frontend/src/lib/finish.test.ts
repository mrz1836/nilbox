import { describe, expect, it } from 'vitest'

import { item, leftToFinish, list, snapshot } from '../test/fixtures'
import { cardRepo, opensWords } from './finish'
import { filterInbox } from './inboxFilter'
import { sortByRepo } from './nameOrder'
import { triageInbox } from './triage'

const card = leftToFinish('release')

describe('a card left to finish its security advisory', () => {
  it('is the public repository’s, as every other card is its own’s', () => {
    expect(cardRepo(card)).toBe('acme-org/example-repo')
    expect(
      cardRepo(item({ repo: 'acme-org/example-repo-ghsa-2c3f-4g5h-6j7m', advisoryRepo: 'acme-org/example-repo' })),
    ).toBe('acme-org/example-repo-ghsa-2c3f-4g5h-6j7m')
    expect([card, item(), item({ kind: 'issue' })].map(opensWords)).toEqual([
      'Finish its advisory',
      'Review it',
      'Read it',
    ])
  })

  it('is found by the public repository, its org, and the advisory’s ID', () => {
    const inbox = triageInbox(snapshot({ yours: list([card, item({ id: 2, repo: 'other-org/zebra' })]) }), new Date())
    const found = (query: string) => filterInbox(inbox, query, 'octo-user')?.lists.yours.inbox.map((it) => it.id) ?? []

    expect(found('repo:acme-org/example-repo')).toEqual([90])
    expect(found('org:acme-org')).toEqual([90])
    expect(found('GHSA-2c3f')).toEqual([90])
    expect(found('repo:other-org/zebra')).toEqual([2])
  })

  it('sorts among the public repository’s cards', () => {
    const cards = [item({ id: 3, repo: 'acme-org/zebra' }), card, item({ id: 1, repo: 'acme-org/alpha' })]

    expect(sortByRepo(cards).map((it) => it.id)).toEqual([1, 90, 3])
  })
})

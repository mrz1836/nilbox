import { describe, expect, it } from 'vitest'

import type { InboxItem } from '../platform'
import { details, item, list, snapshot } from '../test/fixtures'
import {
  awaitsAuthor,
  lastNudge,
  nudgeable,
  nudgeDue,
  nudgeWords,
  quietSince,
  quietWords,
  waitingAuthors,
  waitingItems,
  waitingOn,
} from './nudge'

// waiting is someone else's pull request the user requested changes on, last active at
// 09:00 on June 15th, not pushed to since.
function waiting(overrides: Partial<InboxItem> = {}): InboxItem {
  return item({
    author: 'contributor-a',
    assigned: true,
    updatedAt: '2026-06-15T09:00:00Z',
    details: details({ viewerVerdict: 'changes', pushedSinceReview: false }),
    ...overrides,
  })
}

// at is a time on June 15th or later, by its ISO text.
const at = (iso: string) => new Date(iso)

describe('awaitsAuthor', () => {
  it('is a pull request someone else opened that waits on the changes the user requested', () => {
    expect(awaitsAuthor(waiting())).toBe(true)
  })

  it.each([
    ['the user’s own', { authored: true }],
    ['an issue', { kind: 'issue' as const }],
    ['one that asks for the user’s review', { reviewRequest: 'you' as const }],
    ['one pushed to since', { details: details({ viewerVerdict: 'changes', pushedSinceReview: true }) }],
    ['one the user approved', { details: details({ viewerVerdict: 'approved' }) }],
    ['one whose details are unread', { details: null }],
  ])('is not %s', (_, overrides: Partial<InboxItem>) => {
    expect(awaitsAuthor(waiting(overrides))).toBe(false)
  })

  it('leaves a bot’s pull request waiting, but nudges no bot', () => {
    expect(awaitsAuthor(waiting({ authorIsBot: true }))).toBe(true)
    expect(nudgeable(waiting({ authorIsBot: true }))).toBe(false)
    expect(nudgeable(waiting())).toBe(true)
  })
})

describe('quietSince', () => {
  it('is the later of the last activity and the nudge', () => {
    expect(quietSince(waiting())).toBe('2026-06-15T09:00:00Z')
    expect(quietSince(waiting({ nudgedAt: '2026-06-16T09:00:00Z' }))).toBe('2026-06-16T09:00:00Z')
    expect(quietSince(waiting({ nudgedAt: '2026-06-14T09:00:00Z' }))).toBe('2026-06-15T09:00:00Z')
  })
})

describe('nudgeDue', () => {
  it('is due once the author has been quiet for the threshold, not a minute before', () => {
    expect(nudgeDue(waiting(), at('2026-06-16T08:59:00Z'), 24)).toBe(false)
    expect(nudgeDue(waiting(), at('2026-06-16T09:00:00Z'), 24)).toBe(true)
  })

  it('waits again from a nudge', () => {
    const nudged = waiting({ nudgedAt: '2026-06-16T09:00:00Z' })

    expect(nudgeDue(nudged, at('2026-06-16T10:00:00Z'), 24)).toBe(false)
    expect(nudgeDue(nudged, at('2026-06-17T09:00:00Z'), 24)).toBe(true)
  })

  it('is never due while Off, for a bot, or for what waits on no author', () => {
    const late = at('2026-07-15T09:00:00Z')

    expect(nudgeDue(waiting(), late, 0)).toBe(false)
    expect(nudgeDue(waiting({ authorIsBot: true }), late, 24)).toBe(false)
    expect(nudgeDue(waiting({ authored: true }), late, 24)).toBe(false)
  })
})

describe('the words', () => {
  it('say how long it has been quiet, or since the nudge', () => {
    expect(quietWords(waiting(), at('2026-06-17T09:00:00Z'))).toBe('quiet for 2d')
    expect(quietWords(waiting({ nudgedAt: '2026-06-17T04:00:00Z' }), at('2026-06-17T09:00:00Z'))).toBe(
      'you nudged them 5h ago',
    )
    expect(quietWords(waiting({ nudgedAt: '2026-06-17T09:00:00Z' }), at('2026-06-17T09:00:10Z'))).toBe(
      'you nudged them just now',
    )
  })

  it('are a card’s only once a nudge is due, or the user nudged', () => {
    expect(nudgeWords(waiting(), at('2026-06-15T15:00:00Z'), 24)).toBe('')
    expect(nudgeWords(waiting(), at('2026-06-17T09:00:00Z'), 24)).toBe('quiet for 2d')
    expect(nudgeWords(waiting(), at('2026-06-17T09:00:00Z'), 0)).toBe('')
    expect(nudgeWords(waiting({ nudgedAt: '2026-06-17T04:00:00Z' }), at('2026-06-17T09:00:00Z'), 0)).toBe(
      'you nudged them 5h ago',
    )
    expect(nudgeWords(waiting({ authored: true }), at('2026-06-17T09:00:00Z'), 24)).toBe('')
  })
})

describe('where a nudge went', () => {
  it('says so after the nudge, but for a comment on GitHub', () => {
    const now = at('2026-06-17T09:00:00Z')

    expect(quietWords(waiting({ nudgedAt: '2026-06-17T04:00:00Z', nudgedVia: 'slack' }), now)).toBe(
      'you nudged them on Slack 5h ago',
    )
    expect(quietWords(waiting({ nudgedAt: '2026-06-17T04:00:00Z', nudgedVia: 'email' }), now)).toBe(
      'you nudged them by email 5h ago',
    )
    expect(quietWords(waiting({ nudgedAt: '2026-06-17T04:00:00Z', nudgedVia: 'github' }), now)).toBe(
      'you nudged them 5h ago',
    )
  })
})

describe('who is waited on', () => {
  // The inbox: two of octo-b's pull requests (one snoozed, in Review requested), one of
  // octo-a's, and what waits on no one: octo-a's dismissed one, one in a muted repository,
  // one pushed to since, a bot's, and the user's own.
  const b1 = waiting({
    id: 1,
    author: 'octo-b',
    repo: 'acme-org/zeta-repo',
    number: 3,
    updatedAt: '2026-06-16T09:00:00Z',
  })
  const b2 = waiting({
    id: 2,
    author: 'Octo-B',
    repo: 'acme-org/alpha-repo',
    number: 9,
    snoozedUntil: '2026-06-20T09:00:00Z',
  })
  const a1 = waiting({ id: 3, author: 'octo-a', nudgedAt: '2026-06-16T09:00:00Z', nudgedVia: 'slack' })
  const shown = snapshot({
    reviewRequested: list([b2]),
    yours: list([
      b1,
      a1,
      waiting({ id: 4, author: 'octo-a', dismissedAt: '2026-06-16T09:00:00Z' }),
      waiting({ id: 5, author: 'octo-a', repoRule: 'muted' }),
      waiting({ id: 6, author: 'octo-a', details: details({ viewerVerdict: 'changes', pushedSinceReview: true }) }),
      waiting({ id: 7, author: 'renovate', authorIsBot: true }),
      waiting({ id: 8, authored: true }),
    ]),
  })

  it('lists the pull requests a nudge can ask about, snoozed ones too, by repository', () => {
    expect(waitingItems(shown).map((i) => i.id)).toEqual([2, 3, 1])
    expect(waitingItems(null)).toEqual([])
    expect(waitingOn(shown, 'OCTO-B').map((i) => i.id)).toEqual([2, 1])
  })

  it('groups them by person, the most first, named as their latest spells it, with the latest nudge', () => {
    expect(waitingAuthors(shown)).toEqual([
      { author: 'octo-b', items: [b2, b1], last: { at: '', via: '' } },
      { author: 'octo-a', items: [a1], last: { at: '2026-06-16T09:00:00Z', via: 'slack' } },
    ])
  })

  it('finds the latest nudge among them', () => {
    expect(
      lastNudge([
        waiting({ nudgedAt: '2026-06-16T09:00:00Z', nudgedVia: 'github' }),
        waiting({ nudgedAt: '2026-06-17T09:00:00Z', nudgedVia: 'email' }),
        waiting(),
      ]),
    ).toEqual({ at: '2026-06-17T09:00:00Z', via: 'email' })
  })
})

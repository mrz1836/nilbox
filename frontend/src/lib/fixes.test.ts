import { describe, expect, it } from 'vitest'

import { brand } from '../generated/brand'
import type { FixItem, FixPass, ReviewAction } from '../platform'
import { agentSession, fixPass, offer, ratedFixPass, yourReview } from '../test/fixtures'
import {
  checklistMessage,
  agentSummary,
  fixApproves,
  fixedInDescription,
  fixGroups,
  fixKey,
  fixNext,
  fixNotes,
  fixOf,
  fixTitle,
  fixTone,
  fixWords,
  itemFixes,
  itemParts,
  noFixes,
  noticeWords,
  reviewedSince,
  reviewNotes,
  sessionFix,
  verdictAction,
} from './fixes'

// told is what the author was told once the comment posted and the checklist is in the
// description.
const told = { state: 'told' as const, commentUrl: 'https://github.com/x', inBody: true, problem: '' }

// unratedPass is a pass done as a list from before the ratings leaves it: one issue fixed and
// pushed, one left for the author unrated.
function unratedPass(overrides: Partial<FixPass> = {}): FixPass {
  const items: FixItem[] = [
    { text: 'Nil map write in `cache.Put`', done: true, commit: '1a2b3c4', forAuthor: false, severity: '' },
    {
      text: 'Rename the API — for the author: it breaks callers',
      done: false,
      commit: '',
      forAuthor: true,
      severity: '',
    },
  ]

  return fixPass({ items, fixed: 1, total: 2, forAuthor: 1, notice: told, canTell: false, ...overrides })
}

describe('itemFixes', () => {
  it('keeps each pull request’s newest pass, by repository and number', () => {
    const newest = fixPass({ sessionId: 's2', fixed: 2 })
    const older = fixPass({ sessionId: 's1' })
    const other = fixPass({ sessionId: 's3', repo: 'Acme-Org/Example-Repo', number: 8 })

    const fixes = itemFixes([newest, older, other])

    expect(fixes.size).toBe(2)
    expect(fixOf(fixes, 'acme-org/example-repo', 7)).toBe(newest)
    expect(fixOf(fixes, 'acme-org/example-repo', 8)).toBe(other)
    expect(fixKey('Acme-Org/Example-Repo', 8)).toBe(fixKey('acme-org/example-repo', 8))
  })

  it('holds none before the passes load', () => {
    expect(itemFixes(undefined)).toBe(noFixes)
    expect(itemFixes([])).toBe(noFixes)
  })
})

describe('fixWords', () => {
  it.each([
    ['one fixed of three', fixPass(), 'Fixed 1 of 3'],
    ['none fixed yet', fixPass({ fixed: 0 }), '3 issues'],
    ['one issue', fixPass({ fixed: 0, total: 1 }), '1 issue'],
    ['nothing to fix', fixPass({ fixed: 0, total: 0, items: [], nothing: true }), 'Nothing to fix'],
    ['no list yet', fixPass({ listed: false, fixed: 0, total: 0, items: [] }), ''],
  ])('%s', (_name, pass, want) => {
    expect(fixWords(pass)).toBe(want)
  })

  it('says nothing of no pass', () => {
    expect(fixWords(undefined)).toBe('')
  })
})

describe('sessionFix', () => {
  it('finds the pass a session started, or carries on', () => {
    const fixes = itemFixes([fixPass({ followId: 'resumed' })])

    expect(sessionFix(fixes, agentSession())).toBe(fixes.get(fixKey('acme-org/example-repo', 7)))
    expect(sessionFix(fixes, agentSession({ id: 'resumed' }))).toBeDefined()
    expect(sessionFix(fixes, agentSession({ id: 'another' })), 'another session on the pull request').toBeUndefined()
    expect(sessionFix(fixes, agentSession({ kind: 'issue' })), 'an issue has none').toBeUndefined()
    expect(sessionFix(fixes, null)).toBeUndefined()
  })
})

describe('fixTitle', () => {
  it('lists each issue, ticked once fixed, and whether the fixes are pushed', () => {
    expect(fixTitle(fixPass())).toBe(
      [
        'Fixed 1 of 3',
        '✓ Nil map write in `cache.Put`',
        '○ No test for the empty key',
        '○ Rename the API — for the author: it breaks callers',
        'The fixes are pushed.',
      ].join('\n'),
    )
    expect(fixTitle(fixPass({ pushed: false }))).toContain('The fixes aren’t pushed yet.')
    expect(fixTitle(fixPass({ fixed: 0, pushed: false }))).not.toContain('pushed')
  })

  it('marks how the agent rated what it left, and the review it recommends once the fixes are pushed', () => {
    const title = fixTitle(ratedFixPass('request_changes'))

    expect(title).toContain('○ Rename the API — for the author: it breaks callers (blocking)')
    expect(title).toContain('○ Split the cache file — for the author: a follow-up (minor)')
    expect(title.endsWith('The fixes are pushed.\nRecommended: Request changes.')).toBe(true)
    expect(fixTitle(ratedFixPass('approve', { pushed: false }))).not.toContain('Recommended')
  })
})

describe('fixTone', () => {
  it('colors a pass by where it stands and what it recommends', () => {
    expect(fixTone(fixPass()), 'an issue still to fix').toBe('accent')
    expect(fixTone(ratedFixPass('approve', { pushed: false })), 'fixes not on GitHub').toBe('accent')
    expect(fixTone(ratedFixPass('approve_with_notes'))).toBe('success')
    expect(fixTone(ratedFixPass('request_changes'))).toBe('warning')
    expect(
      fixTone(unratedPass({ items: unratedPass().items.slice(1), fixed: 0, total: 1, pushed: false })),
      'all left for the author, none fixed, so nothing to push',
    ).toBe('success')
    expect(fixTone(fixPass({ nothing: true, items: [], total: 0, fixed: 0, forAuthor: 0 }))).toBe('muted')
  })
})

describe('fixedInDescription', () => {
  it('holds for a pass that fixed something, pushed it, and has its checklist in the description', () => {
    expect(fixedInDescription(fixPass({ notice: told }))).toBe(true)
    expect(fixedInDescription(fixPass()), 'no checklist in the description').toBe(false)
    expect(fixedInDescription(fixPass({ notice: told, pushed: false }))).toBe(false)
    expect(fixedInDescription(fixPass({ notice: told, fixed: 0 }))).toBe(false)
    expect(fixedInDescription(undefined)).toBe(false)
  })
})

describe('noticeWords', () => {
  it('says what the author was told on GitHub, and nothing before', () => {
    const toldIn = (inBody: boolean) => fixPass({ notice: { state: 'told', commentUrl: '', inBody, problem: '' } })

    expect(noticeWords(fixPass())).toBe('')
    expect(noticeWords(toldIn(true))).toBe('Told the author · checklist in the description')
    expect(noticeWords(toldIn(false))).toBe('Told the author')
    expect(noticeWords(fixPass({ notice: { state: 'stopped', commentUrl: '', inBody: false, problem: '' } }))).toMatch(
      /no longer updated/,
    )
  })
})

describe('itemParts and fixGroups', () => {
  it('splits what is wrong from why it was left for the author', () => {
    expect(itemParts('Rename the API — for the author: it breaks callers')).toEqual({
      what: 'Rename the API',
      why: 'it breaks callers',
    })
    expect(itemParts('Rename the API — for the author')).toEqual({ what: 'Rename the API', why: '' })
    expect(itemParts('Nil map write')).toEqual({ what: 'Nil map write', why: '' })
  })

  it('groups what was left for the author by its rating, then what is still to fix, then what was fixed', () => {
    const rated = fixGroups(ratedFixPass('request_changes'))
    const unrated = fixGroups(fixPass())

    expect([
      rated.blocking.length,
      rated.minor.length,
      rated.unrated.length,
      rated.open.length,
      rated.fixed.length,
    ]).toEqual([1, 1, 0, 0, 2])
    expect([unrated.unrated.length, unrated.open.length, unrated.fixed.length]).toEqual([1, 1, 1])
  })
})

describe('reviewNotes', () => {
  it('lists what blocks the merge for a request for changes, then the rest as not blocking', () => {
    expect(reviewNotes(ratedFixPass('request_changes', { notice: told }), 'request_changes')).toBe(
      [
        'I fixed 2 things here on the branch myself, ticked at the end of the description.',
        '',
        'Blocking:',
        '',
        '- Rename the API: it breaks callers',
        '',
        'Not blocking:',
        '',
        '- Split the cache file: a follow-up',
      ].join('\n'),
    )
  })

  it('notes what is left as small things for an approval, saying what was fixed unless the reply does', () => {
    expect(reviewNotes(ratedFixPass('approve_with_notes', { notice: told }), 'approve_with_notes')).toBe(
      'One small thing for later, not blocking:\n\n- Split the cache file: a follow-up',
    )
    expect(reviewNotes(ratedFixPass('approve_with_notes'), 'approve_with_notes')).toBe(
      'I fixed 2 things here on the branch myself.\n\nOne small thing for later, not blocking:\n\n- Split the cache file: a follow-up',
    )
    expect(reviewNotes(ratedFixPass('approve', { notice: told }), 'approve'), 'the reply says it all').toBe('')
  })

  it('lists what was left unrated as the user chose it', () => {
    expect(reviewNotes(unratedPass(), 'request_changes')).toBe(
      'I fixed 1 thing here on the branch myself, ticked at the end of the description.\n\nBlocking:\n\n- Rename the API: it breaks callers',
    )
    const another: FixItem = {
      text: 'Pick a cache size — for the author: a product call',
      done: false,
      commit: '',
      forAuthor: true,
      severity: '',
    }

    expect(
      reviewNotes(
        unratedPass({ items: [...unratedPass().items, another], total: 3, forAuthor: 2 }),
        'approve_with_notes',
      ),
    ).toBe(
      'A few small things for later, none of them blocking:\n\n- Rename the API: it breaks callers\n- Pick a cache size: a product call',
    )
  })
})

describe('verdictAction', () => {
  const offers = [
    offer({ action: 'approve_merge' }),
    offer(),
    offer({ action: 'request_changes' }),
    offer({ action: 'comment' }),
  ]

  it('approves plainly, never merging too, and requests changes', () => {
    expect(verdictAction('approve_with_notes', offers)).toBe('approve')
    expect(verdictAction('approve', offers)).toBe('approve')
    expect(verdictAction('request_changes', offers)).toBe('request_changes')
  })

  it('offers nothing the sheet doesn’t', () => {
    const own: ReviewAction[] = ['comment', 'approve_merge']
    const only = own.map((action) => offer({ action }))

    expect(verdictAction('approve', only), 'an approval that merges is no plain one').toBe('')
    expect(verdictAction('request_changes', [offer({ action: 'request_changes', enabled: false })])).toBe('')
    expect(verdictAction('approve', [offer({ enabled: false })])).toBe('')
  })
})

describe('fixApproves', () => {
  it('reports a finished pass that recommends approving, with notes or not', () => {
    expect(fixApproves(ratedFixPass('approve'))).toBe(true)
    expect(fixApproves(ratedFixPass('approve_with_notes'))).toBe(true)
    expect(fixApproves(ratedFixPass('', { verdict: '' })), 'unrated: an approval with notes first').toBe(true)
    expect(fixApproves(ratedFixPass('request_changes'))).toBe(false)
    expect(fixApproves(fixPass({ listed: false })), 'no list yet').toBe(false)
    expect(fixApproves(ratedFixPass('approve', { pushed: false })), 'its fixes aren’t on GitHub').toBe(false)
    expect(fixApproves(undefined)).toBe(false)
  })
})

describe('reviewedSince', () => {
  it('is the user’s review when they left it after the pass started', () => {
    const pass = fixPass({ launchedAt: '2026-06-15T09:00:00Z' })

    expect(reviewedSince(yourReview({ state: 'APPROVED', at: '2026-06-15T10:00:00Z' }), pass)).toBe('APPROVED')
    expect(reviewedSince(yourReview({ at: '2026-06-15T08:00:00Z' }), pass), 'before the pass').toBe('')
    expect(reviewedSince(yourReview({ at: '' }), pass)).toBe('')
    expect(reviewedSince(null, pass)).toBe('')
  })
})

describe('fixNext', () => {
  it('offers to tell the author while the agent works, until told', () => {
    const listing = fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0 })

    expect(fixNext(listing, true, 'Claude')).toEqual({
      lead: '',
      words: 'Claude is reviewing this pull request, to fix what it finds.',
      tone: 'accent',
      action: 'tell',
      reviews: [],
    })
    expect(fixNext(fixPass(), true, 'Claude').words).toBe('Claude is fixing what it found: fixed 1 of 3 so far.')
    expect(
      fixNext(fixPass({ items: [], fixed: 0, total: 0, forAuthor: 0, nothing: true }), true, 'Claude').words,
      'never fixing what it found when it found nothing',
    ).toBe('Claude found nothing to fix, and is finishing up.')
    expect(fixNext(fixPass({ notice: told }), true, 'Claude').action).toBe('')
    expect(fixNext(fixPass({ canTell: false }), true, 'Claude').action).toBe('')
  })

  it('recommends the review the agent’s ratings call for, once it is done', () => {
    expect(fixNext(ratedFixPass('approve'), false, 'Claude')).toEqual({
      lead: 'Recommended: Approve.',
      words: 'Fixed 2 of 2 and pushed.',
      tone: 'success',
      action: '',
      reviews: ['approve'],
    })
    expect(fixNext(ratedFixPass('approve_with_notes'), false, 'Claude')).toMatchObject({
      lead: 'Recommended: Approve with notes.',
      words: 'Fixed 2 of 3 and pushed. The issue left for the author is minor.',
      reviews: ['approve_with_notes'],
    })
    expect(fixNext(ratedFixPass('request_changes'), false, 'Claude')).toMatchObject({
      lead: 'Recommended: Request changes.',
      words: 'Fixed 2 of 4 and pushed. One issue left for the author blocks the merge.',
      tone: 'warning',
      reviews: ['request_changes'],
    })

    const nothing = fixPass({ nothing: true, items: [], fixed: 0, total: 0, forAuthor: 0, verdict: 'approve' })

    expect(fixNext(nothing, false, 'Claude')).toMatchObject({
      lead: 'Recommended: Approve.',
      words: 'Claude found nothing to fix.',
    })
  })

  it('counts several issues left the same way', () => {
    const minor = ratedFixPass('approve_with_notes').items[2]
    const blocking = ratedFixPass('request_changes').items[2]

    if (minor === undefined || blocking === undefined) {
      throw new Error('the fixture holds an issue left for the author')
    }

    expect(
      fixNext(ratedFixPass('approve_with_notes', { items: [minor, minor], fixed: 0, total: 2 }), false, 'Claude').words,
    ).toBe('2 issues, none fixed. The 2 issues left for the author are minor.')
    expect(
      fixNext(ratedFixPass('request_changes', { items: [blocking, blocking], fixed: 0, total: 2 }), false, 'Claude')
        .words,
    ).toBe('2 issues, none fixed. 2 issues left for the author block the merge.')
  })

  it('leaves what the agent didn’t rate to the user, offering both reviews', () => {
    expect(fixNext(unratedPass(), false, 'Claude')).toEqual({
      lead: '',
      words:
        'Fixed 1 of 2 and pushed. 1 issue is left for the author, unrated: approve and note it, or ask for changes.',
      tone: 'accent',
      action: '',
      reviews: ['approve_with_notes', 'request_changes'],
    })

    const someRated = ratedFixPass('approve_with_notes', {
      items: [...ratedFixPass('approve_with_notes').items, ...unratedPass().items.slice(1)],
      total: 4,
      forAuthor: 2,
      verdict: '',
    })

    expect(fixNext(someRated, false, 'Claude').words).toContain('2 issues are left for the author, not all rated')
  })

  it('says so once the user reviewed after the pass', () => {
    expect(fixNext(ratedFixPass('approve'), false, 'Claude', 'APPROVED')).toEqual({
      lead: '',
      words: 'You approved it after the fix: nothing more to do here.',
      tone: 'success',
      action: '',
      reviews: [],
    })
    expect(fixNext(ratedFixPass('approve'), false, 'Claude', 'APPROVED', false, true)).toMatchObject({
      words: 'You approved it after the fix, but it isn’t merged yet.',
      tone: 'success',
    })
    expect(fixNext(ratedFixPass('request_changes'), false, 'Claude', 'CHANGES_REQUESTED')).toMatchObject({
      words: 'You asked for changes after the fix: it’s with the author now.',
      tone: 'muted',
    })
  })

  it('says what holds the pass up', () => {
    expect(fixNext(fixPass({ pushed: false }), false, 'Claude').tone).toBe('warning')
    expect(fixNext(fixPass({ listed: false }), false, 'Claude').tone).toBe('muted')
    expect(fixNext(fixPass(), false, 'Claude')).toMatchObject({
      words: 'Claude stopped with 1 issue still to fix: see its terminal.',
      tone: 'warning',
      action: 'tell',
      reviews: [],
    })
    expect(fixNext(fixPass({ notice: { ...told, inBody: false } }), false, 'Claude').action).toBe('checklist')
    expect(fixNext(fixPass({ canTell: false }), false, 'Claude').action).toBe('')
    expect(
      fixNext(fixPass({ notice: { state: '', commentUrl: '', inBody: false, problem: 'No.' } }), false, 'Claude'),
    ).toEqual({ lead: '', words: 'Couldn’t tell the author: No.', tone: 'warning', action: 'retry', reviews: [] })
  })
})

describe('fixNext once Your review starts on the review it recommends', () => {
  it('says what Your review sends', () => {
    expect(fixNext(ratedFixPass('approve'), false, 'Claude', '', true).words).toBe(
      'Fixed 2 of 2 and pushed. Your review is ready to send.',
    )
    expect(fixNext(ratedFixPass('approve_with_notes'), false, 'Claude', '', true).words).toBe(
      'Fixed 2 of 3 and pushed. The issue left for the author is minor: Your review approves, noting it.',
    )
    expect(fixNext(ratedFixPass('request_changes'), false, 'Claude', '', true).words).toBe(
      'Fixed 2 of 4 and pushed. One issue left for the author blocks the merge: Your review asks for changes, listing it.',
    )
    expect(fixNext(unratedPass(), false, 'Claude', '', true)).toMatchObject({
      words:
        'Fixed 1 of 2 and pushed. 1 issue is left for the author, unrated: Your review approves, noting it. ' +
        'Choose Request changes there if it blocks the merge.',
      reviews: ['approve_with_notes', 'request_changes'],
    })
  })
})

describe('checklistMessage', () => {
  it('tells the author it is approved, with what was fixed and what is open, above the checklist', () => {
    const pass = ratedFixPass('approve_with_notes', {
      text: '- [x] Nil map write (1a2b3c4)\n- [x] No test (5e6f7a8)\n- [ ] Split the cache file\n',
    })

    expect(checklistMessage(pass, 'octocat', false)).toBe(
      'Thanks for the work on this, @octocat, it’s approved. I fixed 2 things here on the branch myself ' +
        '(ticked below), and one is still open (unticked), for later.\n\n' +
        '- [x] Nil map write (1a2b3c4)\n- [x] No test (5e6f7a8)\n- [ ] Split the cache file',
    )
  })

  it('says only what was fixed when nothing is left', () => {
    expect(checklistMessage(ratedFixPass('approve', { text: '- [x] A\n- [x] B' }), 'octocat', false)).toBe(
      'Thanks for the work on this, @octocat, it’s approved. I fixed 2 things here on the branch myself, listed below.\n\n- [x] A\n- [x] B',
    )
  })

  it('says what is open when nothing was fixed', () => {
    const pass = ratedFixPass('approve_with_notes', {
      items: [{ text: 'Split it — for the author', done: false, commit: '', forAuthor: true, severity: 'minor' }],
      fixed: 0,
      text: '- [ ] Split it',
    })

    expect(checklistMessage(pass, 'octocat', false)).toBe(
      'Thanks for the work on this, @octocat, it’s approved. What I found is below: one thing is still open, for later.\n\n- [ ] Split it',
    )
  })

  it('names no bot, and offers nothing without a checklist', () => {
    expect(checklistMessage(ratedFixPass('approve', { text: '- [x] A' }), 'dependabot[bot]', true)).toBe(
      'Approved. I fixed 2 things here on the branch myself, listed below.\n\n- [x] A',
    )
    expect(checklistMessage(fixPass({ nothing: true }), 'octocat', false)).toBe('')
    expect(checklistMessage(fixPass({ listed: false }), 'octocat', false)).toBe('')
  })
})

describe('fixNotes', () => {
  it('adds what a pass left to the review an action sends, and nothing to any other', () => {
    const pass = ratedFixPass('request_changes', { notice: told })

    expect(fixNotes(pass, 'request_changes')).toBe(reviewNotes(pass, 'request_changes'))
    expect(fixNotes(pass, 'approve')).toBe(reviewNotes(pass, 'approve_with_notes'))
    expect(fixNotes(pass, 'approve_merge'), 'an approval that merges too').toBe(reviewNotes(pass, 'approve_with_notes'))
    expect(fixNotes(pass, 'comment')).toBe('')
    expect(fixNotes(pass, 'merge_now')).toBe('')
  })
})

describe('agentSummary', () => {
  const marker = `<!-- ${brand.slug}:fixes -->`

  it('leaves the marker and the list out of what the agent said', () => {
    const message = `Here is what I found.\n${marker}\n- [x] One (1a2b3c4)\n- [ ] Two\n\nI fixed one.\n\n**Left:** two.`

    expect(agentSummary(message)).toBe('Here is what I found.\n\nI fixed one.\n\n**Left:** two.')
    expect(agentSummary(`${marker}\n\`\`\`\n- [ ] One\n\`\`\`\nDone.`)).toBe('Done.')
    expect(agentSummary('  Just words.  ')).toBe('Just words.')
  })
})

import { describe, expect, it } from 'vitest'

import { brand } from '../generated/brand'
import { agentSession, fixPass } from '../test/fixtures'
import {
  agentSummary,
  authorNotes,
  fixedAndPushed,
  fixGroups,
  fixKey,
  fixNext,
  fixOf,
  fixTitle,
  fixWords,
  itemFixes,
  itemParts,
  noFixes,
  noticeWords,
  sessionFix,
} from './fixes'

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
})

describe('fixedAndPushed', () => {
  it('holds for a pass that fixed something and pushed it', () => {
    expect(fixedAndPushed(fixPass())).toBe(true)
    expect(fixedAndPushed(fixPass({ pushed: false }))).toBe(false)
    expect(fixedAndPushed(fixPass({ fixed: 0 }))).toBe(false)
    expect(fixedAndPushed(undefined)).toBe(false)
  })
})

describe('noticeWords', () => {
  it('says what the author was told on GitHub, and nothing before', () => {
    const told = (inBody: boolean) => fixPass({ notice: { state: 'told', commentUrl: '', inBody, problem: '' } })

    expect(noticeWords(fixPass())).toBe('')
    expect(noticeWords(told(true))).toBe('Told the author · checklist in the description')
    expect(noticeWords(told(false))).toBe('Told the author')
    expect(noticeWords(fixPass({ notice: { state: 'stopped', commentUrl: '', inBody: false, problem: '' } }))).toMatch(
      /no longer updated/,
    )
  })
})

describe('itemParts and authorNotes', () => {
  it('splits what is wrong from why it was left for the author', () => {
    expect(itemParts('Rename the API — for the author: it breaks callers')).toEqual({
      what: 'Rename the API',
      why: 'it breaks callers',
    })
    expect(itemParts('Rename the API — for the author')).toEqual({ what: 'Rename the API', why: '' })
    expect(itemParts('Nil map write')).toEqual({ what: 'Nil map write', why: '' })
  })

  it('groups the issues, and words those left for the author for a review', () => {
    const groups = fixGroups(fixPass())

    expect([groups.fixed.length, groups.forAuthor.length, groups.open.length]).toEqual([1, 1, 1])
    expect(authorNotes(fixPass())).toBe('One thing is left for you:\n\n- Rename the API: it breaks callers')
    expect(authorNotes(fixPass({ items: [] }))).toBe('')
  })
})

describe('fixNext', () => {
  const told = { state: 'told' as const, commentUrl: 'https://github.com/x', inBody: true, problem: '' }

  it('walks a pass from the review under way to the approval', () => {
    const listing = fixPass({ listed: false, items: [], fixed: 0, total: 0, forAuthor: 0 })

    expect(fixNext(listing, true, 'Claude')).toMatchObject({ tone: 'accent', action: 'tell' })
    expect(fixNext(fixPass({ fixed: 1 }), true, 'Claude').words).toBe(
      'Claude is fixing what it found: fixed 1 of 3 so far.',
    )
    expect(fixNext(fixPass(), false, 'Claude')).toMatchObject({ action: 'tell', tone: 'accent' })
    expect(fixNext(fixPass({ notice: told }), false, 'Claude')).toMatchObject({ action: 'checklist' })
    expect(fixNext(fixPass({ notice: told, canTell: false }), false, 'Claude')).toMatchObject({
      action: 'notes',
      tone: 'success',
    })
  })

  it('says what holds the pass up', () => {
    expect(fixNext(fixPass({ pushed: false, canTell: false }), false, 'Claude').tone).toBe('warning')
    expect(fixNext(fixPass({ listed: false, canTell: false }), false, 'Claude').tone).toBe('muted')
    expect(fixNext(fixPass({ nothing: true, items: [], canTell: false }), false, 'Claude').words).toBe(
      'Claude found nothing to fix. Next: approve, if you agree.',
    )
    expect(
      fixNext(fixPass({ notice: { state: '', commentUrl: '', inBody: false, problem: 'No.' } }), false, 'Claude'),
    ).toEqual({ words: 'Couldn’t tell the author: No.', tone: 'warning', action: 'retry' })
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

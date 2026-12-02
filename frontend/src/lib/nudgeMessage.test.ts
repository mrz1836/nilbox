import { describe, expect, it } from 'vitest'

import { contact, details, item } from '../test/fixtures'
import { emailMessage, greetingName, itemNotes, mailtoURL, refOf, slackMessage } from './nudgeMessage'

// first is a pull request waiting on its author, and second another of theirs with a merge
// conflict and two failing checks.
const first = item({
  number: 7,
  repo: 'acme-org/example-repo',
  title: 'Add the widget cache',
  url: 'https://github.com/acme-org/example-repo/pull/7',
  details: details({ viewerVerdict: 'changes' }),
})
const second = item({
  number: 12,
  repo: 'acme-org/other-repo',
  title: 'Cache the tokens',
  url: 'https://github.com/acme-org/other-repo/pull/12',
  details: details({
    viewerVerdict: 'changes',
    mergeable: 'CONFLICTING',
    checks: { state: 'FAILURE', passed: 1, failed: 2, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
  }),
})

describe('greetingName', () => {
  it('takes the first word of the name the user keeps, else of GitHub’s', () => {
    expect(greetingName(contact({ name: ' Ada  Lovelace ', githubName: 'Augusta King' }))).toBe('Ada')
    expect(greetingName(contact({ name: '', githubName: 'Augusta King' }))).toBe('Augusta')
    expect(greetingName(contact({ name: '', githubName: '' }))).toBe('')
    expect(greetingName(null)).toBe('')
  })
})

describe('itemNotes', () => {
  it('says what else the author can fix: a merge conflict and failing checks', () => {
    expect(itemNotes(first)).toEqual([])
    expect(itemNotes(second)).toEqual(['merge conflict', '2 failing checks'])
    expect(itemNotes(item({ details: null }))).toEqual([])
    expect(
      itemNotes(
        item({
          details: details({
            checks: {
              state: 'FAILURE',
              passed: 0,
              failed: 1,
              pending: 0,
              skipped: 0,
              awaiting: 0,
              awaitingOnGitHub: 0,
            },
          }),
        }),
      ),
    ).toEqual(['failing check'])
  })
})

describe('slackMessage', () => {
  it('asks about one pull request in a sentence, its link below', () => {
    expect(slackMessage('Ada', [first])).toBe(
      "Hi Ada, following up on example-repo #7, Add the widget cache. I requested some changes there, so it's " +
        'back with you. Could you take a look when you have a chance?\n' +
        'https://github.com/acme-org/example-repo/pull/7',
    )
  })

  it('says what else one pull request needs, and greets without a name', () => {
    expect(slackMessage('', [second])).toBe(
      "Hi, following up on other-repo #12, Cache the tokens. I requested some changes there, so it's back with " +
        'you. It also has a merge conflict and 2 failing checks. Could you take a look when you have a chance?\n' +
        'https://github.com/acme-org/other-repo/pull/12',
    )
  })

  it('lists several, each with its link and what else it needs', () => {
    expect(slackMessage('Ada', [first, second])).toBe(
      "Hi Ada, following up on these PRs where I requested changes. They're back with you:\n\n" +
        '• example-repo #7: Add the widget cache\n' +
        '  https://github.com/acme-org/example-repo/pull/7\n' +
        '• other-repo #12: Cache the tokens (merge conflict, 2 failing checks)\n' +
        '  https://github.com/acme-org/other-repo/pull/12\n\n' +
        'Could you take a look when you have a chance?',
    )
  })

  it('writes nothing for no pull request', () => {
    expect(slackMessage('Ada', [])).toBe('')
  })

  it('reads as a person wrote it: no emoji and no dashes standing in for punctuation', () => {
    for (const text of [slackMessage('Ada', [first]), slackMessage('Ada', [first, second])]) {
      expect(text).not.toMatch(/\p{Extended_Pictographic}/u)
      expect(text).not.toMatch(/[—–]/)
      expect(text).not.toContain('!')
    }
  })
})

describe('emailMessage', () => {
  it('names the one pull request in the subject, and signs off with thanks', () => {
    expect(emailMessage('Ada', [first])).toEqual({
      subject: 'Following up on example-repo #7',
      body:
        'Hi Ada,\n\n' +
        "Following up on example-repo #7, Add the widget cache. I requested some changes there, so it's back " +
        'with you. Could you take a look when you have a chance?\n\n' +
        'https://github.com/acme-org/example-repo/pull/7\n\nThanks',
    })
  })

  it('counts several in the subject, and lists them', () => {
    expect(emailMessage('', [first, second])).toEqual({
      subject: 'Following up on 2 PRs',
      body:
        'Hi,\n\n' +
        "Following up on these PRs where I requested changes. They're back with you:\n\n" +
        '- example-repo #7: Add the widget cache\n' +
        '  https://github.com/acme-org/example-repo/pull/7\n' +
        '- other-repo #12: Cache the tokens (merge conflict, 2 failing checks)\n' +
        '  https://github.com/acme-org/other-repo/pull/12\n\n' +
        'Could you take a look when you have a chance?\n\nThanks',
    })
    expect(emailMessage('Ada', [])).toEqual({ subject: '', body: '' })
  })
})

describe('mailtoURL', () => {
  it('encodes the subject and body as every mail app reads them, keeping the address readable', () => {
    expect(mailtoURL('ada@example.com', 'Following up on #7', 'Hi Ada,\n\nA & B?')).toBe(
      'mailto:ada@example.com?subject=Following%20up%20on%20%237&body=Hi%20Ada%2C%0D%0A%0D%0AA%20%26%20B%3F',
    )
  })
})

describe('refOf', () => {
  it('names a pull request by its repository without the owner', () => {
    expect(refOf(first)).toBe('example-repo #7')
  })
})

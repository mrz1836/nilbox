import { describe, expect, it } from 'vitest'

import { closingPull, details, item, list, snapshot } from '../test/fixtures'
import { cardLinks, linkIndex, linkName, linkWords, type CardLink } from './cardLinks'

// The issue #5 is closed by the listed pull request #8 and by #30 in another repository,
// which the inbox doesn't hold; #6 is closed by #8 too.
const pull = item({ id: 1, number: 8, title: 'Fix the flaky retry test' })
const issue = item({
  id: 2,
  kind: 'issue',
  number: 5,
  title: 'The retry test is flaky',
  details: details({
    closingPulls: [
      closingPull({ repo: 'ACME-org/Example-repo' }),
      closingPull({ repo: 'acme-org/other-repo', number: 30, merged: true, trusted: false }),
    ],
  }),
})
const other = item({ id: 3, kind: 'issue', number: 6, details: details({ closingPulls: [closingPull()] }) })

describe('cardLinks', () => {
  const index = linkIndex(snapshot({ reviewRequested: list([other]), yours: list([pull, issue, other]) }))

  it('links an issue to its closing pull requests, in GitHub’s order, held or not', () => {
    expect(cardLinks(issue, index)).toEqual<CardLink[]>([
      {
        kind: 'pr',
        repo: 'ACME-org/Example-repo',
        number: 8,
        title: 'Fix the flaky retry test',
        url: 'https://github.com/acme-org/example-repo/pull/8',
        id: 1,
        merged: false,
        draft: false,
        trusted: true,
        byBranch: false,
      },
      {
        kind: 'pr',
        repo: 'acme-org/other-repo',
        number: 30,
        title: 'Fix the flaky retry test',
        url: 'https://github.com/acme-org/example-repo/pull/8',
        id: 0,
        merged: true,
        draft: false,
        trusted: false,
        byBranch: false,
      },
    ])
  })

  it('links a pull request to the listed issues it closes, by number, each once', () => {
    expect(cardLinks(pull, index).map((l) => [l.kind, l.number, l.id])).toEqual([
      ['issue', 5, 2],
      ['issue', 6, 3],
    ])
  })

  it('links a pull request no listed issue names to nothing', () => {
    expect(cardLinks(item({ id: 9, number: 99 }), index)).toEqual([])
  })

  it('without the inbox, links an issue to GitHub alone and a pull request to nothing', () => {
    expect(cardLinks(issue, null).map((l) => l.id)).toEqual([0, 0])
    expect(cardLinks(pull, null)).toEqual([])
  })

  it('links nothing for an issue whose details aren’t read yet', () => {
    expect(cardLinks(item({ kind: 'issue', details: null }), index)).toEqual([])
  })
})

describe('cardLinks by an issue’s worktree branch', () => {
  // The issue #7 is linked to the listed pull request #12 by its worktree branch alone, as
  // GitHub links none into a branch other than the default; #5 still names #8 GitHub’s way.
  const fromBranch = item({ id: 4, number: 12, title: 'Upgrade the client', branch: 'worktree-issue-7' })
  const branchIssue = item({
    id: 5,
    kind: 'issue',
    number: 7,
    title: 'Investigate the client upgrade',
    details: details({
      closingPulls: [
        closingPull({
          number: 12,
          title: 'Upgrade the client',
          url: 'https://github.com/acme-org/example-repo/pull/12',
          linkedBy: 'branch',
        }),
      ],
    }),
  })
  const index = linkIndex(snapshot({ yours: list([pull, issue, fromBranch, branchIssue]) }))

  it('marks the issue’s link to the pull request as the branch’s, and both ends say so', () => {
    expect(cardLinks(branchIssue, index).map((l) => [l.kind, l.number, l.id, l.byBranch])).toEqual([
      ['pr', 12, 4, true],
    ])
    expect(cardLinks(fromBranch, index).map((l) => [l.kind, l.number, l.id, l.byBranch])).toEqual([
      ['issue', 7, 5, true],
    ])
  })

  it('keeps GitHub’s links GitHub’s', () => {
    expect(cardLinks(pull, index).map((l) => [l.number, l.byBranch])).toEqual([[5, false]])
  })
})

describe('linkName', () => {
  it.each([
    ['acme-org/example-repo', '#8'],
    ['Acme-Org/Example-Repo', '#8'],
    ['acme-org/other-repo', 'other-repo#8'],
    ['octo-org/tool', 'octo-org/tool#8'],
  ])('names a link in %s from acme-org/example-repo as %s', (repo, want) => {
    expect(linkName({ repo, number: 8 }, 'acme-org/example-repo')).toBe(want)
  })
})

describe('linkWords', () => {
  const [fix, foreign] = cardLinks(issue, null)

  it.each<[string, CardLink | undefined, string]>([
    ['an open fix', fix, 'Fix in progress: #8 Fix the flaky retry test'],
    [
      'an untrusted merged fix elsewhere',
      foreign,
      'Fix merged: other-repo#30 Fix the flaky retry test, from outside the project',
    ],
    [
      'a draft',
      fix === undefined ? undefined : { ...fix, draft: true },
      'Fix in progress: #8 Fix the flaky retry test (draft)',
    ],
    [
      'an issue a pull request closes',
      cardLinks(pull, linkIndex(snapshot({ yours: list([pull, issue]) })))[0],
      'Closes #5 The retry test is flaky once merged',
    ],
    [
      'an open fix from the issue’s worktree branch',
      fix === undefined ? undefined : { ...fix, byBranch: true },
      'Fix in progress: #8 Fix the flaky retry test, from this issue’s worktree branch',
    ],
    [
      'a merged fix from the issue’s worktree branch',
      fix === undefined ? undefined : { ...fix, byBranch: true, merged: true },
      'Fix merged: #8 Fix the flaky retry test, from this issue’s worktree branch; GitHub won’t close the issue',
    ],
    [
      'an untrusted fix from the issue’s worktree branch',
      foreign === undefined ? undefined : { ...foreign, byBranch: true, merged: false },
      'Fix in progress: other-repo#30 Fix the flaky retry test, from this issue’s worktree branch, from outside the project',
    ],
    [
      'an issue whose worktree branch a pull request was opened from',
      {
        kind: 'issue',
        repo: 'acme-org/example-repo',
        number: 7,
        title: 'Investigate the client upgrade',
        url: '',
        id: 5,
        merged: false,
        draft: false,
        trusted: true,
        byBranch: true,
      },
      'For #7 Investigate the client upgrade, from its worktree branch; GitHub won’t close it on merge',
    ],
  ])('says what %s is', (_name, link, want) => {
    expect(link === undefined ? '' : linkWords(link, 'acme-org/example-repo')).toBe(want)
  })
})

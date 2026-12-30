import { describe, expect, it } from 'vitest'

import type { SecurityRow } from '../platform'
import { blastRow, securityAlert, securityPackage, securityRow } from '../test/fixtures'
import type { SecurityAdvisory } from './securityTab'
import { narrowPackage, patchTo, sameVersion } from './securityPackage'

// advisory is an advisory of a package, ghsa, first fixed in patched, of alerts alerts.
function advisory(ghsa: string, patched: string, alerts = 1): SecurityAdvisory {
  return {
    ghsa,
    cves: [],
    severity: 'high',
    summary: `A flaw ${ghsa} fixes`,
    url: `https://github.com/advisories/${ghsa}`,
    patchedVersion: patched,
    alerts,
  }
}

// alertOf is alert number on repository name, of advisory ghsa.
function alertOf(name: string, number: number, ghsa: string) {
  return securityAlert({ key: `dependabot:acme-org/${name}#${String(number)}`, number, ghsa })
}

describe('patchTo', () => {
  // The cases of Go's TestABumpMovesToTheHighestPatchedVersion, which works the bump out
  // for every card: the window must never say another.
  it.each([
    { name: 'the highest by semantic versioning', patched: ['4.17.19', '4.17.21', '4.17.12'], to: '4.17.21' },
    { name: 'never by the text', patched: ['4.17.9', '4.17.10'], to: '4.17.10' },
    { name: 'a leading v aside, as written', patched: ['v0.31.0', '0.33.0', 'v0.17.0'], to: '0.33.0' },
    { name: 'one version spelled two ways is the first A to Z', patched: ['v1.2.3', '1.2.3'], to: '1.2.3' },
    { name: 'build metadata changes nothing', patched: ['1.2.3+build.1', '1.2.3'], to: '1.2.3' },
    { name: 'a pre-release past a release', patched: ['2.0.0-rc.1', '1.9.9'], to: '2.0.0-rc.1' },
    { name: 'a release past its pre-release', patched: ['2.0.0-rc.1', '2.0.0'], to: '2.0.0' },
    { name: 'pre-releases by their words', patched: ['2.0.0-beta', '2.0.0-rc1'], to: '2.0.0-rc1' },
    {
      name: 'a numbered pre-release below a word',
      patched: ['1.0.0-alpha.beta', '1.0.0-alpha.1'],
      to: '1.0.0-alpha.beta',
    },
    { name: 'pre-release numbers by their numbers', patched: ['1.0.0-rc.10', '1.0.0-rc.9'], to: '1.0.0-rc.10' },
    { name: 'a longer pre-release past its start', patched: ['1.0.0-alpha.1', '1.0.0-alpha'], to: '1.0.0-alpha.1' },
    { name: 'empty build metadata can’t be read', patched: ['1.2.3+', '1.0.0'], atLeast: ['1.0.0', '1.2.3+'] },
    {
      name: 'Go’s pseudo-versions by their times',
      patched: ['v0.0.0-20240101000000-abcdef123456', 'v0.0.0-20231201000000-123456abcdef'],
      to: 'v0.0.0-20240101000000-abcdef123456',
    },
    {
      name: 'a release past a pseudo-version of its base',
      patched: ['v0.0.0-20240101000000-abcdef123456', 'v0.1.0'],
      to: 'v0.1.0',
    },
    { name: 'a version semver can’t read is at least itself', patched: ['1.0.post1'], atLeast: ['1.0.post1'] },
    {
      name: 'any that can’t be read: the highest that reads, then each that doesn’t',
      patched: ['1.0.post1', '1.2.0', '0.9.0', '1.2.0', '2024.01.15'],
      atLeast: ['1.2.0', '1.0.post1', '2024.01.15'],
    },
    { name: 'a short version can’t be read', patched: ['1.2', '1.3.0'], atLeast: ['1.3.0', '1.2'] },
    {
      name: 'one version spelled with and without v is one',
      patched: ['v1.2.3', '1.2.3', '1.0.post1', 'v1.0.post1'],
      atLeast: ['1.2.3', '1.0.post1'],
    },
    {
      name: 'those that can’t be read in natural order',
      patched: ['1.10', '1.9', '1.9.post2', '1.9.post10', '2.0rc1'],
      atLeast: ['1.9', '1.9.post2', '1.9.post10', '1.10', '2.0rc1'],
    },
    { name: 'an advisory with no fix is left out', patched: ['', '4.17.21', ' '], to: '4.17.21' },
    { name: 'none patched is no fix', patched: ['', ''], noFix: true },
    { name: 'nothing at all is no fix', patched: [], noFix: true },
  ])('$name', ({ patched, to = '', atLeast = [], noFix = false }) => {
    expect(patchTo(patched)).toEqual({ to, atLeast, noFix })
  })
})

describe('sameVersion', () => {
  it('reads one version spelled two ways as one, and nothing as no version', () => {
    expect(sameVersion('v1.2.3', '1.2.3')).toBe(true)
    expect(sameVersion('1.2.3+build.1', '1.2.3')).toBe(true)
    expect(sameVersion('1.0.post1', '1.0.post1')).toBe(true)
    expect(sameVersion('4.17.12', '4.17.21')).toBe(false)
    expect(sameVersion('', '')).toBe(false)
  })
})

describe('narrowPackage', () => {
  const lodash = securityPackage({
    ecosystem: 'NPM',
    name: 'lodash',
    to: '4.17.21',
    advisories: [advisory('GHSA-bbbb-bbbb-bbbb', '4.17.21', 1), advisory('GHSA-aaaa-aaaa-aaaa', '4.17.12', 2)],
  })

  it('keeps the advisories of the rows’ alerts, each counted on them, and the bump that clears those', () => {
    // As Go's TestTheRepoOrderNarrowsAPackageCardToItsRow: example-api has the one fixed in
    // 4.17.12 alone.
    const api = securityRow({ name: 'example-api' }, [alertOf('example-api', 3, 'GHSA-aaaa-aaaa-aaaa')])
    const web = securityRow({ name: 'web-app' }, [
      alertOf('web-app', 1, 'GHSA-aaaa-aaaa-aaaa'),
      alertOf('web-app', 2, 'GHSA-bbbb-bbbb-bbbb'),
    ])

    expect(narrowPackage(lodash, [api])).toEqual({
      ...lodash,
      to: '4.17.12',
      advisories: [advisory('GHSA-aaaa-aaaa-aaaa', '4.17.12', 1)],
    })
    expect(narrowPackage(lodash, [web, api])).toEqual(lodash)
    expect(narrowPackage(null, [api])).toBeNull()
  })

  it('counts those no version fixes, and says no fix once none has one', () => {
    const pkg = securityPackage({
      ecosystem: 'NPM',
      name: 'lodash',
      unpatched: 1,
      advisories: [advisory('GHSA-bbbb-bbbb-bbbb', '4.17.21'), advisory('GHSA-nnnn-nnnn-nnnn', '')],
    })
    const none = narrowPackage(pkg, [securityRow({ name: 'web' }, [alertOf('web', 1, 'GHSA-nnnn-nnnn-nnnn')])])

    expect(none).toMatchObject({ to: '', atLeast: [], noFix: true, unpatched: 1 })
  })

  it('adds what the rows’ clones alone raise, with no alert of it, and the versions their go.mod files need', () => {
    const net = securityPackage({
      to: '0.33.0',
      advisories: [advisory('GHSA-2c6m-9xrv-q8fj', '0.31.0'), advisory('GHSA-r4d2-us00-xnet', '0.33.0', 0)],
    })
    const raised: SecurityRow = securityRow({
      raised: {
        key: 'dependabot:acme-org/example-repo@GHSA-r4d2-us00-xnet',
        advisories: ['GHSA-r4d2-us00-xnet'],
        tip: 'origin/main',
        current: true,
        alerts: 'enabled',
        requires: [
          {
            manifestPath: 'go.mod',
            module: 'golang.org/x/net',
            version: 'v0.30.0',
            indirect: false,
            vulnerableRange: '< 0.33.0',
            patchedVersion: '0.33.0',
          },
          {
            manifestPath: 'tools/go.mod',
            module: 'golang.org/x/other',
            version: 'v1.0.0',
            indirect: false,
            vulnerableRange: '< 9.0.0',
            patchedVersion: '9.0.0',
          },
        ],
      },
    })

    expect(narrowPackage(net, [raised])).toMatchObject({
      to: '0.33.0',
      advisories: [advisory('GHSA-2c6m-9xrv-q8fj', '0.31.0', 1), advisory('GHSA-r4d2-us00-xnet', '0.33.0', 0)],
    })
    expect(narrowPackage(net, [blastRow()]), 'a row the clones alone raise').toMatchObject({
      to: '0.31.0',
      advisories: [advisory('GHSA-2c6m-9xrv-q8fj', '0.31.0', 0)],
    })
  })

  it('counts a go.mod’s need only of a module that provides the package, never another major version’s', () => {
    const requiring = (module: string, patchedVersion: string): SecurityRow => {
      const base = blastRow()

      return {
        ...base,
        blast:
          base.blast === null
            ? null
            : {
                ...base.blast,
                advisories: ['GHSA-mmmm-mmmm-mmmm'],
                requires: base.blast.requires.map((q) => ({ ...q, module, patchedVersion })),
              },
      }
    }
    const pkgOf = (name: string) =>
      securityPackage({ name, to: '1.1.0', advisories: [advisory('GHSA-mmmm-mmmm-mmmm', '1.1.0', 0)] })

    expect(narrowPackage(pkgOf('example.com/mod/sub'), [requiring('example.com/mod', '1.2.0')])?.to).toBe('1.2.0')
    expect(narrowPackage(pkgOf('Example.com/Mod'), [requiring('example.com/mod', '1.2.0')])?.to).toBe('1.2.0')
    expect(narrowPackage(pkgOf('example.com/mod/v2/sub'), [requiring('example.com/mod', '1.2.0')])?.to).toBe('1.1.0')
    expect(narrowPackage(pkgOf('example.com/other'), [requiring('example.com/mod', '1.2.0')])?.to).toBe('1.1.0')
  })
})

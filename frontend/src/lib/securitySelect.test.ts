import { describe, expect, it } from 'vitest'

import type { SecurityUnit } from '../platform'
import { fixAlert, fixClone, fixPlan, fixUnit, securityRepoCard, securityUnit } from '../test/fixtures'
import {
  boxUnits,
  cardBox,
  clickTicks,
  doneEntries,
  entriesName,
  maxTargets,
  noSelection,
  noUnits,
  pickedIn,
  picksName,
  picksOf,
  picksWords,
  prunedSelection,
  rangeOf,
  triageBatches,
  triageEntries,
  untickableWhy,
  wholeTicked,
  withCard,
  withoutUnits,
  withUnit,
  type TriageEntry,
} from './securitySelect'

// dep is a Dependabot unit bumping pkg, to do unless over says.
function dep(pkg: string, over: Partial<SecurityUnit> = {}): SecurityUnit {
  return securityUnit({ key: `dependabot:npm:${pkg}:web/package.json`, label: pkg, package: pkg, ...over })
}

// secret is a leaked secret's unit, which no batch takes.
const secret = dep('token', {
  key: 'secret:1',
  kind: 'secret-scanning',
  batchable: false,
  alertCount: 1,
})

// The units of one repository: two to do, one Dependabot couldn't, one whose clone may be
// fixed (a batch may take it, its box doesn't tick it), one claimed by a batch, one with no
// fix released, and a leaked secret.
const units = [
  dep('lodash'),
  dep('qs', { alertCount: 3 }),
  dep('minimist', { state: 'dependabot-failed' }),
  dep('semver', { state: 'maybe-fixed' }),
  dep('axios', { state: 'fixing', claimedBy: 'sec-example-api-20261201', batchable: false }),
  dep('tar', { noFix: true, batchable: false }),
  secret,
]

const keys = (list: readonly SecurityUnit[]) => list.map((u) => u.key)

describe('select mode', () => {
  it('ticks with a card’s box every fix its ✦ Fix… would, never a secret, a claimed one, or one with no fix', () => {
    const card = securityRepoCard({}, units)

    expect(keys(boxUnits(units))).toEqual([
      'dependabot:npm:lodash:web/package.json',
      'dependabot:npm:qs:web/package.json',
      'dependabot:npm:minimist:web/package.json',
    ])

    const ticked = withCard(noSelection, card, true)

    expect([...(ticked.get(card.key) ?? [])]).toEqual(keys(boxUnits(units)))
    expect(cardBox(units, ticked.get(card.key) ?? noUnits)).toEqual({ checked: true, mixed: false, disabled: false })
    // Unticking it unticks every fix of it, a line's own tick too.
    const more = withUnit(ticked, card.key, 'dependabot:npm:semver:web/package.json', true)

    expect(withCard(more, card, false).has(card.key)).toBe(false)
    // Unticking a card nothing of which is ticked keeps the selection as it was.
    expect(withCard(more, securityRepoCard({ name: 'example-web' }), false)).toBe(more)
  })

  it('keeps a line’s own tick beside the box’s, and is partly ticked while some are', () => {
    const card = securityRepoCard({}, units)
    const one = withUnit(noSelection, card.key, 'dependabot:npm:qs:web/package.json', true)

    expect(cardBox(units, one.get(card.key) ?? noUnits)).toEqual({ checked: false, mixed: true, disabled: false })

    // A line the box doesn't tick (a clone that may be fixed) stays ticked when the box is.
    const maybe = withUnit(noSelection, card.key, 'dependabot:npm:semver:web/package.json', true)
    const all = withCard(maybe, card, true)

    expect(all.get(card.key)?.has('dependabot:npm:semver:web/package.json')).toBe(true)
    expect(cardBox(units, all.get(card.key) ?? noUnits).checked).toBe(true)

    // Unticking a line's last tick leaves the card out of the selection.
    expect(withUnit(one, card.key, 'dependabot:npm:qs:web/package.json', false).size).toBe(0)
  })

  it('has no box to tick on a card nothing of which a batch can take', () => {
    expect(cardBox([secret], noUnits)).toEqual({ checked: false, mixed: false, disabled: true })
    expect(withCard(noSelection, securityRepoCard({}, [secret]), true).size).toBe(0)
  })

  it('says why a line can’t be ticked', () => {
    expect(untickableWhy(secret)).toMatch(/fixed alone/)
    expect(untickableWhy(dep('tar', { noFix: true, batchable: false }))).toBe('No fix released yet')
    expect(untickableWhy(dep('axios', { claimedBy: 'sec-example-api-20261201', batchable: false }))).toBe(
      'In batch sec-example-api-20261201',
    )
    expect(untickableWhy(dep('axios', { state: 'fix-open', batchable: false }))).toBe('Already under way')
  })

  it('ticks a range of cards in the order drawn, either way, or the one when the first isn’t drawn', () => {
    const order = ['repo:a', 'repo:b', 'repo:c', 'repo:d']

    expect(rangeOf(order, 'repo:b', 'repo:d')).toEqual(['repo:b', 'repo:c', 'repo:d'])
    expect(rangeOf(order, 'repo:d', 'repo:a')).toEqual(order)
    expect(rangeOf(order, 'repo:gone', 'repo:c')).toEqual(['repo:c'])
  })

  it('counts what is ticked that a batch may still take, in Go’s order', () => {
    const api = securityRepoCard({}, units)
    const web = securityRepoCard({ name: 'example-web' }, [dep('lodash', { alertCount: 5 })])
    let selection = withCard(noSelection, web, true)

    selection = withCard(selection, api, true)
    selection = withUnit(selection, api.key, 'dependabot:npm:semver:web/package.json', true)

    // A fix a launch claimed since it was ticked no longer counts.
    const claimed = securityRepoCard({}, [
      ...units.slice(0, 3),
      dep('semver', { state: 'fixing', claimedBy: 'sec-example-api-20261207', batchable: false }),
    ])
    const picked = pickedIn([claimed, web], selection)

    expect(picked.map((p) => p.card.name)).toEqual(['example-api', 'example-web'])
    expect(keys(picked[0]?.units ?? [])).toEqual(keys(boxUnits(units)))
    expect(picksOf(picked)).toEqual({ repos: 2, fixes: 4, alerts: 2 + 3 + 2 + 5 })
    expect(picksWords(picksOf(picked))).toEqual({ strong: '2 repositories · 4 fixes', alerts: '12 alerts' })
    expect(picksName(picked)).toBe('4 fixes on 2 repositories')
    expect(picksName(picked.slice(1))).toBe('1 fix on acme-org/example-web')
    expect(pickedIn([claimed, web], noSelection)).toEqual([])
  })

  it('sets a repository ticked whole aside as one, and a partly ticked one fix by fix, its alerts by its plan', () => {
    const api = securityRepoCard({}, [
      dep('lodash'),
      dep('qs'),
      dep('minimist', { kind: 'secret-scanning', batchable: false }),
    ])
    const web = securityRepoCard({ name: 'example-web' }, [dep('lodash'), dep('qs')])
    let selection = withCard(noSelection, api, true)

    selection = withUnit(selection, web.key, 'dependabot:npm:lodash:web/package.json', true)

    const plan = fixPlan([
      fixUnit({
        key: 'dependabot:npm:lodash:web/package.json',
        alerts: [fixAlert(1), fixAlert(2)],
        clones: [fixClone('GHSA-clone-0001-0001')],
      }),
      fixUnit({ key: 'dependabot:npm:qs:web/package.json', alerts: [fixAlert(3)] }),
    ])
    const picked = pickedIn([api, web], selection)

    // example-api's every fix a batch may take is ticked (its secret can't be): whole.
    expect(picked.map(wholeTicked)).toEqual([true, false])
    expect(triageEntries(picked, new Map([[web.key, plan]]))).toEqual([
      {
        card: api.key,
        repo: 'acme-org/example-api',
        units: ['dependabot:npm:lodash:web/package.json', 'dependabot:npm:qs:web/package.json'],
        targets: [{ of: 'repo', key: 'acme-org/example-api' }],
      },
      {
        card: web.key,
        repo: 'acme-org/example-web',
        units: ['dependabot:npm:lodash:web/package.json'],
        targets: [
          { of: 'alert', key: 'dependabot:acme-org/example-api#1' },
          { of: 'alert', key: 'dependabot:acme-org/example-api#2' },
        ],
      },
    ])
    // A fix the clones alone raise has no alert to set aside.
    const clonesOnly = fixPlan([fixUnit({ key: 'dependabot:npm:lodash:web/package.json', alerts: [] })])

    expect(triageEntries(pickedIn([web], selection), new Map([[web.key, clonesOnly]]))).toEqual([])
  })

  it('sends at most 500 targets a call, a fix kept in one call when it fits, and unticks only what every call did', () => {
    const entry = (card: string, n: number, at = 0): TriageEntry => ({
      card,
      repo: `acme-org/${card}`,
      units: [`unit-${card}`],
      targets: Array.from({ length: n }, (_, i) => ({ of: 'alert' as const, key: `${card}#${String(at + i)}` })),
    })
    // Five repositories partly ticked, a fix of 112 alerts each, and a fix of 1,100 alerts.
    const entries = [...['a', 'b', 'c', 'd', 'e'].map((c) => entry(c, 112)), entry('big', 1100)]
    const batches = triageBatches(entries)

    expect(maxTargets).toBe(500)
    expect(batches.map((b) => b.targets.length)).toEqual([448, 500, 500, 212])
    expect(batches.map((b) => b.entries)).toEqual([[0, 1, 2, 3], [4, 5], [5], [5]])
    expect(batches.flatMap((b) => b.targets)).toEqual(entries.flatMap((e) => e.targets))
    // The second call refused: the first's four fixes are done, the rest not; the last
    // refused, the fix that spans the last three isn't done either.
    expect(doneEntries(entries, batches, 1).map((e) => e.card)).toEqual(['a', 'b', 'c', 'd'])
    expect(doneEntries(entries, batches, 3).map((e) => e.card)).toEqual(['a', 'b', 'c', 'd', 'e'])
    expect(doneEntries(entries, batches, 4)).toHaveLength(6)
    expect(entriesName(entries.slice(0, 1))).toBe('1 fix on acme-org/a')
    expect(entriesName(entries)).toBe('6 fixes on 6 repositories')
  })

  it('unticks what is done, keeping every other card’s ticks as they were', () => {
    const api = securityRepoCard({}, [dep('lodash'), dep('qs')])
    const web = securityRepoCard({ name: 'example-web' }, [dep('lodash')])
    const selection = withCard(withCard(noSelection, api, true), web, true)
    const done = withoutUnits(selection, [[api.key, ['dependabot:npm:lodash:web/package.json']]])

    expect([...(done.get(api.key) ?? [])]).toEqual(['dependabot:npm:qs:web/package.json'])
    expect(done.get(web.key)).toBe(selection.get(web.key))
    expect(withoutUnits(done, [[web.key, ['dependabot:npm:lodash:web/package.json']]]).has(web.key)).toBe(false)
    expect(withoutUnits(selection, [[api.key, ['dependabot:npm:gone:web/package.json']]])).toBe(selection)
  })

  it('drops the ticks of fixes no longer tickable, so none comes back ticked', () => {
    const api = securityRepoCard({}, [dep('lodash'), dep('qs')])
    const web = securityRepoCard({ name: 'example-web' }, [dep('lodash')])
    const selection = withCard(withCard(noSelection, api, true), web, true)
    // A launch claimed example-api's lodash, and example-web left Open.
    const claimed = securityRepoCard({}, [
      dep('lodash', { state: 'fixing', claimedBy: 'sec-example-api-20261207', batchable: false }),
      dep('qs'),
    ])
    const pruned = prunedSelection(selection, [claimed])

    expect([...pruned.keys()]).toEqual([api.key])
    expect([...(pruned.get(api.key) ?? [])]).toEqual(['dependabot:npm:qs:web/package.json'])
    // Were it released, it would come back unticked.
    expect(pickedIn([api], pruned)[0]?.units.map((u) => u.package)).toEqual(['qs'])
    expect(prunedSelection(selection, [api, web])).toBe(selection)
  })

  it('unticks a card on a click while any of it is ticked, and ticks it all while none is', () => {
    expect(clickTicks({ checked: false, mixed: false, disabled: false })).toBe(true)
    expect(clickTicks({ checked: true, mixed: false, disabled: false })).toBe(false)
    expect(clickTicks({ checked: false, mixed: true, disabled: false })).toBe(false)
  })
})

import { describe, expect, it } from 'vitest'

import type { SecurityUnit } from '../platform'
import { fixAlert, fixClone, fixPlan, fixUnit, securityRepoCard, securityUnit } from '../test/fixtures'
import {
  alertTargetsOf,
  boxUnits,
  cardBox,
  noSelection,
  noUnits,
  pickedIn,
  picksName,
  picksOf,
  picksWords,
  rangeOf,
  untickableWhy,
  withCard,
  withUnit,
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

  it('sets aside every alert of the fixes ticked, by each repository’s plan, never a clone’s row', () => {
    const api = securityRepoCard({}, [dep('lodash'), dep('qs')])
    const picked = pickedIn([api], withUnit(noSelection, api.key, 'dependabot:npm:lodash:web/package.json', true))
    const plan = fixPlan([
      fixUnit({
        key: 'dependabot:npm:lodash:web/package.json',
        alerts: [fixAlert(1), fixAlert(2)],
        clones: [fixClone('GHSA-clone-0001-0001')],
      }),
      fixUnit({ key: 'dependabot:npm:qs:web/package.json', alerts: [fixAlert(3)] }),
    ])

    expect(alertTargetsOf(picked, [plan])).toEqual([
      { of: 'alert', key: 'dependabot:acme-org/example-api#1' },
      { of: 'alert', key: 'dependabot:acme-org/example-api#2' },
    ])
  })
})

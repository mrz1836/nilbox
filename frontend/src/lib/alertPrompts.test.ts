import { describe, expect, it } from 'vitest'

import { prompt, securityAlert, securityCard, securityView, variables } from '../test/fixtures'
import {
  alertChoices,
  alertKindInfo,
  alertKindOfSlot,
  alertKinds,
  alertKindsText,
  coversAlert,
  variableHasNoValue,
} from './alertPrompts'

describe('alertPrompts', () => {
  it('names each kind of alert, and finds it by its default’s slot', () => {
    expect(alertKinds.map((k) => alertKindInfo[k].label)).toEqual(['Dependabot', 'Code scanning', 'Leaked secrets'])

    for (const kind of alertKinds) {
      expect(alertKindOfSlot(alertKindInfo[kind].slot)).toBe(kind)
    }

    expect(alertKindOfSlot('pr')).toBeNull()
    expect(alertKindOfSlot('approve')).toBeNull()
  })

  it('words kinds in a sentence, in the Security tab’s order', () => {
    expect(alertKindsText([])).toBe('')
    expect(alertKindsText(['secret-scanning'])).toBe('leaked secrets')
    expect(alertKindsText(['secret-scanning', 'dependabot'])).toBe('Dependabot alerts and leaked secrets')
    expect(alertKindsText(['secret-scanning', 'code-scanning', 'dependabot'])).toBe(
      'Dependabot alerts, code scanning alerts, and leaked secrets',
    )
  })

  it('says a prompt covers a kind of alert only when it is one for alerts that names it', () => {
    expect(coversAlert(prompt({ appliesTo: 'alert', alertKinds: ['dependabot'] }), 'dependabot')).toBe(true)
    expect(coversAlert(prompt({ appliesTo: 'alert', alertKinds: ['dependabot'] }), 'code-scanning')).toBe(false)
    expect(coversAlert(prompt({ appliesTo: 'any', alertKinds: ['dependabot'] }), 'dependabot')).toBe(false)
    expect(
      coversAlert(prompt({ appliesTo: 'alert', alertKinds: ['dependabot'], purpose: 'reply' }), 'dependabot'),
    ).toBe(false)
  })

  it('offers the open alerts of the kinds a prompt covers, set aside or not', () => {
    const view = securityView({
      dismissed: [
        securityCard({ key: 'secret-scanning:acme-org/web#2', kind: 'secret-scanning', title: 'GitHub token' }, [
          securityAlert({ key: 'secret-scanning:acme-org/web#2', number: 2 }),
        ]),
      ],
    })

    expect(alertChoices(view, ['dependabot', 'secret-scanning'])).toEqual([
      {
        key: 'dependabot:acme-org/example-repo#7',
        kind: 'dependabot',
        label: 'example-repo #7 · golang.org/x/net: Excessive memory use in an HTTP/2 server',
      },
      { key: 'secret-scanning:acme-org/web#2', kind: 'secret-scanning', label: 'example-repo #2 · GitHub token' },
    ])
    expect(alertChoices(view, ['code-scanning']).map((c) => c.key)).toEqual(['code-scanning:acme-org/example-repo#4'])
    expect(alertChoices(securityView({ enabled: false }), alertKinds)).toEqual([])
    expect(alertChoices(null, alertKinds)).toEqual([])
  })

  it('tells a variable a prompt for alerts never sees set', () => {
    const byName = new Map(variables().map((v) => [v.name, v]))
    const get = (name: string) => {
      const v = byName.get(name)

      if (v === undefined) {
        throw new Error(`no variable ${name}`)
      }

      return v
    }

    expect(variableHasNoValue(get('Title'), ['dependabot'])).toBe(true)
    expect(variableHasNoValue(get('Repo'), ['dependabot'])).toBe(false)
    expect(variableHasNoValue(get('Package'), ['dependabot'])).toBe(false)
    expect(variableHasNoValue(get('Package'), ['code-scanning'])).toBe(true)
    expect(variableHasNoValue(get('Package'), ['code-scanning', 'dependabot'])).toBe(false)
    expect(variableHasNoValue(get('AlertURL'), ['secret-scanning'])).toBe(false)
  })
})

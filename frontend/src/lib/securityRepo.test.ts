import { describe, expect, it } from 'vitest'

import { securityRepoCard, securityRepoView, securitySection, securityUnit, securityView } from '../test/fixtures'
import { listTabTitle } from './securityRepo'

describe('listTabTitle', () => {
  it('names a list’s repositories and the alerts they hold, as the strip counts them', () => {
    const api = securityRepoCard({}, [
      securityUnit({ alertCount: 3 }),
      securityUnit({ key: 'dependabot:npm:qs:web/package.json', label: 'qs', package: 'qs', alertCount: 3 }),
    ])
    const view = securityRepoView([api], {
      shown: { open: [securitySection({ repos: [api] })], snoozed: [], dismissed: [] },
    })

    expect(listTabTitle(view, 'open')).toBe('1 repository · 6 alerts')
    expect(listTabTitle(view, 'snoozed')).toBe('0 repositories · 0 alerts')
  })

  it('names a list’s cards by fix in the Fixes view', () => {
    const view = securityView()

    expect(listTabTitle(view, 'open')).toBe(
      view.open.length === 1 ? '1 card by fix' : `${String(view.open.length)} cards by fix`,
    )
  })
})

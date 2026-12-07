import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { SecurityView } from '../../platform'
import { renderAt } from '../../test/clock'
import { mixedSecurityView, repoLensOf, securityPosture, securityView } from '../../test/fixtures'
import { platform } from '../../test/platform'
import PostureStrip, { type SetFilter } from './PostureStrip'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// noCounts counts no alert of any severity.
const noCounts = { critical: 0, high: 0, medium: 0, low: 0 }

// showStrip draws the strip over view, filtered by query, writing through onSetFilter.
function showStrip(view: SecurityView = mixedSecurityView(), query = '', onSetFilter: SetFilter = vi.fn()) {
  renderAt(<PostureStrip view={view} query={query} onSetFilter={onSetFilter} />)

  return onSetFilter
}

// tiles are the severity tiles' buttons, in order.
function tiles(): HTMLElement[] {
  return within(screen.getByRole('group', { name: 'Filter by severity' })).getAllByRole('button')
}

// tile is the severity tile named name.
function tile(name: string): HTMLElement {
  return within(screen.getByRole('group', { name: 'Filter by severity' })).getByRole('button', {
    name: new RegExp(`^${name}:`),
  })
}

// chip is the kind chip named name.
function chip(name: string): HTMLElement {
  return within(screen.getByRole('group', { name: 'Filter by kind' })).getByRole('button', {
    name: new RegExp(`^${name}`),
  })
}

// facts is what the strip says of where the alerts in view stand.
function facts(): string {
  return [...document.querySelectorAll('[data-facts] :is(h3, p, li)')].map((e) => e.textContent).join(' | ')
}

describe('PostureStrip', () => {
  it('counts the open alerts by severity, each with the fixes that hold them, a leaked secret critical', () => {
    showStrip()

    expect(tiles().map((t) => t.getAttribute('aria-label'))).toEqual([
      'Critical: 2 alerts in 2 fixes, 1 leaked secret among them',
      'High: 3 alerts in 2 fixes',
      'Medium: 2 alerts in 2 fixes',
      'Low: 2 alerts in 2 fixes',
    ])
    expect(within(tile('Critical')).getByTitle(/^Includes 1 leaked secret/)).toHaveTextContent('in 2 fixes*')
    // Each tile's swatch is its step of the brand's severity ramp.
    expect(tiles().map((t) => t.querySelector('[aria-hidden="true"]')?.className.split(' ').at(-1))).toEqual([
      'bg-severity-critical',
      'bg-severity-high',
      'bg-severity-medium',
      'bg-severity-low',
    ])
    expect(tiles().every((t) => t.getAttribute('aria-pressed') === 'false')).toBe(true)
    expect(chip('Dependabot')).toHaveAccessibleName('Dependabot 5')
    expect(chip('Code scanning')).toHaveAccessibleName('Code scanning 3')
    expect(chip('Secrets')).toHaveAccessibleName('Secrets 1')
    expect(screen.getByRole('switch', { name: 'Runtime only' })).not.toBeChecked()
  })

  it('says where the alerts stand: how many fixes clear them, what is handled, the oldest critical', () => {
    showStrip()

    expect(facts()).toBe(
      [
        'Where you stand',
        '9 alerts · 6 fixes clear them',
        'Being handled: 1 fixing in a session · 3 pull requests open',
        'Oldest critical: 1mo (lodash in example-api)',
        'In 3 repositories · 4 cards by fix',
      ].join(' | '),
    )
  })

  it('says the same in either lens, under a filter too', () => {
    // said is what the strip over view says under query: its tiles, and its facts.
    const said = (view: SecurityView, query: string) => {
      const { unmount } = renderAt(<PostureStrip view={view} query={query} onSetFilter={vi.fn()} />)
      const out = { tiles: tiles().map((t) => t.getAttribute('aria-label')), facts: facts() }

      unmount()

      return out
    }

    for (const query of ['', 'repo:example-web', '-is:dev severity:critical,high', 'kind:code-scanning']) {
      expect(said(repoLensOf(mixedSecurityView()), query), `by repository, ${query}`).toEqual(
        said(mixedSecurityView(), query),
      )
    }
  })

  it('presses the tiles and switches the filter has on, and counts each tile whatever presses it', () => {
    showStrip(mixedSecurityView(), 'severity:critical,high -is:dev kind:dependabot')

    expect(tiles().map((t) => t.getAttribute('aria-pressed'))).toEqual(['true', 'true', 'false', 'false'])
    // Dependabot's runtime alerts, of each severity, pressed or not.
    expect(tiles().map((t) => t.getAttribute('aria-label'))).toEqual([
      'Critical: 1 alert in 1 fix',
      'High: 1 alert in 1 fix',
      'Medium: 2 alerts in 2 fixes',
      'Low: 0 alerts in 0 fixes',
    ])
    expect(screen.getByRole('switch', { name: 'Runtime only' })).toBeChecked()
    expect(chip('Dependabot')).toHaveAttribute('aria-pressed', 'true')
    expect(chip('Code scanning')).toHaveAttribute('aria-pressed', 'false')
    // The kinds count every kind's runtime alerts of the severities asked for.
    expect(chip('Code scanning')).toHaveAccessibleName('Code scanning 2')
    expect(facts()).toContain('2 alerts · 1 fix clears it')
  })

  it('fades the tiles a filter leaves out at once, never through a transition of their opacity', () => {
    // The app's WebKit runs an opacity transition as an animation of a layer of its own,
    // which holds back the frame that shows the filtered list (docs/performance/security-tab.md).
    showStrip(mixedSecurityView(), 'severity:critical')

    const faded = tiles().filter((t) => t.classList.contains('opacity-60'))
    // A transition of every property (Tailwind's bare transition) eases opacity too.
    const eases = (t: HTMLElement) =>
      [...t.classList].some(
        (c) =>
          c === 'transition' ||
          c === 'transition-all' ||
          c === 'transition-opacity' ||
          (c.startsWith('transition-[') && c.includes('opacity')),
      )

    expect(faded).toHaveLength(3)
    expect(tiles().filter(eases)).toEqual([])
  })

  it('toggles a tile’s severity, Runtime only’s -is:dev, and a chip’s kind', async () => {
    const onSetFilter = showStrip()

    await userEvent.click(tile('High'))
    await userEvent.click(screen.getByRole('switch', { name: 'Runtime only' }))
    await userEvent.click(chip('Secrets'))

    expect(onSetFilter).toHaveBeenNthCalledWith(1, 'severity', 'high')
    expect(onSetFilter).toHaveBeenNthCalledWith(2, 'is', 'dev', true)
    expect(onSetFilter).toHaveBeenNthCalledWith(3, 'kind', 'secret-scanning')
  })

  it('draws the last 30 days of every repository beside them, whatever the filter', async () => {
    showStrip(mixedSecurityView(), 'repo:example-web')

    const part = screen.getByRole('heading', { name: 'Last 30 days' }).parentElement as HTMLElement

    expect(await within(part).findByRole('img', { name: /10 opened, 12 closed$/ })).toBeInTheDocument()
    expect(platform.securityTrend).toHaveBeenCalledOnce()
  })

  it('says the fixes the clones alone raise when no alert is open', () => {
    showStrip(securityView({ posture: securityPosture({ alerts: 0, counts: noCounts, units: 1, fixes: noCounts }) }))

    expect(facts()).toContain('1 fix the clones raise')
  })

  it('says nothing is in view when the filter keeps none', () => {
    showStrip(mixedSecurityView(), 'no-such-thing')

    expect(facts()).toBe(
      [
        'Where you stand',
        'No alert in view',
        'Being handled: nothing yet',
        'Oldest critical: none',
        'In 0 repositories · 0 cards by fix',
      ].join(' | '),
    )
  })
})

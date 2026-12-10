import { describe, expect, it } from 'vitest'

import { brand } from '../generated/brand'
import { terminalLabel, terminalNote, terminals } from './terminals'

describe('terminalNote', () => {
  it('says what each terminal needs before the first launch, and nothing for Terminal.app', () => {
    expect(terminalNote('iterm2', true)).toBe(
      `Your first launch asks to let ${brand.name} control iTerm2. Choose Allow.`,
    )
    expect(terminalNote('warp', true)).toBe('Open Warp once and finish its welcome before your first launch.')
    expect(terminalNote('terminal', true)).toBe('')
    expect(terminalNote('pane', true)).toBe(
      `Each item opens as a pane in Pane, and ${brand.name} adds your clones to it. Runs open in your other terminal. Agents stop when Pane quits.`,
    )
  })

  it('promises to add clones to Pane only while Add clones to Pane is on', () => {
    expect(terminalNote('pane', false)).toBe(
      'Each item opens as a pane in Pane, for the clones you have added to it. Runs open in your other terminal. Agents stop when Pane quits.',
    )
    expect(terminalNote('pane', false)).not.toContain('adds your clones')
  })
})

describe('terminalLabel', () => {
  it('names each terminal app this build knows, whatever the fallback', () => {
    expect(terminalLabel('iterm2', '')).toBe('iTerm2')
    expect(terminalLabel('warp', 'your terminal')).toBe('Warp')
    expect(terminalLabel('terminal', 'your terminal')).toBe('Terminal')
    expect(terminalLabel('pane', 'your terminal')).toBe('Pane')
  })

  it.each<[string | null | undefined, string]>([
    [null, 'your terminal'],
    [undefined, 'your terminal'],
    ['no-such-terminal', 'no-such-terminal'],
    ['no-such-terminal', ''],
    ['warp-preview', ''],
    ['', ''],
    ['constructor', 'constructor'],
    ['toString', ''],
  ])('says the fallback for %j', (id, fallback) => {
    expect(terminalLabel(id, fallback)).toBe(fallback)
  })
})

describe('terminals', () => {
  it('offers iTerm2, Warp, Terminal, then Pane last', () => {
    expect(terminals.map((t) => t.label)).toEqual(['iTerm2', 'Warp', 'Terminal', 'Pane'])
  })
})

import type { AdvisoryState } from '../platform'
import type { Tone } from './tone'

// StateWords are how the window says where a security advisory stands.
export interface StateWords {
  words: string
  tone: Tone
}

// states word and tone each state of an advisory.
const states: Readonly<Record<AdvisoryState, StateWords>> = {
  '': { words: 'Not read yet', tone: 'muted' },
  triage: { words: 'Report, not accepted', tone: 'warning' },
  draft: { words: 'Draft, private', tone: 'info' },
  published: { words: 'Published', tone: 'success' },
  closed: { words: 'Closed', tone: 'muted' },
  withdrawn: { words: 'Withdrawn', tone: 'muted' },
}

// advisoryState words the state GitHub names, one it doesn't know as not read yet.
export function advisoryState(state: string): StateWords {
  return state in states ? states[state as AdvisoryState] : states['']
}

// advisoryOver reports an advisory that is done with, and with it its private fork.
export function advisoryOver(state: string): boolean {
  return state === 'published' || state === 'closed' || state === 'withdrawn'
}

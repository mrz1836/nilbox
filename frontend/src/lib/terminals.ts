import { brand } from '../generated/brand'
import type { TerminalID } from '../platform'

// NamedTerminal is a terminal app, not the runs terminal setting's empty value (automatic).
type NamedTerminal = Exclude<TerminalID, ''>

// terminalNames are the terminal apps a launch, or a run, can open in, by the names the
// apps go by.
export const terminalNames: Readonly<Record<NamedTerminal, string>> = {
  iterm2: 'iTerm2',
  warp: 'Warp',
  terminal: 'Terminal',
  pane: 'Pane',
}

// terminals lists them in the order Settings → Launching offers them, the order setup
// prefers them in. Pane comes last: only the user chooses it.
export const terminals: readonly { id: NamedTerminal; label: string }[] = [
  { id: 'iterm2', label: terminalNames.iterm2 },
  { id: 'warp', label: terminalNames.warp },
  { id: 'terminal', label: terminalNames.terminal },
  { id: 'pane', label: terminalNames.pane },
]

// terminalNote is what to do before the first launch in the terminal with id, as the setup
// and Settings → Launching say under the choice: allow iTerm2's Automation permission when
// macOS asks, and finish Warp's welcome, until which Warp drops every launch unseen; ''
// for Pane, how it works; '' for Terminal.app, which needs nothing.
export function terminalNote(id: TerminalID): string {
  switch (id) {
    case 'iterm2':
      return `Your first launch asks to let ${brand.name} control iTerm2. Choose Allow.`
    case 'warp':
      return 'Open Warp once and finish its welcome before your first launch.'
    case 'pane':
      return `Each item opens as a pane in Pane, and ${brand.name} adds your clones to it. Runs open in your other terminal. Agents stop when Pane quits.`
    default:
      return ''
  }
}

// isTerminal reports an id this build names: one of terminalNames' own keys.
function isTerminal(id: string): id is NamedTerminal {
  return Object.hasOwn(terminalNames, id)
}

// terminalLabel names the terminal app with id, as terminalNames does, or says fallback
// for an id this build doesn't know and for none at all (null, or undefined).
export function terminalLabel(id: string | null | undefined, fallback: string): string {
  return id !== null && id !== undefined && isTerminal(id) ? terminalNames[id] : fallback
}

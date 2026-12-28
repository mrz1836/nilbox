import { advisoryState } from '../../lib/advisories'
import { toneText } from '../../lib/tone'
import type { ForkClone } from '../../platform'
import { LockIcon } from '../icons'
import { verbButtonClass } from './layout'

export interface ForkClonesStripProps {
  clones: readonly ForkClone[]
  // disabled holds the button while a change, or a listing, runs.
  disabled: boolean
  onRemove: () => void
}

// ForkClonesStrip lists the clones of security advisories' private forks above the others,
// each with where its advisory stood when last read. One of them has no worktree once its
// fix is reviewed, so the page's list leaves it out just as it is ready to go.
export function ForkClonesStrip({ clones, disabled, onRemove }: ForkClonesStripProps) {
  if (clones.length === 0) {
    return null
  }

  return (
    <section
      aria-label="Private advisory clones"
      className="mx-1 flex items-start gap-2 rounded-lg border border-info/45 bg-info/5 px-3 py-2 text-body"
    >
      <LockIcon className="mt-1 size-3.5 shrink-0 text-info" />
      <div className="min-w-0 flex-1">
        <p className="text-muted">Cloned to fix a security advisory in private, and done with once it’s published:</p>
        <ul>
          {clones.map((c) => {
            const state = advisoryState(c.state)

            return (
              <li key={c.path} className="flex min-w-0 items-baseline gap-2">
                <span title={c.displayPath} className="min-w-0 truncate font-mono text-meta text-text">
                  {c.displayPath}
                </span>{' '}
                <span className={`shrink-0 text-xs ${toneText[state.tone]}`}>{state.words}</span>
              </li>
            )
          })}
        </ul>
      </div>
      <button type="button" disabled={disabled} onClick={onRemove} className={verbButtonClass}>
        Remove…
      </button>
    </section>
  )
}

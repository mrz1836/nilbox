import { useState } from 'react'

import { advisoryState } from '../../lib/advisories'
import { counted, joinList } from '../../lib/format'
import { megabytes } from '../../lib/tools'
import { useMutation } from '../../lib/useMutation'
import { useQuery } from '../../lib/useQuery'
import { judgeForkClones, removeForkClones, type ForkClone, type ForkCloneResult } from '../../platform'
import { ConfirmDialog } from '../ConfirmDialog'
import { ErrorText } from '../controls'
import { Spinner } from '../Spinner'
import { useTicks } from '../worktrees/BranchChoices'

export interface ForkClonesDialogProps {
  // fork keeps the dialog to the clones of that private fork, "owner/name", for its
  // advisory's panel; without it, the dialog lists every one.
  fork?: string | undefined
  // onClose puts the dialog away; removed reports that a clone went.
  onClose: (removed: boolean) => void
}

// cloneName is the clone's folder, which is what the user knows it by.
function cloneName(displayPath: string): string {
  return displayPath.split('/').at(-1) ?? displayPath
}

// leastBytes is the smallest size worth saying: under it, one decimal of a megabyte reads as
// nothing.
const leastBytes = 100_000

// sizeWords say what goes: how much disk it takes, when that was measured, and how many
// worktrees.
function sizeWords(clone: ForkClone): string {
  return [
    clone.bytes >= leastBytes && `${megabytes(clone.bytes)} MB`,
    clone.worktrees > 0 && counted(clone.worktrees, 'worktree', 'worktrees'),
  ]
    .filter((part) => part !== false)
    .join(' · ')
}

interface CloneRowProps {
  clone: ForkClone
  checked: boolean
  disabled: boolean
  onChange: (on: boolean) => void
}

// CloneRow is one clone: its box, folder, and size, the advisory it was made for and where
// that stands, and why it stays, or what would go with it.
function CloneRow({ clone, checked, disabled, onChange }: CloneRowProps) {
  const held = clone.blocked !== ''

  return (
    <li>
      <label
        className={`flex items-start gap-2.5 px-2.5 py-2 ${held ? 'cursor-default' : 'cursor-pointer hover:bg-raised'}`}
      >
        <input
          type="checkbox"
          checked={!held && checked}
          disabled={held || disabled}
          onChange={(e) => {
            onChange(e.target.checked)
          }}
          className="checkbox mt-0.5"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex items-baseline gap-2">
            <code
              title={clone.displayPath}
              className={`min-w-0 truncate font-mono text-body ${held ? 'text-muted' : 'text-text'}`}
            >
              {cloneName(clone.displayPath)}
            </code>{' '}
            <span className="ml-auto shrink-0 text-xs whitespace-nowrap tabular-nums">{sizeWords(clone)}</span>
          </span>
          <span className="text-xs">
            {clone.ghsa} in {clone.repo} · {advisoryState(clone.state).words}
          </span>
          {held && <span className="text-xs text-warning">{clone.blocked}</span>}
          {!held && clone.loses.length > 0 && (
            <span className="text-xs text-warning">Would go with it: {joinList(clone.loses)}.</span>
          )}
        </span>
      </label>
    </li>
  )
}

// Results says what became of each clone picked: those in the Trash, and why any stayed.
function Results({ results }: { results: readonly ForkCloneResult[] }) {
  return (
    <ul aria-label="Results" className="space-y-1.5">
      {results.map((r) => (
        <li key={r.path}>
          <code className="font-mono text-body break-all text-text">{cloneName(r.displayPath)}</code>{' '}
          {r.removed ? 'is in the Trash.' : <span className="text-warning">stayed. {r.reason}</span>}
        </li>
      ))}
    </ul>
  )
}

// ForkClonesDialog moves the clones of security advisories' private forks to the Trash, once
// the advisory is over. Opening it has the backend read each clone and its advisory: one
// that may go with nothing lost starts ticked, one that would take work with it says what and
// waits for the user's own tick, and one that has to stay says why. Then it says what became
// of each, and stays until the user puts it away.
export function ForkClonesDialog({ fork, onClose }: ForkClonesDialogProps) {
  const found = useQuery(() => judgeForkClones(), [])
  const remove = useMutation(removeForkClones)
  const ticks = useTicks()
  const [results, setResults] = useState<ForkCloneResult[] | null>(null)
  const clones = found.data?.filter((c) => fork === undefined || c.fork === fork)
  const chosen = (clones ?? []).filter((c) => c.blocked === '' && ticks.on(c.path, c.loses.length === 0))
  const removed = results?.some((r) => r.removed) === true

  const run = async () => {
    // What each would take with it was shown beside its tick, and is all it may take.
    const result = await remove.run(chosen.map((c) => ({ path: c.path, accepted: c.loses })))

    if (result.ok) {
      setResults(result.data)
    }
  }

  if (results !== null) {
    const close = () => {
      onClose(removed)
    }

    return (
      <ConfirmDialog
        key="results"
        title={removed ? 'Moved to the Trash' : 'Nothing was removed'}
        confirmLabel="Done"
        cancelLabel={null}
        tone="primary"
        size="wide"
        onConfirm={close}
        onCancel={close}
      >
        <Results results={results} />
      </ConfirmDialog>
    )
  }

  return (
    <ConfirmDialog
      key="choose"
      title="Remove private advisory clones?"
      confirmLabel={
        remove.pending
          ? 'Moving to the Trash…'
          : chosen.length === 0
            ? 'Move to the Trash'
            : `Move ${counted(chosen.length, 'clone', 'clones')} to the Trash`
      }
      confirmDisabled={chosen.length === 0}
      busy={remove.pending}
      size="wide"
      onConfirm={() => {
        void run()
      }}
      onCancel={() => {
        onClose(false)
      }}
    >
      {found.error !== '' ? (
        <p role="alert">Couldn’t check the clones: {found.error}</p>
      ) : clones === undefined ? (
        <p role="status" className="flex items-center gap-2.5">
          <Spinner className="size-4" />
          Checking that everything in them merged…
        </p>
      ) : clones.length === 0 ? (
        <p>No clone of a security advisory’s private fork is in your repository locations.</p>
      ) : (
        <>
          <p>
            Each was cloned to fix a security advisory in its private fork, and is done with once the advisory is. It
            goes to the Trash with its worktrees, so you can put it back until you empty it.
          </p>
          <ul
            aria-label="Clones"
            className="mt-3 max-h-[55vh] divide-y divide-border overflow-y-auto rounded-md border border-border"
          >
            {clones.map((c) => (
              <CloneRow
                key={c.path}
                clone={c}
                checked={ticks.on(c.path, c.loses.length === 0)}
                disabled={remove.pending}
                onChange={(on) => {
                  ticks.set([c.path], on)
                }}
              />
            ))}
          </ul>
          <ErrorText error={remove.error} className="mt-2" />
        </>
      )}
    </ConfirmDialog>
  )
}

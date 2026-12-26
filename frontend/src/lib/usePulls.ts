import { useState } from 'react'

import { getScriptRun, pullCloneBranch, type ManifestsClone } from '../platform'
import { attempt } from './call'
import { isLive } from './scriptRuns'
import { useOn } from './useOn'

// Pulls is the pulls started from the Deps page's rows.
export interface Pulls {
  // pull fast-forwards the branch a clone is on to origin's.
  pull: (clone: Pick<ManifestsClone, 'dir' | 'branch'>) => Promise<void>
  // pulling are the clones, by folder, whose pull is under way.
  pulling: ReadonlySet<string>
  // error is why the last pull couldn't start, or how it failed, or ''.
  error: string
}

// starting stands for a pull's run until it has an ID.
const starting = 0

// usePulls starts the pulls of Deps' rows, several clones' at once, and follows each until
// its run ends. What a pull changed reaches the page by itself: a "clones:updated" event
// follows its end (useManifests).
export function usePulls(): Pulls {
  // going is each clone's run, by folder, while its pull is under way.
  const [going, setGoing] = useState<ReadonlyMap<string, number>>(() => new Map())
  const [error, setError] = useState('')

  // follow sets a clone's run, or forgets it with null.
  const follow = (dir: string, run: number | null) => {
    setGoing((was) => {
      const next = new Map(was)

      if (run === null) {
        next.delete(dir)
      } else {
        next.set(dir, run)
      }

      return next
    })
  }

  // settle lets go of the pull run in the clone at dir once it has ended, and says how it
  // failed. A run that can't be read is let go of too, so no row stays on Pulling… for a run
  // no one can see.
  const settle = async (dir: string, run: number) => {
    const read = await attempt(getScriptRun(run))

    if (read.ok && isLive(read.data.status)) {
      return
    }

    follow(dir, null)

    if (read.ok && read.data.status !== 'succeeded') {
      setError(read.data.summary)
    }
  }

  // It listens from before a pull's run starts, so no end is missed.
  useOn(
    'scriptruns:updated',
    () => {
      for (const [dir, run] of going) {
        if (run !== starting) {
          void settle(dir, run)
        }
      }
    },
    going.size > 0,
  )

  const pull = async ({ dir, branch }: Pick<ManifestsClone, 'dir' | 'branch'>) => {
    setError('')
    follow(dir, starting)

    const started = await attempt(pullCloneBranch(dir, branch))

    if (!started.ok) {
      follow(dir, null)
      setError(started.error)

      return
    }

    // The run may have ended while it was only starting here, so it is read once now.
    follow(dir, started.data)
    await settle(dir, started.data)
  }

  return { pull, pulling: new Set(going.keys()), error }
}

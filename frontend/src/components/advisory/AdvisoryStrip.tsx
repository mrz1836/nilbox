import { useState } from 'react'

import { useOn } from '../../lib/useOn'
import { useQuery } from '../../lib/useQuery'
import { unfinishedAdvisories, type UnfinishedAdvisory } from '../../platform'
import { quietButtonClass } from '../controls'
import { LockIcon } from '../icons'
import { AdvisoryDialog } from './AdvisoryDialog'

// AdvisoryStrip lists, above the inbox, the security advisories whose fix merged and that
// aren't published yet: the pull request left the inbox with the merge, and three steps are
// left. Each opens its panel. It is nothing while there is none. It reads only what the app
// keeps, as it mounts and whenever the shell says one changed.
export function AdvisoryStrip({ confirmPosts }: { confirmPosts: boolean }) {
  const list = useQuery(() => unfinishedAdvisories(), [], { log: 'could not list the unfinished advisories' })
  const [open, setOpen] = useState<UnfinishedAdvisory | null>(null)

  useOn('advisories:updated', () => {
    void list.refetch()
  })

  const shown = list.data ?? []

  return (
    <>
      {shown.length > 0 && (
        <section
          aria-label="Security advisories to finish"
          className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-info/45 bg-info/5 px-3 py-2 text-sm"
        >
          <LockIcon className="size-3.5 shrink-0 text-info" />
          <ul className="flex min-w-0 flex-wrap gap-x-4 gap-y-1">
            {shown.map((a) => (
              <li key={a.fork}>
                <button
                  type="button"
                  title={`${a.ghsa} in ${a.repo}: its fix merged, and it isn’t published yet`}
                  onClick={() => {
                    setOpen(a)
                  }}
                  className={`${quietButtonClass} text-sm`}
                >
                  <span className="font-medium text-text">{a.repo.split('/').at(-1)}</span> · fix merged · {a.says}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {open !== null && (
        <AdvisoryDialog
          advisory={open}
          confirmPosts={confirmPosts}
          onClose={() => {
            setOpen(null)
          }}
        />
      )}
    </>
  )
}

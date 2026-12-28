import { useRef } from 'react'

import { useModalDialog } from '../../lib/useModalDialog'
import type { AfterMerge } from '../../platform'
import { buttonClass, modalClass } from '../controls'
import { AdvisoryPanel } from './AdvisoryPanel'

// LeftAdvisory is a security advisory left to finish, as its card names it: its private fork,
// "owner/name", the public repository it is for, its GHSA ID, and its page on GitHub.
export interface LeftAdvisory {
  fork: string
  repo: string
  ghsa: string
  url: string
}

export interface AdvisoryDialogProps {
  advisory: LeftAdvisory
  confirmPosts: boolean
  onClose: () => void
  // onRelease opens the app's release sheet of the repository (AdvisoryPanel).
  onRelease?: ((offer: AfterMerge) => void) | undefined
}

// AdvisoryDialog shows the panel of an advisory whose fix merged, whose pull request has no
// review sheet any more: its card opens it. It stays as the advisory is published, which takes
// the card away, so its last step, removing the fork's clone, is still there to do.
export function AdvisoryDialog({ advisory, confirmPosts, onClose, onRelease }: AdvisoryDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const closeRef = useRef<HTMLButtonElement>(null)
  const cancel = useModalDialog(dialogRef, onClose, () => closeRef.current)

  return (
    <dialog
      ref={dialogRef}
      aria-label={`${advisory.ghsa} in ${advisory.repo}`}
      onCancel={cancel}
      className={`${modalClass} max-h-[85vh] max-w-lg overflow-y-auto`}
    >
      <h2 className="mb-3 text-base font-semibold text-text">{advisory.repo}</h2>
      <AdvisoryPanel
        fork={advisory.fork}
        ghsa={advisory.ghsa}
        url={advisory.url}
        confirmPosts={confirmPosts}
        onRelease={onRelease}
      />
      <div className="mt-4 flex justify-end">
        <button ref={closeRef} type="button" onClick={onClose} className={buttonClass}>
          Close
        </button>
      </div>
    </dialog>
  )
}

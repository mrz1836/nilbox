import { useRef } from 'react'

import { useModalDialog } from '../../lib/useModalDialog'
import type { UnfinishedAdvisory } from '../../platform'
import { buttonClass, modalClass } from '../controls'
import { AdvisoryPanel } from './AdvisoryPanel'

export interface AdvisoryDialogProps {
  advisory: UnfinishedAdvisory
  confirmPosts: boolean
  onClose: () => void
}

// AdvisoryDialog shows the panel of an advisory whose fix merged, whose pull request, and so
// whose review sheet, left the inbox.
export function AdvisoryDialog({ advisory, confirmPosts, onClose }: AdvisoryDialogProps) {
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
        url={`https://github.com/${advisory.repo}/security/advisories/${advisory.ghsa}`}
        confirmPosts={confirmPosts}
      />
      <div className="mt-4 flex justify-end">
        <button ref={closeRef} type="button" onClick={onClose} className={buttonClass}>
          Close
        </button>
      </div>
    </dialog>
  )
}

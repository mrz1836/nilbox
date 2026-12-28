import { useState } from 'react'

import { severityLabels } from '../../lib/security'
import type { Advisory } from '../../platform'
import { ConfirmDialog } from '../ConfirmDialog'
import { Markdown } from '../Markdown'

export interface PublishDialogProps {
  advisory: Advisory
  // busy reports it on its way to GitHub, which takes a few seconds: the dialog stays, saying
  // so, until GitHub answers.
  busy: boolean
  onPublish: () => void
  onCancel: () => void
}

// PublishDialog asks before an advisory is made public, always, whatever Confirm before
// posting says: it shows what everyone will read, says what GitHub does with it, and waits
// for a tick that it can't be undone. Cancel, the safe choice it starts on, publishes nothing.
export function PublishDialog({ advisory, busy, onPublish, onCancel }: PublishDialogProps) {
  const [understood, setUnderstood] = useState(false)
  const severity =
    advisory.severity in severityLabels ? severityLabels[advisory.severity as keyof typeof severityLabels] : 'Not rated'

  return (
    <ConfirmDialog
      title={`Publish ${advisory.ghsa}?`}
      confirmLabel={busy ? 'Publishing…' : 'Publish'}
      confirmDisabled={!understood}
      busy={busy}
      size="wide"
      onConfirm={onPublish}
      onCancel={onCancel}
    >
      <p>
        Everyone can read this once you publish it, and GitHub warns the people who depend on the packages below. It
        also deletes the private fork, <span className="font-mono break-all text-text">{advisory.fork}</span>, with
        anything on it that was never merged.
      </p>
      <section
        aria-label="What becomes public"
        className="mt-3 max-h-72 space-y-3 overflow-y-auto rounded-md border border-border bg-raised p-3 text-xs"
      >
        <p className="text-sm font-semibold text-text">{advisory.summary}</p>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
          <dt>Severity</dt>
          <dd className="text-text">{severity}</dd>
          <dt>CVE</dt>
          <dd className="text-text">{advisory.cve === '' ? 'None' : advisory.cve}</dd>
          {advisory.packages.map((p) => (
            <div key={`${p.ecosystem}:${p.name}:${p.range}`} className="col-span-2 grid grid-cols-subgrid">
              <dt className="sr-only">Package</dt>
              <dd className="col-span-2 text-text">
                <span className="font-mono break-all">{p.name}</span> {p.range}, fixed in {p.patched}
              </dd>
            </div>
          ))}
        </dl>
        {advisory.description.trim() !== '' && <Markdown text={advisory.description} />}
      </section>
      <p className="mt-2 text-xs">Its credits become public too. Read them on GitHub first.</p>
      <label className="mt-3 flex items-start gap-2 text-text">
        <input
          type="checkbox"
          checked={understood}
          disabled={busy}
          onChange={(e) => {
            setUnderstood(e.target.checked)
          }}
          className="checkbox mt-0.5"
        />
        I’ve read it, and I understand this can’t be undone.
      </label>
      {busy && (
        <p role="status" className="mt-3 text-xs">
          Reading it from GitHub once more, then publishing it. This takes a few seconds.
        </p>
      )}
    </ConfirmDialog>
  )
}

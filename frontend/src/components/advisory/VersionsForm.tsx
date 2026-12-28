import { useState } from 'react'

import type { Advisory, AdvisoryPackage } from '../../platform'
import { buttonClass, fieldClass, quietButtonClass } from '../controls'

export interface VersionsFormProps {
  advisory: Advisory
  // busy reports the versions on their way to GitHub.
  busy: boolean
  onSet: (packages: AdvisoryPackage[]) => void
  onCancel: () => void
}

// VersionsForm edits the versions an advisory names for each package it affects: the range
// affected, and the first version with the fix. It starts from what the release since the
// merge suggests (Advisory.suggested), and changes nothing until Set versions.
export function VersionsForm({ advisory, busy, onSet, onCancel }: VersionsFormProps) {
  const [packages, setPackages] = useState<AdvisoryPackage[]>(advisory.suggested)

  const edit = (at: number, change: Partial<AdvisoryPackage>) => {
    setPackages((now) => now.map((p, i) => (i === at ? { ...p, ...change } : p)))
  }

  return (
    <form
      aria-label="Versions"
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        onSet(packages)
      }}
    >
      {advisory.release.tag !== '' && (
        <p className="text-muted">Filled in from {advisory.release.tag}, released since the fix merged. Check them.</p>
      )}
      {packages.map((p, i) => (
        <fieldset key={`${p.ecosystem}:${p.name}:${String(i)}`} disabled={busy} className="space-y-1.5">
          <legend className="font-mono break-all text-text">{p.name}</legend>
          <label className="flex items-center gap-2">
            <span className="w-14 shrink-0 text-muted">Affected</span>
            <input
              type="text"
              value={p.range}
              placeholder="< 1.4.2"
              onChange={(e) => {
                edit(i, { range: e.target.value })
              }}
              className={`${fieldClass} min-w-0 flex-1 font-mono`}
            />
          </label>
          <label className="flex items-center gap-2">
            <span className="w-14 shrink-0 text-muted">Fixed in</span>
            <input
              type="text"
              value={p.patched}
              placeholder="1.4.2"
              onChange={(e) => {
                edit(i, { patched: e.target.value })
              }}
              className={`${fieldClass} min-w-0 flex-1 font-mono`}
            />
          </label>
        </fieldset>
      ))}
      <div className="flex gap-2">
        <button
          type="submit"
          disabled={busy || packages.some((p) => p.range.trim() === '' || p.patched.trim() === '')}
          className={buttonClass}
        >
          {busy ? 'Setting…' : 'Set versions'}
        </button>
        <button type="button" disabled={busy} onClick={onCancel} className={quietButtonClass}>
          Cancel
        </button>
      </div>
    </form>
  )
}

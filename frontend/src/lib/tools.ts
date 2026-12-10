// The tools the app installs and updates (mage-x and go-pre-commit), as the window words
// an install: Settings → Integrations' cards and the tools' update notice alike.

import type { InstallProgress } from '../platform'

// megabytes is a number of bytes in megabytes, to one decimal, as Finder counts them.
export function megabytes(bytes: number): string {
  return (bytes / 1_000_000).toFixed(1)
}

// installProgressText is how far a running install has got: the download, in megabytes
// once its size is known, then the checksum, a trial run, and putting it in place; or the
// tool's own updater, binary, running.
export function installProgressText({ step, done, total }: InstallProgress, binary: string): string {
  switch (step) {
    case 'downloading':
      return total > 0 ? `Downloading… ${megabytes(done)} of ${megabytes(total)} MB` : 'Downloading…'
    case 'verifying':
      return 'Checking the checksum…'
    case 'trying':
      return 'Trying it…'
    case 'updating':
      return `${binary} is updating itself…`
    default:
      return 'Installing…'
  }
}

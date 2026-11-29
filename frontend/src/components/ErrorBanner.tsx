import type { ReactNode } from 'react'

import { XIcon } from './icons'

// BannerTone is a banner's color: a failure's, a warning's, or a quiet note's.
export type BannerTone = 'danger' | 'warning' | 'muted'

export interface ErrorBannerProps {
  // children is the message: what failed, and why when it is known.
  children: ReactNode
  // className places the banner, such as its margins.
  className?: string
  // onClose, when set, puts a button on the banner that closes it, named closeLabel
  // ("Close" by default).
  onClose?: (() => void) | undefined
  closeLabel?: string
  // tone colors the banner: danger (the default) for a failure, read out at once as an
  // alert; warning, or muted for a quiet note, read out politely as a status.
  tone?: BannerTone
}

// tones are each tone's border, text, and close button, spelled out in full so Tailwind
// finds them.
const tones: Readonly<Record<BannerTone, { box: string; close: string }>> = {
  danger: {
    box: 'border-danger text-danger',
    close: 'text-danger/80 hover:bg-danger/10 hover:text-danger',
  },
  warning: {
    box: 'border-warning text-warning',
    close: 'text-warning/80 hover:bg-warning/10 hover:text-warning',
  },
  muted: {
    box: 'border-border text-muted',
    close: 'text-muted hover:bg-raised hover:text-text',
  },
}

// ErrorBanner reports a failure that holds up a whole page, such as a listing that could
// not load. It is an alert, so assistive tech reads it out as soon as it shows; render it
// only while there is something to report. Given onClose, it has a button to close it,
// which the page keeps closed until what it says changes. In the warning or muted tone it
// is the page's notice of something the user may want to know but needn't act on now, read
// out politely, closed the same way.
export function ErrorBanner({
  children,
  className = '',
  onClose,
  closeLabel = 'Close',
  tone = 'danger',
}: ErrorBannerProps) {
  const t = tones[tone]

  return (
    <div
      role={tone === 'danger' ? 'alert' : 'status'}
      data-tone={tone}
      className={`flex items-start gap-3 rounded-md border px-3 py-2 text-sm ${t.box} ${className}`}
    >
      <div className="min-w-0 flex-1">{children}</div>
      {onClose !== undefined && (
        <button
          type="button"
          aria-label={closeLabel}
          title={closeLabel}
          onClick={onClose}
          className={`-my-1 -mr-1.5 flex size-7 shrink-0 items-center justify-center rounded-md transition-colors ${t.close}`}
        >
          <XIcon className="size-4" />
        </button>
      )}
    </div>
  )
}

import { useEffect, useRef, type ReactNode } from 'react'

// noticeLinkButtonClass is a quiet text button in a notice strip, such as What's new and
// Later, sized so the row lines up with the bordered buttons beside it.
export const noticeLinkButtonClass =
  'inline-flex items-center gap-1 rounded-md px-2 py-1.5 text-sm font-medium text-muted transition-colors hover:bg-raised hover:text-text [&>svg]:size-3.5'

export interface NoticeStripProps {
  // tone is offer for news (a calm border on the surface), and warning for a failure.
  tone: 'offer' | 'warning'
  icon: ReactNode
  children: ReactNode
  actions?: ReactNode
  // progress is how far a download has got, in percent, which runs along the strip's
  // foot, or null for none.
  progress?: number | null
  // focusFirst hands focus to the first button as the look appears, when nothing else has
  // it.
  focusFirst?: boolean
}

// NoticeStrip lays out one look of a strip under the toolbar, as the app's update banner
// and the tools' update notice show it: the icon, the words, and the buttons, in a row as
// tall as a button whatever it holds, so moving from one look to the next never moves the
// page; a failure's longer words wrap, and in a narrow window the buttons wrap under the
// words. A download's progress runs along its foot.
//
// focusFirst hands focus to the first button as the look appears, when nothing else has
// it: a restart that fails, or is refused, after the button or the dialog that started it
// went away, so a keyboard isn't left at the start of the page.
export function NoticeStrip({ tone, icon, children, actions, progress = null, focusFirst = false }: NoticeStripProps) {
  const toneClass = tone === 'warning' ? 'border-warning' : 'border-border bg-surface'
  const buttons = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const active = document.activeElement

    if (focusFirst && (active === null || active === document.body)) {
      buttons.current?.querySelector('button')?.focus()
    }
  }, [focusFirst])

  return (
    <div
      className={`relative mx-4 mt-4 flex flex-wrap items-start gap-x-2.5 overflow-hidden rounded-md border py-1.5 pr-1.5 pl-3 text-sm ${toneClass}`}
    >
      <span className="flex h-[2.125rem] shrink-0 items-center">{icon}</span>
      <p className="min-w-0 flex-[1_1_16rem] py-[0.4375rem] leading-5">{children}</p>
      {actions !== undefined && (
        <div ref={buttons} className="ml-auto flex min-h-[2.125rem] shrink-0 flex-wrap items-center justify-end gap-1">
          {actions}
        </div>
      )}
      {progress !== null && (
        <div
          role="progressbar"
          aria-label="Download"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={progress}
          className="absolute inset-x-0 bottom-0 h-0.5 bg-accent/14"
        >
          <div
            className="h-full bg-accent transition-[width] duration-300 ease-out motion-reduce:transition-none"
            style={{ width: `${String(progress)}%` }}
          />
        </div>
      )}
    </div>
  )
}

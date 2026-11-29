import type { ReactNode } from 'react'

export interface StepFooterProps {
  // children are the step's way back, if any, then its way on, the primary button, last.
  children: ReactNode
}

// StepFooter is the foot of a step of the setup, below a rule: Back at its start and the
// step's primary button (Continue, or Open my inbox at the end) at its end. It sits after
// the step's content, and stays at the bottom of the page while a step taller than the
// window scrolls under it, so the way on is always in view.
export function StepFooter({ children }: StepFooterProps) {
  return (
    <div
      data-step-footer
      className="sticky bottom-0 mt-10 flex w-full items-center justify-between gap-4 border-t border-border bg-background pt-5 pb-6"
    >
      {children}
    </div>
  )
}

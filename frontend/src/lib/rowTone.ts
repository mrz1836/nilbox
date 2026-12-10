// RowTone is how a notification's row stands out in a list: danger for something that went
// wrong (a failed run, a leaked secret), warning for something that wants a look (a
// security alert, a routine waiting on the user). Most rows have none.
export type RowTone = 'danger' | 'warning'

// rowToneClasses are what a tone gives a row: its icon in the hue, a faint wash of it
// behind the row, deeper under the pointer or the focus, and a thin bar of it at the row's
// leading edge, so a failure stands out in a long list while the title keeps its weight.
export const rowToneClasses: Readonly<Record<RowTone, { icon: string; row: string; bar: string }>> = {
  danger: {
    icon: 'text-danger',
    row: 'bg-danger/6 hover:bg-danger/12 focus-visible:bg-danger/12',
    bar: 'bg-danger',
  },
  warning: {
    icon: 'text-warning',
    row: 'bg-warning/6 hover:bg-warning/12 focus-visible:bg-warning/12',
    bar: 'bg-warning',
  },
}

// rowSurfaceClass is a row's background as the pointer or the focus finds it: tone's wash,
// or, with none, the plain raised fill.
export function rowSurfaceClass(tone: RowTone | null): string {
  return tone === null ? 'hover:bg-raised focus-visible:bg-raised' : rowToneClasses[tone].row
}

// rowToneBarClass is the class of the thin bar of tone at a row's leading edge, for a row
// positioned relative. The bar is drawn only, never read: the row's words say what went
// wrong.
export function rowToneBarClass(tone: RowTone): string {
  return `pointer-events-none absolute inset-y-1.5 left-0 w-0.5 rounded-full ${rowToneClasses[tone].bar}`
}

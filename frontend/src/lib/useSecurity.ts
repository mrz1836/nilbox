import { useRef, useState } from 'react'

import { logFailure } from './call'
import { useOn } from './useOn'
import { useQuery } from './useQuery'
import {
  securityCards,
  securityCardsIfChanged,
  securityRelated,
  securityStatus,
  setSecurityLens,
  type SecurityChipInfo,
  type SecurityProgress,
  type SecurityStatus,
  type SecurityView,
} from '../platform'

// SecurityState is the Security tab as the whole window shares it (Labs): its view, null
// until read and while the switch is off, which the tab's badge counts and the tab shows;
// how its sweep stands; and setView, which takes the view a triage or a change of order
// answered with, so the tab shows it at once.
export interface SecurityState {
  view: SecurityView | null
  status: SecurityStatus | null
  // sweeping reports a sweep reading now, as the status says or a security:progress heard
  // since the status was last read does (a timed sweep starts with no update), and progress
  // how far it has got: the newer of the last progress heard and the status's, or null while
  // none reads or before it first says.
  sweeping: boolean
  progress: SecurityProgress | null
  error: string
  setView: (view: SecurityView) => void
  // setStatus shows status, as a call that changed it answered.
  setStatus: (status: SecurityStatus) => void
  reload: () => void
}

// useSecurity reads the Security tab's view and status while on, Security alerts (beta)
// as the settings say, and again each time Go says the tab changed (security:updated):
// after a sweep, a triage, or the switch. Its cards are read again too as the inbox, the
// agent sessions, and Autopilot change, which decide what is happening about each alert
// (a fix's session at work or done, its pull request in the inbox, a routine on it), as
// the menu bar's Security group reads them again; that read asks GitHub nothing, and Go
// sends the cards again only when they changed (readCards). While a
// sweep runs, it follows how far it has got (security:progress), from the status's progress
// for a window opened meanwhile, as the Deps page follows a read of the clones. A
// security:updated during a sweep (a triage, a change of the pinned repositories) keeps
// where it stands; the status read after the one that follows the sweep says it ended.
// Off, it reads nothing and holds nothing.
export function useSecurity(on: boolean): SecurityState {
  const cards = useQuery(() => securityCardsByFix(), [], { enabled: on, log: cardsLog })
  const status = useQuery(() => securityStatus(), [], { enabled: on, log: 'could not read the Security tab’s sweep' })
  // heard is the last progress heard, numbered in the order heard, null before any.
  const [heard, setHeard] = useState<Heard | null>(null)
  // read is the status as last answered, with the number of the last progress heard by
  // then: one heard later is newer than what the status says.
  const [read, setRead] = useState<{ data: SecurityStatus | undefined; after: number }>({
    data: undefined,
    after: 0,
  })
  // asked numbers the reads an event started, so the last one's answer alone is shown, and
  // none a view taken since (setView) would undo.
  const asked = useRef(0)
  // readCards reads the cards again as an event asks: only if they changed since the view
  // the tab holds, by its version, so an unchanged tab is neither sent nor drawn again, and
  // nothing renders while the read is under way; a whole read while it holds none.
  const readCards = () => {
    const version = cards.data?.version ?? ''

    if (version === '') {
      void cards.refetch()

      return
    }

    asked.current += 1

    const n = asked.current

    logFailure(
      securityCardsIfChanged(version).then(({ view }) => (view === null ? null : byFix(view))),
      cardsLog,
      (view) => {
        if (view !== null && n === asked.current) {
          cards.set(() => view)
        }
      },
    )
  }

  if (status.data !== read.data) {
    setRead({ data: status.data, after: heard?.n ?? 0 })
  }

  useOn(
    'security:updated',
    () => {
      readCards()
      void status.refetch()
    },
    on,
  )
  useOn(
    'security:progress',
    (progress) => {
      setHeard((was) => ({ progress, n: (was?.n ?? 0) + 1 }))
    },
    on,
  )
  useOn('inbox:updated', readCards, on)
  useOn('sessions:updated', readCards, on)
  useOn('autopilot:updated', readCards, on)

  const shown = on ? (status.data ?? null) : null
  const live = on ? liveProgress(heard, shown, read.data === status.data ? read.after : (heard?.n ?? 0)) : null

  return {
    view: on && cards.data?.enabled === true ? cards.data : null,
    status: shown,
    sweeping: shown?.sweeping === true || live !== null,
    progress: live,
    error: cards.error,
    setView: (view) => {
      asked.current += 1
      cards.set(() => view)
    },
    setStatus: (next) => {
      status.set(() => next)
    },
    reload: () => {
      void cards.refetch()
      void status.refetch()
    },
  }
}

// byFix is view by fix: until the tab has its lens switch, the window shows the cards by fix
// alone, so a view in another lens, as the repository lens Go keeps by default, has Go keep
// the fix lens (setSecurityLens) and is the view it answers, in that lens.
export function byFix(view: SecurityView): Promise<SecurityView> {
  return view.enabled && view.lens !== 'fix' ? setSecurityLens('fix') : Promise.resolve(view)
}

// securityCardsByFix reads the Security tab's view by fix (byFix).
export async function securityCardsByFix(): Promise<SecurityView> {
  return byFix(await securityCards())
}

// cardsLog is what a read of the cards that failed is logged under.
const cardsLog = 'could not read the Security tab'

// Heard is a progress heard, and its number in the order heard.
interface Heard {
  progress: SecurityProgress
  n: number
}

// liveProgress is how far the sweep running has got: a progress heard since the status was
// read (after, the number of the last one heard by then), which is the newest; else, while
// the status says a sweep reads, its own, as far as it had got when read, so an update
// during a sweep, which reads the status again, never sends it back to its start; null
// once the status says none reads, a sweep's progress ending before the update that says
// it ended, or while the sweep the switch asked for hasn't begun.
function liveProgress(heard: Heard | null, status: SecurityStatus | null, after: number): SecurityProgress | null {
  if (heard !== null && (status === null || heard.n > after)) {
    return heard.progress
  }

  return status?.sweeping === true ? status.progress : null
}

// SecurityChips are the chips of the inbox's pull requests that relate to an alert, by
// item: none while the Security tab is off.
export type SecurityChips = ReadonlyMap<number, readonly SecurityChipInfo[]>

// noChips is the chips while there are none.
const noChips: SecurityChips = new Map()

// useSecurityChips reads which of the inbox's pull requests relate to an alert, while the
// Security tab is on, and again each time the tab or the inbox changes, so a pull request
// that starts or stops relating to one gains or loses its chip. It asks GitHub nothing.
export function useSecurityChips(on: boolean): SecurityChips {
  const related = useQuery(() => securityRelated(), [], {
    enabled: on,
    log: 'could not read the related pull requests',
  })
  const refetch = () => {
    void related.refetch()
  }

  useOn('security:updated', refetch, on)
  useOn('inbox:updated', refetch, on)

  const data = related.data

  if (!on || data === undefined || !data.enabled) {
    return noChips
  }

  return new Map(data.pulls.map((p) => [p.itemId, p.chips]))
}

import { useState } from 'react'

import { useOn } from './useOn'
import { useQuery } from './useQuery'
import {
  securityCards,
  securityRelated,
  securityStatus,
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
  // sweeping reports a sweep reading now, as the status says or a security:progress since
  // the last security:updated does (a timed sweep starts with no update), and progress how
  // far it has got, the last progress heard, else the status's, or null while none reads
  // or before it first says.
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
// the menu bar's Security group reads them again; that read asks GitHub nothing. While a
// sweep runs, it follows how far it has got (security:progress), from the status's progress
// for a window opened meanwhile, as the Deps page follows a read of the clones; the
// security:updated that follows the sweep ends it. Off, it reads nothing and holds nothing.
export function useSecurity(on: boolean): SecurityState {
  const cards = useQuery(() => securityCards(), [], { enabled: on, log: 'could not read the Security tab' })
  const status = useQuery(() => securityStatus(), [], { enabled: on, log: 'could not read the Security tab’s sweep' })
  // heard is the progress heard since the last security:updated, null before any.
  const [heard, setHeard] = useState<SecurityProgress | null>(null)
  const readCards = () => {
    void cards.refetch()
  }

  useOn(
    'security:updated',
    () => {
      setHeard(null)
      void cards.refetch()
      void status.refetch()
    },
    on,
  )
  useOn('security:progress', setHeard, on)
  useOn('inbox:updated', readCards, on)
  useOn('sessions:updated', readCards, on)
  useOn('autopilot:updated', readCards, on)

  const shown = on ? (status.data ?? null) : null
  const live = on ? liveProgress(heard, shown) : null

  return {
    view: on && cards.data?.enabled === true ? cards.data : null,
    status: shown,
    sweeping: shown?.sweeping === true || live !== null,
    progress: live,
    error: cards.error,
    setView: (view) => {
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

// liveProgress is how far the sweep running has got: the progress heard, unless it is of a
// sweep the status says already ended (one told just as it ended, which started before the
// last sweep read), else the status's while it says it sweeps; null while none reads.
function liveProgress(heard: SecurityProgress | null, status: SecurityStatus | null): SecurityProgress | null {
  if (heard !== null && !(status !== null && status.sweptAt !== '' && before(heard.startedAt, status.sweptAt))) {
    return heard
  }

  return status?.sweeping === true ? status.progress : null
}

// before reports whether time a comes before time b, both RFC 3339.
function before(a: string, b: string): boolean {
  return Date.parse(a) < Date.parse(b)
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

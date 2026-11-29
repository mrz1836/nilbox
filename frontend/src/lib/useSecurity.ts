import { useOn } from './useOn'
import { useQuery } from './useQuery'
import {
  securityCards,
  securityRelated,
  securityStatus,
  type SecurityChipInfo,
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
// the menu bar's Security group reads them again; that read asks GitHub nothing. Off, it
// reads nothing and holds nothing.
export function useSecurity(on: boolean): SecurityState {
  const cards = useQuery(() => securityCards(), [], { enabled: on, log: 'could not read the Security tab' })
  const status = useQuery(() => securityStatus(), [], { enabled: on, log: 'could not read the Security tab’s sweep' })
  const readCards = () => {
    void cards.refetch()
  }

  useOn(
    'security:updated',
    () => {
      void cards.refetch()
      void status.refetch()
    },
    on,
  )
  useOn('inbox:updated', readCards, on)
  useOn('sessions:updated', readCards, on)
  useOn('autopilot:updated', readCards, on)

  return {
    view: on && cards.data?.enabled === true ? cards.data : null,
    status: on ? (status.data ?? null) : null,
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

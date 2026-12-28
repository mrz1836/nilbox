// useAdvisory loads the security advisory a private fork's pull request fixes: at once from
// what was read before (openAdvisory, which asks GitHub nothing), then from GitHub, and again
// when the user asks for it or comes back from the advisory's page there.

import { useEffect, useEffectEvent, useRef, useState } from 'react'

import { openAdvisory, readAdvisoryAgain, refreshAdvisory, type Advisory } from '../platform'
import { attempt } from './call'
import { useOn } from './useOn'
import { useQuery } from './useQuery'

export interface AdvisoryView {
  // advisory is the advisory as last read, or null until the first answer.
  advisory: Advisory | null
  // checking reports a read from GitHub under way, and error why the last one failed, or ''.
  checking: boolean
  error: string
  // reload reads it from GitHub again.
  reload: () => void
  // set shows the advisory an action left, without a read.
  set: (advisory: Advisory) => void
  // leaving says the user is off to the advisory's page on GitHub, so coming back to the
  // window reads it again.
  leaving: () => void
}

// useAdvisory loads the advisory of the private fork named fork. standing is where the
// pull request it is shown with stands, whose approval is a step of the advisory's: a change
// of it works the steps out again, at no request while the last read is recent.
export function useAdvisory(fork: string, standing = ''): AdvisoryView {
  const [asked, setAsked] = useState(0)
  const opened = useQuery(() => openAdvisory(fork), [fork])
  const refreshed = useQuery(
    () => (asked === 0 ? refreshAdvisory(fork) : readAdvisoryAgain(fork)),
    [fork, asked, standing],
  )
  const away = useRef(false)

  const back = useEffectEvent(() => {
    if (away.current) {
      away.current = false
      setAsked((n) => n + 1)
    }
  })

  useEffect(() => {
    const onFocus = () => {
      back()
    }

    window.addEventListener('focus', onFocus)

    return () => {
      window.removeEventListener('focus', onFocus)
    }
  }, [])

  // What the app learned of it meanwhile, as the release it waited on, shows at once: from
  // what it kept, with no request.
  useOn('advisories:updated', () => {
    void attempt(openAdvisory(fork)).then((kept) => {
      if (kept.ok && refreshed.data !== undefined) {
        refreshed.set(() => kept.data)
      }
    })
  })

  const mine = (a: Advisory | undefined) => (a?.fork === fork ? a : undefined)

  return {
    advisory: mine(refreshed.data) ?? mine(opened.data) ?? null,
    checking: refreshed.pending,
    error: refreshed.pending ? '' : refreshed.error,
    reload: () => {
      setAsked((n) => n + 1)
    },
    set: (advisory) => {
      refreshed.set(() => advisory)
    },
    leaving: () => {
      away.current = true
    },
  }
}

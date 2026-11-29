import { useEffect, useState } from 'react'

import { useNow } from './useNow'

// secondMs is how often a time counted in seconds moves on.
const secondMs = 1000

// useSeconds returns the time, in milliseconds since the epoch, moving on every second
// while live, as a running script's elapsed time and a sweep's slow read are counted, and
// on the window's clock otherwise. The window's clock (a minute's tick) stands in until the
// first second has passed.
export function useSeconds(live: boolean): number {
  const now = useNow()
  const [tick, setTick] = useState<number | null>(null)

  useEffect(() => {
    if (!live) {
      return undefined
    }

    const timer = setInterval(() => {
      setTick(Date.now())
    }, secondMs)

    return () => {
      clearInterval(timer)
    }
  }, [live])

  return live ? (tick ?? now.getTime()) : now.getTime()
}

import { listFixes } from '../platform'
import { itemFixes, type ItemFixes } from './fixes'
import { useOn } from './useOn'
import { useQuery } from './useQuery'

// useFixes loads the fix passes as the window mounts, and again whenever the shell says one
// started or changed: each pull request's newest, by fixKey. Listing them reads the local
// database alone, as the sessions do.
export function useFixes(): ItemFixes {
  const passes = useQuery(() => listFixes(), [], { log: 'could not load the fix passes' })

  useOn('fixes:updated', () => {
    void passes.refetch()
  })

  return itemFixes(passes.data)
}

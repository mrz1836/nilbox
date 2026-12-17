import { useRowWork } from '../../lib/rowWork'
import { ghostButtonClass } from '../controls'
import { RefreshIcon } from '../icons'
import type { MenuItem } from '../Menu'
import type { SecurityActions } from './SecurityRow'

// CardRefresh is a card's Refresh, the inbox card's, which its quiet button and its menu
// share: what it reads (title), whether it reads now (busy), and run, which starts it unless
// the card is busy already.
export interface CardRefresh {
  title: string
  busy: boolean
  run: () => void
}

// useCardRefresh is the Refresh of the card keyed key, a card by fix's or a repository's
// (repo:<owner>/<name>), which onRefresh reads again from GitHub and names name in its toast,
// title saying what it reads; null without onRefresh, as How to read's sample has none. Its
// button and its menu item share one read under way (useRowWork), so a second click sends
// no second read.
export function useCardRefresh(
  onRefresh: SecurityActions['onRefresh'],
  key: string,
  name: string,
  title: string,
): CardRefresh | null {
  const [work, start] = useRowWork()

  if (onRefresh === undefined) {
    return null
  }

  return {
    title,
    busy: work === 'refresh',
    run: () => {
      start('refresh', () => onRefresh(key, name))
    },
  }
}

// RefreshButton is a card's quiet ↻, the inbox card's, spinning while it reads.
export function RefreshButton({ refresh }: { refresh: CardRefresh }) {
  return (
    <button
      type="button"
      aria-label="Refresh from GitHub"
      title={refresh.title}
      disabled={refresh.busy}
      onClick={refresh.run}
      className={`${ghostButtonClass} disabled:cursor-default`}
    >
      <RefreshIcon className={`size-3.5 ${refresh.busy ? 'motion-safe:animate-spin' : ''}`} />
    </button>
  )
}

// menuIconClass is a menu item's icon, as the inbox card's menu draws it.
const menuIconClass = 'size-3.5 shrink-0 text-muted'

// refreshItems are a card's Refresh from GitHub, as an inbox card's menu has it, or none
// where the card offers no refresh; divided where it follows other actions.
export function refreshItems(refresh: CardRefresh | null, divided: boolean): MenuItem[] {
  if (refresh === null) {
    return []
  }

  return [
    {
      label: 'Refresh from GitHub',
      icon: <RefreshIcon className={menuIconClass} />,
      title: refresh.title,
      disabled: refresh.busy,
      divided,
      onSelect: refresh.run,
    },
  ]
}

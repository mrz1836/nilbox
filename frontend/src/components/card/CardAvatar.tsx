import { use } from 'react'

import { cardPictureKey, CardPicturesContext } from '../../lib/pictures'
import type { InboxItem } from '../../platform'
import { Picture } from '../Avatar'
import { BotIcon, IssueIcon, MergeIcon, PullRequestIcon } from '../icons'

// faces are the backings an author's initials can sit on, each from the theme's tokens,
// spelled out in full so Tailwind finds them. A login always picks the same one.
const faces: readonly string[] = [
  'bg-accent/22 text-accent',
  'bg-success/22 text-success',
  'bg-warning/22 text-warning',
  'bg-info/22 text-info',
  'bg-danger/14 text-danger',
  'bg-muted/25 text-text',
]

// faceOf picks the backing for a login: a stable hash of it into faces.
export function faceOf(login: string): string {
  let hash = 0

  for (const char of login) {
    hash = (hash * 31 + char.charCodeAt(0)) % 1_000_003
  }

  return faces[hash % faces.length] ?? ''
}

// initialsOf is what stands for a login on its avatar: the first letters of its first
// two words, as in "CA" for contributor-a, or its first two letters, as in "OC" for octocat.
export function initialsOf(login: string): string {
  const words = login.split(/[-_.]+/).filter((word) => word !== '')
  const [first = '', second] = words
  const initials = second === undefined ? first.slice(0, 2) : `${first.slice(0, 1)}${second.slice(0, 1)}`

  return initials.toUpperCase()
}

// kindOf names what kind of item a card is, its mark, and the color that takes: green while
// open, muted for a draft, and the info tone for a pull request that merged, whose security
// advisory is left to finish.
function kindOf(item: InboxItem): { label: string; color: string; Mark: typeof PullRequestIcon } {
  if (item.kind !== 'pr') {
    return { label: 'Issue', color: 'text-success', Mark: IssueIcon }
  }

  if (item.finish !== null) {
    return { label: 'Merged pull request', color: 'text-info', Mark: MergeIcon }
  }

  return item.isDraft
    ? { label: 'Draft pull request', color: 'text-muted', Mark: PullRequestIcon }
    : { label: 'Pull request', color: 'text-success', Mark: PullRequestIcon }
}

// KindBadge tells a pull request from an issue at the avatar's corner.
function KindBadge({ item }: { item: InboxItem }) {
  const { label, color, Mark } = kindOf(item)

  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={`absolute -right-1 -bottom-1 z-10 grid size-4 place-items-center rounded-full bg-surface ${color}`}
    >
      <Mark className="size-3" />
    </span>
  )
}

// KindMark tells a pull request from an issue in a compact card's own column, where it
// stands in for the avatar: the same mark and words as the avatar's badge.
export function KindMark({ item }: { item: InboxItem }) {
  const { label, color, Mark } = kindOf(item)

  return (
    <span role="img" aria-label={label} title={label} className={`relative z-10 grid place-items-center ${color}`}>
      <Mark className="size-3.5" />
    </span>
  )
}

// CardAvatar is who opened a card's item, with what kind of item it is: the author's
// picture (CardPicturesContext), in a circle for a person and a rounded square for a bot,
// and until it decodes, or when there is none, the author's initials on a color their login
// picks, or the bot mark; and a kind badge at its corner. The user's own items get an
// accent ring. It is not a button: the byline names the author.
export function CardAvatar({ item }: { item: InboxItem }) {
  const bot = item.authorIsBot
  const picture = use(CardPicturesContext)[cardPictureKey(item.author, bot)] ?? ''
  const ring = item.authored ? 'ring-2 ring-accent' : ''

  return (
    <span data-guide="avatar" className="relative inline-flex size-7 shrink-0">
      <Picture src={picture} className={`size-7 ${ring}`} shape={bot ? 'square' : 'circle'}>
        {bot ? (
          <span
            aria-hidden="true"
            data-avatar="bot"
            className={`grid size-7 place-items-center rounded-lg bg-info/14 text-info ${ring}`}
          >
            <BotIcon className="size-4" />
          </span>
        ) : (
          <span
            aria-hidden="true"
            data-avatar="initials"
            className={`grid size-7 place-items-center rounded-full text-caption font-semibold ${faceOf(item.author)} ${ring}`}
          >
            {initialsOf(item.author)}
          </span>
        )}
      </Picture>
      <KindBadge item={item} />
    </span>
  )
}

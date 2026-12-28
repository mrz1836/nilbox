import type { InboxItem } from '../../platform'
import { LockIcon } from '../icons'
import { tagClass, ToneChip } from './CardParts'

// The mark of a pull request on a security advisory's temporary private fork, so it never
// reads as an ordinary one: a card's chip, a compact card's icon, and the review sheet's
// tag, each a lock in the info tone, which no other mark of a card has. Every one is
// nothing for any other item.

// Advisory is what the mark reads of an item: the advisory's GHSA ID, '' for none, and the
// public repository it is for.
type Advisory = Pick<InboxItem, 'advisory' | 'advisoryRepo' | 'finish'>

// advisoryTitle says what makes the pull request different, or, once it merged, what it left.
export function advisoryTitle({ advisory, advisoryRepo, finish }: Advisory): string {
  if (finish !== null) {
    return `The fix of ${advisory}, a security advisory of ${advisoryRepo}, merged, so it is public. The advisory isn’t yet: nobody is told to update until you publish it.`
  }

  return `Fixes ${advisory}, a security advisory of ${advisoryRepo} that isn’t public yet, in its private fork. No checks run there, and GitHub merges it from the advisory.`
}

// AdvisoryChip marks a card. A narrow list keeps the lock alone.
export function AdvisoryChip({ item }: { item: Advisory }) {
  if (item.advisory === '') {
    return null
  }

  return (
    <ToneChip tone="info" title={advisoryTitle(item)}>
      <LockIcon className="size-3 shrink-0" />
      <span className="@max-3xl:sr-only">Private advisory</span>
    </ToneChip>
  )
}

// AdvisoryIcon is AdvisoryChip for a compact card's title line: the lock alone, named for a
// screen reader.
export function AdvisoryIcon({ item }: { item: Advisory }) {
  if (item.advisory === '') {
    return null
  }

  return (
    <span
      role="img"
      aria-label="Private advisory"
      title={advisoryTitle(item)}
      className="relative z-10 grid shrink-0 place-items-center text-info"
    >
      <LockIcon className="size-3" />
    </span>
  )
}

// AdvisoryTag marks the review sheet's pull request, beside its trust tag.
export function AdvisoryTag({ item }: { item: Advisory }) {
  if (item.advisory === '') {
    return null
  }

  return (
    <span title={advisoryTitle(item)} className={`${tagClass} inline-flex items-center gap-1 text-info`}>
      <LockIcon className="size-3 shrink-0" />
      private advisory
    </span>
  )
}

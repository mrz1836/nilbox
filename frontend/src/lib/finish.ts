import type { InboxItem } from '../platform'

// A pull request on a security advisory's private fork keeps its card once it merged, until
// the advisory is published or closed (InboxItem.finish): the card is the advisory's from
// then on, so what it is about is the public repository, not the fork.

// cardRepo is the repository a card is about, "owner/name", which it names, filters and sorts
// by, and takes its pin or mute from.
export function cardRepo(item: Pick<InboxItem, 'repo' | 'advisoryRepo' | 'finish'>): string {
  return item.finish === null ? item.repo : item.advisoryRepo
}

// opensWords say what opening a card's item does, as "Review it".
export function opensWords(item: Pick<InboxItem, 'kind' | 'finish'>): string {
  if (item.finish !== null) {
    return 'Finish its advisory'
  }

  return item.kind === 'pr' ? 'Review it' : 'Read it'
}

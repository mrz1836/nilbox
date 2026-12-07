import { behindWords, keepUpOffer } from '../../lib/behind'
import type { Review, ReviewAction } from '../../platform'
import { smallButtonClass } from '../controls'

export interface BehindBaseProps {
  review: Review
  busy: boolean
  // notice says what the sheet started that brings the branch up to date, as "Updating the
  // branch of acme-org/api#212", while the pull request's head is still the one it acted on,
  // or is '': it shows in place of the button, so the strip never offers it again meanwhile.
  notice?: string
  // onRun runs the offer that brings the branch up to date, as the sheet's button would:
  // one that asks first opens its confirmation.
  onRun: (action: ReviewAction) => void
}

// behindSays is what BehindBase says of review, in one line, with the notice of what the
// sheet started, or '' when it shows nothing: the sheet folds the notice strips by it, and
// remembers by it the ones the user closed, until it says something else.
export function behindSays(review: Review, notice = ''): string {
  const words = behindWords(review)

  if (review.state !== 'OPEN' || words === '') {
    return ''
  }

  const offer = keepUpOffer(review)
  const then = notice !== '' ? notice : offer === undefined ? '' : offer.enabled ? offer.label : offer.reason

  return then === '' ? words : `${words} · ${then}`
}

// BehindBase says, in the sheet's notice strip, that an open pull request's branch is behind
// its base, and by how many commits when the sheet could count them, beside the button that
// brings it up to date (asking Dependabot to rebase its own, else Update branch), or why the
// user can't, or, once the sheet set about it, what it started (notice). It is amber while the rules hold the merge back for it, and otherwise only
// says so: a branch behind its base merges all the same there. It shows nothing for a branch
// up to date, or once the pull request is closed.
export function BehindBase({ review, busy, notice = '', onRun }: BehindBaseProps) {
  if (behindSays(review, notice) === '') {
    return null
  }

  const words = behindWords(review)
  const offer = keepUpOffer(review)
  const blocks = review.readiness.state === 'behind'

  return (
    <section
      aria-label="Behind its base"
      className={`flex items-center gap-3 rounded-md border px-3 py-1.5 text-sm ${
        blocks ? 'border-warning/60 text-warning' : 'border-border text-text'
      }`}
    >
      <span className="flex-1">{words}</span>
      {notice !== '' ? (
        <span role="status" className="max-w-[18rem] shrink-0 text-xs text-muted">
          {notice}
        </span>
      ) : (
        offer !== undefined &&
        (offer.enabled ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              onRun(offer.action)
            }}
            className={smallButtonClass}
          >
            {offer.label}
            {offer.confirm && '…'}
          </button>
        ) : (
          <span className="max-w-[18rem] shrink-0 text-xs text-muted">{offer.reason}</span>
        ))
      )}
    </section>
  )
}

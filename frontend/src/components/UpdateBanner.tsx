import { brand } from '../generated/brand'
import { locationNote, type Banner, type Offer } from '../lib/update'
import type { UpdateControl } from '../lib/useUpdate'
import { openExternal, type UpdateStatus } from '../platform'
import { buttonClass, iconButtonClass, primaryButtonClass } from './controls'
import { AlertIcon, ClockIcon, ExternalIcon, UpdateIcon, XIcon } from './icons'
import { NoticeStrip, noticeLinkButtonClass } from './NoticeStrip'
import { Spinner } from './Spinner'

export interface UpdateBannerProps {
  update: UpdateControl
  // onDetails opens Settings → About, which says why an update didn't install.
  onDetails: () => void
}

// WhatsNew opens the newer version's release page.
function WhatsNew({ status }: { status: UpdateStatus | null }) {
  return (
    <button
      type="button"
      onClick={() => {
        openExternal(status?.releaseUrl ?? '')
      }}
      className={noticeLinkButtonClass}
    >
      What’s new
      <ExternalIcon />
    </button>
  )
}

// DownloadManually opens a version's release page (page), which holds the disk image to
// install by hand.
function DownloadManually({ page }: { page: string }) {
  return (
    <button
      type="button"
      onClick={() => {
        openExternal(page)
      }}
      className={noticeLinkButtonClass}
    >
      Download manually
      <ExternalIcon />
    </button>
  )
}

// Later hides the banner, for a day unless hint says otherwise.
function Later({ onLater, hint = 'Hide this for a day' }: { onLater: () => void; hint?: string }) {
  return (
    <button type="button" title={hint} onClick={onLater} className={noticeLinkButtonClass}>
      Later
    </button>
  )
}

// OfferButtons are what the update offers (offerOf), as About offers it too: Move to
// Applications, which runs the window's one move (lib/useMove.ts), its action, with its
// words, and Download manually.
function OfferButtons({ offer, update }: { offer: Offer; update: UpdateControl }) {
  const plain = offer.action === 'retry'

  return (
    <>
      {offer.move && (
        <button type="button" onClick={update.move.move} className={`${primaryButtonClass} mr-1`}>
          Move to Applications
        </button>
      )}
      {offer.action !== null && (
        <button type="button" onClick={update.restart} className={`${plain ? buttonClass : primaryButtonClass} mr-1`}>
          {offer.label}
        </button>
      )}
      {offer.page !== '' && <DownloadManually page={offer.page} />}
    </>
  )
}

// Dismiss puts a failure away for this session.
function Dismiss({ onDismiss }: { onDismiss: () => void }) {
  return (
    <button type="button" aria-label="Dismiss" title="Dismiss" onClick={onDismiss} className={iconButtonClass}>
      <XIcon className="size-3.5" />
    </button>
  )
}

// Look is the banner's look for what it shows.
function Look({ banner, update, onDetails }: { banner: Exclude<Banner, { kind: 'none' }> } & UpdateBannerProps) {
  const { status, offer, later, dismiss } = update
  const offerIcon = <UpdateIcon className="size-4 text-accent" />
  const warningIcon = <AlertIcon className="size-4 text-warning" />

  switch (banner.kind) {
    case 'ready':
    case 'available':
      return (
        <NoticeStrip
          tone="offer"
          icon={offerIcon}
          actions={
            <>
              <OfferButtons offer={offer} update={update} />
              <WhatsNew status={status} />
              <Later onLater={later} />
            </>
          }
        >
          <span className="font-medium">
            {brand.name} {banner.version} is {banner.kind}.
          </span>
        </NoticeStrip>
      )
    case 'location':
      // Nothing downloads where the app can't replace itself, so the version is only ever
      // available here; moving the app into Applications, where the offer has it, is what
      // lets it install.
      return (
        <NoticeStrip
          tone="offer"
          icon={offerIcon}
          actions={
            <>
              <OfferButtons offer={offer} update={update} />
              <WhatsNew status={status} />
              <Later onLater={later} />
            </>
          }
        >
          <span className="font-medium">
            {brand.name} {banner.version} is available.
          </span>{' '}
          {status !== null && <span className="text-muted">{locationNote(status.location)}</span>}
        </NoticeStrip>
      )
    case 'working':
      // A download can take a while: Later hides its banner while it goes on.
      return (
        <NoticeStrip
          tone="offer"
          icon={<Spinner className="size-4" />}
          progress={banner.progress}
          actions={banner.progress === null ? undefined : <Later onLater={later} hint="Hide this while it downloads" />}
        >
          {banner.text}
          {banner.progress !== null && (
            // The live region reads the words once; the bar says how far it has got.
            <span aria-hidden="true" className="text-muted tabular-nums">
              {' '}
              {banner.progress}%
            </span>
          )}
          {banner.detail !== '' && <span className="text-muted"> {banner.detail}</span>}
        </NoticeStrip>
      )
    case 'waiting':
      // A moment's wait, not a failure: calm, with nothing to click, and gone by itself.
      return (
        <NoticeStrip tone="offer" icon={<ClockIcon className="size-4 text-info" />}>
          {banner.message}
        </NoticeStrip>
      )
    case 'failed':
      return (
        <NoticeStrip
          tone="warning"
          icon={warningIcon}
          actions={
            <>
              <OfferButtons offer={offer} update={update} />
              <Dismiss onDismiss={dismiss} />
            </>
          }
          focusFirst
        >
          {banner.message}
        </NoticeStrip>
      )
    case 'lastLaunch':
      return (
        <NoticeStrip
          tone="warning"
          icon={warningIcon}
          actions={
            <>
              <OfferButtons offer={offer} update={update} />
              <button type="button" onClick={onDetails} className={noticeLinkButtonClass}>
                Details
              </button>
              <Dismiss onDismiss={dismiss} />
            </>
          }
        >
          The update to {banner.version} didn’t install, so {brand.name} is still on {banner.current}.
          {banner.newer !== null && (
            <span className="font-medium">
              {' '}
              {banner.newer.version} is {banner.newer.ready ? 'ready' : 'available'}.
            </span>
          )}
        </NoticeStrip>
      )
  }
}

// UpdateBanner tells the user about the app's own update, above the page, where the data
// notice shows: a version ready to restart into (Restart to update · What's new · Later),
// one available to download and restart into as one click (Update), the restart under way
// with the download's progress (Later hides a download's), a restart that just failed or
// the one before this launch that didn't install (Try again · Download manually, and
// Details, or Download manually alone for an update that fails the same way every time;
// a newer version found since is named, and its Restart to update or Update offered), a
// moment's wait while the last update finishes, the app quitting on its own to finish an
// update whose quit was held, and a version available that the app can't install where it
// runs, with Move to Applications wherever moving it lets it (lib/useMove.ts). What it
// shows is bannerOf's, and what it offers offerOf's (lib/update.ts), which About and the
// move dialog offer from too; it says nothing about where the app runs while that dialog
// asks.
//
// The live region stays mounted, so each change is announced, politely; a download's
// percentage is left out of it, so it isn't read out as it climbs. The banner makes its
// room gently as it appears, and at once with reduced motion.
export function UpdateBanner({ update, onDetails }: UpdateBannerProps) {
  const { banner } = update

  return (
    <div role="status" aria-live="polite" aria-label={`${brand.name} update`}>
      {banner.kind !== 'none' && (
        <div className="grid grid-rows-[1fr] motion-safe:animate-notice-in">
          <div className="min-h-0 overflow-hidden">
            <Look key={banner.kind} banner={banner} update={update} onDetails={onDetails} />
          </div>
        </div>
      )}
    </div>
  )
}

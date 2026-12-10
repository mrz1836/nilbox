import type { ReactNode } from 'react'

import { brand } from '../generated/brand'
import type { ToolUpdateRow, ToolUpdates } from '../lib/useToolUpdates'
import { openExternal, type IntegrationTool } from '../platform'
import { buttonClass, iconButtonClass, primaryButtonClass } from './controls'
import { AlertIcon, ExternalIcon, UpdateIcon, XIcon } from './icons'
import { NoticeStrip, noticeLinkButtonClass } from './NoticeStrip'
import { InstallDialog } from './settings/InstallDialog'
import { Spinner } from './Spinner'

export interface ToolUpdateBannerProps {
  updates: ToolUpdates
  // shown is false where the notice stays out: during the setup, and on Settings →
  // Integrations, whose cards say it already. An update under way goes on all the same.
  shown: boolean
  // onDetails opens Settings → Integrations, which says more about the tool's copy.
  onDetails: () => void
}

// WhatsNew opens the tool's newer release on GitHub.
function WhatsNew({ tool }: { tool: IntegrationTool }) {
  return (
    <button
      type="button"
      onClick={() => {
        openExternal(tool.latest.url)
      }}
      className={noticeLinkButtonClass}
    >
      What’s new
      <ExternalIcon />
    </button>
  )
}

// Hide hides the tool's notice for a day, for the version it names.
function Hide({ onHide }: { onHide: () => void }) {
  return (
    <button
      type="button"
      aria-label="Hide this for a day"
      title="Hide this for a day"
      onClick={onHide}
      className={iconButtonClass}
    >
      <XIcon className="size-3.5" />
    </button>
  )
}

// Details opens Settings → Integrations.
function Details({ onDetails }: { onDetails: () => void }) {
  return (
    <button type="button" onClick={onDetails} className={noticeLinkButtonClass}>
      Details
    </button>
  )
}

// Available names the newer release.
function Available({ tool }: { tool: IntegrationTool }) {
  return (
    <span className="font-medium">
      {tool.name} {tool.latest.version} is available.
    </span>
  )
}

// WhyBlocked says why the app can't update the copy here, with the command that updates a
// Homebrew copy shown as code, where the sentence names it or after it.
function WhyBlocked({ tool }: { tool: IntegrationTool }) {
  const { blocked, brewCommand } = tool.install
  const at = brewCommand === '' ? -1 : blocked.indexOf(brewCommand)
  const command = <code className="font-mono text-text">{brewCommand}</code>
  let words: ReactNode = blocked

  if (at >= 0) {
    words = (
      <>
        {blocked.slice(0, at)}
        {command}
        {blocked.slice(at + brewCommand.length)}
      </>
    )
  } else if (brewCommand !== '') {
    words = (
      <>
        {blocked} {command}
      </>
    )
  }

  return <span className="text-muted">{words}</span>
}

// Look is one tool's row: its newer release with Update, What's new, and ×; with why it
// can't update here and Details in place of Update; its update under way; or why it
// failed, with Try again, Details, and ×.
function Look({ row, updates, onDetails }: { row: ToolUpdateRow; updates: ToolUpdates; onDetails: () => void }) {
  const { tool } = row
  const offerIcon = <UpdateIcon className="size-4 text-accent" />
  const hide = () => {
    updates.hide(tool.id)
  }
  const update = () => {
    updates.update(tool.id)
  }

  switch (row.kind) {
    case 'offer':
      return (
        <NoticeStrip
          tone="offer"
          icon={offerIcon}
          actions={
            <>
              <button
                type="button"
                disabled={tool.checking}
                title={tool.checking ? `${brand.name} is still looking for ${tool.binary}` : undefined}
                onClick={update}
                className={`${primaryButtonClass} mr-1`}
              >
                Update
              </button>
              <WhatsNew tool={tool} />
              <Hide onHide={hide} />
            </>
          }
        >
          <Available tool={tool} /> <span className="text-muted">You have {tool.copy.version.raw}.</span>
        </NoticeStrip>
      )
    case 'blocked':
      return (
        <NoticeStrip
          tone="offer"
          icon={offerIcon}
          actions={
            <>
              <Details onDetails={onDetails} />
              <WhatsNew tool={tool} />
              <Hide onHide={hide} />
            </>
          }
        >
          <Available tool={tool} /> <WhyBlocked tool={tool} />
        </NoticeStrip>
      )
    case 'working':
      return (
        <NoticeStrip tone="offer" icon={<Spinner className="size-4" />} progress={row.progress}>
          {row.text}
        </NoticeStrip>
      )
    case 'failed':
      // The Update that started it went away with the look before, so focus moves to the
      // first button, when nothing else has it.
      return (
        <NoticeStrip
          tone="warning"
          icon={<AlertIcon className="size-4 text-warning" />}
          actions={
            <>
              {tool.install.blocked === '' && (
                <button type="button" onClick={update} className={`${buttonClass} mr-1`}>
                  Try again
                </button>
              )}
              <Details onDetails={onDetails} />
              <Hide onHide={hide} />
            </>
          }
          focusFirst
        >
          {tool.name} didn’t update: {row.message}
        </NoticeStrip>
      )
  }
}

// ToolUpdateBanner tells the user, under the toolbar, that a newer release of a tool the
// app runs (mage-x, go-pre-commit) is out, a row for each, in the look of the app's own
// update banner (NoticeStrip): Update, one click for a copy that updates itself or that
// the app installed, and the Replace dialog first for any other; What's new; and ×, which
// hides it for a day for that version. A copy the app can't update here (a Homebrew copy,
// a link, or one a run uses) says why, with Details in place of Update. An update under
// way shows how far it has got, and one that failed says why, with Try again. What it
// shows is useToolUpdates' (lib/useToolUpdates.ts).
//
// The live region stays mounted, so each change is announced, politely. Each row makes
// its room gently as it appears, and at once with reduced motion.
export function ToolUpdateBanner({ updates, shown, onDetails }: ToolUpdateBannerProps) {
  const { asking } = updates

  return (
    <>
      <div role="status" aria-live="polite" aria-label="Tool updates">
        {shown &&
          updates.rows.map((row) => (
            <div key={row.tool.id} className="grid grid-rows-[1fr] motion-safe:animate-notice-in">
              <div className="min-h-0 overflow-hidden">
                <Look key={row.kind} row={row} updates={updates} onDetails={onDetails} />
              </div>
            </div>
          ))}
      </div>
      {asking !== null && (
        <InstallDialog tool={asking} kind="update" onConfirm={updates.confirmed} onCancel={updates.cancel} />
      )}
    </>
  )
}

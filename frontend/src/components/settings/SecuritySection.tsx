import { useId, useState } from 'react'

import { attempt } from '../../lib/call'
import { capabilityLine, listLabels, unreadableLine } from '../../lib/security'
import type { SettingsSection } from '../../lib/settingsIndex'
import { formatAgo, formatUntil } from '../../lib/time'
import { useNowAs } from '../../lib/useNow'
import type { SecurityState } from '../../lib/useSecurity'
import { useSettingsSave } from '../../lib/useSettingsSave'
import {
  checkSecurityNow,
  setSecurityGenericSecrets,
  setSecuritySweepInterval,
  type SecurityStatus,
} from '../../platform'
import { CommandLine } from '../CommandLine'
import { buttonClass, ErrorText } from '../controls'
import { ChevronRightIcon, RefreshIcon } from '../icons'
import { RelativeTime } from '../RelativeTime'
import { Spinner } from '../Spinner'
import { SweepProgress } from '../security/SweepProgress'
import { rowMatchClass, useSetting } from './match'
import { everyWords, securitySweepDefault } from './RefreshingSection'
import { Group, groupClass, Note, rowDescribedBy, SectionIntro, SettingRow, SwitchRow } from './rows'
import type { SectionProps } from './types'

export interface SecuritySectionProps extends SectionProps {
  // security is the Security tab as the window shares it (useSecurity): the sweep's status,
  // what the last sweep read and couldn't, and how far the one running has got; null until
  // the window has it.
  security: SecurityState | null
  // onOpenSetting turns to a setting of another section, by its label, as the links to the
  // Security banners in Notifications and the default prompts in Launching do.
  onOpenSetting: (section: SettingsSection, label: string) => void
}

// hiddenWords mark what the user hid on the Security tab with a notice's ×, which this
// section lists all the same.
const hiddenWords = ' · hidden on the tab'

// LastSweep is what the last sweep read, beside Check now: while a sweep runs, how far it
// has got (SweepProgress, in detail); else what the sweeps learned and when the last one
// read; then what held or stopped it, and why Check now failed.
function LastSweep({ security }: { security: SecurityState | null }) {
  const status = security?.status ?? null
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState('')
  const sweeping = checking || security?.sweeping === true
  const held = useNowAs((now) =>
    status === null || status.heldUntil === ''
      ? ''
      : `REST reads wait for the budget, ${formatUntil(now, status.heldUntil)}.`,
  )

  const check = () => {
    setChecking(true)
    setError('')
    void attempt(checkSecurityNow()).then((result) => {
      setChecking(false)

      if (result.ok) {
        security?.setStatus(result.data)
      } else {
        setError(result.error)
      }
    })
  }

  return (
    <div className="flex flex-col gap-3">
      <SectionIntro
        title="Last sweep"
        action={
          <button type="button" disabled={sweeping} onClick={check} className={`${buttonClass} shrink-0`}>
            {sweeping ? <Spinner className="size-3.5" /> : <RefreshIcon className="size-3.5 text-muted" />}
            {sweeping ? 'Checking…' : 'Check now'}
          </button>
        }
      >
        What the sweeps read on your clones and pinned repositories. Check now reads every list at once, those GitHub
        said are off or refused included, as the Security tab’s does.
      </SectionIntro>
      <div data-testid="security-sweep" className="flex flex-col gap-1.5 text-xs text-muted">
        {sweeping ? (
          <SweepProgress progress={security?.progress ?? null} detail />
        ) : (
          <p aria-live="polite" className="leading-relaxed">
            {status === null ? 'Reading how the sweep stands…' : capabilityLine(status)}
            {status !== null && status.sweptAt !== '' && (
              <>
                {' Read '}
                <RelativeTime iso={status.sweptAt} show={formatAgo} />.
              </>
            )}
          </p>
        )}
        {held !== '' && <p className="text-warning">{held}</p>}
        {status !== null && status.error !== '' && <p className="text-warning">{status.error}</p>}
        <ErrorText error={error} />
      </div>
    </div>
  )
}

// unreadableItems are what the last sweep couldn't read, as the Security tab's notices say
// it, hidden or not: each repository's list it couldn't read and why, by repository, then
// where secret scanning is shown only to admins, each marked when hidden on the tab.
function unreadableItems(status: SecurityStatus): { key: string; text: string }[] {
  const byRepo = (a: { owner: string; name: string }, b: { owner: string; name: string }) =>
    `${a.owner}/${a.name}`.localeCompare(`${b.owner}/${b.name}`)

  return [
    ...[...status.unreadable]
      .sort(byRepo)
      .map((u) => ({ key: u.key, text: `${unreadableLine(u)}${u.hidden ? hiddenWords : ''}` })),
    ...[...status.adminOnly].sort(byRepo).map((u) => ({
      key: u.key,
      text: `${listLabels[u.list].charAt(0).toUpperCase()}${listLabels[u.list].slice(1)} isn’t read on ${u.owner}/${u.name} · shown only to admins${u.hidden ? hiddenWords : ''}`,
    })),
  ]
}

// Unreadable is what the last sweep couldn't read, always, whatever the user hid on the
// Security tab, which leaves this section the one place a hidden notice still shows: each
// repository's list and why, each kind refused for want of a scope with the command that
// grants one, and where secret scanning is its admins' alone.
function Unreadable({ status }: { status: SecurityStatus | null }) {
  const items = status === null ? [] : unreadableItems(status)
  const scopes = status?.scopes ?? []

  return (
    <div className="flex flex-col gap-3">
      <SectionIntro title="What it couldn’t read">
        Every list the last sweep couldn’t read, by repository, and why, including what you hid on the Security tab. Its
        rows there show the alerts last listed, never none.
      </SectionIntro>
      {items.length === 0 && scopes.length === 0 ? (
        <p className="text-xs text-muted">
          {status === null || status.sweptAt === ''
            ? 'Nothing yet: no sweep has read your repositories.'
            : 'Nothing: the last sweep read every list it asked for.'}
        </p>
      ) : (
        <div className={groupClass}>
          {items.length > 0 && (
            <ul aria-label="What the last sweep couldn’t read" className="divide-y divide-border">
              {items.map((item) => (
                <li key={item.key} className="px-4 py-2.5 text-xs text-text">
                  {item.text}
                </li>
              ))}
            </ul>
          )}
          {scopes.map((p) => (
            <div key={p.key} className="flex flex-col gap-1.5 px-4 py-2.5 text-xs text-text">
              <p>
                {`${listLabels[p.kind].charAt(0).toUpperCase()}${listLabels[p.kind].slice(1)} is off where GitHub refused it for want of a scope. Grant one, then Check now`}
                {p.hidden ? `${hiddenWords}.` : ':'}
              </p>
              <CommandLine command={p.command} className="max-w-lg" />
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

interface LinkRowProps {
  label: string
  description: string
  // go names where the button goes, as in "Open Notifications".
  go: string
  onOpen: () => void
}

// LinkRow is a row that points at settings kept in another section, with a button that
// turns to them. "Find a setting" finds it by its label.
function LinkRow({ label, description, go, onOpen }: LinkRowProps) {
  const id = useId()
  const [marks] = useSetting(label)

  return (
    <div {...marks} className={`flex items-center justify-between gap-8 px-4 py-3.5 ${rowMatchClass}`}>
      <div className="min-w-0">
        <p className="text-sm font-medium">{label}</p>
        <p id={`${id}-help`} className="mt-0.5 text-xs text-muted">
          {description}
        </p>
      </div>
      <button type="button" aria-describedby={`${id}-help`} onClick={onOpen} className={`${buttonClass} shrink-0`}>
        {go}
        <ChevronRightIcon className="size-3.5 text-muted" />
      </button>
    </div>
  )
}

// SecuritySection holds the Security tab's settings, shown while Security alerts (beta) is
// on, as Autopilot's are, its switch staying in Labs: how often the sweep reads the alerts,
// placed as Service status places its check, at the section's top, and Generic secrets,
// each saved as soon as it is set; what the last sweep read, with Check now, and how far
// the one running has got; what it couldn't read, always, the notices hidden on the tab
// included; and the way to its banner switches in Notifications and its default prompts in
// Launching, which stay where every other banner and default lives.
export function SecuritySection({ settings: stored, onSaved, security, onOpenSetting }: SecuritySectionProps) {
  const id = useId()
  const { settings, save, error } = useSettingsSave(stored, onSaved)
  const config = settings.security
  // changed is the setting changed last, beside which a refusal shows.
  const [changed, setChanged] = useState<'interval' | 'generic'>('interval')
  const errorFor = (key: typeof changed) => (changed === key ? error : '')

  return (
    <div className="flex flex-col gap-8">
      <Group>
        <SettingRow
          label="Check every"
          controlId={`${id}-every`}
          description="How often a sweep reads the open alerts of your clones and pinned repositories again: about a point for every 50 repositories, and the scanning reads free while nothing changed."
          error={errorFor('interval')}
        >
          <select
            id={`${id}-every`}
            value={config.sweepInterval}
            aria-describedby={rowDescribedBy(`${id}-every`, errorFor('interval'))}
            onChange={(e) => {
              const sweepInterval = Number(e.target.value)

              setChanged('interval')
              void save({ security: { ...config, sweepInterval } }, () => setSecuritySweepInterval(sweepInterval))
            }}
            className="rounded-md border border-border bg-surface px-2 py-1 text-sm"
          >
            {settings.securitySweepChoices.map((seconds) => (
              <option key={seconds} value={seconds}>
                {everyWords(seconds)}
                {seconds === securitySweepDefault ? ' (default)' : ''}
              </option>
            ))}
          </select>
        </SettingRow>
        <SwitchRow
          label="Generic secrets"
          controlId={`${id}-generic`}
          description="Passwords, generic API keys, and high-entropy strings, which GitHub’s default secret list leaves out, read once a day where secret scanning is on. Their provider can rarely say whether they still work."
          checked={config.genericSecrets}
          error={errorFor('generic')}
          onChange={(genericSecrets) => {
            setChanged('generic')
            void save({ security: { ...config, genericSecrets } }, () => setSecurityGenericSecrets(genericSecrets))
          }}
        />
      </Group>
      <LastSweep security={security} />
      <Unreadable status={security?.status ?? null} />
      <div className="flex flex-col gap-3">
        <SectionIntro title="Banners and prompts">They stay with every other banner and default prompt.</SectionIntro>
        <Group>
          <LinkRow
            label="Banners"
            description="Whether a new leaked secret, a new critical or high alert, and a fix’s alert closed each show a banner, in Settings → Notifications."
            go="Open Notifications"
            onOpen={() => {
              onOpenSetting('notifications', 'Security alerts')
            }}
          />
          <LinkRow
            label="Prompts"
            description="The prompt the Fix dialog starts with for each kind of alert, in Settings → Launching."
            go="Open Launching"
            onOpen={() => {
              onOpenSetting('launching', 'Prompt for Dependabot alerts')
            }}
          />
        </Group>
      </div>
      <Note>
        A change applies at once: a sweep already due under the new interval starts straight away. Security alerts
        (beta) itself is in Labs.
      </Note>
    </div>
  )
}

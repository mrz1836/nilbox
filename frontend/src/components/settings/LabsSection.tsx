import { useId, useState } from 'react'

import { errorMessage } from '../../lib/format'
import { capabilityLine } from '../../lib/security'
import { useOn } from '../../lib/useOn'
import { useQuery } from '../../lib/useQuery'
import { useSettingsSave } from '../../lib/useSettingsSave'
import {
  checkSecurityNow,
  securityStatus,
  setAutopilotEnabled,
  setSecurityEnabled,
  setSecurityGenericSecrets,
} from '../../platform'
import { CommandLine } from '../CommandLine'
import { ErrorText, quietButtonClass } from '../controls'
import { Spinner } from '../Spinner'
import { Group, SwitchRow } from './rows'
import type { SectionProps } from './types'

export interface LabsSectionProps extends SectionProps {
  // onLaunchChanged reads the prompt library again, as turning Security alerts (beta) on
  // adds the starters for security alerts to it.
  onLaunchChanged?: () => Promise<void>
}

// kindNames name the kinds of alert a scope problem is about.
const kindNames = {
  dependabot: 'Dependabot alerts',
  'code-scanning': 'Code scanning',
  'secret-scanning': 'Secret scanning',
} as const

// SecuritySweep says what the Security tab's sweep learned once its switch is on: the
// sweep the switch asked for under way ("Reading…", for as long as Go says it sweeps),
// then what it learned ("Dependabot alerts on 18 of 20 repositories, code scanning on 12,
// secret scanning on 12. Nothing open."), and each kind GitHub refused for want of a scope,
// with the command that grants it, and Check now. It reads the status again each time the
// tab changes, as that sweep ends.
function SecuritySweep() {
  const status = useQuery(() => securityStatus(), [], { log: 'could not read the Security tab’s sweep' })
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState('')

  useOn('security:updated', () => {
    void status.refetch()
  })

  const shown = status.data

  const check = () => {
    setChecking(true)
    setError('')
    checkSecurityNow().then(
      (st) => {
        setChecking(false)
        status.set(() => st)
      },
      (err: unknown) => {
        setChecking(false)
        setError(errorMessage(err))
      },
    )
  }

  if (shown === undefined) {
    return null
  }

  return (
    <div aria-live="polite" className="flex flex-col gap-2 px-1 text-xs text-muted">
      <div className="flex items-start gap-2">
        {(checking || shown.sweeping) && <Spinner className="mt-0.5 size-3 shrink-0" />}
        <p data-testid="security-sweep" className="min-w-0 flex-1 leading-relaxed">
          {checking || shown.sweeping ? 'Reading your repositories’ alerts…' : capabilityLine(shown)}
        </p>
        <button type="button" disabled={checking || shown.sweeping} onClick={check} className={quietButtonClass}>
          Check now
        </button>
      </div>
      {shown.error !== '' && <p className="text-warning">{shown.error}</p>}
      {shown.scopes.map((p) => (
        <div key={p.kind} className="flex flex-col gap-1">
          <p className="text-warning">
            {kindNames[p.kind]} is off where GitHub refused it for want of a scope. Grant one, then Check now:
          </p>
          <CommandLine command={p.command} />
        </div>
      ))}
      <ErrorText error={error} />
    </div>
  )
}

// LabsSection holds the parts of the app still being built, each off until the user turns
// it on, and saved as soon as it is switched: Autopilot (beta), which shows the Autopilot
// tab, its settings, and its marks, and runs its routines; and Security alerts (beta),
// which shows the Security tab, reads the alerts of the repositories the user clones and
// pins, and, while on, Generic secrets, whether the generic secret types are read too.
// Turned off, each is hidden and starts nothing new; what it kept stays as it is. Turning
// Security alerts on reads the prompt library again, which the switch gave the starters
// for security alerts; the switch itself starts the first sweep, once, which SecuritySweep
// says is reading until it ends, then what it learned.
export function LabsSection({ settings: stored, onSaved, onLaunchChanged }: LabsSectionProps) {
  const id = useId()
  const { settings, save, error } = useSettingsSave(stored, onSaved)
  const config = settings.autopilot
  const security = settings.security
  // changed is the switch changed last, beside which a refusal shows.
  const [changed, setChanged] = useState<'autopilot' | 'security' | 'generic'>('autopilot')

  const turnSecurity = async (enabled: boolean) => {
    setChanged('security')

    const result = await save({ security: { ...security, enabled } }, () => setSecurityEnabled(enabled))

    if (result.ok && enabled) {
      await onLaunchChanged?.()
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <Group>
        <SwitchRow
          label="Autopilot (beta)"
          controlId={`${id}-autopilot`}
          description="Routines that triage and fix pull requests for you. Still being built."
          checked={config.enabled}
          error={changed === 'autopilot' ? error : ''}
          onChange={(enabled) => {
            setChanged('autopilot')
            void save({ autopilot: { ...config, enabled } }, () => setAutopilotEnabled(enabled))
          }}
        />
        <SwitchRow
          label="Security alerts (beta)"
          controlId={`${id}-security`}
          description="A Security tab with the open Dependabot, code scanning, and secret scanning alerts of the repositories you clone and pin, grouped by what fixes them, and what is already happening about each. It reads them from GitHub, about a point a sweep for every 50 repositories, and never writes to an alert. Still being built."
          checked={security.enabled}
          error={changed === 'security' ? error : ''}
          onChange={(enabled) => {
            void turnSecurity(enabled)
          }}
        />
        {security.enabled && (
          <SwitchRow
            label="Generic secrets"
            controlId={`${id}-generic`}
            description="Passwords, generic API keys, and high-entropy strings, which GitHub’s default secret list leaves out, read once a day where secret scanning is on. Their provider can rarely say whether they still work."
            checked={security.genericSecrets}
            error={changed === 'generic' ? error : ''}
            onChange={(genericSecrets) => {
              setChanged('generic')
              void save({ security: { ...security, genericSecrets } }, () => setSecurityGenericSecrets(genericSecrets))
            }}
          />
        )}
      </Group>
      {security.enabled && <SecuritySweep />}
    </div>
  )
}

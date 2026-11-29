import { useId, useState } from 'react'

import type { SettingsSection } from '../../lib/settingsIndex'
import { useSettingsSave } from '../../lib/useSettingsSave'
import { setAutopilotEnabled, setSecurityEnabled } from '../../platform'
import { linkClass } from '../controls'
import { Group, SwitchRow } from './rows'
import type { SectionProps } from './types'

export interface LabsSectionProps extends SectionProps {
  // onLaunchChanged reads the prompt library again, as turning Security alerts (beta) on
  // adds the starters for security alerts to it.
  onLaunchChanged?: () => Promise<void>
  // onOpenSection turns to the section a switch shows while it is on; without it, its
  // line names none.
  onOpenSection?: ((section: SettingsSection) => void) | undefined
}

// Line is a switch's one line, and, while the switch is on, the way to the section of
// settings it shows.
function Line({
  text,
  section,
  on,
  onOpen,
}: {
  text: string
  section: string
  on: boolean
  onOpen: (() => void) | undefined
}) {
  return (
    <>
      {text}
      {on && onOpen !== undefined && (
        <>
          {' '}
          <button type="button" onClick={onOpen} className={linkClass}>
            Settings → {section}
          </button>
        </>
      )}
    </>
  )
}

// LabsSection holds the parts of the app still being built, each off until the user turns
// it on, and saved as soon as it is switched, each a switch and its one line, which, while
// it is on, ends with the way to its own section of settings: Autopilot (beta), which shows
// the Autopilot tab, its settings, and its marks, and runs its routines; and Security alerts
// (beta), which shows the Security tab and its settings (Settings → Security, where what its
// sweeps read shows), and reads the alerts of the repositories the user clones and pins. Turned off, each is hidden and starts nothing new;
// what it kept stays as it is. Turning Security alerts on reads the prompt library again,
// which the switch gave the starters for security alerts; the switch itself starts the
// first sweep, once.
export function LabsSection({ settings: stored, onSaved, onLaunchChanged, onOpenSection }: LabsSectionProps) {
  const id = useId()
  const { settings, save, error } = useSettingsSave(stored, onSaved)
  const config = settings.autopilot
  const security = settings.security
  // changed is the switch changed last, beside which a refusal shows.
  const [changed, setChanged] = useState<'autopilot' | 'security'>('autopilot')

  const turnSecurity = async (enabled: boolean) => {
    setChanged('security')

    const result = await save({ security: { ...security, enabled } }, () => setSecurityEnabled(enabled))

    if (result.ok && enabled) {
      await onLaunchChanged?.()
    }
  }

  return (
    <Group>
      <SwitchRow
        label="Autopilot (beta)"
        controlId={`${id}-autopilot`}
        description={
          <Line
            text="Routines that triage and fix pull requests for you. Still being built."
            section="Autopilot"
            on={config.enabled}
            onOpen={
              onOpenSection === undefined
                ? undefined
                : () => {
                    onOpenSection('autopilot')
                  }
            }
          />
        }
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
        description={
          <Line
            text="Open security alerts, grouped by what fixes them. Still being built."
            section="Security"
            on={security.enabled}
            onOpen={
              onOpenSection === undefined
                ? undefined
                : () => {
                    onOpenSection('security')
                  }
            }
          />
        }
        checked={security.enabled}
        error={changed === 'security' ? error : ''}
        onChange={(enabled) => {
          void turnSecurity(enabled)
        }}
      />
    </Group>
  )
}

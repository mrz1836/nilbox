import { useState } from 'react'

import { brand } from '../../generated/brand'
import { attempt } from '../../lib/call'
import { counted } from '../../lib/format'
import { terminals } from '../../lib/terminals'
import { useQuery } from '../../lib/useQuery'
import {
  paneStatus,
  setPaneAddsClones,
  setPaneShowsItem,
  setRunsTerminal,
  turnOffPaneAnalytics,
  turnOffPaneAttribution,
  type PaneStatus,
  type Settings,
} from '../../platform'
import { ErrorText, fieldClass, smallButtonClass } from '../controls'
import { ChoiceRow, Note, rowDescribedBy, SettingRow, SwitchRow } from './rows'

// paneMinVersion is the oldest Pane a launch opens in (pane.MinVersion in Go).
const paneMinVersion = '2.4.221'

// runsTerminals are the terminals followed runs can open in: every one but Pane, the one
// that hosts launches itself.
const runsTerminals = terminals.filter((t) => t.id !== 'pane')

// automatic is the select's value for Automatic, stored as no terminal (null).
const automatic = ''

// The words for the login shells a launch's command works in.
const shells = 'zsh, bash, sh, ksh, dash, or fish'

// PaneSwitch is one of Pane's own switches the block turns off.
type PaneSwitch = 'analytics' | 'attribution'

// Line is a line the block says of Pane, as a warning when a launch can't use it as it is.
interface Line {
  text: string
  warning: boolean
}

// installLine says what is installed: no Pane, one too old for a launch, or the version and
// whether it runs, and whether its own settings could be read yet.
function installLine(s: PaneStatus): Line {
  if (!s.installed) {
    return { text: 'Pane isn’t installed. Install it, or choose another terminal above.', warning: true }
  }

  if (s.tooOld) {
    return {
      text: `Pane ${s.version} is older than ${paneMinVersion}, the oldest that keeps its analytics off when asked. Update Pane, then launch again.`,
      warning: true,
    }
  }

  const opened = s.known ? '' : ' It hasn’t been opened yet, so its own settings show here once it has.'

  return {
    text: `Pane ${s.version} is ${s.running ? 'running' : 'installed, and not running'}.${opened}`,
    warning: false,
  }
}

// shellLine says the login shell Pane types into isn't one a launch works in, or '' when it
// is.
function shellLine(s: PaneStatus): string {
  if (s.shellSupported) {
    return ''
  }

  if (s.shell === '') {
    return `No login shell could be found for Pane, and ${brand.name}’s launches need ${shells} there. Choose another terminal above.`
  }

  const name = s.shell.slice(s.shell.lastIndexOf('/') + 1)

  return `Pane runs your login shell, ${name}, and ${brand.name}’s launches need ${shells} there. Choose another terminal above.`
}

interface PaneSwitchRowProps {
  label: string
  // id is the row's own, which its error's id starts with.
  id: string
  description: string
  // on is the switch as Pane's config has it, or undefined until it is read.
  on: boolean | undefined
  busy: boolean
  error: string
  onTurnOff: () => void
}

// PaneSwitchRow is one of Pane's own switches: On or Off as Pane's config says, with Turn off
// while it is on, and why a turn-off was refused under it.
function PaneSwitchRow({ label, id, description, on, busy, error, onTurnOff }: PaneSwitchRowProps) {
  const errorId = `${id}-error`

  return (
    <ChoiceRow label={label} description={description} error={error} errorId={errorId}>
      <div className="flex shrink-0 items-center gap-2">
        {on !== undefined && <span className="text-sm text-muted">{on ? 'On' : 'Off'}</span>}
        {on === true && (
          <button
            type="button"
            disabled={busy}
            aria-label={`Turn off ${label}`}
            aria-describedby={error === '' ? undefined : errorId}
            onClick={onTurnOff}
            className={smallButtonClass}
          >
            Turn off
          </button>
        )}
      </div>
    </ChoiceRow>
  )
}

interface PaneSettingsProps {
  // id is the section's own, which each row's id starts with.
  id: string
  settings: Settings
  // store saves one change, showing why it was refused under its field, as errorOf reads it.
  store: (field: string, change: Partial<Settings>, call: () => PromiseLike<Settings>) => Promise<void>
  errorOf: (field: string) => string
}

// PaneSettings is Settings → Launching's block for Pane, shown while Pane is the terminal:
// what is installed and the login shell Pane types into, then where followed runs open,
// whether a launch adds a clone Pane lacks and opens the item's page beside the agent, Pane's
// own analytics and commit attribution, each turned off here while Pane is quit, and what Pane
// does that the user should know: Notify, pausing panes, and what the app tells Pane. Pane is
// read as the block opens, and again after a turn-off, from what that returns.
export function PaneSettings({ id, settings, store, errorOf }: PaneSettingsProps) {
  const status = useQuery(() => paneStatus(), [])
  const [busy, setBusy] = useState<Record<PaneSwitch, boolean>>({ analytics: false, attribution: false })
  const [refused, setRefused] = useState<Record<PaneSwitch, string>>({ analytics: '', attribution: '' })
  const s = status.data
  // read is Pane's config as last read, or undefined while it isn't known.
  const read = s?.known === true ? s : undefined
  const install = s === undefined ? null : installLine(s)
  const shell = s === undefined ? '' : shellLine(s)

  const turnOff = async (which: PaneSwitch) => {
    setBusy((was) => ({ ...was, [which]: true }))
    setRefused((was) => ({ ...was, [which]: '' }))

    const result = await attempt(which === 'analytics' ? turnOffPaneAnalytics() : turnOffPaneAttribution())

    setBusy((was) => ({ ...was, [which]: false }))

    if (result.ok) {
      status.set(() => result.data)
    } else {
      setRefused((was) => ({ ...was, [which]: result.error }))
    }
  }

  const clones =
    read?.repoAgentsMd === true ? (
      <span className="text-warning">
        Pane is set to write its instructions into your repositories’ AGENTS.md files, so {brand.name} won’t add clones
        to it, or launch there, until “Publish Pane instructions to AGENTS.md” is off in Pane’s settings.
      </span>
    ) : (
      'A launch adds its clone to Pane when Pane doesn’t have it yet, and changes nothing in the clone. Off, add each clone in Pane yourself.'
    )

  return (
    <>
      <div className="flex flex-col gap-1 px-4 py-3.5">
        {s === undefined && status.error === '' && <p className="text-xs text-muted">Checking Pane…</p>}
        {install !== null && (
          <p className={`text-xs ${install.warning ? 'text-warning' : 'text-muted'}`}>{install.text}</p>
        )}
        {shell !== '' && <p className="text-xs text-warning">{shell}</p>}
        <ErrorText error={status.error} />
      </div>
      <SettingRow
        label="Runs open in"
        controlId={`${id}-runs`}
        description="Where Release, Hooks, Repo scripts, and Deps open their runs, since Pane hosts launches alone. Automatic is the first of the others that’s installed."
        error={errorOf('runsTerminal')}
      >
        <select
          id={`${id}-runs`}
          aria-describedby={rowDescribedBy(`${id}-runs`, errorOf('runsTerminal'))}
          value={settings.runsTerminal ?? automatic}
          onChange={(e) => {
            const value = e.target.value
            const runsTerminal = value === automatic ? null : runsTerminals.find((t) => t.id === value)?.id

            if (runsTerminal !== undefined) {
              void store('runsTerminal', { runsTerminal }, () => setRunsTerminal(runsTerminal))
            }
          }}
          className={fieldClass}
        >
          <option value={automatic}>Automatic</option>
          {runsTerminals.map((t) => (
            <option key={t.id} value={t.id}>
              {t.label}
            </option>
          ))}
        </select>
      </SettingRow>
      <SwitchRow
        label="Add clones to Pane"
        controlId={`${id}-pane-clones`}
        description={clones}
        error={errorOf('paneAddsClones')}
        checked={settings.paneAddsClones}
        onChange={(paneAddsClones) => {
          void store('paneAddsClones', { paneAddsClones }, () => setPaneAddsClones(paneAddsClones))
        }}
      />
      <SwitchRow
        label="Show the item beside the agent"
        controlId={`${id}-pane-page`}
        description="A new pane opens the pull request’s or issue’s GitHub page beside the agent, once. Pane’s browser needs you signed in to GitHub there for a private repository’s."
        error={errorOf('paneShowsItem')}
        checked={settings.paneShowsItem}
        onChange={(paneShowsItem) => {
          void store('paneShowsItem', { paneShowsItem }, () => setPaneShowsItem(paneShowsItem))
        }}
      />
      <PaneSwitchRow
        label="Pane’s analytics"
        id={`${id}-pane-analytics`}
        description="Pane’s own “Allow product analytics,” under Privacy in Pane’s settings."
        on={read?.analytics}
        busy={busy.analytics}
        error={refused.analytics}
        onTurnOff={() => {
          void turnOff('analytics')
        }}
      />
      <PaneSwitchRow
        label="Pane’s commit attribution and footer"
        id={`${id}-pane-attribution`}
        description={`Pane as the committer in its own terminals, and the footer its commit button adds, under Worktrees & Git in Pane’s settings. ${brand.name}’s launches unset Pane’s committer either way.`}
        on={read === undefined ? undefined : read.attribution || read.footer}
        busy={busy.attribution}
        error={refused.attribution}
        onTurnOff={() => {
          void turnOff('attribution')
        }}
      />
      <div className="flex flex-col gap-2 px-4 py-3.5">
        {read?.notify === true && (
          <Note>
            Pane’s Notify adds instructions to your global CLAUDE.md and AGENTS.md, so agents ask through Pane’s cards.
            Turn it off in Pane’s settings if you don’t keep Pane open.
          </Note>
        )}
        {read?.autoPause === true && (
          <Note>
            Pane pauses a pane nobody has used for {counted(read.autoPauseHours, 'hour', 'hours')}, which stops its
            agent. Resume it from {brand.name}; Pane’s own resume only shows a note.
          </Note>
        )}
        <Note>
          {brand.name} tells Pane repository names, item numbers, and folders only, and turns off Pane’s tracking for
          everything it starts.
        </Note>
      </div>
    </>
  )
}

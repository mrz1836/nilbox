import { useEffect, useEffectEvent, useRef, useState } from 'react'

import { brand } from '../../generated/brand'
import { attempt } from '../../lib/call'
import { counted } from '../../lib/format'
import { terminals } from '../../lib/terminals'
import { useQuery } from '../../lib/useQuery'
import { setPaneAddsClones, setPaneShowsItem, setRunsTerminal, type Settings } from '../../platform'
import { paneStatus, turnOffPaneAnalytics, turnOffPaneAttribution, type PaneStatus } from '../../platform/pane'
import { ErrorText, fieldClass, smallButtonClass } from '../controls'
import { ChoiceRow, joinIds, Note, rowDescribedBy, SettingRow, SwitchRow } from './rows'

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

// installLine says what is installed: no Pane, one too old for a launch, one that runs
// without answering, or the version and whether it runs, and whether its own settings could
// be read yet.
function installLine(s: PaneStatus): Line {
  if (!s.installed) {
    return {
      text: 'Pane isn’t installed. Install it from runpane.com, or choose another terminal above.',
      warning: true,
    }
  }

  if (s.tooOld) {
    return {
      text: `Pane ${s.version} is older than ${paneMinVersion}, the oldest that keeps its analytics off when asked. Update Pane.`,
      warning: true,
    }
  }

  if (s.notAnswering) {
    return { text: 'Pane is running but isn’t answering. Quit and reopen it.', warning: true }
  }

  const opened =
    s.known || s.configError !== '' ? '' : ' It hasn’t been opened yet, so its own settings show here once it has.'

  return {
    text: `Pane ${s.version} is ${s.running ? 'running' : 'installed, and not running'}.${opened}`,
    warning: false,
  }
}

// warnings are the lines that say what keeps a launch from opening in Pane as it is: a login
// shell a launch doesn't work in, Pane's settings file that can't be read, and Pane set to
// write into repositories' AGENTS.md files.
function warnings(s: PaneStatus): string[] {
  const out: string[] = []

  if (!s.shellSupported) {
    const name = s.shell.slice(s.shell.lastIndexOf('/') + 1)

    out.push(
      s.shell === ''
        ? `No login shell could be found for Pane, and ${brand.name}’s launches need ${shells} there. Choose another terminal above.`
        : `Pane runs your login shell, ${name}, and ${brand.name}’s launches need ${shells} there. Choose another terminal above.`,
    )
  }

  if (s.installed && s.configError !== '') {
    out.push(s.configError)
  }

  if (s.installed && s.known && s.repoAgentsMd) {
    out.push(
      'Pane is set to write its instructions into your repositories’ AGENTS.md files, which an agent could commit into a pull request. Turn off “Publish Pane instructions to AGENTS.md” in Pane’s settings, or choose another terminal above.',
    )
  }

  return out
}

interface PaneSwitchRowProps {
  label: string
  // id is the row's own, which its description's and error's ids start with.
  id: string
  description: string
  // on is the switch as Pane's config has it, or undefined while that isn't known.
  on: boolean | undefined
  // offers is whether Turn off is offered while the switch is on.
  offers: boolean
  busy: boolean
  error: string
  // focused moves the focus to the switch's state: it was just turned off, and Turn off,
  // which had the focus, is gone.
  focused: boolean
  onTurnOff: () => void
}

// PaneSwitchRow is one of Pane's own switches: On or Off as Pane's config says, in a live
// region named for the switch that announces a change, with Turn off while it is on and
// offered, and why a turn-off was refused under it. Both the state and Turn off are
// described by the row's help.
function PaneSwitchRow({ label, id, description, on, offers, busy, error, focused, onTurnOff }: PaneSwitchRowProps) {
  const descriptionId = `${id}-help`
  const errorId = `${id}-error`
  const state = useRef<HTMLSpanElement>(null)

  useEffect(() => {
    if (focused) {
      state.current?.focus()
    }
  }, [focused])

  return (
    <ChoiceRow label={label} description={description} descriptionId={descriptionId} error={error} errorId={errorId}>
      <div className="flex shrink-0 items-center gap-2">
        <span
          ref={state}
          role="status"
          aria-live="polite"
          aria-label={label}
          aria-describedby={descriptionId}
          tabIndex={-1}
          className="text-sm text-muted outline-none"
        >
          {on === undefined ? '' : on ? 'On' : 'Off'}
        </span>
        {on === true && offers && (
          <button
            type="button"
            disabled={busy}
            aria-label={`Turn off ${label}`}
            aria-describedby={joinIds(descriptionId, error !== '' && errorId)}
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
// what is installed, and what keeps a launch from opening in it; then where followed runs
// open, whether a launch adds a clone Pane lacks and opens the item's page beside the agent,
// Pane's own analytics and commit attribution, each turned off here while Pane is quit; and
// what Pane does that the user should know: Notify, pausing panes, and what the app tells
// Pane. Pane is read as the block opens, again whenever the window comes back to the front
// and after a refused turn-off, and a turn-off shows the status it returns.
export function PaneSettings({ id, settings, store, errorOf }: PaneSettingsProps) {
  const status = useQuery(() => paneStatus(), [])
  const [busy, setBusy] = useState<Record<PaneSwitch, boolean>>({ analytics: false, attribution: false })
  const [refused, setRefused] = useState<Record<PaneSwitch, string>>({ analytics: '', attribution: '' })
  const [focused, setFocused] = useState<PaneSwitch | null>(null)
  const s = status.data
  // installed is the status of a Pane that is installed, and read its switches as its config
  // has them: a config an uninstalled Pane left behind needs no turning off.
  const installed = s?.installed === true ? s : undefined
  const read = installed?.known === true ? installed : undefined
  const install = s === undefined ? null : installLine(s)

  const readAgain = useEffectEvent(() => {
    void status.refetch()
  })

  useEffect(() => {
    const onFocus = () => {
      readAgain()
    }

    window.addEventListener('focus', onFocus)

    return () => {
      window.removeEventListener('focus', onFocus)
    }
  }, [])

  const turnOff = async (which: PaneSwitch) => {
    setBusy((was) => ({ ...was, [which]: true }))
    setRefused((was) => ({ ...was, [which]: '' }))
    setFocused(null)

    const result = await attempt(which === 'analytics' ? turnOffPaneAnalytics() : turnOffPaneAttribution())

    setBusy((was) => ({ ...was, [which]: false }))

    if (result.ok) {
      status.set(() => result.data)
      setFocused(which)
    } else {
      setRefused((was) => ({ ...was, [which]: result.error }))
      void status.refetch()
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
        {s !== undefined &&
          warnings(s).map((line) => (
            <p key={line} className="text-xs text-warning">
              {line}
            </p>
          ))}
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
        description="A new pane opens the pull request’s or issue’s GitHub page beside the agent, once. For a private repository, Pane’s browser needs you signed in to GitHub."
        error={errorOf('paneShowsItem')}
        checked={settings.paneShowsItem}
        onChange={(paneShowsItem) => {
          void store('paneShowsItem', { paneShowsItem }, () => setPaneShowsItem(paneShowsItem))
        }}
      />
      <PaneSwitchRow
        label="Pane’s analytics"
        id={`${id}-pane-analytics`}
        description={
          read?.tooOld === true
            ? `Pane’s own “Allow product analytics,” under Privacy in Pane’s settings. Update Pane to turn it off here: before ${paneMinVersion}, Pane can turn it back on by itself.`
            : 'Pane’s own “Allow product analytics,” under Privacy in Pane’s settings.'
        }
        on={read?.analytics}
        offers={read?.tooOld === false}
        busy={busy.analytics}
        error={refused.analytics}
        focused={focused === 'analytics'}
        onTurnOff={() => {
          void turnOff('analytics')
        }}
      />
      <PaneSwitchRow
        label="Pane’s commit attribution and footer"
        id={`${id}-pane-attribution`}
        description={`Pane as the committer in its own terminals, and the footer its commit button adds, under Worktrees & Git in Pane’s settings. ${brand.name}’s launches unset Pane’s committer either way.`}
        on={read === undefined ? undefined : read.attribution || read.footer}
        offers
        busy={busy.attribution}
        error={refused.attribution}
        focused={focused === 'attribution'}
        onTurnOff={() => {
          void turnOff('attribution')
        }}
      />
      <div className="flex flex-col gap-2 px-4 py-3.5">
        {installed?.notify === true && (
          <Note>
            Pane’s Notify adds instructions to your global CLAUDE.md and AGENTS.md, so agents ask through Pane’s cards.
            Turn it off in Pane’s settings if you don’t keep Pane open.
          </Note>
        )}
        {installed?.autoPause === true && (
          <Note>
            Pane pauses a pane nobody has used for {counted(installed.autoPauseHours, 'hour', 'hours')}, which stops its
            agent. Resume it from {brand.name}; Pane’s own resume only shows a note.
          </Note>
        )}
        <Note>
          {brand.name} tells Pane only repository names, item numbers, prompt names, folders, the launch script’s path,
          and pane and tab titles, and the item’s GitHub address while Show the item beside the agent is on. It turns
          off Pane’s tracking for everything it starts.
        </Note>
      </div>
    </>
  )
}

import { useId, useState } from 'react'

import { alertKindInfo, alertKinds, coversAlert } from '../../lib/alertPrompts'
import { attempt } from '../../lib/call'
import { kindPlural, promptApplies, situationInfo, situations, type PullSituation } from '../../lib/launch'
import { terminalNote, terminals } from '../../lib/terminals'
import { useSettingsSave } from '../../lib/useSettingsSave'
import {
  setAlertDefault,
  setDefaultAgent,
  setDefaultProfile,
  setClaudeAPIKey,
  setCodexAPIKey,
  setCodexEffort,
  setCodexFast,
  setDefaultPrompt,
  setFollowSessions,
  setSlotDefault,
  setTerminal,
  setWorktreeDefault,
  type AgentID,
  type AgentInfo,
  type DefaultPrompts,
  type ItemKind,
  type Profile,
  type Prompt,
  type PromptAlertKind,
  type Settings,
} from '../../platform'
import { fieldClass } from '../controls'
import { PaneSettings } from './PaneSettings'
import { Group, rowDescribedBy, SettingRow, SwitchRow } from './rows'
import type { SectionProps } from './types'

interface LaunchingSectionProps extends SectionProps {
  // agents are the coding agents, each with whether it is installed.
  agents: readonly AgentInfo[]
  profiles: readonly Profile[]
  prompts: readonly Prompt[]
  // defaultPrompts is null until it has loaded.
  defaultPrompts: DefaultPrompts | null
  // onLaunchChanged reloads the prompts and launch defaults after a change; it resolves
  // once they are in.
  onLaunchChanged: () => Promise<void>
}

// LaunchingSection holds the app defaults every launch starts from: the terminal, with
// Pane's own block while Pane is the one, the coding agent and each agent's profile, the
// prompt for each kind of item and for each
// situation a pull request can be in, the prompt a fix of each kind of security alert
// starts with while the Security tab is on, and whether a session runs in a worktree. Each
// is saved as soon as it changes, with why a change was refused shown under its row.
export function LaunchingSection({
  settings: stored,
  agents,
  profiles,
  prompts,
  defaultPrompts,
  onSaved,
  onLaunchChanged,
}: LaunchingSectionProps) {
  const id = useId()
  const { settings, save } = useSettingsSave(stored, onSaved)
  const [errors, setErrors] = useState<Record<string, string>>({})

  // shows sets the message under one field: why its change was refused, or ''.
  const shows = (field: string, message: string) => {
    setErrors((was) => ({ ...was, [field]: message }))
  }

  // errorOf is the message under one field, or ''.
  const errorOf = (field: string) => errors[field] ?? ''

  // store saves one change, showing why it was refused under its field.
  const store = async (field: string, change: Partial<Settings>, call: () => PromiseLike<Settings>) => {
    shows(field, '')

    const result = await save(change, call)

    if (!result.ok) {
      shows(field, result.error)
    }
  }

  // savePrompt makes a prompt the app's default for a kind of item, then loads the
  // prompts again, since which one is the default shows in the library.
  const savePrompt = async (kind: ItemKind, promptId: number) => {
    shows(kind, '')

    const result = await attempt(setDefaultPrompt(kind, promptId))

    if (result.ok) {
      await onLaunchChanged()
    } else {
      shows(kind, result.error)
    }
  }

  // saveSituation makes a prompt the app's default for a pull request's situation, or with
  // 0 leaves the situation the pull request's prompt, then loads the prompts again.
  const saveSituation = async (situation: PullSituation, promptId: number) => {
    shows(situation, '')

    const result = await attempt(setSlotDefault(situation, promptId))

    if (result.ok) {
      await onLaunchChanged()
    } else {
      shows(situation, result.error)
    }
  }

  // saveAlert makes a prompt for security alerts the default for a kind of alert, then
  // loads the prompts again.
  const saveAlert = async (kind: PromptAlertKind, promptId: number) => {
    const field = `alert-${kind}`

    shows(field, '')

    const result = await attempt(setAlertDefault(kind, promptId))

    if (result.ok) {
      await onLaunchChanged()
    } else {
      shows(field, result.error)
    }
  }

  // terminalHelp is what the chosen terminal needs before its first launch, as the setup
  // says it: iTerm2's permission, or Warp's welcome; '' for Terminal.app.
  const terminalHelp = terminalNote(settings.terminal, settings.paneAddsClones)

  return (
    <Group>
      <SettingRow
        label="Terminal"
        controlId={`${id}-terminal`}
        description={
          <>
            The app new sessions open in.
            {terminalHelp !== '' && (
              <>
                {' '}
                <span className="mt-1 block">{terminalHelp}</span>
              </>
            )}
          </>
        }
        error={errorOf('terminal')}
      >
        <select
          id={`${id}-terminal`}
          aria-describedby={rowDescribedBy(`${id}-terminal`, errorOf('terminal'))}
          value={settings.terminal}
          onChange={(e) => {
            const terminal = terminals.find((t) => t.id === e.target.value)?.id

            if (terminal !== undefined) {
              void store('terminal', { terminal }, () => setTerminal(terminal))
            }
          }}
          className={fieldClass}
        >
          {terminals.map((t) => (
            <option key={t.id} value={t.id}>
              {t.label}
            </option>
          ))}
        </select>
      </SettingRow>
      {settings.terminal === 'pane' && <PaneSettings id={id} settings={settings} store={store} errorOf={errorOf} />}
      <SettingRow
        label="Default agent"
        controlId={`${id}-agent`}
        description="The coding agent a launch starts, unless an org or repository chooses another. Each launch can switch."
        error={errorOf('agent')}
      >
        <select
          id={`${id}-agent`}
          aria-describedby={rowDescribedBy(`${id}-agent`, errorOf('agent'))}
          value={settings.defaultAgent}
          onChange={(e) => {
            const defaultAgent = agents.find((a) => a.id === e.target.value)?.id

            if (defaultAgent !== undefined) {
              void store('agent', { defaultAgent }, () => setDefaultAgent(defaultAgent))
            }
          }}
          className={fieldClass}
        >
          {agents.map((a) => (
            <option key={a.id} value={a.id}>
              {a.installed ? a.name : `${a.name} (not installed)`}
            </option>
          ))}
        </select>
      </SettingRow>
      {agents.map((a) => {
        const key = a.id as Exclude<AgentID, ''>
        const own = profiles.filter((p) => p.agent === a.id)
        const field = `profile-${key}`

        return (
          <SettingRow
            key={a.id}
            label={`${a.name} profile`}
            controlId={`${id}-${field}`}
            description={
              own.length === 0
                ? `No ${a.name} profiles were found: run ${a.command} once so it makes ~/${a.configDir}.`
                : `The ${a.name} profile a launch uses, unless an org or repository chooses another.`
            }
            error={errorOf(field)}
          >
            <select
              id={`${id}-${field}`}
              aria-describedby={rowDescribedBy(`${id}-${field}`, errorOf(field))}
              value={settings.defaultProfiles[key] ?? ''}
              disabled={own.length === 0}
              onChange={(e) => {
                const name = e.target.value
                const defaultProfiles = { ...settings.defaultProfiles, [key]: name }

                void store(field, { defaultProfiles }, () => setDefaultProfile(key, name))
              }}
              className={fieldClass}
            >
              {own.map((p) => (
                <option key={p.name} value={p.name}>
                  {p.name}
                </option>
              ))}
            </select>
          </SettingRow>
        )
      })}
      {(['pr', 'issue'] as const).map((kind) => (
        <SettingRow
          key={kind}
          label={kind === 'pr' ? 'Prompt for pull requests' : 'Prompt for issues'}
          controlId={`${id}-prompt-${kind}`}
          description={`What a launch on ${kindPlural(kind)} asks, unless an org or repository chooses another. Edit prompts on the Prompts tab.`}
          error={errorOf(kind)}
        >
          <select
            id={`${id}-prompt-${kind}`}
            aria-describedby={rowDescribedBy(`${id}-prompt-${kind}`, errorOf(kind))}
            value={defaultPrompts === null ? 0 : defaultPrompts[kind]}
            disabled={defaultPrompts === null}
            onChange={(e) => {
              void savePrompt(kind, Number(e.target.value))
            }}
            className={fieldClass}
          >
            {prompts
              .filter((p) => promptApplies(p, kind))
              .map((p) => (
                <option key={p.id} value={p.id}>
                  {p.nickname}
                </option>
              ))}
          </select>
        </SettingRow>
      ))}
      {situations.map((situation) => {
        const { when, who, app } = situationInfo[situation]

        return (
          <SettingRow
            key={situation}
            label={`Prompt ${when}`}
            controlId={`${id}-prompt-${situation}`}
            description={`What the agent button asks on ${who}, unless an org or repository chooses another.`}
            error={errorOf(situation)}
          >
            <select
              id={`${id}-prompt-${situation}`}
              aria-describedby={rowDescribedBy(`${id}-prompt-${situation}`, errorOf(situation))}
              value={defaultPrompts === null ? 0 : defaultPrompts[app]}
              disabled={defaultPrompts === null}
              onChange={(e) => {
                void saveSituation(situation, Number(e.target.value))
              }}
              className={fieldClass}
            >
              <option value={0}>Same as pull requests</option>
              {prompts
                .filter((p) => promptApplies(p, 'pr'))
                .map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.nickname}
                  </option>
                ))}
            </select>
          </SettingRow>
        )
      })}
      {settings.security.enabled &&
        alertKinds.map((kind) => {
          const { plural, field } = alertKindInfo[kind]
          const covering = prompts.filter((p) => coversAlert(p, kind))
          const errorKey = `alert-${kind}`

          return (
            <SettingRow
              key={kind}
              label={`Prompt for ${plural}`}
              controlId={`${id}-prompt-${errorKey}`}
              description={
                covering.length === 0
                  ? `No prompt covers ${plural} yet. Make one for security alerts on the Prompts tab.`
                  : `What the Fix dialog on the Security tab starts with for ${plural}. Edit prompts on the Prompts tab.`
              }
              error={errorOf(errorKey)}
            >
              <select
                id={`${id}-prompt-${errorKey}`}
                aria-describedby={rowDescribedBy(`${id}-prompt-${errorKey}`, errorOf(errorKey))}
                value={defaultPrompts === null ? 0 : defaultPrompts.alerts[field]}
                disabled={defaultPrompts === null || covering.length === 0}
                onChange={(e) => {
                  void saveAlert(kind, Number(e.target.value))
                }}
                className={fieldClass}
              >
                {covering.length === 0 && <option value={0}>None</option>}
                {covering.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.nickname}
                  </option>
                ))}
              </select>
            </SettingRow>
          )
        })}
      <SwitchRow
        label="Start in a worktree"
        controlId={`${id}-worktree`}
        description="Presets each row's “Start in a worktree” box. You can still change it per launch. How worktrees are cleaned up is under Worktrees."
        error={errorOf('worktree')}
        checked={settings.worktreeDefault}
        onChange={(worktreeDefault) => {
          void store('worktree', { worktreeDefault }, () => setWorktreeDefault(worktreeDefault))
        }}
      />
      <SwitchRow
        label="Follow agent sessions"
        controlId={`${id}-follow`}
        description="Each item's card shows what its Claude Code or Codex session is doing (working, waiting for you, or done) and what it last said, read from the agent on this Mac. Turn it off and nothing asks the agents; launches are still remembered."
        error={errorOf('follow')}
        checked={settings.followSessions}
        onChange={(followSessions) => {
          void store('follow', { followSessions }, () => setFollowSessions(followSessions))
        }}
      />
      <SwitchRow
        label="Set Codex’s effort at launch"
        controlId={`${id}-codex-effort`}
        description="Passes Codex the effort a launch resolves to. Codex takes it only as a config override (-c), and runs a session started with one outside its app server, so the card can’t show when it waits for you. Off, Codex uses the effort in its own config, which you change in a session with /model."
        error={errorOf('codexEffort')}
        checked={settings.codexEffort}
        onChange={(codexEffort) => {
          void store('codexEffort', { codexEffort }, () => setCodexEffort(codexEffort))
        }}
      />
      <SwitchRow
        label="Start Codex in Fast mode"
        controlId={`${id}-codex-fast`}
        description="Presets each Codex launch’s Fast mode, which you can still change per launch. It is a config override too, with the same cost: the card can’t show when the session waits for you. Off, turn it on in a session with /fast."
        error={errorOf('codexFast')}
        checked={settings.codexFast}
        onChange={(codexFast) => {
          void store('codexFast', { codexFast }, () => setCodexFast(codexFast))
        }}
      />
      <SwitchRow
        label="Use an API key for Claude Code when one is set"
        controlId={`${id}-claude-api-key`}
        description="Off: Claude Code uses the profile’s own sign-in. On: an API key from your shell is used, and billed to that key."
        error={errorOf('claudeApiKey')}
        checked={settings.claudeApiKey}
        onChange={(claudeApiKey) => {
          void store('claudeApiKey', { claudeApiKey }, () => setClaudeAPIKey(claudeApiKey))
        }}
      />
      <SwitchRow
        label="Use an API key for Codex when one is set"
        controlId={`${id}-codex-api-key`}
        description="Off: Codex uses the profile’s own sign-in. On: an API key from your shell is used, and billed to that key."
        error={errorOf('codexApiKey')}
        checked={settings.codexApiKey}
        onChange={(codexApiKey) => {
          void store('codexApiKey', { codexApiKey }, () => setCodexAPIKey(codexApiKey))
        }}
      />
    </Group>
  )
}

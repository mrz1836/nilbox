import { useId, type ReactNode } from 'react'

import { agentOf, effortLabel, modelLabel, planToggleLabel, promptApplies, sourceLabel } from '../lib/launch'
import { savableChoices, withAgent, type Choices, type SaveStatus } from '../lib/launchChoices'
import type { AgentID, AgentInfo, LaunchSetting, Profile, Prompt, Resolution } from '../platform'
import { buttonClass, linkClass, primaryButtonClass, quietButtonClass, smallButtonClass } from './controls'
import { AlertIcon, StarIcon, TerminalIcon } from './icons'
import { LaunchPreviewSection, type LaunchSubject } from './LaunchPreviewSection'

// ResolvedLaunch is what a launch's settings resolve to, each with where it came from: an
// item's Resolution, or a repository's, whose kind is ''. The launch options read the kind
// from their subject, never from it.
export type ResolvedLaunch = Omit<Resolution, 'kind'>

export interface LaunchMenuProps {
  // subject is what the launch is for: an item, or a repository, which offers only the
  // prompts for repositories, always makes a worktree, and saves nothing as a default.
  subject: LaunchSubject
  // resolved is what the subject's settings resolve to with the chosen prompt and profile;
  // its inherited values are what each setting shows as its default.
  resolved: ResolvedLaunch
  choices: Choices
  onChoices: (c: Choices) => void
  // agents are the coding agents a launch can start, each with whether it is installed.
  agents: readonly AgentInfo[]
  profiles: readonly Profile[]
  prompts: readonly Prompt[]
  // agentName names the coding agent the launch starts, as in "Claude".
  agentName: string
  onLaunch: () => void
  // busy reports a launch or a clone running for the item, which holds Open back.
  busy: boolean
  // onSave saves the choices as defaults for the repository, or for its whole owner.
  onSave: (scope: 'repo' | 'org') => void
  // saving reports a save, or its undo, under way.
  saving: boolean
  // status reports the last save, or null.
  status: SaveStatus | null
  // onUndo puts back the defaults the last save replaced, or is null when there is no
  // save to take back.
  onUndo: (() => void) | null
  // resolveError says why the settings under the chosen prompt and profile could not be
  // worked out, or ''.
  resolveError: string
  onManagePrompts: () => void
  // onCancel closes the options without launching.
  onCancel: () => void
  // tell says whether a fix pass launched here may tell the pull request's author on
  // GitHub, a person's pull request the user didn't open (allowed), and whether it does with
  // no choice made (byDefault): as Settings → Reviewing says on a teammate's, never on an
  // outside contributor's. Without it, as for a repository, the options offer no choice.
  tell?: { allowed: boolean; byDefault: boolean }
}

export interface PromptChoiceProps {
  // id names the select, and the line under it.
  id: string
  // value is the prompt chosen, and options the prompts offered, each with its words.
  value: number
  options: readonly { id: number; label: string }[]
  // about says the chosen prompt whole, under the select, '' for nothing more to say.
  about: string
  disabled?: boolean
  onChange: (id: number) => void
  // onManage opens the prompts on the Prompts page; without it the section offers none.
  onManage?: (() => void) | undefined
}

// PromptChoice is the launch options' Prompt: its heading, Manage, the select the dialog's
// focus starts on, and the chosen prompt said whole under it. An item's launch options and
// the Security tab's Fix dialog choose their prompt with it.
export function PromptChoice({ id, value, options, about, disabled = false, onChange, onManage }: PromptChoiceProps) {
  return (
    <>
      <div className="flex items-baseline justify-between">
        <label htmlFor={`${id}-prompt`} className={launchSectionTitle}>
          Prompt
        </label>
        {onManage !== undefined && (
          <button type="button" onClick={onManage} className={quietButtonClass}>
            Manage
          </button>
        )}
      </div>
      <div className="flex flex-col gap-1 px-2">
        {/* The dialog opens with focus on the prompt, the choice most often changed. A
            select keeps the dialog one size however many prompts there are, and its menu
            shows every one. */}
        <select
          id={`${id}-prompt`}
          data-initial-focus
          value={value}
          disabled={disabled}
          aria-describedby={about === '' ? undefined : `${id}-prompt-about`}
          onChange={(e) => {
            onChange(Number(e.target.value))
          }}
          className="w-full truncate rounded-md border border-border bg-surface px-2 py-1.5 text-sm font-medium"
        >
          {options.map((p) => (
            <option key={p.id} value={p.id}>
              {p.label}
            </option>
          ))}
        </select>
        {about !== '' && (
          <p id={`${id}-prompt-about`} className="line-clamp-2 text-xs text-muted">
            {about}
          </p>
        )}
      </div>
    </>
  )
}

// launchSectionTitle heads each section of the launch options, as Agent and Profile, and
// the upgrade's choice in the Deps page's dialog.
export const launchSectionTitle = 'px-2 pb-1 text-caption font-semibold tracking-wide text-muted uppercase'

// saveButtonClass is the footer's save buttons: small, but outlined, so they read as
// buttons beside the dialog's own. Each may shrink, its name cut short, so a long
// repository or owner never pushes the footer's buttons over.
const saveButtonClass = `${smallButtonClass} max-w-40 min-w-0`
const overrideHelp = "Lifts the outside-contributor restriction; keeps the profile's plan and permission settings."

// defaultLabel names a setting's default: its value and where it comes from.
function defaultLabel(s: LaunchSetting, label: (v: string) => string): string {
  if (s.inheritedSource === 'agent') {
    return 'Default (the agent’s)'
  }

  return `Default · ${label(s.inherited)} (${sourceLabel(s.inheritedSource)})`
}

export interface LaunchFieldsProps {
  // subject is what the launch is for: an outside contributor's item starts in plan mode
  // until the override lifts it, and a repository always makes a worktree of its own.
  subject: Pick<LaunchSubject, 'kind' | 'trusted'>
  // resolved is what the subject's settings resolve to with the chosen prompt and profile;
  // its inherited values are what each setting shows as its default.
  resolved: ResolvedLaunch
  choices: Choices
  onChoices: (c: Choices) => void
  // agents are the coding agents a launch can start, each with whether it is installed.
  agents: readonly AgentInfo[]
  profiles: readonly Profile[]
  // resolveError says why the settings under the chosen prompt and profile could not be
  // worked out, or ''.
  resolveError: string
  // prompt is the choice of prompt, between the agent and the profile, as the launch menu
  // shows it; none (the default) where the prompt is chosen apart, as the Deps page's
  // upgrade sheet chooses it above them.
  prompt?: ReactNode
  // worktree says where a repository's launch runs, in place of the worktree choice an
  // item's launch offers; without it, the worktree shows as always on.
  worktree?: ReactNode
  // profile says which profiles the launch lands on, in place of the choice of one, for
  // launches whose profile is never chosen here, as the Security tab's Fix dialog launches
  // each repository on its own; without it, the profile is chosen here.
  profile?: ReactNode
  // inheritedAgents are the agents a launch on several repositories lands on with none chosen
  // here, each repository on its own launch defaults, as the Fix dialog's: an agent shows
  // chosen only when it is chosen here or every repository lands on it, a click on one that
  // not every repository lands on chooses it for them all, and while they land on more than
  // one with none chosen, the model, effort, and Fast mode, each agent's own, are off.
  // Without it, the agent is resolved's alone.
  inheritedAgents?: readonly AgentID[]
  // after is a choice of the launch's own, under the outside-contributor override, which it
  // may wait on, as the launch menu's Tell the author for a fix prompt.
  after?: ReactNode
}

// landsOnOne is the one agent every repository of inheritedAgents lands on with none
// chosen, or null when they land on more than one; with no list, the one resolved.
function landsOnOne(inheritedAgents: readonly AgentID[] | undefined, resolved: ResolvedLaunch): AgentID | null {
  if (inheritedAgents === undefined || inheritedAgents.length === 0) {
    return resolved.agentInherited
  }

  const first = inheritedAgents[0] ?? resolved.agentInherited

  return inheritedAgents.every((a) => a === first) ? first : null
}

// LaunchFields are the launch options' own settings, as the launch menu and the Deps page's
// upgrade sheet both show them: the coding agent, the agent's profile, its model and effort,
// the worktree, plan mode, and Fast mode for this launch, the outside-contributor override,
// and the warnings of the settings resolved. Every choice starts at what the subject's
// settings resolve to, each showing where that comes from; the profiles, models, and effort
// levels offered are the chosen agent's. A repository's launch always makes a worktree of its
// own, so it offers no choice of one, and is trusted, so it offers no override.
export function LaunchFields({
  subject,
  resolved,
  choices,
  onChoices,
  agents,
  profiles,
  resolveError,
  prompt,
  worktree: worktreeNote,
  profile: profileNote,
  inheritedAgents,
  after,
}: LaunchFieldsProps) {
  const id = useId()
  const untrusted = !subject.trusted
  // agent is the agent this launch starts, as resolved under the choices, with the models
  // its cache lists when the app read one.
  const agent = agentOf(agents, resolved.agent.id) ?? { ...resolved.agent, installed: true, path: '' }
  const agentProfiles = profiles.filter((p) => p.agent === agent.id)
  // inherited is the agent the launch lands on with none chosen, null while its
  // repositories land on more than one; mixed reports those with none chosen here, whose
  // model, effort, and Fast mode can't be set for them all.
  const inherited = landsOnOne(inheritedAgents, resolved)
  const mixed = choices.agent === '' && inherited === null
  const agentId = choices.agent === '' ? inherited : choices.agent
  const profile = choices.profile === '' ? resolved.profile.value : choices.profile
  const worktree = choices.worktree ?? resolved.worktree.inherited
  const planMode = choices.planMode ?? resolved.planMode.inherited
  const fast = choices.fast ?? resolved.fast.inherited
  // forcedPlan: an outside contributor's item starts in plan mode until the override lifts it.
  const forcedPlan = untrusted && !choices.override
  // first: the profile opens the options, with neither an agent to choose nor a prompt
  // above it, so it draws no rule over itself.
  const first = prompt === undefined && agents.length <= 1
  const set = (patch: Partial<Choices>) => {
    onChoices({ ...choices, ...patch })
  }

  return (
    <>
      {agents.length > 1 && (
        <div className="px-1.5 pt-2">
          <p id={`${id}-agent-title`} className={launchSectionTitle}>
            Agent
          </p>
          <div role="radiogroup" aria-labelledby={`${id}-agent-title`} className="flex gap-1.5 px-2 pb-1">
            {agents.map((a) => (
              <label
                key={a.id}
                title={
                  !a.installed
                    ? `${a.name} isn’t installed (${a.command} wasn’t found)`
                    : a.id === inherited
                      ? sourceLabel(resolved.agentInheritedSource)
                      : a.path
                }
                className="flex-1 cursor-pointer rounded-md border border-border px-2.5 py-1 text-center text-body text-muted transition-colors select-none hover:text-text has-checked:border-accent has-checked:bg-accent/10 has-checked:text-text has-focus-visible:outline-2 has-focus-visible:outline-accent has-disabled:cursor-not-allowed has-disabled:opacity-disabled"
              >
                <input
                  type="radio"
                  name={`${id}-agent`}
                  value={a.id}
                  checked={agentId === a.id}
                  disabled={!a.installed}
                  onChange={() => {
                    onChoices(withAgent(choices, a.id === inherited ? '' : a.id))
                  }}
                  className="sr-only"
                />
                {a.name}
              </label>
            ))}
          </div>
        </div>
      )}

      {prompt !== undefined && (
        <div className={`px-1.5 pt-2 pb-1 ${agents.length > 1 ? 'mt-1 border-t border-border' : ''}`}>{prompt}</div>
      )}

      <div className={first ? 'px-1.5 pt-2' : 'mt-1 border-t border-border px-1.5 pt-2'}>
        <p id={`${id}-profile-title`} className={launchSectionTitle}>
          Profile
        </p>
        {profileNote !== undefined ? (
          <div className="px-2 pb-1">{profileNote}</div>
        ) : (
          <div role="radiogroup" aria-labelledby={`${id}-profile-title`} className="flex flex-wrap gap-1.5 px-2 pb-1">
            {agentProfiles.length === 0 && (
              <p className="text-xs text-muted">{`No ${agent.name} profiles: run ${agent.command} once to make ~/${agent.configDir}.`}</p>
            )}
            {agentProfiles.map((p) => (
              <label
                key={p.name}
                title={
                  !p.signedIn
                    ? `Not signed in: run ${p.configDir === '' ? '' : `${agent.configEnv}=${p.folder} `}${agent.command} login`
                    : p.name === resolved.profile.inherited
                      ? sourceLabel(resolved.profile.inheritedSource)
                      : p.folder
                }
                className="cursor-pointer rounded-full border border-border px-2.5 py-0.5 text-body text-muted transition-colors select-none hover:text-text has-checked:border-accent has-checked:bg-accent/10 has-checked:text-text has-focus-visible:outline-2 has-focus-visible:outline-accent"
              >
                <input
                  type="radio"
                  name={`${id}-profile`}
                  value={p.name}
                  checked={profile === p.name}
                  onChange={() => {
                    set({ profile: p.name === resolved.profile.inherited ? '' : p.name })
                  }}
                  className="sr-only"
                />
                {p.name}
                {!p.signedIn && <span className="ml-1 text-caption text-warning">· not signed in</span>}
              </label>
            ))}
          </div>
        )}
      </div>

      <div className="mt-1 flex flex-col gap-2 border-t border-border px-3.5 pt-3 pb-2">
        <div className="grid grid-cols-[4rem_minmax(0,1fr)] items-center gap-x-2 gap-y-2">
          <label htmlFor={`${id}-model`} className="text-xs text-muted">
            Model
          </label>
          <select
            id={`${id}-model`}
            value={mixed ? '' : (choices.model ?? '')}
            disabled={mixed}
            aria-describedby={mixed ? `${id}-mixed` : undefined}
            onChange={(e) => {
              const value = e.target.value

              set({ model: value === '' || value === resolved.model.inherited ? null : value })
            }}
            className="w-full truncate rounded-md border border-border bg-surface px-2 py-1 text-body disabled:cursor-not-allowed disabled:opacity-disabled"
          >
            <option value="">
              {mixed ? 'Each agent’s own' : defaultLabel(resolved.model, (v) => modelLabel(v, agent.models))}
            </option>
            {choices.model !== null && !agent.models.some((c) => c.value === choices.model) && (
              <option value={choices.model}>{choices.model}</option>
            )}
            {agent.models.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </select>
          <label
            htmlFor={`${id}-effort`}
            className={`text-xs text-muted ${resolved.effortOff || mixed ? 'opacity-disabled' : ''}`}
          >
            Effort
          </label>
          {mixed ? (
            <select
              id={`${id}-effort`}
              value=""
              disabled
              aria-describedby={`${id}-mixed`}
              className="w-full truncate rounded-md border border-border bg-surface px-2 py-1 text-body disabled:cursor-not-allowed disabled:opacity-disabled"
            >
              <option value="">Each agent’s own</option>
            </select>
          ) : resolved.effortOff ? (
            <select
              id={`${id}-effort`}
              value=""
              disabled
              aria-describedby={`${id}-effort-help`}
              className="w-full truncate rounded-md border border-border bg-surface px-2 py-1 text-body disabled:cursor-not-allowed disabled:opacity-disabled"
            >
              <option value="">{agent.name}’s own</option>
            </select>
          ) : (
            <select
              id={`${id}-effort`}
              value={choices.effort ?? ''}
              onChange={(e) => {
                const value = e.target.value

                set({ effort: value === '' || value === resolved.effort.inherited ? null : value })
              }}
              className="w-full truncate rounded-md border border-border bg-surface px-2 py-1 text-body"
            >
              <option value="">{defaultLabel(resolved.effort, (v) => effortLabel(v, agent.effortLevels))}</option>
              {agent.effortLevels.map((c) => (
                <option key={c.value} value={c.value}>
                  {c.label}
                </option>
              ))}
            </select>
          )}
        </div>
        {mixed && (
          <p id={`${id}-mixed`} className="-mt-1 text-xs text-muted">
            These repositories launch in different agents, each with models and efforts of its own: choose one agent
            above to set them for all.
          </p>
        )}
        {!mixed && resolved.effortOff && (
          <p id={`${id}-effort-help`} className="-mt-1 text-xs text-muted">
            {agent.name} uses the effort in its own config; change it in the session with /model. To set it here, turn
            on Settings → Launching → Set Codex’s effort at launch.
          </p>
        )}
        {subject.kind === '' ? (
          (worktreeNote ?? (
            <label className="flex items-center gap-2">
              <input type="checkbox" checked disabled className="checkbox" />
              <span className="text-muted">Start in a worktree</span>
              <span className="ml-auto text-caption text-muted">always, for a repository</span>
            </label>
          ))
        ) : (
          <label className="flex cursor-pointer items-center gap-2">
            <input
              type="checkbox"
              checked={worktree}
              onChange={(e) => {
                set({ worktree: e.target.checked === resolved.worktree.inherited ? null : e.target.checked })
              }}
              className="checkbox"
            />
            Start in a worktree
            <span className="ml-auto text-caption text-muted">
              {choices.worktree === null ? sourceLabel(resolved.worktree.inheritedSource) : 'this launch'}
            </span>
          </label>
        )}
        <label className={`flex items-center gap-2 ${forcedPlan ? '' : 'cursor-pointer'}`}>
          <input
            type="checkbox"
            checked={forcedPlan || planMode}
            disabled={forcedPlan}
            onChange={(e) => {
              set({ planMode: e.target.checked === resolved.planMode.inherited ? null : e.target.checked })
            }}
            className="checkbox"
          />
          <span className={forcedPlan ? 'text-muted' : ''}>{planToggleLabel(agent)}</span>
          <span className="ml-auto text-caption text-muted">
            {forcedPlan
              ? 'outside contributor'
              : choices.planMode === null
                ? sourceLabel(resolved.planMode.inheritedSource)
                : 'this launch'}
          </span>
        </label>
        {agent.fastMode && !mixed && (
          <div>
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={fast}
                aria-describedby={fast ? `${id}-fast-help` : undefined}
                onChange={(e) => {
                  set({ fast: e.target.checked === resolved.fast.inherited ? null : e.target.checked })
                }}
                className="checkbox"
              />
              Fast mode
              <span className="ml-auto text-caption text-muted">
                {choices.fast === null ? sourceLabel(resolved.fast.inheritedSource) : 'this launch'}
              </span>
            </label>
            {fast && (
              <p id={`${id}-fast-help`} className="pt-0.5 pl-6 text-xs text-muted">
                {agent.name} runs a session started in Fast mode outside its app server, so its card can’t show when it
                waits for you.
              </p>
            )}
          </div>
        )}
        {untrusted && (
          <div>
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={choices.override}
                aria-describedby={`${id}-override-help`}
                onChange={(e) => {
                  set({ override: e.target.checked })
                }}
                className="checkbox"
              />
              Use profile permissions for this item
            </label>
            <p id={`${id}-override-help`} className="pt-0.5 pl-6 text-xs text-muted">
              {overrideHelp}
            </p>
          </div>
        )}
        {after}
        {[
          ...resolved.warnings,
          ...(resolveError === '' ? [] : [`Couldn’t work out the settings for this choice: ${resolveError}`]),
        ].map((w) => (
          <p key={w} className="flex items-start gap-1.5 text-xs text-warning">
            <AlertIcon className="mt-px size-3.5 shrink-0" />
            {w}
          </p>
        ))}
      </div>
    </>
  )
}

// TellAuthorChoice is the launch options' Tell the author on GitHub, for a fix prompt: a
// comment as the review starts, saying the user is reviewing, and, once the agent starts
// fixing, its checklist at the end of the pull request's description, ticked once the fixes
// are pushed. locked keeps it off until the
// outside-contributor override lifts the restriction, and source says where its state
// comes from ('' for nowhere to name).
function TellAuthorChoice({
  checked,
  locked,
  source,
  onChange,
}: {
  checked: boolean
  locked: boolean
  source: string
  onChange: (on: boolean) => void
}) {
  const id = useId()

  return (
    <div>
      <label className={`flex items-center gap-2 ${locked ? 'text-muted' : 'cursor-pointer'}`}>
        <input
          type="checkbox"
          checked={checked}
          disabled={locked}
          aria-describedby={`${id}-tell-help`}
          onChange={(e) => {
            onChange(e.target.checked)
          }}
          className="checkbox"
        />
        Tell the author on GitHub
        {source !== '' && <span className="ml-auto text-caption text-muted">{source}</span>}
      </label>
      <p id={`${id}-tell-help`} className="pt-0.5 pl-6 text-xs text-muted">
        {locked
          ? 'Use profile permissions for this item first: without them, the agent pushes nothing.'
          : 'Comments that you’re reviewing as the review starts, then, once the agent starts fixing, keeps its checklist at the end of the description, ticked once the fixes are pushed.'}
      </p>
    </div>
  )
}

// LaunchMenu is the launch options in their dialog: the coding agent, the prompt (a select,
// with the chosen one's description under it), the agent's profile, its model and effort,
// the worktree, and plan mode for this launch (LaunchFields), a preview of what it runs, and
// buttons to save the choices as defaults, to cancel, or to launch. Saving takes one click,
// as it changes only this Mac's defaults, and offers Undo, which puts back what the save
// replaced; the save buttons wait until a choice differs. The choices scroll when the window
// is short, and the buttons stay in view under them.
//
// For a repository (a subject of kind ''), it offers only the prompts for repositories,
// shows the worktree always on, and saves nothing: a prompt for repositories has no place
// among an org's or a repository's defaults, and every other choice saved there would change
// each launch on the repository's items as well.
export function LaunchMenu({
  subject,
  resolved,
  choices,
  onChoices,
  agents,
  profiles,
  prompts,
  agentName,
  onLaunch,
  busy,
  onSave,
  saving,
  status,
  onUndo,
  resolveError,
  onManagePrompts,
  onCancel,
  tell,
}: LaunchMenuProps) {
  const id = useId()
  const applicable = prompts.filter((p) => promptApplies(p, subject.kind))
  const promptId = choices.promptId === 0 ? resolved.prompt.id : choices.promptId
  // about is the chosen prompt's description, under the select, or '' when it only says
  // its nickname again.
  const chosenPrompt = applicable.find((p) => p.id === promptId)
  const about = chosenPrompt === undefined || chosenPrompt.name === chosenPrompt.nickname ? '' : chosenPrompt.name
  const [owner, name] = [resolved.owner, resolved.repo.split('/').at(-1) ?? '']
  // savable reports a choice a save would store; until then the save buttons wait.
  const savable = savableChoices(choices)
  // tellOffered: the chosen prompt is a fix prompt, on a pull request whose author it may
  // tell. Its box waits on the override for an outside contributor's, whose agent pushes
  // nothing without it.
  const tellOffered = tell?.allowed === true && chosenPrompt?.fixPass === true
  const tellLocked = !subject.trusted && !choices.override
  const tellByDefault = tell?.byDefault ?? false

  return (
    <div className="flex min-h-0 flex-col text-sm">
      <div className="min-h-0 overflow-y-auto overscroll-contain">
        <LaunchFields
          subject={subject}
          resolved={resolved}
          choices={choices}
          onChoices={onChoices}
          agents={agents}
          profiles={profiles}
          resolveError={resolveError}
          prompt={
            <PromptChoice
              id={id}
              value={promptId}
              options={applicable.map((p) => ({
                id: p.id,
                label:
                  p.id === resolved.prompt.inheritedId
                    ? `${p.nickname} · ${sourceLabel(resolved.prompt.inheritedSource)}`
                    : p.nickname,
              }))}
              about={about}
              onChange={(chosen) => {
                onChoices({ ...choices, promptId: chosen === resolved.prompt.inheritedId ? 0 : chosen })
              }}
              onManage={onManagePrompts}
            />
          }
          after={
            tellOffered && (
              <TellAuthorChoice
                checked={!tellLocked && (choices.tellAuthor ?? tellByDefault)}
                locked={tellLocked}
                source={choices.tellAuthor !== null ? 'this launch' : tellByDefault ? 'Settings' : ''}
                onChange={(on) => {
                  onChoices({ ...choices, tellAuthor: on === tellByDefault ? null : on })
                }}
              />
            )
          }
        />

        <LaunchPreviewSection subject={subject} choices={choices} />
      </div>

      <div className="flex shrink-0 items-center gap-2 border-t border-border px-3 py-2.5">
        {subject.kind === '' ? (
          <span className="mr-auto" />
        ) : (
          <div className="mr-auto flex min-w-0 flex-col gap-1">
            <span className="text-caption text-muted">
              {savable
                ? 'Save these choices as the default for'
                : 'Change a choice above to save it as the default for'}
            </span>
            {/* The two wrap onto two lines when the footer is short of room, rather than run
                under Cancel. */}
            <span className="flex min-w-0 flex-wrap gap-1.5">
              <button
                type="button"
                disabled={saving || !savable}
                onClick={() => {
                  onSave('repo')
                }}
                title={`Every launch on ${resolved.repo}`}
                className={saveButtonClass}
              >
                <StarIcon className="size-3 shrink-0 text-muted" />
                <span className="truncate">{name}</span>
              </button>
              <button
                type="button"
                disabled={saving || !savable}
                onClick={() => {
                  onSave('org')
                }}
                title={`Every launch on ${owner}'s repositories`}
                className={saveButtonClass}
              >
                <StarIcon className="size-3 shrink-0 text-muted" />
                <span className="truncate">all of {owner}</span>
              </button>
            </span>
            {status !== null && (
              <span className="flex flex-wrap items-baseline gap-x-1.5 text-caption leading-snug">
                <span
                  role={status.tone === 'error' ? 'alert' : 'status'}
                  className={
                    status.tone === 'error'
                      ? 'text-danger'
                      : status.tone === 'warning'
                        ? 'text-warning'
                        : 'text-success'
                  }
                >
                  {status.text}
                </span>
                {onUndo !== null && (
                  <button
                    type="button"
                    disabled={saving}
                    onClick={onUndo}
                    title="Put back the defaults this save replaced"
                    className={`${linkClass} disabled:opacity-disabled`}
                  >
                    Undo
                  </button>
                )}
              </span>
            )}
          </div>
        )}
        <button type="button" onClick={onCancel} className={`${buttonClass} shrink-0`}>
          Cancel
        </button>
        <button type="button" disabled={busy} onClick={onLaunch} className={`${primaryButtonClass} shrink-0`}>
          <TerminalIcon className="size-4" />
          Open in {agentName}
        </button>
      </div>
    </div>
  )
}

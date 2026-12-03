// The choices the launch menu makes for one launch, and how they turn into a launch
// request and into launch defaults.

import type {
  AgentID,
  ItemKind,
  LaunchDefaults,
  LaunchDefaultsInput,
  LaunchRequest,
  LaunchSource,
  LaunchTarget,
  RepoLaunchRequest,
  Resolution,
  Situation,
} from '../platform'
import { joinList } from './format'
import { situationInfo } from './launch'

// Choices are the launch menu's own choices. Each is unset (0, '', or null) until the
// user picks something other than what the item's settings resolve to. agent is the
// coding agent this launch starts; profile and model are that agent's.
export interface Choices {
  agent: AgentID
  promptId: number
  profile: string
  model: string | null
  effort: string | null
  planMode: boolean | null
  worktree: boolean | null
  // fast starts the session in the agent's Fast mode, where it has one. Like the override,
  // it is this launch's alone and never saved as a default: its default is in Settings.
  fast: boolean | null
  // override lifts the outside-contributor restriction; it is never saved as a default.
  override: boolean
  // tellAuthor has a fix pass tell the pull request's author on GitHub, or not; null
  // follows Settings → Reviewing (a teammate's pull request) or tells no one (an outside
  // contributor's). It is this launch's alone and never saved as a default.
  tellAuthor: boolean | null
}

export const noChoices: Choices = {
  agent: '',
  promptId: 0,
  profile: '',
  model: null,
  effort: null,
  planMode: null,
  worktree: null,
  fast: null,
  override: false,
  tellAuthor: null,
}

// hasChoices reports whether any choice differs from the resolved settings.
export function hasChoices(c: Choices): boolean {
  return (
    c.agent !== '' ||
    c.promptId !== 0 ||
    c.profile !== '' ||
    c.model !== null ||
    c.effort !== null ||
    c.planMode !== null ||
    c.worktree !== null ||
    c.fast !== null ||
    c.override ||
    c.tellAuthor !== null
  )
}

// savableChoices reports whether any choice can be saved as a default: all of them but
// the outside-contributor override, Fast mode, and telling a fix's author.
export function savableChoices(c: Choices): boolean {
  return hasChoices({ ...c, override: false, fast: null, tellAuthor: null })
}

// launchRequest turns the choices into a launch request for an item, for the pull
// request's situation when the card names one, whose prompt the launch then resolves
// unless the choices name another. The override only applies to an untrusted item.
export function launchRequest(
  itemId: number,
  c: Choices,
  untrusted: boolean,
  situation: Situation = '',
): LaunchRequest {
  return {
    itemId,
    agent: c.agent,
    profile: c.profile,
    promptId: c.promptId,
    situation,
    model: c.model,
    effort: c.effort,
    planMode: c.planMode,
    worktree: c.worktree,
    fast: c.fast,
    fullAccessOverride: untrusted && c.override,
    tellAuthor: c.tellAuthor,
    confirmed: '',
    alongside: '',
  }
}

// repoLaunchRequest turns the choices into a launch request for a repository rather than
// an item, as the Deps page's Upgrade makes one: repo ("owner/name"), its clone dir, with ~,
// and promptId, the prompt for repositories to fill in, which the request always names, as
// there is no default one; and, for a prompt for security alerts, alert, the key of the
// open alert it fixes ('' for none). A repository's launch always makes a worktree of its
// own and is trusted, so the worktree choice and the override have no place in it.
export function repoLaunchRequest(
  repo: string,
  dir: string,
  promptId: number,
  c: Choices,
  alert = '',
): RepoLaunchRequest {
  return {
    repo,
    dir,
    promptId,
    alert,
    agent: c.agent,
    profile: c.profile,
    model: c.model,
    effort: c.effort,
    planMode: c.planMode,
    fast: c.fast,
    alongside: '',
  }
}

// withAgent returns the choices with another agent chosen: the profile, model, and Fast
// mode, which are each agent's own, go back to what the new agent resolves to.
export function withAgent(c: Choices, agent: AgentID): Choices {
  return { ...c, agent, profile: '', model: null, fast: null }
}

// defaultsInput returns stored launch defaults as an editable input.
export function defaultsInput(d: LaunchDefaults): LaunchDefaultsInput {
  return {
    owner: d.owner,
    name: d.name,
    agent: d.agent,
    profiles: { ...d.profiles },
    prPromptId: d.prPromptId,
    issuePromptId: d.issuePromptId,
    checksPromptId: d.checksPromptId,
    conflictsPromptId: d.conflictsPromptId,
    changesPromptId: d.changesPromptId,
    reviewPromptId: d.reviewPromptId,
    rereviewPromptId: d.rereviewPromptId,
    models: { ...d.models },
    effort: d.effort,
    planMode: d.planMode,
    worktree: d.worktree,
    extraFlags: { ...d.extraFlags },
    autopilotOutside: d.autopilotOutside,
    baseBranch: d.baseBranch,
  }
}

// emptyDefaults is launch defaults for owner (and repository name, or '' for the owner)
// that set nothing.
export function emptyDefaults(owner: string, name: string): LaunchDefaultsInput {
  return {
    owner,
    name,
    agent: '',
    profiles: {},
    prPromptId: null,
    issuePromptId: null,
    checksPromptId: null,
    conflictsPromptId: null,
    changesPromptId: null,
    reviewPromptId: null,
    rereviewPromptId: null,
    models: {},
    effort: '',
    planMode: null,
    worktree: null,
    extraFlags: {},
    autopilotOutside: '',
    baseBranch: '',
  }
}

// findDefaults returns the stored defaults for owner and name (or '' for the owner's),
// matching names ignoring case.
export function findDefaults(all: readonly LaunchDefaults[], owner: string, name: string): LaunchDefaults | undefined {
  return all.find((d) => d.owner.toLowerCase() === owner.toLowerCase() && d.name.toLowerCase() === name.toLowerCase())
}

// withChoices returns launch defaults with the menu's choices for an item of kind
// written over them; settings the menu did not change stay as they were. agent is the
// agent the choices are for, whose own profile and model they set. A prompt chosen for a
// pull request's situation becomes the prompt for that situation, else the kind's.
export function withChoices(
  base: LaunchDefaultsInput,
  c: Choices,
  kind: ItemKind,
  agent: AgentID,
  situation: Situation = '',
): LaunchDefaultsInput {
  const next = { ...base, profiles: { ...base.profiles }, models: { ...base.models } }

  if (c.agent !== '') {
    next.agent = c.agent
  }

  if (c.profile !== '' && agent !== '') {
    next.profiles[agent] = c.profile
  }

  if (c.promptId !== 0) {
    if (kind === 'issue') {
      next.issuePromptId = c.promptId
    } else if (situation === '') {
      next.prPromptId = c.promptId
    } else {
      next[situationInfo[situation].field] = c.promptId
    }
  }

  if (c.model !== null && agent !== '') {
    next.models[agent] = c.model
  }

  if (c.effort !== null) {
    next.effort = c.effort
  }

  if (c.planMode !== null) {
    next.planMode = c.planMode
  }

  if (c.worktree !== null) {
    next.worktree = c.worktree
  }

  return next
}

// Shadowed lists the choices a saved default would not change for this item: the ones
// the chosen prompt sets itself, which win over every default, and, when saving for the
// org, the ones the repository sets itself, which win over the org's.
export interface Shadowed {
  byPrompt: string[]
  byRepo: string[]
}

// shadowedChoices works out which of the choices a default saved for scope would not
// change here, from the resolution under the chosen prompt and profile, whose inherited
// sources say what each setting falls back to without this launch's choice.
export function shadowedChoices(c: Choices, r: Resolution, scope: 'repo' | 'org'): Shadowed {
  const out: Shadowed = { byPrompt: [], byRepo: [] }

  const check = (chosen: boolean, label: string, source: LaunchSource) => {
    if (!chosen) {
      return
    }

    if (source === 'prompt') {
      out.byPrompt.push(label)
    } else if (scope === 'org' && source === 'repo') {
      out.byRepo.push(label)
    }
  }

  check(c.agent !== '', 'agent', r.agentInheritedSource)
  check(c.profile !== '', 'profile', r.profile.inheritedSource)
  check(c.promptId !== 0, 'prompt', r.prompt.inheritedSource)
  check(c.model !== null, 'model', r.model.inheritedSource)
  check(c.effort !== null, 'effort', r.effort.inheritedSource)
  check(c.planMode !== null, 'plan mode', r.planMode.inheritedSource)
  check(c.worktree !== null, 'worktree setting', r.worktree.inheritedSource)

  return out
}

// SaveStatus is the launch menu's report on its last save.
export interface SaveStatus {
  tone: 'success' | 'warning' | 'error'
  text: string
}

// saveStatus reports a saved default, explaining any choice it would not change here.
export function saveStatus(target: string, promptName: string, repo: string, s: Shadowed): SaveStatus {
  const notes: string[] = []

  if (s.byPrompt.length > 0) {
    const those = s.byPrompt.length === 1 ? 'it applies' : 'they apply'

    notes.push(`“${promptName}” sets its own ${joinList(s.byPrompt)}, so ${those} only with other prompts.`)
  }

  if (s.byRepo.length > 0) {
    const wins = s.byRepo.length === 1 ? 'wins' : 'win'

    notes.push(`${repo} has its own ${joinList(s.byRepo)}, which still ${wins} there.`)
  }

  const saved = `Saved as the default for ${target}.`

  return notes.length === 0
    ? { tone: 'success', text: saved }
    : { tone: 'warning', text: `${saved} ${notes.join(' ')}` }
}

// targetHint says what a target the pickers offer is: an org covers all its repositories,
// and a repository has items in the inbox, a local clone, or neither.
export function targetHint(t: LaunchTarget): string {
  if (t.name === '') {
    return 'All repositories'
  }

  if (t.items > 0) {
    return `${String(t.items)} in the inbox`
  }

  return t.cloned ? 'Local clone' : '0 in the inbox'
}

import { describe, expect, it } from 'vitest'

import { launchDefaults, resolution } from '../test/fixtures'
import {
  defaultsInput,
  emptyDefaults,
  findDefaults,
  hasChoices,
  launchRequest,
  noChoices,
  repoLaunchRequest,
  withAgent,
  savableChoices,
  saveStatus,
  shadowedChoices,
  targetHint,
  withChoices,
  type Choices,
} from './launchChoices'

describe('choices', () => {
  it('knows when anything was chosen, and what can be saved', () => {
    expect(hasChoices(noChoices)).toBe(false)
    expect(hasChoices({ ...noChoices, model: 'opus' })).toBe(true)
    expect(hasChoices({ ...noChoices, agent: 'codex' })).toBe(true)
    expect(hasChoices({ ...noChoices, override: true })).toBe(true)
    expect(savableChoices({ ...noChoices, override: true })).toBe(false)
    expect(savableChoices({ ...noChoices, worktree: false })).toBe(true)
    expect(hasChoices({ ...noChoices, tellAuthor: false })).toBe(true)
    expect(savableChoices({ ...noChoices, tellAuthor: true })).toBe(false)
  })

  it('turns the choices into a launch request, the override only for untrusted items', () => {
    const c = { ...noChoices, promptId: 2, profile: 'work', planMode: true, override: true }

    expect(launchRequest(7, c, true)).toEqual({
      itemId: 7,
      agent: '',
      profile: 'work',
      promptId: 2,
      situation: '',
      model: null,
      effort: null,
      planMode: true,
      worktree: null,
      fast: null,
      fullAccessOverride: true,
      tellAuthor: null,
      confirmed: '',
      alongside: '',
    })
    expect(launchRequest(7, c, false).fullAccessOverride).toBe(false)
    expect(launchRequest(7, { ...c, tellAuthor: false }, false).tellAuthor).toBe(false)
  })

  it('turns the choices into a launch request for a repository, which always names its prompt', () => {
    const c: Choices = {
      agent: 'codex',
      promptId: 22,
      profile: 'work',
      model: 'gpt-6-luna',
      effort: 'high',
      planMode: true,
      worktree: false,
      fast: true,
      override: true,
      tellAuthor: true,
    }

    // A repository's launch always makes a worktree and is trusted, so neither choice goes in,
    // and it is no fix pass, which telling an author is for.
    expect(repoLaunchRequest('acme-org/api-server', '~/projects/api-server', 21, c)).toEqual({
      repo: 'acme-org/api-server',
      dir: '~/projects/api-server',
      promptId: 21,
      agent: 'codex',
      profile: 'work',
      model: 'gpt-6-luna',
      effort: 'high',
      planMode: true,
      fast: true,
      alongside: '',
      alert: '',
    })
    expect(
      repoLaunchRequest('acme-org/api-server', '~/projects/api-server', 31, c, 'dependabot:acme-org/api-server#7'),
    ).toMatchObject({ promptId: 31, alert: 'dependabot:acme-org/api-server#7' })
  })

  it('names the pull request’s situation the launch is for', () => {
    expect(launchRequest(7, noChoices, false, 'rereview')).toMatchObject({ promptId: 0, situation: 'rereview' })
  })

  it('keeps Fast mode for this launch alone: it is never a default, and goes with the agent', () => {
    const c = { ...noChoices, fast: true }

    expect(hasChoices(c)).toBe(true)
    expect(savableChoices(c)).toBe(false)
    expect(launchRequest(7, c, false).fast).toBe(true)
    expect(withAgent(c, 'claude').fast).toBeNull()
  })
})

describe('launch defaults', () => {
  it('finds stored defaults ignoring case', () => {
    const all = [launchDefaults(), launchDefaults({ name: 'api' })]

    expect(findDefaults(all, 'ACME-ORG', '')).toBe(all[0])
    expect(findDefaults(all, 'acme-org', 'API')).toBe(all[1])
    expect(findDefaults(all, 'acme-org', 'web')).toBeUndefined()
  })

  it('writes the choices over stored defaults, keeping what was not chosen', () => {
    const base = defaultsInput(
      launchDefaults({ effort: 'max', models: { codex: 'gpt-6-luna' }, extraFlags: { claude: '--advisor fable' } }),
    )

    expect(withChoices(base, { ...noChoices, promptId: 3, model: 'opus', worktree: false }, 'pr', 'claude')).toEqual({
      ...base,
      prPromptId: 3,
      models: { claude: 'opus', codex: 'gpt-6-luna' },
      worktree: false,
    })
    expect(
      withChoices(
        base,
        { ...noChoices, promptId: 4, profile: 'alt', effort: 'low', planMode: true },
        'issue',
        'claude',
      ),
    ).toEqual({ ...base, issuePromptId: 4, profiles: { claude: 'alt' }, effort: 'low', planMode: true })
  })

  it.each([
    ['checks_failing', 'checksPromptId'],
    ['conflicts', 'conflictsPromptId'],
    ['changes_requested', 'changesPromptId'],
    ['rereview', 'rereviewPromptId'],
  ] as const)('saves a prompt chosen for the %s situation as its prompt, not the kind’s', (situation, field) => {
    const base = defaultsInput(launchDefaults({ prPromptId: 1 }))

    expect(withChoices(base, { ...noChoices, promptId: 3 }, 'pr', 'claude', situation)).toEqual({
      ...base,
      [field]: 3,
    })
    // An issue has no situation: its prompt is the kind's.
    expect(withChoices(base, { ...noChoices, promptId: 4 }, 'issue', 'claude', situation)).toEqual({
      ...base,
      issuePromptId: 4,
    })
  })

  it('saves the agent chosen, with the profile and model as that agent’s own', () => {
    const base = defaultsInput(launchDefaults())
    const c = { ...noChoices, agent: 'codex' as const, profile: 'side', model: 'gpt-6-sol' }

    expect(withChoices(base, c, 'pr', 'codex')).toEqual({
      ...base,
      agent: 'codex',
      profiles: { claude: 'work', codex: 'side' },
      models: { codex: 'gpt-6-sol' },
    })
    // The stored defaults are left as they were.
    expect(base.profiles).toEqual({ claude: 'work' })
    expect(base.models).toEqual({})
  })

  it('drops the profile and model chosen for one agent on switching to another', () => {
    const c = { ...noChoices, promptId: 2, profile: 'work', model: 'opus', effort: 'max', planMode: true }

    expect(withAgent(c, 'codex')).toEqual({ ...c, agent: 'codex', profile: '', model: null })
  })

  it('starts empty defaults with nothing set', () => {
    expect(emptyDefaults('acme-org', 'api')).toEqual({
      owner: 'acme-org',
      name: 'api',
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
    })
  })

  it('keeps a repository’s base branch when the menu saves its choices over its defaults', () => {
    const base = defaultsInput(launchDefaults({ name: 'example-repo', baseBranch: 'develop' }))

    expect(base.baseBranch).toBe('develop')
    expect(withChoices(base, { ...noChoices, effort: 'low' }, 'issue', 'claude').baseBranch).toBe('develop')
  })

  it('keeps the stored choice for Autopilot on outside contributors’ items when the menu saves over it', () => {
    const base = defaultsInput(launchDefaults({ autopilotOutside: 'on' }))

    expect(base.autopilotOutside).toBe('on')
    expect(withChoices(base, { ...noChoices, effort: 'low' }, 'pr', 'claude').autopilotOutside).toBe('on')
  })
})

describe('saving defaults that would not apply', () => {
  // r is a resolution under the Quick look prompt, which sets the model, in a repository
  // that sets its own profile.
  const r = resolution({
    profile: { value: 'work', source: 'repo', inherited: 'work', inheritedSource: 'repo' },
    prompt: { ...resolution().prompt, id: 2, nickname: 'Quick look', inheritedId: 1, inheritedSource: 'app' },
    model: { value: 'sonnet', source: 'prompt', inherited: 'sonnet', inheritedSource: 'prompt' },
  })

  it('finds the choices the prompt or the repository overrides', () => {
    const c = { ...noChoices, profile: 'default', promptId: 2, model: 'opus', effort: 'max' }

    expect(shadowedChoices(c, r, 'repo')).toEqual({ byPrompt: ['model'], byRepo: [] })
    expect(shadowedChoices(c, r, 'org')).toEqual({ byPrompt: ['model'], byRepo: ['profile'] })
    expect(shadowedChoices(noChoices, r, 'org')).toEqual({ byPrompt: [], byRepo: [] })
  })

  it('says so when saving', () => {
    expect(saveStatus('acme-org/api', 'Quick look', 'acme-org/api', { byPrompt: [], byRepo: [] })).toEqual({
      tone: 'success',
      text: 'Saved as the default for acme-org/api.',
    })
    expect(
      saveStatus('every acme-org repository', 'Quick look', 'acme-org/api', {
        byPrompt: ['model', 'effort'],
        byRepo: ['profile'],
      }),
    ).toEqual({
      tone: 'warning',
      text:
        'Saved as the default for every acme-org repository. “Quick look” sets its own model and effort, so they ' +
        'apply only with other prompts. acme-org/api has its own profile, which still wins there.',
    })
    expect(saveStatus('x', 'Quick look', 'x', { byPrompt: ['model'], byRepo: ['profile', 'effort'] }).text).toContain(
      'so it applies only with other prompts. x has its own profile and effort, which still win there.',
    )
  })
})

describe('targetHint', () => {
  it('says what each target the pickers offer is', () => {
    expect(targetHint({ owner: 'acme-org', name: '', items: 0, cloned: false })).toBe('All repositories')
    expect(targetHint({ owner: 'acme-org', name: 'api', items: 2, cloned: true })).toBe('2 in the inbox')
    expect(targetHint({ owner: 'acme-org', name: 'example-repo', items: 0, cloned: true })).toBe('Local clone')
    expect(targetHint({ owner: 'acme-org', name: 'web', items: 0, cloned: false })).toBe('0 in the inbox')
  })
})

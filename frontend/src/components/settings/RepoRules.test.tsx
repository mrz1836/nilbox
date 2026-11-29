import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { RepoRules, Settings } from '../../platform'
import { agents, defaultPrompts, profile, prompts, settings } from '../../test/fixtures'
import { platform } from '../../test/platform'
import { RepositoriesSection } from './RepositoriesSection'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

function renderSection(repoRules: RepoRules = { pinned: [], muted: [] }) {
  const onSaved = vi.fn<(s: Settings) => void>()

  render(
    <RepositoriesSection
      settings={settings({ repoRules })}
      onSaved={onSaved}
      agents={agents()}
      profiles={[profile()]}
      prompts={prompts()}
      defaultPrompts={defaultPrompts()}
      launchDefaults={[]}
      onLaunchChanged={() => Promise.resolve()}
    />,
  )

  return { onSaved }
}

function rules() {
  return within(screen.getByRole('list', { name: 'Pinned and muted repositories' }))
}

function field() {
  return screen.getByRole('combobox', { name: 'Org or repository to pin or mute' })
}

describe('RepoRules', () => {
  it('says how to pin or mute when nothing is', () => {
    renderSection()

    expect(screen.getByRole('heading', { name: 'Pinned and muted' })).toBeInTheDocument()
    expect(
      screen.getByText(/None yet\. Each card's menu pins or mutes its repository or org too\./),
    ).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Pinned and muted repositories' })).not.toBeInTheDocument()
  })

  it('lists each org first, then its repositories, with its rule', () => {
    renderSection({ pinned: ['acme-org/web', 'solo/app'], muted: ['acme-org'] })

    const items = rules().getAllByRole('listitem')
    expect(items.map((li) => li.textContent)).toEqual([
      'acme-orgAll repositoriesPinnedMuted',
      'acme-org/webRepositoryPinnedMuted',
      'solo/appRepositoryPinnedMuted',
    ])
    expect(items[1]).toHaveClass('pl-8')
    expect(items[2]).toHaveClass('pl-4')

    expect(within(items[0] ?? document.body).getByRole('radio', { name: 'Muted' })).toBeChecked()
    expect(within(items[1] ?? document.body).getByRole('radio', { name: 'Pinned' })).toBeChecked()
  })

  it('switches a target’s rule, and takes it off', async () => {
    const stored = settings({ repoRules: { pinned: ['acme-org'], muted: [] } })
    platform.setRepoRule.mockResolvedValue(stored)
    const { onSaved } = renderSection({ pinned: [], muted: ['acme-org'] })

    await userEvent.click(within(rules().getByRole('radiogroup', { name: 'Rule for acme-org' })).getByText('Pinned'))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org', 'pinned')
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalledWith(stored)
    })

    await userEvent.click(rules().getByRole('button', { name: 'Remove the rule for acme-org' }))
    expect(platform.setRepoRule).toHaveBeenLastCalledWith('acme-org', '')
  })

  it('pins or mutes what is typed, offering the inbox’s and the clones’ orgs and repositories', async () => {
    platform.listLaunchTargets.mockResolvedValue([
      { owner: 'acme-org', name: '', items: 3, cloned: false },
      { owner: 'acme-org', name: 'web', items: 2, cloned: false },
      { owner: 'beta-org', name: '', items: 0, cloned: true },
      { owner: 'beta-org', name: 'example-repo', items: 0, cloned: true },
    ])
    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [], muted: ['acme-org/web'] } }))
    renderSection()

    await waitFor(() => {
      expect(document.querySelectorAll('datalist option')).toHaveLength(4)
    })
    expect(document.querySelector('datalist option[value="acme-org/web"]')).toHaveTextContent('2 in the inbox')
    expect(document.querySelector('datalist option[value="beta-org"]')).toHaveTextContent('All repositories')
    expect(document.querySelector('datalist option[value="beta-org/example-repo"]')).toHaveTextContent('Local clone')

    const add = screen.getByRole('button', { name: 'Mute' })
    expect(add).toBeDisabled()

    await userEvent.type(field(), ' https://github.com/acme-org/web/ ')
    await userEvent.click(screen.getByRole('button', { name: 'Mute' }))

    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith('acme-org/web', 'muted')
    await waitFor(() => {
      expect(field()).toHaveValue('')
    })

    await userEvent.type(field(), 'solo{Enter}')
    expect(platform.setRepoRule).toHaveBeenLastCalledWith('solo', 'pinned')
  })

  it('offers only what has no rule of its own yet', async () => {
    platform.listLaunchTargets.mockResolvedValue([
      { owner: 'acme-org', name: '', items: 3, cloned: false },
      { owner: 'acme-org', name: 'web', items: 2, cloned: false },
      { owner: 'beta-org', name: '', items: 0, cloned: true },
      { owner: 'beta-org', name: 'example-repo', items: 0, cloned: true },
      { owner: 'beta-org', name: 'tools', items: 0, cloned: true },
    ])
    renderSection({ pinned: ['Acme-Org'], muted: ['beta-org/Example-Repo'] })

    await waitFor(() => {
      expect(document.querySelectorAll('datalist option')).toHaveLength(3)
    })
    expect(document.querySelector('datalist option[value="acme-org"]')).toBeNull()
    expect(document.querySelector('datalist option[value="beta-org/example-repo"]')).toBeNull()
    expect(document.querySelector('datalist option[value="acme-org/web"]')).not.toBeNull()
    expect(document.querySelector('datalist option[value="beta-org"]')).not.toBeNull()
    expect(document.querySelector('datalist option[value="beta-org/tools"]')).not.toBeNull()
  })

  it.each([
    ['acme-org/example-repo', 'acme-org/example-repo'],
    ['https://github.com/acme-org/example-repo', 'acme-org/example-repo'],
    ['http://www.github.com/Acme-Org/example.repo/', 'Acme-Org/example.repo'],
    ['  acme-org/example-repo/  ', 'acme-org/example-repo'],
  ])('offers %j first, as a repository the app doesn’t know yet, and pins it', async (typed, target) => {
    platform.listLaunchTargets.mockResolvedValue([
      { owner: 'acme-org', name: 'web', items: 2, cloned: false },
      { owner: 'beta-org', name: 'tools', items: 0, cloned: true },
    ])
    platform.setRepoRule.mockResolvedValue(settings({ repoRules: { pinned: [target], muted: [] } }))
    renderSection()

    await waitFor(() => {
      expect(document.querySelectorAll('datalist option')).toHaveLength(2)
    })

    await userEvent.type(field(), typed)

    const options = [...document.querySelectorAll('datalist option')]
    expect(options).toHaveLength(3)
    expect(options[0]).toHaveValue(typed)
    expect(options[0]).toHaveTextContent(`Pin ${target} · not cloned or in your inbox yet`)

    await userEvent.click(screen.getByRole('button', { name: 'Pin' }))
    expect(platform.setRepoRule).toHaveBeenCalledExactlyOnceWith(target, 'pinned')
    await waitFor(() => {
      expect(document.querySelectorAll('datalist option')).toHaveLength(2)
    })
  })

  it.each([
    ['an org alone', 'acme-org'],
    ['a repository the inbox holds, in any case', 'Acme-Org/Web'],
    ['a clone, by its link', 'https://github.com/beta-org/tools'],
    ['one with a rule of its own', 'solo/app'],
    ['a link past the repository', 'https://github.com/acme-org/example-repo/pulls'],
    ['a link to another host', 'https://gitlab.com/acme-org/example-repo'],
    ['what GitHub could not have', 'acme org/example repo'],
    ['an owner with nothing after the slash', 'acme-org/'],
  ])('offers nothing more for %s', async (_, typed) => {
    platform.listLaunchTargets.mockResolvedValue([
      { owner: 'acme-org', name: 'web', items: 2, cloned: false },
      { owner: 'beta-org', name: 'tools', items: 0, cloned: true },
    ])
    renderSection({ pinned: ['solo/app'], muted: [] })

    await waitFor(() => {
      expect(document.querySelectorAll('datalist option')).toHaveLength(2)
    })

    await userEvent.type(field(), typed)

    expect(document.querySelectorAll('datalist option')).toHaveLength(2)
    expect(document.querySelector('datalist')).not.toHaveTextContent('not cloned or in your inbox yet')
  })

  it('offers no unknown repository while the targets load, as they may hold it', async () => {
    platform.listLaunchTargets.mockReturnValue(new Promise(() => undefined))
    renderSection()

    await userEvent.type(field(), 'acme-org/example-repo')

    expect(document.querySelectorAll('datalist option')).toHaveLength(0)
  })

  it('refuses what can’t be a GitHub org or repository, and says why a change failed', async () => {
    platform.setRepoRule.mockRejectedValue(new Error('too many repositories and orgs: keep each list to 500'))
    renderSection()

    await userEvent.type(field(), 'not a repo')
    await userEvent.click(screen.getByRole('button', { name: 'Pin' }))

    expect(platform.setRepoRule).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Type an org, such as acme-org, or a repository, such as acme-org/example-repo.',
    )
    expect(field()).toHaveAttribute('aria-invalid', 'true')

    await userEvent.clear(field())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    await userEvent.type(field(), 'acme-org')
    await userEvent.click(screen.getByRole('button', { name: 'Pin' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('too many repositories and orgs: keep each list to 500')
    expect(field()).toHaveValue('acme-org')
  })
})

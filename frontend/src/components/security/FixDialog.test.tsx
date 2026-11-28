import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { LaunchHold, Prompt, RepoTarget, SecurityCard, SecurityRow } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  agents,
  alertDefaults,
  cloneTarget,
  defaultPrompts,
  launchResult,
  prompt,
  repoLaunchPreview,
  repoTarget,
  securityAlert,
  securityCard,
  securityRow,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import FixDialog from './FixDialog'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// The prompts the dialog's library holds: two for Dependabot alerts (the second the kind's
// default), one for code scanning alone, one for leaked secrets, one for repositories, one
// for items, and a reply.
const fixDependabot = prompt({
  id: 31,
  nickname: 'Fix security alert',
  appliesTo: 'alert',
  alertKinds: ['dependabot'],
})
const fixCarefully = prompt({ id: 32, nickname: 'Fix carefully', appliesTo: 'alert', alertKinds: ['dependabot'] })
const fixCode = prompt({ id: 33, nickname: 'Fix code scanning', appliesTo: 'alert', alertKinds: ['code-scanning'] })
const removeSecret = prompt({
  id: 34,
  nickname: 'Remove leaked secret',
  appliesTo: 'alert',
  alertKinds: ['secret-scanning'],
})
const library: Prompt[] = [
  prompt({ id: 21, nickname: 'Upgrade deps', appliesTo: 'repo' }),
  prompt({ id: 1, nickname: 'Review', appliesTo: 'pr' }),
  fixDependabot,
  fixCode,
  fixCarefully,
  removeSecret,
  prompt({ id: 40, nickname: 'Thanks', appliesTo: 'pr', purpose: 'reply' }),
]

// row is a repository's row on the card, in state, holding its own alert.
function row(name: string, state: SecurityRow['state'], over: Partial<SecurityRow> = {}): SecurityRow {
  return securityRow(
    {
      name,
      state,
      context: { state, pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
      ...over,
    },
    [securityAlert({ key: `dependabot:acme-org/${name}#7`, requirements: '= 0.30.0' })],
  )
}

// pulled is a row in state on a related pull request number, by by.
function pulled(name: string, state: SecurityRow['state'], number: number, by: 'fix' | 'dependabot'): SecurityRow {
  const pull = {
    number,
    url: `https://github.com/acme-org/${name}/pull/${String(number)}`,
    state: state === 'waiting' ? ('merged' as const) : ('open' as const),
    by,
    mergedAt: '',
    itemId: 0,
    title: '',
    checks: '',
    checksFailing: false,
    review: '',
    autoMergePending: false,
    mergeBot: '',
    bumpsTo: '',
  }

  return row(name, state, {
    context: { state, pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
  })
}

// advisory is a Dependabot card on rows.
function advisory(rows: SecurityRow[]): SecurityCard {
  return securityCard({ repos: rows.length, rows })
}

// secretCard is a leaked GitHub token's card on acme-org/web, its validity as given.
function secretCard(validity: 'active' | 'inactive' | 'unknown', provider = 'GitHub'): SecurityCard {
  const alert = securityAlert({
    key: 'secret-scanning:acme-org/web#2',
    number: 2,
    validity,
    manifestPath: '',
    requirements: '',
    location: { path: 'config/dev.env', startLine: 3, endLine: 3, commit: 'abc' },
  })

  return securityCard(
    {
      key: 'secret-scanning:acme-org/web#2',
      kind: 'secret-scanning',
      severity: 'critical',
      title: 'GitHub Personal Access Token',
      secret: {
        type: 'github_personal_access_token',
        typeName: 'GitHub Personal Access Token',
        generic: false,
        provider,
      },
      rows: [securityRow({ name: 'web' }, [alert])],
    },
    [alert],
  )
}

// open renders the dialog on card, its Fix… on first, the library holding the prompts.
function open(card: SecurityCard, first = 'acme-org/example-repo') {
  platform.listPrompts.mockResolvedValue(library)
  platform.getDefaultPrompts.mockResolvedValue({ ...defaultPrompts(), alerts: alertDefaults({ dependabot: 32 }) })
  const onClose = vi.fn()

  renderAt(<FixDialog card={card} first={first} agents={agents()} cloneWhere="~/projects" onClose={onClose} />)

  return { onClose, dialog: screen.getByRole('dialog') }
}

// box is the dialog's box of the repository named.
function box(dialog: HTMLElement, name: string): HTMLElement {
  return within(dialog).getByRole('checkbox', { name: `acme-org/${name}` })
}

// openButton is the dialog's launch button, once each repository's launch resolved, as its
// agent's name on it says.
async function openButton(dialog: HTMLElement, label: string | RegExp = / in (Claude|Codex)$/): Promise<HTMLElement> {
  return within(dialog).findByRole('button', { name: label })
}

describe('FixDialog', () => {
  it('ticks the rows to do and Dependabot couldn’t, and says why it leaves each other', async () => {
    const { dialog } = open(
      advisory([
        row('example-repo', 'todo'),
        row('failed-repo', 'dependabot-failed'),
        row('fixing-repo', 'fixing'),
        pulled('fix-repo', 'fix-open', 123, 'fix'),
        pulled('bot-repo', 'dependabot-open', 12, 'dependabot'),
        pulled('merged-repo', 'waiting', 124, 'fix'),
        row('quiet-repo', 'snoozed'),
      ]),
    )

    expect(box(dialog, 'example-repo')).toBeChecked()
    expect(box(dialog, 'failed-repo')).toBeChecked()

    expect(box(dialog, 'fixing-repo')).toBeDisabled()
    expect(box(dialog, 'fixing-repo')).not.toBeChecked()
    expect(within(dialog).getByText('Not ticked: A fix’s agent session is running there.')).toBeInTheDocument()
    expect(box(dialog, 'fix-repo')).toBeDisabled()
    expect(within(dialog).getByText('Not ticked: Your fix’s #123 is open.')).toBeInTheDocument()
    expect(box(dialog, 'bot-repo')).toBeDisabled()
    expect(within(dialog).getByText('Not ticked: Dependabot #12 is open.')).toBeInTheDocument()
    expect(box(dialog, 'merged-repo')).toBeDisabled()
    expect(within(dialog).getByText('Not ticked: #124 merged, waiting for GitHub.')).toBeInTheDocument()

    expect(box(dialog, 'quiet-repo')).not.toBeChecked()
    expect(box(dialog, 'quiet-repo')).toBeEnabled()
    expect(within(dialog).getByText('Snoozed on this Mac.')).toBeInTheDocument()

    expect(within(dialog).getByText(/2 of 7 ticked · 4 repositories already being handled/)).toBeInTheDocument()
    expect(await openButton(dialog, 'Open 2 in Claude')).toBeEnabled()

    await userEvent.click(box(dialog, 'quiet-repo'))
    expect(await openButton(dialog, 'Open 3 in Claude')).toBeEnabled()

    await userEvent.click(box(dialog, 'example-repo'))
    await userEvent.click(box(dialog, 'failed-repo'))
    await userEvent.click(box(dialog, 'quiet-repo'))
    expect(await openButton(dialog, 'Open 0')).toBeDisabled()
  })

  it('lists the repository whose Fix… opened it first', () => {
    const { dialog } = open(advisory([row('api', 'todo'), row('web', 'todo')]), 'acme-org/web')

    const boxes = within(dialog).getAllByRole('checkbox')
    expect(boxes[0]).toHaveAccessibleName(/acme-org\/web/)
    expect(boxes[1]).toHaveAccessibleName(/acme-org\/api/)
  })

  it('offers only the prompts for alerts that cover the card’s kind, its default first', async () => {
    const { dialog } = open(advisory([row('example-repo', 'todo')]))

    const select = await within(dialog).findByRole('combobox', { name: 'Prompt' })
    const offered = within(select)
      .getAllByRole('option')
      .map((o) => o.textContent)

    expect(offered).toEqual(['Fix carefully', 'Fix security alert'])
    expect(select).toHaveValue('32')
    await waitFor(() => {
      expect(platform.resolveRepoLaunches).toHaveBeenLastCalledWith({
        repos: ['acme-org/example-repo'],
        promptId: 32,
        agent: '',
      })
    })
  })

  it('says when no prompt covers the kind', async () => {
    platform.listPrompts.mockResolvedValue(library.filter((p) => p !== fixDependabot && p !== fixCarefully))
    platform.getDefaultPrompts.mockResolvedValue(defaultPrompts())
    renderAt(
      <FixDialog
        card={advisory([row('example-repo', 'todo')])}
        first="acme-org/example-repo"
        agents={agents()}
        cloneWhere="~/projects"
        onClose={vi.fn()}
      />,
    )

    expect(
      await screen.findByText(/No prompt in your library is for Dependabot alerts/, { exact: false }),
    ).toBeInTheDocument()
    expect(platform.resolveRepoLaunches).not.toHaveBeenCalled()
  })

  it('sums up the profiles each repository lands on, never offering one', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) => {
          const target = repoTarget(repo)

          if (repo !== 'octo-org/work-repo' || target.resolution === null) {
            return target
          }

          return {
            ...target,
            resolution: {
              ...target.resolution,
              owner: 'octo-org',
              profile: { value: 'work', source: 'org', inherited: 'work', inheritedSource: 'org' },
            },
          }
        }),
      ),
    )
    const work = { ...row('work-repo', 'todo'), owner: 'octo-org' }
    const { dialog } = open(advisory([row('example-repo', 'todo'), row('api', 'todo'), work]))

    expect(
      await within(dialog).findByText('2 on your default profile, 1 on octo-org’s work profile'),
    ).toBeInTheDocument()
    expect(within(dialog).queryByRole('radio', { name: 'work' })).not.toBeInTheDocument()

    await userEvent.click(box(dialog, 'api'))
    expect(
      await within(dialog).findByText('1 on your default profile, 1 on octo-org’s work profile'),
    ).toBeInTheDocument()

    await userEvent.click(await within(dialog).findByRole('radio', { name: 'Codex' }))
    await waitFor(() => {
      expect(platform.resolveRepoLaunches).toHaveBeenLastCalledWith(expect.objectContaining({ agent: 'codex' }))
    })
  })

  it('launches each ticked repository one after another, each naming its alert, on its own profile', async () => {
    const order: string[] = []
    platform.launchRepo.mockImplementation((req) => {
      order.push(req.repo)

      return Promise.resolve(launchResult({ worktree: 'sec-net-20261128', worktreeAction: 'create', notice: '' }))
    })
    const { dialog, onClose } = open(advisory([row('example-repo', 'todo'), row('api', 'todo'), row('web', 'fixing')]))

    await userEvent.click(await openButton(dialog))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(order).toEqual(['acme-org/example-repo', 'acme-org/api'])
    expect(platform.launchRepo).toHaveBeenCalledWith(
      expect.objectContaining({
        repo: 'acme-org/example-repo',
        dir: '~/projects/example-repo',
        promptId: 32,
        alert: 'dependabot:acme-org/example-repo#7',
        profile: '',
        alongside: '',
      }),
    )
    expect(platform.launchRepo).toHaveBeenCalledWith(
      expect.objectContaining({ repo: 'acme-org/api', alert: 'dependabot:acme-org/api#7', profile: '' }),
    )
    expect(platform.cloneRepository).not.toHaveBeenCalled()
  })

  it('shows a hold and a busy clone on their rows, starts the others, and starts a held one once confirmed', async () => {
    const hold: LaunchHold = {
      key: 'running:s1',
      reason: 'running',
      running: [
        {
          sessionId: 's1',
          agent: 'claude',
          doing: 'working',
          since: '2026-06-15T11:58:00Z',
          dir: `~/projects/.${brand.slug}/worktrees/api/sec-net-20261128`,
          worktree: 'sec-net-20261128',
          repo: 'acme-org/api',
          number: 0,
          canFocus: true,
          background: false,
        },
      ],
      head: '',
      files: [],
      checked: 0,
      total: 0,
      error: '',
      atHead: false,
      dir: `~/projects/.${brand.slug}/worktrees/api/sec-net-20261128`,
      worktree: 'sec-net-20261128',
      dirty: 0,
    }
    platform.launchRepo.mockImplementation((req) => {
      if (req.repo === 'acme-org/api' && req.alongside === '') {
        return Promise.resolve(launchResult({ hold }))
      }

      if (req.repo === 'acme-org/busy') {
        return Promise.reject(new Error('A release is using acme-org/busy right now.'))
      }

      return Promise.resolve(launchResult({ worktree: 'sec-net-20261128', notice: '' }))
    })
    const { dialog, onClose } = open(
      advisory([row('api', 'todo'), row('busy', 'todo'), row('web', 'todo')]),
      'acme-org/api',
    )

    await userEvent.click(await openButton(dialog))

    expect(await within(dialog).findByText('A release is using acme-org/busy right now.')).toBeInTheDocument()
    expect(within(dialog).getByText('Held: a session is already running where it would start.')).toBeInTheDocument()
    expect(await within(dialog).findByText('Started in sec-net-20261128')).toBeInTheDocument()
    expect(platform.launchRepo).toHaveBeenCalledTimes(3)
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Start beside it…' }))
    const asked = await screen.findByRole('dialog', { name: /already running/i })
    await userEvent.click(within(asked).getByRole('button', { name: /Start another/ }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenLastCalledWith(
        expect.objectContaining({ repo: 'acme-org/api', alongside: 'running:s1', dir: '~/projects/api' }),
      )
    })
    expect(within(dialog).getByRole('button', { name: 'Done' })).toBeInTheDocument()
  })

  it('clones a repository with no clone into the clone root first, then launches it there', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo): RepoTarget =>
          repo === 'acme-org/infra'
            ? repoTarget(repo, {
                clone: cloneTarget({ repo, cloned: false, dir: '~/projects/infra', where: '~/projects' }),
              })
            : repoTarget(repo),
        ),
      ),
    )
    platform.cloneRepository.mockResolvedValue(cloneTarget({ repo: 'acme-org/infra', dir: '~/projects/infra' }))
    const { dialog } = open(advisory([row('infra', 'todo', { cloned: false, pinned: true })]), 'acme-org/infra')

    expect(await within(dialog).findByText('Not cloned: clones into ~/projects first.')).toBeInTheDocument()
    expect(box(dialog, 'infra')).toBeChecked()
    expect(within(dialog).getByText('The preview shows once a ticked repository is cloned.')).toBeInTheDocument()

    await userEvent.click(await openButton(dialog))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledOnce()
    })
    expect(platform.cloneRepository).toHaveBeenCalledExactlyOnceWith('acme-org/infra')
    expect(platform.cloneRepository.mock.invocationCallOrder[0]).toBeLessThan(
      platform.launchRepo.mock.invocationCallOrder[0] ?? 0,
    )
    expect(platform.launchRepo).toHaveBeenCalledWith(expect.objectContaining({ dir: '~/projects/infra' }))
  })

  it('holds a repository that can’t be cloned where Clone it would make it', async () => {
    platform.resolveRepoLaunches.mockResolvedValue([
      repoTarget('acme-org/infra', { clone: cloneTarget({ cloned: false, dir: '~/projects/infra', taken: true }) }),
    ])
    const { dialog } = open(advisory([row('infra', 'todo', { cloned: false })]), 'acme-org/infra')

    expect(
      await within(dialog).findByText(
        'Not ticked: Not cloned, and ~/projects/infra is taken, so it can’t be cloned there.',
      ),
    ).toBeInTheDocument()
    expect(box(dialog, 'infra')).toBeDisabled()
  })

  it('previews the first ticked repository’s launch', async () => {
    platform.previewRepoLaunch.mockResolvedValue(
      repoLaunchPreview({ prompt: 'Fix GHSA-2c6m-9xrv-q8fj in acme-org/api' }),
    )
    const { dialog } = open(advisory([row('example-repo', 'todo'), row('api', 'todo')]), 'acme-org/api')

    await userEvent.click(await within(dialog).findByRole('button', { name: /Preview acme-org\/api’s launch/ }))

    expect(await within(dialog).findByText(/Fix GHSA-2c6m-9xrv-q8fj in acme-org\/api/)).toBeInTheDocument()
    expect(platform.previewRepoLaunch).toHaveBeenCalledWith(
      expect.objectContaining({
        repo: 'acme-org/api',
        dir: '~/projects/api',
        alert: 'dependabot:acme-org/api#7',
        profile: '',
      }),
    )
  })

  describe('a leaked secret', () => {
    it.each(['active', 'unknown'] as const)(
      'while its validity is %s, waits until the user ticks that they revoked it',
      async (validity) => {
        const { dialog } = open(secretCard(validity), 'acme-org/web')

        expect(within(dialog).getByRole('heading', { name: 'Fix the leaked secret' })).toBeInTheDocument()
        expect(within(dialog).getAllByRole('checkbox', { name: /acme-org\/web/ })).toHaveLength(1)
        expect(
          await within(dialog).findByText(
            'The agent reads the file that holds the secret, so Anthropic will see it. Revoke it first.',
          ),
        ).toBeInTheDocument()

        const revoked = within(dialog).getByRole('checkbox', {
          name: /I revoked this GitHub Personal Access Token at GitHub/,
        })
        expect(revoked).not.toBeChecked()

        const button = await openButton(dialog, 'Open 1 in Claude')
        expect(button).toBeDisabled()

        await userEvent.click(revoked)
        expect(button).toBeEnabled()
      },
    )

    it('while inactive, ticks the revoke box for the user, saying why', async () => {
      const { dialog } = open(secretCard('inactive'), 'acme-org/web')

      expect(
        within(dialog).getByRole('checkbox', { name: /I revoked this GitHub Personal Access Token at GitHub/ }),
      ).toBeChecked()
      expect(within(dialog).getByText('GitHub says it no longer works, so this is ticked for you.')).toBeInTheDocument()
      const button = await openButton(dialog, 'Open 1 in Claude')
      await waitFor(() => {
        expect(button).toBeEnabled()
      })
    })

    it('names its provider as “its provider” when the app can’t tell', () => {
      const { dialog } = open(secretCard('unknown', ''), 'acme-org/web')

      expect(
        within(dialog).getByRole('checkbox', { name: /I revoked this GitHub Personal Access Token at its provider/ }),
      ).toBeInTheDocument()
    })

    it('offers the secret kind’s prompt, and names the chosen agent’s provider', async () => {
      const { dialog } = open(secretCard('active'), 'acme-org/web')

      const select = await within(dialog).findByRole('combobox', { name: 'Prompt' })
      expect(
        within(select)
          .getAllByRole('option')
          .map((o) => o.textContent),
      ).toEqual(['Remove leaked secret'])
      expect(await within(dialog).findByText(/so Anthropic will see it/)).toBeInTheDocument()

      platform.resolveRepoLaunches.mockImplementation((req) =>
        Promise.resolve(
          req.repos.map((repo) => {
            const target = repoTarget(repo)

            return target.resolution === null
              ? target
              : { ...target, resolution: { ...target.resolution, agent: agents()[1] ?? target.resolution.agent } }
          }),
        ),
      )
      await userEvent.click(await within(dialog).findByRole('radio', { name: 'Codex' }))

      expect(
        await within(dialog).findByText(
          'The agent reads the file that holds the secret, so OpenAI will see it. Revoke it first.',
        ),
      ).toBeInTheDocument()
    })

    it('launches its one repository naming its alert once revoked', async () => {
      const { dialog, onClose } = open(secretCard('active'), 'acme-org/web')

      await userEvent.click(within(dialog).getByRole('checkbox', { name: /I revoked this/ }))
      await userEvent.click(await openButton(dialog))

      await waitFor(() => {
        expect(onClose).toHaveBeenCalledOnce()
      })
      expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ repo: 'acme-org/web', alert: 'secret-scanning:acme-org/web#2', promptId: 34 }),
      )
    })
  })
})

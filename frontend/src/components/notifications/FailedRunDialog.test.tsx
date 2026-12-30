import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { GitHubThread, InboxItem, Prompt, WorkflowRun } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  cloneTarget,
  failedRunThread,
  item,
  launchResult,
  prompt,
  prompts,
  repoLaunchPreview,
  repoResolution,
  repoTarget,
  runningHold,
  workflowRun,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import FailedRunDialog from './FailedRunDialog'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// fixRun is the app's starter for failed runs, and upgrade a prompt for repositories that
// isn't for them.
const fixRun = prompt({
  id: 41,
  name: 'Fix a failed workflow run',
  nickname: 'Fix failed run',
  appliesTo: 'repo',
  starterKey: 'fix-failed-run',
  failedRun: true,
})
const upgrade = prompt({ id: 21, name: 'Upgrade dependencies', nickname: 'Upgrade deps', appliesTo: 'repo' })

interface Options {
  thread?: GitHubThread
  owner?: InboxItem | null
  run?: Partial<WorkflowRun>
  library?: Prompt[]
}

function show({ thread = failedRunThread(), owner = null, run = {}, library }: Options = {}) {
  platform.listPrompts.mockResolvedValue(library ?? [...prompts(), upgrade, fixRun])
  platform.findFailedRun.mockResolvedValue(workflowRun(run))
  platform.resolveRepoLaunch.mockResolvedValue(repoResolution({ repo: 'acme-org/example-repo' }))
  platform.previewRepoLaunch.mockResolvedValue(
    repoLaunchPreview({
      worktree: {
        name: 'run-ci-main-20260615',
        path: '~/projects/run-ci-main-20260615',
        branch: 'worktree-run-ci-main-20260615',
        action: 'create',
        base: 'origin/main',
        baseFromSettings: false,
        dirty: -1,
      },
    }),
  )

  const handlers = {
    fixChecks: vi.fn((pull: InboxItem) => <button type="button">Fix checks on #{pull.number}</button>),
    onShowItem: vi.fn<(id: number) => void>(),
    onOpenPrompts: vi.fn<() => void>(),
    onClose: vi.fn<() => void>(),
  }

  renderAt(<FailedRunDialog thread={thread} owner={owner} {...handlers} />)

  return handlers
}

// dialog is the open dialog.
function dialog() {
  return within(screen.getByRole('dialog', { name: 'Fix a failed run' }))
}

// ready is the dialog's launch button, once its launch has resolved and planned.
async function ready() {
  const start = await dialog().findByRole('button', { name: 'Fix in Claude' })

  await waitFor(() => {
    expect(start).toBeEnabled()
  })

  return start
}

describe('FailedRunDialog', () => {
  it('looks the run up by what its notification says, and shows what failed', async () => {
    show({ run: { jobCount: 7 } })

    expect(dialog().getByRole('status')).toHaveTextContent('Finding the run on GitHub…')

    const jobs = await dialog().findByRole('list', { name: 'Failed jobs' })

    expect(platform.findFailedRun).toHaveBeenCalledExactlyOnceWith({
      repo: 'acme-org/example-repo',
      workflow: 'CI',
      branch: 'main',
      at: '2026-06-15T11:49:00Z',
    })
    expect(jobs).toHaveTextContent('Lint · Run the linter')
    expect(jobs).toHaveTextContent('and 6 more jobs')
    expect(dialog().getByText('Close the pool on shutdown')).toBeInTheDocument()

    await userEvent.click(within(jobs).getByRole('button', { name: 'Lint' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/actions/runs/4/job/71')
  })

  it('launches the fix with the starter, naming the run, and closes', async () => {
    const { onClose } = show()
    const start = await ready()

    expect(dialog().getByRole('combobox', { name: 'Prompt' })).toHaveValue('41')
    expect(dialog().getAllByRole('option', { name: /Fix failed run|Upgrade deps/ })).toHaveLength(1)
    expect(
      dialog().getByText('Runs in a new worktree, run-ci-main-20260615, off origin/main. Your clone isn’t touched.'),
    ).toBeInTheDocument()

    await userEvent.click(start)
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        repo: 'acme-org/example-repo',
        dir: '~/projects/example-repo',
        promptId: 41,
        run: 'acme-org/example-repo/4',
      }),
    )
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
  })

  it('says first that the workflow has passed since', async () => {
    const url = 'https://github.com/acme-org/example-repo/actions/runs/8'

    show({ run: { since: 'passed', sinceUrl: url } })

    expect(await dialog().findByText(/CI has passed on main since, so this may be fixed already\./)).toBeInTheDocument()
    await userEvent.click(dialog().getByRole('button', { name: 'View the run that passed' }))
    expect(platform.openExternal).toHaveBeenCalledWith(url)
  })

  it('says a tag stays as it is', async () => {
    show({ thread: failedRunThread('v1.4.3'), run: { ref: 'v1.4.3', refKind: 'tag' } })
    await ready()

    expect(dialog().getByText(/The tag v1\.4\.3 stays as it is: a fix ships in the next version\./)).toBeInTheDocument()
  })

  it('fixes a pull request’s run on the pull request', async () => {
    const pull = item({ id: 9, kind: 'pr', number: 14, title: 'Add the pool' })
    const { fixChecks, onShowItem, onClose } = show({ owner: pull, run: { pulls: [14] } })

    await dialog().findByRole('list', { name: 'Failed jobs' })
    expect(fixChecks).toHaveBeenCalledWith(pull, expect.any(String))
    expect(dialog().getByRole('button', { name: 'Fix checks on #14' })).toBeInTheDocument()
    expect(dialog().queryByRole('button', { name: /^Fix in/ })).not.toBeInTheDocument()
    expect(platform.resolveRepoLaunches).not.toHaveBeenCalled()

    await userEvent.click(dialog().getByRole('button', { name: 'Show in inbox' }))
    expect(onClose).toHaveBeenCalledOnce()
    expect(onShowItem).toHaveBeenCalledExactlyOnceWith(9)
  })

  it('launches an issue’s run from here, since no pull request holds it yet', async () => {
    show({ owner: item({ id: 9, kind: 'issue', number: 12 }) })

    expect(await ready()).toBeInTheDocument()
  })

  it('says a pull request the inbox doesn’t hold', async () => {
    show({ run: { pulls: [14] } })

    expect(await dialog().findByText('It’s for #14, which isn’t in your inbox.')).toBeInTheDocument()
  })

  it('never launches on a fork’s run', async () => {
    show({ run: { fork: 'octo-user/example-repo', refKind: 'gone' } })

    expect(await dialog().findByText(/on a branch of octo-user\/example-repo, a fork/)).toBeInTheDocument()
    expect(dialog().queryByRole('button', { name: /^Fix/ })).not.toBeInTheDocument()
    expect(platform.resolveRepoLaunches).not.toHaveBeenCalled()
  })

  it('clones a repository with no clone first, then launches in it', async () => {
    platform.resolveRepoLaunches.mockResolvedValue([
      repoTarget('acme-org/example-repo', {
        clone: cloneTarget({ repo: 'acme-org/example-repo', cloned: false, dir: '~/projects/example-repo' }),
      }),
    ])
    show()

    const start = await ready()

    expect(dialog().getByText(/Not cloned yet: clones into ~\/projects\/example-repo first\./)).toBeInTheDocument()
    expect(platform.resolveRepoLaunch).not.toHaveBeenCalled()

    await userEvent.click(start)
    expect(platform.cloneRepository).toHaveBeenCalledExactlyOnceWith('acme-org/example-repo')
    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledOnce()
    })
  })

  it.each([
    [
      'a clone',
      'gh isn’t signed in.',
      () => platform.cloneRepository.mockRejectedValue(new Error('gh isn’t signed in.')),
    ],
    [
      'a start',
      'That agent isn’t installed.',
      () => platform.launchRepo.mockRejectedValue(new Error('That agent isn’t installed.')),
    ],
  ])('says why %s failed, and drops it once something else is chosen', async (_, message, fail) => {
    platform.resolveRepoLaunches.mockResolvedValue([
      repoTarget('acme-org/example-repo', { clone: cloneTarget({ repo: 'acme-org/example-repo', cloned: false }) }),
    ])
    fail()

    const { onClose } = show()

    await userEvent.click(await ready())
    expect(await dialog().findByText(message)).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.click(dialog().getByRole('radio', { name: 'Codex' }))
    expect(dialog().queryByText(message)).not.toBeInTheDocument()
    expect(dialog().getByRole('button', { name: 'Fix in Codex' })).toBeInTheDocument()
  })

  it('launches with another prompt for failed runs once one is chosen', async () => {
    const mine = prompt({ id: 42, name: 'Mine', nickname: 'Mine', appliesTo: 'repo', failedRun: true })

    show({ library: [fixRun, mine] })
    await ready()
    await userEvent.selectOptions(dialog().getByRole('combobox', { name: 'Prompt' }), 'Mine')
    await userEvent.click(await ready())

    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ promptId: 42 }))
  })

  it('says the branch is gone, and names each pull request the inbox doesn’t hold', async () => {
    show({ thread: failedRunThread('fix/pool'), run: { ref: 'fix/pool', refKind: 'gone', pulls: [14, 15] } })
    await ready()

    expect(dialog().getByText(/The branch fix\/pool is gone\./)).toBeInTheDocument()
    expect(dialog().getByText('It’s for #14 and #15, which aren’t in your inbox.')).toBeInTheDocument()
  })

  it('says a workflow runs again, and opens the run for a job GitHub gives no page', async () => {
    const url = 'https://github.com/acme-org/example-repo/actions/runs/8'

    show({ run: { since: 'running', sinceUrl: url, jobs: [{ name: 'Build', url: '', step: '' }] } })

    const jobs = await dialog().findByRole('list', { name: 'Failed jobs' })

    expect(jobs).toHaveTextContent(/^Build$/)
    await userEvent.click(within(jobs).getByRole('button', { name: 'Build' }))
    expect(platform.openExternal).toHaveBeenLastCalledWith(workflowRun().url)
    await userEvent.click(dialog().getByRole('button', { name: 'View the run under way' }))
    expect(platform.openExternal).toHaveBeenLastCalledWith(url)
  })

  it.each([
    [
      'the launch settings',
      'Could not load the launch settings: disk full',
      () => platform.listProfiles.mockRejectedValue(new Error('disk full')),
    ],
    [
      'the repository’s launch',
      'disk full',
      () => platform.resolveRepoLaunches.mockRejectedValue(new Error('disk full')),
    ],
  ])('says why it can’t read %s', async (_, message, fail) => {
    fail()
    show()

    expect(await dialog().findByText(message)).toBeInTheDocument()
  })

  it('says why a repository can’t be launched on, and waits', async () => {
    platform.resolveRepoLaunches.mockResolvedValue([
      repoTarget('acme-org/example-repo', { resolution: null, problem: 'GitHub says it is archived.' }),
    ])
    show()

    expect(await dialog().findByText('GitHub says it is archived.')).toBeInTheDocument()
    expect(dialog().getByRole('button', { name: 'Fix it' })).toBeDisabled()
  })

  it('says why the run can’t be found, and looks again', async () => {
    platform.findFailedRun.mockRejectedValueOnce(new Error('GitHub lists no failed CI run on main any more.'))
    show()

    expect(await dialog().findByText('GitHub lists no failed CI run on main any more.')).toBeInTheDocument()
    await userEvent.click(dialog().getByRole('button', { name: 'Try again' }))
    expect(await dialog().findByRole('list', { name: 'Failed jobs' })).toBeInTheDocument()
  })

  it('asks before it starts beside a running session, and says what a launch worked around', async () => {
    const hold = runningHold()

    show()
    platform.launchRepo.mockResolvedValueOnce(launchResult({ hold }))
    platform.launchRepo.mockResolvedValueOnce(
      launchResult({ worktree: 'run-ci-main-20260615', notice: 'Not fetched.' }),
    )

    await userEvent.click(await ready())
    await userEvent.click(await screen.findByRole('button', { name: /Start another/ }))

    expect(platform.launchRepo).toHaveBeenLastCalledWith(expect.objectContaining({ alongside: hold.key }))
    expect(await dialog().findByText('The fix started in run-ci-main-20260615.')).toBeInTheDocument()
    expect(dialog().getByText('Not fetched.')).toBeInTheDocument()
  })

  it('sends the user to the Prompts page with no prompt for failed runs', async () => {
    const { onOpenPrompts } = show({ library: [...prompts(), upgrade] })

    await userEvent.click(await dialog().findByRole('button', { name: 'Open the Prompts page' }))
    expect(onOpenPrompts).toHaveBeenCalledOnce()
    expect(dialog().queryByRole('button', { name: /^Fix/ })).not.toBeInTheDocument()
  })
})

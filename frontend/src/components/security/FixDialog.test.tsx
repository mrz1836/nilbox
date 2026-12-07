import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { LaunchHold, LaunchResult, Prompt, RepoTarget, SecurityCard, SecurityRow } from '../../platform'
import { deferred, nextTask } from '../../test/async'
import { renderAt } from '../../test/clock'
import {
  agents,
  alertDefaults,
  blastRow,
  claudeAgent,
  codexAgent,
  cloneTarget,
  defaultPrompts,
  launchResult,
  prompt,
  repoLaunchPreview,
  repoTarget,
  rowUnitsOf,
  securityAlert,
  securityCard,
  securityPackage,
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
// fixMany is a prompt that fixes many alerts at once, as the Fix repository alerts starter
// does: a library holding it takes the batch path.
const fixMany = prompt({
  id: 50,
  nickname: 'Fix repo alerts',
  appliesTo: 'alert',
  alertKinds: ['dependabot', 'code-scanning'],
  batch: true,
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
    repo: 'acme-org/example-repo',
    number,
    url: `https://github.com/acme-org/${name}/pull/${String(number)}`,
    state: state === 'waiting' ? ('merged' as const) : ('open' as const),
    by,
    mergedAt: '',
    itemId: 0,
    title: '',
    checks: '',
    checksState: 'none' as const,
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

// open renders the dialog on card, its Fix… on first, the library holding prompts (those
// above unless given). Its host unmounts it once it closes, as the Security tab does.
function open(card: SecurityCard, first = 'acme-org/example-repo', prompts: Prompt[] = library) {
  platform.listPrompts.mockResolvedValue(prompts)
  platform.getDefaultPrompts.mockResolvedValue({ ...defaultPrompts(), alerts: alertDefaults({ dependabot: 32 }) })
  const onReport = vi.fn()
  let unmount: () => void = () => undefined
  const onClose = vi.fn(() => {
    unmount()
  })
  const view = renderAt(
    <FixDialog
      card={card}
      first={first}
      agents={agents()}
      cloneWhere="~/projects"
      onClose={onClose}
      onReport={onReport}
    />,
  )

  unmount = view.unmount

  return { onClose, onReport, unmount: view.unmount, dialog: screen.getByRole('dialog') }
}

// runningHold is a launch on acme-org/api held back for a session already running where it
// would start.
function runningHold(): LaunchHold {
  const dir = `~/projects/.${brand.slug}/worktrees/api/sec-net-20261128`

  return {
    key: 'running:s1',
    reason: 'running',
    running: [
      {
        sessionId: 's1',
        agent: 'claude',
        doing: 'working',
        since: '2026-06-15T11:58:00Z',
        dir,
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
    dir,
    worktree: 'sec-net-20261128',
    dirty: 0,
  }
}

// started is a launch that started in a worktree of its own, with nothing to say.
function started(worktree = 'sec-net-20261128') {
  return launchResult({ worktree, worktreeAction: 'create', notice: '' })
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
        pulled('session-repo', 'session', 40, 'fix'),
        pulled('fix-repo', 'fix-open', 123, 'fix'),
        pulled('bot-repo', 'dependabot-open', 12, 'dependabot'),
        pulled('merged-repo', 'waiting', 124, 'fix'),
        { ...pulled('stale-repo', 'waiting', 125, 'fix'), stillWaiting: true },
        pulled('bumped-repo', 'bumped', 45, 'fix'),
        row('quiet-repo', 'snoozed'),
      ]),
    )

    expect(box(dialog, 'example-repo')).toBeChecked()
    expect(box(dialog, 'failed-repo')).toBeChecked()

    // An agent or a routine on it now, Dependabot's pull request open, or a merge GitHub is
    // closing the alert after: held.
    expect(box(dialog, 'fixing-repo')).toBeDisabled()
    expect(box(dialog, 'fixing-repo')).not.toBeChecked()
    expect(within(dialog).getByText('Not ticked: A fix’s agent session is running there.')).toBeInTheDocument()
    expect(box(dialog, 'session-repo')).toBeDisabled()
    expect(box(dialog, 'bot-repo')).toBeDisabled()
    expect(within(dialog).getByText('Not ticked: Dependabot #12 is open.')).toBeInTheDocument()
    expect(box(dialog, 'merged-repo')).toBeDisabled()
    expect(within(dialog).getByText('Not ticked: #124 merged, waiting for GitHub.')).toBeInTheDocument()

    // A fix under way that may never close the alert, or a row set aside: unticked, the
    // user's to tick.
    for (const name of ['fix-repo', 'stale-repo', 'bumped-repo', 'quiet-repo']) {
      expect(box(dialog, name)).not.toBeChecked()
      expect(box(dialog, name)).toBeEnabled()
    }

    expect(within(dialog).getByText('Your fix’s #123 is open: tick it to fix it again.')).toBeInTheDocument()
    expect(
      within(dialog).getByText(
        '#125 merged a day ago and GitHub still hasn’t closed the alert: tick it to fix it again.',
      ),
    ).toBeInTheDocument()
    expect(within(dialog).getByText('#45 bumps it to the fixed version: tick it to fix it anyway.')).toBeInTheDocument()
    expect(within(dialog).getByText('Snoozed on this Mac.')).toBeInTheDocument()

    expect(within(dialog).getByText(/2 of 10 ticked · 4 repositories already being handled/)).toBeInTheDocument()
    expect(await openButton(dialog, 'Open 2 in Claude')).toBeEnabled()

    await userEvent.click(box(dialog, 'quiet-repo'))
    await userEvent.click(box(dialog, 'stale-repo'))
    expect(await openButton(dialog, 'Open 4 in Claude')).toBeEnabled()

    for (const name of ['example-repo', 'failed-repo', 'quiet-repo', 'stale-repo']) {
      await userEvent.click(box(dialog, name))
    }

    expect(await openButton(dialog, 'Open 0')).toBeDisabled()
  })

  it('ticks the repository whose own Fix… opened it, even one a fix is under way on', () => {
    const { dialog } = open(advisory([row('api', 'todo'), pulled('web', 'fix-open', 123, 'fix')]), 'acme-org/web')

    expect(box(dialog, 'web')).toBeChecked()
    expect(box(dialog, 'api')).toBeChecked()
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

    // The prompt keeps the focus it took as it first showed, once the launch options it
    // moves into resolve, and choosing another resolves each repository's again.
    const prompt = within(dialog).getByRole('combobox', { name: 'Prompt' })
    expect(prompt).toHaveFocus()

    await userEvent.selectOptions(prompt, 'Fix security alert')
    await waitFor(() => {
      expect(platform.resolveRepoLaunches).toHaveBeenLastCalledWith({
        repos: ['acme-org/example-repo'],
        promptId: 31,
        agent: '',
      })
    })
    await waitFor(() => {
      expect(within(dialog).getByRole('combobox', { name: 'Prompt' })).toHaveValue('31')
    })
    expect(within(dialog).getByRole('combobox', { name: 'Prompt' })).toHaveFocus()

    // Once the user moves on, it never takes the focus back.
    await userEvent.tab()
    expect(within(dialog).getByRole('combobox', { name: 'Prompt' })).not.toHaveFocus()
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
        onReport={vi.fn()}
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
    const first = deferred<LaunchResult>()
    platform.launchRepo.mockImplementation((req) =>
      req.repo === 'acme-org/example-repo' ? first.promise : Promise.resolve(started()),
    )
    const { dialog, onClose } = open(advisory([row('example-repo', 'todo'), row('api', 'todo'), row('web', 'fixing')]))

    await userEvent.click(await openButton(dialog))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledOnce()
    })
    expect(within(dialog).getByText('Waiting its turn…')).toBeInTheDocument()
    await nextTask()
    expect(platform.launchRepo).toHaveBeenCalledOnce()

    await act(async () => {
      first.resolve(started())
      await first.promise
    })

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo.mock.calls.map(([req]) => req.repo)).toEqual(['acme-org/example-repo', 'acme-org/api'])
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

  it('launches a package’s row of several advisories naming the alert whose fix is the highest version', async () => {
    platform.launchRepo.mockResolvedValue(started())
    const later = {
      ghsa: 'GHSA-7xq3-vh2m-r4wc',
      cves: [],
      severity: 'medium' as const,
      summary: 'A panic in the HTML tokenizer',
      url: 'https://github.com/advisories/GHSA-7xq3-vh2m-r4wc',
      patchedVersion: '0.33.0',
      alerts: 1,
    }
    const card = securityCard({
      package: securityPackage({ to: '0.33.0', advisories: [...securityPackage().advisories, later] }),
      rows: [
        securityRow({ name: 'example-repo', state: 'todo' }, [
          securityAlert({ key: 'dependabot:acme-org/example-repo#7' }),
          securityAlert({ key: 'dependabot:acme-org/example-repo#8', number: 8, severity: 'medium', ghsa: later.ghsa }),
        ]),
      ],
    })
    const { dialog, onClose } = open(card)

    await userEvent.click(await openButton(dialog, 'Open 1 in Claude'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ repo: 'acme-org/example-repo', alert: 'dependabot:acme-org/example-repo#8' }),
    )
  })

  it('launches a clone’s rows of two advisories by the one whose fix is the furthest, raised beside an alert or alone', async () => {
    platform.launchRepo.mockResolvedValue(started())
    const later = 'GHSA-r4d2-us00-xnet'
    const base = blastRow({ name: 'quiet' }).blast

    if (base === null) {
      throw new Error('a row the clones raise has its blast')
    }

    const needs = base.requires.map((q) => ({ ...q, vulnerableRange: '< 0.33.0', patchedVersion: '0.33.0' }))
    const card = securityCard({
      repos: 2,
      package: securityPackage({
        to: '0.33.0',
        advisories: [
          ...securityPackage().advisories,
          {
            ghsa: later,
            cves: [],
            severity: 'medium',
            summary: 'A panic in the HTML tokenizer',
            url: `https://github.com/advisories/${later}`,
            patchedVersion: '0.33.0',
            alerts: 0,
          },
        ],
      }),
      rows: [
        securityRow({
          name: 'example-repo',
          raised: { ...base, key: `dependabot:acme-org/example-repo@${later}`, advisories: [later], requires: needs },
        }),
        blastRow({
          name: 'quiet',
          blast: {
            ...base,
            key: `dependabot:acme-org/quiet@${later}`,
            advisories: ['GHSA-2c6m-9xrv-q8fj', later],
            requires: needs,
          },
        }),
      ],
    })
    const { dialog, onClose } = open(card)

    await userEvent.click(await openButton(dialog, 'Open 2 in Claude'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo.mock.calls.map(([req]) => [req.repo, req.alert])).toEqual([
      ['acme-org/example-repo', `dependabot:acme-org/example-repo@${later}`],
      ['acme-org/quiet', `dependabot:acme-org/quiet@${later}`],
    ])
  })

  it('ticks a row the clones alone raise, launches it by its own key, and holds a clone behind', async () => {
    platform.launchRepo.mockResolvedValue(started())
    const behind = blastRow({
      name: 'site',
      state: 'behind',
      context: { state: 'behind', pull: null, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
    })
    const { dialog, onClose } = open(advisory([row('example-repo', 'todo'), blastRow(), behind]))

    const billing = dialog.querySelector('[data-fix-row="acme-org/billing"]')

    if (!(billing instanceof HTMLElement)) {
      throw new Error('the row the clones raise is listed')
    }

    expect(box(dialog, 'billing')).toBeChecked()
    expect(within(billing).getByText('go.mod requires 0.30.0')).toBeInTheDocument()
    expect(box(dialog, 'site')).toBeDisabled()
    expect(box(dialog, 'site')).not.toBeChecked()
    expect(
      within(dialog).getByText('Not ticked: Fixed on GitHub: fetch your clone, and the row clears.'),
    ).toBeInTheDocument()

    await userEvent.click(await openButton(dialog, 'Open 2 in Claude'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo).toHaveBeenCalledWith(
      expect.objectContaining({
        repo: 'acme-org/billing',
        dir: '~/projects/billing',
        promptId: 32,
        alert: 'dependabot:acme-org/billing@GHSA-2c6m-9xrv-q8fj',
      }),
    )
    expect(platform.launchRepo.mock.calls.map(([req]) => req.repo)).toEqual([
      'acme-org/example-repo',
      'acme-org/billing',
    ])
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

  it('stops after the launch in flight once closed, the rest left to do, and says what it did', async () => {
    const first = deferred<LaunchResult>()
    platform.launchRepo.mockImplementation((req) =>
      req.repo === 'acme-org/api' ? first.promise : Promise.resolve(started()),
    )
    const { dialog, onClose, onReport } = open(
      advisory([row('api', 'todo'), row('web', 'todo'), row('infra', 'todo')]),
      'acme-org/api',
    )

    await userEvent.click(await openButton(dialog))
    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledOnce()
    })
    expect(
      within(dialog).getByText('Closing stops the launches after the one under way; the rest stay to do.'),
    ).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalledOnce()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await act(async () => {
      first.resolve(started())
      await first.promise
    })
    await nextTask()

    expect(platform.launchRepo).toHaveBeenCalledOnce()
    expect(onReport).toHaveBeenCalledExactlyOnceWith({
      text: 'Fix stopped when its dialog closed: 1 started, 2 not started.',
      detail: 'Started: acme-org/api. Not started, still to do: acme-org/web, acme-org/infra.',
      tone: 'warning',
    })
  })

  it('stops once its page hides it, and says what was held and refused', async () => {
    const third = deferred<LaunchResult>()
    platform.launchRepo.mockImplementation((req) => {
      switch (req.repo) {
        case 'acme-org/api':
          return Promise.resolve(launchResult({ hold: runningHold() }))
        case 'acme-org/busy':
          return Promise.reject(new Error('A release is using acme-org/busy right now.'))
        case 'acme-org/web':
          return third.promise
        default:
          return Promise.resolve(started())
      }
    })
    const { dialog, onReport, unmount } = open(
      advisory([row('api', 'todo'), row('busy', 'todo'), row('web', 'todo'), row('infra', 'todo')]),
      'acme-org/api',
    )

    await userEvent.click(await openButton(dialog))
    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledTimes(3)
    })

    unmount()

    await act(async () => {
      third.resolve(started())
      await third.promise
    })
    await nextTask()

    expect(platform.launchRepo).toHaveBeenCalledTimes(3)
    expect(onReport).toHaveBeenCalledExactlyOnceWith({
      text: 'Fix stopped when its dialog closed: 1 started, 1 held, 1 refused, 1 not started.',
      detail:
        'Started: acme-org/web. Held, a session already running where each would start: acme-org/api. ' +
        'Refused: acme-org/busy (A release is using acme-org/busy right now). Not started, still to do: acme-org/infra.',
      tone: 'warning',
    })
  })

  it('shows a clone that failed on its row, and starts the others all the same', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) =>
          repo === 'acme-org/infra'
            ? repoTarget(repo, { clone: cloneTarget({ repo, cloned: false, dir: '~/projects/infra' }) })
            : repoTarget(repo),
        ),
      ),
    )
    platform.cloneRepository.mockRejectedValue(new Error('clone acme-org/infra: repository not found'))
    platform.launchRepo.mockResolvedValue(started())
    const { dialog, onClose } = open(advisory([row('infra', 'todo'), row('web', 'todo')]), 'acme-org/infra')

    await userEvent.click(await openButton(dialog))

    expect(await within(dialog).findByText('clone acme-org/infra: repository not found')).toBeInTheDocument()
    expect(await within(dialog).findByText('Started in sec-net-20261128')).toBeInTheDocument()
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ repo: 'acme-org/web' }))
    expect(onClose).not.toHaveBeenCalled()
  })

  it('opens again the repositories that didn’t start, never those that did', async () => {
    let busy = true
    platform.launchRepo.mockImplementation((req) =>
      req.repo === 'acme-org/busy' && busy
        ? Promise.reject(new Error('A release is using acme-org/busy right now.'))
        : Promise.resolve(started()),
    )
    const { dialog, onClose } = open(advisory([row('api', 'todo'), row('busy', 'todo')]), 'acme-org/api')

    await userEvent.click(await openButton(dialog))

    expect(await within(dialog).findByText('A release is using acme-org/busy right now.')).toBeInTheDocument()
    expect(box(dialog, 'api')).toBeDisabled()
    expect(box(dialog, 'busy')).toBeEnabled()
    expect(box(dialog, 'busy')).toBeChecked()
    expect(within(dialog).getByRole('button', { name: 'Done' })).toBeInTheDocument()

    busy = false
    await userEvent.click(await openButton(dialog, 'Open 1 in Claude'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo.mock.calls.map(([req]) => req.repo)).toEqual([
      'acme-org/api',
      'acme-org/busy',
      'acme-org/busy',
    ])
  })

  it('stays open for a fix the Security tab couldn’t record, and leaves it to tick again', async () => {
    const unrecorded =
      'The fix started, but the Security tab couldn’t record it, so its row won’t follow the session or its pull request.'
    platform.launchRepo.mockResolvedValue(launchResult({ worktree: 'sec-net-20261128', notice: unrecorded }))
    const { dialog, onClose } = open(advisory([row('api', 'todo')]), 'acme-org/api')

    await userEvent.click(await openButton(dialog))

    expect(await within(dialog).findByText(`Started in sec-net-20261128. ${unrecorded}`)).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
    expect(box(dialog, 'api')).toBeEnabled()
    expect(box(dialog, 'api')).not.toBeChecked()
  })

  describe('repositories that launch in different agents', () => {
    // mixedTargets resolve api to Claude and web to Codex with no agent chosen, and each to
    // the agent the request names otherwise.
    const mixedTargets = (req: { repos: string[]; agent: string }) =>
      Promise.resolve(
        req.repos.map((repo) => {
          const target = repoTarget(repo)
          const own = repo === 'acme-org/web' ? codexAgent() : claudeAgent()
          const chosen = req.agent === 'codex' ? codexAgent() : req.agent === 'claude' ? claudeAgent() : own

          return target.resolution === null
            ? target
            : { ...target, resolution: { ...target.resolution, agent: chosen, agentInherited: own.id } }
        }),
      )

    it('turn the model and effort off while none is chosen, and send none of them', async () => {
      platform.resolveRepoLaunches.mockImplementation(mixedTargets)
      platform.launchRepo.mockResolvedValue(started())
      const { dialog } = open(advisory([row('api', 'todo'), row('web', 'todo')]), 'acme-org/api')

      expect(await within(dialog).findByText('1 in Claude, 1 in Codex')).toBeInTheDocument()
      expect(within(dialog).getByRole('combobox', { name: 'Model' })).toBeDisabled()
      expect(within(dialog).getByRole('combobox', { name: 'Effort' })).toBeDisabled()
      expect(within(dialog).getByText(/These repositories launch in different agents/)).toBeInTheDocument()
      expect(within(dialog).getByRole('radio', { name: 'Claude' })).not.toBeChecked()
      expect(within(dialog).getByRole('radio', { name: 'Codex' })).not.toBeChecked()

      await userEvent.click(await openButton(dialog, 'Open 2'))

      await waitFor(() => {
        expect(platform.launchRepo).toHaveBeenCalledTimes(2)
      })

      for (const [req] of platform.launchRepo.mock.calls) {
        expect(req).toMatchObject({ agent: '', model: null, effort: null, fast: null, profile: '' })
      }
    })

    it('send the agent the user chooses to every repository, the lead’s own included', async () => {
      platform.resolveRepoLaunches.mockImplementation(mixedTargets)
      platform.launchRepo.mockResolvedValue(started())
      const { dialog } = open(advisory([row('api', 'todo'), row('web', 'todo')]), 'acme-org/api')

      await within(dialog).findByText('1 in Claude, 1 in Codex')
      await userEvent.click(within(dialog).getByRole('radio', { name: 'Claude' }))

      await waitFor(() => {
        expect(platform.resolveRepoLaunches).toHaveBeenLastCalledWith(expect.objectContaining({ agent: 'claude' }))
      })
      expect(await within(dialog).findByRole('combobox', { name: 'Model' })).toBeEnabled()
      await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Model' }), 'opus')

      await userEvent.click(await openButton(dialog, 'Open 2 in Claude'))

      await waitFor(() => {
        expect(platform.launchRepo).toHaveBeenCalledTimes(2)
      })

      for (const [req] of platform.launchRepo.mock.calls) {
        expect(req).toMatchObject({ agent: 'claude', model: 'opus' })
      }
    })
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

    it('never offers a prompt that fixes many alerts at once', async () => {
      const { dialog } = open(secretCard('active'), 'acme-org/web', [...library, fixMany])

      const select = await within(dialog).findByRole('combobox', { name: 'Prompt' })
      expect(
        within(select)
          .getAllByRole('option')
          .map((o) => o.textContent),
      ).toEqual(['Remove leaked secret'])
    })
  })

  describe('with a prompt for many alerts, the batch path', () => {
    // openBatch renders the dialog on card with the batch prompt in the library.
    function openBatch(card: SecurityCard, first = 'acme-org/example-repo') {
      return open(card, first, [...library, fixMany])
    }

    it('offers it first, and launches each repository with every alert of its row in one session', async () => {
      platform.launchRepo.mockResolvedValue(started())
      const raised = blastRow({ name: 'example-repo' }).blast
      const alerts = [
        securityAlert({ key: 'dependabot:acme-org/example-repo#7' }),
        securityAlert({ key: 'dependabot:acme-org/example-repo#8', number: 8 }),
      ]
      const card = securityCard({
        repos: 2,
        rows: [
          securityRow(
            {
              name: 'example-repo',
              raised: raised === null ? null : { ...raised, key: 'dependabot:acme-org/example-repo@GHSA-r' },
              // Its alerts' unit, and the unit of what its clone raises beside them.
              units: [...rowUnitsOf(alerts), ...rowUnitsOf([], ['GHSA-r'])],
            },
            alerts,
          ),
          blastRow(),
        ],
      })
      const { dialog, onClose } = openBatch(card)

      const select = await within(dialog).findByRole('combobox', { name: 'Prompt' })
      expect(
        within(select)
          .getAllByRole('option')
          .map((o) => o.textContent),
      ).toEqual(['Fix repo alerts', 'Fix carefully', 'Fix security alert'])
      expect(select).toHaveValue('50')

      await userEvent.click(await openButton(dialog, 'Open 2 in Claude'))

      await waitFor(() => {
        expect(onClose).toHaveBeenCalledOnce()
      })
      expect(platform.launchRepo.mock.calls.map(([req]) => [req.repo, req.alert, req.alerts, req.promptId])).toEqual([
        [
          'acme-org/example-repo',
          '',
          [
            'dependabot:acme-org/example-repo#7',
            'dependabot:acme-org/example-repo#8',
            'dependabot:acme-org/example-repo@GHSA-r',
          ],
          50,
        ],
        ['acme-org/billing', '', ['dependabot:acme-org/billing@GHSA-2c6m-9xrv-q8fj'], 50],
      ])
    })

    it('sends only the units a batch may take, saying why it leaves one with no fix out, and holds a row of none', async () => {
      platform.launchRepo.mockResolvedValue(started())
      // lodash is fixed in 4.17.21 for its web/ advisory, and has no fix yet for its tools/ one.
      const advisory = (ghsa: string, patchedVersion: string) => ({
        ghsa,
        cves: [],
        severity: 'high' as const,
        summary: 'Prototype pollution',
        url: `https://github.com/advisories/${ghsa}`,
        patchedVersion,
        alerts: 1,
      })
      const alertOf = (name: string, n: number, ghsa: string, manifestPath: string) =>
        securityAlert({ key: `dependabot:acme-org/${name}#${String(n)}`, number: n, ghsa, manifestPath })
      const web = alertOf('example-repo', 1, 'GHSA-lodash-0001', 'web/package.json')
      const tools = alertOf('example-repo', 2, 'GHSA-lodash-0002', 'tools/package.json')
      const toolsOnly = alertOf('api', 3, 'GHSA-lodash-0002', 'tools/package.json')
      const card = securityCard({
        key: 'dependabot:npm/lodash',
        title: 'lodash',
        repos: 2,
        package: securityPackage({
          ecosystem: 'npm',
          name: 'lodash',
          to: '4.17.21',
          advisories: [advisory('GHSA-lodash-0001', '4.17.21'), advisory('GHSA-lodash-0002', '')],
        }),
        rows: [
          securityRow({ name: 'example-repo', units: [...rowUnitsOf([web]), ...rowUnitsOf([tools])] }, [web, tools]),
          securityRow({ name: 'api', units: rowUnitsOf([toolsOnly]) }, [toolsOnly]),
        ],
      })
      const { dialog, onClose } = openBatch(card)

      expect(await within(dialog).findByRole('combobox', { name: 'Prompt' })).toHaveValue('50')
      await waitFor(() => {
        expect(box(dialog, 'api')).toBeDisabled()
      })
      expect(
        within(dialog).getByText('Not ticked: No fix released yet for lodash in tools/package.json.'),
      ).toBeInTheDocument()
      expect(dialog.querySelector('[data-fix-row="acme-org/example-repo"] [data-left-out]')).toHaveTextContent(
        'Left out: No fix released yet for lodash in tools/package.json.',
      )

      await userEvent.click(await openButton(dialog, 'Open 1 in Claude'))

      await waitFor(() => {
        expect(onClose).toHaveBeenCalledOnce()
      })
      expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ repo: 'acme-org/example-repo', alerts: ['dependabot:acme-org/example-repo#1'] }),
      )
    })

    it('holds a row already under way or set aside, until a prompt for one alert is chosen', async () => {
      const { dialog } = openBatch(
        advisory([
          row('example-repo', 'todo'),
          pulled('fix-repo', 'fix-open', 123, 'fix'),
          row('quiet-repo', 'snoozed'),
        ]),
      )

      expect(await within(dialog).findByRole('combobox', { name: 'Prompt' })).toHaveValue('50')
      await waitFor(() => {
        expect(box(dialog, 'fix-repo')).toBeDisabled()
      })
      expect(box(dialog, 'quiet-repo')).toBeDisabled()
      expect(
        within(dialog).getAllByText(
          'Not ticked: A prompt for many alerts fixes only what’s still to do: choose one for a single alert to fix it again.',
        ),
      ).toHaveLength(2)
      expect(await openButton(dialog, 'Open 1 in Claude')).toBeEnabled()

      await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Prompt' }), 'Fix carefully')

      await waitFor(() => {
        expect(box(dialog, 'fix-repo')).toBeEnabled()
      })
      expect(box(dialog, 'quiet-repo')).toBeEnabled()
    })

    it('previews the lead repository’s launch with every alert of its row', async () => {
      const { dialog } = openBatch(advisory([row('example-repo', 'todo')]))

      await userEvent.click(await within(dialog).findByRole('button', { name: /Preview acme-org\/example-repo/ }))

      await waitFor(() => {
        expect(platform.previewRepoLaunch).toHaveBeenLastCalledWith(
          expect.objectContaining({ promptId: 50, alert: '', alerts: ['dependabot:acme-org/example-repo#7'] }),
        )
      })
    })
  })
})

import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { BulkPick } from '../../lib/securityBulkFix'
import type { LaunchHold, Prompt, SecurityFixPlan, SecurityFixUnit } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  agents,
  cloneTarget,
  fixAlert,
  fixPlan,
  fixUnit,
  launchResult,
  prompt,
  repoLaunchPreview,
  repoTarget,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import BulkFixDialog from './BulkFixDialog'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

// The library: the batch starter, a batch prompt for Dependabot alone, and a prompt that
// fixes one alert at a time, which the dialog never offers.
const fixRepo = prompt({
  id: 50,
  nickname: 'Fix repo alerts',
  name: 'Fix repository alerts',
  appliesTo: 'alert',
  alertKinds: ['dependabot', 'code-scanning'],
  batch: true,
})
const bumpAll = prompt({
  id: 51,
  nickname: 'Bump them all',
  appliesTo: 'alert',
  alertKinds: ['dependabot'],
  batch: true,
})
const fixOne = prompt({ id: 31, nickname: 'Fix security alert', appliesTo: 'alert', alertKinds: ['dependabot'] })
const library: Prompt[] = [fixOne, fixRepo, bumpAll]

// at is the next alert number, so every alert of a test's plans is its own.
let at = 100

// bump is a Dependabot unit of pkg in web/package.json on repo (owner/name), its one alert
// high, to do unless overrides say otherwise.
function bump(repo: string, pkg: string, overrides: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
  const [owner = '', name = ''] = repo.split('/')
  const n = at++

  return fixUnit({
    key: `dependabot:npm:${pkg}:web/package.json`,
    owner,
    name,
    repoKey: repo,
    label: pkg,
    package: pkg,
    alerts: [fixAlert(n, 'high', { key: `dependabot:${repo}#${String(n)}` })],
    ...overrides,
  })
}

// rule is a code scanning unit of CodeQL's rule id on repo, its one alert medium.
function rule(repo: string, id: string): SecurityFixUnit {
  const n = at++

  return fixUnit({
    key: `code-scanning:CodeQL:${id}`,
    kind: 'code-scanning',
    label: id,
    ecosystem: '',
    package: '',
    manifest: '',
    manifests: [],
    scope: '',
    to: '',
    tool: 'CodeQL',
    rule: id,
    alerts: [fixAlert(n, 'medium', { key: `code-scanning:${repo}#${String(n)}`, ghsa: '', manifestPath: '' })],
  })
}

// many are n units to do on repo, worst first.
function many(repo: string, n: number): SecurityFixUnit[] {
  return Array.from({ length: n }, (_, i) => bump(repo, `pkg-${String(i + 1).padStart(2, '0')}`))
}

// pickOf is repo's pick of units, all ticked unless keys says which.
function pickOf(repo: string, units: readonly SecurityFixUnit[], keys = units.map((u) => u.key)): BulkPick {
  const [owner = '', name = ''] = repo.split('/')

  return { card: `repo:${repo}`, owner, name, cloned: true, units: keys }
}

// keysOf are the alert keys units name.
function keysOf(units: readonly SecurityFixUnit[]): string[] {
  return units.flatMap((u) => u.alerts.map((a) => a.key))
}

const api = 'acme-org/example-api'
const web = 'acme-org/example-web'

// open renders the dialog on picks, each repository's plan in plans, its host unmounting it
// once it closes, as the Security tab does.
function open(
  picks: BulkPick[],
  plans: Record<string, SecurityFixPlan>,
  over: { samples?: boolean; prompts?: Prompt[] } = {},
) {
  platform.repoFixPlan.mockImplementation((repo) => Promise.resolve(plans[repo] ?? fixPlan([])))
  platform.listPrompts.mockResolvedValue(over.prompts ?? library)
  const onReport = vi.fn()
  const onLaunched = vi.fn()
  let unmount: () => void = () => undefined
  const onClose = vi.fn(() => {
    unmount()
  })
  const view = renderAt(
    <BulkFixDialog
      picks={picks}
      agents={agents()}
      cloneWhere="~/projects"
      samples={over.samples ?? false}
      onLaunched={onLaunched}
      onClose={onClose}
      onReport={onReport}
    />,
  )

  unmount = view.unmount

  return { onClose, onReport, onLaunched, dialog: screen.getByRole('dialog') }
}

// rowOf is the dialog's row of repo.
function rowOf(dialog: HTMLElement, repo: string): HTMLElement {
  const row = dialog.querySelector<HTMLElement>(`[data-bulk-row="${repo}"]`)

  if (row === null) {
    throw new Error(`no row of ${repo}`)
  }

  return row
}

describe('BulkFixDialog', () => {
  it('launches one session for each repository, of the fixes ticked there, one after another, and closes', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const apiUnits = [bump(api, 'lodash'), rule(api, 'go/sql-injection'), bump(api, 'qs')]
    const webUnits = [bump(web, 'lodash')]
    // The user ticked two of example-api's fixes, and example-web's one.
    const { dialog, onClose } = open(
      [pickOf(api, apiUnits, [apiUnits[0]?.key ?? '', apiUnits[1]?.key ?? '']), pickOf(web, webUnits)],
      { [api]: fixPlan(apiUnits), [web]: fixPlan(webUnits) },
    )

    expect(dialog).toHaveAccessibleName('Fix 2 repositories')
    expect(await within(dialog).findByText('2 of 2 ticked · 3 fixes')).toBeInTheDocument()
    expect(rowOf(dialog, api)).toHaveTextContent('2 fixes · 2 alerts')
    expect(rowOf(dialog, api)).toHaveTextContent('lodash, go/sql-injection')
    expect(platform.repoFixPlan).toHaveBeenCalledWith(api)
    expect(platform.repoFixPlan).toHaveBeenCalledWith(web)

    await userEvent.click(await within(dialog).findByRole('button', { name: 'Open 2 sessions in Claude · 3 fixes' }))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo.mock.calls.map(([req]) => [req.repo, req.promptId, req.alerts])).toEqual([
      [api, 50, keysOf(apiUnits.slice(0, 2))],
      [web, 50, keysOf(webUnits)],
    ])
  })

  it('leaves out a ticked fix a launch took since, and holds a repository with none left', async () => {
    const claimed = { state: 'fixing' as const, claimedBy: 'sec-example-api-20261207' }
    const apiUnits = [bump(api, 'lodash'), bump(api, 'qs', claimed)]
    const webUnits = [bump(web, 'lodash', claimed)]
    const { dialog } = open([pickOf(api, apiUnits), pickOf(web, webUnits)], {
      [api]: fixPlan(apiUnits),
      [web]: fixPlan(webUnits),
    })

    expect(await within(dialog).findByText('1 of 2 ticked · 1 fix')).toBeInTheDocument()
    expect(rowOf(dialog, api)).toHaveTextContent('1 ticked fix left out: in a session or PR now, or gone')
    expect(within(rowOf(dialog, web)).getByRole('checkbox')).toBeDisabled()
    expect(rowOf(dialog, web)).toHaveTextContent('Not ticked: nothing ticked here is still to do.')
    expect(await within(dialog).findByRole('button', { name: 'Open 1 session in Claude · 1 fix' })).toBeEnabled()
  })

  it('warns past 10 fixes, holds past 50, and takes the 10 worst of each as pass 1, unticking the rest', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const apiUnits = many(api, 12)
    const webUnits = many(web, 51)
    const { dialog, onLaunched } = open([pickOf(api, apiUnits), pickOf(web, webUnits)], {
      [api]: fixPlan(apiUnits),
      [web]: fixPlan(webUnits),
    })

    await waitFor(() => {
      expect(dialog.querySelector('[data-guard]')).toHaveTextContent(
        'Large sessions stall: 2 repositories have more than 10 fixes.',
      )
    })
    expect(rowOf(dialog, api)).toHaveTextContent('Large sessions stall: 12 fixes in one.')
    expect(rowOf(dialog, web)).toHaveTextContent('Not ticked: over 50 fixes in one session.')
    expect(await within(dialog).findByRole('button', { name: 'Open 1 session in Claude · 12 fixes' })).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Take the 10 worst of each' }))

    expect(dialog.querySelector('[data-guard]')).toHaveTextContent(
      'Pass 1 now: the 10 worst of each. Each card offers the next pass once this one’s pull request merges.',
    )
    expect(rowOf(dialog, api)).toHaveTextContent('The 10 worst now; 2 fixes wait for the next pass.')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Open 2 sessions in Claude · 20 fixes' }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledTimes(2)
    })
    expect(platform.launchRepo.mock.calls.map(([req]) => req.alerts)).toEqual([
      keysOf(apiUnits.slice(0, 10)),
      keysOf(webUnits.slice(0, 10)),
    ])
    // Each repository that started unticks its every fix, those left for the next pass too.
    expect(onLaunched.mock.calls).toEqual([
      [`repo:${api}`, apiUnits.map((u) => u.key)],
      [`repo:${web}`, webUnits.map((u) => u.key)],
    ])
  })

  it('clones a repository not cloned first', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) =>
          repo === web
            ? repoTarget(repo, { clone: cloneTarget({ repo, cloned: false, dir: '~/projects/example-web' }) })
            : repoTarget(repo),
        ),
      ),
    )
    platform.cloneRepository.mockResolvedValue(cloneTarget({ repo: web, cloned: true, dir: '~/projects/example-web' }))
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const apiUnits = [bump(api, 'lodash')]
    const webUnits = [bump(web, 'lodash')]
    const { dialog, onClose } = open([pickOf(api, apiUnits), pickOf(web, webUnits)], {
      [api]: fixPlan(apiUnits),
      [web]: fixPlan(webUnits),
    })

    expect(await within(rowOf(dialog, web)).findByText('Not cloned: clones into ~/projects first.')).toBeInTheDocument()

    await userEvent.click(await within(dialog).findByRole('button', { name: 'Open 2 sessions in Claude · 2 fixes' }))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.cloneRepository).toHaveBeenCalledExactlyOnceWith(web)
    expect(platform.launchRepo).toHaveBeenLastCalledWith(
      expect.objectContaining({ repo: web, dir: '~/projects/example-web', alerts: keysOf(webUnits) }),
    )
  })

  it('says when the prompt chosen doesn’t fix a kind ticked, and launches nothing', async () => {
    const apiUnits = [bump(api, 'lodash'), rule(api, 'go/sql-injection')]
    const { dialog } = open([pickOf(api, apiUnits)], { [api]: fixPlan(apiUnits) }, { prompts: [bumpAll] })

    expect(await within(dialog).findByText(/doesn’t fix code scanning alerts/)).toBeInTheDocument()
    expect(await within(dialog).findByRole('button', { name: 'Open 1 session in Claude · 2 fixes' })).toBeDisabled()
  })

  it('launches only the repositories left ticked, on the prompt chosen, previewing the first', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    platform.previewRepoLaunch.mockResolvedValue(
      repoLaunchPreview({ prompt: 'Fix the security alerts of acme-org/example-web' }),
    )
    const apiUnits = [bump(api, 'lodash')]
    const webUnits = [bump(web, 'qs')]
    const { dialog } = open([pickOf(api, apiUnits), pickOf(web, webUnits)], {
      [api]: fixPlan(apiUnits),
      [web]: fixPlan(webUnits),
    })

    await userEvent.click(await within(rowOf(dialog, api)).findByRole('checkbox', { name: api }))
    await userEvent.selectOptions(await within(dialog).findByRole('combobox', { name: 'Prompt' }), 'Bump them all')
    await userEvent.click(await within(dialog).findByRole('button', { name: /Preview acme-org\/example-web’s launch/ }))

    await waitFor(() => {
      expect(platform.previewRepoLaunch).toHaveBeenLastCalledWith(
        expect.objectContaining({ repo: web, promptId: 51, alerts: keysOf(webUnits) }),
      )
    })

    await userEvent.click(within(dialog).getByRole('button', { name: 'Open 1 session in Claude · 1 fix' }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ repo: web, promptId: 51, alerts: keysOf(webUnits) }),
      )
    })
  })

  it('shows a hold and a refusal on their rows, starts beside the session once confirmed, and opens the refused again', async () => {
    const hold: LaunchHold = {
      key: 'running:s1',
      reason: 'running',
      running: [
        {
          sessionId: 's1',
          agent: 'claude',
          doing: 'working',
          since: '2026-06-15T11:58:00Z',
          dir: '~/projects/example-api',
          worktree: '',
          repo: api,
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
      dir: '~/projects/example-api',
      worktree: '',
      dirty: 0,
    }
    platform.launchRepo
      .mockResolvedValueOnce(launchResult({ hold }))
      .mockRejectedValueOnce(new Error('A release is using acme-org/example-web right now.'))
      .mockResolvedValue(launchResult({ notice: '' }))
    const apiUnits = [bump(api, 'lodash')]
    const webUnits = [bump(web, 'qs')]
    const { dialog, onClose } = open([pickOf(api, apiUnits), pickOf(web, webUnits)], {
      [api]: fixPlan(apiUnits),
      [web]: fixPlan(webUnits),
    })

    await userEvent.click(await within(dialog).findByRole('button', { name: 'Open 2 sessions in Claude · 2 fixes' }))

    expect(
      await within(rowOf(dialog, web)).findByText('A release is using acme-org/example-web right now.'),
    ).toBeVisible()
    expect(
      within(rowOf(dialog, api)).getByText('Held: a session is already running where it would start.'),
    ).toBeVisible()
    expect(onClose).not.toHaveBeenCalled()

    await userEvent.click(within(rowOf(dialog, api)).getByRole('button', { name: 'Start beside it…' }))
    await userEvent.click(await screen.findByRole('button', { name: /Start another/ }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenLastCalledWith(
        expect.objectContaining({ repo: api, alongside: 'running:s1' }),
      )
    })

    // The refused one can be opened again, alone.
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Open 1 session in Claude · 1 fix' }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenLastCalledWith(expect.objectContaining({ repo: web, alongside: '' }))
    })
  })

  it('launches nothing on sample alerts, saying so', async () => {
    const apiUnits = [bump(api, 'lodash')]
    const { dialog } = open([pickOf(api, apiUnits)], { [api]: fixPlan(apiUnits, { samples: true }) })

    expect(await within(dialog).findByText(/Sample alerts, on sample repositories/)).toBeInTheDocument()
    expect(await within(dialog).findByRole('button', { name: /^Open 1 session/ })).toBeDisabled()
  })
})

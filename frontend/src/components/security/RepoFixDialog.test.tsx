import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { brand } from '../../generated/brand'
import type { RepoFixScope } from '../../lib/securityRepo'
import type { FixPreset } from '../../lib/securityRepoFix'
import type { LaunchHold, Prompt, SecurityFixPlan, SecurityFixUnit, SecuritySeverity } from '../../platform'
import { renderAt } from '../../test/clock'
import {
  agents,
  cloneTarget,
  fixAlert,
  fixClone,
  fixPlan,
  fixUnit,
  launchResult,
  prompt,
  repoLaunchPreview,
  repoTarget,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import RepoFixDialog from './RepoFixDialog'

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
const library: Prompt[] = [fixOne, fixRepo, bumpAll, prompt({ id: 21, nickname: 'Upgrade deps', appliesTo: 'repo' })]

// at is the next alert number, so every alert of a test's plan is its own.
let at = 100

// bump is a Dependabot unit of pkg in web/package.json, its alerts of severities, to do
// unless overrides say otherwise.
function bump(pkg: string, severities: SecuritySeverity[], overrides: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
  return fixUnit({
    key: `dependabot:npm:${pkg}:web/package.json`,
    label: pkg,
    package: pkg,
    alerts: severities.map((s) => fixAlert(at++, s)),
    ...overrides,
  })
}

// rule is a code scanning unit of CodeQL's rule id, its alerts of severities.
function rule(id: string, severities: SecuritySeverity[], overrides: Partial<SecurityFixUnit> = {}): SecurityFixUnit {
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
    ruleName: 'Database query built from user-controlled sources',
    places: severities.length,
    files: ['api/db.go'],
    alerts: severities.map((s) => {
      const n = at++

      return fixAlert(n, s, { key: `code-scanning:acme-org/example-api#${String(n)}`, ghsa: '', manifestPath: '' })
    }),
    ...overrides,
  })
}

// secret is a leaked generic API key's unit, fixed alone.
function secret(): SecurityFixUnit {
  return fixUnit({
    key: 'secret:9',
    kind: 'secret-scanning',
    label: 'Generic API key',
    ecosystem: '',
    package: '',
    manifest: '',
    manifests: [],
    scope: '',
    to: '',
    secretType: 'generic_api_key',
    secretTypeName: 'Generic API key',
    where: { path: 'deploy/staging.env', startLine: 4, endLine: 4, commit: '' },
    alerts: [fixAlert(9, 'critical', { key: 'secret-scanning:acme-org/example-api#9', ghsa: '', manifestPath: '' })],
  })
}

// mixed is a repository's units, worst first: a critical bump, a high one, a medium bump
// only to develop, a low one, and a medium code scanning rule.
function mixed(): SecurityFixUnit[] {
  return [
    bump('golang.org/x/crypto', ['critical', 'high']),
    bump('lodash', ['high', 'high']),
    rule('go/sql-injection', ['medium', 'medium', 'medium']),
    bump('eslint', ['medium'], { scope: 'development' }),
    bump('minimist', ['low']),
  ]
}

// many are n units to do, worst first, each a high bump of one alert.
function many(n: number): SecurityFixUnit[] {
  return Array.from({ length: n }, (_, i) => bump(`pkg-${String(i + 1).padStart(2, '0')}`, ['high']))
}

// open renders the dialog on acme-org/example-api's units, opened on scope, its host
// unmounting it once it closes, as the Security tab does.
function open(
  units: SecurityFixUnit[],
  scope: RepoFixScope = 'all',
  over: {
    cloned?: boolean
    samples?: boolean
    prompts?: Prompt[]
    preset?: FixPreset | null
    plan?: Partial<SecurityFixPlan>
  } = {},
) {
  platform.repoFixPlan.mockResolvedValue(fixPlan(units, over.plan))
  platform.listPrompts.mockResolvedValue(over.prompts ?? library)
  platform.previewRepoLaunch.mockResolvedValue(
    repoLaunchPreview({
      prompt: 'Fix the security alerts of acme-org/example-api…\n- [ ] [U1] Bump lodash\n- [ ] [U2] Bump minimist\n',
      worktree: {
        path: `~/projects/.${brand.slug}/worktrees/example-api/sec-example-api-20261207`,
        branch: 'sec-example-api-20261207',
        base: 'origin/main',
        baseFromSettings: false,
        dirty: -1,
        action: 'create',
        name: 'sec-example-api-20261207',
      },
    }),
  )
  const onReport = vi.fn()
  const onFixSecret = vi.fn()
  let unmount: () => void = () => undefined
  const onClose = vi.fn(() => {
    unmount()
  })
  const view = renderAt(
    <RepoFixDialog
      owner="acme-org"
      name="example-api"
      cloned={over.cloned ?? true}
      scope={scope}
      preset={over.preset ?? null}
      agents={agents()}
      cloneWhere="~/projects"
      samples={over.samples ?? false}
      onFixSecret={onFixSecret}
      onClose={onClose}
      onReport={onReport}
    />,
  )

  unmount = view.unmount

  return { onClose, onReport, onFixSecret, dialog: screen.getByRole('dialog', { name: 'Fix acme-org/example-api' }) }
}

// scopeButton is the dialog's scope button whose name starts with label.
async function scopeButton(dialog: HTMLElement, label: string): Promise<HTMLElement> {
  return within(dialog).findByRole('button', { name: new RegExp(`^${label}: `) })
}

// openButton is the dialog's launch button, once the launch resolves.
async function openButton(dialog: HTMLElement, label: string | RegExp = / · \d+ fix(es)?$/): Promise<HTMLElement> {
  return within(dialog).findByRole('button', { name: label })
}

// section is the button heading the section title.
function section(dialog: HTMLElement, title: string): HTMLElement {
  return within(dialog).getByRole('button', { name: new RegExp(`^${title}`) })
}

// sizeOf is the Size row's count.
function sizeOf(dialog: HTMLElement): string {
  return dialog.querySelector('[data-size]')?.textContent ?? ''
}

describe('RepoFixDialog', () => {
  it('counts each scope as Go does, starts on Everything, and ticks a scope’s fixes alone', async () => {
    const { dialog } = open(mixed())

    expect(await scopeButton(dialog, 'Critical & high')).toHaveAccessibleName('Critical & high: 2 fixes')
    expect(within(dialog).getByRole('button', { name: 'Critical & high: 2 fixes' })).toHaveAttribute(
      'title',
      '2 fixes · 4 alerts',
    )
    expect(within(dialog).getByRole('button', { name: 'Runtime: 4 fixes' })).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Everything: 5 fixes' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).getByRole('button', { name: 'Custom: tick your own' })).toHaveAttribute(
      'aria-pressed',
      'false',
    )
    // The pressed scope takes the focus once the fixes are read.
    expect(within(dialog).getByRole('button', { name: 'Everything: 5 fixes' })).toHaveFocus()
    expect(sizeOf(dialog)).toContain('5 of 50')
    expect(await openButton(dialog, 'Open in Claude · 5 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Critical & high: 2 fixes' }))

    expect(within(dialog).getByRole('button', { name: 'Critical & high: 2 fixes' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(sizeOf(dialog)).toContain('2 of 50')
    expect(await openButton(dialog, 'Open in Claude · 2 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Runtime: 4 fixes' }))

    expect(await openButton(dialog, 'Open in Claude · 4 fixes')).toBeEnabled()
    // Each section stays closed: the usual launch is scope, then Open.
    for (const title of ['Fixes', 'Launch', 'Preview']) {
      expect(section(dialog, title)).toHaveAttribute('aria-expanded', 'false')
    }
  })

  it('opens on the scope the card’s ▾ chose, a kind’s fixes on Custom', async () => {
    const { dialog } = open(mixed(), 'code-scanning')

    expect(await scopeButton(dialog, 'Custom')).toHaveAccessibleName('Custom: 1 fix')
    expect(within(dialog).getByRole('button', { name: 'Custom: 1 fix' })).toHaveAttribute('aria-pressed', 'true')
    expect(await openButton(dialog, 'Open in Claude · 1 fix')).toBeEnabled()
  })

  it('opens Fixes for Custom and Choose…, Choose… with nothing ticked', async () => {
    const { dialog } = open(mixed(), 'choose')

    expect(await scopeButton(dialog, 'Custom')).toHaveAttribute('aria-pressed', 'true')
    expect(section(dialog, 'Fixes')).toHaveAttribute('aria-expanded', 'true')
    expect(section(dialog, 'Fixes')).toHaveTextContent('Nothing ticked · open to choose')
    expect(await openButton(dialog, 'Open in Claude · 0 fixes')).toBeDisabled()

    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'lodash in web/package.json' }))

    expect(await openButton(dialog, 'Open in Claude · 1 fix')).toBeEnabled()

    await userEvent.click(section(dialog, 'Fixes'))
    expect(section(dialog, 'Fixes')).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Custom: 1 fix' }))
    expect(section(dialog, 'Fixes')).toHaveAttribute('aria-expanded', 'true')
  })

  it('opens one section at a time', async () => {
    const { dialog } = open(mixed())

    await scopeButton(dialog, 'Everything')
    await userEvent.click(section(dialog, 'Launch'))

    expect(section(dialog, 'Launch')).toHaveAttribute('aria-expanded', 'true')
    expect(await within(dialog).findByRole('combobox', { name: 'Prompt' })).toBeInTheDocument()

    await userEvent.click(section(dialog, 'Preview'))

    expect(section(dialog, 'Preview')).toHaveAttribute('aria-expanded', 'true')
    expect(section(dialog, 'Launch')).toHaveAttribute('aria-expanded', 'false')
    expect(within(dialog).queryByRole('combobox', { name: 'Prompt' })).not.toBeInTheDocument()

    await userEvent.click(section(dialog, 'Preview'))

    for (const title of ['Fixes', 'Launch', 'Preview']) {
      expect(section(dialog, title)).toHaveAttribute('aria-expanded', 'false')
    }
  })

  it('says what each section holds while closed', async () => {
    const units = [...mixed(), bump('qs', ['medium'], { state: 'fixing', claimedBy: 'sec-example-api-20261201' })]
    const { dialog } = open(units)

    await scopeButton(dialog, 'Everything')

    expect(section(dialog, 'Fixes')).toHaveTextContent(
      '5 fixes · 9 alerts · 1 left out (in a session or PR) · x/crypto, lodash, go/sql-injection, eslint, +1',
    )
    await waitFor(() => {
      expect(section(dialog, 'Launch')).toHaveTextContent(
        'Claude · default model · High effort · Fix repo alerts · sec-example-api-20261207',
      )
    })
    expect(section(dialog, 'Preview')).toHaveTextContent('4 lines · one pull request for 9 alerts')
  })

  it('warns past 10 fixes, takes the 10 worst, or splits them into passes', async () => {
    const units = [bump('first', ['critical']), ...many(22)]
    const { dialog } = open(units)

    await scopeButton(dialog, 'Everything')

    const guard = () => dialog.querySelector<HTMLElement>('[data-guard]')
    expect(guard()).toHaveTextContent('Large sessions stall: 23 fixes in one.')
    expect(await openButton(dialog, 'Open in Claude · 23 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Split into 3 passes' }))

    expect(guard()).toHaveTextContent(
      'Pass 1 of 3 now: the 10 worst, 10 alerts. The card offers the next pass once this one’s pull request merges.',
    )
    expect(await openButton(dialog, 'Open pass 1 in Claude · 10 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'One session' }))

    expect(await openButton(dialog, 'Open in Claude · 23 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Take the 10 worst' }))

    expect(guard()).toBeNull()
    expect(sizeOf(dialog)).toContain('10 of 50')
    expect(within(dialog).getByRole('button', { name: 'Custom: 10 fixes' })).toHaveAttribute('aria-pressed', 'true')

    await userEvent.click(section(dialog, 'Fixes'))

    // The worst first: the critical bump, then the first nine of the rest.
    expect(within(dialog).getByRole('checkbox', { name: 'first in web/package.json' })).toBeChecked()
    expect(within(dialog).getByRole('checkbox', { name: 'pkg-09 in web/package.json' })).toBeChecked()
    expect(within(dialog).getByRole('checkbox', { name: 'pkg-10 in web/package.json' })).not.toBeChecked()
  })

  it('launches pass 1 alone, the 10 worst, in one session', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const units = many(12)
    const { dialog, onClose } = open(units)

    await scopeButton(dialog, 'Everything')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Split into 2 passes' }))
    await userEvent.click(await openButton(dialog, 'Open pass 1 in Claude · 10 fixes'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ alerts: units.slice(0, 10).flatMap((u) => u.alerts.map((a) => a.key)) }),
    )
  })

  it('refuses more than 50 fixes in one session', async () => {
    const { dialog } = open(many(51))

    await scopeButton(dialog, 'Everything')

    expect(dialog.querySelector('[data-guard]')).toHaveTextContent('Over 50 fixes. One checklist holds 50 at most.')
    expect(sizeOf(dialog)).toContain('51 of 50')
    expect(await openButton(dialog, 'Open in Claude · 51 fixes')).toBeDisabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Take the 10 worst' }))

    expect(await openButton(dialog, 'Open in Claude · 10 fixes')).toBeEnabled()
  })

  it('leaves out what something already handles, saying why, and counts it', async () => {
    const pull = {
      repo: 'acme-org/example-api',
      number: 88,
      url: 'https://github.com/acme-org/example-api/pull/88',
      state: 'open' as const,
      by: 'fix' as const,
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
    const units = [
      bump('lodash', ['high']),
      bump('qs', ['high'], { state: 'fixing', claimedBy: 'sec-example-api-20261201' }),
      bump('minimist', ['medium'], {
        state: 'fix-open',
        context: { state: 'fix-open', pull, session: null, routine: null, dependabotError: null, snoozedUntil: '' },
      }),
      bump('left-pad', ['low'], { noFix: true, to: '' }),
    ]
    const { dialog } = open(units, 'choose')

    await scopeButton(dialog, 'Custom')

    expect(section(dialog, 'Fixes')).toHaveTextContent('Nothing ticked · 2 left out (in a session or PR)')
    expect(within(dialog).getByRole('checkbox', { name: 'qs in web/package.json' })).toBeDisabled()
    expect(within(dialog).getByText(/In batch sec-example-api-20261201, left out/)).toBeInTheDocument()
    expect(within(dialog).getByRole('checkbox', { name: 'minimist in web/package.json' })).toBeDisabled()
    expect(within(dialog).getByText(/PR #88 open, left out/)).toBeInTheDocument()
    expect(within(dialog).getByRole('checkbox', { name: 'left-pad in web/package.json' })).toBeDisabled()
    expect(within(dialog).getByText('No fix released yet')).toBeInTheDocument()
    expect(within(dialog).getByRole('checkbox', { name: 'lodash in web/package.json' })).toBeEnabled()
    // The group's heading counts what it ticks of all it lists.
    expect(within(dialog).getByRole('heading', { name: /Dependabot · npm · web\/package.json/ })).toHaveTextContent(
      '0 of 4 ticked',
    )
  })

  it('never batches a leaked secret: its box stays off, and Fix alone… opens its own dialog', async () => {
    const { dialog, onFixSecret, onClose } = open([bump('lodash', ['high']), secret()], 'choose')

    await scopeButton(dialog, 'Custom')

    expect(within(dialog).getByRole('checkbox', { name: 'Generic API key: never fixed with others' })).toBeDisabled()
    expect(within(dialog).getByText(/1 leaked secret, fixed alone/)).toBeInTheDocument()
    expect(within(dialog).getByRole('heading', { name: 'Leaked secret' })).not.toHaveTextContent('ticked')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Fix alone…' }))

    expect(onClose).toHaveBeenCalledOnce()
    expect(onFixSecret).toHaveBeenCalledExactlyOnceWith(
      'secret-scanning:acme-org/example-api#9',
      'acme-org/example-api',
    )
  })

  it('clones a repository not cloned first: Clone and open', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) =>
          repoTarget(repo, { clone: cloneTarget({ repo, cloned: false, dir: '~/projects/example-api' }) }),
        ),
      ),
    )
    platform.cloneRepository.mockResolvedValue(
      cloneTarget({ repo: 'acme-org/example-api', cloned: true, dir: '~/projects/example-api' }),
    )
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const units = [bump('lodash', ['high'])]
    const { dialog, onClose } = open(units, 'all', { cloned: false })

    await scopeButton(dialog, 'Everything')

    expect(within(dialog).getByText('Not cloned: Open clones it into ~/projects first.')).toBeInTheDocument()
    expect(section(dialog, 'Preview')).toHaveTextContent('Planned once cloned · one pull request for 1 alert')

    await userEvent.click(await openButton(dialog, 'Clone and open in Claude · 1 fix'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.cloneRepository).toHaveBeenCalledExactlyOnceWith('acme-org/example-api')
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ repo: 'acme-org/example-api', dir: '~/projects/example-api' }),
    )
  })

  it('launches every alert of the fixes ticked in one session, on the batch prompt, and closes', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const lodash = bump('lodash', ['high', 'high'], {
      clones: [fixClone('GHSA-clone-0001-0001')],
    })
    const units = [lodash, rule('go/sql-injection', ['medium'])]
    const { dialog, onClose } = open(units)

    await userEvent.click(await openButton(dialog, 'Open in Claude · 2 fixes'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        repo: 'acme-org/example-api',
        dir: '~/projects/example-api',
        promptId: 50,
        alert: '',
        profile: '',
        alongside: '',
        alerts: [
          ...lodash.alerts.map((a) => a.key),
          'dependabot:acme-org/example-api@GHSA-clone-0001-0001',
          ...(units[1]?.alerts.map((a) => a.key) ?? []),
        ],
      }),
    )
  })

  it('offers the batch prompts alone, those for every kind ticked first', async () => {
    const { dialog } = open(mixed())

    await scopeButton(dialog, 'Everything')
    await userEvent.click(section(dialog, 'Launch'))

    const select = await within(dialog).findByRole('combobox', { name: 'Prompt' })
    expect(
      within(select)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Fix repo alerts', 'Bump them all'])

    // A prompt for Dependabot alone doesn't cover the code scanning fix ticked, so the launch
    // waits until it is unticked.
    await userEvent.selectOptions(select, 'Bump them all')

    expect(
      await within(dialog).findByText(
        '“Bump them all” doesn’t fix code scanning alerts: untick them, or choose another prompt.',
      ),
    ).toBeInTheDocument()
    expect(await openButton(dialog, 'Open in Claude · 5 fixes')).toBeDisabled()
  })

  it('says when the library holds no batch prompt', async () => {
    const { dialog } = open(mixed(), 'all', { prompts: [fixOne] })

    await scopeButton(dialog, 'Everything')

    expect(
      await within(dialog).findByText(
        'No prompt in your library fixes many alerts at once: restore the Fix repository alerts starter on the Prompts page.',
      ),
    ).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: /^Open/ })).toBeDisabled()
  })

  it('previews the prompt filled in with the alerts of the fixes ticked', async () => {
    const units = [bump('lodash', ['high'])]
    const { dialog } = open(units)

    await scopeButton(dialog, 'Everything')
    await userEvent.click(section(dialog, 'Preview'))

    expect(await within(dialog).findByText(/Bump lodash/)).toBeInTheDocument()
    expect(platform.previewRepoLaunch).toHaveBeenLastCalledWith(
      expect.objectContaining({
        repo: 'acme-org/example-api',
        promptId: 50,
        alerts: units[0]?.alerts.map((a) => a.key),
      }),
    )
  })

  it('shows a hold on its line, and starts beside the session once confirmed', async () => {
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
          repo: 'acme-org/example-api',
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
      .mockResolvedValueOnce(launchResult({ notice: '' }))
    const { dialog, onClose } = open([bump('lodash', ['high'])])

    await userEvent.click(await openButton(dialog, 'Open in Claude · 1 fix'))

    expect(await within(dialog).findByText('Held: a session is already running where it would start.')).toBeVisible()

    // Showing the running session's terminal says why it couldn't; asking again and
    // cancelling starts nothing.
    platform.focusSession.mockRejectedValue(new Error('That session’s terminal is gone.'))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Start beside it…' }))
    await userEvent.click(await screen.findByRole('button', { name: /Show in terminal/ }))
    expect(await within(dialog).findByText(/That session’s terminal is gone\./)).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Start beside it…' }))
    const cancels = await screen.findAllByRole('button', { name: 'Cancel' })
    await userEvent.click(cancels.at(-1) as HTMLElement)
    expect(screen.queryByRole('button', { name: /Start another/ })).toBeNull()
    expect(platform.launchRepo).toHaveBeenCalledOnce()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Start beside it…' }))
    await userEvent.click(await screen.findByRole('button', { name: /Start another/ }))

    await waitFor(() => {
      expect(platform.launchRepo).toHaveBeenLastCalledWith(expect.objectContaining({ alongside: 'running:s1' }))
    })
    expect(onClose).not.toHaveBeenCalled()
    expect(within(dialog).getByRole('button', { name: 'Done' })).toBeInTheDocument()
  })

  it('launches nothing on sample alerts', async () => {
    const { dialog } = open([bump('lodash', ['high'])], 'all', { samples: true })

    await scopeButton(dialog, 'Everything')

    expect(
      within(dialog).getByText(
        'Sample alerts, on sample repositories: this shows what a fix offers, and launches nothing.',
      ),
    ).toBeInTheDocument()
    expect(await openButton(dialog, 'Open in Claude · 1 fix')).toBeDisabled()
  })

  it('opens on the fixes its card showed under the filter, in Custom’s place, and sends those alone', async () => {
    platform.launchRepo.mockResolvedValue(launchResult({ notice: '' }))
    const units = mixed()
    const shown = units.filter((u) => u.kind === 'code-scanning').map((u) => u.key)
    const { dialog, onClose } = open(units, 'all', { preset: { label: 'In view', keys: shown } })

    expect(await scopeButton(dialog, 'In view')).toHaveAccessibleName('In view: 1 fix')
    expect(within(dialog).getByRole('button', { name: 'In view: 1 fix' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).queryByRole('button', { name: /^Custom/ })).toBeNull()
    expect(await openButton(dialog, 'Open in Claude · 1 fix')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Everything: 5 fixes' }))
    expect(await openButton(dialog, 'Open in Claude · 5 fixes')).toBeEnabled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'In view: 1 fix' }))
    await userEvent.click(await openButton(dialog, 'Open in Claude · 1 fix'))

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledOnce()
    })
    expect(platform.launchRepo).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ alerts: units.find((u) => u.kind === 'code-scanning')?.alerts.map((a) => a.key) }),
    )
  })

  it('opens the next pass with its fixes ticked, as the plan reads them', async () => {
    const units = many(14)
    const next = units.slice(10, 14).map((u) => u.key)
    const { dialog } = open(units, 'next', {
      preset: { label: 'Next pass', keys: [] },
      plan: {
        next: {
          owner: 'acme-org',
          name: 'example-api',
          repoKey: 'acme-org/example-api',
          after: 'sec-example-api-20261201',
          pull: 215,
          units: next,
          left: 4,
        },
      },
    })

    expect(await scopeButton(dialog, 'Next pass')).toHaveAccessibleName('Next pass: 4 fixes')
    expect(within(dialog).getByRole('button', { name: 'Next pass: 4 fixes' })).toHaveAttribute('aria-pressed', 'true')
    expect(await openButton(dialog, 'Open in Claude · 4 fixes')).toBeEnabled()

    await userEvent.click(section(dialog, 'Fixes'))

    expect(within(dialog).getByRole('checkbox', { name: 'pkg-11 in web/package.json' })).toBeChecked()
    expect(within(dialog).getByRole('checkbox', { name: 'pkg-10 in web/package.json' })).not.toBeChecked()
  })

  it('never launches the same ticks twice: a start with something to say unticks them and reads the plan again', async () => {
    platform.launchRepo.mockResolvedValue(
      launchResult({ notice: 'Left out of this session, as something already handles them: qs.' }),
    )
    const units = [bump('lodash', ['high']), bump('minimist', ['medium'])]
    const { dialog, onClose } = open(units)

    await userEvent.click(await openButton(dialog, 'Open in Claude · 2 fixes'))

    expect(await within(dialog).findByText(/Left out of this session/)).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
    await waitFor(() => {
      expect(platform.repoFixPlan).toHaveBeenCalledTimes(2)
    })
    expect(sizeOf(dialog)).toContain('0 of 50')
    expect(await openButton(dialog, 'Open in Claude · 0 fixes')).toBeDisabled()
    expect(platform.launchRepo).toHaveBeenCalledOnce()
  })

  it('says why in the Preview line when Go can’t plan the launch, never that it plans on', async () => {
    const { dialog } = open([bump('lodash', ['high'])])

    // The plan is asked for once the launch resolves, after open set its default answer.
    platform.previewRepoLaunch.mockRejectedValue(new Error('A batch of fixes always runs in a worktree of its own.'))

    await waitFor(() => {
      expect(section(dialog, 'Preview')).toHaveTextContent(
        'Can’t plan it · A batch of fixes always runs in a worktree of its own.',
      )
    })
  })

  it('says why in the Launch line when the repository can’t launch', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) =>
          repoTarget(repo, {
            resolution: null,
            problem: 'acme-org/example-api is archived, so nothing launches on it.',
          }),
        ),
      ),
    )
    const { dialog } = open([bump('lodash', ['high'])])

    await waitFor(() => {
      expect(section(dialog, 'Launch')).toHaveTextContent(
        'Can’t launch · acme-org/example-api is archived, so nothing launches on it.',
      )
    })
    expect(section(dialog, 'Preview')).toHaveTextContent(
      'Can’t plan it · acme-org/example-api is archived, so nothing launches on it.',
    )
  })

  it('says why it couldn’t read the fixes, the library, or the launch, and a launch Go refused', async () => {
    platform.repoFixPlan.mockRejectedValue(new Error('The Security tab can’t be read.'))
    renderAt(
      <RepoFixDialog
        owner="acme-org"
        name="example-api"
        cloned
        scope="all"
        agents={agents()}
        cloneWhere="~/projects"
        onClose={vi.fn()}
        onReport={vi.fn()}
      />,
    )

    expect(
      await screen.findByText(/Couldn’t read acme-org\/example-api’s fixes: The Security tab can’t be read\./),
    ).toBeInTheDocument()
  })

  it('says why the library or the launch settings couldn’t be read, in the Launch line', async () => {
    const { dialog } = open([bump('lodash', ['high'])])

    await userEvent.click(await within(dialog).findByRole('button', { name: /^Launch/ }))
    const prompt = await within(dialog).findByRole('combobox', { name: 'Prompt' })
    // The launch settings of the next prompt chosen can't be read.
    platform.resolveRepoLaunches.mockRejectedValue(new Error('The clone root can’t be read.'))
    await userEvent.selectOptions(prompt, 'Bump them all')

    await waitFor(() => {
      expect(section(dialog, 'Launch')).toHaveTextContent('Can’t launch · The clone root can’t be read.')
    })
  })

  it('says a library it couldn’t load in the Launch line and its section', async () => {
    platform.repoFixPlan.mockResolvedValue(fixPlan([bump('lodash', ['high'])]))
    platform.listPrompts.mockRejectedValue(new Error('The prompt library can’t be read.'))
    renderAt(
      <RepoFixDialog
        owner="acme-org"
        name="example-api"
        cloned
        scope="all"
        agents={agents()}
        cloneWhere="~/projects"
        onClose={vi.fn()}
        onReport={vi.fn()}
      />,
    )
    const dialog = screen.getByRole('dialog')

    await waitFor(() => {
      expect(section(dialog, 'Launch')).toHaveTextContent('Can’t launch · The prompt library can’t be read.')
    })
    await userEvent.click(section(dialog, 'Launch'))
    expect(within(dialog).getByText(/Couldn’t load the launch settings/)).toBeInTheDocument()
    // With no way to fix a secret alone, its line offers none.
    expect(within(dialog).queryByRole('button', { name: 'Fix alone…' })).toBeNull()
  })

  it('says a launch Go refused on its line, and lets it be opened again', async () => {
    platform.launchRepo.mockRejectedValue(new Error('A release is using acme-org/example-api right now.'))
    const { dialog, onClose } = open([bump('lodash', ['high'])])

    await userEvent.click(await openButton(dialog, 'Open in Claude · 1 fix'))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'A release is using acme-org/example-api right now.',
    )
    expect(onClose).not.toHaveBeenCalled()
    expect(await openButton(dialog, 'Open in Claude · 1 fix')).toBeEnabled()
  })

  it('words the Launch line for the model, the plan mode, and an agent that keeps its own effort', async () => {
    platform.resolveRepoLaunches.mockImplementation((req) =>
      Promise.resolve(
        req.repos.map((repo) => {
          const target = repoTarget(repo)

          return target.resolution === null
            ? target
            : { ...target, resolution: { ...target.resolution, effortOff: true } }
        }),
      ),
    )
    const { dialog } = open([bump('lodash', ['high'])])

    await userEvent.click(await within(dialog).findByRole('button', { name: /^Launch/ }))
    await userEvent.selectOptions(await within(dialog).findByRole('combobox', { name: 'Model' }), 'Opus')
    await userEvent.click(within(dialog).getByRole('checkbox', { name: /Start in plan mode/ }))

    await waitFor(() => {
      expect(section(dialog, 'Launch')).toHaveTextContent(
        'Claude · Opus · plan first · Fix repo alerts · sec-example-api-20261207',
      )
    })
  })

  describe('its layout', () => {
    // Decision 11: the dialog fits LaunchFrame's bounds and never scrolls as a whole. Its
    // pinned parts keep their height, no column takes flex-1 (which the desktop's WebKit
    // draws empty), and the one open section is the only part that scrolls.
    it('takes no flex-1 in a column, and scrolls the open section alone', async () => {
      const { dialog } = open([...mixed(), secret()])

      await scopeButton(dialog, 'Everything')

      const body = dialog.querySelector<HTMLElement>('[data-fix-body]')

      if (body === null) {
        throw new Error('the dialog draws its body')
      }

      // flexOnes are the body's columns that take flex-1: the body, its parts, and its
      // sections and what each holds open.
      const flexOnes = () =>
        [
          body,
          ...Array.from(body.children),
          ...Array.from(body.querySelectorAll('[data-section], [data-section] > *')),
        ].filter((column) => /\bflex-1\b/.test(column.className))
      // scrollers name the section each part of the body that scrolls is in, and say so of
      // one that can't shrink.
      const scrollers = () =>
        Array.from(body.querySelectorAll('.overflow-y-auto, .overflow-auto, .overflow-scroll')).map(
          (s) =>
            `${s.closest('[data-section]')?.getAttribute('data-section') ?? 'the body'}${/\bmin-h-0\b/.test(s.className) ? '' : ', never shrinking'}`,
        )

      expect(flexOnes()).toEqual([])
      expect(scrollers()).toEqual([])

      for (const title of ['Fixes', 'Launch', 'Preview']) {
        await userEvent.click(section(dialog, title))

        expect(flexOnes()).toEqual([])
        expect(scrollers()).toEqual([title])
      }

      // The pinned parts never shrink: the scope, the size, and the footer always show.
      expect(dialog.querySelector('[data-pinned]')?.className).toMatch(/\bshrink-0\b/)
      expect(body.lastElementChild?.className).toMatch(/\bshrink-0\b/)
    })
  })
})

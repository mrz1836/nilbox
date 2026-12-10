import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import type { ReleaseRequest } from '../../lib/release'
import type { RunRequest } from '../../lib/scriptRuns'
import type { SettingsSection } from '../../lib/settingsIndex'
import { useIntegrations } from '../../lib/useIntegrations'
import { useScriptRuns } from '../../lib/useScriptRuns'
import type {
  DepsSort,
  HookInstallAllResult,
  IntegrationSwitch,
  IntegrationTool,
  ReleaseSort,
  ScriptsPage as StoredScriptsPage,
  TerminalID,
} from '../../platform'
import { deferred } from '../../test/async'
import { fromNow, renderAt } from '../../test/clock'
import {
  goPreCommitTool,
  hookInstallAll,
  hookRepo,
  hooksList,
  hooksRun,
  integrationTool,
  integrationTools,
  manifestsClone,
  manifestsPage,
  releaseCandidate,
  releaseCandidates,
  releaseCheck,
  releaseOffer,
  releaseRun,
  repoScripts,
  scriptClone,
  scriptEntry,
  scriptRun,
  scriptSection,
} from '../../test/fixtures'
import { platform, send } from '../../test/platform'
import ScriptsView, { type ScriptsPage } from './ScriptsView'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

interface TabProps {
  terminal?: TerminalID | null
  request?: ReleaseRequest | null
  runRequest?: RunRequest | null
  scriptsSwitch?: IntegrationSwitch
  lastPage?: StoredScriptsPage
  lastRepo?: string
  onOpenSettings: (section: SettingsSection) => void
  onPage?: (page: ScriptsPage) => void
  onRepo?: (dir: string) => void
  showRuns?: boolean
  releaseSort?: ReleaseSort
  onReleaseSort?: (sort: ReleaseSort) => void
  depsSort?: DepsSort
  onDepsSort?: (sort: DepsSort) => void
  onOpenPrompts?: () => void
}

// Tab is the tab as the window shows it: fed the tools and the runs the window lists.
function Tab({
  terminal = 'iterm2',
  request = null,
  runRequest = null,
  scriptsSwitch = 'auto',
  lastPage = '',
  lastRepo = '',
  onOpenSettings,
  onPage = () => undefined,
  onRepo = () => undefined,
  showRuns = false,
  releaseSort = 'newest',
  onReleaseSort = () => undefined,
  ...deps
}: TabProps) {
  return (
    <ScriptsView
      terminal={terminal}
      runsIn="app"
      where="under ~/projects"
      integrations={useIntegrations()}
      scriptsSwitch={scriptsSwitch}
      runs={useScriptRuns()}
      request={request}
      runRequest={runRequest}
      onOpenSettings={onOpenSettings}
      lastPage={lastPage}
      lastRepo={lastRepo}
      onPage={onPage}
      onRepo={onRepo}
      showRuns={showRuns}
      releaseSort={releaseSort}
      onReleaseSort={onReleaseSort}
      {...deps}
    />
  )
}

function renderView(props: Partial<TabProps> = {}) {
  const onOpenSettings = vi.fn<(section: SettingsSection) => void>()
  const view = renderAt(<Tab onOpenSettings={onOpenSettings} {...props} />)

  return { onOpenSettings, view }
}

// magexOff lists mage-x and go-pre-commit switched off, so the tab has Runs alone.
function magexOff() {
  platform.listIntegrations.mockResolvedValue(
    integrationTools({
      tools: [integrationTool({ switch: 'off', on: false }), goPreCommitTool({ switch: 'off', on: false })],
    }),
  )
}

// hooksOnly lists mage-x switched off and go-pre-commit on, so the tab has Hooks and Runs.
function hooksOnly(change: Partial<IntegrationTool> = {}) {
  platform.listIntegrations.mockResolvedValue(
    integrationTools({ tools: [integrationTool({ switch: 'off', on: false }), goPreCommitTool(change)] }),
  )
}

// rail is the tab's rail.
function rail() {
  return within(screen.getByRole('navigation', { name: 'Scripts' }))
}

// tools lists the tools' lines at the rail's foot, once they show.
async function tools(): Promise<string[]> {
  const list = await rail().findByRole('list', { name: 'Tools' })

  return within(list)
    .getAllByRole('listitem')
    .map((li) => li.textContent)
}

// request asks for acme-org/sdk's sheet, as a merge's toast does.
function request(seq: number): ReleaseRequest {
  return { repo: 'acme-org/sdk', dir: '~/projects/sdk', branch: 'master', seq }
}

describe('ScriptsView', () => {
  it('opens on Release while mage-x is on, with Hooks, Repo scripts, Deps, and Runs after it, and keeps the page used last', async () => {
    renderView()

    const release = await rail().findByRole('button', { name: /^Release/ })

    expect(release).toHaveAttribute('aria-current', 'page')
    expect(await screen.findByRole('heading', { name: 'Release', level: 2 })).toBeInTheDocument()
    expect(
      rail()
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual([
      expect.stringMatching(/^Release/),
      expect.stringMatching(/^Hooks/),
      'Repo scripts',
      expect.stringMatching(/^Deps/),
      'Runs',
      'Manage in Settings',
    ])

    await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
    expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
  })

  it('opens on the page remembered from a past start, and remembers each page the user picks', async () => {
    const onPage = vi.fn<(page: ScriptsPage) => void>()
    renderView({ lastPage: 'hooks', onPage })

    await waitFor(() => {
      expect(rail().getByRole('button', { name: /^Hooks/ })).toHaveAttribute('aria-current', 'page')
    })
    expect(onPage).not.toHaveBeenCalled()

    await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
    expect(onPage).toHaveBeenLastCalledWith('runs')
  })

  it('opens on the first page that’s on when the page remembered is off now', async () => {
    magexOff()
    renderView({ lastPage: 'release' })

    expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
    expect(rail().queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
  })

  it('opens on Runs while mage-x is off, and leaves Release when mage-x goes off', async () => {
    magexOff()
    renderView()

    expect(await screen.findByRole('list', { name: 'Runs' })).toBeInTheDocument()
    expect(rail().getAllByRole('button', { name: /^(Release|Runs)/ })).toHaveLength(1)
    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
    expect(platform.listReleaseCandidates).not.toHaveBeenCalled()

    platform.listIntegrations.mockResolvedValue(integrationTools())
    send('tools:updated')
    await userEvent.click(await rail().findByRole('button', { name: /^Release/ }))
    expect(await screen.findByRole('heading', { name: 'Release', level: 2 })).toBeInTheDocument()

    magexOff()
    send('tools:updated')

    expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
    expect(rail().queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
  })

  it('counts the repositories with unreleased changes beside Release', async () => {
    platform.listReleaseCandidates.mockResolvedValue(
      releaseCandidates({
        repos: [releaseCandidate(), releaseCandidate({ repo: 'acme-org/cli', dir: '~/projects/cli' })],
      }),
    )
    renderView()

    const release = await rail().findByRole('button', { name: 'Release (2 repositories with unreleased changes)' })

    expect(release).toHaveAttribute('title', '2 repositories with unreleased changes')
    expect(platform.listReleaseCandidates).toHaveBeenCalledWith(false)
  })

  it('counts the runs in progress on Runs, the orphaned ones and those in the terminal too', async () => {
    platform.listScriptRuns.mockResolvedValue([
      scriptRun({ id: 4, status: 'running' }),
      scriptRun({ id: 3, status: 'orphaned' }),
      scriptRun({ id: 2, status: 'running', runsIn: 'terminal' }),
      scriptRun({ id: 1 }),
    ])
    renderView()

    const runs = await rail().findByRole('button', { name: 'Runs (3 runs in progress)' })

    expect(runs).toHaveAttribute('title', '3 runs in progress')
    expect(within(runs).getByText('3')).toBeInTheDocument()

    platform.listScriptRuns.mockResolvedValue([scriptRun({ id: 4, status: 'running' }), scriptRun({ id: 1 })])
    send('scriptruns:updated')

    expect(await rail().findByRole('button', { name: 'Runs (1 run in progress)' })).toBeInTheDocument()
  })

  it('lists the runs once for the rail and Runs alike, and once again for each change', async () => {
    magexOff()
    renderView()

    await screen.findByRole('list', { name: 'Runs' })
    expect(platform.listScriptRuns).toHaveBeenCalledExactlyOnceWith({ kinds: [], repo: '', withAgents: false })

    platform.listScriptRuns.mockResolvedValue([scriptRun({ id: 2, status: 'running' }), scriptRun()])
    send('scriptruns:updated')

    expect(await rail().findByRole('button', { name: 'Runs (1 run in progress)' })).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Runs' })).getAllByRole('button')).toHaveLength(2)
    expect(platform.listScriptRuns).toHaveBeenCalledTimes(2)
  })

  it('counts nothing while no run is going', async () => {
    magexOff()
    renderView()

    await screen.findByRole('list', { name: 'Runs' })

    expect(rail().getByRole('button', { name: 'Runs' })).not.toHaveAttribute('title')
  })

  it('lists each tool’s status at its foot', async () => {
    platform.listIntegrations.mockResolvedValue(
      integrationTools({
        tools: [
          integrationTool({ state: 'update', latest: { ...integrationTool().latest, version: '1.30.0' } }),
          goPreCommitTool(),
        ],
      }),
    )
    renderView()

    expect(rail().getByText('Looking for the tools…')).toBeInTheDocument()
    expect(await tools()).toEqual(['magex 1.29.51.30.0 available', 'go-pre-commit 1.12.3'])
  })

  it.each<[string, Partial<IntegrationTool>, string]>([
    ['too old', { state: 'tooOld' }, 'magex 1.29.5 is too old'],
    ['won’t run', { state: 'wontRun' }, 'magex won’t run'],
    ['missing', { state: 'missing', on: false }, 'magex isn’t on this Mac'],
    ['too old, left automatic', { switch: 'auto', on: false, state: 'tooOld' }, 'magex 1.29.5 is too old'],
    ['won’t run, left automatic', { switch: 'auto', on: false, state: 'wontRun' }, 'magex won’t run'],
    ['off', { switch: 'off', on: false }, 'mage-x is off'],
    ['off, and too old', { switch: 'off', on: false, state: 'tooOld' }, 'mage-x is off'],
    ['off, with an update', { switch: 'off', on: false, state: 'update' }, 'mage-x is off'],
  ])('says when a tool is %s', async (_, change, words) => {
    platform.listIntegrations.mockResolvedValue(integrationTools({ tools: [integrationTool(change)] }))
    renderView()

    expect(await tools()).toEqual([words])
  })

  it('says why the tools couldn’t be listed', async () => {
    platform.listIntegrations.mockRejectedValue(new Error('database is locked'))
    renderView()

    expect(await rail().findByRole('alert')).toHaveTextContent('Couldn’t list the tools: database is locked')
    expect(rail().queryByText('Looking for the tools…')).not.toBeInTheDocument()
  })

  it('reads the tools again when they change', async () => {
    renderView()

    expect(await tools()).toHaveLength(2)

    platform.listIntegrations.mockResolvedValue(integrationTools({ tools: [integrationTool()] }))
    send('tools:updated')

    await waitFor(async () => {
      expect(await tools()).toEqual(['magex 1.29.5'])
    })
  })

  it('opens Settings → Integrations from its foot', async () => {
    const { onOpenSettings } = renderView()

    await userEvent.click(rail().getByRole('button', { name: 'Manage in Settings' }))

    expect(onOpenSettings).toHaveBeenCalledExactlyOnceWith('integrations')
    await screen.findByRole('heading', { name: 'Release', level: 2 })
  })

  it('names the terminal runs went to before the settings load', async () => {
    magexOff()
    platform.listScriptRuns.mockResolvedValue([scriptRun({ runsIn: 'terminal' })])
    renderView({ terminal: null })

    expect(await screen.findByText(/In your terminal/)).toBeInTheDocument()
  })

  it('names the runs terminal where runs go while Pane, which hosts launches, is the launch terminal', async () => {
    magexOff()
    platform.listScriptRuns.mockResolvedValue([scriptRun({ runsIn: 'terminal' })])
    platform.runsTerminal.mockResolvedValue('warp')
    renderView({ terminal: 'pane' })

    expect(await screen.findByText(/In Warp/)).toBeInTheDocument()
    expect(screen.queryByText(/In Pane/)).not.toBeInTheDocument()
    expect(platform.runsTerminal).toHaveBeenCalled()
  })

  it('opens a repository’s sheet from its row, and closes it', async () => {
    renderView()

    await userEvent.click(await screen.findByRole('button', { name: 'Release acme-org/sdk…' }))

    const sheet = await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })

    expect(platform.prepareRelease).toHaveBeenCalledWith(
      expect.objectContaining({ repo: 'acme-org/sdk', dir: '~/projects/sdk', branch: '', refresh: true }),
    )
    // The commits since the newest version come from the page's list.
    expect(within(sheet).getByRole('heading', { name: /What’s in it · 4 commits since v1\.4\.2/ })).toBeInTheDocument()

    await userEvent.click(within(sheet).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // Opening it again checks everything again.
    await userEvent.click(screen.getByRole('button', { name: 'Release acme-org/sdk…' }))
    await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })
    await waitFor(() => {
      expect(platform.prepareRelease).toHaveBeenLastCalledWith(expect.objectContaining({ refresh: true }))
    })
  })

  it('opens Release and the sheet a merge asks for, once for each request', async () => {
    magexOff()
    const { view, onOpenSettings } = renderView()

    await screen.findByRole('list', { name: 'Runs' })
    platform.listIntegrations.mockResolvedValue(integrationTools())
    send('tools:updated')
    await rail().findByRole('button', { name: /^Release/ })

    view.rerender(<Tab request={request(1)} onOpenSettings={onOpenSettings} />)

    const sheet = await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })

    expect(platform.prepareRelease).toHaveBeenCalledWith(
      expect.objectContaining({ repo: 'acme-org/sdk', dir: '~/projects/sdk', branch: 'master', refresh: true }),
    )
    expect(rail().getByRole('button', { name: /^Release/ })).toHaveAttribute('aria-current', 'page')

    await userEvent.click(within(sheet).getByRole('button', { name: 'Close the release sheet' }))
    view.rerender(<Tab request={request(1)} onOpenSettings={onOpenSettings} />)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    view.rerender(<Tab request={request(2)} onOpenSettings={onOpenSettings} />)
    expect(await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })).toBeInTheDocument()
  })

  it('keeps the sheet open while Open Settings goes to Settings → Integrations', async () => {
    platform.prepareRelease.mockResolvedValue(
      releaseOffer({
        checks: [releaseCheck({ id: 'tool', state: 'block', text: 'magex isn’t available', fixes: ['openSettings'] })],
      }),
    )
    const { onOpenSettings } = renderView({ request: request(1) })

    const sheet = await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })

    await userEvent.click(await within(sheet).findByRole('button', { name: 'Open Settings' }))

    expect(onOpenSettings).toHaveBeenCalledExactlyOnceWith('integrations')
    expect(screen.getByRole('dialog', { name: 'Release acme-org/sdk' })).toBeInTheDocument()
  })

  it('opens Runs at the run a failed run’s notification asks for, closing a sheet, once for each request', async () => {
    const failed = scriptRun({ id: 7, title: 'Checks · all files', kind: 'checks', status: 'failed' })

    platform.listScriptRuns.mockResolvedValue([failed])
    platform.getScriptRun.mockResolvedValue(failed)
    const { view, onOpenSettings } = renderView({ request: request(1) })

    await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })

    view.rerender(<Tab request={request(1)} runRequest={{ id: 7, seq: 2 }} onOpenSettings={onOpenSettings} />)

    expect(await screen.findByRole('heading', { name: 'Checks · all files', level: 2 })).toBeInTheDocument()
    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('dialog', { name: 'Release acme-org/sdk' })).not.toBeInTheDocument()

    // The same request again opens nothing new; a new one opens the run again.
    await userEvent.click(rail().getByRole('button', { name: /^Release/ }))
    view.rerender(<Tab request={request(1)} runRequest={{ id: 7, seq: 2 }} onOpenSettings={onOpenSettings} />)
    expect(rail().getByRole('button', { name: /^Release/ })).toHaveAttribute('aria-current', 'page')

    view.rerender(<Tab request={request(1)} runRequest={{ id: 7, seq: 3 }} onOpenSettings={onOpenSettings} />)
    expect(await screen.findByRole('heading', { name: 'Checks · all files', level: 2 })).toBeInTheDocument()
    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
  })

  it('lists Release in the order the settings remember, and stores another', async () => {
    const onReleaseSort = vi.fn<(sort: ReleaseSort) => void>()
    renderView({ releaseSort: 'name', onReleaseSort })

    const sorts = within(await screen.findByRole('radiogroup', { name: 'Sort the repositories' }))

    expect(sorts.getByRole('radio', { name: 'A–Z' })).toBeChecked()

    await userEvent.click(sorts.getByRole('radio', { name: 'Commits' }))
    expect(onReleaseSort).toHaveBeenCalledExactlyOnceWith('commits')
  })

  it('opens a recent release’s run in Runs', async () => {
    platform.listScriptRuns.mockResolvedValue([releaseRun()])
    platform.getScriptRun.mockResolvedValue(releaseRun())
    renderView()

    const recent = await screen.findByRole('list', { name: 'Recent releases' })

    await userEvent.click(within(recent).getByRole('button', { name: /v1\.4\.3/ }))

    expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
    expect(await screen.findByRole('heading', { name: 'Release v1.4.3', level: 2 })).toBeInTheDocument()
  })

  it('reads the list again when the shell says a release ended, without forcing GitHub itself', async () => {
    platform.getScriptRun.mockResolvedValue(releaseRun())
    renderView({ request: request(1) })

    const sheet = within(await screen.findByRole('dialog', { name: 'Release acme-org/sdk' }))

    await userEvent.click(await sheet.findByRole('button', { name: 'Release v1.4.3' }))
    expect(await sheet.findByRole('heading', { name: 'acme-org/sdk v1.4.3 is on GitHub' })).toBeInTheDocument()

    platform.listReleaseCandidates.mockResolvedValue(
      releaseCandidates({ repos: [releaseCandidate({ group: 'upToDate', version: 'v1.4.3', ahead: 0 })] }),
    )
    send('releases:updated')

    await waitFor(() => {
      expect(rail().getByRole('button', { name: 'Release' })).not.toHaveAttribute('title')
    })
    expect(platform.listReleaseCandidates).not.toHaveBeenCalledWith(true)
  })

  it('reads the list again when a release ends after its sheet was closed', async () => {
    platform.getScriptRun.mockResolvedValue(releaseRun({ status: 'running', exitCode: null, finishedAt: '' }))
    renderView()

    await userEvent.click(await screen.findByRole('button', { name: 'Release acme-org/sdk…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Release v1.4.3' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    platform.listReleaseCandidates.mockResolvedValue(
      releaseCandidates({ repos: [releaseCandidate({ group: 'upToDate', version: 'v1.4.3', ahead: 0 })] }),
    )
    send('releases:updated')

    expect(await screen.findByText('No repository has unreleased changes.')).toBeInTheDocument()
  })

  it('closes the sheet and opens the run that holds the clone, from Watch', async () => {
    platform.prepareRelease.mockResolvedValue(
      releaseOffer({
        ready: false,
        checks: [
          releaseCheck({
            id: 'busy',
            state: 'block',
            text: 'A pre-commit run is using this clone.',
            fixes: ['watch'],
            runId: 9,
          }),
        ],
      }),
    )
    platform.getScriptRun.mockImplementation((id) => Promise.resolve(scriptRun({ id, title: 'Checks · all files' })))
    renderView({ request: request(1) })

    const sheet = await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })

    await userEvent.click(await within(sheet).findByRole('button', { name: 'Watch the run' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'Checks · all files', level: 2 })).toBeInTheDocument()
    expect(platform.getScriptRun).toHaveBeenCalledWith(9)
  })
  describe('Hooks', () => {
    it('counts the repositories that need attention beside Hooks, with an amber dot', async () => {
      renderView()

      const hooks = await rail().findByRole('button', { name: 'Hooks (4 repositories need attention)' })

      expect(hooks).toHaveAttribute('title', '4 repositories need attention')
      expect(hooks.querySelector('.text-warning')).not.toBeNull()
      expect(platform.listHooks).toHaveBeenCalledWith(false)

      platform.listHooks.mockResolvedValue(hooksList({ repos: [hookRepo()] }))
      send('hooks:updated')

      await waitFor(() => {
        expect(rail().getByRole('button', { name: 'Hooks' })).not.toHaveAttribute('title')
      })
      const dot = rail().getByRole('button', { name: 'Hooks' }).querySelector('.text-warning')

      expect(dot).toBeNull()
    })

    it('counts one repository that needs attention', async () => {
      platform.listHooks.mockResolvedValue(hooksList({ repos: [hooksList().repos[0] ?? hookRepo()] }))
      renderView()

      expect(await rail().findByRole('button', { name: 'Hooks (1 repository needs attention)' })).toBeInTheDocument()
    })

    it('opens on Hooks while mage-x is off, and leaves it when go-pre-commit goes off', async () => {
      hooksOnly()
      renderView()

      expect(await screen.findByRole('heading', { name: 'Hooks', level: 2 })).toBeInTheDocument()
      expect(rail().getByRole('button', { name: /^Hooks/ })).toHaveAttribute('aria-current', 'page')
      expect(rail().queryByRole('button', { name: /^Release/ })).not.toBeInTheDocument()
      expect(platform.listReleaseCandidates).not.toHaveBeenCalled()

      magexOff()
      send('tools:updated')

      expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
      expect(rail().queryByRole('button', { name: /^Hooks/ })).not.toBeInTheDocument()
    })

    it('keeps Install and update all going, and its result, while another page shows', async () => {
      hooksOnly()
      const installing = deferred<HookInstallAllResult>()
      platform.installAllHooks.mockReturnValue(installing.promise)
      renderView()

      await userEvent.click(await screen.findByRole('button', { name: 'Install and update all (2)' }))
      await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
      await userEvent.click(rail().getByRole('button', { name: /^Hooks/ }))

      expect(await screen.findByRole('button', { name: 'Install and update all (2)' })).toBeDisabled()
      expect(screen.getByRole('region', { name: 'Install and update all' })).toBeInTheDocument()

      await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
      act(() => {
        installing.resolve(hookInstallAll())
      })
      await userEvent.click(rail().getByRole('button', { name: /^Hooks/ }))

      const card = within(await screen.findByRole('region', { name: 'Install and update all' }))

      expect(card.getByRole('list', { name: 'Each clone' })).toBeInTheDocument()
      expect(platform.installAllHooks).toHaveBeenCalledOnce()
    })

    it('keeps Hooks once chosen, beside Release', async () => {
      renderView()

      await userEvent.click(await rail().findByRole('button', { name: /^Hooks/ }))

      expect(await screen.findByRole('heading', { name: 'Hooks', level: 2 })).toBeInTheDocument()
      expect(await screen.findByRole('list', { name: 'Needs attention' })).toBeInTheDocument()
    })

    it('says why go-pre-commit can’t be used in place of the list, reading nothing', async () => {
      hooksOnly({
        state: 'tooOld',
        copy: { ...goPreCommitTool().copy, version: { raw: '1.10.0', commit: '', built: '' } },
      })
      const { onOpenSettings } = renderView()

      expect(
        await screen.findByText('go-pre-commit 1.10.0 is older than 1.12.0, which Hooks needs.'),
      ).toBeInTheDocument()
      expect(rail().getByRole('button', { name: 'Hooks' })).toBeInTheDocument()
      expect(platform.listHooks).not.toHaveBeenCalled()

      await userEvent.click(screen.getByRole('button', { name: 'Update go-pre-commit in Settings' }))
      expect(onOpenSettings).toHaveBeenCalledExactlyOnceWith('integrations')
    })

    it('opens the run a row starts in Runs, with its result', async () => {
      hooksOnly()
      platform.getScriptRun.mockResolvedValue(hooksRun())
      renderView()

      await userEvent.click(await screen.findByRole('button', { name: 'Install the hook in acme-org/api' }))

      expect(await screen.findByRole('heading', { name: 'Install the hook', level: 2 })).toBeInTheDocument()
      expect(rail().getByRole('button', { name: /^Runs/ })).toHaveAttribute('aria-current', 'page')
      expect(
        await screen.findByRole('heading', { name: /Installed the pre-commit hook in acme-org\/api\./ }),
      ).toBeInTheDocument()
      expect(platform.getScriptRun).toHaveBeenCalledWith(11)
    })

    it('reads which clones are busy again when a run starts in one', async () => {
      hooksOnly()
      renderView()

      await screen.findByRole('list', { name: 'Needs attention' })
      expect(platform.listHooks).toHaveBeenCalledOnce()

      platform.listScriptRuns.mockResolvedValue([hooksRun({ status: 'running', exitCode: null, finishedAt: '' })])
      send('scriptruns:updated')

      await waitFor(() => {
        expect(platform.listHooks).toHaveBeenCalledTimes(2)
      })
    })
  })

  describe('Repo scripts', () => {
    it('shows only while Scripts is on: with a tool while automatic, or switched on alone', async () => {
      const { view, onOpenSettings } = renderView({ scriptsSwitch: 'off' })

      await rail().findByRole('button', { name: /^Release/ })
      expect(rail().queryByRole('button', { name: 'Repo scripts' })).not.toBeInTheDocument()

      view.rerender(<Tab onOpenSettings={onOpenSettings} scriptsSwitch="auto" />)
      expect(rail().getByRole('button', { name: 'Repo scripts' })).toBeInTheDocument()

      magexOff()
      send('tools:updated')
      await waitFor(() => {
        expect(rail().queryByRole('button', { name: 'Repo scripts' })).not.toBeInTheDocument()
      })

      view.rerender(<Tab onOpenSettings={onOpenSettings} scriptsSwitch="on" />)
      expect(rail().getByRole('button', { name: 'Repo scripts' })).toHaveAttribute('aria-current', 'page')
      expect(await screen.findByRole('combobox', { name: 'Repository' })).toHaveValue('~/projects/sdk')
      expect(screen.getByRole('heading', { name: 'Repo scripts', level: 2 })).toBeInTheDocument()

      view.rerender(<Tab onOpenSettings={onOpenSettings} scriptsSwitch="off" />)
      expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
    })

    it('shows the run a script starts beside the page, and keeps the clone and the run when it shows again', async () => {
      renderView({ showRuns: true })

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Repository' }), 'web')
      await userEvent.type(await screen.findByRole('textbox', { name: 'Arguments' }), 'verbose')
      await userEvent.click(screen.getByRole('button', { name: 'Run magex lint' }))

      expect(platform.runScript).toHaveBeenCalledWith(
        expect.objectContaining({ dir: '~/projects/web', ref: 'magex:lint', args: ['verbose'] }),
      )
      expect(await screen.findByRole('region', { name: 'magex lint' })).toBeInTheDocument()
      expect(platform.getScriptRun).toHaveBeenCalledWith(31)
      expect(rail().getByRole('button', { name: 'Repo scripts' })).toHaveAttribute('aria-current', 'page')
      expect(screen.getByRole('heading', { name: 'Repo scripts', level: 2 })).toBeInTheDocument()
      expect(screen.getByRole('textbox', { name: 'Arguments' })).toHaveValue('verbose')

      await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
      await userEvent.click(rail().getByRole('button', { name: 'Repo scripts' }))
      expect(await screen.findByRole('combobox', { name: 'Repository' })).toHaveValue('~/projects/web')
      expect(await screen.findByRole('region', { name: 'magex lint' })).toBeInTheDocument()
    })

    it('keeps the clone it started on when the clones are listed in another order', async () => {
      renderView()

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      expect(await screen.findByRole('combobox', { name: 'Repository' })).toHaveValue('~/projects/sdk')

      platform.listScriptRepos.mockResolvedValue([scriptClone({ name: 'web', dir: '~/projects/web' }), scriptClone()])
      await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
      await userEvent.click(rail().getByRole('button', { name: 'Repo scripts' }))

      await waitFor(() => {
        expect(platform.listScriptRepos).toHaveBeenCalledTimes(2)
      })
      expect(await screen.findByRole('combobox', { name: 'Repository' })).toHaveValue('~/projects/sdk')
    })

    it('opens on the clone remembered from a past start, and remembers each one picked', async () => {
      const onRepo = vi.fn<(dir: string) => void>()
      renderView({ lastPage: 'scripts', lastRepo: '~/projects/web', onRepo })

      const picker = await screen.findByRole('combobox', { name: 'Repository' })
      expect(picker).toHaveValue('~/projects/web')
      expect(onRepo).not.toHaveBeenCalled()

      await userEvent.selectOptions(picker, '~/projects/notes')
      expect(picker).toHaveValue('~/projects/notes')
      expect(onRepo).toHaveBeenLastCalledWith('~/projects/notes')
    })

    it('remembers the first clone when the one remembered is gone', async () => {
      const onRepo = vi.fn<(dir: string) => void>()
      renderView({ lastPage: 'scripts', lastRepo: '~/projects/gone', onRepo })

      expect(await screen.findByRole('combobox', { name: 'Repository' })).toHaveValue('~/projects/sdk')
      await waitFor(() => {
        expect(onRepo).toHaveBeenLastCalledWith('~/projects/sdk')
      })
    })

    it('opens Release from a command Release does, while Release is on', async () => {
      renderView()

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      const row = within(await screen.findByRole('list', { name: 'From t3.json' }))
        .getByText('Version: bump patch')
        .closest('li')

      await userEvent.click(within(row as HTMLElement).getByRole('button', { name: 'Open Release' }))
      expect(await screen.findByRole('heading', { name: 'Release', level: 2 })).toBeInTheDocument()
    })

    it('points to Release without a way there while Release is off', async () => {
      hooksOnly()
      renderView()

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      await screen.findByRole('list', { name: 'From t3.json' })

      expect(screen.getAllByText('Release does this, with checks')).not.toHaveLength(0)
      expect(screen.queryByRole('button', { name: 'Open Release' })).not.toBeInTheDocument()
    })

    it('opens Settings from the page', async () => {
      platform.listScriptRepos.mockResolvedValue([])
      const { onOpenSettings } = renderView()

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      await userEvent.click(await screen.findByRole('button', { name: 'Change the repository locations' }))

      expect(onOpenSettings).toHaveBeenCalledExactlyOnceWith('repositories')
    })
  })

  describe('Deps', () => {
    // upgradeSheet is the open upgrade sheet.
    function upgradeSheet() {
      return screen.findByRole('dialog', { name: /^Upgrade dependencies/ })
    }

    it('counts the clones with stale dependencies beside Deps, reading the clones once', async () => {
      renderView()

      const deps = await rail().findByRole('button', { name: 'Deps (1 clone with stale dependencies)' })

      expect(deps).toHaveAttribute('title', '1 clone with stale dependencies')
      expect(platform.listManifests).toHaveBeenCalledExactlyOnceWith(false)

      await userEvent.click(deps)

      expect(await screen.findByRole('heading', { name: 'Deps', level: 2 })).toBeInTheDocument()
      expect(deps).toHaveAttribute('aria-current', 'page')
      expect(await screen.findByRole('list', { name: 'Stale' })).toBeInTheDocument()
      expect(platform.listManifests).toHaveBeenCalledOnce()
    })

    it('counts nothing beside Deps while no clone is stale', async () => {
      platform.listManifests.mockResolvedValue(
        manifestsPage({
          clones: [
            manifestsClone({
              oldest: fromNow(-2 * 24 * 3_600_000).toISOString(),
              ageFrom: fromNow(-2 * 24 * 3_600_000).toISOString(),
            }),
          ],
        }),
      )
      renderView({ lastPage: 'deps' })

      expect(await screen.findByRole('heading', { name: /^Fresh · 1/ })).toBeInTheDocument()
      expect(rail().getByRole('button', { name: 'Deps' })).not.toHaveAttribute('title')
    })

    it('shows only while Scripts is on, reading nothing while it’s off', async () => {
      const { view, onOpenSettings } = renderView({ scriptsSwitch: 'off', lastPage: 'deps' })

      expect(await screen.findByRole('heading', { name: 'Release', level: 2 })).toBeInTheDocument()
      expect(rail().queryByRole('button', { name: /^Deps/ })).not.toBeInTheDocument()
      expect(platform.listManifests).not.toHaveBeenCalled()

      view.rerender(<Tab onOpenSettings={onOpenSettings} scriptsSwitch="on" lastPage="deps" />)

      expect(await screen.findByRole('heading', { name: 'Deps', level: 2 })).toBeInTheDocument()
      expect(rail().getByRole('button', { name: /^Deps/ })).toHaveAttribute('aria-current', 'page')
      expect(platform.listManifests).toHaveBeenCalledWith(false)

      magexOff()
      view.rerender(<Tab onOpenSettings={onOpenSettings} scriptsSwitch="auto" lastPage="deps" />)
      send('tools:updated')

      expect(await screen.findByRole('heading', { name: 'Runs', level: 2 })).toBeInTheDocument()
      expect(rail().queryByRole('button', { name: /^Deps/ })).not.toBeInTheDocument()
    })

    it('opens on Deps when a past start remembered it, and remembers it when picked', async () => {
      const onPage = vi.fn<(page: ScriptsPage) => void>()
      const { view, onOpenSettings } = renderView({ lastPage: 'deps', onPage })

      expect(await screen.findByRole('heading', { name: 'Deps', level: 2 })).toBeInTheDocument()
      expect(onPage).not.toHaveBeenCalled()

      await userEvent.click(rail().getByRole('button', { name: /^Runs/ }))
      await userEvent.click(rail().getByRole('button', { name: /^Deps/ }))

      expect(onPage.mock.calls).toEqual([['runs'], ['deps']])
      view.rerender(<Tab onOpenSettings={onOpenSettings} lastPage="runs" onPage={onPage} />)
      expect(rail().getByRole('button', { name: /^Deps/ })).toHaveAttribute('aria-current', 'page')
    })

    it('lists Deps in the order the settings remember, and stores another', async () => {
      const onDepsSort = vi.fn<(sort: DepsSort) => void>()
      renderView({ lastPage: 'deps', depsSort: 'modules', onDepsSort })

      const sorts = within(await screen.findByRole('radiogroup', { name: 'Sort the clones' }))

      expect(sorts.getByRole('radio', { name: 'Modules' })).toBeChecked()

      await userEvent.click(sorts.getByRole('radio', { name: 'A–Z' }))
      expect(onDepsSort).toHaveBeenCalledExactlyOnceWith('name')
    })

    it('keeps each Deps group open or folded, and the order, with nowhere to store them', async () => {
      renderView({ lastPage: 'deps' })

      const sorts = within(await screen.findByRole('radiogroup', { name: 'Sort the clones' }))

      expect(sorts.getByRole('radio', { name: 'Oldest' })).toBeChecked()
      await userEvent.click(sorts.getByRole('radio', { name: 'A–Z' }))
      expect(sorts.getByRole('radio', { name: 'A–Z' })).toBeChecked()

      await userEvent.click(screen.getByRole('button', { name: /^Stale/ }))
      expect(screen.queryByRole('list', { name: 'Stale' })).not.toBeInTheDocument()
    })

    it('opens a clone’s upgrade sheet from its row, afresh each time, and closes it', async () => {
      renderView({ lastPage: 'deps' })

      await userEvent.click(await screen.findByRole('button', { name: 'Upgrade acme-org/api-server’s dependencies…' }))
      expect(await upgradeSheet()).toBeInTheDocument()

      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

      await userEvent.click(screen.getByRole('button', { name: 'Unfold acme-org/api-server' }))
      await userEvent.click(screen.getByRole('button', { name: 'Upgrade dependencies…' }))
      expect(await upgradeSheet()).toBeInTheDocument()
    })

    it('closes the upgrade sheet for the run a notification asks for, or the release a merge does', async () => {
      const failed = scriptRun({ id: 7, title: 'Checks · all files', kind: 'checks', status: 'failed' })

      platform.listScriptRuns.mockResolvedValue([failed])
      platform.getScriptRun.mockResolvedValue(failed)
      const { view, onOpenSettings } = renderView({ lastPage: 'deps' })

      await userEvent.click(await screen.findByRole('button', { name: 'Upgrade acme-org/api-server’s dependencies…' }))
      await upgradeSheet()

      view.rerender(<Tab lastPage="deps" runRequest={{ id: 7, seq: 1 }} onOpenSettings={onOpenSettings} />)

      expect(await screen.findByRole('heading', { name: 'Checks · all files', level: 2 })).toBeInTheDocument()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

      await userEvent.click(rail().getByRole('button', { name: /^Deps/ }))
      await userEvent.click(await screen.findByRole('button', { name: 'Upgrade acme-org/api-server’s dependencies…' }))
      await upgradeSheet()

      view.rerender(
        <Tab lastPage="deps" runRequest={{ id: 7, seq: 1 }} request={request(2)} onOpenSettings={onOpenSettings} />,
      )

      expect(await screen.findByRole('dialog', { name: 'Release acme-org/sdk' })).toBeInTheDocument()
      expect(screen.queryByRole('dialog', { name: /^Upgrade dependencies/ })).not.toBeInTheDocument()
    })

    it('opens Deps from a command that upgrades the dependencies, while Deps is on', async () => {
      platform.listRepoScripts.mockImplementation((dir) =>
        Promise.resolve(
          repoScripts({
            dir,
            sections: [
              scriptSection({
                entries: [
                  scriptEntry({
                    ref: 't3:Deps: update',
                    name: 'Deps: update',
                    command: 'magex deps:update',
                    deps: true,
                    sha256: 'c0ffee03',
                  }),
                ],
              }),
            ],
          }),
        ),
      )
      renderView()

      await userEvent.click(await rail().findByRole('button', { name: 'Repo scripts' }))
      const row = within(await screen.findByRole('list', { name: 'From t3.json' }))
        .getByText('Deps: update')
        .closest('li')

      await userEvent.click(within(row as HTMLElement).getByRole('button', { name: 'Open Deps' }))

      expect(await screen.findByRole('heading', { name: 'Deps', level: 2 })).toBeInTheDocument()
      expect(rail().getByRole('button', { name: /^Deps/ })).toHaveAttribute('aria-current', 'page')
    })
  })
})

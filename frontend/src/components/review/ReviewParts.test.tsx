import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { emptyDraft } from '../../lib/reviewDrafts'
import { renderAt } from '../../test/clock'
import {
  agentSession,
  agents,
  closeOffer,
  details,
  fileCheck,
  item,
  itemResolution,
  mergeOffer,
  offer,
  profile,
  prompts,
  replyList,
  rerequestOffer,
  review,
  updateBranchOffer,
} from '../../test/fixtures'
import { platform } from '../../test/platform'
import { ActionButton, menuOnly } from './ActionButton'
import { AgentVerdict } from './AgentVerdict'
import { BehindBase } from './BehindBase'
import { DiffView } from './DiffView'
import { LineComment } from './LineComment'
import { MergeConfirmDialog, merges, mergeVerb } from './MergeConfirmDialog'
import {
  commentFirst,
  fallbackOf,
  heldBack,
  needsText,
  ReviewComposer,
  replyActionOf,
  sendsText,
  sentText,
} from './ReviewComposer'
import { ReviewHeader } from './ReviewHeader'
import { areasText, checksSummary, Readiness, ReviewSummary } from './ReviewSummary'

vi.mock('../../platform', () => import('../../test/platform').then((fake) => fake.platform))

describe('ReviewSummary', () => {
  it('says what a dependency update bumps, and how far', () => {
    const bump = {
      name: 'golang.org/x/net',
      from: '0.30.0',
      to: '1.0.0',
      group: '',
      dir: '',
      count: 1,
      level: 'major' as const,
      security: true,
    }
    const { rerender } = renderAt(<ReviewSummary review={review({ bump })} item={undefined} />)

    expect(screen.getByText('golang.org/x/net 0.30.0 → 1.0.0 · major · security')).toHaveClass('text-warning')

    rerender(
      <ReviewSummary
        review={review({ bump: { ...bump, from: '', to: 'v9', level: '', security: false } })}
        item={undefined}
      />,
    )
    expect(screen.getByText('golang.org/x/net v9')).toBeInTheDocument()

    rerender(
      <ReviewSummary
        review={review({ bump: { ...bump, name: '', group: 'go-deps', count: 3, level: '', security: false } })}
        item={undefined}
      />,
    )
    expect(screen.getByText('go-deps group · 3 updates')).toBeInTheDocument()

    rerender(
      <ReviewSummary
        review={review({ bump: { ...bump, name: '', group: '', count: 0, level: '', security: false } })}
        item={undefined}
      />,
    )
    expect(screen.getByText('dependencies')).toBeInTheDocument()
  })

  it('lists the checks, the failing first, and the reviews', async () => {
    renderAt(
      <ReviewSummary
        review={review({
          checks: [
            { name: 'lint', workflow: '', state: 'SUCCESS', outcome: 'passed', url: '', required: false },
            {
              name: 'e2e',
              workflow: '',
              state: 'FAILURE',
              outcome: 'failed',
              url: 'https://example.test/run/1',
              required: true,
            },
            { name: 'build', workflow: '', state: 'IN_PROGRESS', outcome: 'pending', url: '', required: false },
            { name: 'docs', workflow: '', state: 'SKIPPED', outcome: 'skipped', url: '', required: false },
            { name: 'other', workflow: '', state: '?', outcome: 'odd', url: '', required: false },
          ],
          reviews: [
            {
              author: 'a',
              state: 'CHANGES_REQUESTED',
              url: '',
              requested: false,
              team: false,
              mine: false,
              bot: false,
              submittedAt: '',
              outdated: false,
            },
            {
              author: 'b',
              state: 'DISMISSED',
              url: '',
              requested: false,
              team: false,
              mine: false,
              bot: false,
              submittedAt: '',
              outdated: false,
            },
            {
              author: 'c',
              state: 'COMMENTED',
              url: '',
              requested: false,
              team: false,
              mine: false,
              bot: false,
              submittedAt: '',
              outdated: false,
            },
          ],
          change: { kind: 'code', label: 'Code', areas: [] },
        })}
        item={item({ files: fileCheck() })}
      />,
    )

    expect(screen.getByText('5 checks · 1 failing · 1 running').closest('details')).toHaveAttribute('open')
    expect(
      within(screen.getByRole('list', { name: 'Checks' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['e2erequired', 'build', 'lint'])

    // The checks skipped, and any GitHub reports otherwise, fold away below the ones that ran.
    const skipped = screen.getByText('2 skipped').closest('details')
    expect(skipped).not.toHaveAttribute('open')
    expect(skipped).toHaveTextContent('docs')
    expect(skipped).toHaveTextContent('other')
    await userEvent.click(screen.getByRole('button', { name: 'e2e' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://example.test/run/1')
    expect(screen.queryByText('replaced')).not.toBeInTheDocument()
    expect(screen.getByText('requested changes')).toBeInTheDocument()
    expect(screen.getByText('dismissed')).toBeInTheDocument()
    expect(screen.getByText('commented')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Agent config/ })).toBeInTheDocument()
  })

  it('folds a run a newer run replaced among the skipped, saying so', () => {
    // GitHub canceled the first run when a newer one started, and the newer one passed:
    // the canceled run counts as skipped, not failing.
    renderAt(
      <ReviewSummary
        review={review({
          checks: [
            {
              name: 'manage',
              workflow: 'PR Management',
              state: 'CANCELLED',
              outcome: 'skipped',
              url: '',
              required: false,
            },
            {
              name: 'manage',
              workflow: 'PR Management',
              state: 'SUCCESS',
              outcome: 'passed',
              url: '',
              required: false,
            },
            { name: 'lint', workflow: 'CI', state: 'CANCELLED', outcome: 'failed', url: '', required: false },
          ],
        })}
        item={undefined}
      />,
    )

    expect(screen.getByText('3 checks · 1 failing')).toBeInTheDocument()

    const skipped = screen.getByText('1 skipped').closest('details')
    expect(skipped).toHaveTextContent('managereplaced')
    expect(screen.getByText('replaced')).toHaveAttribute(
      'title',
      'GitHub canceled this run when a newer run replaced it',
    )
    expect(
      within(screen.getByRole('list', { name: 'Checks' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
      'a canceled run no newer run replaced still fails, untagged',
    ).toEqual(['lint', 'manage'])
  })

  it('folds a replaced run’s failure the newer run has a check of the same name for, saying so', () => {
    // The canceled run's last job, which reports the others' results, failed on their being
    // canceled; the newer run's job of the same name passed and counts in its place.
    renderAt(
      <ReviewSummary
        review={review({
          checks: [
            { name: 'All tests passed', workflow: 'CI', state: 'FAILURE', outcome: 'skipped', url: '', required: true },
            { name: 'All tests passed', workflow: 'CI', state: 'SUCCESS', outcome: 'passed', url: '', required: true },
            { name: 'docs', workflow: '', state: 'SKIPPED', outcome: 'skipped', url: '', required: false },
          ],
        })}
        item={undefined}
      />,
    )

    expect(screen.getByText('3 checks')).toBeInTheDocument()

    expect(
      within(screen.getByRole('list', { name: 'Checks skipped' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
      'a check GitHub itself skipped isn’t tagged',
    ).toEqual(['All tests passedrequiredreplaced', 'docs'])
    expect(screen.getByText('replaced')).toHaveAttribute(
      'title',
      'A newer run of its workflow replaced this run and counts in its place',
    )
  })

  it('folds a canceled run’s failure among the skipped while the newer run goes', () => {
    // GitHub canceled the first run when a newer one started; its last job, which reports the
    // others' results, failed on their being canceled. The newer run hasn't reached its own
    // report yet, so the checks are running, not failing.
    renderAt(
      <ReviewSummary
        review={review({
          checks: [
            { name: 'All tests passed', workflow: 'CI', state: 'FAILURE', outcome: 'skipped', url: '', required: true },
            { name: 'CI / test', workflow: 'CI', state: '', outcome: 'pending', url: '', required: false },
          ],
        })}
        item={undefined}
      />,
    )

    expect(screen.getByText('2 checks · 1 running')).toBeInTheDocument()
    expect(screen.queryByText(/failing/)).not.toBeInTheDocument()
    expect(
      within(screen.getByRole('list', { name: 'Checks skipped' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['All tests passedrequiredreplaced'])
  })

  it('names the workflow runs GitHub counts as not passing that ran no check', () => {
    const { rerender } = renderAt(
      <ReviewSummary
        review={review({
          unrun: [
            {
              name: 'PR Management',
              approval: true,
              onGitHub: false,
              ignored: false,
              runId: 106,
              url: 'https://example.test/runs/106',
            },
            {
              name: 'Auto-merge Trigger',
              approval: true,
              onGitHub: false,
              ignored: false,
              runId: 107,
              url: 'https://example.test/runs/107',
            },
            {
              name: 'Auto-merge Trigger',
              approval: true,
              onGitHub: false,
              ignored: false,
              runId: 108,
              url: 'https://example.test/runs/108',
            },
            { name: 'Auto-merge Trigger', approval: false, onGitHub: false, ignored: false, runId: 0, url: '' },
            {
              name: 'Review Trigger',
              approval: true,
              onGitHub: true,
              ignored: false,
              runId: 109,
              url: 'https://example.test/runs/109',
            },
          ],
        })}
        item={undefined}
      />,
    )

    const runs = screen.getByRole('list', { name: 'Workflow runs with no check' })
    expect(
      within(runs)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual([
      '3 workflow runs awaiting approval: PR Management, Auto-merge Trigger',
      '1 workflow run waiting for approval on GitHub: Review Trigger',
      '1 workflow run that didn’t start: Auto-merge Trigger',
    ])

    rerender(
      <ReviewSummary
        review={review({
          checks: [],
          unrun: [{ name: '', approval: false, onGitHub: false, ignored: false, runId: 0, url: '' }],
        })}
        item={undefined}
      />,
    )
    expect(screen.getByText('No checks on this commit.')).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Workflow runs with no check' })).toHaveTextContent(
      '1 workflow run that didn’t start: an app',
    )

    rerender(<ReviewSummary review={review()} item={undefined} />)
    expect(screen.queryByRole('list', { name: 'Workflow runs with no check' })).not.toBeInTheDocument()
  })

  it('says that nothing tested a security advisory’s private fork, where GitHub runs no checks', () => {
    renderAt(
      <ReviewSummary
        review={review({
          checks: [],
          counts: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, at: '', newer: false },
          advisory: {
            ghsa: 'GHSA-2c3f-4g5h-6j7m',
            repo: 'acme-org/example-repo',
            url: 'https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m',
          },
        })}
        item={undefined}
      />,
    )

    expect(screen.queryByText('No checks on this commit.')).not.toBeInTheDocument()
    expect(screen.getByText(/^GitHub runs no checks on a security advisory’s private fork/)).toHaveTextContent(
      'so nothing has tested this commit. Run the repository’s own checks before you approve it.',
    )
  })

  it('links each held run’s name to its run on GitHub, where it can be approved by hand', async () => {
    renderAt(
      <ReviewSummary
        review={review({
          unrun: [
            {
              name: 'PR Management',
              approval: true,
              onGitHub: false,
              ignored: false,
              runId: 106,
              url: 'https://example.test/runs/106',
            },
            { name: 'Auto-merge Trigger', approval: true, onGitHub: false, ignored: false, runId: 0, url: '' },
            {
              name: 'Auto-merge Trigger',
              approval: true,
              onGitHub: false,
              ignored: false,
              runId: 108,
              url: 'https://example.test/runs/108',
            },
            { name: 'Example CI', approval: false, onGitHub: false, ignored: false, runId: 0, url: '' },
          ],
        })}
        item={undefined}
      />,
    )

    const runs = screen.getByRole('list', { name: 'Workflow runs with no check' })
    expect(
      within(runs)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['PR Management', 'Auto-merge Trigger'])
    expect(within(runs).queryByRole('button', { name: 'Example CI' })).not.toBeInTheDocument()

    await userEvent.click(within(runs).getByRole('button', { name: 'Auto-merge Trigger' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://example.test/runs/108')
  })

  it('says when a commit has no checks', () => {
    renderAt(
      <ReviewSummary
        review={review({ checks: [], readiness: { state: 'closed', sentence: 'No longer open', needs: [] } })}
        item={undefined}
      />,
    )

    expect(screen.getByText('No checks on this commit.')).toBeInTheDocument()
    expect(screen.queryByText('No longer open')).not.toBeInTheDocument()
    expect(checksSummary([])).toEqual({ counts: '0 checks', running: '', total: 0 })
  })

  it('counts the checks as the inbox read them since, and says when the list was read', () => {
    const running = { name: 'test', workflow: 'CI', state: 'IN_PROGRESS', outcome: 'pending', url: '', required: true }
    const newer = review({
      fetchedAt: '2026-06-15T11:00:00Z',
      checks: [running],
      counts: {
        state: 'FAILURE',
        passed: 3,
        failed: 1,
        pending: 0,
        skipped: 0,
        at: '2026-06-15T11:58:00Z',
        newer: true,
      },
      moved: true,
    })
    const summary = (text: string) => screen.getByText(text).tagName
    const { rerender } = renderAt(<ReviewSummary review={newer} item={undefined} mark="old" />)

    expect(summary('4 checks · 1 failing')).toBe('SUMMARY')
    expect(screen.getByText(/^Checks as read/)).toHaveTextContent('Checks as read 1h ago')
    expect(within(screen.getByRole('list', { name: 'Checks' })).getByText('test')).toBeInTheDocument()

    rerender(<ReviewSummary review={newer} item={undefined} mark="reading" />)
    expect(screen.getByText(/^Reading checks…/)).toHaveTextContent('Reading checks… · read 1h ago')
    expect(screen.getByRole('list', { name: 'Checks' }).closest('.opacity-60')).not.toBeNull()

    rerender(<ReviewSummary review={newer} item={undefined} />)
    expect(screen.queryByText(/as read|Reading/)).not.toBeInTheDocument()
    expect(summary('4 checks · 1 failing')).toBe('SUMMARY')

    // The list's own read counts them, as it lists them.
    rerender(<ReviewSummary review={review({ checks: [running] })} item={undefined} mark="old" />)
    expect(summary('1 check · 1 running')).toBe('SUMMARY')
  })

  it('counts the checks of a pull request never read, and says the list is not read yet', () => {
    renderAt(
      <ReviewSummary
        review={review({
          fetchedAt: '',
          checks: [],
          counts: {
            state: 'SUCCESS',
            passed: 2,
            failed: 0,
            pending: 0,
            skipped: 0,
            at: '2026-06-15T11:58:00Z',
            newer: true,
          },
        })}
        item={undefined}
      />,
    )

    expect(screen.getByText(/^2 checks/)).toBeInTheDocument()
    expect(screen.getByText('Not read from GitHub yet.')).toBeInTheDocument()
    expect(screen.queryByText('No checks on this commit.')).not.toBeInTheDocument()
  })

  it('says how many checks GitHub lists past the list', async () => {
    renderAt(<ReviewSummary review={review({ moreChecks: 29 })} item={undefined} />)

    expect(screen.getByText(/^29 more checks on GitHub/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7/checks')
  })

  it('marks each check running, queued or in progress, with a ring, and their count too', () => {
    const check = (name: string, state: string, outcome: string) => ({
      name,
      workflow: '',
      state,
      outcome,
      url: '',
      required: false,
    })
    const ring = (el: Element | null) => el?.querySelector('.motion-safe\\:animate-ping') ?? null
    const { rerender } = renderAt(
      <ReviewSummary
        review={review({
          checks: [
            check('lint', 'SUCCESS', 'passed'),
            check('build', 'IN_PROGRESS', 'pending'),
            check('e2e', 'FAILURE', 'failed'),
            check('deploy', 'QUEUED', 'pending'),
            check('docs', 'SKIPPED', 'skipped'),
          ],
        })}
        item={undefined}
      />,
    )

    // The failing first, then those running, then those passed.
    const [ran] = screen.getAllByRole('list')
    const rows = within(ran as HTMLElement).getAllByRole('listitem')
    expect(rows.map((li) => [li.textContent, ring(li) !== null])).toEqual([
      ['e2e', false],
      ['build', true],
      ['deploy', true],
      ['lint', false],
    ])
    const skipped = screen.getByText('1 skipped').closest('details')
    expect(skipped).toHaveTextContent('docs')
    expect(ring(skipped)).toBeNull()

    // The count, which stays in view with the list folded, has the ring too.
    const summary = screen.getByText('5 checks · 1 failing · 2 running')
    expect(summary.tagName).toBe('SUMMARY')
    expect(ring(summary)).not.toBeNull()

    rerender(
      <ReviewSummary
        review={review({ checks: [check('lint', 'SUCCESS', 'passed'), check('e2e', 'FAILURE', 'failed')] })}
        item={undefined}
      />,
    )
    // With nothing running, nothing moves.
    const finished = screen.getByText('2 checks · 1 failing')
    expect(finished.tagName).toBe('SUMMARY')
    expect(ring(finished.closest('details'))).toBeNull()
  })

  it('says how close it is to merging, in a line of its own', () => {
    renderAt(<Readiness review={review({ readiness: { state: 'closed', sentence: 'No longer open', needs: [] } })} />)

    expect(screen.getByText('No longer open')).toHaveClass('text-muted')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('opens the security advisory a private fork’s pull request merges from', async () => {
    const url = 'https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m'

    renderAt(
      <Readiness review={review({ advisory: { ghsa: 'GHSA-2c3f-4g5h-6j7m', repo: 'acme-org/example-repo', url } })} />,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Open GHSA-2c3f-4g5h-6j7m on GitHub' }))

    expect(platform.openExternal).toHaveBeenCalledWith(url)
  })

  it('names the folders a change touches, and its top level', () => {
    expect(areasText([])).toBe('')
    expect(areasText(['.github'])).toBe('.github/')
    expect(areasText(['wallet', '.'])).toBe('wallet/ and the top level')
    expect(areasText(['cmd', 'internal', '.'])).toBe('cmd/, internal/, and the top level')
  })
})

describe('BehindBase', () => {
  // behind is #7, three commits behind main, which the sheet may bring up to date.
  const behind = () => review({ behind: true, behindBy: 3, offers: [...review().offers, updateBranchOffer()] })

  it('offers to bring the branch up to date, held while the sheet is busy', async () => {
    const onRun = vi.fn()
    const { rerender } = renderAt(<BehindBase review={behind()} busy={false} onRun={onRun} />)

    const strip = screen.getByRole('region', { name: 'Behind its base' })
    expect(strip).toHaveTextContent('3 commits behind main')
    await userEvent.click(within(strip).getByRole('button', { name: 'Update branch' }))
    expect(onRun).toHaveBeenCalledExactlyOnceWith('update_branch')

    rerender(<BehindBase review={behind()} busy onRun={onRun} />)
    expect(within(strip).getByRole('button', { name: 'Update branch' })).toBeDisabled()
  })

  it('says what the sheet started in place of the button, so it never offers it twice', () => {
    renderAt(
      <BehindBase
        review={behind()}
        busy={false}
        notice="Updating the branch of acme-org/example-repo#7"
        onRun={vi.fn()}
      />,
    )

    const strip = screen.getByRole('region', { name: 'Behind its base' })
    expect(strip).toHaveTextContent('3 commits behind main')
    expect(within(strip).getByRole('status')).toHaveTextContent('Updating the branch of acme-org/example-repo#7')
    expect(within(strip).queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows nothing once the branch is up to date, whatever the sheet started', () => {
    const { container } = renderAt(
      <BehindBase review={review()} busy={false} notice="Updating the branch" onRun={vi.fn()} />,
    )

    expect(container).toBeEmptyDOMElement()
  })
})

describe('MergeConfirmDialog', () => {
  it('confirms only the actions that merge', () => {
    for (const a of ['approve_merge', 'approve_auto_merge', 'merge_now', 'auto_merge', 'merge_bypass'] as const) {
      expect(merges(a)).toBe(true)
    }

    for (const a of ['approve', 'comment', 'request_changes', 'update_branch', 'rebase_bot', 'close', ''] as const) {
      expect(merges(a)).toBe(false)
    }
  })

  it('words each kind of merge', () => {
    const cases = [
      { action: 'merge_now' as const, title: 'Merge #7 into main?', label: 'Squash-merge' },
      {
        action: 'approve_auto_merge' as const,
        title: 'Approve, and merge #7 into main once its requirements are met?',
        label: 'Approve & auto-merge',
      },
      {
        action: 'auto_merge' as const,
        title: 'Merge #7 into main automatically once its requirements are met?',
        label: 'Merge when ready',
      },
    ]

    for (const c of cases) {
      const { unmount } = renderAt(
        <MergeConfirmDialog
          review={review({ mergeMethods: ['SQUASH', 'REBASE', ''] })}
          offer={offer({ action: c.action, confirm: true })}
          onConfirm={vi.fn()}
          onCancel={vi.fn()}
        />,
      )

      expect(screen.getByRole('dialog', { name: c.title })).toBeInTheDocument()
      expect(screen.getByRole('button', { name: c.label })).toBeEnabled()
      expect(screen.getByRole('radio', { name: 'Rebase and merge' })).toBeInTheDocument()
      unmount()
    }

    expect(mergeVerb('REBASE')).toBe('rebase-merge')
    expect(mergeVerb('MERGE')).toBe('merge-commit')
    expect(mergeVerb('')).toBe('merge')
  })

  it('confirms with the method chosen', async () => {
    const onConfirm = vi.fn()
    renderAt(
      <MergeConfirmDialog
        review={review()}
        offer={offer({ action: 'merge_now', confirm: true })}
        onConfirm={onConfirm}
        onCancel={vi.fn()}
      />,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Squash-merge' }))
    expect(onConfirm).toHaveBeenCalledWith('SQUASH')
  })

  it('names each rule a merge past them skips, names the method, and holds it until accepted', async () => {
    const onConfirm = vi.fn()
    renderAt(
      <MergeConfirmDialog
        review={review()}
        offer={offer({
          action: 'merge_bypass',
          label: 'Squash-merge past the rules',
          confirm: true,
          warnings: ['It needs an approval from someone else.'],
        })}
        onConfirm={onConfirm}
        onCancel={vi.fn()}
      />,
    )

    const dialog = screen.getByRole('dialog', { name: 'Merge #7 into main past the repository’s rules?' })
    expect(dialog).toHaveTextContent('GitHub would hold this merge back:')
    expect(screen.getByRole('listitem')).toHaveTextContent('It needs an approval from someone else.')
    expect(dialog).toHaveTextContent(
      /Only a routine you allowed does, on your own signed pull request that lacks only an approval; no agent can/,
    )

    expect(screen.getByRole('button', { name: 'Squash-merge past the rules' })).toBeDisabled()
    await userEvent.click(screen.getByRole('radio', { name: 'Create a merge commit' }))

    const confirm = screen.getByRole('button', { name: 'Merge-commit past the rules' })
    expect(confirm).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox', { name: 'I’m merging past the rules' }))
    await userEvent.click(confirm)
    expect(onConfirm).toHaveBeenCalledWith('MERGE')
  })

  it('asks before an approval and a merge past the rules, naming both', async () => {
    const onConfirm = vi.fn()
    renderAt(
      <MergeConfirmDialog
        review={review()}
        offer={offer({
          action: 'approve_merge_bypass',
          label: 'Approve & squash-merge past the rules',
          confirm: true,
          warnings: ["It's behind main, and the rules want it up to date."],
        })}
        onConfirm={onConfirm}
        onCancel={vi.fn()}
      />,
    )

    expect(
      screen.getByRole('dialog', { name: 'Approve, and merge #7 into main past the repository’s rules?' }),
    ).toBeVisible()

    const confirm = screen.getByRole('button', { name: 'Approve & squash-merge past the rules' })
    expect(confirm).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox', { name: 'I’m merging past the rules' }))
    await userEvent.click(confirm)
    expect(onConfirm).toHaveBeenCalledWith('SQUASH')
  })
})

describe('ReviewHeader', () => {
  it('falls back to the card, and opens GitHub', async () => {
    const onClose = vi.fn()
    const { rerender } = renderAt(
      <ReviewHeader
        titleId="t"
        review={null}
        item={item()}
        position=""
        onPrev={null}
        onNext={null}
        onClose={onClose}
        onRefresh={vi.fn()}
        checking={false}
      />,
    )

    expect(screen.getByRole('heading', { name: 'Add the widget cache' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Open on GitHub' }))
    expect(platform.openExternal).toHaveBeenCalledWith('https://github.com/acme-org/example-repo/pull/7')

    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledOnce()

    rerender(
      <ReviewHeader
        titleId="t"
        review={null}
        item={undefined}
        position=""
        onPrev={null}
        onNext={null}
        onClose={onClose}
        onRefresh={vi.fn()}
        checking={false}
      />,
    )
    expect(screen.getByRole('button', { name: 'Open on GitHub' })).toBeDisabled()
    expect(screen.getByText('#0 ·', { exact: false })).toBeInTheDocument()

    rerender(
      <ReviewHeader
        titleId="t"
        review={review({ headRef: '' })}
        item={undefined}
        position=""
        onPrev={null}
        onNext={null}
        onClose={onClose}
        onRefresh={vi.fn()}
        checking={false}
      />,
    )
    expect(screen.queryByText(/→ main/)).not.toBeInTheDocument()
  })

  it('says when a listed auto-merge bot approved the pull request, beside who opened it', () => {
    const header = (mergeBot: string) => (
      <ReviewHeader
        titleId="t"
        review={null}
        item={item({ details: details({ mergeBot }) })}
        position=""
        onPrev={null}
        onNext={null}
        onClose={vi.fn()}
        onRefresh={vi.fn()}
        checking={false}
      />
    )
    const { rerender } = renderAt(header('acme-org-automerge'))

    expect(
      screen.getByTitle('acme-org-automerge approved this pull request and merges it once its checks pass'),
    ).toHaveTextContent('auto-merge')

    rerender(header(''))
    expect(screen.queryByText('auto-merge')).not.toBeInTheDocument()
  })
})

describe('AgentVerdict', () => {
  it('shows nothing without a session, and says when it has said nothing', () => {
    const { container, rerender } = renderAt(<AgentVerdict sessions={undefined} agents={agents()} onUse={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()

    rerender(<AgentVerdict sessions={[agentSession({ lastMessage: '' })]} agents={agents()} onUse={vi.fn()} />)
    expect(screen.getByText('It hasn’t said anything yet.')).toBeInTheDocument()
  })

  it('says when the whole message could not be read', async () => {
    platform.sessionLastWords.mockRejectedValue(new Error('No such session'))
    renderAt(<AgentVerdict sessions={[agentSession()]} agents={agents()} onUse={vi.fn()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Show all' }))
    expect(await screen.findByText('No such session')).toBeInTheDocument()
  })

  it('puts what it said into the sheet’s text, as its button names', async () => {
    const onUse = vi.fn()
    renderAt(
      <AgentVerdict
        sessions={[agentSession({ lastMessage: 'Fixed in the parser.' })]}
        agents={agents()}
        onUse={onUse}
        useLabel="Use as comment"
      />,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Use as comment' }))
    expect(onUse).toHaveBeenCalledWith('Fixed in the parser.')
  })
})

describe('LineComment', () => {
  it('suggests a change after what was written', async () => {
    renderAt(
      <LineComment where="line 3" side="RIGHT" lines={['x := 1']} initial="" onAdd={vi.fn()} onCancel={vi.fn()} />,
    )

    await userEvent.type(screen.getByRole('textbox', { name: 'Comment on line 3' }), 'Try')
    await userEvent.click(screen.getByRole('button', { name: 'Suggest a change' }))

    expect(screen.getByRole('textbox', { name: 'Comment on line 3' })).toHaveValue('Try\n```suggestion\nx := 1\n```\n')
  })
})

describe('ActionButton', () => {
  it('lists every offer, with why one is off, and runs the one chosen', async () => {
    const onSelect = vi.fn()
    const onRun = vi.fn()
    renderAt(
      <ActionButton
        offers={[offer(), offer({ action: 'merge_now', label: 'Merge', enabled: false, reason: 'It’s behind main.' })]}
        selected="merge_now"
        onSelect={onSelect}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
      />,
    )

    expect(screen.getByRole('button', { name: 'Merge' })).toHaveAttribute('title', 'It’s behind main.')

    await userEvent.click(screen.getByRole('button', { name: 'More review actions' }))
    expect(screen.getByRole('menuitem', { name: 'Merge' })).toBeDisabled()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Approve' }))
    expect(onSelect).toHaveBeenCalledWith('approve')
  })

  it('says it is working', () => {
    renderAt(
      <ActionButton offers={[offer()]} selected="approve" onSelect={vi.fn()} onRun={vi.fn()} busy blocked={() => ''} />,
    )

    expect(screen.getByRole('button', { name: 'Working…' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'More review actions' })).not.toHaveClass('bg-accent/14')
  })

  it('greys the menu’s arrow with a button held back, and still opens the menu', async () => {
    const onSelect = vi.fn()
    const offers = [offer({ action: 'comment', label: 'Comment' }), offer()]
    const { rerender } = renderAt(
      <ActionButton
        offers={offers}
        selected="comment"
        onSelect={onSelect}
        onRun={vi.fn()}
        busy={false}
        blocked={() => 'Write something first.'}
      />,
    )

    expect(screen.getByRole('button', { name: 'Comment' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Comment' })).toHaveAttribute('title', 'Write something first.')
    const arrow = screen.getByRole('button', { name: 'More review actions' })
    expect(arrow).toBeEnabled()
    expect(arrow).not.toHaveClass('bg-accent/14')
    await userEvent.click(arrow)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Approve' }))
    expect(onSelect).toHaveBeenCalledWith('approve')

    // Once the action can run, both halves take the primary look.
    rerender(
      <ActionButton
        offers={offers}
        selected="comment"
        onSelect={onSelect}
        onRun={vi.fn()}
        busy={false}
        blocked={() => ''}
      />,
    )
    expect(screen.getByRole('button', { name: 'Comment' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Comment' })).toHaveClass('bg-accent/14')
    expect(screen.getByRole('button', { name: 'More review actions' })).toHaveClass('bg-accent/14')
  })

  it('runs a close when it is picked, and never makes it the button or the choice', async () => {
    const onSelect = vi.fn()
    const onRun = vi.fn()
    const { rerender } = renderAt(
      <ActionButton
        offers={[offer(), closeOffer()]}
        selected="close"
        onSelect={onSelect}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
        menuOnly={menuOnly}
      />,
    )

    // A close asked for as the choice is no button: the menu holds it.
    expect(screen.queryByRole('button', { name: /^Close pull request/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Choose an action' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Close pull request' }))
    expect(onRun).toHaveBeenCalledWith('close')
    expect(onSelect).not.toHaveBeenCalled()

    // While GitHub can't take its comment, the menu holds it back and says why.
    rerender(
      <ActionButton
        offers={[offer(), closeOffer()]}
        selected="approve"
        onSelect={onSelect}
        onRun={onRun}
        busy={false}
        blocked={(a) => (a === 'close' ? 'You have a review started on GitHub.' : '')}
        menuOnly={menuOnly}
      />,
    )
    await userEvent.click(screen.getByRole('button', { name: 'More review actions' }))
    expect(screen.getByRole('menuitem', { name: 'Close pull request' })).toBeDisabled()
    expect(screen.getByRole('menuitem', { name: 'Close pull request' })).toHaveAttribute(
      'title',
      'You have a review started on GitHub.',
    )
  })

  it('runs Re-request my review when it is picked, and never makes it the button or the choice', async () => {
    const onSelect = vi.fn()
    const onRun = vi.fn()
    renderAt(
      <ActionButton
        offers={[offer(), rerequestOffer()]}
        selected="rerequest_review"
        onSelect={onSelect}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
        menuOnly={menuOnly}
      />,
    )

    expect(screen.queryByRole('button', { name: /^Re-request my review/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Choose an action' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Re-request my review' }))
    expect(onRun).toHaveBeenCalledWith('rerequest_review')
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('counts a close as nothing to do, keeping it in a menu beside the words', async () => {
    const onRun = vi.fn()
    const { rerender } = renderAt(
      <ActionButton
        offers={[offer({ enabled: false, reason: 'Not now.' }), closeOffer()]}
        selected=""
        onSelect={vi.fn()}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
        menuOnly={menuOnly}
      />,
    )

    expect(screen.getByText('Nothing to do here now.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More review actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Close pull request' }))
    expect(onRun).toHaveBeenCalledWith('close')

    // With no close to run either, there is no menu at all.
    rerender(
      <ActionButton
        offers={[offer({ enabled: false, reason: 'Not now.' }), closeOffer({ enabled: false, reason: 'Wait.' })]}
        selected=""
        onSelect={vi.fn()}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
        menuOnly={menuOnly}
      />,
    )
    expect(screen.getByText('Nothing to do here now.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More review actions' })).not.toBeInTheDocument()
  })

  it('takes a sheet’s own menu, with any action as the button and items set apart at its foot', async () => {
    const onSelect = vi.fn()
    const onRun = vi.fn()
    const unassign = vi.fn()
    renderAt(
      <ActionButton
        offers={[
          { action: 'comment', label: 'Comment', enabled: true, reason: '', confirm: false },
          { action: 'close', label: 'Close as completed', enabled: true, reason: '', confirm: true },
        ]}
        selected="close"
        onSelect={onSelect}
        onRun={onRun}
        busy={false}
        blocked={() => ''}
        menuLabel="More issue actions"
        extra={[{ label: 'Unassign me', onSelect: unassign }]}
      />,
    )

    // Nothing runs only from this menu, so even a close can be the button, and asks first.
    await userEvent.click(screen.getByRole('button', { name: 'Close as completed…' }))
    expect(onRun).toHaveBeenCalledWith('close')

    await userEvent.click(screen.getByRole('button', { name: 'More issue actions' }))
    const menu = screen.getByRole('menu')
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((m) => m.textContent),
    ).toEqual(['Comment', 'Close as completed', 'Unassign me'])
    // Only the items set apart get a line above them.
    expect(within(menu).getAllByRole('separator')).toHaveLength(1)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unassign me' }))
    expect(unassign).toHaveBeenCalledOnce()
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('keeps the items set apart in a menu beside the words when nothing else can run', async () => {
    const unassign = vi.fn()
    renderAt(
      <ActionButton
        offers={[offer({ enabled: false, reason: 'Not now.' })]}
        selected=""
        onSelect={vi.fn()}
        onRun={vi.fn()}
        busy={false}
        blocked={() => ''}
        menuLabel="More issue actions"
        extra={[{ label: 'Unassign me', onSelect: unassign }]}
      />,
    )

    expect(screen.getByText('Nothing to do here now.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More issue actions' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unassign me' }))
    expect(unassign).toHaveBeenCalledOnce()
  })

  it('holds the items set apart back while an action runs, with no line above them when they stand alone', async () => {
    const { rerender } = renderAt(
      <ActionButton
        offers={[offer({ action: 'comment', label: 'Comment' })]}
        selected="comment"
        onSelect={vi.fn()}
        onRun={vi.fn()}
        busy
        blocked={() => ''}
        menuLabel="More issue actions"
        extra={[{ label: 'Unassign me', onSelect: vi.fn() }]}
      />,
    )

    await userEvent.click(screen.getByRole('button', { name: 'More issue actions' }))
    expect(screen.getByRole('menuitem', { name: 'Unassign me' })).toBeDisabled()
    await userEvent.keyboard('{Escape}')

    rerender(
      <ActionButton
        offers={[]}
        selected=""
        onSelect={vi.fn()}
        onRun={vi.fn()}
        busy={false}
        blocked={() => ''}
        menuLabel="More issue actions"
        extra={[{ label: 'Unassign me', onSelect: vi.fn() }]}
      />,
    )
    await userEvent.click(screen.getByRole('button', { name: 'More issue actions' }))
    expect(screen.getByRole('menuitem', { name: 'Unassign me' })).toBeEnabled()
    expect(within(screen.getByRole('menu')).queryByRole('separator')).not.toBeInTheDocument()
  })
})

describe('DiffView', () => {
  it('says why there are no files', () => {
    const { rerender } = renderAt(
      <DiffView
        review={review({ files: [], stale: true })}
        draft={emptyDraft}
        onDraft={vi.fn()}
        loading={new Set()}
        onLoad={vi.fn()}
      />,
    )
    expect(screen.getByText('Reading the files from GitHub…')).toBeInTheDocument()

    rerender(
      <DiffView
        review={review({ files: [] })}
        draft={emptyDraft}
        onDraft={vi.fn()}
        loading={new Set()}
        onLoad={vi.fn()}
      />,
    )
    expect(screen.getByText('No files changed.')).toBeInTheDocument()

    // Never read from GitHub (its first read failed): it says so, rather than reading.
    rerender(
      <DiffView
        review={review({ files: [], stale: true, fetchedAt: '' })}
        draft={emptyDraft}
        onDraft={vi.fn()}
        loading={new Set()}
        onLoad={vi.fn()}
      />,
    )
    expect(screen.getByText('Not read from GitHub yet.')).toBeInTheDocument()
  })

  it('tints the hunk’s header, the lines added, and the lines removed, and leaves the rest plain', () => {
    renderAt(<DiffView review={review()} draft={emptyDraft} onDraft={vi.fn()} loading={new Set()} onLoad={vi.fn()} />)

    const diff = screen.getByRole('table', { name: 'Diff of cache/cache.go' })
    const tint = (text: string) => within(diff).getByText(text, { exact: false }).closest('[role="row"] > div')

    expect(tint('@@ -1,3 +1,4 @@')).toHaveClass('bg-accent/10', 'text-muted')
    expect(tint('var size = 1')).toHaveClass('bg-danger/10')
    expect(tint('var size = 2')).toHaveClass('bg-success/10')
    expect([...(tint('package cache')?.classList ?? [])]).toEqual(['flex'])
  })
})

describe('ReviewComposer', () => {
  it('starts each pull request’s launch from its own settings as the sheet steps to the next', async () => {
    const launch = {
      agents: agents(),
      profiles: [profile()],
      prompts: prompts(),
      launchDefaults: [],
      onDefaultsSaved: () => Promise.resolve(),
      onManagePrompts: () => undefined,
      onSettingsSaved: () => undefined,
    }
    // composer is the sheet's composer for pull request id, which the sheet steps through
    // in place.
    const composer = (id: number) => (
      <ReviewComposer
        review={review({ id })}
        item={item({ id, number: id + 6 })}
        draft={emptyDraft}
        onDraft={vi.fn()}
        reply={{ list: undefined, fallback: 0, body: '' }}
        selected="approve"
        onRun={vi.fn()}
        busy={false}
        error=""
        launch={launch}
        resolution={itemResolution()}
        sessions={undefined}
      />
    )
    const { rerender } = renderAt(composer(1))

    await userEvent.click(screen.getByRole('button', { name: /^Launch options/ }))
    await userEvent.selectOptions(
      within(await screen.findByRole('dialog', { name: 'Launch options' })).getByRole('combobox', { name: 'Prompt' }),
      'Quick look',
    )
    await userEvent.keyboard('{Escape}')
    expect(screen.getByRole('button', { name: /^Launch options/ })).toHaveAccessibleName(
      'Launch options: Quick look · default, changed for this launch',
    )

    rerender(composer(2))

    expect(screen.getByRole('button', { name: /^Launch options/ })).toHaveAccessibleName(
      'Launch options: Review · default',
    )
  })
})

describe('ReviewComposer helpers', () => {
  it('starts a review from a bot’s default, then the fixed default once a fix pass pushed, then the default', () => {
    const approvals = replyList({ default: 21, defaultBots: 22, defaultFixed: 23 })

    expect(fallbackOf(approvals, false, false)).toBe(21)
    expect(fallbackOf(approvals, false, true)).toBe(23)
    // A bot's pull request keeps its own, and only approvals have a fixed default.
    expect(fallbackOf(approvals, true, true)).toBe(22)
    expect(fallbackOf(replyList({ default: 31, defaultFixed: 0 }), false, true)).toBe(31)
    expect(fallbackOf(undefined, false, true)).toBe(0)
  })

  it('knows which reply goes with an action, and when one needs text', () => {
    expect(replyActionOf('request_changes')).toBe('request_changes')
    expect(replyActionOf('comment')).toBe('comment')
    expect(replyActionOf('merge_now')).toBe('approve')
    // A close sends only what the user wrote or picked, never a default reply left as it was.
    const untouched = { ...emptyDraft, edited: false }
    const written = { ...emptyDraft, edited: true }
    expect(sentText('close', untouched, 'Reviewed and approved.')).toBe('')
    expect(sentText('close', written, 'Superseded.')).toBe('Superseded.')
    expect(sentText('merge_now', untouched, 'Reviewed and approved.')).toBe('Reviewed and approved.')
    expect(needsText('close', '', 0)).toBe('')
    expect(needsText('comment', ' ', 0)).not.toBe('')
    expect(needsText('comment', '', 1)).toBe('')
    expect(needsText('approve', '', 0)).toBe('')
    // A merge never waits for text: it posts what there is as a comment first.
    expect(needsText('merge_now', '', 0)).toBe('')
    expect(needsText('auto_merge', ' ', 0)).toBe('')
  })

  it('says what a merge with no review of its own posts as a comment first, as its offer says', () => {
    const merge = mergeOffer()

    expect(commentFirst(merge, 'Thanks!', 0)).toBe('Your text is posted as a comment first.')
    expect(commentFirst(merge, 'Thanks!', 2)).toBe('Your text is posted as a comment first.')
    expect(commentFirst(merge, ' \n', 1)).toBe('Your line comments are posted as a comment first.')
    expect(commentFirst(merge, ' \n', 0)).toBe('')
    // The backend trims the same way: a byte order mark is no text, and U+0085 is some.
    expect(commentFirst(merge, '\uFEFF', 0)).toBe('')
    expect(commentFirst(merge, '\u0085', 0)).toBe('Your text is posted as a comment first.')
    expect(commentFirst(undefined, 'Thanks!', 1)).toBe('')
    expect(commentFirst(offer({ action: 'approve_merge' }), 'Thanks!', 1)).toBe('')
  })

  it('sends the text with an offer that reviews or comments first, and with nothing else', () => {
    expect(sendsText(offer())).toBe(true)
    expect(sendsText(mergeOffer({ action: 'auto_merge' }))).toBe(true)
    expect(sendsText(offer({ action: 'update_branch', reviews: false }))).toBe(false)
    expect(sendsText(undefined)).toBe(false)
  })

  it('holds back a merge whose comment GitHub can’t take, only while it has one to post', () => {
    const blocked = mergeOffer({ commentBlocked: 'You have a review started on GitHub. Or clear your text.' })

    expect(heldBack(blocked, 'Thanks!', 0)).toBe('You have a review started on GitHub. Or clear your text.')
    expect(commentFirst(blocked, '', 1)).toBe('You have a review started on GitHub. Or clear your text.')
    expect(heldBack(blocked, ' ', 0)).toBe('')
    expect(heldBack(mergeOffer(), 'Thanks!', 0)).toBe('')
    // A close goes by the same marks.
    const closing = closeOffer({ commentBlocked: 'You have a review started on GitHub. Or clear your text.' })
    expect(heldBack(closing, 'Superseded.', 0)).toBe('You have a review started on GitHub. Or clear your text.')
    expect(heldBack(closing, '', 0)).toBe('')
    expect(commentFirst(closeOffer(), 'Superseded.', 0)).toBe('Your text is posted as a comment first.')
    expect(sendsText(closeOffer())).toBe(true)
    expect(heldBack(offer({ action: 'comment' }), '\uFEFF', 0)).toBe('Write something, or add a line comment, first.')
    expect(heldBack(undefined, '', 0)).toBe('')
  })
})

describe('ReviewSummary with many checks and reviewers', () => {
  // checks are count checks with outcome, named after it, the first required ones of them
  // required.
  function checks(outcome: string, count: number, required = 0) {
    return Array.from({ length: count }, (_, i) => ({
      name: `${outcome} ${String(i + 1)}`,
      workflow: '',
      state: outcome.toUpperCase(),
      outcome,
      url: '',
      required: i < required,
    }))
  }

  // reviewer is a reviewer's line of the summary.
  function reviewer(author: string, state: string, more: { requested?: boolean; team?: boolean; url?: string } = {}) {
    return {
      author,
      state,
      url: '',
      requested: false,
      team: false,
      mine: false,
      bot: false,
      submittedAt: '',
      outdated: false,
      ...more,
    }
  }

  it('keeps the reviewers above the checks, and folds the checks that pass once they run long', async () => {
    renderAt(
      <ReviewSummary
        review={review({
          checks: [
            ...checks('passed', 22, 2),
            ...checks('pending', 3, 1),
            ...checks('failed', 1),
            ...checks('skipped', 8),
          ],
          reviews: [
            reviewer('octo-reviewer', 'CHANGES_REQUESTED', { url: 'u1', requested: true }),
            reviewer('octo-third', 'APPROVED', { url: 'u2' }),
            reviewer('octo-fourth', '', { requested: true }),
            reviewer('acme-org/maintainers', '', { requested: true, team: true }),
          ],
        })}
        item={undefined}
      />,
    )

    const reviewers = screen.getByRole('region', { name: 'Reviewers' })
    const summary = screen.getByText(/^34 checks · 1 failing/).closest('details')
    expect(summary).toHaveAttribute('open')
    expect(reviewers.compareDocumentPosition(summary as Node), 'the reviewers come first').toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )

    const [lines] = within(reviewers).getAllByRole('list')
    expect(
      within(lines as HTMLElement)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
      'one asked again says so, not what they said before',
    ).toEqual([
      'Oocto-reviewerawaiting review again',
      'Oocto-thirdapproved',
      'Oocto-fourthawaiting review',
      'Aacme-org/maintainersawaiting review',
    ])
    expect(within(lines as HTMLElement).getAllByRole('button'), 'a request has no review to show').toHaveLength(2)
    // The review of one asked again folds into Earlier reviews, out of the way.
    const earlier = within(reviewers).getByText('1 earlier review').closest('details')
    expect(earlier).not.toHaveAttribute('open')
    expect(earlier).toHaveTextContent('octo-reviewer requested changes')

    // What matters shows: the failing check, then those running, the required first.
    expect(
      within(screen.getByRole('list', { name: 'Checks' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['failed 1', 'pending 1required', 'pending 2', 'pending 3'])

    const passed = screen.getByText('22 passed · 2 required').closest('details')
    expect(passed).not.toHaveAttribute('open')
    expect(passed).toHaveTextContent('22 passed · 2 required')
    expect(screen.getByText('8 skipped').closest('details')).not.toHaveAttribute('open')

    await userEvent.click(screen.getByText('22 passed · 2 required'))
    expect(within(screen.getByRole('list', { name: 'Checks passed' })).getAllByRole('listitem')[0]).toHaveTextContent(
      'passed 1required',
    )
  })

  it('shows every failing check, and folds the running once they don’t fit beside them', () => {
    renderAt(
      <ReviewSummary
        review={review({ checks: [...checks('failed', 3), ...checks('pending', 10), ...checks('passed', 2)] })}
        item={undefined}
      />,
    )

    expect(within(screen.getByRole('list', { name: 'Checks' })).getAllByRole('listitem')).toHaveLength(3)
    expect(screen.getByText('10 running').closest('details')).not.toHaveAttribute('open')
    expect(
      screen.getByText('2 passed').closest('details'),
      'nothing past what was folded shows open',
    ).not.toHaveAttribute('open')
  })

  it('lists a short list in full', () => {
    renderAt(
      <ReviewSummary review={review({ checks: [...checks('passed', 7), ...checks('failed', 1)] })} item={undefined} />,
    )

    expect(within(screen.getByRole('list', { name: 'Checks' })).getAllByRole('listitem')).toHaveLength(8)
    expect(screen.queryByText(/passed$/)).not.toBeInTheDocument()
  })
})

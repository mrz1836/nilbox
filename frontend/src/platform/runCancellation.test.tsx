import { screen } from '@testing-library/react'
import { CancellablePromise } from '@wailsio/runtime/cancellable'
import { expect, it, vi } from 'vitest'

import { RunPanel } from '../components/scripts/RunPanel'
import { nextTask } from '../test/async'
import { renderAt } from '../test/clock'
import { scriptRun } from '../test/fixtures'
import { platform, send } from '../test/platform'
import type { ScriptRun } from './index'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

it('cancels the pending run read when progress asks the panel for a fresh one', async () => {
  const pending = CancellablePromise.withResolvers<ScriptRun>()
  const cancelled = vi.fn()
  pending.oncancelled = cancelled
  platform.getScriptRun.mockReturnValueOnce(pending.promise).mockResolvedValue(scriptRun({ title: 'Updated tool' }))
  renderAt(<RunPanel id={1} terminal="iterm2" onSelect={vi.fn()} />)

  send('scriptruns:progress', { id: 1 })
  await screen.findByRole('heading', { name: 'Updated tool' })
  expect(cancelled).toHaveBeenCalledOnce()

  // Wails delivers the old call's response even after cancellation.
  pending.resolve(scriptRun({ title: 'Old read' }))
  await nextTask()

  expect(screen.getByRole('heading', { name: 'Updated tool' })).toBeInTheDocument()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

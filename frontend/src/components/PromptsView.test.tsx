import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Activity, useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { brand } from '../generated/brand'
import type { Prompt, PromptCheckRequest } from '../platform'
import { deferred } from '../test/async'
import {
  agents,
  checkResult,
  defaultPrompts,
  importPreview,
  item,
  prompt,
  prompts,
  replyPrompt,
  replyPrompts,
  securityRepoView,
  securityView,
  variables,
} from '../test/fixtures'
import { platform } from '../test/platform'
import { PromptsView, type PromptRequest } from './PromptsView'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// next is the library the next reload brings in, and nextReplies its replies, when a
// test changes them.
let next: Prompt[] | null = null
let nextReplies: Prompt[] | null = null

interface HarnessProps {
  initial?: Prompt[]
  initialReplies?: Prompt[]
  onChanged?: () => void
  // request asks the page to open a prompt, as App passes the Deps page's Edit on.
  request?: PromptRequest | null
  // securityOn is the Security tab's switch, as App passes it on.
  securityOn?: boolean
}

// Harness holds the library the way App does: a reload brings in `next` and
// `nextReplies`, where set.
function Harness({
  initial = prompts(),
  initialReplies = replyPrompts(),
  onChanged,
  request = null,
  securityOn = false,
}: HarnessProps) {
  const [list, setList] = useState(initial)
  const [replies, setReplies] = useState(initialReplies)

  return (
    <PromptsView
      agents={agents()}
      prompts={list}
      replies={replies}
      defaults={defaultPrompts()}
      variables={variables()}
      items={[item(), item({ id: 2, kind: 'issue', number: 12, title: 'Crash on start' })]}
      request={request}
      securityOn={securityOn}
      onChanged={() => {
        onChanged?.()

        if (next !== null) {
          setList(next)
          next = null
        }

        if (nextReplies !== null) {
          setReplies(nextReplies)
          nextReplies = null
        }

        return Promise.resolve()
      }}
    />
  )
}

function library() {
  return within(screen.getByRole('navigation', { name: 'Prompts' }))
}

// lastCheck returns the request of the latest check.
function lastCheck(): PromptCheckRequest {
  const call = platform.checkPrompt.mock.lastCall

  if (call === undefined) {
    throw new Error('no check yet')
  }

  return call[0] as PromptCheckRequest
}

// waitForCheck waits for the debounced check of the current draft.
async function waitForCheck() {
  await waitFor(() => {
    expect(platform.checkPrompt).toHaveBeenCalled()
  })
}

beforeEach(() => {
  next = null
  nextReplies = null
})

describe('PromptsView', () => {
  it('lists the library by kind and opens the first prompt', async () => {
    render(<Harness />)

    expect(
      within(library().getByRole('region', { name: 'Pull requests' }))
        .getAllByRole('listitem')
        .map((b) => b.textContent),
    ).toEqual([
      expect.stringContaining('Fix checks'),
      expect.stringContaining('Quick look'),
      expect.stringContaining('Review'),
    ])
    expect(library().getByRole('region', { name: 'Issues' })).toHaveTextContent('Work on it')
    expect(library().getByRole('region', { name: 'Both' })).toHaveTextContent('Explain')
    expect(library().getByRole('button', { name: /Quick look/ })).toHaveTextContent('Default in 2 places')
    expect(library().getByRole('button', { name: /Fix checks/ })).toHaveAttribute('aria-current', 'true')

    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Fix a pull request’s failing checks')
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')
    expect(screen.getByRole('radio', { name: 'Pull requests' })).toBeChecked()
    expect(screen.getByText('Starter prompt')).toBeInTheDocument()

    await waitForCheck()
    expect(platform.checkPrompt).toHaveBeenLastCalledWith(
      expect.objectContaining({ id: 3, itemId: 1, inWorktree: true, atPrHead: true }),
    )
    expect(await screen.findByText('No problems')).toBeInTheDocument()
  })

  it('shows where a prompt is a default', async () => {
    render(<Harness />)

    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))

    expect(screen.getByText('1 org · 1 repo')).toBeInTheDocument()

    await userEvent.click(library().getByRole('button', { name: /^Review/ }))

    expect(screen.getByText('App default for pull requests')).toBeInTheDocument()
  })

  it('edits and saves a prompt', async () => {
    const onChanged = vi.fn()
    render(<Harness onChanged={onChanged} />)
    await waitForCheck()

    const nickname = screen.getByRole('textbox', { name: 'Nickname' })
    await userEvent.clear(nickname)
    await userEvent.type(nickname, 'Fix CI')

    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    expect(screen.getByText('6/20')).toBeInTheDocument()
    expect(library().getByLabelText('Unsaved changes')).toBeInTheDocument()

    await waitFor(() => {
      expect(lastCheck().input.nickname).toBe('Fix CI')
    })

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.updatePrompt).toHaveBeenCalledWith(
      3,
      expect.objectContaining({ nickname: 'Fix CI', appliesTo: 'pr' }),
    )
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    expect(onChanged).toHaveBeenCalledOnce()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('keeps the draft and says why when a save is refused', async () => {
    platform.updatePrompt.mockRejectedValue(new Error('a prompt named Fix CI already exists'))
    const onChanged = vi.fn()
    render(<Harness onChanged={onChanged} />)
    await waitForCheck()

    const nickname = screen.getByRole('textbox', { name: 'Nickname' })
    await userEvent.clear(nickname)
    await userEvent.type(nickname, 'Fix CI')
    await waitFor(() => {
      expect(lastCheck().input.nickname).toBe('Fix CI')
    })

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('a prompt named Fix CI already exists')
    expect(nickname).toHaveValue('Fix CI')
    expect(onChanged).not.toHaveBeenCalled()
  })

  it('edits the launch settings a prompt sets', async () => {
    render(<Harness />)
    await waitForCheck()

    const toggle = screen.getByRole('button', { name: /Launch settings/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveTextContent('Inherits everything')

    await userEvent.click(toggle)

    await userEvent.type(screen.getByRole('combobox', { name: 'Claude model' }), 'opus')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Effort' }), 'max')
    await userEvent.click(
      within(screen.getByRole('radiogroup', { name: 'Plan mode' })).getByRole('radio', { name: 'On' }),
    )
    await userEvent.click(
      within(screen.getByRole('radiogroup', { name: 'Start in a worktree' })).getByRole('radio', { name: 'Off' }),
    )
    await userEvent.type(screen.getByRole('textbox', { name: 'Claude extra flags' }), '--advisor fable')
    await userEvent.click(
      within(screen.getByRole('radiogroup', { name: 'Agent' })).getByRole('radio', { name: 'Codex' }),
    )
    await userEvent.type(screen.getByRole('combobox', { name: 'Codex model' }), 'gpt-6-sol')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Effort' }), 'ultra')

    expect(toggle).toHaveTextContent('Claude: Opus')
    expect(toggle).toHaveTextContent('Codex: GPT-6-Sol')
    expect(toggle).toHaveTextContent('ultra effort')
    expect(toggle).toHaveTextContent('plan mode')
    expect(toggle).toHaveTextContent('no worktree')
    expect(toggle).toHaveTextContent('2 flags')

    await waitFor(() => {
      expect(lastCheck().input.extraFlags).toEqual({ claude: '--advisor fable' })
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.updatePrompt).toHaveBeenCalledWith(
      3,
      expect.objectContaining({
        models: { claude: 'opus', codex: 'gpt-6-sol' },
        effort: 'ultra',
        planMode: true,
        worktree: false,
        extraFlags: { claude: '--advisor fable' },
      }),
    )
  })

  it('shows a problem with the launch settings', async () => {
    platform.checkPrompt.mockResolvedValue(
      checkResult({ fields: [{ field: 'extraFlags.claude', message: '--model is set by the Model setting.' }] }),
    )
    render(<Harness />)

    const toggle = await screen.findByRole('button', { name: /Has a problem/ })

    await userEvent.click(toggle)

    expect(screen.getByRole('textbox', { name: 'Claude extra flags' })).toHaveAccessibleDescription(
      '--model is set by the Model setting.',
    )
    // The refused agent's tab is marked, so a problem under another tab is not missed.
    expect(
      within(screen.getByRole('radiogroup', { name: 'Agent' })).getByRole('radio', { name: 'Claude !' }),
    ).toBeChecked()

    await userEvent.click(
      within(screen.getByRole('radiogroup', { name: 'Plan mode' })).getByRole('radio', { name: 'Inherit' }),
    )
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('keeps edits typed while a save is in flight', async () => {
    const saving = deferred<Prompt>()
    platform.updatePrompt.mockReturnValue(saving.promise)
    render(<Harness />)
    await waitForCheck()

    const title = screen.getByRole('textbox', { name: 'Title' })
    await userEvent.type(title, ' A')
    await waitFor(() => {
      expect(lastCheck().input.name).toBe('Fix a pull request’s failing checks A')
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await userEvent.type(title, 'B')

    saving.resolve(prompt({ id: 3, name: 'Fix a pull request’s failing checks A', nickname: 'Fix checks' }))

    expect(await screen.findByText('Unsaved changes')).toBeInTheDocument()
    expect(title).toHaveValue('Fix a pull request’s failing checks AB')
  })

  it('saves with ⌘S', async () => {
    render(<Harness />)
    await waitForCheck()

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), '!')
    await userEvent.keyboard('{Meta>}s{/Meta}')

    expect(platform.updatePrompt).toHaveBeenCalledWith(
      3,
      expect.objectContaining({ name: 'Fix a pull request’s failing checks!' }),
    )
  })

  it('saves with ⌘S while Caps Lock is on, and not with ⌃⌘S or ⌥⌘S', async () => {
    render(<Harness />)
    await waitForCheck()

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), '!')
    await userEvent.keyboard('{Control>}{Meta>}s{/Meta}{/Control}')
    await userEvent.keyboard('{Alt>}{Meta>}s{/Meta}{/Alt}')

    expect(platform.updatePrompt).not.toHaveBeenCalled()

    // Caps Lock makes the key S, with no Shift held.
    await userEvent.keyboard('{Meta>}S{/Meta}')

    expect(platform.updatePrompt).toHaveBeenCalledExactlyOnceWith(
      3,
      expect.objectContaining({ name: 'Fix a pull request’s failing checks!' }),
    )
  })

  it('blocks saving while the check finds problems', async () => {
    platform.checkPrompt.mockResolvedValue(
      checkResult({
        fields: [{ field: 'nickname', message: 'Another prompt is already called "Review".' }],
        diagnostics: [
          {
            severity: 'error',
            line: 1,
            column: 9,
            length: 6,
            message: '.Titel isn’t a variable. Did you mean .Title?',
          },
        ],
        preview: '',
      }),
    )
    render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' x')

    expect(await screen.findByText('Another prompt is already called "Review".')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('button', { name: /Line 1, column 9/ })).toHaveTextContent('Did you mean .Title?')
    expect(screen.getByText('Fix 2 problems to save.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()

    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    expect(screen.getByText('Fix the problems in the prompt to see it filled in.')).toBeInTheDocument()

    // The problem is still listed under the preview, and pointing at it goes back to Edit.
    await userEvent.click(screen.getByRole('button', { name: /Line 1, column 9/ }))

    const body = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Prompt text' })
    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(body).toBeVisible()
    expect(body).toHaveFocus()
    expect([body.selectionStart, body.selectionEnd]).toEqual([8, 14])
  })

  it('opens the prompt it is asked to, in sight in the library, and again each time it is asked', async () => {
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView')
    const { rerender } = render(<Harness request={{ id: 5, seq: 1 }} />)

    const explain = library().getByRole('button', { name: /Explain/ })
    expect(explain).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Explain')
    expect(scrolled).toHaveBeenCalledWith({ block: 'nearest' })
    expect(scrolled.mock.contexts).toContain(explain)

    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))
    rerender(<Harness request={{ id: 5, seq: 1 }} />)
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Quick look')

    rerender(<Harness request={{ id: 5, seq: 2 }} />)
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Explain')
  })

  it('asks before leaving unsaved changes for a prompt it is asked to open', async () => {
    const { rerender } = render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' draft')
    rerender(<Harness request={{ id: 5, seq: 1 }} />)

    const dialog = within(screen.getByRole('dialog', { name: 'Discard your changes?' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Discard changes' }))

    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Explain')
  })

  it('opens a prompt it is asked to once the library brings it in', async () => {
    const added = prompt({ id: 41, name: 'Upgrade dependencies', nickname: 'Upgrade deps', appliesTo: 'repo' })
    const { rerender } = render(<Harness request={{ id: 41, seq: 1 }} />)

    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')

    next = [...prompts(), added]
    rerender(<Harness request={{ id: 41, seq: 1 }} />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' draft')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Upgrade deps')
    })
  })

  it('asks before leaving unsaved changes', async () => {
    render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' draft')
    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))

    const dialog = within(screen.getByRole('dialog', { name: 'Discard your changes?' }))
    expect(dialog.getByText('“Fix checks” has changes that aren’t saved.')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Keep editing' }))
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Fix a pull request’s failing checks draft')

    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Discard changes' }))

    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Take a quick look for blockers')
  })

  it('discards a draft', async () => {
    render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' draft')
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))

    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Fix a pull request’s failing checks')
    expect(screen.queryByText('Unsaved changes')).not.toBeInTheDocument()
  })

  it('creates a new prompt', async () => {
    next = [...prompts(), prompt({ id: 9, name: 'Address review feedback', nickname: 'Feedback', starterKey: '' })]
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'New' }))

    expect(library().getByText('New prompt')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('')
    expect(screen.getByRole('textbox', { name: 'Prompt text' })).toHaveValue(
      'Look at {{.Kind}} #{{.Number}} in {{.Repo}}: {{.Title}}\n{{.URL}}\n\n',
    )

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), 'Address review feedback')
    await userEvent.type(screen.getByRole('textbox', { name: 'Nickname' }), 'Feedback')
    await waitFor(() => {
      expect(platform.checkPrompt).toHaveBeenLastCalledWith(expect.objectContaining({ id: 0 }))
    })
    await userEvent.click(screen.getByRole('button', { name: 'Create prompt' }))

    expect(platform.createPrompt).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Address review feedback', nickname: 'Feedback', appliesTo: 'pr' }),
    )
    expect(await screen.findByText('Prompt created.')).toBeInTheDocument()
    expect(library().getByRole('button', { name: /Feedback/ })).toHaveAttribute('aria-current', 'true')
  })

  it('points at a new prompt’s empty fields only once they are edited', async () => {
    platform.checkPrompt.mockResolvedValue(
      checkResult({
        fields: [
          { field: 'name', message: 'Give the prompt a title.' },
          { field: 'nickname', message: 'Give the prompt a nickname for the launch menu.' },
        ],
      }),
    )
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'New' }))
    await waitFor(() => {
      expect(lastCheck().id).toBe(0)
    })

    expect(await screen.findByText('Give the prompt a title and a nickname to create it.')).toBeInTheDocument()
    expect(screen.queryByText('Give the prompt a title.')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Create prompt' })).toBeDisabled()

    await userEvent.type(screen.getByRole('textbox', { name: 'Nickname' }), 'x')

    expect(await screen.findByText('Give the prompt a nickname for the launch menu.')).toBeInTheDocument()
    expect(screen.getByText('Fix 1 problem to save.')).toBeInTheDocument()
  })

  it('cancels a new prompt', async () => {
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'New' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Fix a pull request’s failing checks')
  })

  it('deletes a prompt nothing uses, after asking', async () => {
    next = prompts().filter((p) => p.id !== 3)
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: 'Delete “Fix checks”?' }))
    expect(dialog.getByText('It’s a starter prompt, and it won’t be added back.')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Delete prompt' }))

    expect(platform.deletePrompt).toHaveBeenCalledWith(3)
    expect(await screen.findByText('Deleted “Fix checks”.')).toBeInTheDocument()
    expect(library().getByRole('button', { name: /Quick look/ })).toHaveAttribute('aria-current', 'true')
  })

  it('explains why a prompt in use cannot be deleted', async () => {
    render(<Harness />)

    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))
    await userEvent.click(screen.getByRole('button', { name: 'More actions for Quick look' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: '“Quick look” is still in use' }))
    expect(dialog.getByText('acme-org (all repositories)')).toBeInTheDocument()
    expect(dialog.getByText('acme-org/api')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Got it' }))

    expect(platform.deletePrompt).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('names the situations a prompt is the default for, and why it cannot be deleted', async () => {
    const used = prompts().map((p) =>
      p.id === 3
        ? {
            ...p,
            usage: {
              ...p.usage,
              slots: ['checks_failing' as const],
              slotPlaces: [{ org: 'acme-org', repo: '', slot: 'conflicts' as const }],
              kinds: ['pr' as const],
            },
          }
        : p,
    )
    render(<Harness initial={used} />)

    const fix = library().getByRole('button', { name: /Fix checks/ })
    expect(fix).toHaveTextContent('Default in 1 place')
    expect(fix.querySelector('svg')).not.toBeNull()
    expect(fix).toHaveAttribute('title', expect.stringContaining('App default when checks fail'))
    expect(
      screen.getByText('App default when checks fail · acme-org’s prompt when it has conflicts'),
    ).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: '“Fix checks” is still in use' }))
    expect(dialog.getByText('App default when checks fail')).toBeInTheDocument()
    expect(dialog.getByText('acme-org’s prompt when it has conflicts')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Got it' }))
    expect(platform.deletePrompt).not.toHaveBeenCalled()
  })

  it('says which routines use a prompt, and why one they run cannot be deleted', async () => {
    const used = prompts().map((p) =>
      p.id === 3
        ? { ...p, usage: { ...p.usage, routines: ['Fix failing checks'] } }
        : p.id === 5
          ? { ...p, usage: { ...p.usage, routines: ['Explain changes', 'Triage bugs'] } }
          : p,
    )
    render(<Harness initial={used} />)

    expect(library().getByRole('button', { name: /Fix checks/ })).toHaveTextContent('Used by “Fix failing checks”')
    expect(library().getByRole('button', { name: /Explain/ })).toHaveTextContent('Used by 2 routines')

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: '“Fix checks” is still in use' }))
    expect(dialog.getByText('The routine “Fix failing checks”')).toBeInTheDocument()
    expect(dialog.getByText(/Choose other prompts in their steps first/)).toBeInTheDocument()
    expect(dialog.queryByText(/nothing uses it as a default/)).not.toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Got it' }))
    expect(platform.deletePrompt).not.toHaveBeenCalled()
  })

  it('shows why the backend refused a delete, in its words', async () => {
    platform.deletePrompt.mockRejectedValueOnce(
      new Error(
        '“Fix checks” can’t be deleted while it’s used by the routine “Fix failing checks”; choose other prompts there first',
      ),
    )
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete prompt' }))

    expect(
      await screen.findByText(/used by the routine “Fix failing checks”; choose other prompts there first/),
    ).toBeInTheDocument()
  })

  it('resets a changed starter, makes a prompt a default, and duplicates one', async () => {
    const changed = prompts().map((p) => (p.id === 3 ? { ...p, modified: true } : p))
    render(<Harness initial={changed} />)

    expect(screen.getByText('Starter prompt · changed')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Reset to original' }))
    await userEvent.click(screen.getByRole('button', { name: 'Reset to original' }))

    expect(platform.resetPrompt).toHaveBeenCalledWith(3)
    expect(await screen.findByText('Reset “Fix checks” to its original text and settings.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for pull requests' }))

    expect(platform.setDefaultPrompt).toHaveBeenCalledWith('pr', 3)
    expect(await screen.findByText('“Fix checks” is now the default for pull requests.')).toBeInTheDocument()

    next = [
      ...changed,
      prompt({ id: 9, nickname: 'Fix checks copy', name: 'Fix a pull request’s failing checks (copy)' }),
    ]
    platform.duplicatePrompt.mockResolvedValue(prompt({ id: 9 }))

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Duplicate' }))

    expect(platform.duplicatePrompt).toHaveBeenCalledWith(3)
    expect(await screen.findByText('Duplicated “Fix checks”.')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks copy')
  })

  it('shows an action that failed', async () => {
    platform.setDefaultPrompt.mockRejectedValue(new Error('the prompt doesn’t apply to that kind of item'))
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for pull requests' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('doesn’t apply to that kind of item')
  })

  it('searches the library', async () => {
    render(<Harness />)

    await userEvent.type(screen.getByRole('searchbox', { name: 'Search prompts' }), 'issue')

    expect(
      library()
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual([expect.stringContaining('Work on it')])

    await userEvent.clear(screen.getByRole('searchbox', { name: 'Search prompts' }))
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search prompts' }), 'zzz')

    expect(library().getByText('No prompt matches “zzz”.')).toBeInTheDocument()
  })

  it('folds a group away from its heading, which counts its prompts', async () => {
    render(<Harness />)

    const pulls = library().getByRole('button', { name: 'Pull requests, 3 prompts' })

    expect(pulls).toHaveAttribute('aria-expanded', 'true')
    expect(library().getByRole('button', { name: 'Issues, 1 prompt' })).toHaveAttribute('aria-expanded', 'true')

    await userEvent.click(pulls)

    expect(pulls).toHaveAttribute('aria-expanded', 'false')
    expect(library().queryByRole('button', { name: /Quick look/ })).not.toBeInTheDocument()
    expect(library().getByRole('button', { name: /Work on it/ })).toBeInTheDocument()
    // Folding the open prompt's group away leaves it open in the editor.
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')

    await userEvent.click(pulls)

    expect(pulls).toHaveAttribute('aria-expanded', 'true')
    expect(library().getByRole('button', { name: /Quick look/ })).toBeInTheDocument()
  })

  it('keeps the folded groups while the page is away, and opens a prompt in sight', async () => {
    const { rerender } = render(
      <Activity mode="visible">
        <Harness />
      </Activity>,
    )

    await userEvent.click(library().getByRole('button', { name: 'Pull requests, 3 prompts' }))

    rerender(
      <Activity mode="hidden">
        <Harness />
      </Activity>,
    )
    rerender(
      <Activity mode="visible">
        <Harness />
      </Activity>,
    )

    expect(library().getByRole('button', { name: 'Pull requests, 3 prompts' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )

    // Coming back from the replies opens the first prompt of a group left open.
    await userEvent.click(screen.getByRole('radio', { name: 'Review replies' }))
    await userEvent.click(screen.getByRole('radio', { name: 'Agent prompts' }))

    expect(library().getByRole('button', { name: 'Pull requests, 3 prompts' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
    expect(library().getByRole('button', { name: /Work on it/ })).toHaveAttribute('aria-current', 'true')
  })

  it('shows every group with a match open while searching, and counts the matches', async () => {
    render(<Harness />)
    await userEvent.click(library().getByRole('button', { name: 'Pull requests, 3 prompts' }))

    await userEvent.type(screen.getByRole('searchbox', { name: 'Search prompts' }), 'quick')

    expect(library().getByRole('heading', { name: 'Pull requests, 1 matching' })).toBeInTheDocument()
    expect(library().getByRole('button', { name: /Quick look/ })).toBeInTheDocument()
    expect(library().queryByRole('button', { name: /^Pull requests/ })).not.toBeInTheDocument()

    await userEvent.clear(screen.getByRole('searchbox', { name: 'Search prompts' }))

    expect(library().getByRole('button', { name: 'Pull requests, 3 prompts' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
  })

  it('marks a folded group that hides unsaved changes, and opens it once they are saved', async () => {
    render(<Harness />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: 'Pull requests, 3 prompts' }))

    await userEvent.type(screen.getByRole('textbox', { name: 'Nickname' }), '!')

    expect(library().getByRole('button', { name: 'Pull requests, 3 prompts, unsaved changes' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )

    await waitFor(() => {
      expect(lastCheck().input.nickname).toBe('Fix checks!')
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    expect(library().getByRole('button', { name: 'Pull requests, 3 prompts' })).toHaveAttribute('aria-expanded', 'true')
    expect(library().getByRole('button', { name: /Fix checks/ })).toHaveAttribute('aria-current', 'true')
  })

  it('previews with the items the prompt applies to', async () => {
    render(<Harness />)
    await waitForCheck()
    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))

    const preview = screen.getByRole('combobox', { name: 'Preview with' })
    expect(
      within(preview)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['A sample pull request', 'example-repo #7 · Add the widget cache'])
    expect(await screen.findByText(/Review pull request #7/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Issues' }))
    await waitFor(() => {
      expect([lastCheck().itemId, lastCheck().input.appliesTo]).toEqual([2, 'issue'])
    })

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Preview with' }), '0')
    await waitFor(() => {
      expect(platform.checkPrompt).toHaveBeenLastCalledWith(expect.objectContaining({ itemId: 0 }))
    })

    // A sample picked on purpose stays picked.
    await userEvent.click(screen.getByRole('radio', { name: 'Both' }))
    await waitFor(() => {
      expect([lastCheck().itemId, lastCheck().input.appliesTo]).toEqual([0, 'any'])
    })
  })

  it('inserts a variable from the cheat sheet', async () => {
    render(<Harness />)

    const sheet = within(screen.getByRole('complementary', { name: 'Variables' }))
    expect(sheet.getByRole('heading', { name: 'Variables' })).toBeInTheDocument()
    expect(await sheet.findByText(/Values are for #7\./)).toBeInTheDocument()

    const body = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Prompt text' })
    body.setSelectionRange(0, 0)

    await userEvent.click(sheet.getByRole('button', { name: /\{\{\.Number\}\}/ }))

    expect(body.value.startsWith('{{.Number}}')).toBe(true)
  })

  it('opens in Edit, and Preview shows the prompt filled in in the text’s place', async () => {
    render(<Harness />)
    await waitForCheck()

    const body = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Prompt text' })
    expect(screen.getByRole('radiogroup', { name: 'Show the prompt as' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(body).toBeVisible()
    expect(screen.getByText('for variables', { exact: false })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Filled-in prompt' })).not.toBeInTheDocument()

    await userEvent.type(body, ' Thanks!')
    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))

    expect(body).not.toBeVisible()
    expect(screen.getByText('As a launch sends it')).toBeInTheDocument()
    expect(
      within(screen.getByRole('region', { name: 'Filled-in prompt' })).getByText(/Review pull request #7/),
    ).toBeInTheDocument()
    // The problems list stays under the frame.
    expect(screen.getByText('No problems')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Edit' }))

    expect(screen.getByRole('textbox', { name: 'Prompt text' })).toBe(body)
    expect(body).toBeVisible()
    expect(body.value.endsWith(' Thanks!')).toBe(true)
    expect(screen.queryByRole('region', { name: 'Filled-in prompt' })).not.toBeInTheDocument()
  })

  it('switches between Edit and Preview with ⇧⌘P, even while typing', async () => {
    render(<Harness />)
    await waitForCheck()

    const body = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Prompt text' })
    await userEvent.click(body)
    const before = body.value

    await userEvent.keyboard('{Meta>}{Shift>}p{/Shift}{/Meta}')

    expect(screen.getByRole('radio', { name: 'Preview' })).toBeChecked()
    expect(body).not.toBeVisible()
    expect(screen.getByRole('region', { name: 'Filled-in prompt' })).toHaveFocus()

    await userEvent.keyboard('{Meta>}{Shift>}p{/Shift}{/Meta}')

    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(body).toBeVisible()
    expect(body).toHaveFocus()
    // The shortcut typed nothing.
    expect(body.value).toBe(before)
  })

  it('goes back to Edit to insert a variable while previewing', async () => {
    render(<Harness />)
    await waitForCheck()

    const body = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Prompt text' })
    body.setSelectionRange(0, 0)
    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    expect(body).not.toBeVisible()

    await userEvent.click(
      within(screen.getByRole('complementary', { name: 'Variables' })).getByRole('button', {
        name: /\{\{\.Number\}\}/,
      }),
    )

    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(body).toBeVisible()
    expect(body.value.startsWith('{{.Number}}')).toBe(true)

    // A syntax snippet goes in the same way.
    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    await userEvent.click(
      within(screen.getByRole('region', { name: 'Syntax' })).getByRole('button', { name: /\{\{\/\* note \*\/\}\}/ }),
    )

    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(body.value).toContain('{{/*  */}}')
  })

  it('keeps the view while moving between prompts, and opens a new one in Edit', async () => {
    render(<Harness />)
    await waitForCheck()

    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    await userEvent.click(library().getByRole('button', { name: /Quick look/ }))

    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Quick look')
    expect(screen.getByRole('radio', { name: 'Preview' })).toBeChecked()
    expect(screen.getByRole('combobox', { name: 'Preview with' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'New' }))

    expect(library().getByText('New prompt')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Edit' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Prompt text' })).toBeVisible()
  })

  it('shows a check that could not run', async () => {
    platform.checkPrompt.mockRejectedValue(new Error('database is locked'))
    render(<Harness />)

    expect(await screen.findByRole('alert')).toHaveTextContent('Could not check the prompt: database is locked')
  })

  it('offers to create a prompt when the library is empty', async () => {
    render(<Harness initial={[]} />)

    await userEvent.click(screen.getByRole('button', { name: 'New prompt' }))

    expect(screen.getByRole('button', { name: 'Create prompt' })).toBeInTheDocument()
  })

  it('offers to restore prompts when the library is empty', async () => {
    render(<Harness initial={[]} />)

    await userEvent.click(screen.getByRole('button', { name: 'Restore from a backup' }))

    expect(await screen.findByRole('heading', { name: 'Restore prompts from a backup' })).toBeInTheDocument()
  })

  it('exports the whole library, and one prompt', async () => {
    platform.chooseFileToSave.mockResolvedValue('/exports/all.json')
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))

    const asked = platform.chooseFileToSave.mock.lastCall?.[0]
    expect(asked?.filename).toMatch(new RegExp(`^${brand.name} prompts \\d{4}-\\d{2}-\\d{2}\\.json$`))
    expect(asked?.filters).toEqual([{ name: `${brand.name} prompts`, pattern: '*.json' }])
    expect(platform.exportPrompts).toHaveBeenCalledWith('/exports/all.json', [])
    expect(await screen.findByText(`Exported ${String(prompts().length)} prompts to “all.json”.`)).toBeInTheDocument()

    platform.exportPrompts.mockResolvedValue({ prompts: 9, replies: 4 })
    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))
    expect(await screen.findByText('Exported 9 prompts and 4 replies to “all.json”.')).toBeInTheDocument()

    platform.exportPrompts.mockResolvedValue({ prompts: 0, replies: 1 })
    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))
    expect(await screen.findByText('Exported 1 reply to “all.json”.')).toBeInTheDocument()
    platform.exportPrompts.mockResolvedValue({ prompts: 1, replies: 0 })

    platform.chooseFileToSave.mockResolvedValue('/exports/Fix checks.json')
    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix checks' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export…' }))

    expect(platform.chooseFileToSave).toHaveBeenLastCalledWith(expect.objectContaining({ filename: 'Fix checks.json' }))
    expect(platform.exportPrompts).toHaveBeenLastCalledWith('/exports/Fix checks.json', [3])
    expect(await screen.findByText('Exported 1 prompt to “Fix checks.json”.')).toBeInTheDocument()
  })

  it('writes nothing when the save dialog is cancelled', async () => {
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))

    await waitFor(() => {
      expect(platform.chooseFileToSave).toHaveBeenCalled()
    })
    expect(platform.exportPrompts).not.toHaveBeenCalled()
  })

  it('shows an export that failed', async () => {
    platform.chooseFileToSave.mockResolvedValue('/Volumes/gone/all.json')
    platform.exportPrompts.mockRejectedValue(new Error('the disk is gone'))
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('the disk is gone')
  })

  it('imports prompts from a file and opens the first one', async () => {
    platform.chooseFileToOpen.mockResolvedValue('/exports/shared.json')
    platform.previewPromptImport.mockResolvedValue(importPreview())
    platform.importPrompts.mockResolvedValue({ added: 1, replaced: 0, skipped: 0, defaults: 0, first: 9 })
    next = [...prompts(), prompt({ id: 9, nickname: 'Security', name: 'Look for security problems', appliesTo: 'any' })]
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Import from a file…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Import 1 prompt' }))

    expect(platform.chooseFileToOpen.mock.lastCall?.[0].filters).toEqual([
      { name: `${brand.name} prompts`, pattern: '*.json' },
      { name: `${brand.name} database`, pattern: '*.db' },
    ])
    expect(platform.previewPromptImport).toHaveBeenCalledWith({
      kind: 'file',
      path: '/exports/shared.json',
    })
    expect(await screen.findByText('Imported 1 prompt.')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Security')
  })

  it('restores prompts from a backup', async () => {
    platform.importPrompts.mockResolvedValue({ added: 1, replaced: 2, skipped: 1, defaults: 0, first: 1 })
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Restore from a backup…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Show prompts' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Restore 1 prompt' }))

    expect(await screen.findByText('Restored 3 prompts. One was already in your library.')).toBeInTheDocument()
  })

  it('says how many defaults an import changed', async () => {
    platform.importPrompts.mockResolvedValue({ added: 1, replaced: 0, skipped: 0, defaults: 2, first: 0 })
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Restore from a backup…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Show prompts' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Restore 1 prompt' }))

    expect(await screen.findByText('Restored 1 prompt. 2 defaults changed to the file’s.')).toBeInTheDocument()
  })

  it('keeps the open prompt after an import that brings in nothing new', async () => {
    platform.importPrompts.mockResolvedValue({ added: 0, replaced: 0, skipped: 2, defaults: 0, first: 0 })
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Restore from a backup…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Show prompts' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Restore 1 prompt' }))

    expect(await screen.findByText('Restored 0 prompts. 2 were already in your library.')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')
  })

  it('keeps the open prompt when the one an action names is not in the library', async () => {
    platform.importPrompts.mockResolvedValue({ added: 1, replaced: 0, skipped: 0, defaults: 0, first: 99 })
    next = prompts()
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Restore from a backup…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Show prompts' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Restore 1 prompt' }))

    expect(await screen.findByText('Restored 1 prompt.')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')
    expect(screen.getByRole('radio', { name: 'Agent prompts' })).toBeChecked()
  })

  it('cancels an import', async () => {
    platform.chooseFileToOpen.mockResolvedValue('/exports/shared.json')
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Import from a file…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(platform.importPrompts).not.toHaveBeenCalled()
  })

  it('says when the save dialog cannot open', async () => {
    platform.chooseFileToSave.mockRejectedValue(new Error('no window'))
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t open the save dialog: no window')
    expect(platform.exportPrompts).not.toHaveBeenCalled()
  })

  it('says when a file dialog cannot open', async () => {
    platform.chooseFileToOpen.mockRejectedValue(new Error('no window'))
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Import from a file…' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t open the file dialog: no window')
  })

  it('asks for unsaved changes to be dealt with before an import', async () => {
    render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Nickname' }), '!')
    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))

    expect(screen.getByRole('menuitem', { name: 'Import from a file…' })).toBeDisabled()
    expect(screen.getByRole('menuitem', { name: 'Restore from a backup…' })).toBeDisabled()
    expect(screen.getByRole('menuitem', { name: 'Export all prompts and replies…' })).toBeEnabled()
  })
})

describe('PromptsView prompts for repositories', () => {
  // repoPrompts are the starters for repositories, which the Deps page's upgrades launch:
  // one within the dependencies' majors and one across them, each in a worktree and out of
  // plan mode, and neither a default anywhere, since nothing is a repository's default.
  function repoPrompts(): Prompt[] {
    const usage = {
      defaults: [],
      slots: [],
      orgs: [],
      repos: [],
      slotPlaces: [],
      kinds: [],
      replies: [],
      alerts: [],
      routines: [],
    }

    return [
      prompt({
        id: 31,
        name: 'Upgrade dependencies',
        nickname: 'Upgrade deps',
        appliesTo: 'repo',
        body: 'Upgrade the dependencies of {{.Repo}}.\n',
        planMode: false,
        worktree: true,
        starterKey: 'deps-minor',
        usage,
      }),
      prompt({
        id: 32,
        name: 'Upgrade dependencies, majors too',
        nickname: 'Upgrade majors too',
        appliesTo: 'repo',
        body: 'Upgrade the dependencies of {{.Repo}}, majors too.\n',
        planMode: false,
        worktree: true,
        starterKey: 'deps-major',
        usage,
      }),
    ]
  }

  it('lists them in a group of their own, after the prompts for both', () => {
    render(<Harness initial={[...prompts(), ...repoPrompts()]} />)

    expect(
      library()
        .getAllByRole('region')
        .map((r) => r.getAttribute('aria-label')),
    ).toEqual(['Pull requests', 'Issues', 'Both', 'Repositories'])
    expect(library().getByRole('button', { name: 'Repositories, 2 prompts' })).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(library().getByRole('region', { name: 'Repositories' }))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual([expect.stringContaining('Upgrade deps'), expect.stringContaining('Upgrade majors too')])
  })

  it('opens one with the sample repository to preview it with, and no default to make it', async () => {
    render(<Harness initial={[...prompts(), ...repoPrompts()]} />)
    await waitForCheck()

    await userEvent.click(library().getByRole('button', { name: /Upgrade deps/ }))

    expect(
      within(screen.getByRole('radiogroup', { name: 'What the prompt is for' }))
        .getAllByRole('radio')
        .map((r) => r.parentElement?.textContent),
    ).toEqual(['Pull requests', 'Issues', 'Both', 'Repositories'])
    expect(screen.getByRole('radio', { name: 'Repositories' })).toBeChecked()
    // No inbox item is a repository, so the check asks for the sample.
    await waitFor(() => {
      expect(lastCheck()).toEqual(expect.objectContaining({ id: 31, itemId: 0 }))
    })
    expect(lastCheck().input.appliesTo).toBe('repo')

    const sheet = within(screen.getByRole('complementary', { name: 'Variables' }))
    expect(sheet.getByText(/Values are for the sample repository\./)).toBeInTheDocument()
    expect(within(sheet.getByRole('region', { name: 'Item' })).getAllByText('Item only')).toHaveLength(4)

    await userEvent.click(screen.getByRole('button', { name: /Launch settings/ }))
    expect(
      screen.getByText(/A launch for a repository always starts in a new worktree of its own\./),
    ).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    expect(
      within(screen.getByRole('combobox', { name: 'Preview with' }))
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['A sample repository'])
    expect(screen.getByRole('checkbox', { name: 'In a worktree' })).toBeChecked()
    expect(screen.queryByRole('checkbox', { name: /At the PR/ })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Upgrade deps' }))
    expect(screen.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Duplicate', 'Export…', 'Delete…'])
  })

  it('makes a prompt one for repositories, previewing it with the sample repository from then on', async () => {
    render(<Harness />)
    await waitForCheck()
    expect(lastCheck().itemId).toBe(1)

    await userEvent.click(screen.getByRole('radio', { name: 'Repositories' }))

    await waitFor(() => {
      expect([lastCheck().itemId, lastCheck().input.appliesTo]).toEqual([0, 'repo'])
    })
    expect(screen.getByRole('complementary', { name: 'Variables' })).toHaveTextContent(
      'Values are for the sample repository.',
    )

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.updatePrompt).toHaveBeenCalledWith(3, expect.objectContaining({ appliesTo: 'repo' }))
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
  })

  it('shows why a prompt a routine runs can’t be for repositories', async () => {
    const refusal =
      'It’s used by the routine “Fix security”, and a routine runs its prompts on pull requests and issues, so it can’t be for repositories.'
    platform.checkPrompt.mockImplementation((req) =>
      Promise.resolve(
        req.input.appliesTo === 'repo'
          ? checkResult({ fields: [{ field: 'appliesTo', message: refusal }] })
          : checkResult(),
      ),
    )
    render(<Harness />)
    await waitForCheck()

    await userEvent.click(screen.getByRole('radio', { name: 'Repositories' }))

    expect(await screen.findByText(refusal)).toBeInTheDocument()
    expect(screen.getByText('Fix 1 problem to save.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })
})

describe('PromptsView prompts for security alerts', () => {
  // alertPrompts are the starters for security alerts, a Dependabot alert's fix and a
  // leaked secret's, each in a worktree and out of plan mode.
  function alertPrompts(): Prompt[] {
    const usage = { defaults: [], slots: [], orgs: [], repos: [], slotPlaces: [], kinds: [], replies: [], routines: [] }

    return [
      prompt({
        id: 41,
        name: 'Fix a Dependabot security alert',
        nickname: 'Fix security alert',
        appliesTo: 'alert',
        alertKinds: ['dependabot'],
        body: 'Fix {{.Advisory}} in {{.Repo}}.\n',
        planMode: false,
        worktree: true,
        starterKey: 'fix-security-alert',
        usage: { ...usage, alerts: ['dependabot'] },
      }),
      prompt({
        id: 42,
        name: 'Remove a leaked secret',
        nickname: 'Remove leaked secret',
        appliesTo: 'alert',
        alertKinds: ['secret-scanning'],
        body: 'Remove the {{.SecretType}} from {{.Repo}}.\n',
        planMode: false,
        worktree: true,
        starterKey: 'remove-leaked-secret',
        usage: { ...usage, alerts: [] },
      }),
    ]
  }

  it('lists them in a group of their own, last, the default marked', () => {
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)

    expect(
      library()
        .getAllByRole('region')
        .map((r) => r.getAttribute('aria-label')),
    ).toEqual(['Pull requests', 'Issues', 'Both', 'Security alerts'])
    expect(library().getByRole('button', { name: 'Security alerts, 2 prompts' })).toBeInTheDocument()
  })

  it('offers Security alerts only while the Security tab is on, or for a prompt that already is one', async () => {
    const { unmount } = render(<Harness />)
    await waitForCheck()

    expect(screen.queryByRole('radio', { name: 'Security alerts' })).not.toBeInTheDocument()
    expect(
      within(screen.getByRole('complementary', { name: 'Variables' })).queryByRole('region', {
        name: 'Security alert',
      }),
    ).not.toBeInTheDocument()
    unmount()

    render(<Harness initial={[...prompts(), ...alertPrompts()]} />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    expect(screen.getByRole('radio', { name: 'Security alerts' })).toBeChecked()
  })

  it('makes a prompt one for security alerts, covering every kind until some are unticked', async () => {
    render(<Harness securityOn />)
    await waitForCheck()

    await userEvent.click(screen.getByRole('radio', { name: 'Security alerts' }))

    const kinds = screen.getByRole('group', { name: 'Alerts' })
    expect(
      within(kinds)
        .getAllByRole('checkbox')
        .map((c) => [c.parentElement?.textContent, (c as HTMLInputElement).checked]),
    ).toEqual([
      ['Dependabot', true],
      ['Code scanning', true],
      ['Leaked secrets', true],
    ])
    await waitFor(() => {
      expect(lastCheck().input).toEqual(
        expect.objectContaining({ appliesTo: 'alert', alertKinds: ['dependabot', 'code-scanning', 'secret-scanning'] }),
      )
    })
    expect(lastCheck()).toEqual(expect.objectContaining({ itemId: 0 }))

    await userEvent.click(within(kinds).getByRole('checkbox', { name: 'Code scanning' }))
    await waitFor(() => {
      expect(lastCheck().input.alertKinds).toEqual(['dependabot', 'secret-scanning'])
    })

    await userEvent.click(screen.getByRole('button', { name: /Launch settings/ }))
    expect(screen.getByText(/A fix of a security alert launches for its repository/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(platform.updatePrompt).toHaveBeenCalledWith(
      3,
      expect.objectContaining({ appliesTo: 'alert', alertKinds: ['dependabot', 'secret-scanning'] }),
    )
  })

  it('shows why the kinds of alert are refused', async () => {
    const refusal =
      'Choose the kinds of alert it’s for: Dependabot alerts, code scanning alerts, leaked secrets, or more than one.'
    platform.checkPrompt.mockImplementation((req) =>
      Promise.resolve(
        req.input.appliesTo === 'alert' && (req.input.alertKinds ?? []).length === 0
          ? checkResult({ fields: [{ field: 'alertKinds', message: refusal }] })
          : checkResult(),
      ),
    )
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    await userEvent.click(screen.getByRole('checkbox', { name: 'Dependabot' }))

    expect(await screen.findByText(refusal)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('previews with an open alert it covers, or a sample one', async () => {
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    // The Dependabot alert is offered, and the code scanning one, which it doesn't cover, isn't.
    await waitFor(() => {
      expect(lastCheck()).toEqual(
        expect.objectContaining({ id: 41, itemId: 0, alertKey: 'dependabot:acme-org/example-repo#7' }),
      )
    })
    expect(platform.securityCardsIn).toHaveBeenCalledWith('fix', '')

    const sheet = within(screen.getByRole('complementary', { name: 'Variables' }))
    expect(sheet.getByText(/Values are for example-repo #7/)).toBeInTheDocument()
    const alerts = within(sheet.getByRole('region', { name: 'Security alert' }))
    expect(alerts.getByTitle('Insert {{.Package}}')).not.toHaveClass('opacity-60')
    expect(alerts.getByTitle('Insert {{.Rule}}')).toHaveClass('opacity-60')
    expect(alerts.getByTitle('Insert {{.Rule}}')).toHaveTextContent('Code scanning')

    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    const pick = screen.getByRole('combobox', { name: 'Preview with' })
    expect(
      within(pick)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['A sample alert', 'example-repo #7 · golang.org/x/net: Excessive memory use in an HTTP/2 server'])

    await userEvent.selectOptions(pick, '')
    await waitFor(() => {
      expect(lastCheck().alertKey).toBe('')
    })
  })

  it('previews with an open alert while the tab shows repositories, never changing its lens', async () => {
    platform.securityCards.mockResolvedValue(securityRepoView())
    platform.securityCardsIn.mockImplementation((lens) =>
      Promise.resolve(
        lens === 'fix' ? { version: 'v1', view: securityView() } : { version: 'v2', view: securityRepoView() },
      ),
    )
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    await waitFor(() => {
      expect(lastCheck()).toEqual(expect.objectContaining({ id: 41, alertKey: 'dependabot:acme-org/example-repo#7' }))
    })
    expect(platform.securityCardsIn).toHaveBeenCalledWith('fix', '')
    expect(platform.setSecurityLens).not.toHaveBeenCalled()
  })

  it('previews with a sample alert while the Security tab is off', async () => {
    render(<Harness initial={[...prompts(), ...alertPrompts()]} />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Remove leaked secret/ }))

    await waitFor(() => {
      expect(lastCheck()).toEqual(expect.objectContaining({ id: 42, alertKey: '' }))
    })
    expect(platform.securityCardsIn).not.toHaveBeenCalled()
    expect(screen.getByRole('complementary', { name: 'Variables' })).toHaveTextContent(
      'Values are for the sample alert.',
    )
  })

  it('says a prompt is a kind of alert’s default, and that deleting it hands the kind on', async () => {
    next = [...prompts(), ...alertPrompts().filter((p) => p.id !== 41)]
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    const used = screen.getByText('App default for Dependabot alerts')
    expect(used).toHaveAttribute('title', 'App default for Dependabot alerts')
    expect(used.querySelector('svg')).not.toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Fix security alert' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: 'Delete “Fix security alert”?' }))
    expect(
      dialog.getByText(
        'It’s a starter prompt, and it won’t be added back. It stops being the default for Dependabot alerts; ' +
          'another prompt that covers them takes its place, if there is one.',
      ),
    ).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Delete prompt' }))

    expect(platform.deletePrompt).toHaveBeenCalledWith(41)
    expect(await screen.findByText('Deleted “Fix security alert”.')).toBeInTheDocument()
  })

  it('says a prompt that is no kind of alert’s default is not a default anywhere', async () => {
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Remove leaked secret/ }))

    expect(screen.getByText('Not a default anywhere')).toBeInTheDocument()
  })

  it('shows why a default alert prompt can’t stop being one for alerts', async () => {
    const refusal =
      'It’s the default for Dependabot alerts, so it has to stay a prompt for security alerts. Choose another default for them in Settings → Launching first.'
    platform.checkPrompt.mockImplementation((req) =>
      Promise.resolve(
        req.input.appliesTo === 'alert'
          ? checkResult()
          : checkResult({ fields: [{ field: 'appliesTo', message: refusal }] }),
      ),
    )
    render(<Harness initial={[...prompts(), ...alertPrompts()]} securityOn />)
    await waitForCheck()
    await userEvent.click(library().getByRole('button', { name: /Fix security alert/ }))

    await userEvent.click(screen.getByRole('radio', { name: 'Pull requests' }))

    expect(await screen.findByText(refusal)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })
})

describe('PromptsView review replies', () => {
  // replyLibrary returns the replies part of the library.
  function replyLibrary() {
    return within(screen.getByRole('navigation', { name: 'Review replies' }))
  }

  // showReplies switches the library to the review replies.
  async function showReplies() {
    await userEvent.click(screen.getByRole('radio', { name: 'Review replies' }))
  }

  // menuOf opens the ⋯ menu of the open prompt and lists its items.
  async function menuOf(nickname: string): Promise<(string | null)[]> {
    await userEvent.click(screen.getByRole('button', { name: `More actions for ${nickname}` }))

    return screen.getAllByRole('menuitem').map((m) => m.textContent)
  }

  // editor is the editor's half of the page.
  function editor() {
    return within(screen.getByRole('region', { name: 'Prompt editor' }))
  }

  it('switches to the replies, grouped by review, each marked with the defaults it is', async () => {
    const [lgtm, updateOk, needsChanges, question] = replyPrompts()
    render(
      <Harness
        initialReplies={[
          replyPrompt({ ...lgtm }),
          replyPrompt({ ...updateOk }),
          replyPrompt({
            ...needsChanges,
            usage: {
              defaults: [],
              slots: [],
              orgs: [],
              repos: [],
              slotPlaces: [],
              kinds: [],
              replies: ['request_changes'],
              alerts: [],
              routines: [],
            },
          }),
          replyPrompt({
            ...question,
            usage: {
              defaults: [],
              slots: [],
              orgs: [],
              repos: [],
              slotPlaces: [],
              kinds: [],
              replies: ['comment'],
              alerts: [],
              routines: [],
            },
          }),
        ]}
      />,
    )

    expect(screen.getByRole('radiogroup', { name: 'Kind of prompt' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Agent prompts' })).toBeChecked()

    await showReplies()

    expect(screen.getByRole('radio', { name: 'Review replies' })).toBeChecked()
    expect(screen.queryByRole('navigation', { name: 'Prompts' })).not.toBeInTheDocument()
    expect(
      within(replyLibrary().getByRole('region', { name: 'Approvals' }))
        .getAllByRole('listitem')
        .map((b) => b.textContent),
    ).toEqual([expect.stringContaining('LGTM'), expect.stringContaining('Update OK')])
    expect(replyLibrary().getByRole('button', { name: /LGTM/ })).toHaveTextContent('Default for approvals')
    // The row's tooltip holds its nickname and name whole, which the row may cut short.
    expect(replyLibrary().getByRole('button', { name: /LGTM/ })).toHaveAttribute(
      'title',
      'LGTM\nApprove with thanks\nDefault for approvals',
    )
    expect(replyLibrary().getByRole('button', { name: /Update OK/ })).toHaveTextContent('Default for bots')
    expect(replyLibrary().getByRole('region', { name: 'Requests for changes' })).toHaveTextContent(
      'Needs changesAsk for changesDefault for changes',
    )
    expect(replyLibrary().getByRole('region', { name: 'Comments' })).toHaveTextContent(
      'QuestionAsk a questionDefault for comments',
    )
    expect(replyLibrary().getByRole('button', { name: /LGTM/ })).toHaveAttribute('aria-current', 'true')

    await userEvent.click(screen.getByRole('radio', { name: 'Agent prompts' }))

    expect(library().getByRole('button', { name: /Fix checks/ })).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')
  })

  it('edits a reply with its action in place of what it is for, and no launch settings', async () => {
    render(<Harness />)
    await showReplies()

    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Approve with thanks')
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveAccessibleDescription(
      'Shown when you pick a reply.',
    )
    expect(
      within(screen.getByRole('radiogroup', { name: 'Action' }))
        .getAllByRole('radio')
        .map((r) => r.parentElement?.textContent),
    ).toEqual(['Approve', 'Request changes', 'Comment'])
    expect(screen.getByRole('radio', { name: 'Approve' })).toBeChecked()
    expect(screen.queryByRole('radiogroup', { name: 'What the prompt is for' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Launch settings/ })).not.toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Reply text' })).toHaveValue('Looks good to me. Thanks, @{{.Author}}!\n')
    expect(screen.getByText('Starter reply')).toBeInTheDocument()
    expect(editor().getByText('Default for approvals')).toBeInTheDocument()

    await userEvent.click(replyLibrary().getByRole('button', { name: /Needs changes/ }))

    expect(screen.getByRole('radio', { name: 'Request changes' })).toBeChecked()
    expect(editor().getByText('Not a default')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Comment' }))

    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    await waitFor(() => {
      expect(lastCheck().input.replyAction).toBe('comment')
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.updatePrompt).toHaveBeenCalledWith(
      23,
      expect.objectContaining({ purpose: 'reply', replyAction: 'comment', nickname: 'Needs changes' }),
    )
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
  })

  it('asks what a comment reply is for, which an approval never is', async () => {
    render(
      <Harness
        initialReplies={replyPrompts().map((p) =>
          p.nickname === 'Question' ? { ...p, appliesTo: 'any' as const } : p,
        )}
      />,
    )
    await showReplies()

    expect(screen.queryByRole('radiogroup', { name: 'What the reply is for' }), 'an approval').not.toBeInTheDocument()
    expect(replyLibrary().getByRole('button', { name: /Question/ })).toHaveTextContent('For pull requests and issues')
    expect(replyLibrary().getByRole('button', { name: /LGTM/ })).not.toHaveTextContent(/For /)

    await userEvent.click(replyLibrary().getByRole('button', { name: /Question/ }))
    expect(screen.getByRole('radio', { name: 'Both' })).toBeChecked()
    // A reply is the text of a comment on an item, never a repository's.
    expect(
      within(screen.getByRole('radiogroup', { name: 'What the reply is for' }))
        .getAllByRole('radio')
        .map((r) => r.parentElement?.textContent),
    ).toEqual(['Pull requests', 'Issues', 'Both'])

    await userEvent.click(screen.getByRole('radio', { name: 'Issues' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(platform.updatePrompt).toHaveBeenCalledWith(
      24,
      expect.objectContaining({ purpose: 'reply', replyAction: 'comment', appliesTo: 'issue' }),
    )
    expect(await screen.findByText('Saved.')).toBeInTheDocument()

    // An approval is a review of a pull request, so it leaves what the reply was for behind.
    await userEvent.click(screen.getByRole('radio', { name: 'Approve' }))
    expect(screen.queryByRole('radiogroup', { name: 'What the reply is for' })).not.toBeInTheDocument()
    await waitFor(() => {
      expect(lastCheck().input).toEqual(expect.objectContaining({ replyAction: 'approve', appliesTo: 'pr' }))
    })
  })

  it('shows why a reply’s action is refused', async () => {
    platform.checkPrompt.mockResolvedValue(
      checkResult({
        fields: [
          {
            field: 'replyAction',
            message: 'It’s the default for approvals, so it has to stay a reply for that review.',
          },
        ],
      }),
    )
    render(<Harness />)
    await showReplies()

    await userEvent.click(screen.getByRole('radio', { name: 'Comment' }))

    expect(
      await screen.findByText('It’s the default for approvals, so it has to stay a reply for that review.'),
    ).toBeInTheDocument()
    expect(screen.getByText('Fix 1 problem to save.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('previews a reply with a pull request, and no session', async () => {
    render(<Harness />)
    await showReplies()
    await waitFor(() => {
      expect(lastCheck().input.purpose).toBe('reply')
    })
    await userEvent.click(screen.getByRole('radio', { name: 'Preview' }))
    expect(screen.getByRole('radiogroup', { name: 'Show the reply as' })).toBeInTheDocument()
    expect(screen.getByText('As the review sheet fills it in')).toBeInTheDocument()

    expect(lastCheck()).toEqual(expect.objectContaining({ id: 21, itemId: 1, inWorktree: false, atPrHead: false }))
    expect(
      within(screen.getByRole('combobox', { name: 'Preview with' }))
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['A sample pull request', 'example-repo #7 · Add the widget cache'])
    expect(screen.queryByRole('checkbox', { name: 'In a worktree' })).not.toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: /At the PR/ })).not.toBeInTheDocument()
    expect(await screen.findByText(/Review pull request #7/)).toBeInTheDocument()

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Preview with' }), '0')
    await waitFor(() => {
      expect(lastCheck().itemId).toBe(0)
    })
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Preview with' }), '1')
    await waitFor(() => {
      expect(lastCheck().itemId).toBe(1)
    })
  })

  it('creates a new reply, an approval thanking the author until changed', async () => {
    nextReplies = [
      ...replyPrompts(),
      replyPrompt({ id: 9, name: 'Thank a first-time contributor', nickname: 'Welcome' }),
    ]
    render(<Harness />)
    await showReplies()

    await userEvent.click(screen.getByRole('button', { name: 'New reply' }))

    expect(replyLibrary().getByText('New reply')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('')
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveAttribute(
      'placeholder',
      'Name this reply, such as “Approve with thanks”',
    )
    expect(screen.getByRole('textbox', { name: 'Reply text' })).toHaveValue('Thanks, @{{.Author}}!\n')
    expect(screen.getByRole('radio', { name: 'Approve' })).toBeChecked()

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), 'Thank a first-time contributor')
    await userEvent.type(screen.getByRole('textbox', { name: 'Nickname' }), 'Welcome')
    await waitFor(() => {
      expect(lastCheck()).toEqual(expect.objectContaining({ id: 0 }))
    })
    await userEvent.click(screen.getByRole('button', { name: 'Create reply' }))

    expect(platform.createPrompt).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Thank a first-time contributor',
        nickname: 'Welcome',
        purpose: 'reply',
        replyAction: 'approve',
        body: 'Thanks, @{{.Author}}!\n',
      }),
    )
    expect(await screen.findByText('Reply created.')).toBeInTheDocument()
    expect(replyLibrary().getByRole('button', { name: /Welcome/ })).toHaveAttribute('aria-current', 'true')
  })

  it('asks before leaving a new reply, and points at its empty fields only once edited', async () => {
    platform.checkPrompt.mockResolvedValue(
      checkResult({
        fields: [
          { field: 'name', message: 'Give the prompt a title.' },
          { field: 'nickname', message: 'Give the prompt a nickname for the launch menu.' },
        ],
      }),
    )
    render(<Harness />)
    await showReplies()

    await userEvent.click(screen.getByRole('button', { name: 'New reply' }))

    expect(await screen.findByText('Give the reply a title and a nickname to create it.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Comment' }))
    await userEvent.click(replyLibrary().getByRole('button', { name: /Question/ }))

    const dialog = within(screen.getByRole('dialog', { name: 'Discard your changes?' }))
    expect(dialog.getByText('The new reply hasn’t been created yet.')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Discard changes' }))

    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Question')
  })

  it('asks before switching parts of the library with unsaved changes', async () => {
    render(<Harness />)

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' draft')
    await showReplies()

    const dialog = within(screen.getByRole('dialog', { name: 'Discard your changes?' }))
    expect(dialog.getByText('“Fix checks” has changes that aren’t saved.')).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Keep editing' }))

    expect(screen.getByRole('radio', { name: 'Agent prompts' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Fix a pull request’s failing checks draft')

    await showReplies()
    await userEvent.click(screen.getByRole('button', { name: 'Discard changes' }))

    expect(screen.getByRole('radio', { name: 'Review replies' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('LGTM')
  })

  it('offers only the defaults for a reply’s own review, and makes it one', async () => {
    render(<Harness />)
    await showReplies()

    expect(await menuOf('LGTM')).toEqual([
      'Make the default for approvals on bot pull requests',
      'Make the default for approvals of pull requests you fixed',
      'Duplicate',
      'Export…',
      'Delete…',
    ])

    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for approvals on bot pull requests' }))

    expect(platform.setReplyDefault).toHaveBeenCalledWith('approve_bots', 21)
    expect(await screen.findByText('“LGTM” is now the default for approvals on bot pull requests.')).toBeInTheDocument()

    await userEvent.click(replyLibrary().getByRole('button', { name: /Needs changes/ }))

    expect(await menuOf('Needs changes')).toEqual([
      'Make the default for requests for changes',
      'Duplicate',
      'Export…',
      'Delete…',
    ])

    await userEvent.keyboard('{Escape}')
    await userEvent.click(replyLibrary().getByRole('button', { name: /Question/ }))

    expect((await menuOf('Question')).slice(0, 2)).toEqual([
      'Make the default for comments',
      'Make the default for nudges',
    ])

    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for comments' }))

    expect(platform.setReplyDefault).toHaveBeenLastCalledWith('comment', 24)

    await menuOf('Question')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for nudges' }))

    expect(platform.setReplyDefault).toHaveBeenLastCalledWith('nudge', 24)
    expect(await screen.findByText('“Question” is now the default for nudges.')).toBeInTheDocument()
  })

  it('offers both approval defaults to an approval that is neither', async () => {
    render(<Harness initialReplies={[replyPrompt({ usage: { ...replyPrompt().usage, replies: [] } })]} />)
    await showReplies()

    expect((await menuOf('LGTM')).slice(0, 2)).toEqual([
      'Make the default for approvals',
      'Make the default for approvals on bot pull requests',
    ])

    await userEvent.click(screen.getByRole('menuitem', { name: 'Make the default for approvals' }))

    expect(platform.setReplyDefault).toHaveBeenCalledWith('approve', 21)
  })

  it('deletes a reply that is a default, saying it stops being one', async () => {
    nextReplies = replyPrompts().filter((p) => p.id !== 21)
    render(<Harness />)
    await showReplies()

    await menuOf('LGTM')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    const dialog = within(screen.getByRole('dialog', { name: 'Delete “LGTM”?' }))
    expect(
      dialog.getByText('It’s a starter reply, and it won’t be added back. It stops being the default for approvals.'),
    ).toBeInTheDocument()

    await userEvent.click(dialog.getByRole('button', { name: 'Delete reply' }))

    expect(platform.deletePrompt).toHaveBeenCalledWith(21)
    expect(await screen.findByText('Deleted “LGTM”.')).toBeInTheDocument()
    expect(replyLibrary().getByRole('button', { name: /Update OK/ })).toHaveAttribute('aria-current', 'true')
  })

  it('shows no reply once the last one is deleted, and offers a new one', async () => {
    const [, , , question] = replyPrompts()
    nextReplies = []
    render(<Harness initialReplies={question === undefined ? [] : [question]} />)
    await showReplies()

    await menuOf('Question')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }))

    expect(screen.getByText('This can’t be undone.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Delete reply' }))

    expect(await editor().findByText('No replies yet.')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Title' })).not.toBeInTheDocument()

    await userEvent.click(editor().getByRole('button', { name: 'New reply' }))

    expect(screen.getByRole('button', { name: 'Create reply' })).toBeInTheDocument()
  })

  it('resets a changed starter reply', async () => {
    render(<Harness initialReplies={[replyPrompt({ modified: true })]} />)
    await showReplies()

    expect(screen.getByText('Starter reply · changed')).toBeInTheDocument()

    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), '!')
    await menuOf('LGTM')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Reset to original' }))

    expect(
      screen.getByText(
        'Its title, text, and action go back to how the app ships them. Your unsaved changes are discarded too.',
      ),
    ).toBeInTheDocument()

    nextReplies = [replyPrompt()]
    await userEvent.click(screen.getByRole('button', { name: 'Reset to original' }))

    expect(platform.resetPrompt).toHaveBeenCalledWith(21)
    expect(await screen.findByText('Reset “LGTM” to its original text and action.')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Approve with thanks')
    expect(screen.getByText('Starter reply')).toBeInTheDocument()
  })

  it('searches the replies', async () => {
    render(<Harness />)
    await showReplies()

    await userEvent.type(screen.getByRole('searchbox', { name: 'Search replies' }), 'dependency')

    expect(
      replyLibrary()
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual([expect.stringContaining('Update OK')])

    await userEvent.clear(screen.getByRole('searchbox', { name: 'Search replies' }))
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search replies' }), 'zzz')

    expect(replyLibrary().getByText('No reply matches “zzz”.')).toBeInTheDocument()
  })

  it('opens an imported reply in the replies', async () => {
    platform.chooseFileToOpen.mockResolvedValue('/exports/replies.json')
    platform.importPrompts.mockResolvedValue({ added: 1, replaced: 0, skipped: 0, defaults: 0, first: 9 })
    nextReplies = [...replyPrompts(), replyPrompt({ id: 9, nickname: 'Ship it', name: 'Approve and say so' })]
    render(<Harness />)

    await userEvent.click(screen.getByRole('button', { name: 'Import and export prompts' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Import from a file…' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Import 1 prompt' }))

    expect(await screen.findByText('Imported 1 prompt.')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Review replies' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Ship it')
  })

  it('shows no replies when the page is given none, and cancels a new one back to none', async () => {
    render(
      <PromptsView
        agents={agents()}
        prompts={prompts()}
        replies={[]}
        defaults={defaultPrompts()}
        variables={variables()}
        items={[item()]}
        onChanged={() => Promise.resolve()}
      />,
    )
    await showReplies()

    expect(editor().getByText('No replies yet.')).toBeInTheDocument()

    await userEvent.click(editor().getByRole('button', { name: 'New reply' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(editor().getByText('No replies yet.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'Agent prompts' }))

    expect(screen.getByRole('textbox', { name: 'Nickname' })).toHaveValue('Fix checks')
  })
})

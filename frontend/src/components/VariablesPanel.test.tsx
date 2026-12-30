import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { variables } from '../test/fixtures'
import { VariablesPanel, type VariablesPanelProps } from './VariablesPanel'

function props(overrides: Partial<VariablesPanelProps> = {}): VariablesPanelProps {
  return {
    variables: variables(),
    values: { Title: 'Add the widget cache', Number: '7', URL: '' },
    valuesFor: '#7',
    appliesTo: 'pr',
    onInsertVariable: vi.fn(),
    onInsertText: vi.fn(),
    ...overrides,
  }
}

describe('VariablesPanel', () => {
  it('lists the variables by group with their values for the preview item', () => {
    render(<VariablesPanel {...props()} />)

    const item = within(screen.getByRole('region', { name: 'Item' }))
    const title = item.getByRole('button', { name: /\{\{\.Title\}\}/ })

    expect(title).toHaveTextContent('The title, cut to 200 characters')
    expect(title).toHaveTextContent('Add the widget cache')
    expect(item.getByRole('button', { name: /\{\{\.URL\}\}/ })).toHaveTextContent('empty')
    expect(screen.getByRole('region', { name: 'Pull request' })).toHaveTextContent('PR only')
    expect(screen.getByText(/Values are for #7/)).toBeInTheDocument()
  })

  it('lists a failed run’s variables last, dimmed in a prompt no failed run launches', () => {
    const runURL = {
      name: 'RunURL',
      group: 'Failed run',
      type: 'text',
      description: 'The run’s page on GitHub',
      prOnly: false,
      itemOnly: false,
      alertOnly: false,
      runOnly: true,
      alertKinds: [],
    }
    const { rerender } = render(<VariablesPanel {...props({ variables: [...variables(), runURL] })} />)
    const shown = () => within(screen.getByRole('region', { name: 'Failed run' })).getByRole('button')

    expect(shown()).toHaveTextContent('Failed runs')
    expect(shown()).toHaveClass('opacity-60')

    rerender(<VariablesPanel {...props({ variables: [...variables(), runURL], appliesTo: 'repo' })} />)
    expect(shown()).not.toHaveClass('opacity-60')
  })

  it('lists Autopilot’s variables in a group of their own, after the session’s', () => {
    render(
      <VariablesPanel
        {...props({
          variables: [
            ...variables(),
            {
              name: 'Routine',
              group: 'Autopilot',
              type: 'text',
              description: 'The routine that started the run, or empty for a click',
              prOnly: false,
              itemOnly: true,
              alertOnly: false,
              runOnly: false,
              alertKinds: [],
            },
            {
              name: 'Unattended',
              group: 'Autopilot',
              type: 'yes/no',
              description: 'Autopilot started the run, with no one watching',
              prOnly: false,
              itemOnly: true,
              alertOnly: false,
              runOnly: false,
              alertKinds: [],
            },
          ],
        })}
      />,
    )

    const regions = screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))
    expect(regions).toEqual(['Item', 'Repository', 'Pull request', 'Session', 'Autopilot', 'Syntax'])

    const autopilot = within(screen.getByRole('region', { name: 'Autopilot' }))
    expect(autopilot.getByRole('button', { name: /\{\{\.Routine\}\}/ })).toBeInTheDocument()
    expect(autopilot.getByRole('button', { name: /\{\{\.Unattended\}\}/ })).toHaveTextContent(
      'Autopilot started the run, with no one watching',
    )
  })

  it('inserts a variable or a snippet on click', async () => {
    const onInsertVariable = vi.fn()
    const onInsertText = vi.fn()
    render(<VariablesPanel {...props({ onInsertVariable, onInsertText })} />)

    await userEvent.click(screen.getByRole('button', { name: /\{\{\.Number\}\}/ }))
    expect(onInsertVariable).toHaveBeenCalledWith('Number')

    const syntax = within(screen.getByRole('region', { name: 'Syntax' }))
    await userEvent.click(syntax.getByRole('button', { name: /Text only when a value is set/ }))
    expect(onInsertText).toHaveBeenCalledWith('{{if .InWorktree}}\n\n{{end}}')

    await userEvent.click(syntax.getByRole('button', { name: /into a command as one word/ }))
    expect(onInsertText).toHaveBeenCalledWith('{{shellquote .Branch}}')
  })

  it('searches names and descriptions', async () => {
    render(<VariablesPanel {...props()} />)

    await userEvent.type(screen.getByRole('searchbox', { name: 'Search variables' }), 'worktree')

    expect(screen.getAllByRole('button').map((b) => b.title)).toEqual(['Insert {{.InWorktree}}'])
    expect(screen.queryByRole('region', { name: 'Syntax' })).not.toBeInTheDocument()

    await userEvent.clear(screen.getByRole('searchbox', { name: 'Search variables' }))
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search variables' }), 'zzz')

    expect(screen.getByText('No variable matches “zzz”.')).toBeInTheDocument()
  })

  it('dims pull request variables for an issue prompt, and waits for values', () => {
    render(<VariablesPanel {...props({ appliesTo: 'issue', values: null })} />)

    const pr = within(screen.getByRole('region', { name: 'Pull request' }))
    const item = within(screen.getByRole('region', { name: 'Item' }))

    expect(pr.getByRole('button', { name: /\{\{\.Branch\}\}/ })).toHaveClass('opacity-60')
    expect(item.getByRole('button', { name: /\{\{\.Title\}\}/ })).not.toHaveClass('opacity-60')
    expect(item.getByRole('button', { name: /\{\{\.Title\}\}/ })).not.toHaveTextContent('Add the widget cache')
  })

  it('marks no variable as an item’s alone for a prompt an item launches', () => {
    render(<VariablesPanel {...props({ appliesTo: 'any' })} />)

    expect(screen.queryByText('Item only')).not.toBeInTheDocument()
    expect(screen.getAllByRole('button').filter((b) => b.classList.contains('opacity-60'))).toEqual([])
  })

  it('dims and marks the variables only an item fills in for a prompt for repositories', () => {
    render(
      <VariablesPanel
        {...props({
          appliesTo: 'repo',
          values: { Title: '', Number: '0', URL: '', Repo: 'acme-org/example-repo', InWorktree: 'false' },
          valuesFor: 'the sample repository',
        })}
      />,
    )

    const item = within(screen.getByRole('region', { name: 'Item' }))
    const title = item.getByRole('button', { name: /\{\{\.Title\}\}/ })
    expect(title).toHaveClass('opacity-60')
    expect(title).toHaveTextContent('Item only')
    expect(item.getAllByText('Item only')).toHaveLength(4)

    // A pull request's own say so, as they do for every prompt.
    const branch = within(screen.getByRole('region', { name: 'Pull request' })).getByRole('button', {
      name: /\{\{\.Branch\}\}/,
    })
    expect(branch).toHaveClass('opacity-60')
    expect(branch).toHaveTextContent('PR only')
    expect(branch).not.toHaveTextContent('Item only')

    // What a repository's launch fills in stays as it is.
    const repo = within(screen.getByRole('region', { name: 'Repository' })).getByRole('button', {
      name: /\{\{\.Repo\}\}/,
    })
    expect(repo).not.toHaveClass('opacity-60')
    expect(repo).toHaveTextContent('acme-org/example-repo')
    expect(repo).not.toHaveTextContent(/only/)
    expect(
      within(screen.getByRole('region', { name: 'Session' })).getByRole('button', { name: /\{\{\.InWorktree\}\}/ }),
    ).not.toHaveClass('opacity-60')
    expect(screen.getByText(/Values are for the sample repository\./)).toBeInTheDocument()
  })

  it('lists a security alert’s variables only while the Security tab is on, marked for alerts alone', () => {
    const { unmount } = render(<VariablesPanel {...props()} />)

    expect(screen.queryByRole('region', { name: 'Security alert' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /\{\{\.Package\}\}/ })).not.toBeInTheDocument()
    unmount()

    render(<VariablesPanel {...props({ securityOn: true })} />)

    const alerts = within(screen.getByRole('region', { name: 'Security alert' }))
    const pkg = alerts.getByRole('button', { name: /\{\{\.Package\}\}/ })
    expect(pkg).toHaveClass('opacity-60')
    expect(pkg).toHaveTextContent('Alerts only')
  })

  it('dims an item’s variables, and an alert’s no kind it covers has, for a prompt for security alerts', () => {
    render(
      <VariablesPanel {...props({ appliesTo: 'alert', alertKinds: ['dependabot'], valuesFor: 'the sample alert' })} />,
    )

    expect(within(screen.getByRole('region', { name: 'Item' })).getAllByText('Item only')).toHaveLength(4)

    const alerts = within(screen.getByRole('region', { name: 'Security alert' }))
    expect(alerts.getByRole('button', { name: /\{\{\.Package\}\}/ })).not.toHaveClass('opacity-60')
    expect(alerts.getByRole('button', { name: /\{\{\.Package\}\}/ })).toHaveTextContent('Dependabot')
    expect(alerts.getByRole('button', { name: /\{\{\.Rule\}\}/ })).toHaveClass('opacity-60')
    expect(alerts.getByRole('button', { name: /\{\{\.Rule\}\}/ })).toHaveTextContent('Code scanning')
    expect(alerts.getByRole('button', { name: /\{\{\.AlertURL\}\}/ })).not.toHaveTextContent(/only|Dependabot/)
    expect(
      within(screen.getByRole('region', { name: 'Repository' })).getByRole('button', { name: /\{\{\.Repo\}\}/ }),
    ).not.toHaveClass('opacity-60')
    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual([
      'Item',
      'Repository',
      'Pull request',
      'Session',
      'Security alert',
      'Syntax',
    ])
  })

  it('dims a security alert’s variables for a prompt for repositories', () => {
    render(<VariablesPanel {...props({ appliesTo: 'repo', securityOn: true })} />)

    expect(
      within(screen.getByRole('region', { name: 'Security alert' })).getByRole('button', { name: /\{\{\.Rule\}\}/ }),
    ).toHaveClass('opacity-60')
  })
})

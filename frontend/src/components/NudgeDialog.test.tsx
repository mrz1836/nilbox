import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { Result } from '../lib/call'
import type { InboxItem, InboxSnapshot, Nudged } from '../platform'
import { renderAt } from '../test/clock'
import { contact, details, item, list, replyList, snapshot } from '../test/fixtures'
import { platform } from '../test/platform'
import { NudgeDialog, startingChannel, useNudge, type NudgeOptions, type NudgeSend } from './NudgeDialog'
import type { ToastAction } from './Toast'

vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))

// waiting is someone else's pull request the user requested changes on, quiet since 09:00
// on June 13th, two days and three hours before the test clock.
const waiting: InboxItem = item({
  id: 434,
  number: 434,
  repo: 'acme-org/example-repo',
  title: 'Add the widget cache',
  url: 'https://github.com/acme-org/example-repo/pull/434',
  author: 'contributor-a',
  assigned: true,
  updatedAt: '2026-06-13T09:00:00Z',
  details: details({ viewerVerdict: 'changes' }),
})

// other is another of contributor-a's pull requests waiting on them, with a merge conflict
// and a failing check, snoozed.
const other: InboxItem = item({
  id: 12,
  number: 12,
  repo: 'acme-org/other-repo',
  title: 'Cache the tokens',
  url: 'https://github.com/acme-org/other-repo/pull/12',
  author: 'contributor-a',
  updatedAt: '2026-06-14T09:00:00Z',
  snoozedUntil: '2026-06-20T09:00:00Z',
  details: details({
    viewerVerdict: 'changes',
    mergeable: 'CONFLICTING',
    checks: { state: 'FAILURE', passed: 3, failed: 1, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
  }),
})

// nudgeText and questionText are what the default Nudge reply and the Question reply fill
// in for the pull request.
const nudgeText = 'Hi @contributor-a, just checking in on the changes requested here.'
const questionText = 'A question for you, @contributor-a.'

// slackOne is the message on Slack the dialog writes to Ada for waiting alone.
const slackOne =
  'Hi Ada, following up on example-repo #434, Add the widget cache. I requested some changes there, so ' +
  "it's back with you. Could you take a look when you have a chance?\n" +
  'https://github.com/acme-org/example-repo/pull/434'

// withReplies stands the library's comment replies in: Nudge (the default for nudges,
// unless nudge says otherwise) and Question.
function withReplies(nudge = 31) {
  platform.reviewReplies.mockResolvedValue(
    replyList({
      replies: [
        { id: 31, name: 'Nudge the author', nickname: 'Nudge', action: 'comment' },
        { id: 32, name: 'Ask a question', nickname: 'Question', action: 'comment' },
      ],
      default: 0,
      defaultBots: 0,
      nudge,
    }),
  )
  platform.fillReply.mockImplementation((_item, reply) => Promise.resolve(reply === 31 ? nudgeText : questionText))
}

// withContact stands in the contact the user keeps for contributor-a, with overrides.
function withContact(overrides: Parameters<typeof contact>[0] = {}) {
  platform.lookupContact.mockResolvedValue(
    contact({ login: 'contributor-a', name: 'Ada Lovelace', slack: '@ada', email: 'ada@example.com', ...overrides }),
  )
}

// shown renders the dialog for waiting (and the other pull requests waiting, if any), its
// Send resolving with why it failed ('' for sent), and returns its handlers.
function shown({
  why = '',
  snoozeFirst = false,
  pulls = [waiting],
  everyone = false,
}: { why?: string; snoozeFirst?: boolean; pulls?: InboxItem[]; everyone?: boolean } = {}) {
  const onSend = vi.fn<(send: NudgeSend) => Promise<string>>(() => Promise.resolve(why))
  const onCancel = vi.fn()
  const onManageReplies = vi.fn()

  renderAt(
    <NudgeDialog
      item={waiting}
      waiting={pulls}
      everyone={everyone}
      snoozeDays={3}
      snoozeFirst={snoozeFirst}
      onSend={onSend}
      onCancel={onCancel}
      onManageReplies={onManageReplies}
    />,
  )

  return { onSend, onCancel, onManageReplies }
}

// text is the dialog's comment box, and message its box for a message on Slack or an email.
const text = () => screen.getByRole('textbox', { name: 'Your comment' })
const message = (name = 'Your message') => screen.getByRole('textbox', { name })

// choose picks where the nudge goes.
async function choose(name: 'GitHub comment' | 'Slack' | 'Email') {
  await userEvent.click(screen.getByRole('radio', { name }))
}

describe('startingChannel', () => {
  it('opens on where the last nudge went, else where the user can reach them, else GitHub', () => {
    const none = { at: '', via: '' } as const

    expect(startingChannel({ at: '2026-06-14T09:00:00Z', via: 'email' }, contact())).toBe('email')
    expect(startingChannel(none, contact())).toBe('slack')
    expect(startingChannel(none, contact({ slack: '' }))).toBe('email')
    expect(startingChannel(none, contact({ slack: '', email: '' }))).toBe('github')
    expect(startingChannel(none, undefined)).toBe('github')
  })
})

describe('NudgeDialog', () => {
  // Each test starts with the Nudge and Question replies, unless it answers otherwise.
  beforeEach(() => {
    withReplies()
  })

  it('names the author and the pull request, says how long it has been quiet, and starts from the Nudge reply', async () => {
    shown()

    const dialog = screen.getByRole('dialog', { name: 'Nudge @contributor-a' })
    expect(dialog).toHaveTextContent('acme-org/example-repo #434 · Add the widget cache')
    expect(dialog).toHaveTextContent('quiet for 2d')
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    expect(platform.fillReply).toHaveBeenCalledWith(waiting.id, 31)
    expect(screen.getByRole('radio', { name: 'GitHub comment' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: /Then snooze for 3 days/ })).not.toBeChecked()
  })

  it('starts empty without a Nudge reply, and posts nothing until there is text', async () => {
    withReplies(0)
    const { onSend } = shown()

    await waitFor(() => {
      expect(platform.reviewReplies).toHaveBeenCalledWith('comment')
    })
    expect(text()).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Post comment' })).toBeDisabled()

    await userEvent.type(text(), 'Any news?')
    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith({
      via: 'github',
      items: [waiting],
      body: 'Any news?',
      snooze: false,
      who: '@contributor-a',
    })
  })

  it('replaces the text it started with by a reply picked, and keeps what the user wrote', async () => {
    shown()
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })

    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Question' }))
    await waitFor(() => {
      expect(text()).toHaveValue(questionText)
    })

    await userEvent.clear(text())
    await userEvent.type(text(), 'Mine.')
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /^Nudge/ }))
    await waitFor(() => {
      expect(text()).toHaveValue(`Mine.\n\n${nudgeText}`)
    })
  })

  it('posts the text, snoozing after when ticked', async () => {
    const { onSend } = shown()
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })

    await userEvent.click(screen.getByRole('checkbox', { name: /Then snooze/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ body: nudgeText, snooze: true }))
  })

  it('starts with Then snooze ticked when the setting says so', () => {
    shown({ snoozeFirst: true })

    expect(screen.getByRole('checkbox', { name: /Then snooze/ })).toBeChecked()
  })

  it('posts on ⌘↩', async () => {
    const { onSend } = shown()
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })

    await userEvent.click(text())
    await userEvent.keyboard('{Meta>}{Enter}{/Meta}')

    expect(onSend).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ via: 'github', body: nudgeText }))
  })

  it('says why GitHub refused it, in the dialog, and lets the user try again', async () => {
    const { onSend } = shown({ why: 'GitHub refused the comment.' })
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })

    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('GitHub refused the comment.')
    expect(screen.getByRole('button', { name: 'Post comment' })).toBeEnabled()
    expect(onSend).toHaveBeenCalledOnce()
  })

  it('says why the replies couldn’t load, while they load, and when there are none', async () => {
    platform.reviewReplies.mockRejectedValue(new Error('the library is locked'))
    const props = {
      item: waiting,
      waiting: [waiting],
      snoozeDays: 3,
      snoozeFirst: false,
      onSend: vi.fn(),
      onCancel: vi.fn(),
    }
    const { unmount: unmountFirst } = renderAt(<NudgeDialog {...props} />)

    await waitFor(() => {
      expect(platform.reviewReplies).toHaveBeenCalled()
    })
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    expect(await screen.findByRole('menuitem', { name: 'Couldn’t load the replies' })).toBeDisabled()
    expect(
      screen.queryByRole('menuitem', { name: 'Manage replies…' }),
      'nowhere to manage them',
    ).not.toBeInTheDocument()
    unmountFirst()

    platform.reviewReplies.mockReturnValue(new Promise(() => undefined))
    const { unmount: unmountSecond } = renderAt(<NudgeDialog {...props} />)
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    expect(screen.getByRole('menuitem', { name: 'Loading replies…' })).toBeInTheDocument()
    unmountSecond()

    platform.reviewReplies.mockResolvedValue(replyList({ replies: [], nudge: 0 }))
    renderAt(<NudgeDialog {...props} />)
    await waitFor(() => {
      expect(platform.reviewReplies).toHaveBeenCalledTimes(3)
    })
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    expect(await screen.findByRole('menuitem', { name: 'No comment replies yet' })).toBeInTheDocument()
  })

  it('cancels, and opens the replies from the menu’s foot', async () => {
    const { onCancel, onManageReplies } = shown()

    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Manage replies…' }))
    expect(onManageReplies).toHaveBeenCalledOnce()

    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalledOnce()
  })

  it('opens on Slack for someone the user reaches there, greeting them by name, and copies the message', async () => {
    withContact()
    const { onSend } = shown()

    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Slack' })).toBeChecked()
    })
    expect(platform.lookupContact).toHaveBeenCalledWith('contributor-a')
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Ada Lovelace')
    expect(screen.getByRole('textbox', { name: 'Slack' })).toHaveValue('@ada')
    expect(message()).toHaveValue(slackOne)
    expect(screen.getByRole('dialog')).toHaveTextContent('From your contacts, kept on this Mac.')

    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith({
      via: 'slack',
      items: [waiting],
      text: slackOne,
      snooze: false,
      who: 'Ada',
      contact: null,
    })
  })

  it('greets by GitHub’s name for someone the user keeps no contact for, and saves what they type', async () => {
    platform.lookupContact.mockResolvedValue(
      contact({ login: 'contributor-a', name: '', slack: '', email: '', githubName: 'Ada Lovelace', saved: false }),
    )
    const { onSend } = shown()

    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'GitHub comment' })).toBeChecked()
    })
    await choose('Slack')
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Ada Lovelace')
    expect(message()).toHaveValue(slackOne)

    await userEvent.type(screen.getByRole('textbox', { name: 'Slack' }), 'ada.l')
    expect(screen.getByRole('dialog')).toHaveTextContent('Saved to your contacts when you send.')
    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        via: 'slack',
        contact: { login: 'contributor-a', name: 'Ada Lovelace', slack: 'ada.l', email: '' },
      }),
    )
  })

  it('keeps what the user wrote over the message, and writes it again on Reset', async () => {
    withContact()
    shown()
    await waitFor(() => {
      expect(message()).toHaveValue(slackOne)
    })
    expect(screen.queryByRole('button', { name: 'Reset' })).not.toBeInTheDocument()

    await userEvent.clear(message())
    await userEvent.type(message(), 'Ping me.')
    await userEvent.clear(screen.getByRole('textbox', { name: 'Name' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Augusta')
    expect(message(), 'a new name leaves what the user wrote').toHaveValue('Ping me.')

    await userEvent.click(screen.getByRole('button', { name: 'Reset' }))
    expect(message()).toHaveValue(slackOne.replace('Hi Ada', 'Hi Augusta'))
  })

  it('writes an email, needing an address and a subject', async () => {
    withContact({ slack: '', email: '' })
    const { onSend } = shown()
    await waitFor(() => {
      expect(platform.lookupContact).toHaveBeenCalled()
    })
    await choose('Email')

    expect(screen.getByRole('textbox', { name: 'Subject' })).toHaveValue('Following up on example-repo #434')
    expect((message('Your email') as HTMLTextAreaElement).value).toContain(
      'Hi Ada,\n\nFollowing up on example-repo #434',
    )
    expect(screen.getByRole('button', { name: 'Open email' })).toBeDisabled()

    await userEvent.type(screen.getByRole('textbox', { name: 'Email' }), 'not an address')
    expect(screen.getByRole('button', { name: 'Open email' })).toBeDisabled()

    await userEvent.clear(screen.getByRole('textbox', { name: 'Email' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Email' }), 'ada@example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Open email' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        via: 'email',
        to: 'ada@example.com',
        subject: 'Following up on example-repo #434',
        who: 'Ada',
        contact: { login: 'contributor-a', name: 'Ada Lovelace', slack: '', email: 'ada@example.com' },
      }),
    )
  })

  it('asks about every pull request waiting on them in one message, each ticked', async () => {
    withContact()
    const { onSend } = shown({ pulls: [other, waiting] })

    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Slack' })).toBeChecked()
    })
    const pulls = screen.getByRole('group', { name: 'Pull requests waiting on them (2 of 2)' })
    expect(within(pulls).getByRole('checkbox', { name: /other-repo #12 · Cache the tokens/ })).toBeChecked()
    expect(pulls).toHaveTextContent('merge conflict · failing check · snoozed')
    expect(message()).toHaveValue(
      'Hi Ada, following up on these PRs where I requested changes. They’re back with you:'.replace('’', "'") +
        '\n\n• other-repo #12: Cache the tokens (merge conflict, failing check)\n' +
        '  https://github.com/acme-org/other-repo/pull/12\n' +
        '• example-repo #434: Add the widget cache\n' +
        '  https://github.com/acme-org/example-repo/pull/434\n\n' +
        'Could you take a look when you have a chance?',
    )
    expect(screen.getByRole('checkbox', { name: /Then snooze all 2 for 3 days/ })).toBeInTheDocument()

    await userEvent.click(within(pulls).getByRole('checkbox', { name: /other-repo #12/ }))
    expect(message()).toHaveValue(slackOne)

    await userEvent.click(within(pulls).getByRole('checkbox', { name: /example-repo #434/ }))
    expect(screen.getByRole('button', { name: 'Copy message' }), 'nothing to ask about').toBeDisabled()

    await userEvent.click(within(pulls).getByRole('checkbox', { name: /other-repo #12/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))
    expect(onSend).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ via: 'slack', items: [other] }))
  })

  it('comments on the one pull request it opened on, unless the user ticks more', async () => {
    const { onSend } = shown({ pulls: [other, waiting] })
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })

    const pulls = screen.getByRole('group', { name: 'Pull requests waiting on them (1 of 2)' })
    expect(within(pulls).getByRole('checkbox', { name: /other-repo #12/ })).not.toBeChecked()
    expect(within(pulls).getByRole('checkbox', { name: /example-repo #434/ })).toBeChecked()

    await userEvent.click(within(pulls).getByRole('checkbox', { name: /other-repo #12/ }))
    expect(screen.getByRole('dialog')).toHaveTextContent('The same comment goes on each pull request ticked.')
    await userEvent.click(screen.getByRole('button', { name: 'Post 2 comments' }))

    expect(onSend).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ via: 'github', items: [other, waiting] }))
  })

  it('ticks every pull request for a comment when it opened for the person', async () => {
    shown({ pulls: [other, waiting], everyone: true })

    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    expect(screen.getByRole('group', { name: 'Pull requests waiting on them (2 of 2)' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Post 2 comments' })).toBeEnabled()
  })
})

// Host holds the Nudge dialog over options, with a button that opens it for waiting, and
// one that opens the Waiting on people list.
function Host(options: NudgeOptions) {
  const { onNudge, onWaiting, waiting: people, dialog } = useNudge(options)

  return (
    <>
      <button
        type="button"
        onClick={() => {
          onNudge(waiting)
        }}
      >
        Nudge it
      </button>
      <button type="button" onClick={onWaiting}>
        {`Waiting on ${String(people)}`}
      </button>
      {dialog}
    </>
  )
}

// inbox is an inbox with waiting and other waiting on contributor-a.
function inbox(): InboxSnapshot {
  return snapshot({ yours: list([waiting, other]) })
}

// hostOptions are Host's options, each a mock, its nudge answering with answer.
function hostOptions(answer: Result<Nudged>, shown: InboxSnapshot = inbox()) {
  return {
    snapshot: shown,
    nudge: vi.fn(() => Promise.resolve(answer)),
    noteNudges: vi.fn(() => Promise.resolve<Result<InboxSnapshot>>({ ok: true, data: shown })),
    snoozeDays: 3,
    snoozeAll: vi.fn<(items: InboxItem[], days: number, lead: string, action?: ToastAction) => Promise<boolean>>(() =>
      Promise.resolve(true),
    ),
    markRead: vi.fn(),
    showToast: vi.fn(),
    closeToast: vi.fn(),
  }
}

// hosted renders Host, its nudge answering with answer, and returns its options.
function hosted(answer: Result<Nudged>, shown?: InboxSnapshot) {
  const options = hostOptions(answer, shown)

  renderAt(<Host {...options} />)

  return options
}

// posted is what GitHub posting a nudge answers.
const posted: Result<Nudged> = {
  ok: true,
  data: { snapshot: snapshot(), url: 'https://github.com/acme-org/example-repo/pull/434#issuecomment-1' },
}

describe('useNudge', () => {
  // Each test starts with the Nudge and Question replies, unless it answers otherwise.
  beforeEach(() => {
    withReplies()
  })

  it('posts the nudge, closes, marks the item read, and says so with the comment', async () => {
    const options = hosted(posted, snapshot({ yours: list([waiting]) }))

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(options.nudge).toHaveBeenCalledExactlyOnceWith(waiting.id, nudgeText)
    expect(options.markRead).toHaveBeenCalledWith([waiting])
    expect(options.snoozeAll).not.toHaveBeenCalled()
    expect(options.showToast).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        text: 'Nudged @contributor-a on example-repo #434',
        action: expect.objectContaining({ label: 'View comment' }) as unknown,
      }),
    )

    const [[toast]] = options.showToast.mock.calls as unknown as [[{ action: { onClick: () => void } }]]
    toast.action.onClick()
    expect(platform.openExternal).toHaveBeenCalledWith(
      'https://github.com/acme-org/example-repo/pull/434#issuecomment-1',
    )
  })

  it('snoozes after the nudge when ticked, its toast saying both', async () => {
    const options = hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    await userEvent.click(screen.getByRole('checkbox', { name: /Then snooze/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    await waitFor(() => {
      expect(options.snoozeAll).toHaveBeenCalledExactlyOnceWith([waiting], 3, 'Nudged @contributor-a and snoozed')
    })
    expect(options.showToast).not.toHaveBeenCalled()
  })

  it('posts a comment on each pull request ticked, and says where GitHub refused one', async () => {
    const options = hosted(posted)
    options.nudge
      .mockResolvedValueOnce(posted)
      .mockResolvedValueOnce({ ok: false, error: 'The pull request is locked.' })

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    await userEvent.click(screen.getByRole('checkbox', { name: /other-repo #12/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Post 2 comments' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(options.nudge.mock.calls).toEqual([
      [waiting.id, nudgeText],
      [other.id, nudgeText],
    ])
    expect(options.markRead).toHaveBeenCalledWith([waiting])
    expect(options.showToast).toHaveBeenCalledExactlyOnceWith({
      text: 'Nudged @contributor-a on example-repo #434, but not on other-repo #12',
      detail: 'The pull request is locked.',
      tone: 'warning',
    })
  })

  it('copies a message on Slack, saves the contact the user changed, and records the nudge', async () => {
    withContact()
    const options = hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Slack' })).toBeChecked()
    })
    await userEvent.clear(screen.getByRole('textbox', { name: 'Slack' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Slack' }), '@ada.l')
    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(platform.saveContact).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ login: 'contributor-a', name: 'Ada Lovelace', slack: '@ada.l' }),
    )
    expect(platform.copyText).toHaveBeenCalledExactlyOnceWith(
      expect.stringContaining('Hi Ada, following up on these PRs'),
    )
    expect(options.noteNudges).toHaveBeenCalledExactlyOnceWith({ itemIds: [waiting.id, other.id], via: 'slack' })
    expect(options.markRead).toHaveBeenCalledWith([waiting, other])
    expect(options.showToast).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        text: 'Copied your message for Ada',
        detail: 'Paste it in Slack. It asks about 2 pull requests.',
        action: expect.objectContaining({ label: 'Open Slack' }) as unknown,
      }),
    )

    const [[toast]] = options.showToast.mock.calls as unknown as [[{ action: { onClick: () => void } }]]
    toast.action.onClick()
    expect(platform.openExternal).toHaveBeenCalledWith('slack://open')
  })

  it('opens an email in the mail app, then snoozes every pull request it asked about', async () => {
    withContact({ slack: '' })
    const options = hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Email' })).toBeChecked()
    })
    await userEvent.click(screen.getByRole('checkbox', { name: /Then snooze all 2/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Open email' }))

    await waitFor(() => {
      expect(options.snoozeAll).toHaveBeenCalledExactlyOnceWith(
        [waiting, other],
        3,
        'Opened an email to Ada and snoozed',
        undefined,
      )
    })
    expect(platform.saveContact, 'nothing changed').not.toHaveBeenCalled()
    expect(platform.openExternal).toHaveBeenCalledExactlyOnceWith(
      expect.stringMatching(/^mailto:ada@example\.com\?subject=Following%20up%20on%202%20PRs&body=Hi%20Ada%2C/),
    )
    expect(options.noteNudges).toHaveBeenCalledExactlyOnceWith({ itemIds: [waiting.id, other.id], via: 'email' })
    expect(options.showToast).not.toHaveBeenCalled()
  })

  it('keeps the dialog open when the inbox couldn’t record a message it copied', async () => {
    withContact()
    const options = hosted(posted)
    options.noteNudges.mockResolvedValueOnce({ ok: false, error: 'the database is locked' })

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Slack' })).toBeChecked()
    })
    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The message is on your clipboard, but the inbox couldn’t mark the pull requests nudged: the database is locked',
    )
    expect(options.markRead).not.toHaveBeenCalled()
  })

  it('stops before copying when the contact can’t be saved', async () => {
    withContact()
    platform.saveContact.mockRejectedValueOnce(new Error('“ada l” isn’t an email address.'))
    const options = hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: 'Slack' })).toBeChecked()
    })
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), '!')
    await userEvent.click(screen.getByRole('button', { name: 'Copy message' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('isn’t an email address')
    expect(platform.copyText).not.toHaveBeenCalled()
    expect(options.noteNudges).not.toHaveBeenCalled()
  })

  it('lists the people waiting, opens the dialog for all of a person’s pull requests, and comes back', async () => {
    withContact()
    platform.listContacts.mockResolvedValue([contact({ login: 'contributor-a', name: 'Ada Lovelace', email: '' })])
    hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Waiting on 1' }))
    const people = screen.getByRole('dialog', { name: 'Waiting on 1 person' })
    await waitFor(() => {
      expect(people).toHaveTextContent('Ada Lovelace@contributor-a')
    })
    expect(people).toHaveTextContent('2 pull requests · 1 snoozed · quiet for 1d')
    expect(people).toHaveTextContent('Slack')

    await userEvent.click(within(people).getByRole('button', { name: 'Nudge @contributor-a' }))
    expect(await screen.findByRole('dialog', { name: 'Nudge @contributor-a' })).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Pull requests waiting on them (2 of 2)' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(await screen.findByRole('dialog', { name: 'Waiting on 1 person' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('closes for the replies, from its menu’s foot', async () => {
    const onManageReplies = vi.fn()
    renderAt(<Host {...hostOptions(posted)} onManageReplies={onManageReplies} />)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await userEvent.click(screen.getByRole('button', { name: 'Choose a reply' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Manage replies…' }))

    expect(onManageReplies).toHaveBeenCalledOnce()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('closes on Cancel, posting nothing', async () => {
    const options = hosted(posted)

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(options.nudge).not.toHaveBeenCalled()
  })

  it('keeps the dialog open with why GitHub refused it', async () => {
    const options = hosted({ ok: false, error: 'You can’t comment on this pull request.' })

    await userEvent.click(screen.getByRole('button', { name: 'Nudge it' }))
    await waitFor(() => {
      expect(text()).toHaveValue(nudgeText)
    })
    await userEvent.click(screen.getByRole('button', { name: 'Post comment' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('You can’t comment on this pull request.')
    expect(screen.getByRole('dialog', { name: 'Nudge @contributor-a' })).toBeInTheDocument()
    expect(options.markRead).not.toHaveBeenCalled()
  })
})

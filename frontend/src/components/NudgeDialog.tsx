import { use, useId, useState, type ReactNode } from 'react'

import { attempt, type Result } from '../lib/call'
import { CardPrefsContext } from '../lib/cardPrefs'
import { withReply } from '../lib/issues'
import { useKeyDown } from '../lib/keys'
import { lastNudge, quietWords, sameLogin, waitingAuthors, waitingOn, type LastNudge } from '../lib/nudge'
import { emailMessage, greetingName, itemNotes, mailtoURL, refOf, slackMessage } from '../lib/nudgeMessage'
import { replyMenuItems } from '../lib/replies'
import { snoozeLength } from '../lib/triage'
import { usePickReply } from '../lib/usePickReply'
import { useNowAs } from '../lib/useNow'
import { useQuery } from '../lib/useQuery'
import {
  copyText,
  fillReply,
  lookupContact,
  openExternal,
  reviewReplies,
  saveContact,
  type Contact,
  type InboxItem,
  type InboxSnapshot,
  type Nudged,
  type NudgeVia,
  type SentNudge,
} from '../platform'
import { ConfirmDialog } from './ConfirmDialog'
import { ErrorText, fieldClass, quietButtonClass, Segmented, type SegmentOption } from './controls'
import { ChevronDownIcon } from './icons'
import { MenuButton } from './Menu'
import type { ToastAction, ToastMessage } from './Toast'
import { WaitingDialog } from './WaitingDialog'

// Channel is where a nudge goes: a comment on GitHub, a message on Slack, or an email.
export type Channel = Exclude<NudgeVia, ''>

// channels are the choices the dialog offers, in its order.
const channels: readonly SegmentOption<Channel>[] = [
  { value: 'github', label: 'GitHub comment' },
  { value: 'slack', label: 'Slack' },
  { value: 'email', label: 'Email' },
]

// ContactDraft is the contact the dialog's fields hold, for the host to save: login is the
// author's.
export type ContactDraft = Pick<Contact, 'login' | 'name' | 'slack' | 'email'>

// NudgeSend is a nudge the user sent from the dialog: where it went, the pull requests it
// asks about (one or more of the author's), the text, whether to snooze them after, whom it
// greets (who, for the host's toast), and, for Slack and email, the contact the fields hold
// when the user changed it, for the host to save first, or null.
export type NudgeSend =
  | { via: 'github'; items: InboxItem[]; body: string; snooze: boolean; who: string }
  | { via: 'slack'; items: InboxItem[]; text: string; snooze: boolean; who: string; contact: ContactDraft | null }
  | {
      via: 'email'
      items: InboxItem[]
      to: string
      subject: string
      body: string
      snooze: boolean
      who: string
      contact: ContactDraft | null
    }

// Draft is the comment as the user left it: its text, and the text the last reply they
// picked filled in, so a pick replaces text they haven't touched (withReply). Until they
// write or pick, the dialog shows the default Nudge reply instead.
interface Draft {
  body: string
  filled: string
}

// Texts are the messages the user wrote over the ones the dialog wrote, by where they go,
// and the email's subject; a field left out shows the dialog's own.
interface Texts {
  slack?: string | undefined
  email?: string | undefined
  subject?: string | undefined
}

// ContactEdits are the contact fields the user changed; one left out shows the contact's.
interface ContactEdits {
  name?: string
  slack?: string
  email?: string
}

export interface NudgeDialogProps {
  // item is the pull request the dialog opened on, and waiting all of its author's pull
  // requests waiting on them, item among them, which Slack and email can ask about at once.
  item: InboxItem
  waiting: readonly InboxItem[]
  // everyone opens it for the person rather than one pull request: every pull request starts
  // ticked, whichever way it goes. From a card, a comment starts with that one alone.
  everyone?: boolean
  // snoozeDays is how long Then snooze snoozes the pull requests, and snoozeFirst whether
  // its box starts ticked (Settings → Reviewing's Snooze after a nudge).
  snoozeDays: number
  snoozeFirst: boolean
  // onSend sends the nudge, then snoozes the pull requests when asked, and resolves with
  // why it couldn't, or ''. Once it has, the host closes the dialog.
  onSend: (send: NudgeSend) => Promise<string>
  onCancel: () => void
  // onManageReplies opens the replies in the Prompts tab, from the replies menu's foot.
  onManageReplies?: (() => void) | undefined
}

// startingChannel is where a nudge of the person goes unless the user says otherwise: where
// their last one went, or else Slack or email when the user keeps how to reach them there,
// or else a comment on GitHub.
export function startingChannel(last: LastNudge, contact: Contact | undefined): Channel {
  if (last.via !== '') {
    return last.via
  }

  if (contact !== undefined && contact.slack !== '') {
    return 'slack'
  }

  return contact !== undefined && contact.email !== '' ? 'email' : 'github'
}

// looksLikeEmail reports text a mail app could send to: something@something, no spaces. Go
// checks the address in full as the contact is saved.
function looksLikeEmail(s: string): boolean {
  return /^[^\s@]+@[^\s@]+$/.test(s.trim())
}

// NudgeDialog is where the user nudges the author of pull requests waiting on them, the
// ones the user asked for changes on: a comment on GitHub, posted on each pull request
// ticked, or one message for all of them, which the user sends themselves, on Slack (the
// dialog copies it) or by email (it opens in the user's mail app), since people often miss
// GitHub's notifications. Either way the user reads the text first, and can snooze the pull
// requests after, so each comes back once its author pushes.
//
// The comment starts from the library's default Nudge reply, filled in for the pull request
// on this Mac (fillReply), or empty without one; the replies menu offers the library's other
// comment replies for pull requests. The message on Slack and the email are the dialog's own
// (nudgeMessage), short and plain, greeting the author by the name the user keeps for them,
// and listing each pull request with its link; the user can change the text, and Reset
// writes it again. The author's name, Slack name, and email are the user's contact for them,
// which sending saves when the user changed it. It opens on where the author's last nudge
// went, else on where the user can reach them. A failure stays in the dialog, under the text.
export function NudgeDialog({
  item,
  waiting,
  everyone = false,
  snoozeDays,
  snoozeFirst,
  onSend,
  onCancel,
  onManageReplies,
}: NudgeDialogProps) {
  const id = useId()
  const replies = useQuery(() => reviewReplies('comment'), [])
  const fallback = replies.data?.nudge ?? 0
  const started = useQuery(() => fillReply(item.id, fallback), [item.id, fallback], { enabled: fallback !== 0 })
  const start = fallback === 0 ? '' : (started.data ?? '')
  const looked = useQuery(() => lookupContact(item.author), [item.author])
  const [chosen, setChosen] = useState<Channel | null>(null)
  const [picked, setPicked] = useState<ReadonlySet<number> | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [texts, setTexts] = useState<Texts>({})
  const [edits, setEdits] = useState<ContactEdits>({})
  const [snooze, setSnooze] = useState(snoozeFirst)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const waited = useNowAs((now) => quietWords(item, now))
  const contact = looked.data
  const via = chosen ?? startingChannel(lastNudge(waiting), contact)
  const all = waiting.some((w) => w.id === item.id) ? waiting : [item, ...waiting]
  const ticked = picked ?? new Set(everyone || via !== 'github' ? all.map((w) => w.id) : [item.id])
  const items = all.filter((w) => ticked.has(w.id))
  const body = draft === null ? start : draft.body
  const said = draft ?? { body: start, filled: start }

  // The contact's fields as the user left them: the name falls back to GitHub's for them,
  // which saving keeps only when something else changed.
  const name = edits.name ?? (contact === undefined ? '' : contact.name === '' ? contact.githubName : contact.name)
  const slack = edits.slack ?? contact?.slack ?? ''
  const email = edits.email ?? contact?.email ?? ''
  const changed =
    contact !== undefined &&
    ((edits.name !== undefined && edits.name.trim() !== contact.name) ||
      (edits.slack !== undefined && edits.slack.trim() !== contact.slack) ||
      (edits.email !== undefined && edits.email.trim() !== contact.email))
  const greeting = greetingName({ name, githubName: '' })
  const written = emailMessage(greeting, items)
  const message = via === 'slack' ? (texts.slack ?? slackMessage(greeting, items)) : (texts.email ?? written.body)
  const subject = texts.subject ?? written.subject
  const who = greeting === '' ? `@${item.author}` : greeting

  const picking = usePickReply(item.id, fillReply, (text) => {
    setDraft({ body: withReply(said, text), filled: text })
  })

  const ready =
    items.length > 0 &&
    (via === 'github'
      ? body.trim() !== ''
      : message.trim() !== '' && (via === 'slack' || (looksLikeEmail(email) && subject.trim() !== '')))

  const send = () => {
    if (busy || !ready) {
      return
    }

    const draftContact: ContactDraft | null = changed ? { login: item.author, name, slack, email } : null
    const out: NudgeSend =
      via === 'github'
        ? { via, items, body, snooze, who: `@${item.author}` }
        : via === 'slack'
          ? { via, items, text: message, snooze, who, contact: draftContact }
          : { via, items, to: email.trim(), subject, body: message, snooze, who, contact: draftContact }

    setBusy(true)
    setError('')
    void onSend(out).then((why) => {
      if (why !== '') {
        setBusy(false)
        setError(why)
      }
    })
  }

  // ⌘↩ sends from anywhere in the dialog, as the sheets' do: heard on the window, after
  // anything in the page had the key first.
  useKeyDown((e) => {
    if (e.key === 'Enter' && e.metaKey && !e.defaultPrevented) {
      e.preventDefault()
      send()
    }
  }, window)

  // replyItems are the library's comment replies for pull requests, the default Nudge reply
  // marked, or why there are none to pick.
  const replyItems = () =>
    replyMenuItems({
      replies: replies.data?.replies,
      error: replies.error,
      none: 'No comment replies yet',
      fallback,
      onPick: picking.pick,
      onManage: onManageReplies,
    })

  const toggle = (target: number) => {
    const next = new Set(ticked)

    if (next.has(target)) {
      next.delete(target)
    } else {
      next.add(target)
    }

    setPicked(next)
  }

  const n = items.length
  const confirmLabel = busy
    ? via === 'github'
      ? 'Posting…'
      : 'Sending…'
    : via === 'github'
      ? n > 1
        ? `Post ${String(n)} comments`
        : 'Post comment'
      : via === 'slack'
        ? 'Copy message'
        : 'Open email'

  return (
    <ConfirmDialog
      title={`Nudge @${item.author}`}
      confirmLabel={confirmLabel}
      tone="primary"
      size="wide"
      busy={busy}
      confirmDisabled={!ready}
      onConfirm={send}
      onCancel={onCancel}
    >
      <div className="space-y-3">
        {all.length === 1 ? (
          <p className="truncate">
            {`${item.repo} #${String(item.number)} · ${item.title}`}
            <span className="block text-xs">{waited}</span>
          </p>
        ) : (
          <PullList items={all} ticked={ticked} disabled={busy} onToggle={toggle} />
        )}
        <Segmented
          label="Send the nudge as"
          value={via}
          options={channels}
          disabled={busy}
          size="sm"
          onChange={(next) => {
            setChosen(next)
            setError('')
          }}
        />
        {looked.error !== '' && <ErrorText error={looked.error}>Couldn’t read your contact for them: </ErrorText>}
        {via === 'github' ? (
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <label htmlFor={id} className="text-xs font-medium text-muted">
                Your comment
              </label>
              <MenuButton label="Choose a reply" items={replyItems} className={quietButtonClass} align="right">
                Replies <ChevronDownIcon className="size-3" />
              </MenuButton>
            </div>
            <textarea
              id={id}
              rows={5}
              value={body}
              disabled={busy}
              placeholder="Ask the author about the changes you requested (markdown)"
              onChange={(e) => {
                const text = e.target.value

                picking.drop()
                setDraft({ body: text, filled: said.filled })
              }}
              className={`${fieldClass} block w-full font-mono text-xs text-text`}
            />
            {n > 1 && <p className="text-xs text-muted">The same comment goes on each pull request ticked.</p>}
            <ErrorText error={picking.error}>Couldn’t fill in the reply: </ErrorText>
          </div>
        ) : (
          <div className="space-y-3">
            <div className="grid grid-cols-2 gap-3">
              <ContactField
                label="Name"
                value={name}
                disabled={busy}
                placeholder="What you call them"
                onChange={(value) => {
                  setEdits((e) => ({ ...e, name: value }))
                }}
              />
              {via === 'slack' ? (
                <ContactField
                  label="Slack"
                  value={slack}
                  disabled={busy}
                  placeholder="Their name on Slack"
                  onChange={(value) => {
                    setEdits((e) => ({ ...e, slack: value }))
                  }}
                />
              ) : (
                <ContactField
                  label="Email"
                  type="email"
                  value={email}
                  disabled={busy}
                  placeholder="name@example.com"
                  onChange={(value) => {
                    setEdits((e) => ({ ...e, email: value }))
                  }}
                />
              )}
            </div>
            <p className="text-xs text-muted">
              {changed ? 'Saved to your contacts when you send.' : 'From your contacts, kept on this Mac.'}
            </p>
            {via === 'email' && (
              <ContactField
                label="Subject"
                value={subject}
                disabled={busy}
                placeholder="Following up"
                onChange={(value) => {
                  setTexts((t) => ({ ...t, subject: value }))
                }}
              />
            )}
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <label htmlFor={id} className="text-xs font-medium text-muted">
                  {via === 'slack' ? 'Your message' : 'Your email'}
                </label>
                {texts[via] !== undefined && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => {
                      setTexts((t) => ({ ...t, [via]: undefined }))
                    }}
                    className={quietButtonClass}
                  >
                    Reset
                  </button>
                )}
              </div>
              <textarea
                id={id}
                rows={n > 1 ? 9 : 5}
                value={message}
                disabled={busy}
                onChange={(e) => {
                  const text = e.target.value

                  setTexts((t) => ({ ...t, [via]: text }))
                }}
                className={`${fieldClass} block w-full text-xs text-text`}
              />
              <p className="text-xs text-muted">
                {via === 'slack'
                  ? 'Copy it, then paste it to them in Slack.'
                  : 'It opens in your mail app, for you to send.'}
              </p>
            </div>
          </div>
        )}
        <ErrorText error={error} />
        <label className="flex items-start gap-2 text-xs">
          <input
            type="checkbox"
            checked={snooze}
            disabled={busy}
            onChange={(e) => {
              setSnooze(e.target.checked)
            }}
            className="checkbox mt-0.5"
          />
          <span>
            {n > 1
              ? `Then snooze all ${String(n)} for ${snoozeLength(snoozeDays)}. Each comes back early when the author pushes.`
              : `Then snooze for ${snoozeLength(snoozeDays)}. It comes back early when the author pushes.`}
          </span>
        </label>
      </div>
    </ConfirmDialog>
  )
}

interface ContactFieldProps {
  label: string
  value: string
  placeholder: string
  disabled: boolean
  type?: 'text' | 'email'
  onChange: (value: string) => void
}

// ContactField is one labeled line of the dialog: a contact's field, or the email's subject.
function ContactField({ label, value, placeholder, disabled, type = 'text', onChange }: ContactFieldProps) {
  const id = useId()

  return (
    <div className="flex min-w-0 flex-col gap-1">
      <label htmlFor={id} className="text-xs font-medium text-muted">
        {label}
      </label>
      <input
        id={id}
        type={type}
        value={value}
        disabled={disabled}
        placeholder={placeholder}
        spellCheck={false}
        onChange={(e) => {
          onChange(e.target.value)
        }}
        className={`${fieldClass} w-full text-xs text-text`}
      />
    </div>
  )
}

interface PullListProps {
  items: readonly InboxItem[]
  ticked: ReadonlySet<number>
  disabled: boolean
  onToggle: (id: number) => void
}

// PullList is the author's pull requests waiting on them, each with a box that says whether
// the nudge asks about it, what else it needs, and how long it has waited.
function PullList({ items, ticked, disabled, onToggle }: PullListProps) {
  return (
    <fieldset className="space-y-1">
      <legend className="mb-1 text-xs font-medium text-muted">
        {`Pull requests waiting on them (${String(items.filter((i) => ticked.has(i.id)).length)} of ${String(items.length)})`}
      </legend>
      <ul className="max-h-48 space-y-1 overflow-y-auto">
        {items.map((pull) => (
          <li key={pull.id}>
            <label className="flex items-start gap-2 text-xs">
              <input
                type="checkbox"
                checked={ticked.has(pull.id)}
                disabled={disabled}
                onChange={() => {
                  onToggle(pull.id)
                }}
                className="checkbox mt-0.5"
              />
              <span className="min-w-0">
                <span className="block truncate text-text">{`${refOf(pull)} · ${pull.title}`}</span>
                <PullNotes item={pull} />
              </span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}

// PullNotes say what else a pull request needs, whether it is snoozed, and how long it has
// waited.
function PullNotes({ item }: { item: InboxItem }) {
  const waited = useNowAs((now) => quietWords(item, now))
  const notes = [...itemNotes(item), ...(item.snoozedUntil === '' ? [] : ['snoozed']), waited]

  return <span className="block text-muted">{notes.join(' · ')}</span>
}

export interface NudgeOptions {
  // snapshot is the inbox, whose pull requests waiting on an author the dialog lists.
  snapshot: InboxSnapshot | null
  // nudge posts a comment on GitHub (the inbox's nudge), resolving with what GitHub posting
  // it left, or why it couldn't; noteNudges records a nudge the user sent themselves.
  nudge: (id: number, body: string) => Promise<Result<Nudged>>
  noteNudges: (sent: SentNudge) => Promise<Result<InboxSnapshot>>
  // snoozeDays is how long Then snooze snoozes the pull requests, and snoozeAll snoozes
  // them, its toast's text leading with lead and carrying action, and resolves with whether
  // it did.
  snoozeDays: number
  snoozeAll: (items: InboxItem[], days: number, lead: string, action?: ToastAction) => Promise<boolean>
  // markRead marks the pull requests read: the nudge is the user's own activity.
  markRead: (items: InboxItem[]) => void
  showToast: (message: Omit<ToastMessage, 'id'>) => void
  closeToast: () => void
  onManageReplies?: (() => void) | undefined
}

// Nudging is the Nudge dialog a list of cards holds, and the Waiting on people list: onNudge
// opens the dialog for a pull request, onWaiting the list, waiting counts the people the list
// names, and dialog is the dialog or the list while one is open, which the list renders.
export interface Nudging {
  onNudge: (item: InboxItem) => void
  onWaiting: () => void
  waiting: number
  dialog: ReactNode
}

// Open is the dialog open: the pull request it opened on, and whether for the person.
interface Open {
  item: InboxItem
  everyone: boolean
}

// openSlack is the toast's button that brings Slack forward, for the paste.
function openSlack(closeToast: () => void): ToastAction {
  return {
    label: 'Open Slack',
    onClick: () => {
      closeToast()
      openExternal('slack://open')
    },
  }
}

// count says how many pull requests, as "3 pull requests", or names the one.
function count(items: readonly InboxItem[]): string {
  const [first] = items

  return items.length === 1 && first !== undefined ? refOf(first) : `${String(items.length)} pull requests`
}

// useNudge holds the Nudge dialog for a list of cards, and the Waiting on people list that
// opens it for each person. A comment goes on each pull request ticked, one request each,
// and stops at the first GitHub refuses. A message on Slack is copied, and an email opened
// in the user's mail app, after the contact the user changed is saved; then the inbox
// records the nudge on each pull request (noteNudges), with no request. Once the nudge is
// out, the dialog closes (back to the list when it opened from there), the pull requests
// are marked read, and a toast says so, or, when the user ticked Then snooze, the snooze's
// own toast says both, with its Undo.
export function useNudge({
  snapshot,
  nudge,
  noteNudges,
  snoozeDays,
  snoozeAll,
  markRead,
  showToast,
  closeToast,
  onManageReplies,
}: NudgeOptions): Nudging {
  const { nudgeSnooze } = use(CardPrefsContext)
  const [open, setOpen] = useState<Open | null>(null)
  const [listing, setListing] = useState(false)
  const people = waitingAuthors(snapshot)

  const comment = async (send: Extract<NudgeSend, { via: 'github' }>): Promise<string> => {
    const posted: InboxItem[] = []
    let url = ''

    for (const target of send.items) {
      const result = await nudge(target.id, send.body)

      if (!result.ok) {
        if (posted.length === 0) {
          return result.error
        }

        setOpen(null)
        markRead(posted)
        showToast({
          text: `Nudged ${send.who} on ${count(posted)}, but not on ${refOf(target)}`,
          detail: result.error,
          tone: 'warning',
        })

        return ''
      }

      posted.push(target)
      url = result.data.url
    }

    setOpen(null)
    markRead(posted)

    if (send.snooze) {
      await snoozeAll(posted, snoozeDays, `Nudged ${send.who} and snoozed`)

      return ''
    }

    showToast({
      text: `Nudged ${send.who} on ${count(posted)}`,
      detail: posted.length === 1 ? (posted[0]?.title ?? '') : posted.map(refOf).join(', '),
      ...(url === '' || posted.length > 1
        ? {}
        : {
            action: {
              label: 'View comment',
              onClick: () => {
                closeToast()
                openExternal(url)
              },
            },
          }),
    })

    return ''
  }

  const message = async (send: Exclude<NudgeSend, { via: 'github' }>): Promise<string> => {
    if (send.contact !== null) {
      const saved = await attempt(saveContact({ ...send.contact, githubName: '', saved: false, updatedAt: '' }))

      if (!saved.ok) {
        return saved.error
      }
    }

    if (send.via === 'slack') {
      const copied = await attempt(copyText(send.text))

      if (!copied.ok) {
        return `Couldn’t copy the message: ${copied.error}`
      }
    } else {
      openExternal(mailtoURL(send.to, send.subject, send.body))
    }

    const noted = await noteNudges({ itemIds: send.items.map((i) => i.id), via: send.via })

    if (!noted.ok) {
      const where = send.via === 'slack' ? 'The message is on your clipboard' : 'Your mail app has the email'

      return `${where}, but the inbox couldn’t mark the pull requests nudged: ${noted.error}`
    }

    setOpen(null)
    markRead(send.items)

    const slack = send.via === 'slack' ? openSlack(closeToast) : undefined
    const lead = send.via === 'slack' ? `Copied your message for ${send.who}` : `Opened an email to ${send.who}`

    if (send.snooze) {
      await snoozeAll(send.items, snoozeDays, `${lead} and snoozed`, slack)

      return ''
    }

    showToast({
      text: lead,
      detail: send.via === 'slack' ? `Paste it in Slack. It asks about ${count(send.items)}.` : send.subject,
      ...(slack === undefined ? {} : { action: slack }),
    })

    return ''
  }

  const send = (out: NudgeSend): Promise<string> => (out.via === 'github' ? comment(out) : message(out))

  const nudgeDialog =
    open === null ? null : (
      <NudgeDialog
        key={`${String(open.item.id)}:${String(open.everyone)}`}
        item={open.item}
        waiting={waitingOn(snapshot, open.item.author)}
        everyone={open.everyone}
        snoozeDays={snoozeDays}
        snoozeFirst={nudgeSnooze}
        onSend={send}
        onCancel={() => {
          setOpen(null)
        }}
        onManageReplies={
          onManageReplies === undefined
            ? undefined
            : () => {
                setOpen(null)
                setListing(false)
                onManageReplies()
              }
        }
      />
    )

  const dialog =
    nudgeDialog ??
    (listing ? (
      <WaitingDialog
        people={people}
        onNudge={(author) => {
          const first = people.find((p) => sameLogin(p.author, author))?.items[0]

          if (first !== undefined) {
            setOpen({ item: first, everyone: true })
          }
        }}
        onClose={() => {
          setListing(false)
        }}
      />
    ) : null)

  return {
    onNudge: (target) => {
      setListing(false)
      setOpen({ item: target, everyone: false })
    },
    onWaiting: () => {
      setListing(true)
    },
    waiting: people.length,
    dialog,
  }
}

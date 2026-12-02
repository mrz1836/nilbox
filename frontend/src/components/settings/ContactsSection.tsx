import { useId, useState } from 'react'

import { attempt } from '../../lib/call'
import { useQuery } from '../../lib/useQuery'
import { deleteContact, listContacts, saveContact, type Contact } from '../../platform'
import { buttonClass, ErrorText, fieldClass, primaryButtonClass } from '../controls'
import { Group, Note, SectionIntro } from './rows'

// Fields are a contact's fields as a row of the section edits them.
interface Fields {
  login: string
  name: string
  slack: string
  email: string
}

// blank is the row that adds a contact, before anything is typed in it.
const blank: Fields = { login: '', name: '', slack: '', email: '' }

// fieldsOf are a stored contact's fields.
function fieldsOf(c: Contact): Fields {
  return { login: c.login, name: c.name, slack: c.slack, email: c.email }
}

// sameFields reports two rows that save the same contact.
function sameFields(a: Fields, b: Fields): boolean {
  return (
    a.login.trim() === b.login.trim() &&
    a.name.trim() === b.name.trim() &&
    a.slack.trim() === b.slack.trim() &&
    a.email.trim() === b.email.trim()
  )
}

// ContactsSection is Settings → Contacts: how the user reaches people outside GitHub, which
// the Nudge dialog reads to greet them by name and to write to them on Slack or by email.
// Each contact is a row of its GitHub username, name, Slack name, and email, saved on Save
// and deleted on Delete; the last row adds one. The dialog saves what the user types into
// it too. Contacts stay on this Mac.
export function ContactsSection() {
  const contacts = useQuery(() => listContacts(), [])
  const stored = contacts.data ?? []

  return (
    <div className="space-y-3">
      <SectionIntro title="Contacts">
        How you reach the people whose pull requests wait on you, outside GitHub. A nudge on Slack or by email greets
        them by name and goes where you keep them; the Nudge dialog saves what you type into it here too.
      </SectionIntro>
      <ErrorText error={contacts.error}>Couldn’t read your contacts: </ErrorText>
      <Group>
        <div className="space-y-2 p-3">
          <div
            className="grid grid-cols-[1fr_1fr_1fr_1.3fr_auto] gap-2 text-xs font-medium text-muted"
            aria-hidden="true"
          >
            <span>GitHub username</span>
            <span>Name</span>
            <span>Slack</span>
            <span>Email</span>
            <span className="w-28" />
          </div>
          {stored.map((c) => (
            <ContactRow
              key={c.login.toLowerCase()}
              stored={fieldsOf(c)}
              onSaved={(list) => {
                contacts.set(() => list)
              }}
            />
          ))}
          <ContactRow
            key={`new-${String(stored.length)}`}
            stored={null}
            onSaved={(list) => {
              contacts.set(() => list)
            }}
          />
        </div>
      </Group>
      <Note>
        Kept on this Mac only, and never sent anywhere. Leaving every field but the username empty deletes one.
      </Note>
    </div>
  )
}

interface ContactRowProps {
  // stored is the contact the row edits, or null for the row that adds one.
  stored: Fields | null
  // onSaved receives every contact as stored after a save or a delete.
  onSaved: (contacts: Contact[]) => void
}

// ContactRow is one contact of the section, its fields editable in place: Save stores what
// changed, Delete forgets it. The row that adds one takes a username too.
function ContactRow({ stored, onSaved }: ContactRowProps) {
  const id = useId()
  const [fields, setFields] = useState<Fields>(stored ?? blank)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const adding = stored === null
  const changed = !sameFields(fields, stored ?? blank)
  const who = adding ? 'the new contact' : `@${fields.login}`

  const set = (key: keyof Fields) => (e: { target: { value: string } }) => {
    const value = e.target.value

    setFields((f) => ({ ...f, [key]: value }))
    setError('')
  }

  const run = async (call: Promise<Contact[]>) => {
    setBusy(true)
    setError('')

    const result = await attempt(call)

    setBusy(false)

    if (!result.ok) {
      setError(result.error)

      return
    }

    if (adding) {
      setFields(blank)
    }

    onSaved(result.data)
  }

  const save = () => {
    void run(saveContact({ ...fields, githubName: '', saved: false, updatedAt: '' }))
  }

  return (
    <form
      noValidate
      className="space-y-1"
      onSubmit={(e) => {
        e.preventDefault()
        if (changed && fields.login.trim() !== '') {
          save()
        }
      }}
    >
      <div className="grid grid-cols-[1fr_1fr_1fr_1.3fr_auto] items-center gap-2">
        <input
          aria-label={adding ? 'GitHub username of a new contact' : `GitHub username of @${fields.login}`}
          value={fields.login}
          readOnly={!adding}
          disabled={busy}
          placeholder={adding ? 'octocat' : ''}
          spellCheck={false}
          onChange={set('login')}
          className={`${fieldClass} w-full text-xs ${adding ? 'text-text' : 'text-muted'}`}
        />
        <input
          aria-label={`Name of ${who}`}
          value={fields.name}
          disabled={busy}
          placeholder="Their name"
          onChange={set('name')}
          className={`${fieldClass} w-full text-xs text-text`}
        />
        <input
          aria-label={`Slack name of ${who}`}
          value={fields.slack}
          disabled={busy}
          placeholder="@handle"
          spellCheck={false}
          onChange={set('slack')}
          className={`${fieldClass} w-full text-xs text-text`}
        />
        <input
          aria-label={`Email of ${who}`}
          type="email"
          value={fields.email}
          disabled={busy}
          placeholder="name@example.com"
          spellCheck={false}
          onChange={set('email')}
          aria-describedby={error === '' ? undefined : `${id}-error`}
          className={`${fieldClass} w-full text-xs text-text`}
        />
        <div className="flex w-28 justify-end gap-1">
          <button
            type="submit"
            disabled={busy || !changed || fields.login.trim() === ''}
            className={`${primaryButtonClass} px-2 py-0.5 text-xs`}
          >
            {adding ? 'Add' : 'Save'}
          </button>
          {!adding && (
            <button
              type="button"
              aria-label={`Delete @${fields.login}`}
              disabled={busy}
              onClick={() => {
                void run(deleteContact(fields.login))
              }}
              className={`${buttonClass} px-2 py-0.5 text-xs`}
            >
              Delete
            </button>
          )}
        </div>
      </div>
      <ErrorText id={`${id}-error`} error={error} />
    </form>
  )
}

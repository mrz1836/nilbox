import { viaWords, type WaitingAuthor } from '../lib/nudge'
import { formatAge, formatAgo } from '../lib/time'
import { useNowAs } from '../lib/useNow'
import { useQuery } from '../lib/useQuery'
import { listContacts, type Contact } from '../platform'
import { ConfirmDialog } from './ConfirmDialog'
import { chipClass, ErrorText, smallButtonClass } from './controls'

export interface WaitingDialogProps {
  // people are those with pull requests waiting on them (waitingAuthors), in its order.
  people: readonly WaitingAuthor[]
  // onNudge opens the Nudge dialog for the person with login author, every pull request of
  // theirs ticked; onClose closes the list.
  onNudge: (author: string) => void
  onClose: () => void
}

// WaitingDialog is the Waiting on people list: everyone with pull requests the user asked
// for changes on and they haven't pushed to since, snoozed ones too, each with how many,
// when the user last nudged them and where, or how long they've been quiet, the ways the
// user keeps to reach them, and a Nudge button that opens the Nudge dialog for all of their
// pull requests at once. After a nudge, or its Cancel, the list comes back, so the user can
// go down it.
export function WaitingDialog({ people, onNudge, onClose }: WaitingDialogProps) {
  const contacts = useQuery(() => listContacts(), [])
  const byLogin = new Map((contacts.data ?? []).map((c) => [c.login.toLowerCase(), c]))

  return (
    <ConfirmDialog
      title={`Waiting on ${String(people.length)} ${people.length === 1 ? 'person' : 'people'}`}
      confirmLabel="Done"
      cancelLabel={null}
      tone="primary"
      size="wide"
      onConfirm={onClose}
      onCancel={onClose}
    >
      <div className="space-y-3">
        <p>Pull requests you asked for changes on that their authors haven’t pushed to since, snoozed ones too.</p>
        <ErrorText error={contacts.error}>Couldn’t read your contacts: </ErrorText>
        {people.length === 0 ? (
          <p className="text-muted">No one. Everything you asked for changes on has moved.</p>
        ) : (
          <ul className="max-h-96 divide-y divide-border overflow-y-auto">
            {people.map((p) => (
              <WaitingRow
                key={p.author}
                person={p}
                contact={byLogin.get(p.author.toLowerCase())}
                onNudge={() => {
                  onNudge(p.author)
                }}
              />
            ))}
          </ul>
        )}
      </div>
    </ConfirmDialog>
  )
}

interface WaitingRowProps {
  person: WaitingAuthor
  contact: Contact | undefined
  onNudge: () => void
}

// WaitingRow is one person of the list.
function WaitingRow({ person, contact, onNudge }: WaitingRowProps) {
  const { author, items, last } = person
  const since = items.reduce((a, b) => (a === '' || Date.parse(b.updatedAt) > Date.parse(a) ? b.updatedAt : a), '')
  const waited = useNowAs((now) =>
    last.at === ''
      ? `quiet for ${formatAge(now, since)}`
      : `you nudged them${viaWords(last.via)} ${formatAgo(now, last.at)}`,
  )
  const name = contact === undefined ? '' : contact.name === '' ? contact.githubName : contact.name
  const snoozed = items.filter((i) => i.snoozedUntil !== '').length

  return (
    <li className="flex items-center gap-3 py-2">
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium text-text">
          {name === '' ? `@${author}` : name}
          {name !== '' && <span className="ml-1.5 font-normal text-muted">@{author}</span>}
        </p>
        <p className="truncate text-xs text-muted">
          {[
            items.length === 1 ? '1 pull request' : `${String(items.length)} pull requests`,
            ...(snoozed === 0 ? [] : [`${String(snoozed)} snoozed`]),
            waited,
          ].join(' · ')}
        </p>
      </div>
      {contact !== undefined && contact.slack !== '' && <span className={chipClass}>Slack</span>}
      {contact !== undefined && contact.email !== '' && <span className={chipClass}>Email</span>}
      <button type="button" aria-label={`Nudge @${author}`} onClick={onNudge} className={smallButtonClass}>
        Nudge
      </button>
    </li>
  )
}

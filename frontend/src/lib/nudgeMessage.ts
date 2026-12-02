// The messages a nudge sends outside GitHub: one on Slack, or an email, to the author of
// one or more pull requests the user asked for changes on, which the Nudge dialog writes for
// the user to read, change, and send themselves. Each is short and plain, in the user's own
// voice: a greeting, which pull requests, that they're back with the author, and a question,
// with no emoji and nothing a person wouldn't write. Pure functions of what they're given.

import type { Contact, InboxItem } from '../platform'

// greetingName is what a message calls the person: the first word of the name the user
// saved for them, or else of GitHub's name for them, or '' when there is neither.
export function greetingName(contact: Pick<Contact, 'name' | 'githubName'> | null): string {
  if (contact === null) {
    return ''
  }

  const name = contact.name.trim() === '' ? contact.githubName : contact.name

  return name.trim().split(/\s+/)[0] ?? ''
}

// shortRepo names a pull request's repository without its owner, as "example-repo".
function shortRepo(item: InboxItem): string {
  return item.repo.slice(item.repo.indexOf('/') + 1)
}

// refOf names a pull request as "example-repo #7".
export function refOf(item: InboxItem): string {
  return `${shortRepo(item)} #${String(item.number)}`
}

// itemNotes are what else stands in the way of a pull request merging that its author can
// fix, as the inbox last read it: a merge conflict, and failing checks.
export function itemNotes(item: InboxItem): string[] {
  const d = item.details
  const notes: string[] = []

  if (d === null) {
    return notes
  }

  if (d.mergeable === 'CONFLICTING') {
    notes.push('merge conflict')
  }

  if (d.checks.failed === 1) {
    notes.push('failing check')
  } else if (d.checks.failed > 1) {
    notes.push(`${String(d.checks.failed)} failing checks`)
  }

  return notes
}

// hello greets the person, "Hi Joe" or "Hi" without a name.
function hello(name: string): string {
  return name === '' ? 'Hi' : `Hi ${name}`
}

// alsoSentence says what else one pull request needs, as "It also has a merge conflict.",
// or '' with nothing.
function alsoSentence(notes: readonly string[]): string {
  if (notes.length === 0) {
    return ''
  }

  const said = notes.map((n) => (/^\d/.test(n) ? n : `a ${n}`))

  return ` It also has ${said.join(' and ')}.`
}

// listLine is one pull request of a list: its reference and title, with what else it needs.
function listLine(item: InboxItem, bullet: string): string {
  const notes = itemNotes(item)
  const extra = notes.length === 0 ? '' : ` (${notes.join(', ')})`

  return `${bullet} ${refOf(item)}: ${item.title}${extra}\n  ${item.url}`
}

// The question every message asks.
const ask = 'Could you take a look when you have a chance?'

// slackMessage is a message on Slack to the author of items, never empty, greeting them by
// name: one pull request in a sentence with its link below it, or several as a list.
export function slackMessage(name: string, items: readonly InboxItem[]): string {
  const [first] = items

  if (first === undefined) {
    return ''
  }

  if (items.length === 1) {
    return (
      `${hello(name)}, following up on ${refOf(first)}, ${first.title}. ` +
      `I requested some changes there, so it's back with you.${alsoSentence(itemNotes(first))} ${ask}\n` +
      first.url
    )
  }

  return (
    `${hello(name)}, following up on these PRs where I requested changes. They're back with you:\n\n` +
    items.map((item) => listLine(item, '•')).join('\n') +
    `\n\n${ask}`
  )
}

// Email is an email's subject and body.
export interface Email {
  subject: string
  body: string
}

// emailMessage is an email to the author of items, never empty, greeting them by name: its
// subject names the one pull request, or how many, and its body says what slackMessage
// says, as a letter, signed off with thanks for the mail app's signature to follow.
export function emailMessage(name: string, items: readonly InboxItem[]): Email {
  const [first] = items

  if (first === undefined) {
    return { subject: '', body: '' }
  }

  if (items.length === 1) {
    return {
      subject: `Following up on ${refOf(first)}`,
      body:
        `${hello(name)},\n\n` +
        `Following up on ${refOf(first)}, ${first.title}. I requested some changes there, so it's back ` +
        `with you.${alsoSentence(itemNotes(first))} ${ask}\n\n${first.url}\n\nThanks`,
    }
  }

  return {
    subject: `Following up on ${String(items.length)} PRs`,
    body:
      `${hello(name)},\n\n` +
      `Following up on these PRs where I requested changes. They're back with you:\n\n` +
      items.map((item) => listLine(item, '-')).join('\n') +
      `\n\n${ask}\n\nThanks`,
  }
}

// mailtoURL is the address that opens a new email in the user's mail app, to to, with
// subject and body filled in: each part percent-encoded, a space as %20, which every mail
// app reads, and a line break as %0D%0A, as RFC 6068 has it; the address keeps its @.
export function mailtoURL(to: string, subject: string, body: string): string {
  const encode = (s: string) => encodeURIComponent(s.replace(/\r?\n/g, '\r\n'))

  return `mailto:${encode(to).replace(/%40/g, '@')}?subject=${encode(subject)}&body=${encode(body)}`
}

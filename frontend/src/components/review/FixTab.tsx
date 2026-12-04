import type { ReactNode } from 'react'

import { agentSummary, authorNotes, fixGroups, fixWords, itemParts, noticeWords } from '../../lib/fixes'
import { stateLabel } from '../../lib/sessions'
import { useQuery } from '../../lib/useQuery'
import { openExternal, sessionLastWords, type AgentSession, type FixItem, type FixPass } from '../../platform'
import { buttonClass, captionClass, linkClass } from '../controls'
import { CheckIcon, DotIcon, HandIcon } from '../icons'
import { Markdown } from '../Markdown'

export interface FixTabProps {
  // pass is the newest fix pass on the pull request, and session the session it is followed
  // through, when the sheet has it; agent names its agent, as in "Claude".
  pass: FixPass
  session: AgentSession | undefined
  agent: string
  // onUse puts the checklist into the review's text, and onNotes adds the issues left for
  // the author to it.
  onUse: (text: string) => void
  onNotes: (text: string) => void
}

// FixTab is the review sheet's Fix tab: everything a fix pass found, sorted into what its
// agent fixed, with each fix's commit, what it left for the author, with why, and what it
// hasn't fixed yet, then what the agent said around its list, read in full from its own
// files on this Mac, with the list left out. Use the checklist as your review puts the list
// into the review's text, without the marker the agent wrote above it; Add them to your
// review adds the issues left for the author. What to do next is the banner's, above the
// tabs (FixBanner).
export function FixTab({ pass, session, agent, onUse, onNotes }: FixTabProps) {
  const groups = fixGroups(pass)
  // The agent's whole last message, read again as the pass changes, for what it said
  // around its list.
  const words = useQuery(() => sessionLastWords(pass.followId), [pass.followId, pass.text, session?.state])
  const summary = words.data === undefined ? '' : agentSummary(words.data.text)
  const told = noticeWords(pass)

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <header className="space-y-1">
        <h2 className="text-base font-semibold">{pass.listed ? fixWords(pass) : 'No list yet'}</h2>
        <p className="text-sm text-muted">
          {[
            session === undefined ? agent : `${agent} · ${stateLabel(session.state)}`,
            pass.fixed > 0 ? (pass.pushed ? 'pushed' : 'not pushed yet') : '',
            told,
          ]
            .filter((part) => part !== '')
            .join(' · ')}
          {pass.notice.commentUrl !== '' && (
            <>
              {' · '}
              <button
                type="button"
                onClick={() => {
                  openExternal(pass.notice.commentUrl)
                }}
                className={linkClass}
              >
                View your comment
              </button>
            </>
          )}
        </p>
      </header>

      {pass.nothing && <p className="text-sm">{agent} found nothing to fix.</p>}

      <FixGroup title="Fixed" items={groups.fixed} icon={<CheckIcon className="size-4 text-success" />} />
      <FixGroup
        title="Left for the author"
        items={groups.forAuthor}
        icon={<HandIcon className="size-4 text-caution" />}
        footer={
          <button
            type="button"
            onClick={() => {
              onNotes(authorNotes(pass))
            }}
            className={buttonClass}
          >
            Add them to your review
          </button>
        }
      />
      <FixGroup title="Still to fix" items={groups.open} icon={<DotIcon className="size-4 text-muted" />} />

      <section className="space-y-2">
        <h3 className={captionClass}>What {agent} said</h3>
        {words.error !== '' ? (
          <p className="text-sm text-danger">{words.error}</p>
        ) : summary === '' ? (
          <p className="text-sm text-muted">{words.pending ? 'Reading…' : 'Nothing besides its list.'}</p>
        ) : (
          <Markdown text={summary} />
        )}
      </section>

      {pass.listed && !pass.nothing && (
        <div>
          <button
            type="button"
            onClick={() => {
              onUse(pass.text)
            }}
            className={buttonClass}
          >
            Use the checklist as your review
          </button>
        </div>
      )}
    </div>
  )
}

// FixGroup is one of the Fix tab's groups of issues, with a count in its title, each issue
// beside icon, what is wrong, why it was left for the author when the agent said, and the
// commit that fixed it; nothing when it holds none.
function FixGroup({
  title,
  items,
  icon,
  footer,
}: {
  title: string
  items: readonly FixItem[]
  icon: ReactNode
  footer?: ReactNode
}) {
  if (items.length === 0) {
    return null
  }

  return (
    <section aria-label={title} className="space-y-2">
      <h3 className={captionClass}>
        {title} · {items.length}
      </h3>
      <ul className="space-y-2">
        {items.map((it, i) => {
          const { what, why } = itemParts(it.text)

          return (
            <li key={`${String(i)}:${it.text}`} className="flex gap-2.5 rounded-md border border-border p-3">
              <span className="mt-0.5 shrink-0">{icon}</span>
              <div className="min-w-0 flex-1 space-y-1">
                <Markdown text={what} />
                {why !== '' && <Markdown text={why} className="text-muted" />}
              </div>
              {it.commit !== '' && <code className="shrink-0 text-xs text-muted">{it.commit}</code>}
            </li>
          )
        })}
      </ul>
      {footer}
    </section>
  )
}

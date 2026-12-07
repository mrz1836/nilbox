import type { ReactNode } from 'react'

import { agentSummary, fixGroups, fixWords, itemParts, noticeWords } from '../../lib/fixes'
import { stateLabel } from '../../lib/sessions'
import { useQuery } from '../../lib/useQuery'
import {
  openExternal,
  sessionLastWords,
  type AgentSession,
  type FixAmendment,
  type FixItem,
  type FixPass,
} from '../../platform'
import { captionClass, linkClass, smallButtonClass } from '../controls'
import { CheckIcon, DotIcon, HandIcon, PencilIcon } from '../icons'
import { Markdown } from '../Markdown'

export interface FixTabProps {
  // pass is the newest fix pass on the pull request, and session the session it is followed
  // through, when the sheet has it; agent names its agent, as in "Claude".
  pass: FixPass
  session: AgentSession | undefined
  agent: string
  // onUse puts the checklist into the review's text.
  onUse: (text: string) => void
}

// FixTab is the review sheet's Fix tab: everything a fix pass found, what the user decides on
// first. What its agent left for the author comes by how it rated it: what blocks the merge,
// what doesn't, and what a list from before the ratings left unrated; then what it hasn't
// fixed yet, and what it fixed, each with its commit. Each group's caption says what puts an
// issue there, the threshold the Fix prompt sets. Last comes what the agent said around its
// list, read in full from its own files on this Mac, with the list left out. Use the
// checklist as your review puts the list into the review's text, without the marker the
// agent wrote above it. The review the pass recommends, and the button that sets it up, are
// the banner's, above the tabs (FixBanner).
export function FixTab({ pass, session, agent, onUse }: FixTabProps) {
  const groups = fixGroups(pass)
  // The agent's whole last message, read again as the pass changes, for what it said
  // around its list.
  const words = useQuery(() => sessionLastWords(pass.followId), [pass.followId, pass.text, session?.state])
  const summary = words.data === undefined ? '' : agentSummary(words.data.text)
  const told = noticeWords(pass)

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <header className="space-y-1">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-base font-semibold">{pass.listed ? fixWords(pass) : 'No list yet'}</h2>
          {pass.listed && !pass.nothing && (
            <button
              type="button"
              onClick={() => {
                onUse(pass.text)
              }}
              className={smallButtonClass}
            >
              Use the checklist as your review
            </button>
          )}
        </div>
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

      <FixGroup
        title="Blocks the merge"
        caption="Left for the author: something goes wrong if it merges as it is."
        items={groups.blocking}
        icon={<HandIcon className="size-4 text-warning" />}
      />
      <FixGroup
        title="Not blocking"
        caption="Left for the author: follow-ups and small things they can take or leave."
        items={groups.minor}
        icon={<HandIcon className="size-4 text-muted" />}
      />
      <FixGroup
        title="Left for the author"
        caption="Not rated: whether each blocks the merge is your call."
        items={groups.unrated}
        icon={<HandIcon className="size-4 text-caution" />}
      />
      <FixGroup title="Still to fix" items={groups.open} icon={<DotIcon className="size-4 text-muted" />} />
      <FixGroup title="Fixed" items={groups.fixed} icon={<CheckIcon className="size-4 text-success" />} />
      <Amendments lines={pass.amendments} written={pass.notice.inBody} />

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
    </div>
  )
}

// amendmentTexts are the lines the agent added to the description as markdown, one for each
// line with the lines nested under it as a list below it, as the description shows them; a
// nested line with none above it stands alone.
function amendmentTexts(lines: readonly FixAmendment[]): string[] {
  const groups: { line: string; under: string[] }[] = []

  for (const added of lines) {
    const last = groups.at(-1)

    if (added.nested && last !== undefined) {
      last.under.push(added.text)
    } else {
      groups.push({ line: added.text, under: [] })
    }
  }

  return groups.map(({ line, under }) =>
    under.length === 0 ? line : [line, '', ...under.map((text) => `- ${text}`)].join('\n'),
  )
}

// Amendments are the lines the agent added to the description, the Fix tab's last group,
// saying where they go, and whether they are there yet, written being whether the app's
// section is in the description; nothing when there are none. A line with lines nested
// under it shows them below it.
function Amendments({ lines: added, written }: { lines: readonly FixAmendment[]; written: boolean }) {
  if (added.length === 0) {
    return null
  }

  const lines = amendmentTexts(added)

  return (
    <section aria-label="Amended in the description" className="space-y-2">
      <div>
        <h3 className={captionClass}>Amended in the description · {lines.length}</h3>
        <p className="text-xs text-muted">
          {written
            ? 'Added at the end of the description, under the author’s own text, which stays as it is.'
            : 'Goes at the end of the description, under the author’s own text, once the author is told.'}
        </p>
      </div>
      <ul className="space-y-2">
        {lines.map((line, i) => (
          <li key={`${String(i)}:${line}`} className="flex gap-2.5 rounded-md border border-border p-3">
            <span className="mt-0.5 shrink-0">
              <PencilIcon className="size-4 text-accent" />
            </span>
            <div className="min-w-0 flex-1">
              <Markdown text={line} />
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

// FixGroup is one of the Fix tab's groups of issues, with a count in its title and what puts
// an issue there under it, each issue beside icon: what is wrong, why it was left for the
// author when the agent said, muted, and the commit that fixed it; nothing when it holds
// none.
function FixGroup({
  title,
  caption,
  items,
  icon,
}: {
  title: string
  caption?: string
  items: readonly FixItem[]
  icon: ReactNode
}) {
  if (items.length === 0) {
    return null
  }

  return (
    <section aria-label={title} className="space-y-2">
      <div>
        <h3 className={captionClass}>
          {title} · {items.length}
        </h3>
        {caption !== undefined && <p className="text-xs text-muted">{caption}</p>}
      </div>
      <ul className="space-y-2">
        {items.map((it, i) => {
          const { what, why } = itemParts(it.text)

          return (
            <li key={`${String(i)}:${it.text}`} className="flex gap-2.5 rounded-md border border-border p-3">
              <span className="mt-0.5 shrink-0">{icon}</span>
              <div className="min-w-0 flex-1 space-y-1">
                <Markdown text={what} />
                {why !== '' && <Markdown text={why} muted />}
              </div>
              {it.commit !== '' && <code className="shrink-0 text-xs text-muted">{it.commit}</code>}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

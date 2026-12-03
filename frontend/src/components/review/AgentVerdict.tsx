import { use, useState } from 'react'

import { attempt } from '../../lib/call'
import { fixWords, sessionFix } from '../../lib/fixes'
import { agentName } from '../../lib/launch'
import { sinceWhen, stateLabel } from '../../lib/sessions'
import { formatAgo } from '../../lib/time'
import { sessionLastWords, type AgentInfo, type AgentSession } from '../../platform'
import { FixesContext } from '../card/FixChip'
import { quietButtonClass } from '../controls'
import { Markdown } from '../Markdown'
import { RelativeTime } from '../RelativeTime'

export interface AgentVerdictProps {
  // sessions are the item's agent sessions, newest first.
  sessions: readonly AgentSession[] | undefined
  agents: readonly AgentInfo[]
  // onUse puts the verdict into the sheet's text, and useLabel names the button that does.
  onUse: (text: string) => void
  useLabel?: string
}

// AgentVerdict shows what the latest agent session on the item said: the agent, what it
// is doing, and its last message. Show all reads the whole message from the agent's own
// files on this Mac, and Use as review comment (or as useLabel says) puts it into the
// sheet's text, for the user to edit and send. An agent never reviews or comments on its
// own. A fix pass's session shows its checklist instead (FixesContext): each issue its
// agent found, ticked once fixed, which Use puts into the sheet's text as it is, without
// the marker the agent wrote above it.
export function AgentVerdict({ sessions, agents, onUse, useLabel = 'Use as review comment' }: AgentVerdictProps) {
  const latest = sessions?.[0]
  const fixes = use(FixesContext)
  const [full, setFull] = useState<{ id: string; text: string; partial: boolean } | null>(null)
  const [error, setError] = useState('')

  if (latest === undefined) {
    return null
  }

  const shown = full?.id === latest.id ? full : null
  const pass = sessionFix(fixes, latest)
  const list = pass?.listed === true ? pass : undefined
  const text = shown?.text ?? list?.text ?? latest.lastMessage
  // used is what Use puts into the sheet: a fix pass's list, never the message it came in.
  const used = list?.text ?? text

  return (
    <section aria-label="Agent verdict" className="space-y-1.5 rounded-md border border-border p-3">
      <p className="text-xs text-muted">
        <span className="font-medium text-text">{agentName(agents, latest.agent)}</span> · {stateLabel(latest.state)} ·{' '}
        <RelativeTime iso={sinceWhen(latest)} show={formatAgo} />
      </p>
      {list !== undefined && (
        <p className="text-xs font-medium text-text">
          {fixWords(list)}
          {list.fixed > 0 && (
            <span className="font-normal text-muted"> · {list.pushed ? 'pushed' : 'not pushed yet'}</span>
          )}
        </p>
      )}
      {text === '' ? <p className="text-xs text-muted">It hasn’t said anything yet.</p> : <Markdown text={text} />}
      {shown?.partial === true && <p className="text-xs text-muted">Only the start of the message could be read.</p>}
      {error !== '' && <p className="text-xs text-danger">{error}</p>}
      {text !== '' && (
        <div className="flex gap-2">
          {shown === null && (
            <button
              type="button"
              onClick={() => {
                void attempt(sessionLastWords(latest.id)).then((result) => {
                  if (result.ok) {
                    setError('')
                    setFull({ id: latest.id, ...result.data })
                  } else {
                    setError(result.error)
                  }
                })
              }}
              className={quietButtonClass}
            >
              Show all
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              onUse(used)
            }}
            className={quietButtonClass}
          >
            {useLabel}
          </button>
        </div>
      )}
    </section>
  )
}

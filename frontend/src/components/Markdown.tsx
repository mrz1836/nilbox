import type { ReactElement } from 'react'

import { renderMarkdown } from '../lib/markdown'
import { openExternal } from '../platform'

const BASE = 'markdown min-w-0 space-y-2 text-body leading-relaxed break-words'

export interface MarkdownProps {
  // text is the markdown, as GitHub holds it.
  text: string
  // className adds classes to the container's own.
  className?: string
  // muted shows the text in the muted color, for what reads as an aside, rather than the
  // text's own: a class can't set it over the container's.
  muted?: boolean
}

// Markdown shows text written in GitHub-flavoured markdown, such as a pull request's
// description, without loading anything it points to: its links open in the browser,
// and its images are links too (lib/markdown).
export function Markdown({ text, className, muted = false }: MarkdownProps): ReactElement {
  const base = `${BASE} ${muted ? 'text-muted' : 'text-text'}`

  return (
    <div className={className === undefined ? base : `${base} ${className}`}>
      {renderMarkdown(text, { openLink: openExternal })}
    </div>
  )
}

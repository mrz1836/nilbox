import { useId, useState, type ReactNode } from 'react'

import type { Choices } from '../lib/launchChoices'
import { terminalLabel } from '../lib/terminals'
import { useDebouncedQuery } from '../lib/useQuery'
import { counted } from '../lib/format'
import type { ItemKind, WorktreePlan } from '../platform'
import { ErrorText } from './controls'
import { ChevronDownIcon, ChevronRightIcon } from './icons'

// LaunchSubject is what a launch is for, as the launch options and their preview need it:
// an inbox item, by its kind, or a repository, whose launch has no item, as the Deps page's
// Upgrade starts one, by kind ''; whether its author is trusted, as a repository always is,
// since an outside contributor's item starts in plan mode until the override lifts it; and
// how its launch is planned without starting it. preview plans the launch the choices make,
// and key names everything else that plan is made with, such as the item and its situation,
// or the repository and its clone, so the preview plans again when any of it changes.
export interface LaunchSubject {
  kind: ItemKind | ''
  trusted: boolean
  key: string
  preview: (choices: Choices) => PromiseLike<Plan>
}

export interface LaunchPreviewSectionProps {
  // subject is what the launch is for, which plans it.
  subject: Pick<LaunchSubject, 'key' | 'preview'>
  // choices are the launch options' choices, which the preview plans with.
  choices: Choices
  // label is the button's words: Preview, unless the launch names it otherwise.
  label?: string
  // open and onToggle make the preview one of a dialog's one-line sections, of which one
  // opens at a time (DisclosureSection), its caller's to open and close; summary then says
  // what it holds while closed, and planned is the plan the caller asked for, which it
  // shows rather than asking again. Without them, it opens and closes on its own, and asks
  // for the plan while open, as the launch menu's Preview does.
  open?: boolean
  onToggle?: () => void
  summary?: ReactNode
  planned?: PreviewState
}

// PreviewState is what the preview shows: the plan still on its way, the plan, why it
// failed, or, for a caller's plan with nothing to plan yet, why not.
export type PreviewState =
  | { kind: 'loading' }
  | { kind: 'ready'; preview: Plan }
  | { kind: 'failed'; message: string }
  | { kind: 'none'; why: string }

// PlannedWorktree is what a plan does to the item's worktree, as the launch menu's Preview
// and a routine's both have it; baseFromSettings, which a routine's never sets, says a new
// worktree starts from the base branch the repository's launch defaults set.
export type PlannedWorktree = Pick<WorktreePlan, 'path' | 'branch' | 'base' | 'dirty'> &
  Partial<Pick<WorktreePlan, 'baseFromSettings'>> & { action: string }

// Plan is a launch planned and not started, as the launch menu's Preview and a routine's
// Preview both have it: the filled-in prompt, the worktree it makes or resumes, where it
// starts, its permissions, the changes to its environment (with the variables another
// agent session would hand down, which every launch unsets, apart in inherited), the
// command, and the terminal it opens in.
export interface Plan {
  prompt: string
  worktree: PlannedWorktree | null
  dir: string
  permission: string
  env: readonly string[]
  inherited: readonly string[]
  command: string
  terminal: string
}

// baseBranchNote follows a new worktree's base when it is the base branch the repository's
// launch defaults set, rather than its default branch.
export const baseBranchNote = ', this repository’s base branch'

// inheritedEntry says, in one entry, the variables another agent session would hand down
// that a launch unsets: "unset 15 inherited session variables".
export function inheritedEntry(names: readonly string[]): string {
  return `unset ${counted(names.length, 'inherited session variable', 'inherited session variables')}`
}

// worktreeLine says what the launch does to the item's worktree: "Creates … from the pull
// request's head", "Creates … from origin/develop, this repository's base branch", or
// "Resumes … · 2 uncommitted files".
export function worktreeLine(wt: PlannedWorktree): string {
  const from = wt.base === '' ? '' : ` from ${wt.base}${wt.baseFromSettings === true ? baseBranchNote : ''}`
  const dirty = wt.dirty > 0 ? ` · ${counted(wt.dirty, 'uncommitted file', 'uncommitted files')}` : ''

  switch (wt.action) {
    case 'create':
      return `Creates ${wt.path}${from}`
    case 'attach':
      return `Makes ${wt.path} again on ${wt.branch}, keeping its commits`
    case 'adopt':
      return `Takes over ${wt.path}${dirty}`
    default:
      return `Resumes ${wt.path}${dirty}`
  }
}

// PlannedLaunch shows a plan: the prompt as the session receives it, what it does to the
// worktree, where it starts with its permissions and the terminal it opens in, the changes
// to its environment, and the command. The prompt scrolls under a cap of its own, unless
// whole, as in a section that scrolls itself.
export function PlannedLaunch({ plan, whole = false }: { plan: Plan; whole?: boolean }) {
  return (
    <>
      <pre
        className={`${whole ? '' : 'max-h-44 overflow-y-auto'} rounded-md border border-border bg-background p-2.5 font-mono text-caption leading-[1.35rem] break-words whitespace-pre-wrap`}
      >
        {plan.prompt}
      </pre>
      {plan.worktree !== null && <p className="text-xs text-text">{worktreeLine(plan.worktree)}</p>}
      <p className="text-xs text-muted">
        In <span className="font-mono text-text">{plan.dir}</span> · {plan.permission}
        {plan.terminal !== '' && ` · opens in ${terminalLabel(plan.terminal, plan.terminal)}`}
      </p>
      {(plan.env.length > 0 || plan.inherited.length > 0) && (
        <p className="font-mono text-caption break-all text-muted">
          {plan.env.join(' · ')}
          {plan.inherited.length > 0 && (
            <>
              {plan.env.length > 0 && ' · '}
              <span title={plan.inherited.map((name) => `unset ${name}`).join('\n')}>
                {inheritedEntry(plan.inherited)}
              </span>
            </>
          )}
        </p>
      )}
      <code className="block rounded-md bg-raised px-2 py-1.5 font-mono text-caption leading-snug break-all text-text">
        {plan.command}
      </code>
    </>
  )
}

// usePlannedLaunch asks for subject's launch planned with choices, while enabled, again
// once the choices rest after a change. While they rest, it holds how the last ask went;
// once asked, it says it is planning. The choices count by what they hold, so choices made
// again alike ask nothing.
export function usePlannedLaunch(
  subject: Pick<LaunchSubject, 'key' | 'preview'>,
  choices: Choices,
  enabled: boolean,
): PreviewState {
  const planned = useDebouncedQuery(() => subject.preview(choices), [subject.key, JSON.stringify(choices)], 120, {
    enabled,
  })

  return planned.pending && !planned.waiting
    ? { kind: 'loading' }
    : planned.error !== ''
      ? { kind: 'failed', message: planned.error }
      : planned.data === undefined
        ? { kind: 'loading' }
        : { kind: 'ready', preview: planned.data }
}

// PreviewBody is a preview's plan as it stands: planning, why it failed, why there is
// nothing to plan, or the plan.
function PreviewBody({ state, whole }: { state: PreviewState; whole: boolean }) {
  switch (state.kind) {
    case 'loading':
      return <p className="text-xs text-muted">Planning the launch…</p>
    case 'failed':
      return <ErrorText error={state.message} />
    case 'none':
      return <p className="text-xs text-muted">{state.why}</p>
    case 'ready':
      return <PlannedLaunch plan={state.preview} whole={whole} />
  }
}

export interface DisclosureSectionProps {
  // id names the section's parts.
  id: string
  // title is its name, in small capitals; summary, after it, says what it holds, closed or
  // open.
  title: string
  summary: ReactNode
  open: boolean
  onToggle: () => void
  children: ReactNode
}

// DisclosureSection is one of a dialog's one-line sections, of which one opens at a time,
// as the caller's open and onToggle say: its heading, a button, its title in the prompt
// library's small capitals beside a line that says what it holds even while closed, and,
// open, what it holds under it, which scrolls inside the section, so a dialog of them never
// scrolls as a whole. Open, the section may shrink (min-h-0) to what the dialog leaves it,
// and never takes flex-1, which the desktop's WebKit would draw empty (see LaunchFrame).
export function DisclosureSection({ id, title, summary, open, onToggle, children }: DisclosureSectionProps) {
  return (
    <section
      data-section={title}
      aria-labelledby={`${id}-head`}
      className={`border-t border-border ${open ? 'flex min-h-0 flex-col' : ''}`}
    >
      <h3 className="shrink-0">
        <button
          id={`${id}-head`}
          type="button"
          aria-expanded={open}
          aria-controls={`${id}-body`}
          onClick={onToggle}
          className="flex w-full items-center gap-2.5 px-3.5 py-2 text-left transition-colors hover:bg-raised/60 short:py-1.5"
        >
          <span className="w-14 shrink-0 text-caption font-semibold tracking-wide text-text/80 uppercase">{title}</span>
          <span className="min-w-0 grow truncate text-xs text-muted">{summary}</span>
          <ChevronDownIcon
            className={`size-3.5 shrink-0 text-muted transition-transform ${open ? '' : '-rotate-90'}`}
          />
        </button>
      </h3>
      {open && (
        <div
          id={`${id}-body`}
          data-scroller
          className="flex min-h-0 flex-col gap-2 overflow-y-auto overscroll-contain px-3.5 pb-3"
        >
          {children}
        </div>
      )}
    </section>
  )
}

// LaunchPreviewSection is the launch menu's Preview: on request, it shows exactly what the
// launch would run, which is the filled-in prompt, the worktree it makes or resumes, where
// it starts, and the command. It reloads as the choices, or the subject, change. Given
// open and onToggle, it is one of a dialog's one-line sections (DisclosureSection), which
// says what it holds while closed (summary) and shows the prompt whole, its section
// scrolling.
export function LaunchPreviewSection({
  subject,
  choices,
  label = 'Preview',
  open: shown,
  onToggle,
  summary,
  planned,
}: LaunchPreviewSectionProps) {
  const id = useId()
  const [own, setOwn] = useState(false)
  const open = shown ?? own
  const asked = usePlannedLaunch(subject, choices, open && planned === undefined)
  const state = planned ?? asked

  if (shown !== undefined && onToggle !== undefined) {
    return (
      <DisclosureSection id={id} title={label} summary={summary} open={shown} onToggle={onToggle}>
        <PreviewBody state={state} whole />
      </DisclosureSection>
    )
  }

  return (
    <div className="border-t border-border">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={`${id}-preview`}
        onClick={() => {
          setOwn((was) => !was)
        }}
        className="flex w-full items-center gap-1.5 px-3.5 py-2 text-left text-body text-muted transition-colors hover:text-text"
      >
        <ChevronRightIcon className={`size-3.5 transition-transform ${open ? 'rotate-90' : ''}`} />
        {label}
      </button>
      {open && (
        <div id={`${id}-preview`} className="flex flex-col gap-2 px-3.5 pb-3">
          <PreviewBody state={state} whole={false} />
        </div>
      )}
    </div>
  )
}

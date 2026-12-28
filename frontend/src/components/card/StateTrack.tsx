import type { ReactNode } from 'react'

import { mergeMethodText } from '../../lib/nextStep'
import { checksSignal, reviewsSignal } from '../../lib/signals'
import type { FinishStep, InboxItem, ItemDetails } from '../../platform'
import { AutopilotIcon, CheckIcon, ClockIcon, ConflictIcon, RereviewIcon, XIcon } from '../icons'
import { StatusDot } from '../StatusDot'

// Look is how a step's circle is drawn: in a color with a faint tint of it behind (ok,
// bad, rereview, held), a still ring (waiting, dashed; none, dotted), a dashed one in the
// success color (auto, for auto-merge), or a warning ring with a moving dot (running).
export type Look = 'ok' | 'bad' | 'now' | 'rereview' | 'held' | 'running' | 'waiting' | 'none' | 'auto'

// looks are each look's circle, spelled out in full so Tailwind finds them. A tint is mixed
// over the surface so the line joining the steps never shows through it.
const looks: Readonly<Record<Look, string>> = {
  ok: 'border-success text-success wash-success',
  bad: 'border-danger text-danger wash-danger',
  rereview: 'border-accent text-accent wash-accent',
  now: 'border-accent bg-surface text-accent',
  held: 'border-warning text-warning wash-warning',
  running: 'border-warning/22 bg-surface text-warning',
  waiting: 'border-dashed border-muted/75 bg-surface text-muted/75',
  none: 'border-dotted border-muted/45 bg-surface text-muted/45',
  auto: 'border-dashed border-success bg-surface text-success',
}

const iconClass = 'size-2.5 [stroke-width:2.4]'

// stepClass is a step's circle, before its look.
const stepClass = 'relative grid size-4.75 shrink-0 place-items-center rounded-full border-[1.5px]'

// TrackStep is one step of the track: how it looks, what it shows inside (nothing for a
// ring), and the sentence that says it. state names what it stands for, which data-state
// carries.
export interface TrackStep {
  state: string
  look: Look
  icon: ReactNode
  sentence: string
}

// lookIcon is what a step of a look shows inside its circle, as the inbox's key explains
// each (card/CardGuide): a tick for fine, a cross for failing, a clock for waiting for
// approval, a dot swelling for running, the re-review and auto-merge marks, and nothing
// for a ring that waits or has nothing to say yet.
export function lookIcon(look: Look): ReactNode {
  switch (look) {
    case 'ok':
      return <CheckIcon className={iconClass} />
    case 'bad':
      return <XIcon className={iconClass} />
    case 'rereview':
      return <RereviewIcon className={iconClass} />
    case 'held':
      return <ClockIcon className={iconClass} />
    case 'running':
      return <StatusDot color="bg-warning" ping />
    case 'now':
      return <StatusDot color="bg-accent" />
    case 'auto':
      return <AutopilotIcon className={iconClass} />
    case 'waiting':
    case 'none':
      return null
  }
}

// checksStep is the checks' step: the checks signal's kind, and its sentence.
function checksStep(d: ItemDetails): TrackStep {
  const signal = checksSignal(d.checks)

  switch (signal.kind) {
    case 'passed':
      return { state: 'passed', look: 'ok', icon: <CheckIcon className={iconClass} />, sentence: signal.long }
    case 'failed':
      return { state: 'failed', look: 'bad', icon: <XIcon className={iconClass} />, sentence: signal.long }
    case 'awaiting':
      return {
        state: 'awaiting',
        look: 'held',
        icon: (
          <span data-checks-held className="inline-flex">
            <ClockIcon className={iconClass} />
          </span>
        ),
        sentence: signal.long,
      }
    case 'pending':
      return {
        state: 'pending',
        look: 'running',
        icon: (
          <span data-checks-running className="inline-flex">
            <StatusDot color="bg-warning" ping />
          </span>
        ),
        sentence: signal.long,
      }
    case 'none':
      return { state: 'none', look: 'none', icon: null, sentence: signal.long }
  }
}

// reviewStepText says where a pull request's reviews stand: that the author pushed since
// the user asked for changes, before anything else, or else the reviews signal's sentence.
export function reviewStepText(d: ItemDetails): string {
  if (d.pushedSinceReview) {
    const again = d.reviewRequestedAgain ? ', and asked for your review again' : ''

    return `You asked for changes, and the author pushed since${again}`
  }

  return reviewsSignal(d.reviews).long
}

// reviewStep is the review's step: re-review first, then the reviews signal's kind.
function reviewStep(d: ItemDetails): TrackStep {
  const sentence = reviewStepText(d)

  if (d.pushedSinceReview) {
    return { state: 'rereview', look: 'rereview', icon: <RereviewIcon className={iconClass} />, sentence }
  }

  switch (reviewsSignal(d.reviews).kind) {
    case 'approved':
      return { state: 'approved', look: 'ok', icon: <CheckIcon className={iconClass} />, sentence }
    case 'changes':
      return { state: 'changes', look: 'bad', icon: <XIcon className={iconClass} />, sentence }
    case 'waiting':
      return { state: 'waiting', look: 'waiting', icon: null, sentence }
  }
}

// mergeStepText says whether a pull request can merge: its conflicts, its auto-merge, or
// what GitHub has worked out.
export function mergeStepText(d: ItemDetails): string {
  if (d.mergeable === 'CONFLICTING') {
    return 'Conflicts with its base branch'
  }

  if (d.autoMerge !== '') {
    return `Auto-merge is on: ${mergeMethodText(d.autoMerge)}`
  }

  return d.mergeable === 'MERGEABLE' ? 'No conflicts' : 'GitHub is still working out whether it can merge'
}

// mergeStep is the merge's step.
function mergeStep(d: ItemDetails): TrackStep {
  const sentence = mergeStepText(d)

  if (d.mergeable === 'CONFLICTING') {
    return { state: 'conflicts', look: 'bad', icon: <ConflictIcon className={iconClass} />, sentence }
  }

  if (d.autoMerge !== '') {
    return { state: 'auto', look: 'auto', icon: <AutopilotIcon className={iconClass} />, sentence }
  }

  return d.mergeable === 'MERGEABLE'
    ? { state: 'mergeable', look: 'ok', icon: <CheckIcon className={iconClass} />, sentence }
    : { state: 'unknown', look: 'waiting', icon: null, sentence }
}

// ring is a step a draft, or a card whose details haven't arrived, draws as a dotted
// ring, keeping its sentence.
function ring(sentence: string): TrackStep {
  return { state: 'none', look: 'none', icon: null, sentence }
}

const names = ['checks', 'review', 'merge'] as const

// finishSteps are the three steps left of a security advisory once its fix merged, in order,
// each with what it says done and not.
const finishSteps: readonly { step: FinishStep; done: string; left: string }[] = [
  { step: 'release', done: 'Its fix is released', left: 'Its fix isn’t released yet' },
  { step: 'versions', done: 'Its versions are set', left: 'Its versions aren’t set yet' },
  { step: 'publish', done: 'It is published', left: 'It isn’t published yet' },
]

// finishTrack is where a security advisory stands once its fix merged: the steps before the
// one it waits on ticked, that one in the accent, and the rest dashed. A report nobody
// accepted yet waits on that ahead of all three.
function finishTrack(waits: FinishStep): NamedStep[] {
  const at = finishSteps.findIndex((s) => s.step === waits)

  return finishSteps.map(({ step, done, left }, i) => {
    const look: Look = i < at ? 'ok' : i === at ? 'now' : 'waiting'

    return { name: step, state: look, look, icon: lookIcon(look), sentence: look === 'ok' ? done : left }
  })
}

// trackOf is a pull request's three steps, and the sentence that says them all. A draft's
// review and merge are dotted rings; while the details load, all three are, and the
// sentence says they aren't read yet. One that merged and has its security advisory left to
// finish shows that instead (finishTrack).
function trackOf(item: InboxItem): { shown: NamedStep[]; sentence: string } {
  if (item.finish !== null) {
    const shown = finishTrack(item.finish.step)

    return { shown, sentence: `The advisory: ${shown.map((s) => s.sentence).join('. ')}.` }
  }

  const d = item.details
  const steps =
    d === null
      ? null
      : item.isDraft
        ? [checksStep(d), ring(reviewStepText(d)), ring(mergeStepText(d))]
        : [checksStep(d), reviewStep(d), mergeStep(d)]

  return {
    shown: names.map((name, i) => ({ ...(steps?.[i] ?? ring('')), name })),
    sentence:
      steps === null ? 'Checks, review, and merge: not read yet' : `${steps.map((s) => s.sentence).join('. ')}.`,
  }
}

// NamedStep is a step of a track with its name, which data-step carries.
export type NamedStep = TrackStep & { name: string }

export interface TrackProps {
  steps: readonly NamedStep[]
  // sentence says every step, for a screen reader, on a track whose steps aren't titled.
  sentence?: string
  // titled gives each step its sentence as its hover title and its accessible name, on a
  // track no hover control covers, as the Security tab's card's is.
  titled?: boolean
}

// Track is steps in a row joined by a line, each a circle in its look with its mark: the
// inbox card's track of a pull request (StateTrack), and the Security tab's card's of
// where its fix stands. Untitled, a screen reader reads sentence, the steps' together;
// titled, each step is an image named by its sentence, which its hover title says too.
export function Track({ steps, sentence = '', titled = false }: TrackProps) {
  return (
    <div data-guide="track" className="relative flex items-center gap-2.75">
      <span aria-hidden="true" className="absolute inset-x-2.5 top-1/2 h-px -translate-y-1/2 bg-border" />
      {steps.map((step) =>
        titled ? (
          <span
            key={step.name}
            role="img"
            aria-label={step.sentence}
            title={step.sentence}
            data-step={step.name}
            data-state={step.state}
            className={`${stepClass} ${looks[step.look]}`}
          >
            {step.icon}
          </span>
        ) : (
          <span
            key={step.name}
            aria-hidden="true"
            data-step={step.name}
            data-state={step.state}
            className={`${stepClass} ${looks[step.look]}`}
          >
            {step.icon}
          </span>
        ),
      )}
      {!titled && <span className="sr-only">{sentence}</span>}
    </div>
  )
}

// StateTrack is where a pull request stands, as three steps in a row joined by a line:
// its checks, its review, and whether it can merge, each a circle with a mark in its
// color when it says something, and a ring when there is nothing yet to say. A draft shows
// its checks as they are and the other two as dotted rings; while the details load, all
// three are dotted rings, so the card keeps its shape. It has no tooltips, since the
// triage buttons cover it while the pointer is on the card: the peek has the numbers, and
// a screen reader reads each step's sentence. For one whose security advisory is left to
// finish, the steps are the advisory's: released, versions set, published.
export function StateTrack({ item }: { item: InboxItem }) {
  const { shown, sentence } = trackOf(item)

  return <Track steps={shown} sentence={sentence} />
}

// trackStepClass is a step's circle in a look, as the card guide's key draws the track's
// symbols.
export function trackStepClass(look: Look): string {
  return `${stepClass} ${looks[look]}`
}

// miniLooks are each look's dot in a compact card's track, spelled out in full so Tailwind
// finds them: filled for a tick, a cross, or a re-review; half-filled for runs held; a ring
// for running checks, with a ping swelling out of it; dashed while waiting, dotted with
// nothing to say; and a ring in the success color for auto-merge.
const miniLooks: Readonly<Record<Look, string>> = {
  ok: 'border-success bg-success',
  bad: 'border-danger bg-danger',
  rereview: 'border-accent bg-accent',
  now: 'border-accent bg-accent/45',
  held: 'border-warning bg-warning/45',
  running: 'border-warning',
  waiting: 'border-dashed border-muted opacity-80',
  none: 'border-dotted border-muted opacity-35',
  auto: 'border-success',
}

// MiniTrack is a compact card's track: the same three steps as StateTrack, each a small
// dot, with the three sentences in its one tooltip and for a screen reader.
export function MiniTrack({ item }: { item: InboxItem }) {
  const { shown, sentence } = trackOf(item)

  return (
    <span
      role="img"
      aria-label={sentence}
      title={sentence}
      className="relative z-10 inline-flex items-center justify-end gap-1.25"
    >
      {shown.map((step) => (
        <span
          key={step.name}
          aria-hidden="true"
          data-step={step.name}
          data-state={step.state}
          className={`relative block size-2.25 shrink-0 rounded-full border-[1.5px] ${miniLooks[step.look]}`}
        >
          {step.look === 'running' && (
            <span className="absolute -inset-[1.5px] rounded-full bg-warning [animation-duration:1.7s] motion-safe:animate-ping" />
          )}
        </span>
      ))}
    </span>
  )
}

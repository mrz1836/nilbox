import { useId, useState } from 'react'

import { modeHelp, modeLabels, modeOrder } from '../../../lib/autopilot'
import { counted } from '../../../lib/format'
import { isSaveKey, useKeyDown } from '../../../lib/keys'
import {
  canonical,
  costLine,
  dryRunWhy,
  goesPastRules,
  pastRulesToConfirm,
  sameDraft,
  sendsToGitHub,
  testedKeys,
  unshown,
} from '../../../lib/routineBuilder'
import { actsOn } from '../../../lib/routineKinds'
import { anyModalOpen } from '../../../lib/useModalDialog'
import { useMutation } from '../../../lib/useMutation'
import { useDebouncedQuery } from '../../../lib/useQuery'
import {
  describeRoutine,
  testRoutine,
  type AutopilotCatalog,
  type AutopilotClause,
  type AutopilotDraft,
  type AutopilotMode,
  type AutopilotPastRules,
  type AutopilotStepKind,
  type AutopilotSuggestions,
  type AutopilotTestResult,
} from '../../../platform'
import { buttonClass, fieldClass, primaryButtonClass, Segmented } from '../../controls'
import type { AgentKit } from './AgentStepBlock'
import { IfBlock } from './IfBlock'
import { LimitsBlock } from './LimitsBlock'
import { Notes, type BuilderKit } from './parts'
import { TestPanel, type Pinned } from './TestPanel'
import { ThenBlock } from './ThenBlock'
import { WatchBlock } from './WatchBlock'
import { WhenBlock } from './WhenBlock'

export interface RoutineBuilderProps {
  // draft is the routine as edited, and baseline as it was opened or last saved.
  draft: AutopilotDraft
  baseline: AutopilotDraft
  // isNew reports a routine not saved yet, whose mode is the draft's to choose.
  isNew: boolean
  // sentence is the routine's sentence as saved, shown until the draft's is read.
  sentence: string
  // mode is the routine's mode as saved, or the draft's for a new one; heldKinds are the
  // kinds of step the saved routine has that keep it in Dry run.
  mode: AutopilotMode
  heldKinds: readonly AutopilotStepKind[]
  catalog: AutopilotCatalog
  suggestions: AutopilotSuggestions
  viewer: string
  agentKit: AgentKit
  saving: boolean
  // saveError is why the last save failed, or ''.
  saveError: string
  onChange: (draft: AutopilotDraft) => void
  onSave: () => void
  onDiscard: () => void
  // describeDelay is how long the draft rests, in milliseconds, before Describe, which asks
  // GitHub nothing, reads it again.
  describeDelay?: number
  // suggested are conditions the item a routine is made from suggests, left for the user to
  // add, and pinned that item, which Test shows at the top.
  suggested?: readonly AutopilotClause[]
  pinned?: Pinned | undefined
  // pastRules is how the routine as saved stands on merging past the rules, '' for a new
  // one; pastRulesOn is Let routines merge your own pull requests past the rules, as
  // Settings has it, undefined until it is read; and onSettings opens Settings → Autopilot,
  // where it is.
  pastRules?: AutopilotPastRules
  pastRulesOn?: boolean | undefined
  onSettings?: (() => void) | undefined
}

// clauseWords say a suggested condition: "the labels has any of bug".
function clauseWords(catalog: AutopilotCatalog, c: AutopilotClause): string {
  const field = catalog.fields.find((f) => f.id === c.field)?.label ?? c.field
  const op = catalog.ops.find((o) => o.id === c.op)?.label ?? c.op
  const values = c.values ?? (c.value === undefined ? [] : [c.value])

  return [field, op, values.join(', ')].filter((w) => w !== '').join(' ')
}

// RoutineBuilder is the routine itself, laid out top to bottom in the order it runs: its
// name and, for a new one, its mode; the sentence it reads as, which rewrites itself as it
// is edited; WATCH, WHEN, IF, THEN, and LIMITS, each edited in place, with what is wrong
// where it is; and Test below, which tries the draft on its items now, only when asked,
// since its searches cost points. Save (⌘S) stores it once nothing is wrong; warnings never
// keep it from being saved. A saved routine whose Merge it may go past the rules, which the
// user hasn't confirmed as it is now, can be saved unchanged, to confirm it.
export function RoutineBuilder({
  draft,
  baseline,
  isNew,
  sentence,
  mode,
  heldKinds,
  catalog,
  suggestions,
  viewer,
  agentKit,
  saving,
  saveError,
  onChange,
  onSave,
  onDiscard,
  describeDelay = 300,
  suggested = [],
  pinned,
  pastRules = '',
  pastRulesOn,
  onSettings,
}: RoutineBuilderProps) {
  const id = useId()
  const spec = draft.spec
  // The draft is read again as the switch for merging past the rules changes, since its
  // warnings say whether it is on.
  const key = canonical({ spec, mode: draft.mode ?? mode, pastRulesOn })
  const described = useDebouncedQuery(
    () => describeRoutine({ ...draft, mode: draft.mode ?? mode }).then((d) => ({ key, d })),
    [key],
    describeDelay,
  )
  // The last reading stays until the next arrives, so an edit hides no problem and holds
  // no Save while the draft rests; Save checks the draft again whatever it showed.
  const current = described.data?.d
  const problems = current?.problems ?? []
  const warnings = current?.warnings ?? []
  // The last sentence that read stays while the draft has problems.
  const [lastSentence, setLastSentence] = useState(sentence)

  if (current !== undefined && current.sentence !== '' && current.sentence !== lastSentence) {
    setLastSentence(current.sentence)
  }

  const keys = testedKeys(draft.id ?? 0, spec)
  const ready = current !== undefined && problems.length === 0
  // A test runs only on asking, since its searches cost points; what it found stays, said to
  // be of an earlier draft once what it watches, fires on, checks, or fires once per changed
  // since, its warnings shown only while the steps are as tested, since they are by step.
  const tester = useMutation((d: AutopilotDraft) => testRoutine(d))
  const [tested, setTested] = useState<(ReturnType<typeof testedKeys> & { result: AutopilotTestResult }) | null>(null)
  const test = async () => {
    const asked = keys
    const result = await tester.run(draft)

    if (result.ok) {
      setTested({ ...asked, result: result.data })
    }
  }
  const lastTest = tested?.result
  const testCurrent = tested !== null && tested.key === keys.key
  const testWarnings = tested !== null && testCurrent && tested.steps === keys.steps ? tested.result.warnings : []
  const searchesTested = tested !== null && tested.watch === keys.watch
  const searchNotes = tested !== null && searchesTested ? tested.result.searches : []
  const kinds = actsOn(catalog, spec)
  // The item's suggestions not added yet, each one click away.
  const unused = suggested.filter((c) => !spec.conditions.of.some((have) => canonical(have) === canonical(c)))
  const kit: BuilderKit = {
    catalog,
    suggestions,
    viewer,
    problems,
    warnings: [...warnings, ...testWarnings],
    pastRules: {
      saved: pastRules,
      confirm: pastRulesToConfirm(spec, isNew ? undefined : { pastRules, spec: baseline.spec }),
      onSettings,
    },
  }
  const dirty = !sameDraft(draft, baseline)
  const named = draft.name.trim() !== ''
  // unconfirmed reports a saved routine whose Merge it may go past the rules that the user
  // hasn't confirmed as it is now: Save, which asks them to, needs no change first.
  const unconfirmed = !isNew && pastRules === 'needsTick' && goesPastRules(spec)
  const canSave = (dirty || isNew || unconfirmed) && named && ready && !saving
  const held = current?.dryRunOnly ?? heldKinds
  const describeError =
    !described.pending && described.error !== '' ? `Couldn’t read the routine: ${described.error}` : ''

  const set = (change: Partial<AutopilotDraft['spec']>) => {
    onChange({ ...draft, spec: { ...spec, ...change } })
  }

  // ⌘S saves while the tab shows: a hidden tab runs no effects, so it stops listening. A
  // dialog or a sheet open over the page, the question a save asks among them, keeps it.
  useKeyDown((e) => {
    if (isSaveKey(e)) {
      e.preventDefault()

      if (canSave && !anyModalOpen()) {
        onSave()
      }
    }
  })

  const status = (() => {
    if (saveError !== '') {
      return { tone: 'error' as const, text: saveError }
    }

    if (describeError !== '') {
      return { tone: 'error' as const, text: describeError }
    }

    if (saving) {
      return { tone: 'muted' as const, text: 'Saving…' }
    }

    if (dirty && !named) {
      return { tone: 'muted' as const, text: 'Give the routine a name to save it.' }
    }

    if (dirty && problems.length > 0) {
      return { tone: 'muted' as const, text: `Fix ${counted(problems.length, 'problem', 'problems')} to save.` }
    }

    if (!dirty && unconfirmed) {
      return { tone: 'muted' as const, text: 'Save to confirm it may merge past the rules.' }
    }

    return { tone: 'muted' as const, text: dirty ? 'Unsaved changes' : '' }
  })()

  const shownMode = held.length > 0 ? 'dryRun' : (draft.mode ?? mode)

  return (
    <div className="flex flex-col">
      <div className="flex flex-col gap-3 pb-3">
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-name`} className="text-xs font-medium text-muted">
            Name
          </label>
          <input
            id={`${id}-name`}
            value={draft.name}
            maxLength={80}
            aria-invalid={dirty && !named}
            aria-describedby={dirty && !named ? `${id}-status` : undefined}
            onChange={(e) => {
              onChange({ ...draft, name: e.target.value })
            }}
            className={`${fieldClass} max-w-md`}
          />
        </div>
        {isNew && (
          <div className="flex flex-wrap items-center gap-3">
            <Segmented
              label="Mode"
              value={shownMode}
              disabled={held.length > 0}
              options={modeOrder.map((m) => ({ value: m, label: modeLabels[m], title: modeHelp[m] }))}
              describedBy={`${id}-mode`}
              onChange={(m) => {
                onChange({ ...draft, mode: m })
              }}
            />
            <p id={`${id}-mode`} className="text-xs text-muted">
              {held.length > 0
                ? dryRunWhy(catalog, held)
                : `${modeHelp[shownMode]} It starts off: switch it on once it’s saved.`}
            </p>
          </div>
        )}
        {!isNew && held.length > 0 && heldKinds.length === 0 && (
          <p className="text-xs text-muted">{`Once saved, it runs in Dry run. ${dryRunWhy(catalog, held)}`}</p>
        )}
        <p
          aria-live="polite"
          className={`text-sm leading-relaxed ${current !== undefined && current.sentence === '' ? 'text-muted' : 'text-text'}`}
        >
          {lastSentence === '' ? 'The sentence it reads as shows here once it has every part it needs.' : lastSentence}
        </p>
        <Notes problems={unshown(problems, spec)} warnings={unshown(warnings, spec)} />
      </div>
      <WatchBlock
        kit={kit}
        sources={spec.watch.sources}
        onChange={(sources) => {
          set({ watch: { sources } })
        }}
        cost={lastTest === undefined ? '' : costLine(lastTest.estimate, !searchesTested)}
        tested={searchNotes}
      />
      <WhenBlock
        kit={kit}
        spec={spec}
        onChange={(trigger) => {
          set({ trigger })
        }}
      />
      <IfBlock
        kit={kit}
        kinds={kinds}
        conditions={spec.conditions}
        onChange={(conditions) => {
          set({ conditions })
        }}
      />
      {unused.length > 0 && (
        <div className="-mt-1 flex flex-wrap items-center gap-2 pb-3">
          <span className="text-xs text-muted">Suggested by the item:</span>
          {unused.map((c) => (
            <button
              key={canonical(c)}
              type="button"
              onClick={() => {
                set({ conditions: { ...spec.conditions, of: [...spec.conditions.of, structuredClone(c)] } })
              }}
              className={buttonClass}
            >
              {`+ ${clauseWords(catalog, c)}`}
            </button>
          ))}
        </div>
      )}
      <ThenBlock
        kit={kit}
        agentKit={agentKit}
        spec={spec}
        kinds={kinds}
        onChange={(steps) => {
          set({ steps })
        }}
      />
      <LimitsBlock
        kit={kit}
        limits={spec.limits}
        oncePer={catalog.triggers.find((t) => t.event === spec.trigger.event)?.oncePer ?? 'occurrence'}
        onChange={(limits) => {
          set({ limits })
        }}
      />
      <TestPanel
        result={lastTest}
        stale={tested !== null && !testCurrent}
        testing={tester.pending}
        error={tester.error}
        ready={ready}
        kinds={kinds}
        mode={shownMode}
        draft={draft}
        onTest={() => {
          void test()
        }}
        preview={ready && sendsToGitHub(spec) ? draft : undefined}
        pinned={pinned}
        saved={!isNew && !dirty}
      />
      <footer className="sticky bottom-0 flex items-center justify-end gap-2 border-t border-border bg-background py-3">
        <p
          id={`${id}-status`}
          role={status.tone === 'error' ? 'alert' : 'status'}
          className={`mr-auto min-w-0 truncate text-xs ${status.tone === 'error' ? 'text-danger' : 'text-muted'}`}
          title={status.text}
        >
          {status.text}
        </p>
        {(dirty || isNew) && (
          <button type="button" disabled={saving} onClick={onDiscard} className={buttonClass}>
            {isNew ? 'Cancel' : 'Discard'}
          </button>
        )}
        <button type="button" disabled={!canSave} onClick={onSave} title="Save (⌘S)" className={primaryButtonClass}>
          {isNew ? 'Create routine' : 'Save'}
        </button>
      </footer>
    </div>
  )
}

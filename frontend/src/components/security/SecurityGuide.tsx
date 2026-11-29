import { useId, useRef, useState } from 'react'

import { useModalDialog } from '../../lib/useModalDialog'
import { noSessionsById } from '../../lib/securitySessions'
import type { AgentInfo, SecurityCard, SecurityRow } from '../../platform'
import { iconButtonClass, sheetDialogClass } from '../controls'
import { XIcon } from '../icons'
import { SecurityCardView } from './SecurityCard'
import type { SecurityActions } from './SecurityRow'

// The Security tab's How to read, the card guide's pattern (card/CardGuide): the real card,
// drawn from a fixed sample inside an inert wrapper, so nothing in it takes a click or
// asks for anything, then a legend of its parts and of what each row's state means.

// guideTime is the sample's times, counted back from when the guide opens.
function guideTime(now: Date, hours: number): string {
  return new Date(now.getTime() - hours * 3_600_000).toISOString().replace(/\.\d{3}Z$/, 'Z')
}

// guideRow is the sample's row on acme-org/name, in state.
function guideRow(now: Date, name: string, state: SecurityRow['state'], pinned = false): SecurityRow {
  return {
    owner: 'acme-org',
    name,
    cloned: !pinned,
    pinned,
    read: 'listed',
    problem: '',
    truncated: false,
    severity: 'high',
    newestAt: guideTime(now, 5),
    state,
    context: {
      state,
      pull:
        state === 'dependabot-open'
          ? {
              repo: `acme-org/${name}`,
              number: 12,
              url: '',
              state: 'open',
              by: 'dependabot',
              mergedAt: '',
              itemId: 0,
              title: '',
              checks: 'FAILURE',
              checksState: 'failing',
              checksFailing: true,
              review: '',
              autoMergePending: false,
              mergeBot: '',
              bumpsTo: '',
            }
          : null,
      session:
        state === 'fixing'
          ? {
              id: 'guide',
              agent: 'claude',
              active: true,
              needsYou: false,
              ended: false,
              since: guideTime(now, 0.07),
              canFocus: false,
              dir: '',
              prompt: 'Fix security alert',
              launchedAt: guideTime(now, 0.25),
            }
          : null,
      routine: null,
      dependabotError: null,
      snoozedUntil: '',
    },
    lines: [],
    stillWaiting: false,
    developmentOnly: false,
    alerts: [
      {
        key: `dependabot:acme-org/${name}#3`,
        number: 3,
        url: '',
        severity: 'high',
        createdAt: guideTime(now, 5),
        updatedAt: '',
        firstSeenAt: guideTime(now, 5),
        lastSeenAt: guideTime(now, 0.5),
        snoozedUntil: '',
        dismissedAt: '',
        manifestPath: 'go.mod',
        requirements: '= 0.30.0',
        scope: 'runtime',
        dependabotPull: null,
        dependabotError: null,
        ref: '',
        message: '',
        location: null,
        moreLocations: false,
        validity: 'unknown',
        publiclyLeaked: false,
        multiRepo: false,
        pushProtectionBypassed: false,
      },
    ],
    adminOnly: [],
    sessions: [],
    pulls: [],
    blast: null,
  }
}

// guideBlastRow is the sample's row the clones alone raise, on acme-org/name: no alert
// there, the clone's go.mod requiring a version the advisory covers, to do.
function guideBlastRow(now: Date, name: string): SecurityRow {
  return {
    ...guideRow(now, name, 'todo'),
    read: 'disabled',
    newestAt: '',
    alerts: [],
    blast: {
      key: `dependabot:acme-org/${name}@GHSA-guid-e000-0001`,
      tip: 'origin/main',
      current: true,
      alerts: 'disabled',
      requires: [
        {
          manifestPath: 'go.mod',
          module: 'golang.org/x/net',
          version: 'v0.30.0',
          indirect: false,
          vulnerableRange: '< 0.31.0',
          patchedVersion: '0.31.0',
        },
      ],
    },
  }
}

// guideCard is the guide's sample: an advisory on three repositories, one fixing, one with
// Dependabot's pull request, and one pinned without a clone, to do; and a fourth with no
// alert whose clone requires a version it covers, to do.
export function guideCard(now: Date): SecurityCard {
  return {
    key: 'dependabot:GHSA-guid-e000-0001',
    kind: 'dependabot',
    group: 'GHSA-guid-e000-0001',
    severity: 'high',
    title: 'Excessive memory growth in an HTTP/2 server',
    developmentOnly: false,
    advisory: {
      ghsa: 'GHSA-guid-e000-0001',
      cves: [],
      summary: 'Excessive memory growth in an HTTP/2 server',
      url: '',
      package: 'golang.org/x/net',
      ecosystem: 'GO',
      vulnerableRange: '< 0.31.0',
      patchedVersion: '0.31.0',
    },
    rule: null,
    secret: null,
    repos: 4,
    alerts: 3,
    states: [
      { state: 'fixing', count: 1 },
      { state: 'dependabot-open', count: 1 },
      { state: 'todo', count: 2 },
    ],
    toDo: 2,
    asks: true,
    newestAt: guideTime(now, 5),
    firstSeenAt: guideTime(now, 5),
    snoozedUntil: '',
    dismissedAt: '',
    rows: [
      guideRow(now, 'api', 'fixing'),
      guideRow(now, 'tools', 'dependabot-open'),
      guideRow(now, 'infra', 'todo', true),
      guideBlastRow(now, 'billing'),
    ],
    sessions: [],
    pulls: [],
    blast: {
      readAt: guideTime(now, 0.5),
      checked: 1,
      uncloned: [],
      archived: [],
      unread: [],
      rangeProblem: '',
      rangesPartial: false,
    },
  }
}

// inertActions are the sample's actions, which do nothing: its wrapper is inert besides.
// Its session is its own, never one of the window's, with the agents named as they are.
export function inertActions(agents: readonly AgentInfo[]): SecurityActions {
  return {
    agents,
    sessions: noSessionsById,
    fixPrompts: () => [],
    snoozeDays: 3,
    cloneWhere: '~/projects',
    samples: false,
    onSnooze: () => undefined,
    onDismiss: () => undefined,
    onRestore: () => undefined,
    onOpenPull: () => undefined,
    onClone: () => Promise.resolve(''),
    // Fix… shows as on any card, its slot's launch on: the wrapper takes no click.
    onFix: () => undefined,
  }
}

// legend says what each part of a card means, in the order the eye meets them.
const legend: readonly { part: string; says: string }[] = [
  {
    part: 'The edge',
    says: 'Whose move it is: the accent while a repository is yours to do, blue while an agent is on it, grey while it waits on GitHub or a review.',
  },
  {
    part: 'The title and chips',
    says: 'What it is: an advisory, a code scanning rule, or one leaked secret; a click on the title unfolds every repository. Its shield chip, as a related pull request in your inbox carries it, names its GHSA, rule, or secret and its severity, and opens its page on GitHub; then development only, and for a secret whether it still works and where it leaked. Leaked secrets come first in every order.',
  },
  {
    part: 'The line under it',
    says: 'Where it stands, in the edge’s color, as in “2 to do”; then what fixes it, said once: the package and the version that fixes it, a rule’s tool and short name, or where a secret is; with more than one repository, the other states counted, as in “3 fixing, 1 PR open”.',
  },
  {
    part: 'The track',
    says: 'Where the fixes stand, as an inbox card’s track: the fix, its pull request, and the merge GitHub closes the alert after. Each mark means what the inbox’s key says: a tick fine, a cross failing checks, a pulsing dot running, a clock waiting for your approval, a dashed ring waiting. Point at a step for what it says.',
  },
  {
    part: 'The next move',
    says: 'Your move: Resolve on GitHub for a secret whose fix merged, the pull request once one is open (Open #215 in the review sheet while your inbox holds it, else #2 on GitHub), or Open on GitHub. Beside it, the agent’s, as an inbox card’s Work on it: ✦ Fix… and its ▾ of prompts, or, once a fix’s session starts, that session, which opens its panel.',
  },
  {
    part: 'The rows',
    says: 'One per repository: its state and what is happening there. Click a row to unfold it for its session, its pull requests, why Dependabot couldn’t, and each alert, which you can snooze or dismiss on this Mac alone.',
  },
  {
    part: 'No alert',
    says: 'A Go advisory also checks your other clones, from their own git alone: one whose go.mod requires a version it covers gets a row though GitHub shows no alert there, to do like any other, when its Dependabot alerts are off (“Dependabot alerts are off here, but the clone requires 0.30.0”) or GitHub hasn’t raised one yet (“No alert yet”). One whose clone is behind GitHub, with alerts on, reads “GitHub shows no alert, so it may already be fixed”, and one whose alert GitHub closed reads “Fixed on GitHub · Your clone is behind”: neither asks anything until you fetch the clone. Repositories with no clone, and archived ones, aren’t checked, and the card says so.',
  },
]

// SecurityGuideDialog shows How to read the Security tab in a native modal <dialog>, as the
// card guide does: the sample card, inert, then the legend. Render it only while it is open.
export function SecurityGuideDialog({ agents, onClose }: { agents: readonly AgentInfo[]; onClose: () => void }) {
  const id = useId()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const closeRef = useRef<HTMLButtonElement>(null)
  const cancel = useModalDialog(dialogRef, onClose, () => closeRef.current)
  const [card] = useState(() => guideCard(new Date()))

  return (
    <dialog
      ref={dialogRef}
      aria-modal="true"
      aria-labelledby={`${id}-title`}
      onCancel={cancel}
      className={`${sheetDialogClass} max-h-[calc(100%-3rem)] w-[calc(100%-2rem)] max-w-4xl overflow-y-auto motion-safe:animate-pop-in`}
    >
      <header className="flex items-center gap-3 border-b border-border py-3 pr-2.5 pl-5">
        <h2 id={`${id}-title`} className="min-w-0 flex-1 text-base font-semibold">
          How to read the Security tab
        </h2>
        <button
          ref={closeRef}
          type="button"
          aria-label="Close"
          title="Close (Esc)"
          onClick={onClose}
          className={iconButtonClass}
        >
          <XIcon className="size-4" />
        </button>
      </header>
      <div className="flex flex-col gap-4 px-5 pt-3 pb-5">
        <ul inert data-testid="security-guide-sample" className="@container rounded-lg border border-border bg-surface">
          <SecurityCardView card={card} tab="open" actions={inertActions(agents)} />
        </ul>
        <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm">
          {legend.map((l) => (
            <li key={l.part}>
              <span className="font-semibold">{l.part}.</span> <span className="text-muted">{l.says}</span>
            </li>
          ))}
        </ol>
        <p className="text-xs text-muted">
          Snooze and Dismiss are on this Mac alone: GitHub never hears, and an alert leaves the tab only once GitHub
          closes it. Low alerts and those on development dependencies show, but never count in the badge; in the Level
          order, a card only on development dependencies comes after the rest of its level.
        </p>
      </div>
    </dialog>
  )
}

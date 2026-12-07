import { useState } from 'react'

import { severityLabels } from '../../lib/security'
import { useClock } from '../../lib/useNow'
import type { AgentInfo, SecurityCard, SecurityRow } from '../../platform'
import {
  EdgeKey,
  GuideLegend,
  GuideSample,
  guideFrameClass,
  KeyGroup,
  keyGridClass,
  keyRowClass,
  TrackKey,
  type GuidePart,
} from '../card/CardGuide'
import { GuideDialog } from '../card/CardGuideDialog'
import { ShieldAlertIcon } from '../icons'
import { avatarTints, SecurityCardView } from './SecurityCard'
import type { SecurityActions } from './SecurityRow'

// The Security tab's How to read, the inbox's card guide (card/CardGuide) for a Security
// card: the real card, drawn from a fixed sample inside an inert wrapper, so nothing in it
// takes a click or asks for anything, its parts numbered by the guide's markers, then the
// legend of its parts and the key.

// guideTime is the sample's times, counted back from when the guide opens.
function guideTime(now: Date, hours: number): string {
  return new Date(now.getTime() - hours * 3_600_000).toISOString().replace(/\.\d{3}Z$/, 'Z')
}

// guideRow is the sample's row on acme-org/name, in state.
function guideRow(now: Date, name: string, state: SecurityRow['state'], pinned = false): SecurityRow {
  return {
    owner: 'acme-org',
    name,
    repoKey: `acme-org/${name}`,
    snoozedUntil: '',
    dismissedAt: '',
    cloned: !pinned,
    pinned,
    dir: '',
    displayDir: '',
    read: 'listed',
    problem: '',
    truncated: false,
    severity: 'high',
    newestAt: guideTime(now, 5),
    units: [
      {
        counts: { critical: 0, high: 1, medium: 0, low: 0 },
        severity: 'high',
        state,
        dev: false,
        pulls: [],
        alerts: [3],
        clones: [],
        oldestCriticalAt: '',
        claimedBy: '',
        doneIn: '',
        releasedBy: '',
        reason: '',
      },
    ],
    state,
    context: {
      state,
      pull:
        state === 'fixing'
          ? {
              repo: `acme-org/${name}`,
              number: 77,
              url: '',
              state: 'open',
              by: 'fix',
              mergedAt: '',
              itemId: 0,
              title: '',
              checks: 'PENDING',
              checksState: 'running',
              checksFailing: false,
              review: 'REVIEW_REQUIRED',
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
        snoozedUntil: '',
        dismissedAt: '',
        ghsa: 'GHSA-guid-e000-0001',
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
    batch: null,
    blast: null,
    raised: null,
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
      advisories: ['GHSA-guid-e000-0001'],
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

// guideCard is the guide's sample: a package's advisory on two repositories, one an agent
// is fixing, its pull request open with its checks running, and one pinned without a clone,
// to do; and a third with no alert whose clone requires a version it covers, to do. Each
// line of it reads whole at the guide's width, as each paragraph of its legend describes it.
export function guideCard(now: Date): SecurityCard {
  return {
    key: 'dependabot:go/golang.org/x/net',
    kind: 'dependabot',
    group: 'go/golang.org/x/net',
    severity: 'high',
    title: 'golang.org/x/net',
    developmentOnly: false,
    package: {
      ecosystem: 'GO',
      name: 'golang.org/x/net',
      to: '0.31.0',
      atLeast: [],
      noFix: false,
      unpatched: 0,
      advisories: [
        {
          ghsa: 'GHSA-guid-e000-0001',
          cves: [],
          severity: 'high',
          summary: 'Excessive memory growth in an HTTP/2 server',
          url: '',
          patchedVersion: '0.31.0',
          alerts: 2,
        },
      ],
    },
    rule: null,
    secret: null,
    repos: 3,
    alerts: 2,
    states: [
      { state: 'fixing', count: 1 },
      { state: 'todo', count: 2 },
    ],
    toDo: 2,
    asks: true,
    newestAt: guideTime(now, 5),
    firstSeenAt: guideTime(now, 5),
    snoozedUntil: '',
    dismissedAt: '',
    rows: [guideRow(now, 'api', 'fixing'), guideRow(now, 'infra', 'todo', true), guideBlastRow(now, 'billing')],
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
// Its session is its own, never one of the window's (the card is handed none), with the
// agents named as they are, and its ✦ Fix… named for the prompt a fix starts with, as the
// tab's cards are (fixName).
export function inertActions(agents: readonly AgentInfo[], fixName?: SecurityActions['fixName']): SecurityActions {
  return {
    agents,
    snoozeDays: 3,
    onSnoozeSettings: () => undefined,
    onCopyLink: () => undefined,
    cloneWhere: '~/projects',
    samples: false,
    onSnooze: () => undefined,
    onDismiss: () => undefined,
    onRestore: () => undefined,
    onOpenPull: () => undefined,
    onClone: () => Promise.resolve(''),
    // Fix… shows as on any card, its slot's launch on: the wrapper takes no click.
    onFix: () => undefined,
    fixName,
  }
}

// securityParts are the parts How to read numbers on its sample card, 1 to 10, in the
// legend's order, each found by the data-guide name the card's part carries, its marker
// placed as the inbox's card guide places its own (GuidePart).
export const securityParts: readonly GuidePart[] = [
  {
    part: 'edge',
    side: 'center',
    title: 'Whose move',
    text: 'The left edge: accent while a repository is yours to do, blue while an agent is on it, grey while it waits on a pull request or on GitHub.',
  },
  {
    part: 'avatar',
    side: 'above',
    title: 'How bad',
    text: 'A shield in its severity’s color: red critical, amber high, yellow medium, grey low.',
  },
  {
    part: 'title',
    side: 'above',
    title: 'What it is',
    text: 'A package and the version that clears every advisory of it, a code scanning rule, or one leaked secret. Click it, or the card’s empty space, to unfold every repository and a package’s advisories; ⌘-click opens it on GitHub.',
  },
  {
    part: 'story',
    side: 'below',
    title: 'Where it stands',
    text: 'What its repositories lead with, in the edge’s color: “2 to do”, “Fixing”, “Waiting for GitHub”.',
  },
  {
    part: 'byline',
    side: 'below',
    title: 'What it holds',
    text: 'A package’s ecosystem and how many advisories and alerts it holds, where a rule’s alert or a secret is; the other repositories counted; and when its newest alert was raised.',
  },
  {
    part: 'chips',
    side: 'below',
    title: 'Chips',
    text: 'Its advisory (or how many), rule, or secret and its severity, which opens its page on GitHub, as on a related pull request in your inbox; then development only, and for a secret whether it still works and where it leaked.',
  },
  {
    part: 'track',
    side: 'above',
    title: 'Where the fix stands',
    text: 'The fix, the checks of the pull request your move opens, and the merge GitHub closes the alert after. Hover the card for Snooze, Dismiss, and more.',
  },
  {
    part: 'actions',
    side: 'above',
    title: 'Your move, and the agent’s',
    text: 'Your move is the button in the edge’s color while it is yours, filled as you point at the card: Open, on GitHub, the pull request once one is open, or Resolve, for a secret. The agent’s sits beside it: ✦ and the prompt a fix starts with, as ✦ Work on it is on an inbox card, and its ▾, the fix’s launch options, or its session’s live status while it works.',
  },
  {
    part: 'rows',
    side: 'left',
    title: 'Each repository',
    text: 'Its state and what is happening there. Click a row to unfold it: its pull requests, why Dependabot couldn’t, and each alert, which you can snooze or dismiss on this Mac.',
  },
  {
    part: 'blast',
    side: 'left',
    title: 'No alert',
    text: 'A Go package checks your other clones too, from their own git: one whose go.mod requires a version an advisory of it covers gets a row, to do, though GitHub shows no alert there.',
  },
]

// tabGuide says the tab's own parts beside a card, a sentence each: its two views, what a
// fix is, the strip, a repository's Fix dialog and its passes, following a session, and
// select mode.
const tabGuide: readonly { term: string; text: string }[] = [
  {
    term: 'Repositories or Fixes',
    text: 'The switch over the list shows a card per repository, its fixes under it (to start with, and kept), or a card per fix across repositories, as the sample below. A link from elsewhere shows its card’s view for that visit alone.',
  },
  {
    term: 'A fix',
    text: 'What clears alerts together: a Dependabot bump of a package in one manifest, a code scanning rule wherever it points, a leaked secret alone, or a row your clones raise with no alert on GitHub.',
  },
  {
    term: 'The strip',
    text: 'Severity tiles, Runtime only, and each kind write the filter you could type (severity:critical,high, -is:dev, kind:). Beside them, where you stand, the oldest critical, and the last 30 days, opened and closed on every repository.',
  },
  {
    term: '✦ Fix N in one session…',
    text: 'A repository’s fixes in one session, one worktree, and one pull request: pick a scope; past 10, take the 10 worst or split into passes, the next offered once the last pass’s pull request merges. 50 at most.',
  },
  {
    term: 'Following it',
    text: 'The card follows the session: its ticks (“3 of 7”), an approval it waits for, its pull request, what it couldn’t fix back to do with the agent’s reason, then the merge until GitHub closes the alerts.',
  },
  {
    term: 'Select',
    text: 'By repository, tick repositories and fixes, then fix them in a session each, snooze them, or dismiss them together.',
  },
]

// TabGuide is the tab's guide over the sample card (tabGuide), each part's name and its
// sentence.
function TabGuide() {
  return (
    <dl className="grid grid-cols-1 gap-x-4.5 gap-y-2.5 text-xs text-muted @3xl:grid-cols-3">
      {tabGuide.map((g) => (
        <div key={g.term}>
          <dt className="font-semibold text-text">{g.term}</dt>
          <dd>{g.text}</dd>
        </div>
      ))}
    </dl>
  )
}

// severityKey is each severity's shield, as a card shows it where an inbox card shows its
// author, with its word.
const severityKey: readonly SecurityCard['severity'][] = ['critical', 'high', 'medium', 'low']

// Key says what a Security card's colors and symbols mean, the inbox card guide's key for
// what a Security card shows: the edge's colors it uses, the track's symbols, a severity's
// shield, and where the rest is.
function Key() {
  return (
    <div className={keyGridClass}>
      <EdgeKey
        edges={['yours', 'agent', 'waiting']}
        words={{ yours: 'A repository is yours to do', waiting: 'Waiting on a pull request or GitHub' }}
      />
      <TrackKey looks={['ok', 'bad', 'running', 'held', 'waiting']} />
      <KeyGroup caption="How bad">
        {severityKey.map((severity) => (
          <li key={severity} className={keyRowClass}>
            <span
              aria-hidden="true"
              className={`grid size-5 shrink-0 place-items-center rounded-md ${avatarTints[severity]}`}
            >
              <ShieldAlertIcon className="size-3" />
            </span>
            {severityLabels[severity]}
          </li>
        ))}
      </KeyGroup>
      <KeyGroup caption="Everything else">
        <li>
          Snooze and Dismiss stay on this Mac: GitHub never hears, and an alert leaves only once GitHub closes it.
        </li>
        <li>Low alerts, and those only on development dependencies, count on the badge but never mark it.</li>
        <li>By fix, leaked secrets come first in every order.</li>
      </KeyGroup>
    </div>
  )
}

// SecurityGuideDialog is How to read the Security tab, in the inbox's guide dialog
// (GuideDialog): first the tab's own parts (TabGuide), then, laid out as its How to read a
// card is, the real card by fix, drawn from a fixed sample (guideCard) in an inert frame, its
// parts numbered by the guide's markers (GuideSample), then the legend of what each says
// (GuideLegend), then the key. Render it only while it is open.
export function SecurityGuideDialog({
  agents,
  fixName,
  onClose,
}: {
  agents: readonly AgentInfo[]
  fixName?: SecurityActions['fixName']
  onClose: () => void
}) {
  const clock = useClock()
  const [card] = useState(() => guideCard(clock.getSnapshot()))

  return (
    <GuideDialog title="How to read the Security tab" onClose={onClose}>
      <div className="@container flex flex-col gap-4.5">
        <TabGuide />
        <GuideSample parts={securityParts} markers>
          <div inert data-testid="security-guide-sample" className={guideFrameClass}>
            <ul className="@container">
              <SecurityCardView card={card} tab="open" actions={inertActions(agents, fixName)} guided />
            </ul>
          </div>
        </GuideSample>
        <GuideLegend parts={securityParts} label="The parts of a Security card" />
        <div className="border-t border-border pt-4">
          <Key />
        </div>
      </div>
    </GuideDialog>
  )
}

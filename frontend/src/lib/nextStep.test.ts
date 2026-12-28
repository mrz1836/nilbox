import { describe, expect, it } from 'vitest'

import type { AgentSession, InboxItem, ItemDetails } from '../platform'
import { FIXED_NOW } from '../test/clock'
import { agentSession, closingPull, details, item, project } from '../test/fixtures'
import { autopilotState, cardEdgeAt, nextStep, type Step, type StepInput } from './nextStep'

// input is what a card in the inbox tab reads, with no session, no routine, and the agent
// known, changed by overrides.
function input(overrides: Partial<StepInput> = {}): StepInput {
  return {
    item: item(),
    tab: 'inbox',
    session: null,
    sessionFresh: false,
    backFromSnooze: false,
    autopilot: { state: '', routine: '' },
    agent: 'Claude',
    mutedTarget: '',
    ...overrides,
  }
}

// pr is a pull request with its details read: passing checks, approved, mergeable.
function pr(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return item({ details: details(d), ...overrides })
}

// asked is a pull request that asks for the user's review.
function asked(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return pr({ reviewRequest: 'you', ...overrides }, d)
}

// mine is the user's own pull request.
function mine(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return pr({ authored: true, ...overrides }, d)
}

// issue is an issue with its details read.
function issue(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return item({ kind: 'issue', details: details({ labels: [], ...d }), ...overrides })
}

// session is an agent session in state, launched by hand.
function session(state: AgentSession['state'], overrides: Partial<AgentSession> = {}): AgentSession {
  return agentSession({ state, ...overrides })
}

const failing = {
  checks: { state: 'FAILURE', passed: 13, failed: 1, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
}
const running = {
  checks: { state: 'PENDING', passed: 9, failed: 0, pending: 5, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
}
const changes = {
  reviews: { decision: 'CHANGES_REQUESTED', reviewers: 2, reviewed: 1, approvals: 0, changesRequested: 1 },
}
const waitingOnTwo = {
  reviews: { decision: 'REVIEW_REQUIRED', reviewers: 2, reviewed: 0, approvals: 0, changesRequested: 0 },
}
const woke = { review: 'approved', commits: 2, forcePushed: false, comments: 0, ready: false } as const

// approved is someone else's pull request assigned to the user, who approved it: approved,
// green, and mergeable unless d says otherwise.
function approved(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return pr({ assigned: true, author: 'contributor-a', ...overrides }, { viewerVerdict: 'approved', ...d })
}

// held counts n workflow runs held for approval, beside 13 checks that passed.
function held(n: number) {
  return { checks: { state: '', passed: 13, failed: 0, pending: 0, skipped: 0, awaiting: n, awaitingOnGitHub: 0 } }
}

// theirs is someone else's pull request assigned to the user, who requested changes on it.
function theirs(overrides: Partial<InboxItem> = {}, d: Partial<ItemDetails> = {}): InboxItem {
  return pr({ assigned: true, author: 'contributor-a', ...overrides }, { ...changes, viewerVerdict: 'changes', ...d })
}

interface Want {
  rule: Step['rule']
  edge: Step['edge']
  text: string
  detail?: string
  icon?: Step['story']['icon']
  primary: Step['primary']
  quiet?: boolean
  situation?: Step['situation']
  triage?: boolean
  state?: string
}

// step is the step a case wants, its story's detail and icon, quiet, situation, triage,
// and state defaulting to none, a dot, loud, the kind's own, no, and none.
function step(want: Want): Step {
  return {
    rule: want.rule,
    edge: want.edge,
    story: {
      text: want.text,
      detail: want.detail ?? '',
      icon: want.icon ?? 'dot',
      triage: want.triage ?? false,
      state: want.state ?? '',
    },
    primary: want.primary,
    quiet: want.quiet ?? false,
    situation: want.situation ?? '',
  }
}

const cases: readonly (readonly [string, StepInput, Want])[] = [
  // T1 to T3: the tabs an item is set aside in.
  [
    'T1 snoozed',
    input({ tab: 'snoozed', item: asked() }),
    {
      rule: 'snoozed',
      edge: 'none',
      text: '',
      icon: 'clock',
      triage: true,
      state: 'Your review',
      primary: 'unsnooze',
      quiet: true,
    },
  ],
  [
    'T1 snoozed, while an agent waits for the user',
    input({ tab: 'snoozed', item: mine({}, failing), session: session('needs_input') }),
    {
      rule: 'snoozed',
      edge: 'none',
      text: '',
      icon: 'clock',
      triage: true,
      state: 'Claude needs input',
      primary: 'unsnooze',
      quiet: true,
    },
  ],
  [
    'T2 dismissed',
    input({ tab: 'dismissed', item: mine({}, failing) }),
    {
      rule: 'dismissed',
      edge: 'none',
      text: '',
      icon: 'archive',
      triage: true,
      state: '1 of 14 checks failing',
      primary: 'restore',
      quiet: true,
    },
  ],
  [
    'T2 dismissed, its details still unread',
    input({ tab: 'dismissed', item: item({ reviewRequest: 'you' }) }),
    {
      rule: 'dismissed',
      edge: 'none',
      text: '',
      icon: 'archive',
      triage: true,
      state: 'Reading details…',
      primary: 'restore',
      quiet: true,
    },
  ],
  [
    'T3 muted',
    input({ tab: 'muted', item: asked(), mutedTarget: 'acme-org/legacy-tool', session: session('needs_approval') }),
    { rule: 'muted', edge: 'none', text: 'Muted with acme-org/legacy-tool', primary: 'unmute', quiet: true },
  ],

  // 1: an agent waits for the user.
  [
    '1 a session needs approval',
    input({ item: mine(), session: session('needs_approval') }),
    {
      rule: 'session_needs_you',
      edge: 'urgent',
      text: 'Claude needs approval',
      detail: 'Permission prompt',
      icon: 'ping',
      primary: 'terminal',
    },
  ],
  [
    '1 a background run needs input',
    input({ item: asked(), agent: 'Codex', session: session('needs_input', { detail: '', runId: 7 }) }),
    { rule: 'session_needs_you', edge: 'urgent', text: 'Codex needs input', icon: 'ping', primary: 'watch' },
  ],

  // 2: a routine waits for the user's OK.
  [
    '2 a routine needs you',
    input({ item: mine({}, failing), autopilot: { state: 'needs', routine: 'Heal Dependabot PRs' } }),
    {
      rule: 'autopilot_needs_you',
      edge: 'urgent',
      text: 'Heal Dependabot PRs wants your OK',
      icon: 'bolt',
      primary: 'decide',
    },
  ],

  // 3: an agent failed under a day ago.
  [
    '3 a session failed',
    input({ item: mine({}, failing), session: session('failed'), sessionFresh: true }),
    { rule: 'session_failed', edge: 'blocked', text: 'Claude failed', primary: 'sessions' },
  ],

  // 4: an agent or a routine at work keeps the item's own move, quietly.
  [
    '4 a session works',
    input({ item: mine({}, failing), session: session('working', { detail: '' }) }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'new worktree',
      icon: 'ping',
      primary: 'open',
      quiet: true,
      situation: 'checks_failing',
    },
  ],
  [
    '4 a session starts in the clone',
    input({ item: issue({ assigned: true }), session: session('starting', { worktree: '', worktreeAction: '' }) }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'in the clone',
      icon: 'ping',
      primary: 'read',
      quiet: true,
    },
  ],
  [
    '4 a routine works',
    input({ item: mine({}, changes), autopilot: { state: 'working', routine: 'Fix failing checks' } }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Fix failing checks is working',
      icon: 'ping',
      primary: 'open',
      quiet: true,
      situation: 'changes_requested',
    },
  ],

  // 5: the details haven't been read.
  [
    '5 loading a review request',
    input({ item: item({ reviewRequest: 'you' }) }),
    { rule: 'loading', edge: 'waiting', text: 'Reading details…', primary: 'review', quiet: true },
  ],
  [
    '5 loading another pull request',
    input({ item: item({ authored: true }) }),
    { rule: 'loading', edge: 'waiting', text: 'Reading details…', primary: 'open', quiet: true },
  ],
  [
    '5 loading an issue',
    input({ item: item({ kind: 'issue', assigned: true }) }),
    { rule: 'loading', edge: 'waiting', text: 'Reading details…', primary: 'read', quiet: true },
  ],

  // 6: workflow runs wait for the user's approval.
  [
    '6 runs held',
    input({
      item: asked(
        {},
        { checks: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 2, awaitingOnGitHub: 0 } },
      ),
    }),
    { rule: 'runs_held', edge: 'urgent', text: '2 runs await your approval', icon: 'clock', primary: 'review' },
  ],
  [
    '6 one run held',
    input({
      item: asked(
        {},
        { checks: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 1, awaitingOnGitHub: 0 } },
      ),
    }),
    { rule: 'runs_held', edge: 'urgent', text: '1 run awaits your approval', icon: 'clock', primary: 'review' },
  ],
  [
    '6 counts only the runs the user can approve',
    input({
      item: asked(
        {},
        { checks: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 1, awaitingOnGitHub: 2 } },
      ),
    }),
    { rule: 'runs_held', edge: 'urgent', text: '1 run awaits your approval', icon: 'clock', primary: 'review' },
  ],
  [
    '6 not for runs held only for approval on GitHub',
    input({
      item: asked(
        {},
        { checks: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 2 } },
      ),
    }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],

  [
    '6 runs held on a pull request the user approved',
    input({ item: approved({}, held(2)) }),
    {
      rule: 'runs_held',
      edge: 'urgent',
      text: '2 runs await your approval',
      detail: 'you approved',
      icon: 'clock',
      primary: 'open',
    },
  ],
  [
    '6 runs held on a review asked of the user again, after they approved it',
    input({ item: asked({ author: 'contributor-a' }, { viewerVerdict: 'approved', ...held(1) }) }),
    { rule: 'runs_held', edge: 'urgent', text: '1 run awaits your approval', icon: 'clock', primary: 'review' },
  ],

  [
    '6 counts only the runs the user can approve on a pull request they approved',
    input({
      item: approved(
        {},
        { checks: { state: '', passed: 13, failed: 0, pending: 0, skipped: 0, awaiting: 1, awaitingOnGitHub: 2 } },
      ),
    }),
    {
      rule: 'runs_held',
      edge: 'urgent',
      text: '1 run awaits your approval',
      detail: 'you approved',
      icon: 'clock',
      primary: 'open',
    },
  ],
  [
    'approved by you, its runs held only for approval on GitHub while GitHub reports the merge blocked',
    input({
      item: approved(
        {},
        { checks: { state: '', passed: 13, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 1 } },
      ),
    }),
    { rule: 'approved_by_you', edge: 'waiting', text: 'Approved by you', primary: 'open', quiet: true },
  ],
  [
    // The owner's case: a fork's pull request assigned to the user, approved, 23 checks
    // passed, and the one run GitHub holds on its site, which the backend no longer counts.
    '15 approved by you, its only held run held on GitHub and not counted',
    input({
      item: approved(
        { isCrossRepository: true },
        {
          checks: { state: 'SUCCESS', passed: 23, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    'a review asked of the user, its only held run not counted, has no worst detail of it',
    input({
      item: asked(
        {},
        {
          checks: { state: 'SUCCESS', passed: 23, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],

  // After 6: the user requested changes on someone else's pull request, not pushed to since.
  [
    'after 6 waiting on the author',
    input({ item: theirs() }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'after 6 waiting on the author, checks still running',
    input({ item: theirs({}, running) }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, 5 checks still running',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'after 6 waiting on the author, back from snooze',
    input({ item: theirs(), backFromSnooze: true }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, back from snooze',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'after 6 waiting on the author, quiet past the nudge threshold',
    input({ item: theirs(), nudge: { due: true, words: 'quiet for 2d' } }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, quiet for 2d',
      primary: 'nudge',
      quiet: false,
    },
  ],
  [
    'after 6 waiting on the author, just nudged',
    input({
      item: theirs({ nudgedAt: '2026-06-15T10:00:00Z' }),
      nudge: { due: false, words: 'you nudged them 5h ago' },
    }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you nudged them 5h ago',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'after 6 waiting on the author, nudged and quiet again past the threshold, checks failing',
    input({
      item: theirs({ nudgedAt: '2026-06-13T10:00:00Z' }, failing),
      nudge: { due: true, words: 'you nudged them 2d ago' },
    }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you nudged them 2d ago, checks failing',
      primary: 'nudge',
      quiet: false,
    },
  ],
  [
    'a review asked of the user again without a push, after they requested changes',
    input({ item: asked({ author: 'contributor-a' }, { ...changes, viewerVerdict: 'changes' }) }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],

  // 11, ahead of 7 to 10: the author pushed since the user requested changes.
  [
    '11 re-review of a pull request assigned to the user',
    input({ item: theirs({}, { pushedSinceReview: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Re-review', primary: 'rereview', situation: 'rereview' },
  ],
  [
    '11 review re-requested on a pull request assigned to the user',
    input({ item: theirs({}, { pushedSinceReview: true, reviewRequestedAgain: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Review re-requested', primary: 'rereview', situation: 'rereview' },
  ],

  // Ahead of 7 to 10: the user approved someone else's pull request, not ready to merge.
  [
    'approved by you, checks still running',
    input({
      item: approved(
        {},
        {
          checks: { state: 'PENDING', passed: 13, failed: 0, pending: 1, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Approved by you',
      detail: '1 check still running',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'approved by you, waiting on another reviewer',
    input({ item: approved({}, waitingOnTwo) }),
    { rule: 'approved_by_you', edge: 'waiting', text: 'Approved by you', primary: 'open', quiet: true },
  ],
  [
    'approved by you, back from snooze',
    input({ item: approved({}, waitingOnTwo), backFromSnooze: true }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Approved by you',
      detail: 'back from snooze',
      primary: 'open',
      quiet: true,
    },
  ],

  // 7: the user's pull request conflicts with its base.
  [
    '7 conflicts',
    input({ item: mine({}, { mergeable: 'CONFLICTING', ...waitingOnTwo }) }),
    { rule: 'conflicts', edge: 'blocked', text: 'Conflicts with its base', primary: 'open', situation: 'conflicts' },
  ],
  [
    '7 approved, but conflicts',
    input({ item: mine({}, { mergeable: 'CONFLICTING' }) }),
    {
      rule: 'conflicts',
      edge: 'blocked',
      text: 'Approved, but conflicts with its base',
      primary: 'open',
      situation: 'conflicts',
    },
  ],

  // 8: the user's pull request fails its checks.
  [
    '8 checks failing',
    input({ item: mine({}, failing) }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 14 checks failing',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],
  [
    '8 checks failing, none counted',
    input({
      item: mine(
        {},
        { checks: { state: 'ERROR', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 } },
      ),
    }),
    { rule: 'checks_failing', edge: 'blocked', text: 'Checks failing', primary: 'open', situation: 'checks_failing' },
  ],
  [
    '8 one of one check failing',
    input({
      item: mine(
        {},
        {
          checks: { state: 'FAILURE', passed: 0, failed: 1, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 1 check failing',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],

  // 9: changes requested on the user's pull request.
  [
    '9 changes requested',
    input({ item: mine({}, { ...changes, comments: 9 }) }),
    {
      rule: 'changes_requested',
      edge: 'yours',
      text: 'Changes requested',
      detail: '9 comments',
      primary: 'open',
      situation: 'changes_requested',
    },
  ],
  [
    '9 changes requested, one comment',
    input({ item: mine({}, { ...changes, comments: 1 }) }),
    {
      rule: 'changes_requested',
      edge: 'yours',
      text: 'Changes requested',
      detail: '1 comment',
      primary: 'open',
      situation: 'changes_requested',
    },
  ],
  [
    '9 changes requested, no comments',
    input({ item: mine({}, { ...changes, comments: 0 }) }),
    {
      rule: 'changes_requested',
      edge: 'yours',
      text: 'Changes requested',
      primary: 'open',
      situation: 'changes_requested',
    },
  ],

  // 10: the user's own draft.
  [
    '10 my draft',
    input({ item: mine({ isDraft: true }) }),
    { rule: 'my_draft', edge: 'yours', text: 'Draft', detail: 'not marked ready', primary: 'open' },
  ],

  // 11 to 13: a review asked of the user (11 runs ahead of 7, above).
  [
    '11 re-review',
    input({ item: asked({}, { pushedSinceReview: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Re-review', primary: 'rereview', situation: 'rereview' },
  ],
  [
    '11 review re-requested',
    input({ item: asked({}, { pushedSinceReview: true, reviewRequestedAgain: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Review re-requested', primary: 'rereview', situation: 'rereview' },
  ],
  [
    '11 re-review back from snooze',
    input({
      item: asked({ wokeBy: { ...woke, review: '', commits: 1 } }, { pushedSinceReview: true }),
      backFromSnooze: true,
    }),
    {
      rule: 'rereview',
      edge: 'yours',
      text: 'Re-review',
      detail: 'back early: 1 new commit',
      primary: 'rereview',
      situation: 'rereview',
    },
  ],
  [
    '12 a draft asked of the user',
    input({ item: asked({ isDraft: true }) }),
    { rule: 'review_draft', edge: 'waiting', text: 'Not ready for review', primary: 'open', quiet: true },
  ],
  [
    '13 a review',
    input({ item: asked() }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],
  [
    '13 a review of a trusted bot’s pull request keeps its own prompt',
    input({ item: asked({ author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }) }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review' },
  ],
  [
    '13 a review of a trusted bot’s pull request whose checks fail launches the prompt for failing checks',
    input({ item: asked({ author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }, failing) }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'checks failing',
      primary: 'review',
      situation: 'checks_failing',
    },
  ],
  [
    '13 a review of a trusted bot’s pull request that conflicts keeps its own prompt, its checks failing too',
    input({
      item: asked(
        { author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' },
        { ...failing, mergeable: 'CONFLICTING' },
      ),
    }),
    { rule: 'review', edge: 'yours', text: 'Your review', detail: 'conflicts with its base', primary: 'review' },
  ],
  [
    '13 a review of a trusted bot’s pull request with checks still running keeps its own prompt',
    input({ item: asked({ author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }, running) }),
    { rule: 'review', edge: 'yours', text: 'Your review', detail: '5 checks still running', primary: 'review' },
  ],
  [
    '13 a review of an outside contributor’s pull request whose checks fail keeps its own prompt',
    input({ item: asked({ trust: 'outside', author: 'contributor-a' }, failing) }),
    { rule: 'review', edge: 'yours', text: 'Your review', detail: 'checks failing', primary: 'review' },
  ],
  [
    '13 a review of an outside contributor’s pull request keeps its own prompt',
    input({ item: asked({ trust: 'outside', author: 'contributor-a' }) }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review' },
  ],
  [
    '13 a review with checks still running',
    input({ item: asked({}, running) }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: '5 checks still running',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    '13 a review with one check still running',
    input({
      item: asked(
        {},
        {
          checks: { state: 'PENDING', passed: 16, failed: 0, pending: 1, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: '1 check still running',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    '13 a review back early',
    input({ item: asked({ wokeBy: woke }), backFromSnooze: true }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'back early: approved, 2 new commits',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    '13 a review back from snooze',
    input({ item: asked(), backFromSnooze: true }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'back from snooze',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    '13 a review through a team',
    input({ item: asked({ reviewRequest: 'team' }) }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],

  // 14: an issue.
  [
    '14 an issue assigned to the user',
    input({ item: issue({ assigned: true }) }),
    { rule: 'issue', edge: 'yours', text: 'Assigned to you', primary: 'read' },
  ],
  [
    '14 an issue with a project status',
    input({ item: issue({ authored: true }, { projects: [project()] }) }),
    { rule: 'issue', edge: 'yours', text: 'In progress', primary: 'read' },
  ],
  [
    '14 an issue a trusted pull request is fixing, which leads over a project status',
    input({ item: issue({ assigned: true }, { projects: [project()], closingPulls: [closingPull()] }) }),
    { rule: 'issue_fix', edge: 'waiting', text: 'Fix in progress', primary: 'read', quiet: true },
  ],
  [
    '14 an issue a trusted draft is fixing',
    input({ item: issue({ assigned: true }, { closingPulls: [closingPull({ isDraft: true })] }) }),
    { rule: 'issue_fix', edge: 'waiting', text: 'Fix in progress', detail: 'draft', primary: 'read', quiet: true },
  ],
  [
    '14 an issue whose trusted fix merged, ahead of one still open',
    input({
      item: issue(
        { assigned: true },
        { closingPulls: [closingPull(), closingPull({ number: 9, merged: true }), closingPull({ number: 10 })] },
      ),
    }),
    { rule: 'issue_fix', edge: 'waiting', text: 'Fix merged', primary: 'read', quiet: true },
  ],
  [
    '14 an issue only an untrusted pull request says it fixes stays the user’s',
    input({
      item: issue(
        { assigned: true },
        { closingPulls: [closingPull({ trusted: false }), closingPull({ trusted: false, merged: true })] },
      ),
    }),
    { rule: 'issue', edge: 'yours', text: 'Assigned to you', primary: 'read' },
  ],
  [
    '14 an issue skips an untrusted fix for a trusted one',
    input({
      item: issue(
        { assigned: true },
        { closingPulls: [closingPull({ trusted: false, merged: true }), closingPull({ isDraft: true })] },
      ),
    }),
    { rule: 'issue_fix', edge: 'waiting', text: 'Fix in progress', detail: 'draft', primary: 'read', quiet: true },
  ],
  [
    '14 an issue being fixed, back from snooze',
    input({ item: issue({ assigned: true }, { closingPulls: [closingPull()] }), backFromSnooze: true }),
    {
      rule: 'issue_fix',
      edge: 'waiting',
      text: 'Fix in progress',
      detail: 'back from snooze',
      icon: 'clock',
      primary: 'read',
      quiet: true,
    },
  ],
  [
    '14 an issue in a project without a status',
    input({ item: issue({ assigned: true }, { projects: [project({ status: '' })] }) }),
    { rule: 'issue', edge: 'yours', text: 'Assigned to you', primary: 'read' },
  ],
  [
    '14 an issue back from snooze',
    input({ item: issue({ assigned: true }), backFromSnooze: true }),
    {
      rule: 'issue',
      edge: 'yours',
      text: 'Assigned to you',
      detail: 'back from snooze',
      icon: 'clock',
      primary: 'read',
    },
  ],

  // 15 to 19: not the user's move, or one ready to make.
  [
    '15 ready to merge',
    input({ item: mine() }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    '15 ready to merge without checks',
    input({
      item: mine(
        {},
        { checks: { state: '', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 } },
      ),
    }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    '15 approved on a security advisory’s private fork, which GitHub merges from the advisory',
    input({ item: mine({ advisory: 'GHSA-2c3f-4g5h-6j7m', advisoryRepo: 'acme-org/example-repo' }) }),
    { rule: 'ready', edge: 'ready', text: 'Approved', detail: 'merges from its security advisory', primary: 'open' },
  ],
  [
    '15 ready to merge, back early',
    input({ item: mine({ wokeBy: woke }), backFromSnooze: true }),
    {
      rule: 'ready',
      edge: 'ready',
      text: 'Approved · ready to merge',
      detail: 'back early: approved, 2 new commits',
      icon: 'clock',
      primary: 'merge',
    },
  ],
  [
    '16 auto-merge by squash',
    input({ item: mine({}, { ...running, autoMerge: 'SQUASH' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'squash',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '16 auto-merge by merge commit',
    input({ item: mine({}, { autoMerge: 'MERGE' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'merge commit',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '16 auto-merge by rebase',
    input({ item: mine({}, { autoMerge: 'REBASE' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'rebase',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '16 auto-merge by a method this build does not know',
    input({ item: mine({}, { autoMerge: 'FAST_FORWARD' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'fast_forward',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '16 auto-merge back from snooze',
    input({ item: mine({}, { autoMerge: 'SQUASH' }), backFromSnooze: true }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'squash · back from snooze',
      icon: 'clock',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '17 a pull request assigned to the user',
    input({ item: pr({ assigned: true }, waitingOnTwo) }),
    { rule: 'assigned_pr', edge: 'yours', text: 'Assigned to you', primary: 'review' },
  ],
  [
    '17 assigned, back from snooze',
    input({ item: pr({ assigned: true }, waitingOnTwo), backFromSnooze: true }),
    {
      rule: 'assigned_pr',
      edge: 'yours',
      text: 'Assigned to you',
      detail: 'back from snooze',
      icon: 'clock',
      primary: 'review',
    },
  ],
  [
    '18 checks running',
    input({ item: mine({}, { ...running, ...waitingOnTwo }) }),
    { rule: 'checks_running', edge: 'waiting', text: 'Checks running', detail: '9/14', primary: 'open', quiet: true },
  ],
  [
    '18 checks running, none counted yet',
    input({
      item: mine(
        {},
        {
          checks: { state: 'PENDING', passed: 0, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'checks_running', edge: 'waiting', text: 'Checks running', primary: 'open', quiet: true },
  ],
  [
    '18 checks running, back early',
    input({ item: mine({ wokeBy: woke }, { ...running, ...waitingOnTwo }), backFromSnooze: true }),
    {
      rule: 'checks_running',
      edge: 'waiting',
      text: 'Checks running',
      detail: '9/14 · back early: approved, 2 new commits',
      icon: 'clock',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '19 waiting on reviewers',
    input({ item: mine({}, waitingOnTwo) }),
    { rule: 'waiting', edge: 'waiting', text: 'Waiting on 2 reviewers', primary: 'open', quiet: true },
  ],
  [
    '19 waiting on one reviewer',
    input({
      item: mine(
        {},
        { reviews: { decision: 'REVIEW_REQUIRED', reviewers: 1, reviewed: 0, approvals: 0, changesRequested: 0 } },
      ),
    }),
    { rule: 'waiting', edge: 'waiting', text: 'Waiting on 1 reviewer', primary: 'open', quiet: true },
  ],
  [
    '19 waiting for review',
    input({
      item: mine({}, { reviews: { decision: '', reviewers: 0, reviewed: 0, approvals: 0, changesRequested: 0 } }),
    }),
    { rule: 'waiting', edge: 'waiting', text: 'Waiting for review', primary: 'open', quiet: true },
  ],
  [
    '19 waiting, back from snooze',
    input({ item: mine({}, waitingOnTwo), backFromSnooze: true }),
    {
      rule: 'waiting',
      edge: 'waiting',
      text: 'Waiting on 2 reviewers',
      detail: 'back from snooze',
      icon: 'clock',
      primary: 'open',
      quiet: true,
    },
  ],

  // The precedence between neighbouring rules.
  [
    '1 over 2',
    input({ item: mine(), session: session('needs_approval'), autopilot: { state: 'needs', routine: 'Merge green' } }),
    {
      rule: 'session_needs_you',
      edge: 'urgent',
      text: 'Claude needs approval',
      detail: 'Permission prompt',
      icon: 'ping',
      primary: 'terminal',
    },
  ],
  [
    '2 over 3',
    input({
      item: mine(),
      session: session('failed'),
      sessionFresh: true,
      autopilot: { state: 'needs', routine: 'Merge green' },
    }),
    { rule: 'autopilot_needs_you', edge: 'urgent', text: 'Merge green wants your OK', icon: 'bolt', primary: 'decide' },
  ],
  [
    '3 over 4',
    input({
      item: mine(),
      session: session('failed'),
      sessionFresh: true,
      autopilot: { state: 'working', routine: 'Merge green' },
    }),
    { rule: 'session_failed', edge: 'blocked', text: 'Claude failed', primary: 'sessions' },
  ],
  [
    '4 keeps the base primary',
    input({ item: mine({ isDraft: true }), session: session('working', { worktree: '', worktreeAction: '' }) }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'in the clone',
      icon: 'ping',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '5 over 6 to 19',
    input({ item: item({ reviewRequest: 'you', isDraft: true, assigned: true }) }),
    { rule: 'loading', edge: 'waiting', text: 'Reading details…', primary: 'review', quiet: true },
  ],
  [
    '6 over 11',
    input({
      item: asked(
        {},
        {
          pushedSinceReview: true,
          checks: { state: '', passed: 3, failed: 0, pending: 0, skipped: 0, awaiting: 2, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'runs_held', edge: 'urgent', text: '2 runs await your approval', icon: 'clock', primary: 'review' },
  ],
  [
    '6 over waiting on the author',
    input({
      item: asked(
        { author: 'contributor-a' },
        {
          viewerVerdict: 'changes',
          checks: { state: '', passed: 3, failed: 0, pending: 0, skipped: 0, awaiting: 1, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'runs_held', edge: 'urgent', text: '1 run awaits your approval', icon: 'clock', primary: 'review' },
  ],
  [
    'waiting on the author over 7',
    input({ item: theirs({}, { mergeable: 'CONFLICTING' }) }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, conflicts with its base',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'waiting on the author over 8',
    input({ item: theirs({}, failing) }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, checks failing',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'waiting on the author over 9 and 10',
    input({ item: theirs({ isDraft: true }) }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'waiting on the author over 15 and 17',
    input({ item: theirs({}, { reviews: details().reviews }) }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'the user’s own pull request never waits on its author',
    input({ item: mine({}, { ...changes, viewerVerdict: 'changes' }) }),
    {
      rule: 'changes_requested',
      edge: 'yours',
      text: 'Changes requested',
      detail: '4 comments',
      primary: 'open',
      situation: 'changes_requested',
    },
  ],
  [
    'an approval of the user’s is no wait on the author',
    input({ item: pr({ assigned: true, author: 'contributor-a' }, { ...waitingOnTwo, viewerVerdict: 'approved' }) }),
    { rule: 'approved_by_you', edge: 'waiting', text: 'Approved by you', primary: 'open', quiet: true },
  ],
  [
    '6 over approved by you',
    input({ item: approved({}, { ...waitingOnTwo, ...held(1) }) }),
    {
      rule: 'runs_held',
      edge: 'urgent',
      text: '1 run awaits your approval',
      detail: 'you approved',
      icon: 'clock',
      primary: 'open',
    },
  ],
  [
    'approved by you over 7',
    input({ item: approved({}, { mergeable: 'CONFLICTING' }) }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Approved by you',
      detail: 'conflicts with its base',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'approved by you over 8',
    input({ item: approved({}, failing) }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Approved by you',
      detail: 'checks failing',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'approved by you over 10',
    input({ item: approved({ isDraft: true }) }),
    { rule: 'approved_by_you', edge: 'waiting', text: 'Approved by you', primary: 'open', quiet: true },
  ],
  [
    'approved, then asked again, not ready to merge',
    input({ item: asked({ author: 'contributor-a' }, { viewerVerdict: 'approved', ...failing }) }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'checks failing',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    'approved, then asked again, ready to merge',
    input({ item: asked({ author: 'contributor-a', assigned: true }, { viewerVerdict: 'approved' }) }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],
  [
    'approved by you, with auto-merge on',
    input({ item: approved({}, { autoMerge: 'SQUASH' }) }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'squash',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'approved by you, with auto-merge on, back from snooze',
    input({ item: approved({}, { ...running, autoMerge: 'REBASE' }), backFromSnooze: true }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'rebase · back from snooze',
      icon: 'clock',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '15 over approved by you, once it is ready to merge',
    input({ item: approved() }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    '11 over 7',
    input({ item: theirs({}, { mergeable: 'CONFLICTING', pushedSinceReview: true }) }),
    {
      rule: 'rereview',
      edge: 'yours',
      text: 'Re-review',
      detail: 'conflicts with its base',
      primary: 'rereview',
      situation: 'rereview',
    },
  ],
  [
    '11 over 8 and 9',
    input({ item: theirs({}, { ...failing, pushedSinceReview: true }) }),
    {
      rule: 'rereview',
      edge: 'yours',
      text: 'Re-review',
      detail: 'checks failing',
      primary: 'rereview',
      situation: 'rereview',
    },
  ],
  [
    '11 over 10',
    input({ item: theirs({ isDraft: true }, { pushedSinceReview: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Re-review', primary: 'rereview', situation: 'rereview' },
  ],
  [
    '4 keeps waiting on the author’s quiet primary, and no situation',
    input({ item: theirs({}, { mergeable: 'CONFLICTING' }), session: session('working') }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'new worktree',
      icon: 'ping',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '7 over 8',
    input({ item: mine({}, { ...failing, mergeable: 'CONFLICTING' }) }),
    {
      rule: 'conflicts',
      edge: 'blocked',
      text: 'Approved, but conflicts with its base',
      primary: 'open',
      situation: 'conflicts',
    },
  ],
  [
    '8 over 9',
    input({ item: mine({}, { ...failing, ...changes }) }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 14 checks failing',
      detail: 'changes requested',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],
  [
    '9 over 10',
    input({ item: mine({ isDraft: true }, { ...changes, comments: 2 }) }),
    {
      rule: 'changes_requested',
      edge: 'yours',
      text: 'Changes requested',
      detail: '2 comments',
      primary: 'open',
      situation: 'changes_requested',
    },
  ],
  [
    '11 over 12',
    input({ item: asked({ isDraft: true }, { pushedSinceReview: true }) }),
    { rule: 'rereview', edge: 'yours', text: 'Re-review', primary: 'rereview', situation: 'rereview' },
  ],
  [
    '12 over 13',
    input({ item: asked({ isDraft: true }, failing) }),
    { rule: 'review_draft', edge: 'waiting', text: 'Not ready for review', primary: 'open', quiet: true },
  ],
  [
    '15 gives way to 16 once auto-merge is on',
    input({ item: mine({}, { autoMerge: 'SQUASH' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'squash',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '16 over 17',
    input({ item: pr({ assigned: true }, { ...waitingOnTwo, autoMerge: 'REBASE' }) }),
    {
      rule: 'auto_merge',
      edge: 'waiting',
      text: 'Merges when green',
      detail: 'rebase',
      icon: 'bolt',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    '17 over 18',
    input({ item: pr({ assigned: true }, { ...running, ...waitingOnTwo }) }),
    { rule: 'assigned_pr', edge: 'yours', text: 'Assigned to you', primary: 'review' },
  ],

  // Realistic items.
  [
    'a review request with failing checks',
    input({ item: asked({}, failing) }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'checks failing',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    'a review request with conflicts and failing checks',
    input({ item: asked({}, { ...failing, mergeable: 'CONFLICTING' }) }),
    {
      rule: 'review',
      edge: 'yours',
      text: 'Your review',
      detail: 'conflicts with its base',
      primary: 'review',
      situation: 'review_requested',
    },
  ],
  [
    'the user’s own draft with checks running',
    input({ item: mine({ isDraft: true }, { ...running, ...waitingOnTwo }) }),
    { rule: 'my_draft', edge: 'yours', text: 'Draft', detail: 'not marked ready', primary: 'open' },
  ],
  [
    'someone else’s pull request assigned to the user, failing its checks',
    input({ item: pr({ assigned: true, author: 'contributor-a' }, failing) }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 14 checks failing',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],
  [
    'someone else’s pull request assigned to the user, approved and green',
    input({ item: pr({ assigned: true, author: 'contributor-a' }) }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    'someone else’s pull request assigned to the user, waiting on reviewers',
    input({ item: pr({ assigned: true, author: 'contributor-a' }, waitingOnTwo) }),
    { rule: 'assigned_pr', edge: 'yours', text: 'Assigned to you', primary: 'review' },
  ],
  [
    'the user’s own pull request with changes requested and failing checks',
    input({ item: mine({}, { ...changes, ...failing }) }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 14 checks failing',
      detail: 'changes requested',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],
  [
    'an issue the user opened, unassigned',
    input({ item: issue({ authored: true }) }),
    { rule: 'issue', edge: 'waiting', text: 'Opened by you', primary: 'read', quiet: true },
  ],
  [
    'a pull request pushed since the user’s review, failing its checks',
    input({ item: asked({ reviewRequest: 'pushed' }, { ...failing, ...changes, pushedSinceReview: true }) }),
    {
      rule: 'rereview',
      edge: 'yours',
      text: 'Re-review',
      detail: 'checks failing',
      primary: 'rereview',
      situation: 'rereview',
    },
  ],
  [
    'a review request with a live session',
    input({ item: asked(), session: session('working') }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'new worktree',
      icon: 'ping',
      primary: 'review',
      situation: 'review_requested',
      quiet: true,
    },
  ],
  [
    'a Dependabot pull request assigned to the user',
    input({ item: pr({ assigned: true, author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }, waitingOnTwo) }),
    { rule: 'assigned_pr', edge: 'yours', text: 'Assigned to you', primary: 'review' },
  ],
  [
    'a Dependabot pull request assigned to the user, failing its checks',
    input({ item: pr({ assigned: true, author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }, failing) }),
    {
      rule: 'checks_failing',
      edge: 'blocked',
      text: '1 of 14 checks failing',
      primary: 'open',
      situation: 'checks_failing',
    },
  ],
  [
    'a Dependabot pull request assigned to the user, approved and green',
    input({ item: pr({ assigned: true, author: 'dependabot[bot]', authorIsBot: true, trust: 'bot' }) }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    'the user’s approved green pull request while GitHub works out whether it can merge',
    input({ item: mine({}, { mergeable: 'UNKNOWN' }) }),
    { rule: 'waiting', edge: 'waiting', text: 'Approved', primary: 'open', quiet: true },
  ],
  [
    'a failed session older than a day',
    input({ item: mine(), session: session('failed'), sessionFresh: false }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    'a pull request assigned to the user, changes requested by the user, conflicting, not pushed to since',
    input({
      item: pr(
        { assigned: true, author: 'contributor-a' },
        { ...changes, viewerVerdict: 'changes', mergeable: 'CONFLICTING', ...failing },
      ),
    }),
    {
      rule: 'awaiting_author',
      edge: 'waiting',
      text: 'Waiting on the author',
      detail: 'you requested changes, conflicts with its base',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'the same pull request once its author pushed',
    input({
      item: pr(
        { assigned: true, author: 'contributor-a' },
        { ...changes, viewerVerdict: 'changes', mergeable: 'CONFLICTING', ...failing, pushedSinceReview: true },
      ),
    }),
    {
      rule: 'rereview',
      edge: 'yours',
      text: 'Re-review',
      detail: 'conflicts with its base',
      primary: 'rereview',
      situation: 'rereview',
    },
  ],
  [
    'the same pull request, not pushed to, snoozed',
    input({
      tab: 'snoozed',
      item: pr(
        { assigned: true, author: 'contributor-a', snoozedUntil: '2026-06-16T18:45:00Z' },
        { ...changes, viewerVerdict: 'changes', mergeable: 'CONFLICTING' },
      ),
    }),
    {
      rule: 'snoozed',
      edge: 'none',
      text: '',
      icon: 'clock',
      triage: true,
      state: 'Waiting on the author',
      primary: 'unsnooze',
      quiet: true,
    },
  ],
  [
    'a pull request assigned to the user, who approved it, with a workflow run held',
    input({ item: approved({}, held(1)) }),
    {
      rule: 'runs_held',
      edge: 'urgent',
      text: '1 run awaits your approval',
      detail: 'you approved',
      icon: 'clock',
      primary: 'open',
    },
  ],
  [
    'a pull request assigned to the user, who approved it, with conflicts',
    input({ item: approved({}, { mergeable: 'CONFLICTING', ...running }) }),
    {
      rule: 'approved_by_you',
      edge: 'waiting',
      text: 'Approved by you',
      detail: 'conflicts with its base',
      primary: 'open',
      quiet: true,
    },
  ],
  [
    'a pull request assigned to the user, who approved it, ready to merge',
    input({
      item: approved(
        {},
        {
          checks: { state: 'SUCCESS', passed: 13, failed: 0, pending: 0, skipped: 0, awaiting: 0, awaitingOnGitHub: 0 },
        },
      ),
    }),
    { rule: 'ready', edge: 'ready', text: 'Approved · ready to merge', primary: 'merge' },
  ],
  [
    'an idle session',
    input({ item: asked(), session: session('idle') }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'review', situation: 'review_requested' },
  ],

  // A finished fix pass that recommends approving makes the review the card asks for Approve.
  [
    'a review a fix pass recommends approving',
    input({ item: asked(), fixApproves: true }),
    { rule: 'review', edge: 'yours', text: 'Your review', primary: 'approve', situation: 'review_requested' },
  ],
  [
    'a re-review a fix pass recommends approving',
    input({ item: theirs({}, { pushedSinceReview: true, reviewRequestedAgain: true }), fixApproves: true }),
    { rule: 'rereview', edge: 'yours', text: 'Review re-requested', primary: 'approve', situation: 'rereview' },
  ],
  [
    'a fix pass’s approval waits while an agent works on it',
    input({
      item: asked(),
      fixApproves: true,
      session: session('working', { worktree: '', worktreeAction: '' }),
    }),
    {
      rule: 'agent_working',
      edge: 'agent',
      text: 'Claude is on it',
      detail: 'in the clone',
      icon: 'ping',
      primary: 'review',
      quiet: true,
      situation: 'review_requested',
    },
  ],
  [
    'a fix pass’s approval leaves a card still reading its details alone',
    input({ item: item({ reviewRequest: 'you' }), fixApproves: true }),
    { rule: 'loading', edge: 'waiting', text: 'Reading details…', primary: 'review', quiet: true },
  ],
]

describe('nextStep', () => {
  it.each(cases)('%s', (_name, given, want) => {
    expect(nextStep(given)).toEqual(step(want))
  })

  it('leaves every move but a review alone when a fix pass recommends approving', () => {
    const others = [mine({}, failing), mine({ isDraft: true }), issue({ assigned: true })]

    for (const other of others) {
      expect(nextStep(input({ item: other, fixApproves: true }))).toEqual(nextStep(input({ item: other })))
    }
  })
})

describe('autopilotState', () => {
  it('reads where a routine stands from a card’s autopilot prop', () => {
    expect(autopilotState('needs:Heal bot PRs: nightly')).toEqual({ state: 'needs', routine: 'Heal bot PRs: nightly' })
    expect(autopilotState('working:Fix checks')).toEqual({ state: 'working', routine: 'Fix checks' })
    expect(autopilotState('')).toEqual({ state: '', routine: '' })
    expect(autopilotState('done:Fix checks')).toEqual({ state: '', routine: '' })
  })
})

describe('cardEdgeAt', () => {
  const asked = item({ reviewRequest: 'you', details: details() })
  const hour = 3_600_000
  const ago = (ms: number) => new Date(FIXED_NOW.getTime() - ms).toISOString()

  it('is the edge a card in its list’s own tab shows, from the item alone', () => {
    expect(cardEdgeAt(asked, undefined, '', FIXED_NOW)).toBe('yours')
    expect(cardEdgeAt(item({ authored: true, details: details() }), undefined, '', FIXED_NOW)).toBe('ready')
    expect(cardEdgeAt(item({ details: null }), undefined, '', FIXED_NOW), 'its details still loading').toBe('waiting')
  })

  it('reads the card’s session at now: one waiting on the user, at work, or failed lately', () => {
    expect(cardEdgeAt(asked, [agentSession({ state: 'needs_input' })], '', FIXED_NOW)).toBe('urgent')
    expect(cardEdgeAt(asked, [agentSession({ state: 'working' })], '', FIXED_NOW)).toBe('agent')

    const failed = agentSession({ state: 'failed', endedAt: ago(hour), lastMessage: 'Tests failed' })
    expect(cardEdgeAt(asked, [failed], '', FIXED_NOW)).toBe('blocked')
    expect(
      cardEdgeAt(asked, [failed], '', new Date(FIXED_NOW.getTime() + 24 * hour)),
      'a failure over a day old shows no more',
    ).toBe('yours')
  })

  it('reads where a routine stands, as the lists word it', () => {
    expect(cardEdgeAt(asked, undefined, 'needs:Heal bot PRs', FIXED_NOW)).toBe('urgent')
    expect(cardEdgeAt(asked, undefined, 'working:Fix checks', FIXED_NOW)).toBe('agent')
  })

  it('agrees with nextStep in the list’s own tab, whatever the story says of a snooze or a nudge', () => {
    const back = { ...asked, snoozedUntil: ago(hour) }

    expect(cardEdgeAt(back, undefined, '', FIXED_NOW)).toBe(
      nextStep({
        item: back,
        tab: 'inbox',
        session: null,
        sessionFresh: false,
        backFromSnooze: true,
        nudge: { due: true, words: 'quiet for 3 days' },
        autopilot: autopilotState(''),
        agent: 'Claude',
        mutedTarget: '',
      }).edge,
    )
  })
})

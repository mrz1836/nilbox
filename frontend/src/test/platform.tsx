// A typed fake of the platform module, the window's only door to the desktop shell. A test
// file installs it with one line, which Vitest runs before anything imports the platform:
//
//   vi.mock('../platform', () => import('../test/platform').then((fake) => fake.platform))
//
// and then reads and drives that same fake through the exports below. Vitest gives each
// test file a module registry of its own, so each file has its own fake; the
// configuration's mockReset puts every function back to its default before each test.

import { act, render } from '@testing-library/react'
import type { ComponentType, ReactNode } from 'react'
import { vi, type Mock } from 'vitest'

import { brand } from '../generated/brand'

import { withRepoRule } from '../lib/repoRules'
import { goesPastRules } from '../lib/routineBuilder'
import type * as real from '../platform'
import type * as realEndedTogether from '../platform/endedTogether'
import type * as realPane from '../platform/pane'
import { clockAt, FIXED_NOW, withClock } from './clock'
import {
  advisory,
  afterMerge,
  agentRun,
  agentRunView,
  assigneeCandidates,
  agentVersions,
  toolVersions,
  agents,
  activityPage,
  appInfo,
  autopilotCatalog,
  autopilotEngine,
  autopilotGlance,
  autopilotMatch,
  backupImported,
  backupPreview,
  branchStatus,
  budgetGauge,
  checkResult,
  cloneTarget,
  contact,
  defaultPrompts,
  described,
  describeAgentChoice,
  describeConversation,
  describePluginState,
  describeStatus,
  describeTurn,
  explanation,
  fileCheck,
  fixAlert,
  fixPass,
  fixPlan,
  galleryTemplate,
  githubSignIn,
  githubThreadList,
  githubThreads,
  bulkRunning,
  hookActionResult,
  hookChecksResult,
  hookInstallAll,
  hooksList,
  importPreview,
  installResult,
  integrationsConfig,
  issue,
  issueReplies,
  issueResult,
  repoLabels,
  issueTimeline,
  itemDraft,
  integrationTools,
  itemResolution,
  launchDefaults,
  launchPreview,
  launchResult,
  linkedClone,
  locationPreview,
  locationState,
  manifestsPage,
  profile,
  prompt,
  promptBackup,
  prompts,
  readiness,
  releaseCandidates,
  releaseOffer,
  releaseResult,
  removeResult,
  replyList,
  repoLaunchPreview,
  repoResolution,
  repoScripts,
  repoTarget,
  workflowRun,
  resolution,
  securityRepoView,
  securityStatus,
  securityTrend,
  securityView,
  review,
  reviewerCandidates,
  reviewResult,
  myScript,
  routine,
  routineImportPreview,
  routineReady,
  routineStats,
  routineSuggestions,
  routineTest,
  runEventsPage,
  runPreview,
  scriptClones,
  scriptRun,
  scriptRunChunk,
  serviceStatus,
  sessionsSnapshot,
  settings,
  inboxOrder,
  setupSignals,
  terminalChoices,
  paneStatus,
  snapshot,
  snoozeTemplate,
  statusWatch,
  sweepReport,
  updateReady,
  updateStatus,
  moveResult,
  nilMoment,
  userScript,
  variables,
  worktreeDetails,
  worktreesSnapshot,
} from './fixtures'

type Platform = typeof real

// Loose is a platform function as the fake implements it: the real function's arguments,
// answered with a plain promise where the real one returns Wails' CancellablePromise. The
// callers treat any promise alike, and cancel only one that can be cancelled.
type Loose<F> = F extends (...args: infer A) => real.CancellablePromise<infer R> ? (...args: A) => Promise<R> : F

// FakePlatform is the platform with every function a mock of its Loose form, so a test
// that calls one with the wrong arguments, answers for one with the wrong value, or reads
// its calls (mock.calls, mock.lastCall) as the wrong types does not compile. A value the
// platform hands out as it is, such as a generated constant, stays that value.
export type FakePlatform = {
  [K in keyof Platform]: Platform[K] extends (...args: never[]) => unknown ? Mock<Loose<Platform[K]>> : Platform[K]
}

// WindowEvent names an event the shell sends the window, and EventData is what it carries.
type WindowEvent = Parameters<Platform['on']>[0]
type EventData<E extends WindowEvent> = Parameters<Parameters<typeof real.on<E>>[1]>[0]

// EventArgs is what emit and send take after an event's name: its data, which an event
// that carries nothing may leave out.
type EventArgs<E extends WindowEvent> = [keyof EventData<E>] extends [never]
  ? [data?: EventData<E>]
  : [data: EventData<E>]

// Listener is a subscription the fake keeps, whatever its event's data.
type Listener = (data: unknown) => void

// pastRulesUnaccepted is the backend's refusal of a routine that may merge past the rules,
// saved without the user's confirmation.
export const pastRulesUnaccepted =
  'Confirm that this routine may merge your own pull requests past the rules, then save it.'

// stored answers a settings setter: the fixture's settings with the one change made, as
// every setter returns the settings as stored after its change.
function stored(change: Partial<real.Settings> = {}): Promise<real.Settings> {
  return Promise.resolve(settings(change))
}

// sensitiveFiles is the fixture's sensitive-file choices with change made.
function sensitiveFiles(change: Partial<real.Settings['sensitiveFiles']>): Partial<real.Settings> {
  return { sensitiveFiles: { ...settings().sensitiveFiles, ...change } }
}

// autopilotSettings is the fixture's Autopilot settings with change made.
function autopilotSettings(change: Partial<real.AutopilotConfig>): Partial<real.Settings> {
  return { autopilot: { ...settings().autopilot, ...change } }
}

// threadRules is the fixture's GitHub notification rules with change made.
function threadRules(change: Partial<real.ThreadRules>): Partial<real.Settings> {
  return { githubNotifications: { ...settings().githubNotifications, ...change } }
}

// fromInput is a prompt the editor saves, as the library lists it once stored.
function fromInput(input: Parameters<Platform['createPrompt']>[0]): Partial<real.Prompt> {
  return {
    ...input,
    models: input.models ?? {},
    extraFlags: input.extraFlags ?? {},
    alertKinds: input.alertKinds ?? [],
  }
}

// answers are the fake's defaults: every read answers with the shared fixtures, every
// write succeeds, and on() subscribes through subscribe. self is the fake they become, for
// an answer that answers as another call does.
function answers(
  subscribe: Loose<Platform['on']>,
  self: () => FakePlatform,
): { [K in keyof Platform]: Loose<Platform[K]> } {
  const done = () => Promise.resolve()
  const inbox = () => Promise.resolve(snapshot())

  return {
    getAppInfo: () => Promise.resolve(appInfo()),
    reportFirstPaint: done,
    agentVersions: () => Promise.resolve(agentVersions()),
    toolVersions: () => Promise.resolve(toolVersions()),
    bugReportURL: () => Promise.resolve('https://github.com/acme-org/example-repo/issues/new?template=bug_report.yml'),
    feedbackURL: () => Promise.resolve('https://github.com/acme-org/example-repo/issues/new?template=BLANK_ISSUE'),

    getBudget: () => Promise.resolve(budgetGauge()),
    checkBudget: () => Promise.resolve(budgetGauge()),
    getServiceStatus: () => Promise.resolve(serviceStatus()),
    checkServiceStatus: () => Promise.resolve(serviceStatus()),
    getAutopilotGlance: () => Promise.resolve(autopilotGlance()),
    // No routine, and no history, unless a test asks for them.
    AutopilotMode: { ModeDryRun: 'dryRun', ModeAsk: 'ask', ModeAuto: 'auto', DefaultMode: 'ask' },
    listRoutines: () => Promise.resolve([]),
    routineNames: () => Promise.resolve([]),
    duplicateRoutine: (id) => Promise.resolve(routine({ id: id + 10, name: 'Snooze passing bot PRs copy' })),
    deleteRoutine: done,
    setRoutineEnabled: (id, enabled) =>
      Promise.resolve(routine({ id, enabled, enabledAt: enabled ? '2026-06-15T12:00:00Z' : null })),
    setRoutineMode: (id, mode) => Promise.resolve(routine({ id, mode })),
    routineMatching: () => Promise.resolve({ count: 0, pullRequests: 0, issues: 0, unknown: 0, incomplete: false }),
    routineMatchStored: () => Promise.resolve({ count: 0, pullRequests: 0, issues: 0, unknown: 0, incomplete: false }),
    // Describe it is ready, with no conversation, no card from outside, and the plugin not
    // installed, unless a test says so. A message starts a turn that runs.
    describeItStatus: () => Promise.resolve(describeStatus()),
    describeItAgent: () => Promise.resolve(describeAgentChoice()),
    setDescribeItAgent: (choice) => Promise.resolve(choice),
    describeItConversation: () => Promise.resolve(describeConversation()),
    newDescribeItConversation: (choice) =>
      Promise.resolve(describeConversation({ id: '00000000-0000-4000-8000-000000000001', agent: choice })),
    sendToDescribeIt: (message) =>
      Promise.resolve(
        describeConversation({
          id: '00000000-0000-4000-8000-000000000001',
          running: true,
          turns: [describeTurn({ text: message.text, state: 'running', endedAt: '', reply: '', cost: null })],
        }),
      ),
    stopDescribeIt: done,
    describeItEvents: () => Promise.resolve(runEventsPage({ done: true })),
    describeItProposals: () => Promise.resolve([]),
    settleDescribeItCard: done,
    discardDescribeItProposal: done,
    describeItPlugins: () => Promise.resolve([describePluginState()]),
    installDescribeItPlugin: () => Promise.resolve([describePluginState({ installed: true, version: '1.0.0' })]),
    removeDescribeItPlugin: () => Promise.resolve([describePluginState()]),
    routineWatching: () => Promise.resolve([]),
    getAutopilotEngine: () => Promise.resolve(autopilotEngine()),
    autopilotActivity: () => Promise.resolve(activityPage({ days: [] })),
    autopilotActivityFrom: () => Promise.resolve(activityPage({ days: [] })),
    autopilotItemHistory: (itemId) => Promise.resolve({ itemId, matches: [], open: 0 }),
    latestAutopilotMatches: () => Promise.resolve([]),
    upcomingAutopilotRuns: () => Promise.resolve([]),
    undoAutopilot: (ids) => Promise.resolve({ putBack: ids ?? [], left: [], skipped: [], words: 'Put back 1 item.' }),
    tryRoutineAgain: () => Promise.resolve([]),
    approveAutopilotBacklog: () => Promise.resolve([]),
    skipAutopilotBacklog: (_routineId, ids) =>
      Promise.resolve(ids.map((id) => autopilotMatch({ id, state: 'dismissed', reason: 'you_skipped' }))),
    previewAutopilotActions: () => Promise.resolve([]),
    leaveItemAlone: done,
    letRoutineActAgain: done,
    clearAutopilotHistory: () => Promise.resolve({ removed: 4, kept: 1 }),
    // The builder renders from the real catalog, and a draft reads with no problem.
    getAutopilotCatalog: () => Promise.resolve(autopilotCatalog()),
    suggestForRoutines: () => Promise.resolve(routineSuggestions()),
    describeRoutine: () => Promise.resolve(described()),
    testRoutine: () => Promise.resolve(routineTest()),
    // No agent works, and none waits, unless a test says so.
    autopilotWorking: () => Promise.resolve({ working: [] }),
    autopilotRunEvents: () => Promise.resolve(runEventsPage({ done: true })),
    autopilotRunEventsBefore: () => Promise.resolve(runEventsPage({ done: true })),
    autopilotRunView: (id) => Promise.resolve(agentRunView({ run: agentRun({ id }) })),
    autopilotRunBySession: () => Promise.resolve(0),
    autopilotRunDiff: () => Promise.resolve({ from: '', patch: '', cut: false, untracked: [] }),
    autopilotRunsToday: () => Promise.resolve({ background: 0, terminal: 0, actions: 0 }),
    stopAutopilotRun: done,
    stopAllAutopilotRuns: done,
    // A new routine whose Merge it may go past the rules saves only with the user's
    // confirmation, as the backend's Save does; any that goes past them saves accepted.
    saveRoutine: (d) => {
      const made = d.id === undefined || d.id === 0
      const past = goesPastRules(d.spec)

      if (past && made && d.acceptPastRules !== true) {
        return Promise.reject(new Error(pastRulesUnaccepted))
      }

      return Promise.resolve(
        routine({ id: made ? 11 : (d.id ?? 11), name: d.name, spec: d.spec, pastRules: past ? 'allowed' : '' }),
      )
    },
    previewRoutineRun: () => Promise.resolve(runPreview()),
    // Nothing waits for the user, and this Mac is ready, unless a test says otherwise.
    autopilotNeedsYou: () => Promise.resolve([]),
    approveMatches: (ids) =>
      Promise.resolve((ids ?? []).map((id) => autopilotMatch({ id, state: 'queued', approved: true, closedAt: null }))),
    postReviewAsComment: (id) =>
      Promise.resolve([autopilotMatch({ id, state: 'queued', approved: true, closedAt: null })]),
    skipMatch: (id) => Promise.resolve(autopilotMatch({ id, state: 'dismissed', reason: 'you_skipped' })),
    getAutopilotReadiness: () => Promise.resolve(readiness()),
    checkAutopilotReadiness: () => Promise.resolve(readiness()),
    runRoutineNow: (id, itemId) =>
      Promise.resolve({
        ran: true,
        match: autopilotMatch({
          id: 40,
          routineId: id,
          item: { ...autopilotMatch().item, id: itemId },
          manual: true,
          approved: true,
          state: 'queued',
          reason: '',
          words: 'It starts as soon as a slot frees.',
          closedAt: null,
        }),
      }),
    explainRoutine: (id, itemId) => Promise.resolve(explanation({ routineId: id, itemId })),
    // The gallery holds the flagship and Snooze passing bot PRs, nothing suggested, and every
    // import and export goes through, unless a test says otherwise.
    listTemplates: () => Promise.resolve([galleryTemplate(), snoozeTemplate()]),
    routineFromItem: (itemId) =>
      Promise.resolve(itemDraft({ item: { ...itemDraft().item, id: itemId, number: itemId } })),
    draftReadiness: (d) => Promise.resolve(routineReady({ routineId: 0, name: d.name })),
    declineGraduate: (id) => Promise.resolve(routine({ id })),
    exportRoutines: (_path, ids) => Promise.resolve({ routines: ids?.length ?? 2, prompts: 0 }),
    previewRoutineImport: () => Promise.resolve(routineImportPreview()),
    importRoutines: () => Promise.resolve({ routines: ['Triage bugs'], prompts: ['Triage'] }),
    addStarterPrompt: (key) => Promise.resolve(prompt({ id: 21, starterKey: key })),
    // The user has one script, Lint; Run on the matches now runs on every item it is given;
    // and a routine's week holds nothing, unless a test says otherwise.
    autopilotMyScripts: () => Promise.resolve([myScript()]),
    runOnMatches: (id, items) =>
      Promise.resolve({
        matches: (items ?? []).map((itemId, i) =>
          autopilotMatch({
            id: 50 + i,
            routineId: id,
            item: { ...autopilotMatch().item, id: itemId },
            approved: true,
            state: 'queued',
            reason: '',
            closedAt: null,
          }),
        ),
        skipped: 0,
        words: `Running on ${String((items ?? []).length)} items.`,
      }),
    routineStats: () => Promise.resolve(routineStats()),
    itemsByID: () => Promise.resolve([]),

    getInboxSnapshot: inbox,
    refreshInbox: inbox,
    refreshItem: inbox,
    dismissItem: inbox,
    snoozeItem: inbox,
    restoreItem: inbox,
    pinItem: inbox,
    unpinItem: inbox,
    unassignItem: inbox,
    removeReviewRequest: inbox,
    nudgeAuthor: () =>
      Promise.resolve({ snapshot: snapshot(), url: 'https://github.com/acme-org/example-repo/pull/7#issuecomment-1' }),
    noteNudges: inbox,
    markItemsSeen: done,
    markItemUnseen: done,
    checkItemFiles: () => Promise.resolve(fileCheck()),

    // Each time at nil is the first day, unlocking nothing, unless a test says otherwise.
    reachedNil: (reach) => Promise.resolve(nilMoment({ earned: reach.earned, cleared: reach.cleared })),

    // The user has saved no contacts, and the directory knows no one's name, unless a test
    // says otherwise. Save and Delete answer with what was asked of them alone.
    listContacts: () => Promise.resolve([]),
    lookupContact: (login) =>
      Promise.resolve({
        ...contact({ login }),
        name: '',
        slack: '',
        email: '',
        githubName: '',
        saved: false,
        updatedAt: '',
      }),
    saveContact: (c) =>
      Promise.resolve(c.name === '' && c.slack === '' && c.email === '' ? [] : [{ ...c, saved: true }]),
    deleteContact: () => Promise.resolve([]),

    listProfiles: () => Promise.resolve([profile(), profile({ agent: 'codex', folder: '~/.codex' })]),
    listAgents: () => Promise.resolve(agents()),
    rediscoverProfiles: () => Promise.resolve([profile(), profile({ agent: 'codex', folder: '~/.codex' })]),

    // The setup is done, so no test meets it unless it asks for it.
    getSetup: () => Promise.resolve({ done: true, step: 'welcome' }),
    setSetupStep: (step) => Promise.resolve({ done: false, step }),
    finishSetup: () => Promise.resolve({ done: true, step: 'welcome' }),
    restartSetup: () => Promise.resolve({ done: false, step: 'welcome' }),
    checkGitHub: () => Promise.resolve(githubSignIn()),
    listTerminals: () => Promise.resolve(terminalChoices()),
    setupSignals: () => Promise.resolve(setupSignals()),
    resetApp: () => Promise.resolve({ savedTo: '~/data/backups/example before reset 20261115T120000Z.json' }),

    launch: () => Promise.resolve(launchResult()),
    runsTerminal: () => Promise.resolve(settings().terminal),
    resolveLaunch: () => Promise.resolve(resolution()),
    resolveLaunches: (ids) => Promise.resolve((ids ?? []).map((itemId) => itemResolution({ itemId }))),
    previewLaunch: () => Promise.resolve(launchPreview()),
    cloneTarget: () => Promise.resolve(cloneTarget()),
    cloneRepo: () => Promise.resolve(cloneTarget()),
    cloneRepository: (repo) => Promise.resolve(cloneTarget({ repo, cloned: true })),
    linkClone: () => Promise.resolve(linkedClone()),
    resumeSession: () => Promise.resolve(launchResult({ worktreeAction: 'resume' })),
    takeOverRun: () => Promise.resolve(launchResult({ worktreeAction: 'resume' })),
    resolveRepoLaunch: () => Promise.resolve(repoResolution()),
    resolveRepoLaunches: (req) => Promise.resolve(req.repos.map((repo) => repoTarget(repo))),
    previewRepoLaunch: () => Promise.resolve(repoLaunchPreview()),
    findFailedRun: () => Promise.resolve(workflowRun()),
    launchRepo: () =>
      Promise.resolve(
        launchResult({
          clonePath: '~/projects/api-server',
          dir: `~/projects/.${brand.slug}/worktrees/api-server/deps-20260615`,
          worktree: 'deps-20260615',
          worktreeAction: 'create',
          prompt: 'Upgrade deps',
        }),
      ),

    listSessions: () => Promise.resolve(sessionsSnapshot()),
    listFixes: () => Promise.resolve([]),
    tellFixAuthor: (sessionId) =>
      Promise.resolve(
        fixPass({
          sessionId,
          notice: {
            state: 'told',
            commentUrl: 'https://github.com/acme-org/example-repo/pull/7#issuecomment-9',
            inBody: true,
            problem: '',
          },
          canTell: false,
        }),
      ),
    focusSession: done,
    showSessionFolder: done,
    forgetSession: done,
    sessionLastWords: () => Promise.resolve({ text: 'The change looks good.', partial: false }),
    sessionUsage: () =>
      Promise.resolve({
        known: false,
        fromRun: false,
        input: 0,
        output: 0,
        cacheRead: 0,
        cacheWrite: 0,
        total: 0,
        partial: false,
      }),

    openReview: () => Promise.resolve(review()),
    refreshReview: () => Promise.resolve(review()),
    readReviewAgain: () => Promise.resolve(review()),
    rebuildReview: () => Promise.resolve(review()),
    reviewPatches: (_id, _head, paths) =>
      Promise.resolve((paths ?? []).map((path) => ({ path, patch: '@@ -1 +1 @@\n-a\n+b', patchState: '' as const }))),
    reviewEarlier: () => Promise.resolve({ items: [], total: 0, before: '' }),
    actOnReview: () => Promise.resolve(reviewResult()),
    reviewerCandidates: () => Promise.resolve(reviewerCandidates()),
    learnReviewers: () => Promise.resolve(reviewerCandidates()),
    editReviewers: () => Promise.resolve({ sent: 1, failed: '' }),
    reviewAssigneeCandidates: () => Promise.resolve(assigneeCandidates()),
    learnReviewAssignees: () => Promise.resolve(assigneeCandidates()),
    searchReviewAssignees: () => Promise.resolve(assigneeCandidates()),
    editAssignees: () => Promise.resolve({ sent: 1, failed: '' }),
    peopleSummary: () => Promise.resolve({ people: 12, repos: 3 }),
    forgetPeople: () => Promise.resolve({ people: 0, repos: 0 }),
    openAdvisory: () => Promise.resolve(advisory()),
    refreshAdvisory: () => Promise.resolve(advisory()),
    readAdvisoryAgain: () => Promise.resolve(advisory()),
    actOnAdvisory: () => Promise.resolve({ message: 'Done', advisory: advisory() }),
    foundForkClones: () => Promise.resolve([]),
    judgeForkClones: () => Promise.resolve([]),
    removeForkClones: (picks) =>
      Promise.resolve((picks ?? []).map(({ path }) => ({ path, displayPath: path, removed: true, reason: '' }))),
    openIssue: (id) => Promise.resolve(issue({ id })),
    refreshIssue: (id) => Promise.resolve(issue({ id })),
    readIssueAgain: (id) => Promise.resolve(issue({ id })),
    issueEarlier: () => Promise.resolve(issueTimeline({ items: [], before: '' })),
    actOnIssue: () => Promise.resolve(issueResult()),
    issueReplies: () => Promise.resolve(issueReplies()),
    fillIssueReply: () => Promise.resolve('Looking into it, @octo-user.'),
    issueLabels: () => Promise.resolve(repoLabels()),
    issueAssigneeCandidates: () => Promise.resolve(assigneeCandidates()),
    learnIssueAssignees: () => Promise.resolve(assigneeCandidates()),
    searchIssueAssignees: () => Promise.resolve(assigneeCandidates()),
    issueAvatars: () => Promise.resolve({}),
    cardPictures: () => Promise.resolve({}),
    editIssue: () => Promise.resolve({ sent: 1, failed: '' }),
    reviewReplies: () => Promise.resolve(replyList()),
    fillReply: () => Promise.resolve('Reviewed and approved. Thanks, @octo-other!'),

    listPrompts: () => Promise.resolve(prompts()),
    createPrompt: (input) => Promise.resolve(prompt({ ...fromInput(input), id: 9 })),
    updatePrompt: (id, input) => Promise.resolve(prompt({ ...fromInput(input), id })),
    deletePrompt: done,
    duplicatePrompt: (id) => Promise.resolve(prompt({ id })),
    resetPrompt: (id) => Promise.resolve(prompt({ id })),
    checkPrompt: () => Promise.resolve(checkResult()),
    listPromptVariables: () => Promise.resolve(variables()),
    getDefaultPrompts: () => Promise.resolve(defaultPrompts()),
    setDefaultPrompt: done,
    setReplyDefault: done,
    setSlotDefault: done,
    setAlertDefault: () => Promise.resolve(defaultPrompts()),
    exportPrompts: (_path, ids) =>
      Promise.resolve({ prompts: ids === null || ids.length === 0 ? prompts().length : ids.length, replies: 0 }),
    listPromptBackups: () => Promise.resolve([promptBackup()]),
    previewPromptImport: () => Promise.resolve(importPreview()),
    importPrompts: (chosen) =>
      Promise.resolve({ added: chosen?.length ?? 0, replaced: 0, skipped: 0, defaults: 0, first: 9 }),

    securityCards: () => Promise.resolve(securityView()),
    // A read only if the view changed answers with the view securityCards answers, whatever a
    // test made that answer, and so always with it, as a whole read would; a test of a read
    // that finds nothing changed answers for this call itself.
    securityCardsIfChanged: () =>
      self()
        .securityCards()
        .then((view) => ({ version: view.version, view })),
    // A read in a lens answers with the view in it: the cards by fix securityCards answers
    // while they are by fix (whatever a test made them), else the default ones; or
    // example-api's card by repository.
    securityCardsIn: (lens) =>
      (lens === 'repo'
        ? Promise.resolve(securityRepoView())
        : self()
            .securityCards()
            .then((view) => (view.lens === 'fix' ? view : securityView()))
      ).then((view) => ({ version: view.version, view })),
    securityStatus: () => Promise.resolve(securityStatus()),
    checkSecurityNow: () => Promise.resolve(securityStatus()),
    refreshSecurityCard: () => Promise.resolve(securityView()),
    snoozeSecurity: () => Promise.resolve(securityView()),
    dismissSecurity: () => Promise.resolve(securityView()),
    restoreSecurity: () => Promise.resolve(securityView()),
    setSecuritySortOrder: (order) => Promise.resolve(securityView({ order })),
    // A change of lens answers with the view in that lens, as Go does: example-api's card by
    // repository, or the default cards by fix.
    setSecurityLens: (lens) => Promise.resolve(lens === 'repo' ? securityRepoView() : securityView()),
    setSecurityWarningsHidden: () => Promise.resolve(securityStatus()),
    securityRelated: () => Promise.resolve({ enabled: false, pulls: [] }),
    securityTrend: () => Promise.resolve(securityTrend()),
    // A repository's fix plan is example-api's one lodash bump, to do, unless a test says.
    repoFixPlan: () => Promise.resolve(fixPlan()),
    // A fix's alerts are lodash's two in web/package.json, high, unless a test says.
    securityUnitAlerts: () => Promise.resolve([fixAlert(1), fixAlert(2)]),

    BackupMode: { ModeMerge: 'combine', ModeReplace: 'replace' },
    exportBackup: (path, sections) =>
      Promise.resolve({ path, sections: (sections ?? []).map((section) => ({ section, items: 3 })) }),
    previewBackup: (path) => Promise.resolve(backupPreview({ path })),
    importBackup: (req) => Promise.resolve(backupImported(req.sections ?? [])),
    chooseFileToOpen: () => Promise.resolve(''),
    chooseFolder: () => Promise.resolve(''),
    chooseFileToSave: () => Promise.resolve(''),

    listLaunchDefaults: () => Promise.resolve([]),
    checkLaunchDefaults: () => Promise.resolve([]),
    saveLaunchDefaults: () => Promise.resolve(launchDefaults()),
    removeLaunchDefaults: done,
    listLaunchTargets: () => Promise.resolve([]),

    getSettings: () => stored(),
    setTerminal: (terminal) => stored({ terminal }),
    setRunsTerminal: (runsTerminal) => stored({ runsTerminal }),
    setCloneRoot: (cloneRoot) => stored({ cloneRoot }),
    addCloneLocations: (paths) =>
      stored({ cloneLocations: (paths ?? []).map((path) => ({ path, kind: 'folder' as const })) }),
    removeCloneLocation: () => stored(),
    previewCloneLocation: (path) => Promise.resolve(locationPreview({ path })),
    checkCloneLocations: () => Promise.resolve([locationState()]),
    suggestCloneRoots: () => Promise.resolve([]),
    createCloneRoot: (cloneRoot) => stored({ cloneRoot }),
    setDefaultAgent: (defaultAgent) => stored({ defaultAgent }),
    setDefaultProfile: (agent, name) => stored({ defaultProfiles: { ...settings().defaultProfiles, [agent]: name } }),
    setWorktreeDefault: (worktreeDefault) => stored({ worktreeDefault }),
    setWorktreeAutoCleanup: (worktreeAutoCleanup) => stored({ worktreeAutoCleanup }),
    setWorktreeReviewCleanup: (worktreeReviewCleanup) => stored({ worktreeReviewCleanup }),
    setPullAfterMerge: (pullAfterMerge) => stored({ pullAfterMerge }),
    setFollowSessions: (followSessions) => stored({ followSessions }),
    setPaneAddsClones: (paneAddsClones) => stored({ paneAddsClones }),
    setPaneShowsItem: (paneShowsItem) => stored({ paneShowsItem }),
    setCodexEffort: (codexEffort) => stored({ codexEffort }),
    setCodexFast: (codexFast) => stored({ codexFast }),
    setClaudeAPIKey: (claudeApiKey) => stored({ claudeApiKey }),
    setCodexAPIKey: (codexApiKey) => stored({ codexApiKey }),
    setMenuBar: (menuBar) => stored({ menuBar }),
    setNotificationBanner: (kind, on) => stored({ bannersOff: on ? [] : [kind] }),
    setSnoozeDays: (snoozeDays) => stored({ snoozeDays }),
    setSnoozeWake: (snoozeWake) => stored({ snoozeWake }),
    setTrustedBots: (trustedBots) => stored({ trustedBots: trustedBots ?? [] }),
    resetTrustedBots: () => stored(),
    setSensitiveScope: (scope) => stored(sensitiveFiles({ scope })),
    setSensitiveCategory: (id, on) => stored(sensitiveFiles({ off: on ? [] : [id] })),
    setSensitivePatterns: (patterns) => stored(sensitiveFiles({ patterns: patterns ?? [] })),
    matchSensitivePath: () => Promise.resolve({ sensitive: false, category: '', label: '', level: '', pattern: '' }),
    getTheme: () => Promise.resolve('system'),
    setTheme: (theme) => stored({ theme }),
    setTextSize: (textSize) => stored({ textSize }),
    setCelebrations: (celebrations) => stored({ celebrations }),
    setToastSeconds: (toastSeconds) => stored({ toastSeconds }),
    getCollapsedSections: () => Promise.resolve([]),
    setSectionCollapsed: (section, collapsed) => stored({ collapsedSections: collapsed ? [section] : [] }),
    getPinnedCollapsed: () => Promise.resolve(false),
    setPinnedCollapsed: (pinnedCollapsed) => stored({ pinnedCollapsed }),
    setProjectsTipDismissed: (projectsTipDismissed) => stored({ projectsTipDismissed }),
    setReviewTab: (reviewTab) => stored({ reviewTab }),
    setNotificationsTab: (notificationsTab) => stored({ notificationsTab }),
    setConversationOrder: (conversationOrder) => stored({ conversationOrder }),
    getInboxOrder: () => Promise.resolve(inboxOrder()),
    setListSort: (section, sort) =>
      stored({ inboxOrder: inboxOrder({ sorts: sort === 'recent' ? {} : { [section]: sort } }) }),
    setListKind: (section, kind) =>
      stored({ inboxOrder: inboxOrder({ kinds: kind === 'all' ? {} : { [section]: kind } }) }),
    setStatusOrder: (statusOrder) => stored({ inboxOrder: inboxOrder({ statusOrder: statusOrder ?? [] }) }),
    setPinnedSort: (pinnedSort) => stored({ inboxOrder: inboxOrder({ pinnedSort }) }),
    setPriorityBasis: (priorityBasis) => stored({ inboxOrder: inboxOrder({ priorityBasis }) }),
    setHiddenLabels: (hiddenLabels) => stored({ hiddenLabels: hiddenLabels ?? [] }),
    setCardAvatars: (cardAvatars) => stored({ cardAvatars }),
    setCardDensity: (cardDensity) => stored({ cardDensity }),
    setCardUnread: (cardUnread) => stored({ cardUnread }),
    setIgnoredWorkflows: (ignoredWorkflows) => stored({ ignoredWorkflows: ignoredWorkflows ?? [] }),
    setMergeBotsOn: (mergeBotsOn) => stored({ mergeBotsOn }),
    setMergeBots: (mergeBots) => stored({ mergeBots: mergeBots ?? [] }),
    setWindowSize: (windowSize) => stored({ windowSize }),
    setBranchRules: (branches) => stored({ branches: { ...branches, protected: branches.protected ?? [] } }),
    setRepoRule: (target, rule) => stored({ repoRules: withRepoRule(settings().repoRules, target, rule) }),
    setMergeMethod: (mergeMethod) => stored({ mergeMethod }),
    setBypassOwn: (bypassOwn) => stored({ bypassOwn }),
    setNudgeAfterHours: (nudgeAfterHours) => stored({ nudgeAfterHours }),
    setNudgeSnooze: (nudgeSnooze) => stored({ nudgeSnooze }),
    setFixTellAuthor: (fixTellAuthor) => stored({ fixTellAuthor }),
    setConfirmPosts: (confirmPosts) => stored({ confirmPosts }),
    setIntegrationEnabled: (id, state) =>
      stored({ integrations: integrationsConfig({ switches: { ...integrationsConfig().switches, [id]: state } }) }),
    setIntegrationPath: (id, path) =>
      stored({ integrations: integrationsConfig({ paths: { ...integrationsConfig().paths, [id]: path } }) }),
    setRunsIn: (runsIn) => stored({ integrations: integrationsConfig({ runsIn }) }),
    setOfferAfterMerge: (offerAfterMerge) => stored({ integrations: integrationsConfig({ offerAfterMerge }) }),
    setScriptSources: (magexTargets, repoFiles) =>
      stored({ integrations: integrationsConfig({ scriptSources: { magexTargets, repoFiles } }) }),
    setIntegrationsAnnounced: (announced) => stored({ integrations: integrationsConfig({ announced }) }),
    // A hide lasts a day from the tests' clock, as the backend stamps it from its own.
    hideToolUpdate: (id, version) =>
      stored({
        integrations: integrationsConfig({
          updateHidden: {
            ...integrationsConfig().updateHidden,
            [id]: { version, until: new Date(FIXED_NOW.getTime() + 86_400_000).toISOString() },
          },
        }),
      }),
    setScriptsLastPage: (lastPage) => stored({ integrations: integrationsConfig({ lastPage }) }),
    setScriptsLastRepo: (lastRepo) => stored({ integrations: integrationsConfig({ lastRepo }) }),
    setScriptsSectionOpen: (section, open) =>
      stored({ integrations: integrationsConfig({ sections: { [section]: open } }) }),
    setShowRuns: (showRuns) => stored({ integrations: integrationsConfig({ showRuns }) }),
    setReleaseSort: (releaseSort) => stored({ integrations: integrationsConfig({ releaseSort }) }),
    setDepsSort: (depsSort) => stored({ integrations: integrationsConfig({ depsSort }) }),
    setRefreshInterval: (kind, seconds) => stored({ refresh: { ...settings().refresh, [kind]: seconds } }),
    setWatchPushes: (watchPushes) => stored({ watchPushes }),
    setStatusProvider: (id, on) =>
      stored({
        serviceStatus: { watch: statusWatch().watch.map((w) => (w.provider === id ? { ...w, on } : w)) },
      }),
    setStatusPart: (id, on) =>
      stored({
        serviceStatus: {
          watch: statusWatch().watch.map((w) =>
            id.startsWith(`${w.provider}.`)
              ? { ...w, parts: on ? [...w.parts.filter((p) => p !== id), id] : w.parts.filter((p) => p !== id) }
              : w,
          ),
        },
      }),
    setGitHubNotificationSwitch: (name, on) => stored(threadRules({ [name]: on })),
    setGitHubNotificationTrigger: (trigger, on) => stored(threadRules({ triggersOff: on ? [] : [trigger] })),
    setGitHubNotificationAction: (action) => stored(threadRules({ action })),

    githubThreadsSnapshot: () => Promise.resolve(githubThreads()),
    githubThreadsList: () => Promise.resolve(githubThreadList()),
    checkGitHubThreadsNow: () => Promise.resolve(githubThreads()),
    // Undo takes a queued clear back, which leaves none queued.
    keepGitHubThreads: () => Promise.resolve(githubThreads()),
    markGitHubThreadsDone: () => Promise.resolve(githubThreads()),
    markGitHubThreadsRead: () => Promise.resolve(githubThreads()),
    // A bulk mark started runs, and one stopped, or dismissed, shows nothing running.
    startGitHubBulkDone: () => Promise.resolve(githubThreads({ bulkDone: bulkRunning({ done: 0 }) })),
    stopGitHubBulkDone: () => Promise.resolve(githubThreads()),
    dismissGitHubBulkDone: () => Promise.resolve(githubThreads()),

    listIntegrations: () => Promise.resolve(integrationTools()),
    checkIntegrationsAgain: () => Promise.resolve(integrationTools()),
    installIntegration: () => Promise.resolve(installResult()),
    updateIntegration: () => Promise.resolve(installResult({ message: 'Updated magex to 1.30.0' })),
    reinstallIntegration: () => Promise.resolve(installResult({ message: 'Reinstalled mage-x 1.29.5' })),
    trashToolCopy: () => Promise.resolve(integrationTools()),
    revealToolCopy: done,

    listScriptRuns: () => Promise.resolve([scriptRun()]),
    getScriptRun: (id) => Promise.resolve(scriptRun({ id })),
    scriptRunOutput: () => Promise.resolve(scriptRunChunk()),
    stopScriptRun: done,
    runScriptAgain: (id) => Promise.resolve(id + 1),
    openScriptRunInTerminal: done,
    showScriptRunInTerminal: done,
    showScriptRunLog: done,
    markScriptRunSeen: done,
    clearScriptRunHistory: done,
    quitAnyway: done,
    letThemFinish: done,
    keepRunning: done,

    listReleaseCandidates: () => Promise.resolve(releaseCandidates()),
    prepareRelease: () => Promise.resolve(releaseOffer()),
    startRelease: () => Promise.resolve(7),
    getReleaseResult: () => Promise.resolve(releaseResult()),
    offerReleaseAfterMerge: () => Promise.resolve(afterMerge({ offer: false, repo: '', dir: '', branch: '' })),
    offerReleaseOf: () => Promise.resolve(afterMerge({ offer: false, repo: '', dir: '', branch: '' })),
    openReleaseTerminal: done,

    listScriptRepos: () => Promise.resolve(scriptClones()),
    listRepoScripts: (dir) => Promise.resolve(repoScripts({ dir })),
    runScript: () => Promise.resolve({ started: true, id: 31 }),
    listScriptRepoNames: () => Promise.resolve(['acme-org/sdk', 'acme-org/web']),
    saveUserScript: (script) => Promise.resolve(userScript({ ...script, id: script.id === 0 ? 41 : script.id })),
    deleteUserScript: done,
    duplicateUserScript: (id) => Promise.resolve(userScript({ id: id + 40, name: 'Fix all copy' })),
    moveUserScript: done,
    getBranchStatus: (dir) => Promise.resolve(branchStatus({ dir })),
    pullBranch: () => Promise.resolve(51),
    pullCloneBranch: () => Promise.resolve(52),

    listHooks: () => Promise.resolve(hooksList()),
    installHook: () => Promise.resolve(11),
    updateHook: () => Promise.resolve(11),
    reinstallHook: () => Promise.resolve(11),
    replaceHook: () => Promise.resolve(11),
    uninstallHook: () => Promise.resolve(11),
    runChecks: () => Promise.resolve(21),
    installAllHooks: () => Promise.resolve(hookInstallAll()),
    getHookActionResult: () => Promise.resolve(hookActionResult()),
    getChecksResult: () => Promise.resolve(hookChecksResult()),
    openHooksTerminal: done,
    showHooksConfig: done,

    listManifests: () => Promise.resolve(manifestsPage()),
    openManifestsTerminal: done,
    revealManifest: done,
    markDepsChecked: () => Promise.resolve(manifestsPage()),
    clearDepsChecked: () => Promise.resolve(manifestsPage()),

    listWorktrees: () => Promise.resolve(worktreesSnapshot()),
    worktreeDetails: () => Promise.resolve(worktreeDetails()),
    openWorktreeTerminal: done,
    revealWorktree: done,
    removeWorktree: () => Promise.resolve(removeResult()),
    forceRemoveWorktree: () => Promise.resolve(removeResult()),
    removeAllCleanWorktrees: () => Promise.resolve([]),
    pruneWorktrees: done,
    unlockWorktree: done,
    stopDetached: done,
    cleanUpWorktree: () => Promise.resolve(removeResult()),
    cleanUpFinishedWorktrees: () => Promise.resolve([]),
    mergedBranches: () => Promise.resolve([]),
    deleteBranches: () => Promise.resolve([]),
    sweepWorktrees: () => Promise.resolve(sweepReport()),
    lastWorktreeSweep: () => Promise.resolve(sweepReport({ seq: 0 })),
    recentCleanups: () => Promise.resolve([]),
    clearCleanups: done,

    // A release build, up to date: no banner shows unless a test asks for one. Every
    // action answers with the status after it, as the update's service does.
    getUpdateStatus: () => Promise.resolve(updateStatus()),
    checkForUpdates: () => Promise.resolve(updateStatus()),
    downloadUpdate: () => Promise.resolve({ downloaded: true, status: updateReady() }),
    hideUpdateBanner: () => Promise.resolve(updateReady({ bannerHidden: true })),
    showUpdateBanner: () => Promise.resolve(updateReady()),
    ackUpdated: () => Promise.resolve(updateStatus()),
    showInstallLog: done,
    restartToUpdateNow: () => Promise.resolve({ restarted: true, status: updateReady({ state: 'installing' }) }),
    setUpdateMode: (updateMode) => stored({ updateMode }),
    setSecurityEnabled: (enabled) => stored({ security: { ...settings().security, enabled } }),
    setSecurityGenericSecrets: (genericSecrets) => stored({ security: { ...settings().security, genericSecrets } }),
    setSecuritySweepInterval: (sweepInterval) => stored({ security: { ...settings().security, sweepInterval } }),
    setAutopilotEnabled: (enabled) => stored(autopilotSettings({ enabled })),
    setAutopilotPaused: (paused) => stored(autopilotSettings({ paused })),
    setAutopilotDefaultMode: (defaultMode) => stored(autopilotSettings({ defaultMode })),
    setAutopilotAgentsAtOnce: (agentsAtOnce) => stored(autopilotSettings({ agentsAtOnce })),
    setAutopilotRunsPerDay: (runsPerDay) => stored(autopilotSettings({ runsPerDay })),
    setAutopilotActionsPerDay: (actionsPerDay) => stored(autopilotSettings({ actionsPerDay })),
    setAutopilotActionsPerHour: (actionsPerHour) => stored(autopilotSettings({ actionsPerHour })),
    setAutopilotDailyCap: (dailyCap) => stored(autopilotSettings({ dailyCap })),
    setAutopilotKeepAwake: (keepAwake) => stored(autopilotSettings({ keepAwake })),
    setAutopilotHoldOnOutage: (holdOnOutage) => stored(autopilotSettings({ holdOnOutage })),
    setAutopilotCatchUpHours: (catchUpHours) => stored(autopilotSettings({ catchUpHours })),
    setAutopilotHistoryDays: (historyDays) =>
      stored(autopilotSettings({ historyDays, logDays: Math.min(historyDays, settings().autopilot.logDays) })),
    setAutopilotLogDays: (logDays) => stored(autopilotSettings({ logDays })),
    setAutopilotMergePastRules: (mergePastRules) => stored(autopilotSettings({ mergePastRules })),
    // A move goes ahead: the app would quit, and the copy open from Applications.
    moveToApplications: () => Promise.resolve(moveResult()),
    openInApplications: () => Promise.resolve(moveResult({ outcome: 'opening' })),
    showAppInFinder: done,

    listNotifications: () => Promise.resolve({ items: [], unread: 0 }),
    markAllNotificationsRead: done,
    markNotificationsRead: done,
    markNotificationsUnread: done,
    clearNotifications: done,
    notificationBannerStatus: () => Promise.resolve('on'),
    sendTestNotification: done,

    openExternal: () => undefined,
    copyText: done,
    on: subscribe,
    // No inspector, as in a release: a test of its part of Settings gives one.
    inspector: () => null,
  }
}

// createPlatform returns a fresh fake platform, with emit to send its window events and
// listening to count who listens for one.
function createPlatform() {
  const listeners = new Map<WindowEvent, Set<Listener>>()

  const subscribe: Loose<Platform['on']> = (event, listener) => {
    const set = listeners.get(event) ?? new Set<Listener>()
    // The set holds every event's listeners; emit hands each the data of its own event.
    const held = listener as Listener

    set.add(held)
    listeners.set(event, set)

    return () => {
      set.delete(held)
    }
  }

  // Each function is a mock whose default, which mockReset returns it to, is its answer;
  // a value stays as it is. Object.fromEntries keys them by string, so the cast goes
  // through unknown: comparing its union of every answer's type with FakePlatform is past
  // what TypeScript compares.
  const platform = Object.fromEntries(
    Object.entries(answers(subscribe, () => platform)).map(([name, answer]) => [
      name,
      typeof answer === 'function' ? vi.fn(answer as (...args: unknown[]) => unknown) : answer,
    ]),
  ) as unknown as FakePlatform

  // emit sends an event as the shell would: every listener subscribed for it now gets its
  // data, which an event that carries nothing may leave out. It fails the test when
  // nothing listens for event, so a test cannot send an event into the void.
  function emit<E extends WindowEvent>(event: E, ...data: EventArgs<E>): void {
    const subscribed = [...(listeners.get(event) ?? [])]

    if (subscribed.length === 0) {
      throw new Error(`nothing listens for ${event}`)
    }

    for (const listener of subscribed) {
      listener(data[0] ?? {})
    }
  }

  // send emits an event inside act, so every render and effect its listeners cause has
  // run when it returns. Use emit itself inside an act that does more than send it.
  function send<E extends WindowEvent>(event: E, ...data: EventArgs<E>): void {
    act(() => {
      emit(event, ...data)
    })
  }

  // listening counts the listeners subscribed for event now.
  function listening(event: WindowEvent): number {
    return listeners.get(event)?.size ?? 0
  }

  return { platform, emit, send, listening }
}

// The test file's fake, the one its vi.mock line installs.
export const { platform, emit, send, listening } = createPlatform()

type PanePlatform = typeof realPane

// FakePanePlatform is platform/pane with every function a mock of its Loose form, as
// FakePlatform is the platform's.
export type FakePanePlatform = { [K in keyof PanePlatform]: Mock<Loose<PanePlatform[K]>> }

// turnedOff answers a turn-off as Pane would: the status paneStatus answers now (read without
// counting a call) with change made, which paneStatus answers from then on, so a test's later
// reads and turn-offs agree with the ones before.
async function turnedOff(fake: FakePanePlatform, change: Partial<real.PaneStatus>): Promise<real.PaneStatus> {
  const now = (await fake.paneStatus.getMockImplementation()?.()) ?? paneStatus()
  const next = { ...now, ...change }

  fake.paneStatus.mockResolvedValue(next)

  return next
}

// createPanePlatform returns a fresh fake of platform/pane: an installed Pane, quit, with
// Pane's defaults, whose turn-offs succeed.
function createPanePlatform(): FakePanePlatform {
  const fake: FakePanePlatform = {
    paneStatus: vi.fn(() => Promise.resolve(paneStatus())),
    turnOffPaneAnalytics: vi.fn(() => turnedOff(fake, { analytics: false })),
    turnOffPaneAttribution: vi.fn(() => turnedOff(fake, { attribution: false, footer: false })),
  }

  return fake
}

// The test file's fake of platform/pane, which src/test/setup.ts installs for every test file.
export const panePlatform = createPanePlatform()

type EndedTogetherPlatform = typeof realEndedTogether

// FakeEndedTogetherPlatform is platform/endedTogether with every function a mock of its Loose
// form, as FakePlatform is the platform's.
export type FakeEndedTogetherPlatform = {
  [K in keyof EndedTogetherPlatform]: Mock<Loose<EndedTogetherPlatform[K]>>
}

// createEndedTogetherPlatform returns a fresh fake of platform/endedTogether: no sessions
// ended together, a dismissal that goes through, and a resume of each session asked for.
function createEndedTogetherPlatform(): FakeEndedTogetherPlatform {
  return {
    endedTogether: vi.fn(() => Promise.resolve([])),
    dismissEndedTogether: vi.fn(() => Promise.resolve()),
    resumeMany: vi.fn((ids: string[]) =>
      Promise.resolve(
        ids.map((id, i) => ({
          sessionId: id,
          state: 'resumed' as const,
          message: '',
          newSessionId: `00000000-0000-4000-8000-${String(i + 1).padStart(12, '0')}`,
        })),
      ),
    ),
  }
}

// The test file's fake of platform/endedTogether, which src/test/setup.ts installs for every
// test file.
export const endedTogetherPlatform = createEndedTogetherPlatform()

// mocks lists the fake's functions by name, for a test that reads every call made, leaving
// out the values the platform hands out as they are.
export function mocks(): [string, Mock][] {
  return Object.entries(platform).flatMap(([name, value]: [string, unknown]) =>
    vi.isMockFunction(value) ? [[name, value] as [string, Mock]] : [],
  )
}

export interface RenderAppOptions {
  // now is the time the window's clock stands at, or a function it reads the time from;
  // FIXED_NOW by default.
  now?: Date | (() => Date)
  // wrapper wraps the app inside the clock, such as a Profiler.
  wrapper?: ComponentType<{ children: ReactNode }>
}

// renderApp renders the whole window, App, over the fake platform and a clock of its own.
// App is imported on the first render rather than with this module: the platform mock's
// factory imports this module, and App imports the platform.
export async function renderApp({ now = FIXED_NOW, wrapper: Inner }: RenderAppOptions = {}) {
  const { App } = await import('../App')
  const Clock = withClock(clockAt(now))

  function AppWrapper({ children }: { children: ReactNode }) {
    return <Clock>{Inner === undefined ? children : <Inner>{children}</Inner>}</Clock>
  }

  return render(<App />, { wrapper: AppWrapper })
}

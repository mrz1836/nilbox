// The agent sessions a Security card and its rows show (Labs), as the inbox's cards show
// theirs: Go names each one about a row's alerts by its ID (SessionContext), and the window
// finds it in its own list of the sessions (useSessions), the list the inbox's cards follow,
// so the tag and its panel are the inbox's own, with the session's real state. A session
// the list doesn't hold, as a sample alert's isn't, is made from what Go said of it.

import type {
  AgentSession,
  SecurityCard,
  SecurityContext,
  SecurityRepoCard,
  SecurityRow,
  SecuritySession,
  SessionState,
} from '../platform'
import { same } from './share'

// sessionsById are the window's sessions by their IDs.
export type SessionsById = ReadonlyMap<string, AgentSession>

// noSessionsById is the empty map, shared so it stays the same object.
export const noSessionsById: SessionsById = new Map()

// sessionsById maps each of the window's sessions by its ID.
export function sessionsById(sessions: readonly AgentSession[]): SessionsById {
  return sessions.length === 0 ? noSessionsById : new Map(sessions.map((s) => [s.id, s]))
}

// contextState is the state a session Go described stands in, as the sessions name them:
// ended once its agent quit, needing approval while it waits for the user (Go doesn't tell
// an approval from an answer), working while its agent is at work, and idle once its turn
// is done.
function contextState(ctx: SecuritySession): SessionState {
  if (ctx.ended) {
    return 'ended'
  }

  if (ctx.needsYou) {
    return 'needs_approval'
  }

  return ctx.active ? 'working' : 'idle'
}

// contextSession is a session made from what Go said of it, for one the window's list
// doesn't hold: its agent, its state since then, the prompt it started with and when, and
// the fix's task worktree it runs in, a new one, as a fix's launch makes. It can't be
// resumed from here, and it says nothing the window doesn't know.
export function contextSession(ctx: SecuritySession): AgentSession {
  return {
    id: ctx.id,
    agentSessionId: '',
    resumedFrom: '',
    agent: ctx.agent,
    profile: '',
    prompt: ctx.prompt,
    terminal: '',
    itemId: 0,
    repo: '',
    kind: '',
    number: 0,
    title: '',
    url: '',
    dir: ctx.dir,
    worktree: ctx.dir,
    worktreeAction: ctx.dir === '' ? '' : 'create',
    permission: '',
    notice: '',
    state: contextState(ctx),
    detail: '',
    stateAt: ctx.since,
    lastMessage: '',
    launchedAt: ctx.launchedAt === '' ? ctx.since : ctx.launchedAt,
    endedAt: ctx.ended ? ctx.since : '',
    canFocus: ctx.canFocus && !ctx.ended,
    canResume: false,
    carriedBy: '',
    runId: 0,
    githubEvent: '',
    githubEventCommit: '',
    githubEventAt: '',
  }
}

// contextsOf are the session contexts of a row: its fixes' sessions, then the one its
// contexts name (an agent on its related pull request), each once.
function contextsOf(row: SecurityRow): SecuritySession[] {
  return [...row.sessions, ...[row.context, ...row.lines].flatMap((c: SecurityContext) => c.session ?? [])]
}

// startedAt is when a session started, in milliseconds, 0 when it doesn't say.
function startedAt(s: AgentSession): number {
  return Date.parse(s.launchedAt || s.stateAt) || 0
}

// newestFirst orders sessions by when they started, the newest first, as the sessions list
// them.
function newestFirst(a: AgentSession, b: AgentSession): number {
  return startedAt(b) - startedAt(a)
}

// sessionsFor are the sessions contexts name, each once, newest first: the window's own
// record of each, found by its ID, else one made from what Go said of it.
export function sessionsFor(contexts: readonly SecuritySession[], known: SessionsById): AgentSession[] {
  const seen = new Set<string>()
  const out: AgentSession[] = []

  for (const ctx of contexts) {
    if (seen.has(ctx.id)) {
      continue
    }

    seen.add(ctx.id)
    out.push(known.get(ctx.id) ?? contextSession(ctx))
  }

  return out.sort(newestFirst)
}

// rowSessions are a row's sessions, newest first: its fixes', and an agent's on its related
// pull request.
export function rowSessions(row: SecurityRow, known: SessionsById): AgentSession[] {
  return sessionsFor(contextsOf(row), known)
}

// cardSessions are a card's sessions, newest first: every row's.
export function cardSessions(card: SecurityCard, known: SessionsById): AgentSession[] {
  return sessionsFor([...card.sessions, ...card.rows.flatMap(contextsOf)], known)
}

// keptSessions holds, by card, the sessions cardSessionsById or repoSessionsById last gave
// it, which it gives again while they hold the same data.
const keptSessions = new WeakMap<object, SessionsById>()

// cardSessionsById are the sessions of known that a card or its rows name, by ID: what the
// card and its rows find theirs in (cardSessions, rowSessions), as they would in known. The
// same map comes back while those sessions hold the same data, however often the window's
// list is read again, so a card whose sessions didn't change keeps its props and renders
// nothing again; noSessionsById for a card that names none known.
export function cardSessionsById(card: SecurityCard, known: SessionsById): SessionsById {
  return namedSessions(card, [...card.sessions, ...card.rows.flatMap(contextsOf)], known)
}

// repoSessionsById are the sessions of known that a repository's card names (its fixes'
// sessions, the batch it follows among them), by ID, kept as cardSessionsById keeps a card's.
export function repoSessionsById(card: SecurityRepoCard, known: SessionsById): SessionsById {
  return namedSessions(card, card.sessions, known)
}

// namedSessions are the sessions of known that contexts, card's, name, by ID: the map
// card was last given while they hold the same data, else a new one, kept for it.
function namedSessions(card: object, contexts: readonly SecuritySession[], known: SessionsById): SessionsById {
  const named = new Map<string, AgentSession>()

  for (const ctx of contexts) {
    const session = known.get(ctx.id)

    if (session !== undefined) {
      named.set(ctx.id, session)
    }
  }

  if (named.size === 0) {
    return noSessionsById
  }

  const was = keptSessions.get(card)

  if (was !== undefined && sameSessions(was, named)) {
    return was
  }

  keptSessions.set(card, named)

  return named
}

// sameSessions reports whether two maps of sessions hold the same IDs, each with the same
// data.
function sameSessions(a: SessionsById, b: SessionsById): boolean {
  return a.size === b.size && [...a].every(([id, s]) => same(s, b.get(id)))
}

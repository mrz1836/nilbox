import { describe, expect, it } from 'vitest'

import { agentSession, securityCard, securityRow, securitySession } from '../test/fixtures'
import {
  cardSessions,
  contextSession,
  noSessionsById,
  rowSessions,
  sessionsById,
  sessionsFor,
} from './securitySessions'

describe('the Security tab’s sessions', () => {
  it('finds each session in the window’s own list by its ID, as the inbox’s cards do', () => {
    const real = agentSession({ id: 's1', state: 'idle' })
    const found = sessionsFor([securitySession({ id: 's1' })], sessionsById([real]))

    expect(found).toEqual([real])
    expect(sessionsById([])).toBe(noSessionsById)
  })

  it('makes one the list doesn’t hold from what Go said of it, in the state the inbox names', () => {
    const working = contextSession(securitySession({ dir: '/work/sec-net', since: '2026-06-15T11:56:00Z' }))

    expect(working).toMatchObject({
      id: 's1',
      agent: 'claude',
      state: 'working',
      stateAt: '2026-06-15T11:56:00Z',
      launchedAt: '2026-06-15T11:45:00Z',
      prompt: 'Fix security alert',
      dir: '/work/sec-net',
      worktree: '/work/sec-net',
      worktreeAction: 'create',
      canFocus: true,
      canResume: false,
      endedAt: '',
    })
    expect(contextSession(securitySession({ needsYou: true })).state).toBe('needs_approval')
    expect(contextSession(securitySession({ active: false })).state).toBe('idle')
    expect(contextSession(securitySession({ active: false, ended: true }))).toMatchObject({
      state: 'ended',
      endedAt: '2026-06-15T11:56:00Z',
      canFocus: false,
    })
    expect(contextSession(securitySession({ launchedAt: '' })).launchedAt).toBe('2026-06-15T11:56:00Z')
    expect(contextSession(securitySession()).worktreeAction).toBe('')
  })

  it('lists a row’s and a card’s sessions once each, newest first', () => {
    const older = securitySession({ id: 'old', launchedAt: '2026-06-15T09:00:00Z' })
    const newer = securitySession({ id: 'new', launchedAt: '2026-06-15T11:00:00Z' })
    const onPull = securitySession({ id: 'pr', launchedAt: '2026-06-15T10:00:00Z' })
    const row = securityRow({
      name: 'api',
      sessions: [older, newer],
      state: 'session',
      context: {
        state: 'session',
        pull: null,
        session: onPull,
        routine: null,
        dependabotError: null,
        snoozedUntil: '',
      },
    })
    const other = securityRow({ name: 'web', sessions: [older] })

    expect(rowSessions(row, noSessionsById).map((s) => s.id)).toEqual(['new', 'pr', 'old'])
    expect(
      cardSessions(securityCard({ rows: [row, other], sessions: [older, newer] }), noSessionsById).map((s) => s.id),
    ).toEqual(['new', 'pr', 'old'])
  })
})

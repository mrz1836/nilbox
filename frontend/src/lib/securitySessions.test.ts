import { describe, expect, it } from 'vitest'

import { agentSession, securityCard, securityRepoCard, securityRow, securitySession } from '../test/fixtures'
import {
  cardSessions,
  cardSessionsById,
  contextSession,
  noSessionsById,
  repoSessionsById,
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

  it('hands a card the sessions it names, the same map while they hold the same data', () => {
    const fix = securitySession({ id: 'fix' })
    const onPull = securitySession({ id: 'pull' })
    const card = securityCard({
      sessions: [fix],
      rows: [securityRow({ name: 'api', context: { ...securityRow().context, session: onPull } })],
    })
    const known = (state: 'idle' | 'working') =>
      sessionsById([
        agentSession({ id: 'fix', state }),
        agentSession({ id: 'pull', state: 'idle' }),
        agentSession({ id: 'elsewhere' }),
      ])

    const first = cardSessionsById(card, known('idle'))
    expect([...first.keys()]).toEqual(['fix', 'pull'])
    expect(cardSessionsById(card, known('idle')), 'the list read again, its sessions the same').toBe(first)

    const changed = cardSessionsById(card, known('working'))
    expect(changed).not.toBe(first)
    expect(changed.get('fix')?.state).toBe('working')

    expect(cardSessionsById(securityCard(), known('idle')), 'a card that names none').toBe(noSessionsById)
    expect(cardSessionsById(card, noSessionsById), 'nor any the window knows').toBe(noSessionsById)
  })

  it('hands a repository’s card the sessions of its fixes, the same map while they hold the same data', () => {
    const card = securityRepoCard({ sessions: [securitySession({ id: 'batch-1' })] })
    const known = (state: 'idle' | 'working') =>
      sessionsById([agentSession({ id: 'batch-1', state }), agentSession({ id: 'elsewhere' })])

    const first = repoSessionsById(card, known('working'))
    expect([...first.keys()]).toEqual(['batch-1'])
    expect(repoSessionsById(card, known('working')), 'the list read again, its sessions the same').toBe(first)
    expect(repoSessionsById(card, known('idle')).get('batch-1')?.state).toBe('idle')
    expect(repoSessionsById(securityRepoCard(), known('working')), 'a card that names none').toBe(noSessionsById)
  })
})

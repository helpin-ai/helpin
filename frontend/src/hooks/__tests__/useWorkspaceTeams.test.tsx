// @vitest-environment jsdom
import { act, useEffect } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '@/lib/queryKeys'
import { useInvalidateSettings, useWorkspaceSettings } from '../queries/useSettings'
import { useAccessibleTeams } from '../useAccessibleTeams'
import { useWorkspaceTeams } from '../useWorkspaceTeams'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api: { get } }))
vi.mock('@/stores/authStore', () => ({ useAuthStore: () => false }))
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

function settings(name = 'engineering') {
  return {
    data: {
      teams: [{ id: 'one', name }, { id: 'two', name: 'design' }],
      people: [{ id: 'alice' }, { id: 'bob' }],
      memberships: [{ team_id: 'one', person_id: 'bob' }],
      user_memberships: [{ team_id: 'one', user_id: 'user-b' }],
    },
    error: null,
  }
}

let client: QueryClient
let root: Root
let teams: ReturnType<typeof useWorkspaceTeams>
let accessible: ReturnType<typeof useAccessibleTeams>
let refresh: ReturnType<typeof useInvalidateSettings>

function Consumers({ id }: { id?: string }) {
  useWorkspaceSettings(id ?? '')
  const allTeams = useWorkspaceTeams(id)
  const visibleTeams = useAccessibleTeams(id ?? '')
  const invalidate = useInvalidateSettings(id ?? '')
  useEffect(() => {
    teams = allTeams
    accessible = visibleTeams
    refresh = invalidate
  })
  return null
}

async function flushUpdates() {
  await act(async () => { await vi.advanceTimersByTimeAsync(1) })
}

async function render(id?: string) {
  await act(async () => {
    root.render(<QueryClientProvider client={client}><Consumers id={id} /></QueryClientProvider>)
  })
  await flushUpdates()
}

describe('useWorkspaceTeams', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    get.mockReset().mockResolvedValue(settings())
    root = createRoot(document.createElement('div'))
    client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
    for (const id of ['a', 'b']) {
      client.setQueryData(queryKeys.workspaces.access(id), {
        membership: { role: 'member' },
        team_memberships: [{ team_id: 'one' }],
      })
    }
  })

  afterEach(() => {
    act(() => root.unmount())
    client.clear()
    vi.useRealTimers()
  })

  it('shares an in-flight settings request without changing raw team names or access filtering', async () => {
    const request = Promise.withResolvers<ReturnType<typeof settings>>()
    get.mockReturnValue(request.promise)
    await render('a')
    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith('/settings?workspace_id=a')
    expect(teams.loading).toBe(true)
    request.resolve(settings())
    await flushUpdates()

    expect(teams.loading).toBe(false)
    expect(teams.findTeamName('one')).toBe('Engineering')
    expect(teams.findTeamName(null)).toBeUndefined()
    expect(teams.getTeamMembers('one')).toEqual([{ id: 'bob' }])
    expect(teams.userMemberships).toEqual([{ team_id: 'one', user_id: 'user-b' }])
    expect(accessible.teams.map(team => team.id)).toEqual(['one'])
    expect(client.getQueryData(queryKeys.workspaces.settings('a'))).toMatchObject(settings().data)

    client.setQueryData(queryKeys.workspaces.access('a'), { membership: { role: 'owner' } })
    await flushUpdates()
    expect(accessible.teams.map(team => team.id)).toEqual(['one', 'two'])
    expect(get).toHaveBeenCalledTimes(1)
  })

  it('uses a warm empty result and refreshes all consumers once after an edit', async () => {
    client.setQueryData(queryKeys.workspaces.settings('a'), {
      teams: [], people: [], memberships: [], user_memberships: [],
    })
    await render('a')
    expect(get).not.toHaveBeenCalled()
    expect(teams.teams).toEqual([])
    expect(teams.loading).toBe(false)

    await act(async () => { await refresh() })
    await flushUpdates()
    expect(get).toHaveBeenCalledTimes(1)
    expect(teams.findTeamName('one')).toBe('Engineering')
    expect(accessible.teams[0].name).toBe('Engineering')
  })

  it('clears disabled consumers and isolates late responses when switching workspaces', async () => {
    const first = Promise.withResolvers<ReturnType<typeof settings>>()
    get.mockReturnValueOnce(first.promise).mockResolvedValue(settings('sales'))
    await render('a')
    await render('b')
    first.resolve(settings())
    await flushUpdates()
    expect(teams.findTeamName('one')).toBe('Sales')
    await render(undefined)
    expect(teams.loading).toBe(false)
    expect(teams.teams).toEqual([])
    expect(teams.people).toEqual([])
    expect(teams.memberships).toEqual([])
    expect(teams.userMemberships).toEqual([])
    await render('a')
    expect(teams.findTeamName('one')).toBe('Engineering')
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('recovers after a failed request and keeps the last good data on a failed refresh', async () => {
    get.mockRejectedValueOnce(new Error('offline'))
    await render('a')
    expect(teams.loading).toBe(false)
    expect(teams.teams).toEqual([])
    await act(async () => { await refresh() })
    await flushUpdates()
    expect(teams.findTeamName('one')).toBe('Engineering')
    get.mockRejectedValueOnce(new Error('offline'))
    await act(async () => { await refresh() })
    await flushUpdates()
    expect(teams.findTeamName('one')).toBe('Engineering')
    expect(get).toHaveBeenCalledTimes(3)
  })
})

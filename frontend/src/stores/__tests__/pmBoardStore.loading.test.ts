import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/services/pmTaskService', () => ({
  pmTaskService: {
    listBoard: vi.fn(),
    listBoardColumn: vi.fn(),
    listBoardGrid: vi.fn(),
    listBoardMemberColumn: vi.fn(),
    create: vi.fn(),
    move: vi.fn(),
    reorder: vi.fn(),
    update: vi.fn(),
  },
}))

vi.mock('@/lib/services/pmWorkflowService', () => ({
  pmWorkflowService: {
    resolveTeamWorkflow: vi.fn(),
  },
}))

vi.mock('@/lib/services/pmViewService', () => ({
  pmViewService: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
  },
}))

import type { ApiResponse } from '@/lib/api'
import { getDefaultViews } from '@/lib/pmDefaultViews'
import type { ColumnTasksResponse, TaskStateColumn, WorkflowWithStates } from '@/lib/pmTypes'
import { pmTaskService } from '@/lib/services/pmTaskService'
import { pmWorkflowService } from '@/lib/services/pmWorkflowService'
import { resolveBoardTeamId, usePMBoardStore } from '../pmBoardStore'

const mockedTaskService = vi.mocked(pmTaskService)
const mockedWorkflowService = vi.mocked(pmWorkflowService)

const workflow = (id: string, teamId?: string): WorkflowWithStates => ({
  workflow: {
    id,
    workspace_id: 'ws-1',
    name: id,
    team_id: teamId,
    auto_assign_owner: false,
    created_at: '2026-09-03T00:00:00Z',
    updated_at: '2026-09-03T00:00:00Z',
  },
  states: [],
})

const ok = <T,>(data: T) => ({ data, error: null, status: 200 })

function pendingResponse<T>() {
  let resolve!: (value: ApiResponse<T>) => void
  const promise = new Promise<ApiResponse<T>>(done => { resolve = done })
  return { promise, resolve }
}

describe('team-scoped task boards', () => {
  const teamA = workflow('wf-a', 'team-a')
  const teamB = workflow('wf-b', 'team-b')
  const workflows = [workflow('default'), teamA, teamB]
  const column: TaskStateColumn = {
    state: {
      id: 'todo', name: 'To Do', workflow_id: 'wf-a', position: 0, is_default: true,
      state_type: 'unstarted', created_at: '', updated_at: '',
    },
    tasks: [], has_more: true, task_count: 1, point_total: 0,
  }

  beforeEach(() => {
    vi.clearAllMocks()
    mockedTaskService.listBoard.mockResolvedValue(ok([]))
    usePMBoardStore.setState(usePMBoardStore.getInitialState())
  })

  it('uses an accessible URL team, then the saved workflow team, then the first accessible team', () => {
    const teams = ['team-a', 'team-b']
    expect(resolveBoardTeamId(teams, workflows, 'team-a', 'wf-b')).toBe('team-a')
    expect(resolveBoardTeamId(teams, workflows, undefined, 'wf-b')).toBe('team-b')
    expect(resolveBoardTeamId(['team-b'], workflows, 'team-a', 'wf-a')).toBe('team-b')
    expect(resolveBoardTeamId(teams, workflows, undefined, 'default')).toBe('team-a')
    expect(resolveBoardTeamId([], workflows, 'team-a', 'wf-a')).toBeUndefined()
  })

  it('loads one listed workflow with its team filter and keeps saved views scoped', async () => {
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-a', workflows)
    expect(mockedWorkflowService.resolveTeamWorkflow).not.toHaveBeenCalled()
    expect(mockedTaskService.listBoard).toHaveBeenCalledWith('ws-1', 'wf-a', { team_id: 'team-a' }, 25)
    usePMBoardStore.getState().applyView({
      ...getDefaultViews('member-1')[0]!,
      id: 'old-view', filters: { team_id: 'team-b', workflow_id: 'wf-b', priority: 'high' },
    })
    expect(mockedTaskService.listBoard).toHaveBeenLastCalledWith('ws-1', 'wf-a', { team_id: 'team-a', priority: 'high' }, 25)
    expect(usePMBoardStore.getState().filters).toEqual({ priority: 'high' })
  })

  it('resolves a missing workflow only for the selected team', async () => {
    mockedWorkflowService.resolveTeamWorkflow.mockResolvedValue(ok(teamB))
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-b', [teamA])
    expect(mockedWorkflowService.resolveTeamWorkflow).toHaveBeenCalledWith('ws-1', 'team-b')
    expect(mockedTaskService.listBoard).toHaveBeenCalledWith('ws-1', 'wf-b', { team_id: 'team-b' }, 25)
    expect(usePMBoardStore.getState().workflow).toEqual(teamB)
  })

  it('does not load a fallback workflow belonging to another team', async () => {
    mockedWorkflowService.resolveTeamWorkflow.mockResolvedValue(ok(teamA))
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-b', [])
    expect(mockedTaskService.listBoard).not.toHaveBeenCalled()
    expect(usePMBoardStore.getState().workflow).toBeNull()
    expect(usePMBoardStore.getState().loading).toBe(false)
  })

  it('clears the previous cards immediately and discards late board results', async () => {
    const pending = pendingResponse<TaskStateColumn[]>()
    mockedTaskService.listBoard.mockReturnValueOnce(pending.promise)
    const previous = usePMBoardStore.getState().loadBoard('ws-1', 'team-a', workflows)
    usePMBoardStore.setState({ columns: [column] })
    const next = usePMBoardStore.getState().loadBoard('ws-1', 'team-b', workflows)
    expect(usePMBoardStore.getState().columns).toEqual([])
    await next
    pending.resolve(ok([column]))
    await previous
    expect(usePMBoardStore.getState().workflow).toEqual(teamB)
    expect(usePMBoardStore.getState().columns).toEqual([])
  })

  it('ignores a late page of tasks even when column IDs coincide', async () => {
    const pending = pendingResponse<ColumnTasksResponse>()
    mockedTaskService.listBoard.mockResolvedValue(ok([column]))
    mockedTaskService.listBoardColumn.mockReturnValueOnce(pending.promise)
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-a', workflows)
    const previous = usePMBoardStore.getState().loadMoreColumn('todo')
    expect(mockedTaskService.listBoardColumn).toHaveBeenCalledWith('ws-1', 'todo', 0, 50, { team_id: 'team-a' })
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-b', workflows)
    pending.resolve(ok({ tasks: [], total: 0 }))
    await previous
    expect(usePMBoardStore.getState().columns[0]?.has_more).toBe(true)
    expect(usePMBoardStore.getState().columnLoading).toEqual({})
  })

  it('does not request the old board when workflow resolution finishes after a switch', async () => {
    const pending = pendingResponse<WorkflowWithStates>()
    mockedWorkflowService.resolveTeamWorkflow.mockReturnValueOnce(pending.promise)
    const previous = usePMBoardStore.getState().loadBoard('ws-1', 'team-a', [])
    await usePMBoardStore.getState().loadBoard('ws-1', 'team-b', workflows)
    pending.resolve(ok(teamA))
    await previous
    expect(mockedTaskService.listBoard).toHaveBeenCalledTimes(1)
    expect(usePMBoardStore.getState().workflow).toEqual(teamB)
  })
})

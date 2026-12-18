// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { CoveragePipelineHealthV2, SupportCoverageGapListItem } from '@/lib/supportCoverageTypes'

let health: CoveragePipelineHealthV2
let workspaceId = 'ws-1'
const listGaps = vi.fn()
const rebuildClusters = vi.fn()
const getLatestClusterRebuild = vi.fn()
const toasts = vi.hoisted(() => ({ info: vi.fn(), error: vi.fn(), warning: vi.fn(), success: vi.fn(), dismiss: vi.fn() }))

vi.mock('sonner', () => ({ toast: toasts }))

vi.mock('@/stores/workspaceStore', () => ({
  useWorkspaceStore: (select: (state: unknown) => unknown) => select({ currentWorkspace: { id: workspaceId, slug: 'acme' } }),
}))
vi.mock('@/hooks/queries/useDocs', () => ({
  useDocsSpaces: () => ({ data: [] }),
  useDocsCollections: () => ({ data: [] }),
}))
vi.mock('@/hooks/queries/useSession', () => ({
  useWorkspaceAccess: () => ({ data: {} }),
  usePermissions: () => ({ has: () => true }),
}))
vi.mock('@edition', () => ({ UpgradeRequiredDialog: () => null }))
vi.mock('@edition/errors', () => ({ getUpgradeRequiredReason: () => null }))
vi.mock('@/lib/services/supportCoverageService', () => ({
  supportCoverageService: {
    getSummary: async () => ({ data: { total_open_gaps: 1, new_gaps_this_week: 1, gaps_fixed_this_week: 0, total_evidence_count: 2 }, error: null }),
    listGaps: (...args: unknown[]) => listGaps(...args),
    rebuildClusters: (...args: unknown[]) => rebuildClusters(...args),
    getLatestClusterRebuild: () => getLatestClusterRebuild(),
    getPipelineHealthV2: async () => ({ data: health, error: null }),
  },
}))

import { SupportCoveragePage } from '../SupportCoveragePage'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const gap = {
  id: 'gap-1', workspace_id: 'ws-1', title: 'Reconnect Instagram after a token expires',
  gap_kind: 'content', gap_category: 'knowledge', status: 'open', confidence: 0.8,
  evidence_count: 2, first_seen_at: '2026-10-20T10:00:00Z', last_seen_at: '2026-10-21T10:00:00Z',
} as unknown as SupportCoverageGapListItem

let container: HTMLDivElement | null = null
let root: Root | null = null

beforeEach(() => {
  workspaceId = 'ws-1'
  getLatestClusterRebuild.mockResolvedValue({ data: null, error: null })
  health = {
    healthy: true, failures: [], latest_batch: null,
    rollout: { requested_mode: 'v2_write', capture_enabled: true, assignment_enabled: true, read_v2_enabled: true, write_v2_enabled: true },
  }
  listGaps.mockImplementation(async (_ws: string, filters: Record<string, string>) => ({
    data: filters.has_merge_suggestions ? { items: [], total: 0 } : { items: [gap], total: 1 },
    error: null,
  }))
})

afterEach(() => {
  act(() => root?.unmount())
  container?.remove()
  container = null
  root = null
  listGaps.mockReset()
  rebuildClusters.mockReset()
  getLatestClusterRebuild.mockReset()
  Object.values(toasts).forEach((mock) => mock.mockReset())
})

async function renderPage() {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  await act(async () => {
    root?.render(<TooltipProvider><SupportCoveragePage /></TooltipProvider>)
  })
  return container
}

describe('SupportCoveragePage', () => {
  it('distinguishes a running worker from a failed or finished check', async () => {
    const page = await renderPage()
    const button = [...page.querySelectorAll('button')].find((item) => item.textContent === 'Check for duplicate gaps')
    rebuildClusters.mockResolvedValueOnce({ data: null, error: 'busy', status: 409 })
    await act(async () => button?.click())
    expect(toasts.info).toHaveBeenCalledWith('A duplicate check is already running.')
    expect(toasts.error).not.toHaveBeenCalled()
    expect(toasts.success).not.toHaveBeenCalled()
    expect(rebuildClusters).toHaveBeenCalledTimes(1)
  })

  it('warns about a partial duplicate check and keeps the skipped count visible after refresh', async () => {
    const page = await renderPage()
    // Both endpoints of one pending pair are returned by the gap filter.
    listGaps.mockImplementation(async (_ws: string, filters: Record<string, string>) => ({
      data: { items: [gap], total: filters.has_merge_suggestions ? 2 : 1 }, error: null,
    }))
    const button = [...page.querySelectorAll('button')].find((item) => item.textContent === 'Check for duplicate gaps')
    rebuildClusters.mockResolvedValue({
      data: { run_id: 'check', status: 'completed', gaps_scanned: 3, auto_merged: 0, suggestions_created: 1, missing_embeddings: 1, embedding_status: 'partial' },
      error: null,
    })
    getLatestClusterRebuild.mockResolvedValue({
      data: { id: 'check', workspace_id: workspaceId, completed_at: '2026-10-22T10:00:00Z', status: 'completed', gaps_scanned: 3, auto_merged: 0, suggestions_created: 1, metadata: { embedding_status: 'partial', missing_embeddings: 1 } },
      error: null,
    })
    await act(async () => button?.click())
    expect(rebuildClusters).toHaveBeenCalledWith('ws-1')
    expect(toasts.warning).toHaveBeenCalledWith(expect.stringContaining('1 gap could not be compared'), expect.anything())
    expect(toasts.success).not.toHaveBeenCalled()
    expect(page.textContent).toContain('1 gap skipped')
    expect(page.textContent).toContain('1 pair awaiting review')
    expect(page.textContent).toContain('Show 2 gaps with suggestions')
  })

  it('ignores a delayed duplicate check from a previous workspace', async () => {
    const page = await renderPage()
    const deferred = Promise.withResolvers<unknown>()
    rebuildClusters.mockReturnValueOnce(deferred.promise)
    const button = () => [...page.querySelectorAll('button')].find((item) => item.textContent === 'Check for duplicate gaps')
    await act(async () => button()?.click())
    expect(rebuildClusters).toHaveBeenCalledWith('ws-1')
    workspaceId = 'ws-2'
    await act(async () => root?.render(<TooltipProvider><SupportCoveragePage /></TooltipProvider>))
    expect(button()?.disabled).toBe(false)
    const reads = listGaps.mock.calls.length
    await act(async () => deferred.resolve({ data: { run_id: 'old', gaps_scanned: 1, auto_merged: 0, suggestions_created: 0 }, error: null }))
    expect(toasts.success).not.toHaveBeenCalled()
    expect(listGaps.mock.calls).toHaveLength(reads)
  })

  it('shows one list of gaps without separate review queues', async () => {
    const page = await renderPage()

    expect(page.textContent).toContain('Reconnect Instagram after a token expires')
    expect(page.textContent).not.toContain('Needs review')
    expect(page.textContent).not.toContain('Customer topics')
    expect(page.textContent).not.toContain('Review earlier detections')
    expect(page.querySelector('[aria-label="Coverage views"]')).toBeNull()
  })

  it('states why analysis stopped where the user can see it', async () => {
    health = { ...health, healthy: false, reanalysis_status: 'failed', reanalysis_error: 'The analysis worker stopped responding.' }

    const page = await renderPage()

    expect(page.textContent).toContain('Needs attention')
    expect(page.textContent).toContain('Analysis stopped: The analysis worker stopped responding.')
  })

  it('raises an error notification when analysis stops', async () => {
    health = { ...health, healthy: false, reanalysis_status: 'failed', reanalysis_error: 'The analysis worker stopped responding.' }

    await renderPage()

    expect(toasts.error).toHaveBeenCalledTimes(1)
    expect(toasts.error).toHaveBeenCalledWith(
      'Analysis stopped: The analysis worker stopped responding.',
      expect.objectContaining({ classNames: { toast: expect.stringContaining('bg-red-50') } }),
    )
    expect(toasts.warning).not.toHaveBeenCalled()
  })

  it('raises a warning notification while a failed attempt is retried', async () => {
    health = { ...health, reanalysis_status: 'retrying', reanalysis_attempt: 2, reanalysis_error: 'A database rule rejected the run.' }

    await renderPage()

    expect(toasts.warning).toHaveBeenCalledTimes(1)
    expect(toasts.warning.mock.calls[0][1]).toMatchObject({ classNames: { toast: expect.stringContaining('bg-amber-50') } })
    expect(toasts.error).not.toHaveBeenCalled()
  })

  it('keeps routine status out of the page body', async () => {
    const page = await renderPage()

    expect(page.textContent).not.toContain('Analysis stopped')
    expect(page.querySelector('p[role="status"]')).toBeNull()
    expect(toasts.error).not.toHaveBeenCalled()
    expect(toasts.warning).not.toHaveBeenCalled()
  })

  it('keeps historical failures inline without covering the next run', async () => {
    health = {
      ...health, healthy: false, schedule_status: 'scheduled', next_run_at: '2099-01-03T08:00:00Z',
      failure_counts: { dead_letter: 126, paused_configuration: 0, retryable: 3 },
    }
    const page = await renderPage()
    expect(page.textContent).toContain('126 conversations could not be analyzed')
    expect(page.textContent).toContain('3 conversations will be retried')
    expect(page.querySelector('time')?.dateTime).toBe('2099-01-03T08:00:00.000Z')
    expect(toasts.error).not.toHaveBeenCalled()
    expect(toasts.warning).not.toHaveBeenCalled()
  })
})

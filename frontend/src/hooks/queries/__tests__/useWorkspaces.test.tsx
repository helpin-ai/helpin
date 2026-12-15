// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '@/lib/queryKeys'
import { useWorkspaces } from '../useWorkspaces'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api: { get } }))
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

const workspaces = [
  { id: 'one', organization_id: 'a', billing: { status: 'active' } },
  { id: 'two', organization_id: 'b' },
  { id: 'three', organization_id: 'a' },
  { id: 'four' },
]

function Consumers({ orgId }: { orgId?: string }) {
  const { data: scoped } = useWorkspaces(orgId)
  const { data: all } = useWorkspaces()
  return <>{all?.map(ws => ws.id).join(',')} / {orgId && scoped?.map(ws => ws.id).join(',')}</>
}

describe('workspace list shared by the switcher and organization consumers', () => {
  let client: QueryClient
  let root: Root
  let container: HTMLDivElement

  beforeEach(() => {
    vi.useFakeTimers()
    get.mockReset().mockImplementation(async (path: string) => {
      const orgId = new URL(path, 'https://example.test').searchParams.get('organization_id')
      return { data: orgId ? workspaces.filter(ws => ws.organization_id === orgId) : workspaces, error: null }
    })
    client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
    container = document.createElement('div')
    root = createRoot(container)
  })

  afterEach(() => {
    act(() => root.unmount())
    client.clear()
    vi.useRealTimers()
  })

  async function render(orgId?: string) {
    await act(async () => {
      root.render(<QueryClientProvider client={client}><Consumers orgId={orgId} /></QueryClientProvider>)
    })
    await act(async () => { await vi.advanceTimersByTimeAsync(1) })
  }

  it('uses one request when the organization resolves late or changes', async () => {
    await render()
    await render('a')
    expect(container.textContent).toBe('one,two,three,four / one,three')
    await render('b')
    expect(container.textContent).toBe('one,two,three,four / two')
    await render('missing')
    expect(container.textContent).toBe('one,two,three,four / ')
    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith('/workspaces')
    expect(client.getQueryData(queryKeys.workspaces.all())).toEqual(workspaces)
  })

  it('refetches once on invalidation and updates both lists', async () => {
    await render('a')
    get.mockResolvedValue({ data: workspaces.slice(1), error: null })
    await act(async () => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      await vi.advanceTimersByTimeAsync(1)
    })
    expect(get).toHaveBeenCalledTimes(2)
    expect(container.textContent).toBe('two,three,four / three')
  })
})

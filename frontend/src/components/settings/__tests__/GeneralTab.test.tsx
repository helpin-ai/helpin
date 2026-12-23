// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { GeneralTab } from '../GeneralTab'

const { update } = vi.hoisted(() => ({ update: vi.fn() }))
let workspace: Record<string, unknown>
vi.mock('@/stores/workspaceStore', () => ({
  useWorkspaceStore: Object.assign(
    (select: (s: { currentWorkspace: typeof workspace }) => unknown) => select({ currentWorkspace: workspace }),
    { getState: () => ({ setCurrentWorkspace: (value: typeof workspace) => { workspace = value } }) },
  ),
}))
vi.mock('@/lib/services/workspacesService', () => ({ workspacesService: {
  getKeyHistory: async () => ({ data: [] }),
  update,
} }))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/hooks/queries/useSupport', () => ({
  useSupportContentSources: () => ({ data: [] }),
  useCreateSupportContentSource: () => ({ mutateAsync: vi.fn() }),
}))

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
let root: Root
let container: HTMLDivElement
const client = new QueryClient()
beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  workspace = { id: 'ws', name: 'Example', workspace_key: 'EX', timezone: 'UTC', slug: 'example' }
})
afterEach(() => {
  act(() => root.unmount())
  container.remove()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

async function render(editable = true) {
  await act(async () => root.render(
    <QueryClientProvider client={client}><TooltipProvider>
      <GeneralTab workspaceId="ws" editable={editable} canDeleteWorkspace={false} />
    </TooltipProvider></QueryClientProvider>,
  ))
}

function change(id: string, value: string) {
  const input = container.querySelector<HTMLInputElement>(id)!
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

const save = () => [...container.querySelectorAll('button')].find(el => el.textContent === 'Save Changes')

it('shows save only for edits and preserves the draft across a separately saved logo change', async () => {
  await render()
  expect(save()).toBeUndefined()
  change('#ws-name', 'New name')
  workspace = { ...workspace, logo_url: '/logo.png', updated_at: 'newer' }
  await render()
  expect(container.querySelector<HTMLInputElement>('#ws-name')!.value).toBe('New name')
  expect(container.querySelector('img[alt="Workspace logo"]')).not.toBeNull()
  change('#ws-key', 'a')
  expect(save()?.disabled).toBe(true)
  expect(container.querySelector('#ws-key-error')?.textContent).toContain('2 to 5')
  change('#ws-key', 'ex')
  expect(save()?.disabled).toBe(false)
  update.mockResolvedValueOnce({ data: { ...workspace, name: 'New name' } })
  await act(async () => save()!.click())
  expect(update).toHaveBeenCalledWith('ws', { name: 'New name', website_url: '', timezone: 'UTC', link_previews_enabled: true })
  expect(save()).toBeUndefined()
})

it('preserves read-only controls and hides owner actions', async () => {
  await render(false)
  for (const id of ['ws-name', 'ws-key', 'ws-website', 'ws-tz', 'ws-link-previews']) {
    expect(container.querySelector<HTMLInputElement>('#' + id)?.disabled).toBe(true)
  }
  expect(container.querySelector<HTMLInputElement>('input[type=file]')?.disabled).toBe(true)
  expect(container.textContent).not.toContain('Delete this workspace')
  expect(save()).toBeUndefined()
})

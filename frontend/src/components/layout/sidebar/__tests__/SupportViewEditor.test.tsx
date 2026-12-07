// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'

import type { SupportInboxView } from '@/lib/pmTypes'
import { useSupportInboxStore } from '@/stores/supportInboxStore'
import { SupportViewEditor } from '../SupportSidebarNav'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const mutation = { mutate: vi.fn(), isPending: false }
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn(), useLocation: () => ({ pathname: '/' }) }))
vi.mock('@/hooks/queries/useSupport', () => ({
  useArchiveMailbox: () => mutation,
  useCreateSupportInboxView: () => mutation,
  useDeleteSupportInboxView: () => mutation,
  useInboxScopes: () => ({ data: { mailboxes: [] } }),
  useSupportBuiltinInboxViews: () => ({ data: [] }),
  useSupportInboxViewCounts: () => ({ data: [] }),
  useSupportInboxViews: () => ({ data: [] }),
  useSupportTags: () => ({ data: [] }),
  useUnreadStats: () => ({ data: undefined }),
  useUpdateSupportInboxView: () => mutation,
}))
vi.mock('@/hooks/queries/useSupportOperations', () => ({ useSLAPolicies: () => ({ data: [] }) }))
vi.mock('@/hooks/queries/useCustomFields', () => ({ useRequestTypes: () => ({ requestTypes: [] }) }))
vi.mock('@/components/support/SupportViewEditDialog', () => ({
  SupportViewEditDialog: ({ view }: { view?: SupportInboxView }) => <div data-testid="view-editor">{view?.name ?? 'new view'}</div>,
}))

const viewA = { id: 'view-a', name: 'Workspace A view' } as SupportInboxView
let root: Root | null = null

function renderEditor(workspaceId: string) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  act(() => root!.render(<SupportViewEditor workspaceId={workspaceId} wsSlug="ws" canManageSettings />))
  return container
}

afterEach(() => {
  act(() => root?.unmount())
  root = null
  document.body.innerHTML = ''
  useSupportInboxStore.getState().closeCustomViewEditor()
})

describe('SupportViewEditor', () => {
  it('drops a view opened in another workspace instead of saving it here', () => {
    useSupportInboxStore.getState().openCustomViewEditor('ws-a', viewA)
    const container = renderEditor('ws-b')
    expect(container.querySelector('[data-testid="view-editor"]')).toBeNull()
    expect(useSupportInboxStore.getState().customViewEditor).toBeNull()
  })

  it('edits a view that belongs to the current workspace', () => {
    useSupportInboxStore.getState().openCustomViewEditor('ws-a', viewA)
    const container = renderEditor('ws-a')
    expect(container.querySelector('[data-testid="view-editor"]')?.textContent).toBe('Workspace A view')
  })
})

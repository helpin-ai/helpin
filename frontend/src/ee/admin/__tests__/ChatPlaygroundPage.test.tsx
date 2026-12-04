// @vitest-environment jsdom
import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'

import { ChatPlaygroundPage } from '../pages/ChatPlaygroundPage'
import { button, render, typeInto } from './testUtils'

it('previews with the default workspace and configured support agent through the admin session', async () => {
  const api = vi.fn(async (path: string, init: RequestInit) => {
    expect(init.credentials).toBe('same-origin')
    const data: Record<string, unknown> = {
      '/api/admin/me': { default_workspace_id: 'chosen' },
      '/api/admin/playground/workspaces': [{ id: 'first', name: 'First', slug: 'first' }, { id: 'chosen', name: 'Chosen', slug: 'chosen' }],
      '/api/admin/playground/pm/agents?workspace_id=chosen': [{ id: 'agent', preset_key: 'support_agent' }],
      '/api/admin/playground/support/inbox/installations?workspace_id=chosen': { settings: { ai_agent_id: 'agent' } },
      '/api/admin/playground/pm/agents/agent/support-preview?workspace_id=chosen': { final_decision: 'handoff', final_reason: 'Needs operator' },
    }
    if (!(path in data)) throw new Error('Unexpected request: ' + path)
    return Response.json(data[path])
  })
  vi.stubGlobal('fetch', api)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(<QueryClientProvider client={client}><ChatPlaygroundPage /></QueryClientProvider>)
  try {
    typeInto(view.container.querySelector('textarea'), ' Test message ')
    await vi.waitFor(() => expect(button('Run Preview')?.disabled).toBe(false))
    act(() => button('Run Preview')!.click())
    await vi.waitFor(() => expect(view.container.textContent).toContain('Needs operator'))
    expect(api).toHaveBeenCalledWith('/api/admin/playground/pm/agents/agent/support-preview?workspace_id=chosen',
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ message: 'Test message', include_answer: true, max_results: 8 }) }))
  } finally {
    view.unmount()
    client.clear()
    vi.unstubAllGlobals()
  }
})

// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { SlackChannels } from '../channels/SlackChannels'
import { slackService } from '@/lib/services/slackService'

vi.mock('@/hooks/queries/useSupport', () => ({
  useInboxScopes: () => ({ data: { mailboxes: [
    { id: 'a', name: 'Billing' }, { id: 'b', name: 'Returns' }, { id: 'c', name: 'Orders' },
  ] } }),
}))
vi.mock('@/hooks/useAccessibleTeams', () => ({ useAccessibleTeams: () => ({ teams: [{ id: 'engineering', name: 'Engineering' }] }) }))
vi.mock('@/hooks/queries/useEpics', () => ({ useEpics: () => ({ data: [{ epic: { id: 'release', name: 'Release checklist', team_id: 'engineering' } }] }) }))
vi.mock('@/hooks/queries/useCRM', () => ({ useCompany: () => ({}) }))
vi.mock('@/components/automation/CRMRecordPicker', () => ({ CRMRecordPicker: () => null }))
vi.mock('@/lib/services/slackService', () => ({
  slackService: { settings: vi.fn(), channels: vi.fn(), save: vi.fn() },
}))

it.each([
  { ids: ['a'], summary: 'from Billing,' },
  { ids: ['a', 'b'], summary: 'from Billing and Returns,' },
  { ids: ['a', 'b', 'c'], summary: 'from the 3 selected inboxes,', list: 'Billing, Returns, and Orders' },
])('shows the public audience for $ids and saves directly', async ({ ids, summary, list }) => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
  const route = {
    purpose: 'inbox' as const, channel_id: 'C1', channel_name: 'support',
    mailbox_ids: ids, mailbox_id: null, epic_id: null, team_id: null,
  }
  const settings = { connected: true, configured: true, routes: [route] }
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } })
  client.setQueryData(['slack', 'ws'], settings)
  client.setQueryData(['slackChannels', 'ws'], [{ id: 'C1', name: 'support', is_private: false, is_ext_shared: false }])
  vi.mocked(slackService.settings).mockResolvedValue(settings)
  const container = document.body.appendChild(document.createElement('div'))
  const root = createRoot(container)
  try {
    await act(async () => root.render(<QueryClientProvider client={client}>
      <SlackChannels workspaceId="ws" slug="test" initialInbox="a" hasSupport canManageFeed hasPM={false} />
    </QueryClientProvider>))
    const dialog = document.querySelector('[role=dialog]')!
    const save = [...dialog.querySelectorAll('button')].find(button => button.textContent === 'Save rule')!
    expect(save.disabled).toBe(false)
    const warning = dialog.querySelector('[role=status]')?.textContent
    for (const text of ['#support is public', summary, 'internal notes']) expect(warning).toContain(text)
    if (list) expect(warning).toContain(list)
    await act(async () => save.click())
    expect(slackService.save).toHaveBeenCalledWith('ws', { ...route, public_team_inboxes: true })
  } finally {
    act(() => root.unmount())
    container.remove()
    client.clear()
    vi.clearAllMocks()
  }
})
it('applies task defaults to multiple internal channels and retries only failed saves', async () => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  const scrollIntoView = HTMLElement.prototype.scrollIntoView
  HTMLElement.prototype.scrollIntoView = vi.fn()
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } })
  const settings = { connected: true, configured: true, routes: [
    { channel_id: 'C0', channel_name: 'billing', purpose: 'support' as const, mailbox_id: null, epic_id: null, team_id: null },
  ] }
  client.setQueryData(['slack', 'ws'], settings)
  client.setQueryData(['slackChannels', 'ws'], [
    { id: 'C0', name: 'billing' }, { id: 'C1', name: 'product' },
    { id: 'C2', name: 'design', is_private: true }, { id: 'C3', name: 'customer', is_ext_shared: true },
  ])
  vi.mocked(slackService.settings).mockResolvedValue(settings)
  vi.mocked(slackService.save).mockResolvedValueOnce({}).mockRejectedValueOnce(new Error('Invite Helpin first')).mockResolvedValueOnce({})
  const container = document.body.appendChild(document.createElement('div'))
  const root = createRoot(container)
  const click = async (label: string) => {
    const el = Array.from(document.querySelectorAll<HTMLElement>('button, [role=option]')).find(el => el.textContent === label)
    expect(el, label).toBeDefined()
    await act(async () => el!.click())
  }
  try {
    await act(async () => root.render(<QueryClientProvider client={client}>
      <SlackChannels workspaceId="ws" slug="test" hasSupport={false} canManageFeed={false} hasPM />
    </QueryClientProvider>))
    await click('Add rule')
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('Task defaults')
    await click('Choose channels')
    const list = document.querySelector('[role=listbox]')!
    expect(list.textContent).not.toContain('customer')
    expect(list.textContent).toContain('Already configured')
    await click('#product')
    await click('#design')
    await act(async () => document.querySelector<HTMLButtonElement>('[aria-label^="Slack channels:"]')!.click())
    await click('None')
    await click('Release checklist')
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('Engineering')
    await click('Save 2 rules')
    expect(vi.mocked(slackService.save).mock.calls.every(([, r]) => r.create_only)).toBe(true)
    expect(vi.mocked(slackService.save).mock.calls.map(([, r]) => [r.channel_id, r.purpose, r.team_id, r.epic_id]))
      .toEqual([['C1', 'pm', 'engineering', 'release'], ['C2', 'pm', 'engineering', 'release']])
    expect(document.querySelector('[role=alert]')?.textContent).toContain('Saved 1 of 2')
    await click('Save rule')
    expect(vi.mocked(slackService.save).mock.calls.map(([, r]) => r.channel_id)).toEqual(['C1', 'C2', 'C2'])
  } finally {
    act(() => root.unmount())
    container.remove()
    client.clear()
    vi.clearAllMocks()
    vi.unstubAllGlobals()
    HTMLElement.prototype.scrollIntoView = scrollIntoView
  }
})

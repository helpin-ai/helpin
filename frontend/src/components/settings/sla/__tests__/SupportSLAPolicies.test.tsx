// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { SupportSLAPolicy } from '@/lib/pmTypes'

const createPolicy = vi.fn()
const updatePolicy = vi.fn()
const deletePolicy = vi.fn()
const reorder = vi.fn()
let policies: SupportSLAPolicy[] = []

vi.mock('@/hooks/queries/useSupport', () => ({
  useInboxScopes: () => ({ data: { mailboxes: [{ id: 'mb-1', name: 'Billing' }] } }),
  useChatSettings: () => ({ data: { settings: { business_hours_enabled: false } } }),
}))
vi.mock('@/hooks/queries/useSupportOperations', () => ({
  useSLAPolicies: () => ({ data: policies, isLoading: false, error: null }),
  useCreateSLAPolicy: () => ({ mutateAsync: createPolicy, isPending: false }),
  useUpdateSLAPolicy: () => ({ mutate: updatePolicy, mutateAsync: updatePolicy, isPending: false }),
  useDeleteSLAPolicy: () => ({ mutate: deletePolicy, isPending: false }),
  useReorderSLAPolicies: () => ({ mutate: reorder, isPending: false }),
}))
vi.mock('@/hooks/queries/useCustomFields', () => ({
  useRequestTypes: () => ({ requestTypes: [] }),
}))
vi.mock('@/hooks/queries/useSupportSLATiers', () => ({
  useSLATiers: () => ({ data: [{ id: 'tier-gold', name: 'Gold', description: '', position: 0, company_count: 2, policy_count: 1 }] }),
  useSLATeammates: () => ({ data: [{ id: 'm1', user_id: 'u-ada', role: 'admin', email: 'ada@acme.test', display_name: 'Ada Admin' }] }),
}))
vi.mock('@/lib/services/crmService', () => ({
  crmSearchService: { search: vi.fn(async () => ({ data: [{ id: 'co-1', type: 'company', name: 'Acme', detail: 'acme.com' }], error: null })) },
}))
vi.mock('@/components/ui/confirm-dialog', () => ({ useConfirm: () => async () => true }))

import { SupportSLAPolicies } from '../SupportSLAPolicies'

Element.prototype.scrollIntoView = () => {}

Object.assign(globalThis, {
  IS_REACT_ACT_ENVIRONMENT: true,
  ResizeObserver: class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
})

function policy(overrides: Partial<SupportSLAPolicy>): SupportSLAPolicy {
  return {
    id: 'p1', workspace_id: 'ws', name: 'Urgent', enabled: true, position: 0, priorities: ['urgent'], mailbox_ids: [], channels: [],
    company_tier_ids: [], company_ids: [], companies: [], warn_before_minutes: null, notify_user_ids: [], notify_cs_owner: false, assign_unassigned_user_id: null,
    first_response_minutes: 60, next_response_minutes: null, resolution_minutes: 1440, business_hours: false, pause_while_waiting: true,
    active_since: '2026-10-01T00:00:00Z', created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z',
    ...overrides,
  }
}

function setInput(element: HTMLInputElement, value: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(element, value)
  element.dispatchEvent(new Event('input', { bubbles: true }))
}

function button(text: string): HTMLButtonElement | undefined {
  return Array.from(document.querySelectorAll('button')).find((element) => element.textContent?.trim() === text || element.getAttribute('aria-label') === text) as HTMLButtonElement | undefined
}

function toggleSection(title: string) {
  const section = Array.from(document.querySelectorAll('[role="heading"]')).find(el => el.textContent === title)
  act(() => section!.closest('button')!.click())
}

function selectScope(label: string, ...choices: string[]) {
  act(() => button(label)!.click())
  for (const choice of choices) {
    const item = Array.from(document.querySelectorAll<HTMLElement>('[cmdk-item]')).find(el => el.textContent === choice)
    act(() => item!.click())
  }
  act(() => button(label)!.click())
}

describe('SupportSLAPolicies', () => {
  let container: HTMLDivElement
  let root: Root

  beforeEach(() => {
    vi.clearAllMocks()
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })
  afterEach(() => {
    act(() => root.unmount())
    document.body.innerHTML = ''
  })

  const render = (editable = true) => act(() => root.render(<TooltipProvider><SupportSLAPolicies workspaceId="ws" editable={editable} /></TooltipProvider>))

  it('lists policies in order with their targets and conditions', () => {
    policies = [policy({}), policy({ id: 'p2', name: 'Billing email', priorities: [], mailbox_ids: ['mb-1'], channels: ['email'], enabled: false, first_response_minutes: 30, resolution_minutes: null })]
    render()
    const rows = container.querySelectorAll('[data-testid="sla-policy"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].textContent).toContain('First response 1h · Resolution 1d — Urgent')
    expect(rows[1].textContent).toContain('Off')
    expect(rows[1].textContent).toContain('Billing · Email')
    act(() => button('Move Billing email up')?.click())
    expect(reorder).toHaveBeenCalledWith(['p2', 'p1'])
    expect(button('Move Urgent up')?.disabled).toBe(true)
  })

  it('groups policies by who they are for, in evaluation order', () => {
    policies = [
      policy({ id: 'p1', name: 'Acme urgent', company_ids: ['co-1'], companies: [{ id: 'co-1', name: 'Acme' }] }),
      policy({ id: 'p2', name: 'Gold urgent', company_tier_ids: ['tier-gold'] }),
      policy({ id: 'p3', name: 'Gold normal', priorities: [], company_tier_ids: ['tier-gold'] }),
      policy({ id: 'p4', name: 'Untiered', company_tier_ids: ['none'] }),
      policy({ id: 'p5', name: 'Everyone else', priorities: [] }),
    ]
    render()
    const scopes = Array.from(container.querySelectorAll('[data-testid="sla-policy-scope"]')).map((element) => element.textContent)
    expect(scopes).toEqual(['Acme', 'Gold', 'Companies without a tier', 'All companies'])
  })

  it('creates a policy for a tier and a company', async () => {
    vi.useFakeTimers()
    try {
      policies = []
      createPolicy.mockResolvedValue({})
      render()
      act(() => button('New policy')?.click())
      act(() => setInput(document.getElementById('sla-policy-name') as HTMLInputElement, 'Gold'))
      toggleSection('Applies to')
      selectScope('Company tier', 'Gold', 'No tier')
      // Let the tier menu restore focus before opening the company search.
      await act(async () => { await vi.advanceTimersByTimeAsync(1) })
      act(() => button('Add company')?.click())
      const search = document.querySelector('input[placeholder="Search companies"]') as HTMLInputElement
      act(() => setInput(search, 'acm'))
      await act(async () => { await vi.advanceTimersByTimeAsync(300) })
      const option = Array.from(document.querySelectorAll('[cmdk-item]')).find((item) => item.textContent?.includes('Acme')) as HTMLElement
      act(() => option.click())
      expect(button('Remove Acme')).toBeDefined()
      await act(async () => { button('Create policy')!.click() })
      expect(createPolicy).toHaveBeenCalledWith(expect.objectContaining({ name: 'Gold', company_tier_ids: ['tier-gold', 'none'], company_ids: ['co-1'] }))
    } finally {
      vi.useRealTimers()
    }
  })

  it('warns before a breach, notifies teammates and assigns', async () => {
    policies = []
    createPolicy.mockResolvedValue({})
    render()
    act(() => button('New policy')?.click())
    act(() => setInput(document.getElementById('sla-policy-name') as HTMLInputElement, 'Warned'))
    toggleSection('Warnings and notifications')
    expect(button('Assign at the warning')).toBeUndefined()
    act(() => (document.getElementById('sla-warn-enabled') as HTMLButtonElement).click())
    act(() => setInput(document.getElementById('sla-warn-amount') as HTMLInputElement, '90'))
    toggleSection('Warnings and notifications')
    await act(async () => { button('Create policy')!.click() })
    expect(document.querySelector('[data-slot="dialog-footer"] [role="alert"]')?.textContent).toContain('Warn earlier than the shortest target (1h).')
    expect(document.getElementById('sla-warn-amount')?.closest('[hidden]')).toBeNull()

    act(() => setInput(document.getElementById('sla-warn-amount') as HTMLInputElement, '15'))
    act(() => button('Teammates to notify')?.click())
    const options = Array.from(document.querySelectorAll('[cmdk-item]')).map((item) => item.textContent)
    expect(options).toEqual(['Ada Admin'])
    act(() => (document.querySelector('[cmdk-item]') as HTMLElement).click())
    act(() => (document.getElementById('sla-notify-cs-owner') as HTMLButtonElement).click())
    await act(async () => { button('Create policy')!.click() })
    expect(createPolicy).toHaveBeenCalledWith(expect.objectContaining({
      warn_before_minutes: 15, notify_user_ids: ['u-ada'], notify_cs_owner: true, assign_unassigned_user_id: null,
    }))
  })

  it('validates and creates a policy', async () => {
    policies = []
    createPolicy.mockResolvedValue({})
    render()
    act(() => button('New policy')?.click())
    const submit = button('Create policy')!
    await act(async () => { submit.click() })
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Give the policy a name.')
    expect(createPolicy).not.toHaveBeenCalled()

    act(() => setInput(document.getElementById('sla-policy-name') as HTMLInputElement, 'Urgent customers'))
    toggleSection('Applies to')
    selectScope('Priority', 'Urgent')
    toggleSection('Applies to')
    act(() => setInput(document.getElementById('sla-first-amount') as HTMLInputElement, '30'))
    await act(async () => { button('Create policy')!.click() })
    expect(createPolicy).toHaveBeenCalledWith(expect.objectContaining({
      name: 'Urgent customers', priorities: ['urgent'], first_response_minutes: 1800,
    }))
  })

  it('hides editing for read-only teammates', () => {
    policies = [policy({})]
    render(false)
    expect(button('New policy')).toBeUndefined()
    expect(button('Edit Urgent')).toBeUndefined()
  })

  it('confirms before deleting', async () => {
    policies = [policy({})]
    render()
    await act(async () => { button('Delete Urgent')?.click() })
    expect(deletePolicy).toHaveBeenCalledWith('p1')
  })
})

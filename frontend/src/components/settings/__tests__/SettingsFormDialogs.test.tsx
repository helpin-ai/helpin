// @vitest-environment jsdom
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { LabelsSettings } from '@/components/pm/LabelsSettings'
import { LabelDialog } from '@/components/pm/LabelDialog'
import { RequestTypeDialog } from '../fields/RequestTypeDialog'
import { SupportWebhookDialog } from '../webhooks/SupportWebhookDialog'

const createField = vi.fn()
const updateLabel = vi.fn()
const listLabels = vi.fn()
const removeLabel = vi.fn()
const createLabel = vi.fn()
vi.mock('@/hooks/useAccessibleTeams', () => ({
  useAccessibleTeams: () => ({ teams: [{ id: 'team', name: 'Design' }] }),
}))
vi.mock('@/hooks/queries/useCustomFields', () => ({
  useCreateCustomField: () => ({ mutateAsync: createField, isPending: false }),
}))
vi.mock('@/lib/services/pmLabelService', () => ({
  pmLabelService: {
    update: (...args: unknown[]) => updateLabel(...args),
    listWithStats: (...args: unknown[]) => listLabels(...args),
    remove: (...args: unknown[]) => removeLabel(...args),
    create: (...args: unknown[]) => createLabel(...args),
  },
}))

function field(id: string) {
  return document.getElementById(id) as HTMLInputElement
}

function fill(id: string, value: string) {
  const input = field(id)
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

function choice(selector: string, label: string) {
  const control = Array.from(document.querySelectorAll<HTMLElement>(selector)).find((el) => el.textContent?.trim() === label)
  if (!control) throw new Error('Missing option ' + label)
  act(() => control.click())
}

function submitButton() {
  return document.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!
}

describe('Settings form dialogs', () => {
  let root: Root
  let client: QueryClient

  beforeEach(() => {
    vi.resetAllMocks()
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    Element.prototype.scrollIntoView = () => {}
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    root = createRoot(document.body.appendChild(document.createElement('div')))
  })

  afterEach(() => {
    act(() => root.unmount())
    client.clear()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  function render(children: ReactNode) {
    act(() =>
      root.render(
        <QueryClientProvider client={client}>
          <TooltipProvider>{children}</TooltipProvider>
        </QueryClientProvider>,
      ),
    )
  }

  it('keeps the request draft and includes a new field before the list refreshes', async () => {
    const save = vi.fn().mockResolvedValue(true)
    createField.mockResolvedValue({ key: 'plan', display_label: 'Plan', field_type: 'text' })
    render(
      <RequestTypeDialog
        open
        requestType={null}
        workspaceId="ws"
        fields={[]}
        inboxes={[]}
        saving={false}
        onSave={save}
        onOpenChange={vi.fn()}
      />,
    )
    fill('request-type-name', 'Billing')
    act(() => field('request-create-field').click())
    expect(document.querySelectorAll('[role="dialog"]')).toHaveLength(1)
    fill('custom-field-label', 'Plan')
    await act(async () => submitButton().click())
    expect(createField).toHaveBeenCalledWith(expect.objectContaining({ key: 'plan' }))
    expect(field('request-type-name').value).toBe('Billing')
    expect(document.activeElement).toBe(field('request-help-plan'))
    fill('request-help-plan', 'Your current plan')
    act(() => document.querySelector<HTMLButtonElement>('[aria-label="Plan is required"]')!.click())
    act(() => document.querySelector<HTMLButtonElement>('[aria-label="Customers see Plan"]')!.click())
    expect(document.querySelector<HTMLButtonElement>('[aria-label="Plan is required"]')!.disabled).toBe(true)
    await act(async () => submitButton().click())
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Billing',
        fields: [{ key: 'plan', customer_visible: false, required: false, help_text: 'Your current plan' }],
      }),
    )
  })

  it('requires an explicit All to broaden webhook delivery and restores choices when switching back', async () => {
    const save = vi.fn().mockResolvedValue(false)
    render(
      <SupportWebhookDialog
        open
        webhook={{
          id: 'webhook',
          workspace_id: 'ws',
          url: 'https://example.org/hook',
          description: '',
          enabled: false,
          events: ['conversation.created'],
          mailbox_ids: ['archived'],
          secret_hint: '',
          disabled_reason: '',
          failure_count: 0,
          created_at: '',
          updated_at: '',
        }}
        inboxes={[]}
        saving={false}
        onOpenChange={vi.fn()}
        onSave={save}
      />,
    )
    const events = '[aria-label="Events filter"] button'
    const inboxes = '[aria-label="Inboxes filter"] button'
    choice('label', 'Conversation created')
    expect(submitButton().disabled).toBe(true)
    choice('label', 'Message')
    choice(events, 'All')
    await act(async () => submitButton().click())
    expect(save).toHaveBeenLastCalledWith(expect.objectContaining({ events: [], mailbox_ids: ['archived'], enabled: false }))
    choice(events, 'Choose')
    choice('label', 'Archived inbox')
    expect(submitButton().disabled).toBe(true)
    choice(inboxes, 'All')
    await act(async () => submitButton().click())
    expect(save).toHaveBeenLastCalledWith(
      expect.objectContaining({ events: ['message.created'], mailbox_ids: [], enabled: false }),
    )
  })

  it('keeps the default team for new labels and restores a label after a failed deletion', async () => {
    listLabels.mockResolvedValue({
      data: [{ label: { id: 'tag', name: 'Issue', team_id: 'team' }, stats: { task_count: 0 } }],
    })
    removeLabel.mockResolvedValue({ error: 'Could not remove label' })
    createLabel.mockResolvedValue({ data: { id: 'new' } })
    render(<LabelsSettings workspaceId="ws" initialTeamId="team" />)
    await act(async () => {
      await vi.waitFor(() => expect(client.isFetching()).toBe(0))
    })
    expect(listLabels).toHaveBeenCalledWith('ws', { teamId: 'team', includeShared: true, archived: false })
    choice('button', 'Add label')
    fill('label-name', 'Follow up')
    await act(async () => {
      submitButton().click()
      await vi.waitFor(() => expect(createLabel).toHaveBeenCalledOnce())
    })
    expect(createLabel).toHaveBeenCalledWith(expect.objectContaining({ name: 'Follow up', team_id: 'team' }))
    const remove = () => document.querySelector<HTMLButtonElement>('[aria-label="Delete Issue"]')
    act(() => remove()!.click())
    expect(removeLabel).not.toHaveBeenCalled()
    choice('[data-form-footer] button', 'Delete label')
    await act(async () => {
      await vi.waitFor(() => expect(removeLabel).toHaveBeenCalledWith('ws', 'tag'))
    })
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Could not remove label')
    expect(remove()).not.toBeNull()
  })

  it('preserves a failed label edit and sends explicit empty values to clear its team and description', async () => {
    const close = vi.fn()
    updateLabel
      .mockResolvedValueOnce({ error: 'Name already in use', data: null })
      .mockResolvedValueOnce({ error: null, data: {} })
    render(
      <LabelDialog
        open
        workspaceId="ws"
        onOpenChange={close}
        teams={[{ id: 'team', name: 'Design' }]}
        label={{
          id: 'tag',
          name: 'Issue',
          team_id: 'team',
          description: 'Old text',
          workspace_id: 'ws',
          archived: false,
          created_at: '',
          updated_at: '',
        }}
      />,
    )
    fill('label-description', '')
    act(() => field('label-scope').click())
    choice('[cmdk-item]', 'All teams')
    await act(async () => {
      submitButton().click()
      await vi.waitFor(() => expect(updateLabel).toHaveBeenCalledOnce())
    })
    expect(close).not.toHaveBeenCalled()
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Name already in use')
    fill('label-name', ' New issue ')
    await act(async () => {
      submitButton().click()
      await vi.waitFor(() => expect(close).toHaveBeenCalledWith(false))
    })
    expect(updateLabel).toHaveBeenLastCalledWith(
      'ws',
      'tag',
      expect.objectContaining({ name: 'New issue', team_id: '', description: '' }),
    )
  })
})

// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { TooltipProvider } from '@/components/ui/tooltip'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { slackService, type SlackTaskThread } from '@/lib/services/slackService'
import { TaskDiscussionLabel, TaskSlackThreads } from '../TaskSlackThreads'

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

vi.mock('@/lib/services/slackService', () => ({
  slackService: { taskThreads: vi.fn(), saveTaskThread: vi.fn(), disconnectTaskThread: vi.fn() },
}))

const payments: SlackTaskThread = {
  id: 'one', channel: 'payments', comment_id: 'a', mode: 'two_way', can_send: true, project: true,
  replies: 1, permalink: 'https://acme.slack.com/archives/C1/p1730000000000001',
}
const qa: SlackTaskThread = {
  ...payments, id: 'two', channel: 'qa', comment_id: 'b', mode: 'import', can_send: null,
  replies: 4, permalink: 'https://slack.com.example.org/archives/C2/p1730000000000001',
}

let unmount: () => void

async function render(threads: SlackTaskThread[], canEdit = true, connected = true, {
  currentUserId = 'sam', workspaceId = 'ws', taskId = 'task',
} = {}) {
  const client = new QueryClient()
  const ref = { workspaceId, taskId }
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  unmount = () => {
    act(() => root.unmount())
    client.clear()
    container.remove()
  }
  client.setQueryData(['pm', workspaceId, 'tasks', taskId, 'slack-threads'], { connected, threads })
  vi.mocked(slackService.taskThreads).mockResolvedValue({ connected, threads })
  const onChange = vi.fn()
  const onOpenDiscussion = vi.fn()
  await act(async () => root.render(
    <QueryClientProvider client={client}><TooltipProvider>
      <TaskSlackThreads {...ref} currentUserId={currentUserId} canEdit={canEdit} onChange={onChange} onOpenDiscussion={onOpenDiscussion} />
      {threads.map(thread => <TaskDiscussionLabel {...ref} key={thread.id} channel={thread.channel} commentId={thread.comment_id!} />)}
    </TooltipProvider></QueryClientProvider>,
  ))
  return { container, onChange, onOpenDiscussion }
}

async function openLinkDialog(container: HTMLElement) {
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="Link a Slack thread"]')!.click())
  return document.querySelector<HTMLElement>('[role="dialog"]')!
}

beforeEach(() => {
  const values = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: vi.fn((key: string, value: string) => values.set(key, value)),
  })
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
})

afterEach(() => {
  unmount()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('Task Slack threads', () => {
  it('hides the section for a workspace without Slack', async () => {
    const { container } = await render([], true, false)
    expect(container.textContent).toBe('')
  })

  it('keeps the link action available when threads are collapsed and remembers the choice across tasks', async () => {
    const { container } = await render([payments])
    const toggle = container.querySelector<HTMLElement>('[aria-expanded]')!
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    act(() => toggle.click())
    expect(container.querySelector('ul')).toBeNull()
    const dialog = await openLinkDialog(container)
    expect(dialog.textContent).toContain('Link a Slack thread')
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    unmount()

    const next = await render([payments], true, true, { taskId: 'another-task' })
    expect(next.container.querySelector('[aria-expanded]')?.getAttribute('aria-expanded')).toBe('false')
    expect(next.container.querySelector('[aria-label="Link a Slack thread"]')).toBeTruthy()
  })

  it('keeps sending status, discussion links and edit controls separate for each thread', async () => {
    const { container, onOpenDiscussion } = await render([payments, qa], false)
    expect(container.textContent).toContain('Reply synced to #payments')
    expect(container.textContent).toContain('#qa · Importing replies · Replies stay in Helpin')
    expect(container.querySelector('[aria-label="Link a Slack thread"]')).toBeNull()
    expect(container.querySelectorAll('a[target="_blank"]')).toHaveLength(1)
    const external = container.querySelector('a[target="_blank"]')!
    expect(external.getAttribute('href')).toBe(payments.permalink)
    expect(external.textContent).toContain('#payments')
    expect(external.textContent).toContain('Two-way sync')
    expect(external.querySelector('button')).toBeNull()
    // A missing or untrusted Slack URL falls back to the in-app discussion.
    const link = container.querySelector<HTMLAnchorElement>('a[href="#comment-b"]')!
    expect(link.textContent).toContain('#qa')
    link.click()
    expect(onOpenDiscussion).toHaveBeenCalledWith('b')
  })

  it('never promises delivery for an unverified, blocked, or stopped channel', async () => {
    const { container } = await render([{ ...payments, can_send: false }, { ...qa, mode: 'linked' }])
    expect(container.textContent).toContain('Sending paused')
    expect(container.textContent).toContain('Linked only')
    expect(container.textContent).not.toContain('Reply synced to')
  })

  it('remembers sharing and history across tasks but always starts with a blank Slack link', async () => {
    const { container } = await render([])
    const dialog = await openLinkDialog(container)
    expect(dialog.querySelector<HTMLInputElement>('input:checked')?.value).toBe('linked')
    expect(dialog.querySelector('[role="checkbox"]')).toBeNull()
    await act(async () => dialog.querySelector<HTMLInputElement>('input[value="import"]')!.click())
    const history = dialog.querySelector<HTMLButtonElement>('[role="checkbox"]')!
    expect(history.getAttribute('aria-checked')).toBe('false')
    await act(async () => history.click())
    const field = dialog.querySelector<HTMLInputElement>('input[type="url"]')!
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(field, payments.permalink)
      field.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await act(async () => dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click())
    expect(slackService.saveTaskThread).toHaveBeenCalledWith('ws', 'task', {
      mode: 'import', import_history: true, permalink: payments.permalink,
    }, undefined)

    unmount()
    const other = await render([], true, true, { taskId: 'other' })
    const reopened = await openLinkDialog(other.container)
    expect(reopened.querySelector<HTMLInputElement>('input:checked')?.value).toBe('import')
    expect(reopened.querySelector('[role="checkbox"]')?.getAttribute('aria-checked')).toBe('true')
    expect(reopened.querySelector<HTMLInputElement>('input[type="url"]')?.value).toBe('')
    expect(localStorage.setItem).toHaveBeenLastCalledWith(expect.any(String), JSON.stringify({ mode: 'import', history: true }))
  })

  it('keeps new thread choices private to the current user and workspace', async () => {
    const { container } = await render([])
    const dialog = await openLinkDialog(container)
    await act(async () => dialog.querySelector<HTMLInputElement>('input[value="two_way"]')!.click())
    expect(dialog.querySelector('[role=status]')?.textContent).toContain('even without a Helpin account')
    await act(async () => dialog.querySelector<HTMLButtonElement>('[role="checkbox"]')!.click())
    for (const scope of [{ currentUserId: 'ana' }, { workspaceId: 'another' }]) {
      unmount()
      const other = await render([], true, true, scope)
      const fresh = await openLinkDialog(other.container)
      expect(fresh.querySelector<HTMLInputElement>('input:checked')?.value).toBe('linked')
      await act(async () => fresh.querySelector<HTMLInputElement>('input[value="import"]')!.click())
      expect(fresh.querySelector('[role="checkbox"]')?.getAttribute('aria-checked')).toBe('false')
    }
    unmount()
    const original = await render([])
    const restored = await openLinkDialog(original.container)
    expect(restored.querySelector<HTMLInputElement>('input:checked')?.value).toBe('two_way')
    expect(restored.querySelector('[role="checkbox"]')?.getAttribute('aria-checked')).toBe('true')
    expect(slackService.saveTaskThread).not.toHaveBeenCalled()
  })

  it('falls back to link only and stays usable if storage is blocked', async () => {
    const { container } = await render([])
    const blocked = () => { throw new Error('Storage disabled') }
    vi.stubGlobal('localStorage', { getItem: blocked, setItem: blocked })
    const dialog = await openLinkDialog(container)
    expect(dialog.querySelector<HTMLInputElement>('input:checked')?.value).toBe('linked')
    await act(async () => dialog.querySelector<HTMLInputElement>('input[value="import"]')!.click())
    expect(dialog.querySelector<HTMLInputElement>('input:checked')?.value).toBe('import')
  })
})
